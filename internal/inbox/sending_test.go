package inbox_test

import (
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

func chosen(r *inboxtest.Relay, password *string) inbox.NewSending {
	return inbox.NewSending{Service: "ses", Host: "127.0.0.1", Port: r.Port, Security: config.NoTLS, Username: inboxtest.Login, Password: password}
}

func restarted(t *testing.T, s *inbox.Service, key []byte) *inbox.Service {
	t.Helper()
	again := inbox.New(s.DB, s.Blobs, s.Config, s.Mail, key, s.Log)
	if _, err := again.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return again
}

func TestSetSending(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{}, zone)
	if _, err := s.SetSending(ctx, agent("manage"), chosen(r, new(inboxtest.Login))); code(err) != "person_required" {
		t.Errorf("an agent chose the relay: %v", err)
	}
	if _, err := s.SetSending(ctx, person, chosen(r, new("wrong"))); code(err) != "relay_refused" || !strings.Contains(err.Error(), "password") || s.Relay() != nil {
		t.Errorf("a wrong password: %v, relay %v", err, s.Relay())
	}
	got, err := s.SetSending(ctx, person, chosen(r, new(inboxtest.Login)))
	if err != nil || got.Service != "ses" || got.Relay.Password != inboxtest.Login {
		t.Fatalf("got %+v, %v", got, err)
	}
	text, err := store.Setting(ctx, s.DB.Read(), "sending")
	if err != nil || text == "" || strings.Contains(text, inboxtest.Login) {
		t.Errorf("stored %s, %v; want no trace of the password", text, err)
	}
	if _, err := s.SetSending(ctx, person, chosen(r, nil)); err != nil {
		t.Errorf("the same server without the password again: %v", err)
	}
	elsewhere := chosen(r, nil)
	elsewhere.Host = "localhost"
	if _, err := s.SetSending(ctx, person, elsewhere); code(err) != "invalid" {
		t.Errorf("the stored password went to another server: %v", err)
	}
	if got := restarted(t, s, s.Key).Relay(); got == nil || *got != *s.Relay() {
		t.Errorf("after a restart: %+v", got)
	}
	other := restarted(t, s, []byte(strings.Repeat("x", 32)))
	if v, err := other.Sending(ctx, person); err != nil || v.Relay != nil || !strings.Contains(v.Problem, "enter it again") {
		t.Errorf("with another key: %+v, %v", v, err)
	}
	if err := s.StopSending(ctx, person); err != nil || s.Relay() != nil || restarted(t, s, s.Key).Relay() != nil {
		t.Errorf("after turning it off: %v, %v", s.Relay(), err)
	}
}

func TestSendingFixedByTheEnvironment(t *testing.T) {
	t.Parallel()
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{Relay: r.Config()}, zone)
	if _, err := s.SetSending(t.Context(), person, chosen(r, new(inboxtest.Login))); code(err) != "set_by_environment" {
		t.Errorf("changed: %v", err)
	}
	if err := s.StopSending(t.Context(), person); code(err) != "set_by_environment" || s.Relay() == nil {
		t.Errorf("turned off: %v", err)
	}
}

func TestSendingTestComesBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{Relay: r.Config()}, inboxtest.Zone{"inbox.example": "v=spf1 ip4:192.0.2.1 -all"})
	sent, err := s.TestSending(ctx, person, "", "")
	if err != nil || !sent.Returns || sent.Reply != "queued" || len(r.Sent()) != 1 {
		t.Fatalf("got %+v, %v", sent, err)
	}
	m := r.Sent()[0]
	if !s.Expects(m.To[0]) || s.Expects("test+guess@inbox.example") {
		t.Errorf("expects %s: %v", m.To[0], s.Expects(m.To[0]))
	}
	ids, err := s.Receive(ctx, inbox.Envelope{Envelope: mailauth.Envelope{IP: good, From: m.From}, To: m.To}, strings.NewReader(m.Raw))
	if err != nil || len(ids) != 0 {
		t.Errorf("the test became %v, %v", ids, err)
	}
	v, err := s.Sending(ctx, person)
	if err != nil || v.Test == nil || v.Test.ArrivedAt.IsZero() || v.Test.Authentication.Result != "pass" {
		t.Errorf("after it came back: %+v, %v", v.Test, err)
	}
	s.Now = func() time.Time { return time.Now().Add(time.Hour) }
	if s.Expects(m.To[0]) {
		t.Error("it still expects the test an hour later")
	}
}

