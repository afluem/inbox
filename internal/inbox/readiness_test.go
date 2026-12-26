package inbox_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/carrier"
	"github.com/afluem/carrier/carriertest"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
)

const declared = "v=DMARC1; p=quarantine"

func TestServerRecordNamesItsAddresses(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		zone       inboxtest.Zone
		machine    []string
		ipv4, ipv6 string
	}{
		"DNS has the address":        {inboxtest.Zone{"A inbox.example": "203.0.113.7"}, []string{"198.51.100.9"}, "203.0.113.7", ""},
		"DNS has an IPv6 address":    {inboxtest.Zone{"A inbox.example": "2001:db8::7"}, nil, "", "2001:db8::7"},
		"only the machine knows":     {inboxtest.Zone{}, []string{"10.0.0.4", "fe80::1", "198.51.100.9", "2001:db8::9"}, "198.51.100.9", "2001:db8::9"},
		"DNS has a private address":  {inboxtest.Zone{"A inbox.example": "10.0.0.1"}, []string{"198.51.100.9"}, "198.51.100.9", ""},
		"nobody knows":               {inboxtest.Zone{}, []string{"10.0.0.4", "127.0.0.1"}, "", ""},
		"nobody says of the machine": {inboxtest.Zone{}, nil, "", ""},
	} {
		s := inboxtest.New(t, relay, test.zone)
		if test.machine != nil {
			s.Addresses = func() []net.IP {
				var ips []net.IP
				for _, ip := range test.machine {
					ips = append(ips, net.ParseIP(ip))
				}
				return ips
			}
		}
		if c := checked(t, s, "Server"); c.IPv4 != test.ipv4 || c.IPv6 != test.ipv6 {
			t.Errorf("%s: the record has %q and %q, want %q and %q", name, c.IPv4, c.IPv6, test.ipv4, test.ipv6)
		}
		d, err := s.Domain(t.Context(), person, "INBOX.example")
		if err != nil || d.Name != "inbox.example" {
			t.Errorf("%s: the domain is %v, %v", name, d.Name, err)
		}
	}
}

func checked(t *testing.T, s *inbox.Service, name string) store.Check {
	t.Helper()
	d, err := s.CheckDomain(t.Context(), person, "inbox.example")
	if err != nil {
		t.Fatal(err)
	}
	return named(d, name)
}

func named(d store.Domain, name string) store.Check {
	if at := slices.IndexFunc(d.Checks, func(c store.Check) bool { return c.Name == name }); at >= 0 {
		return d.Checks[at]
	}
	return store.Check{}
}

