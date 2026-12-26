package inbox_test

import (
	"crypto/x509"
	"encoding/base64"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/afluem/carrier/carriertest"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

var selected = regexp.MustCompile(`\bs=([^;\s]+)`)

func signsWith(t *testing.T, s *inbox.Service, mx *carriertest.MX) string {
	t.Helper()
	if _, err := s.Submit(t.Context(), "a@inbox.example", []string{"ana@example.com"}, strings.NewReader("From: a@inbox.example\r\nSubject: x\r\n\r\nhi\r\n")); err != nil {
		t.Fatal(err)
	}
	sent := mx.Messages()
	if got := selected.FindStringSubmatch(sent[len(sent)-1]); got != nil {
		return got[1]
	}
	return ""
}

func TestNewKeyOfADomain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dns := inboxtest.Zone{}
	s, mx := delivering(t, dns)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	dns["inbox._domainkey.inbox.example"] = checked(t, s, "DKIM").Expected
	if c := checked(t, s, "DKIM"); c.Status != "ok" {
		t.Errorf("the first key: %+v", c)
	}
	d, err := s.NewKey(ctx, person, "inbox.example")
	if err != nil {
		t.Fatal(err)
	}
	keys := s.SigningKeys(d)
	if keys.Selector != "inbox" || keys.Next == nil || keys.Next.Selector != "inbox-20261225" || keys.Next.Host != "TXT inbox-20261225._domainkey.inbox.example" {
		t.Fatalf("got %+v", keys)
	}
	if der, err := base64.StdEncoding.DecodeString(d.Signing.Next.Sealed); err != nil || len(der) == 0 {
		t.Errorf("the stored key: %v", err)
	} else if _, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		t.Error("the stored key is not sealed")
	}
	if _, err := s.NewKey(ctx, person, "inbox.example"); code(err) != "key_pending" {
		t.Errorf("a second one: %v", err)
	}
	turn := func(want string) *inbox.DomainKeys {
		t.Helper()
		d, err := s.CheckDomain(ctx, person, "inbox.example")
		if err != nil {
			t.Fatal(err)
		}
		if got := signsWith(t, s, mx); got != want || named(d, "DKIM").Status != "ok" || !strings.Contains(named(d, "DKIM").Host, " "+want+"._domainkey.") {
			t.Errorf("signs with %s, want %s, and the check says %+v", got, want, named(d, "DKIM"))
		}
		return s.SigningKeys(d)
	}
	turn("inbox")
	dns["inbox-20261225._domainkey.inbox.example"] = "v=DKIM1; k=rsa; p=AAAA"
	turn("inbox")
	dns["inbox-20261225._domainkey.inbox.example"] = inboxtest.Silent
	turn("inbox")
	dns["inbox-20261225._domainkey.inbox.example"] = strings.Replace(keys.Next.Record, "; ", ";", 1)
	if got := signsWith(t, s, mx); got != "inbox" {
		t.Errorf("signs with %s before a check of DNS", got)
	}
	keys = turn("inbox-20261225")
	if keys.Next != nil || len(keys.Old) != 1 || keys.Old[0].Selector != "inbox" || !keys.Old[0].RemovableAt.Equal(now.Add(7*24*time.Hour)) {
		t.Errorf("after the change: %+v", keys)
	}
	s = restarted(t, s, s.Key)
	again, mx := delivering(t, dns)
	s.Direct, s.Now = again.Direct, func() time.Time { return now }
	if keys = turn("inbox-20261225"); len(keys.Old) != 1 {
		t.Errorf("after a restart: %+v", keys)
	}
	delete(dns, "inbox._domainkey.inbox.example")
	if keys = turn("inbox-20261225"); len(keys.Old) != 0 {
		t.Errorf("without the old record: %+v", keys)
	}
	if d, err = s.NewKey(ctx, person, "inbox.example"); err != nil || s.SigningKeys(d).Next.Selector != "inbox-20261225-2" {
		t.Errorf("another key on the same day: %+v, %v", s.SigningKeys(d), err)
	}
	if err := s.CancelKey(ctx, person, "inbox.example"); err != nil {
		t.Error(err)
	}
	if err := s.CancelKey(ctx, person, "inbox.example"); code(err) != "not_found" {
		t.Errorf("canceled twice: %v", err)
	}
	turn("inbox-20261225")
}

func TestPendingKeyIsLookedForSoon(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dns := inboxtest.Zone{}
	s, mx := delivering(t, dns)
	now := time.Now().UTC().Truncate(time.Millisecond)
	s.Now = func() time.Time { return now }
	checked(t, s, "DKIM")
	d, err := s.NewKey(ctx, person, "inbox.example")
	if err != nil {
		t.Fatal(err)
	}
	n := s.SigningKeys(d).Next
	dns[strings.TrimPrefix(n.Host, "TXT ")] = n.Record
	for _, step := range []struct {
		later time.Duration
		want  string
	}{{9 * time.Minute, "inbox"}, {time.Minute, n.Selector}} {
		now = now.Add(step.later)
		if err := s.CheckDue(ctx, 0); err != nil {
			t.Fatal(err)
		}
		if got := signsWith(t, s, mx); got != step.want {
			t.Errorf("signs with %s, want %s", got, step.want)
		}
	}
	log, err := s.Activity(ctx, person, "", 0, 10)
	if err != nil || log[0].Action != "domain.key_used" || log[0].ActorKind != inbox.System {
		t.Errorf("the activity has %+v, %v", log[0], err)
	}
}

func TestWhoMakesAKey(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _ := delivering(t, inboxtest.Zone{})
	if _, err := s.NewKey(ctx, agent("manage"), "inbox.example"); code(err) != "person_required" {
		t.Errorf("an agent: %v", err)
	}
	if err := s.CancelKey(ctx, agent("manage"), "inbox.example"); code(err) != "person_required" {
		t.Errorf("an agent cancels: %v", err)
	}
	approver, _ := inboxtest.Join(t, s, "bia@example.com", store.RoleApprover)
	if _, err := s.NewKey(ctx, approver, "inbox.example"); code(err) != "role_required" {
		t.Errorf("an approver: %v", err)
	}
	if _, err := s.NewKey(ctx, person, "other.example"); code(err) != "not_found" {
		t.Errorf("another domain: %v", err)
	}
	ana, _ := inboxtest.Join(t, s, "ana.admin@example.com", store.RoleAdmin)
	s.Now = func() time.Time { return time.Now().Add(inbox.ProofLasts + time.Minute) }
	if _, err := s.NewKey(ctx, ana, "inbox.example"); code(err) != "proof_required" {
		t.Errorf("a while after the login: %v", err)
	}
	relayed := inboxtest.New(t, relay, zone)
	d, err := relayed.NewKey(ctx, person, "inbox.example")
	if code(err) != "not_direct" || relayed.SigningKeys(d) != nil {
		t.Errorf("with a relay: %v", err)
	}
}