func TestSendingDirect(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	mx := carriertest.NewMX(t)
	s := inboxtest.New(t, config.Config{}, zone)
	s.Direct = transport.Direct{Resolver: carriertest.Resolver{}, Dialer: carrier.Dialer{HELO: "inbox.example", DialContext: mx.Dial}}
	if _, err := s.SetSending(ctx, person, inbox.NewSending{Direct: true}); code(err) != "relay_refused" {
		t.Errorf("without a way out: %v", err)
	}
	local := inboxtest.New(t, config.Config{Hostname: config.Local}, zone)
	if _, err := local.SetSending(ctx, person, inbox.NewSending{Direct: true}); code(err) != "no_hostname" {
		t.Errorf("on localhost: %v", err)
	}
	if err := s.DB.Write(ctx, func(q store.Q) error { return store.SetSetting(ctx, q, "sending", `{"direct":true}`) }); err != nil {
		t.Fatal(err)
	}
	s = restarted(t, s, s.Key)
	record := func(s *inbox.Service) string {
		d, err := s.CheckDomain(ctx, person, "inbox.example")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range d.Checks {
			if c.Name == "DKIM" {
				return c.Expected
			}
		}
		return ""
	}
	first := record(s)
	if !strings.HasPrefix(first, "v=DKIM1; k=rsa; p=") || record(restarted(t, s, s.Key)) != first {
		t.Errorf("the key is %q and changes with a restart", first)
	}
}

func TestAnswersFindTheirThread(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	sent, err := s.Send(ctx, person, inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, Subject: "Hello", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	sent.Status, sent.SentAt, sent.Relayed = store.Sent, s.Now(), []string{"0100018f7a3b2c1d-000000"}
	if err := s.Record(ctx, sent, "", inbox.Attempt{}); err != nil {
		t.Fatal(err)
	}
	answer := func(from, names, subject string, ip bool) store.Message {
		l := letter{from: from, references: names, id: id(from, names, subject)}
		if !ip {
			l.ip = bad
		}
		raw := "From: " + from + "\r\nTo: " + i.Address + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + l.id + ">\r\nIn-Reply-To: <" + names + ">\r\n\r\nyes\r\n"
		at := good
		if !ip {
			at = bad
		}
		ids, err := s.Receive(ctx, inbox.Envelope{Envelope: mailauth.Envelope{IP: at, From: from}, To: []string{i.Address}}, strings.NewReader(raw))
		if err != nil || len(ids) != 1 {
			t.Fatalf("received %v, %v", ids, err)
		}
		m, err := s.Get(ctx, person, ids[0])
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, tc := range []struct {
		name, from, names, subject string
		verified, joins            bool
	}{
		{"the id the relay gave", "ana@example.com", "0100018f7a3b2c1d-000000@email.example.net", "Other", true, true},
		{"an unknown id and the subject", "ana@example.com", "unknown@relay.example", "Re: hello", true, true},
		{"an unknown id and another subject", "ana@example.com", "unknown@relay.example", "Re: Prices", true, false},
		{"a subject without Re", "ana@example.com", "unknown@relay.example", "Hello", true, false},
		{"someone it did not write to", "bia@example.com", "unknown@relay.example", "Re: Hello", true, false},
		{"a sender nobody can verify", "ana@example.com", "unknown@relay.example", "AW: Hello", false, false},
	} {
		m := answer(tc.from, tc.names, tc.subject, tc.verified)
		if joins := m.ThreadID == sent.ThreadID; joins != tc.joins || (m.Status == store.Received) != tc.joins {
			t.Errorf("%s: joins %v and is %s", tc.name, joins, m.Status)
		}
	}
}

func id(parts ...string) string {
	return strings.NewReplacer("@", ".", " ", ".", ":", "").Replace(strings.Join(parts, "-")) + "@test"
}

func TestMailHandedIn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, inboxtest.Zone{"MX inbox.example": "route1.mx.cloudflare.net.", "A inbox.example": "192.0.2.7"})
	i := create(t, s, "a")
	receiving := func() store.Check {
		d, err := s.CheckDomain(ctx, person, "inbox.example")
		if err != nil || len(d.Checks) == 0 {
			t.Fatalf("%+v, %v", d, err)
		}
		return d.Checks[0]
	}
	if c := receiving(); c.Status != "fail" || !strings.Contains(c.Detail, "Worker") {
		t.Errorf("before: %+v", c)
	}
	if _, err := s.Receive(ctx, inbox.Envelope{To: []string{i.Address}, Handed: true}, strings.NewReader("From: ana@example.com\r\n\r\nhi\r\n")); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Domains(ctx, person); err != nil || d[0].Checks[0].Status != "ok" {
		t.Errorf("once mail came: %+v, %v", d, err)
	}
	if c := receiving(); c.Status != "ok" {
		t.Errorf("checked again: %+v", c)
	}
}