func TestMailOfADomainWithoutDMARCWaits(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dns := maps.Clone(zone)
	s := inboxtest.New(t, relay, dns)
	i, other := create(t, s, "a"), create(t, s, "b")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	write := func(a inbox.Actor, to ...string) store.Message {
		t.Helper()
		m, err := s.Send(ctx, a, inbox.Draft{Inbox: i.ID, To: to, Subject: "Hello", Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	goes := func(name string, m store.Message) {
		t.Helper()
		if m.Status == store.WaitingApproval {
			t.Errorf("%s waits: %s", name, m.WaitingReason)
		}
	}
	const outside = "ana@example.com"
	goes("mail of a domain never checked", write(agent("send"), outside))
	if c := checked(t, s, "DMARC"); !c.Missing || c.Status != "warn" || c.Expected != declared {
		t.Errorf("the check says %+v", c)
	}
	m := write(agent("send"), other.Address, outside)
	if m.Status != store.WaitingApproval || !strings.Contains(m.WaitingReason, "inbox.example has no DMARC record") || !strings.Contains(m.WaitingReason, declared) || !strings.Contains(m.WaitingReason, "_dmarc.inbox.example") {
		t.Errorf("the message is %s: %q", m.Status, m.WaitingReason)
	}
	if m := write(key(t, s, "send"), outside); m.Status != store.WaitingApproval {
		t.Errorf("the message of a key is %s", m.Status)
	}
	if got, err := s.Approve(ctx, person, m.ID, "", ""); err != nil || got.Status != store.Queued {
		t.Errorf("approved, it is %s, %v", got.Status, err)
	}
	goes("mail of a person", write(person, outside))
	goes("mail to an inbox of the instance", write(agent("send"), other.Address))
	dns["_dmarc.inbox.example"] = inboxtest.Silent
	if c := checked(t, s, "DMARC"); c.Missing || c.Status != "unknown" {
		t.Errorf("without an answer the check says %+v", c)
	}
	goes("mail when DNS did not answer", write(agent("send"), outside))
	dns["_dmarc.inbox.example"] = "v=DMARC1; p=none"
	checked(t, s, "DMARC")
	goes("mail of a domain with a record", write(agent("send"), outside))
}

func TestDMARCOfADomain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, at, record, status, detail string
	}{
		{"a full record", "inbox.example", "v=DMARC1; p=reject; rua=mailto:reports@inbox.example", "ok", ""},
		{"no address for reports", "inbox.example", "v=DMARC1; p=none", "ok", ""},
		{"a policy that does not exist", "inbox.example", "v=DMARC1; p=all", "warn", "cannot read"},
		{"none", "other.example", "v=DMARC1; p=none", "warn", "waits for a person"},
	} {
		s := inboxtest.New(t, relay, inboxtest.Zone{"_dmarc." + tc.at: tc.record})
		if c := checked(t, s, "DMARC"); c.Status != tc.status || !strings.Contains(c.Detail, tc.detail) {
			t.Errorf("%s: %+v", tc.name, c)
		}
	}
	s := inboxtest.New(t, config.Config{Hostname: "agents.inbox.example", Relay: relay.Relay}, inboxtest.Zone{"_dmarc.inbox.example": declared})
	d, err := s.CheckDomain(t.Context(), person, "agents.inbox.example")
	if c := named(d, "DMARC"); err != nil || c.Status != "ok" || c.Host != "TXT _dmarc.inbox.example" || c.Expected != declared {
		t.Errorf("the record of the domain above: %+v, %v", c, err)
	}
}

func TestChecksWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	dns := inboxtest.Zone{"MX inbox.example": "inbox.example.", "A inbox.example": "192.0.2.7", "inbox.example": "v=spf1 ip4:192.0.2.1 -all", "_dmarc.inbox.example": declared}
	s := inboxtest.New(t, relay, dns)
	checked(t, s, "SPF")
	for name := range dns {
		dns[name] = inboxtest.Silent
	}
	d, err := s.CheckDomain(t.Context(), person, "inbox.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Receiving", "Server", "SPF", "DMARC"} {
		if c := named(d, name); c.Status != "ok" || !strings.Contains(c.Detail, "did not answer") {
			t.Errorf("%s forgot what DNS said: %+v", name, c)
		}
	}
	s = inboxtest.New(t, relay, dns)
	if c := checked(t, s, "Receiving"); c.Status != "unknown" {
		t.Errorf("a first check without an answer says %+v", c)
	}
}

func TestDomainsAreCheckedEveryDay(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dns := inboxtest.Zone{"_dmarc.inbox.example": declared}
	s := inboxtest.New(t, relay, dns)
	now := time.Now().UTC().Truncate(time.Millisecond)
	s.Now = func() time.Time { return now }
	at := func() time.Time {
		t.Helper()
		if err := s.CheckDue(ctx, 0); err != nil {
			t.Fatal(err)
		}
		list, err := s.Domains(ctx, person)
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v, %v", list, err)
		}
		return list[0].CheckedAt
	}
	if got := at(); !got.IsZero() {
		t.Errorf("a domain without inboxes was checked at %s", got)
	}
	create(t, s, "a")
	first := now
	step := func(name string, later time.Duration, want bool) {
		t.Helper()
		now = first.Add(later)
		if got := at(); got.Equal(now) != want {
			t.Errorf("%s: checked at %s, now is %s", name, got, now)
		}
	}
	step("at once", 0, true)
	step("23 hours later", 23*time.Hour, false)
	step("a day later", 24*time.Hour, true)
	first = now
	delete(dns, "_dmarc.inbox.example")
	step("the next day", 24*time.Hour, true)
	first = now
	step("half an hour without the record", 30*time.Minute, false)
	step("an hour without the record", time.Hour, true)
}

