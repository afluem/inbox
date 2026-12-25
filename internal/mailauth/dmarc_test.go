package mailauth

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// counted notes the DMARC records it is asked for.
type counted struct {
	zone
	asked *[]string
}

func (c counted) LookupTXT(ctx context.Context, name string) ([]string, error) {
	if domain, ok := strings.CutPrefix(name, "_dmarc."); ok {
		*c.asked = append(*c.asked, domain)
	}
	return c.zone.LookupTXT(ctx, name)
}

func TestPolicyOfTheTree(t *testing.T) {
	const reports = "; rua=mailto:dmarc@reports.example"
	dns := zone{
		"_dmarc.example.com":        "v=DMARC1; p=reject; sp=quarantine; np=reject",
		"A shop.example.com":        "192.0.2.7",
		"A slow.example.com":        "servfail",
		"_dmarc.team.example.com":   "v=DMARC1; p=none; sp=reject",
		"_dmarc.bank":               "v=DMARC1; p=reject; sp=quarantine; psd=y",
		"_dmarc.city.bank":          "v=DMARC1; p=none",
		"_dmarc.testing.example":    "v=DMARC1; p=reject; t=y",
		"_dmarc.trying.example":     "v=DMARC1; p=quarantine; t=y",
		"_dmarc.some.example":       "v=DMARC1; p=reject; pct=0",
		"_dmarc.two.example":        "v=DMARC1; p=reject\nv=DMARC1; p=none",
		"_dmarc.text.example":       "v=spf1 -all\nv=DMARC1; p=reject",
		"_dmarc.small.example":      "v=dmarc1; p=reject",
		"_dmarc.last.example":       "p=reject; v=DMARC1",
		"_dmarc.typo.example":       "v=DMARC1; p=rejected" + reports,
		"_dmarc.nopolicy.example":   "v=DMARC1" + reports,
		"_dmarc.badsub.example":     "v=DMARC1; p=reject; sp=all" + reports,
		"_dmarc.badreports.example": "v=DMARC1; p=rejected; rua=dmarc@reports.example",
		"_dmarc.net":                "servfail",
		"_dmarc.down.example.org":   "servfail",
		"_dmarc.g.deep.example":     "v=DMARC1; p=reject; psd=n",
	}
	for domain, want := range map[string]struct {
		policy  string
		enforce bool
	}{
		"example.com":                {"reject", true},
		"shop.example.com":           {"quarantine", true},
		"nowhere.example.com":        {"reject", true},
		"slow.example.com":           {"", true},
		"team.example.com":           {"none", false},
		"a.team.example.com":         {"reject", true},
		"city.bank":                  {"none", false},
		"other.bank":                 {"quarantine", true},
		"testing.example":            {"quarantine", true},
		"trying.example":             {"none", false},
		"some.example":               {"reject", true},
		"two.example":                {"", true},
		"text.example":               {"reject", true},
		"small.example":              {"", false},
		"last.example":               {"", false},
		"typo.example":               {"none", false},
		"nopolicy.example":           {"none", false},
		"badsub.example":             {"none", false},
		"badreports.example":         {"", true},
		"plain.net":                  {"", false},
		"down.example.org":           {"", true},
		"a.down.example.org":         {"", true},
		"a.b.c.d.e.f.g.deep.example": {"reject", true},
	} {
		c := Checker{DNS: dns, Timeout: time.Second}
		a := c.Check(t.Context(), Envelope{}, "a@"+domain, strings.NewReader("From: a@"+domain+"\r\n\r\nhello\r\n"))
		if a.DMARC != want.policy || a.Enforce != want.enforce {
			t.Errorf("%s: got %+v, want %+v", domain, a, want)
		}
	}
}

