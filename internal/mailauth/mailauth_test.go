package mailauth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-msgauth/dkim"
)

type zone map[string]string

func (z zone) LookupTXT(_ context.Context, name string) ([]string, error) {
	v, ok := z[strings.TrimSuffix(name, ".")]
	if v == "servfail" {
		return nil, &net.DNSError{Err: "servfail", Name: name, IsTemporary: true}
	}
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	return strings.Split(v, "\n"), nil
}

func (z zone) LookupIPAddr(_ context.Context, name string) ([]net.IPAddr, error) {
	switch v := z["A "+name]; v {
	case "":
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	case "servfail":
		return nil, &net.DNSError{Err: "servfail", Name: name, IsTemporary: true}
	default:
		return []net.IPAddr{{IP: net.ParseIP(v)}}, nil
	}
}

func (zone) LookupMX(context.Context, string) ([]*net.MX, error)  { return nil, nil }
func (zone) LookupAddr(context.Context, string) ([]string, error) { return nil, nil }

func TestCheck(t *testing.T) {
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	public, _ := key.Public().(ed25519.PublicKey)
	record := "v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(public)
	dns := zone{
		"example.com":                     "v=spf1 ip4:192.0.2.1 -all",
		"_dmarc.example.com":              "v=DMARC1; p=reject; sp=quarantine",
		"other.example":                   "v=spf1 ip4:192.0.2.1 -all",
		"_dmarc.soft.example":             "v=DMARC1; p=none",
		"_dmarc.broken.example":           "servfail",
		"strict.example.net":              "v=spf1 ip4:192.0.2.1 -all",
		"_dmarc.example.net":              "v=DMARC1; p=reject; aspf=s",
		"_dmarc.case.example":             "v=DMARC1; p=Reject",
		"_dmarc.tags.example":             "v=DMARC1; p=reject; rf=iodef; ri=0; pct=; fo=x",
		"_dmarc.spaces.example":           "v = DMARC1 ; p = quarantine",
		"_dmarc.typo.example":             "v=DMARC1; p=rejected",
		"_dmarc.empty.example":            "v=DMARC1",
		"_dmarc.text.example":             "some other text",
		"_dmarc.xn--bnk-qla.example":      "v=DMARC1; p=reject",
		"s1._domainkey.example.com":       record,
		"s1._domainkey.unrelated.example": record,
	}
	sign := func(domain, from string) string {
		var b bytes.Buffer
		raw := "From: " + from + "\r\nSubject: x\r\n\r\nhello\r\n"
		if err := dkim.Sign(&b, strings.NewReader(raw), &dkim.SignOptions{Domain: domain, Selector: "s1", Signer: key}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	good, bad := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.9")
	for _, tc := range []struct {
		name    string
		ip      netip.Addr
		mail    string
		from    string
		raw     string
		result  string
		dmarc   string
		enforce bool
	}{
		{"spf aligned", good, "x@example.com", "a@example.com", "", "pass", "reject", false},
		{"spf of another domain", good, "x@other.example", "a@example.com", "", "fail", "reject", true},
		{"wrong address", bad, "x@example.com", "a@example.com", "", "fail", "reject", true},
		{"subdomain policy", bad, "x@example.com", "a@news.example.com", "", "fail", "quarantine", true},
		{"relaxed subdomain", good, "x@example.com", "a@news.example.com", "", "pass", "quarantine", false},
		{"strict alignment", good, "x@strict.example.net", "a@example.net", "", "fail", "reject", true},
		{"policy none", bad, "x@soft.example", "a@soft.example", "", "fail", "none", false},
		{"no policy", bad, "x@plain.example", "a@plain.example", "", "none", "", false},
		{"dns down", bad, "x@broken.example", "a@broken.example", "", "none", "", true},
		{"dkim aligned", bad, "x@other.example", "a@example.com", sign("example.com", "a@example.com"), "pass", "reject", false},
		{"dkim of another domain", bad, "x@other.example", "a@example.com", sign("unrelated.example", "a@example.com"), "fail", "reject", true},
		{"dkim broken", bad, "x@other.example", "a@example.com", strings.Replace(sign("example.com", "a@example.com"), "hello", "goodbye", 1), "fail", "reject", true},
		{"policy in capitals", bad, "x@case.example", "a@case.example", "", "fail", "reject", true},
		{"tags that are wrong", bad, "x@tags.example", "a@tags.example", "", "fail", "reject", true},
		{"spaces in the record", bad, "x@spaces.example", "a@spaces.example", "", "fail", "quarantine", true},
		{"policy that does not exist", bad, "x@typo.example", "a@typo.example", "", "none", "", true},
		{"record without a policy", bad, "x@empty.example", "a@empty.example", "", "none", "", true},
		{"other text", bad, "x@text.example", "a@text.example", "", "none", "", false},
		{"international domain", bad, "x@b" + string(rune(0xe4)) + "nk.example", "a@b" + string(rune(0xe4)) + "nk.example", "", "fail", "reject", true},
		{"domain that DNS cannot know", good, "x@example.com", "a@[192.0.2.1]", "", "none", "", true},
		{"no address recorded", netip.Addr{}, "x@example.com", "a@example.com", "", "fail", "reject", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := tc.raw
			if raw == "" {
				raw = "From: " + tc.from + "\r\n\r\nhello\r\n"
			}
			c := Checker{DNS: dns, Timeout: time.Second}
			a := c.Check(t.Context(), Envelope{IP: tc.ip, Helo: "mx.example", From: tc.mail}, tc.from, strings.NewReader(raw))
			if a.Result != tc.result || a.DMARC != tc.dmarc || a.Enforce != tc.enforce {
				t.Errorf("got %+v, want %s %q enforce=%v", a, tc.result, tc.dmarc, tc.enforce)
			}
		})
	}
}

func TestResolverAsksForWholeNames(t *testing.T) {
	for _, name := range []string{"_dmarc.example.com", "_dmarc.example.com."} {
		if got := rooted(name); got != "_dmarc.example.com." {
			t.Errorf("%s: asked for %s", name, got)
		}
	}
}