func TestReverseDNS(t *testing.T) {
	t.Parallel()
	dns := inboxtest.Zone{"A inbox.example": "192.0.2.7", "PTR 192.0.2.7": "host7.provider.example."}
	s, _ := delivering(t, dns)
	if c := checked(t, s, "Reverse DNS"); c.Status != "warn" || c.Host != "PTR 192.0.2.7" || c.Found != "host7.provider.example" {
		t.Errorf("another name: %+v", c)
	}
	dns["PTR 192.0.2.7"] = "Inbox.example."
	if c := checked(t, s, "Reverse DNS"); c.Status != "ok" {
		t.Errorf("the name of the server: %+v", c)
	}
}

func publicKey(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	return "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der)
}

func TestSignatureOfTheRelay(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	dns := inboxtest.Zone{"inbox.example": "v=spf1 ip4:192.0.2.1 -all", "_dmarc.inbox.example": declared, "s1._domainkey.provider.example": publicKey(t, key), "s1._domainkey.inbox.example": publicKey(t, key)}
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{Relay: r.Config()}, dns)
	if c := checked(t, s, "DKIM"); c.Status != "unknown" {
		t.Errorf("before a test: %+v", c)
	}
	for _, tc := range []struct{ signer, status, says string }{
		{"provider.example", "warn", "of provider.example and not of inbox.example"},
		{"", "warn", "no DKIM signature"},
		{"inbox.example", "ok", ""},
	} {
		if _, err := s.TestSending(ctx, person, "", ""); err != nil {
			t.Fatal(err)
		}
		m := r.Sent()[len(r.Sent())-1]
		raw := []byte(m.Raw)
		if tc.signer != "" {
			if raw, err = transport.Sign(strings.NewReader(m.Raw), tc.signer, "s1", key); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Receive(ctx, inbox.Envelope{Envelope: mailauth.Envelope{IP: good, From: m.From}, To: m.To}, strings.NewReader(string(raw))); err != nil {
			t.Fatal(err)
		}
		v, err := s.Sending(ctx, person)
		if err != nil || v.Test.Authentication.Result != "pass" || (v.Test.Warning == "") != (tc.says == "") || !strings.Contains(v.Test.Warning, tc.says) {
			t.Errorf("signed by %q: %+v, %v", tc.signer, v.Test, err)
		}
		list, err := s.Domains(ctx, person)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []store.Check{named(list[0], "DKIM"), checked(t, s, "DKIM")} {
			if c.Status != tc.status || !strings.Contains(c.Detail, tc.says) {
				t.Errorf("signed by %q, the domain says %+v", tc.signer, c)
			}
		}
	}
}

// delivering answers a service that delivers its mail itself, all of it to
// one server.
func delivering(t *testing.T, dns inboxtest.Zone) (*inbox.Service, *carriertest.MX) {
	t.Helper()
	mx := carriertest.NewMX(t)
	s := inboxtest.New(t, config.Config{Relay: &config.Relay{Direct: true}}, dns)
	s.Direct = transport.Direct{
		Resolver: carriertest.Resolver{IP: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("192.0.2.1")}}},
		Dialer:   carrier.Dialer{HELO: "inbox.example", DialContext: mx.Dial}, Allowed: carriertest.AnyDestination,
	}
	return s, mx
}