func TestAlignmentByTheTree(t *testing.T) {
	const pass = "v=spf1 ip4:192.0.2.1 -all"
	dns := zone{
		"_dmarc.example.com":       "v=DMARC1; p=reject",
		"_dmarc.apart.example.com": "v=DMARC1; p=reject; psd=n",
		"_dmarc.hosts.example":     "v=DMARC1; p=reject; psd=y",
		"_dmarc.loud.example.net":  "v=DMARC1; p=reject",
		"_dmarc.example.net":       "servfail",
	}
	for _, d := range []string{"example.com", "mail.example.com", "apart.example.com", "a.apart.example.com", "one.hosts.example", "a.one.hosts.example", "two.hosts.example", "plain.example", "mail.plain.example", "example.net", "other.example"} {
		dns[d] = pass
	}
	for _, tc := range []struct {
		sender, from   string
		result         string
		exact, enforce bool
	}{
		{"example.com", "example.com", "pass", true, false},
		{"mail.example.com", "example.com", "pass", false, false},
		{"mail.example.com", "shop.example.com", "pass", false, false},
		{"apart.example.com", "example.com", "fail", false, true},
		{"example.com", "apart.example.com", "fail", false, true},
		{"a.apart.example.com", "apart.example.com", "pass", false, false},
		{"a.one.hosts.example", "one.hosts.example", "pass", false, false},
		{"two.hosts.example", "one.hosts.example", "fail", false, true},
		{"plain.example", "plain.example", "pass", true, false},
		{"mail.plain.example", "plain.example", "none", false, false},
		{"example.net", "loud.example.net", "none", false, true},
		{"loud.example.net", "loud.example.net", "fail", false, true},
		{"other.example", "example.com", "fail", false, true},
	} {
		c := Checker{DNS: dns, Timeout: time.Second}
		env := Envelope{IP: netip.MustParseAddr("192.0.2.1"), Helo: "mx.example", From: "x@" + tc.sender}
		a := c.Check(t.Context(), env, "a@"+tc.from, strings.NewReader("From: a@"+tc.from+"\r\n\r\nhello\r\n"))
		if a.Result != tc.result || a.Exact != tc.exact || a.Enforce != tc.enforce {
			t.Errorf("%s for %s: got %+v, want %+v", tc.sender, tc.from, a, tc)
		}
	}
}

func TestWalkIsShort(t *testing.T) {
	var asked []string
	dns := counted{zone{"a.b.c.d.e.f.g.h.i.j.mail.example.com": "v=spf1 ip4:192.0.2.1 -all"}, &asked}
	c := Checker{DNS: dns, Timeout: time.Second}
	const from = "a@a.b.c.d.e.f.g.h.i.j.mail.example.com"
	c.Check(t.Context(), Envelope{IP: netip.MustParseAddr("192.0.2.1"), From: from}, from, strings.NewReader("From: "+from+"\r\n\r\nhello\r\n"))
	want := []string{"a.b.c.d.e.f.g.h.i.j.mail.example.com", "g.h.i.j.mail.example.com", "h.i.j.mail.example.com", "i.j.mail.example.com", "j.mail.example.com", "mail.example.com", "example.com", "com"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked for %q, want %q", asked, want)
	}
}

func TestPublished(t *testing.T) {
	dns := zone{
		"_dmarc.example.com":     "v=DMARC1; p=quarantine; rua=mailto:dmarc@example.com",
		"_dmarc.silent.example":  "v=DMARC1; p=none",
		"_dmarc.typo.example":    "v=DMARC1; p=rejected",
		"_dmarc.two.example":     "v=DMARC1; p=none\nv=DMARC1; p=reject",
		"_dmarc.bank":            "v=DMARC1; p=reject; psd=y",
		"_dmarc.broken.example":  "servfail",
		"_dmarc.mail.broken.org": "v=DMARC1; p=none",
		"_dmarc.broken.org":      "servfail",
	}
	for domain, want := range map[string]Published{
		"example.com":      {"example.com", "v=DMARC1; p=quarantine; rua=mailto:dmarc@example.com", "quarantine"},
		"mail.example.com": {"example.com", "v=DMARC1; p=quarantine; rua=mailto:dmarc@example.com", "quarantine"},
		"silent.example":   {"silent.example", "v=DMARC1; p=none", "none"},
		"typo.example":     {"typo.example", "v=DMARC1; p=rejected", ""},
		"a.two.example":    {"two.example", "v=DMARC1; p=none | v=DMARC1; p=reject", ""},
		"city.bank":        {},
		"plain.example":    {},
		"mail.broken.org":  {"mail.broken.org", "v=DMARC1; p=none", "none"},
	} {
		c := Checker{DNS: dns, Timeout: time.Second}
		if got, err := c.Published(t.Context(), domain); err != nil || got != want {
			t.Errorf("%s: got %+v, %v, want %+v", domain, got, err, want)
		}
	}
	for _, domain := range []string{"broken.example", "a.broken.example", "other.broken.org"} {
		if got, err := (Checker{DNS: dns, Timeout: time.Second}).Published(t.Context(), domain); err == nil {
			t.Errorf("%s: got %+v, want an error", domain, got)
		}
	}
}
