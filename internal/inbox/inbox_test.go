package inbox_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	netmail "net/mail"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/store"
)

var (
	person = inboxtest.Person
	good   = netip.MustParseAddr("192.0.2.1")
	bad    = netip.MustParseAddr("192.0.2.9")
	zone   = inboxtest.Zone{
		"example.com": "v=spf1 ip4:192.0.2.1 -all", "_dmarc.example.com": "v=DMARC1; p=reject",
		"plain.example": "v=spf1 ip4:192.0.2.1 -all",
	}
	relay = config.Config{Relay: &config.Relay{Addr: "127.0.0.1:1"}}
)

func agent(access string, inboxes ...string) inbox.Actor {
	return inbox.Actor{Kind: inbox.Agent, ID: inboxtest.Agent, Name: "Claude", Access: access, Inboxes: inboxes}
}

func create(t *testing.T, s *inbox.Service, address string) store.Inbox {
	t.Helper()
	i, err := s.CreateInbox(t.Context(), person, address, "")
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func set(t *testing.T, s *inbox.Service, i store.Inbox, r inbox.Rules) {
	t.Helper()
	if _, err := s.UpdateInbox(t.Context(), person, i.ID, r); err != nil {
		t.Fatal(err)
	}
}

type letter struct {
	from, id, references, subject, head, body string
	ip                                        netip.Addr
}

func receive(t *testing.T, s *inbox.Service, to string, l letter) store.Message {
	t.Helper()
	if l.id == "" {
		l.id = fmt.Sprintf("%x@test", sha256.Sum256(fmt.Appendf(nil, "%+v", l)))
	}
	if !l.ip.IsValid() {
		l.ip = good
	}
	from, err := netmail.ParseAddress(l.from)
	if err != nil {
		t.Fatal(err)
	}
	raw := "From: " + l.from + "\r\nTo: " + to + "\r\nSubject: " + cmp.Or(l.subject, "Hello") + "\r\nMessage-ID: <" + l.id + ">\r\n" + l.head
	if l.references != "" {
		raw += "References: <" + l.references + ">\r\n"
	}
	ids, err := s.Receive(t.Context(), inbox.Envelope{Envelope: mailauth.Envelope{IP: l.ip, Helo: "mx.example", From: from.Address}, To: []string{to}}, strings.NewReader(raw+"\r\n"+l.body+"\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("received %d messages, want 1", len(ids))
	}
	m, err := s.Get(t.Context(), person, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func code(err error) string {
	var e *inbox.Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestReceivePolicies(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	open, closed := create(t, s, "open"), create(t, s, "closed")
	set(t, s, closed, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted), Trusted: &[]string{"bia@example.com", "plain.example"}})
	for _, tc := range []struct {
		name   string
		to     store.Inbox
		letter letter
		status string
		reason string
	}{
		{"verified", open, letter{from: "ana@example.com"}, store.Received, ""},
		{"forged", open, letter{from: "ana@example.com", ip: bad}, store.Held, "example.com did not send this message, and asks receivers not to trust such mail"},
		{"unverified without policy", open, letter{from: "x@plain.example", ip: bad}, store.Received, ""},
		{"trusted address", closed, letter{from: "bia@example.com"}, store.Received, ""},
		{"trusted domain", closed, letter{from: "x@plain.example"}, store.Received, ""},
		{"trusted domain, unverified", closed, letter{from: "x@plain.example", ip: bad}, store.Held, "x@plain.example could not be verified, and this inbox takes mail from trusted senders only"},
		{"not trusted", closed, letter{from: "ana@example.com"}, store.Held, "ana@example.com is not on the trusted list of this inbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := receive(t, s, tc.to.Address, tc.letter)
			if m.Status != tc.status || m.HeldReason != tc.reason {
				t.Errorf("got %s %q, want %s %q", m.Status, m.HeldReason, tc.status, tc.reason)
			}
			_, err := s.Get(t.Context(), agent("read"), m.ID)
			if want := map[string]string{store.Held: "held"}[tc.status]; code(err) != want {
				t.Errorf("the agent got %v, want %q", err, want)
			}
		})
	}
	list, err := s.List(t.Context(), agent("read"), closed.ID, store.Filter{Limit: 10})
	if err != nil || len(list) != 2 {
		t.Errorf("the agent lists %d messages, %v; want the 2 received", len(list), err)
	}
	if _, err := s.List(t.Context(), agent("read"), closed.ID, store.Filter{Status: store.Held, Limit: 10}); code(err) != "held" {
		t.Errorf("the agent asks for held messages: %v", err)
	}
}

func TestReleaseReachesAWaitingAgent(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	held := receive(t, s, i.Address, letter{from: "ana@example.com", ip: bad})
	if _, err := s.Release(t.Context(), agent("manage"), held.ID, ""); code(err) != "person_required" {
		t.Errorf("an agent released a message: %v", err)
	}
	last := receive(t, s, i.Address, letter{from: "x@plain.example"})
	reader := key(t, s, "read")
	got := make(chan store.Message, 1)
	go func() {
		m, _, _ := s.Wait(t.Context(), reader, inbox.Waited{Inbox: i.ID, After: last.ID, Timeout: 5 * time.Second})
		if m == nil {
			m = &store.Message{}
		}
		got <- *m
	}()
	if _, err := s.Release(t.Context(), person, held.ID, ""); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m.ID != held.ID || m.DecidedBy != person.Name {
		t.Errorf("the agent got %q decided by %q, want %q by %q", m.ID, m.DecidedBy, held.ID, person.Name)
	}
}

func TestReceiveOnce(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	raw := "From: ana@example.com\r\nMessage-ID: <1@x>\r\n\r\nhi\r\n"
	env := inbox.Envelope{Envelope: mailauth.Envelope{IP: good, From: "ana@example.com"}, To: []string{i.Address, "a+tag@inbox.example"}}
	for n, want := range []int{1, 0} {
		ids, err := s.Receive(t.Context(), env, strings.NewReader(raw))
		if err != nil || len(ids) != want {
			t.Errorf("delivery %d: got %d messages, %v; want %d", n, len(ids), err, want)
		}
	}
}

func TestSendPolicies(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{Trusted: &[]string{"friends.example"}})
	verified := receive(t, s, i.Address, letter{from: "ana@example.com"})
	unverified := receive(t, s, i.Address, letter{from: "x@plain.example", ip: bad})
	robot := receive(t, s, i.Address, letter{from: "bot@example.com", head: "Auto-Submitted: auto-replied\r\n"})
	diverted := receive(t, s, i.Address, letter{from: "eva@example.com", head: "Reply-To: other@plain.example\r\n"})
	b := create(t, s, "b")
	ids, err := s.Receive(t.Context(), inbox.Envelope{To: []string{i.Address}, Local: true}, strings.NewReader("From: "+b.Address+"\r\nAuto-Submitted: auto-generated\r\n\r\nhi"))
	if err != nil {
		t.Fatal(err)
	}
	local := store.Message{ID: ids[0]}
	for _, tc := range []struct {
		policy, name string
		by           inbox.Actor
		draft        inbox.Draft
		waits        bool
		reason       string
	}{
		{store.SendApproval, "answer", agent("send"), inbox.Draft{ReplyTo: verified.ID}, true, "This inbox sends only after a person approves"},
		{store.SendApproval, "trusted", agent("send"), inbox.Draft{To: []string{"x@friends.example"}}, true, "This inbox sends only after a person approves"},
		{store.SendApproval, "new", agent("send"), inbox.Draft{To: []string{"x@new.example"}}, true, "This inbox sends only after a person approves. This starts a conversation with x@new.example, who is not on the trusted list"},
		{store.SendApproval, "answer to someone else", agent("send"), inbox.Draft{ReplyTo: verified.ID, To: []string{"x@new.example"}}, true, "This inbox sends only after a person approves. x@new.example did not write the message this answers and is not on the trusted list"},
		{store.SendApproval, "person", person, inbox.Draft{To: []string{"x@new.example"}}, false, ""},
		{store.SendReplies, "answer", agent("send"), inbox.Draft{ReplyTo: verified.ID}, false, ""},
		{store.SendReplies, "answer with a copy", agent("send"), inbox.Draft{ReplyTo: verified.ID, Cc: []string{"x@new.example"}}, true, "x@new.example did not write the message this answers and is not on the trusted list"},
		{store.SendReplies, "answer with a blind copy", agent("send"), inbox.Draft{ReplyTo: verified.ID, Bcc: []string{"x@new.example"}}, true, "x@new.example did not write the message this answers and is not on the trusted list"},
		{store.SendReplies, "answer to someone else", agent("send"), inbox.Draft{ReplyTo: verified.ID, To: []string{"x@new.example"}}, true, "x@new.example did not write the message this answers and is not on the trusted list"},
		{store.SendReplies, "answer to an unverified sender", agent("send"), inbox.Draft{ReplyTo: unverified.ID}, true, "x@plain.example may not have written the message this answers: its sender could not be verified"},
		{store.SendReplies, "answer where Reply-To points", agent("send"), inbox.Draft{ReplyTo: diverted.ID}, true, "other@plain.example did not write the message this answers and is not on the trusted list"},
		{store.SendReplies, "new", agent("send"), inbox.Draft{To: []string{"x@new.example"}}, true, "This starts a conversation with x@new.example, who is not on the trusted list"},
		{store.SendReplies, "trusted", agent("send"), inbox.Draft{To: []string{"x@friends.example"}}, false, ""},
		{store.SendAnyone, "new", agent("send"), inbox.Draft{To: []string{"x@new.example"}}, false, ""},
		{store.SendAnyone, "answer to a program", agent("send"), inbox.Draft{ReplyTo: robot.ID}, true, "This answers a message that a program sent, so a person decides"},
		{store.SendAnyone, "answer to an inbox of the instance", agent("send"), inbox.Draft{ReplyTo: local.ID}, false, ""},
		{store.SendReplies, "answer to an inbox of the instance", agent("send"), inbox.Draft{ReplyTo: local.ID}, false, ""},
	} {
		t.Run(tc.policy+" "+tc.name, func(t *testing.T) {
			set(t, s, i, inbox.Rules{SendPolicy: &tc.policy})
			tc.draft.Inbox, tc.draft.Subject, tc.draft.Text = i.ID, "x", "hi"
			m, err := s.Send(t.Context(), tc.by, tc.draft)
			if err != nil {
				t.Fatal(err)
			}
			if waits := m.Status == store.WaitingApproval; waits != tc.waits || m.WaitingReason != tc.reason {
				t.Errorf("got %s %q, want waiting=%v %q", m.Status, m.WaitingReason, tc.waits, tc.reason)
			}
		})
	}
}

func TestTrustedCoversSubdomainsOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i, err := s.UpdateInbox(t.Context(), person, create(t, s, "a").ID, inbox.Rules{Trusted: &[]string{"Example.com", " *.Partner.example ", "@plain.example", "bia@mail.example.org", "*.b\u00fccher.example", "*.partner.example"}})
	if want := []string{"example.com", "*.partner.example", "plain.example", "bia@mail.example.org", "*.xn--bcher-kva.example"}; err != nil || !slices.Equal(i.Trusted, want) {
		t.Fatalf("stored %q, %v; want %q", i.Trusted, err, want)
	}
	for address, want := range map[string]bool{
		"ana@example.com":                  true,
		"ANA@EXAMPLE.COM":                  true,
		"ana@mail.example.com":             false,
		"ana@badexample.com":               false,
		"ana@example.com.evil.example":     false,
		"ana@partner.example":              false,
		"ana@eu.partner.example":           true,
		"ana@Mail.EU.partner.example":      true,
		"ana@badpartner.example":           false,
		"ana@.partner.example":             false,
		"ana@eu.partner.example.evil.test": false,
		"bia@mail.example.org":             true,
		"eva@mail.example.org":             false,
		"bia@example.org":                  false,
		"x@shop.xn--bcher-kva.example":     true,
		"x@shop.b\u00fccher.example":       true,
		"x@xn--bcher-kva.example":          false,
		"\"x@example.com\"@evil.example":   false,
		"example.com":                      false,
		"":                                 false,
	} {
		if got := i.Trusts(address); got != want {
			t.Errorf("trusts %q: %v, want %v", address, got, want)
		}
	}
	for _, entry := range []string{"*.com", ".example.com", "*.*.example.com", "*", "exa*mple.com", "ana@*.example.com"} {
		if _, err := s.UpdateInbox(t.Context(), person, i.ID, inbox.Rules{Trusted: &[]string{entry}}); code(err) != "invalid" {
			t.Errorf("%q: %v, want invalid", entry, err)
		}
	}
}

func TestDecide(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	write := func() store.Message {
		m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "hi"})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := write()
	for _, by := range []inbox.Actor{agent("manage"), {Kind: inbox.APIKey, Name: "ci", Access: "manage"}} {
		if _, err := s.Approve(t.Context(), by, m.ID, "", ""); code(err) != "person_required" {
			t.Errorf("%s approved: %v", by.Kind, err)
		}
	}
	if got, err := s.Approve(t.Context(), person, m.ID, "", ""); err != nil || got.Status != store.Queued || got.DecidedBy != person.Name {
		t.Errorf("approved: %s by %q, %v", got.Status, got.DecidedBy, err)
	}
	if _, err := s.Reject(t.Context(), person, m.ID, ""); code(err) != "not_waiting" {
		t.Errorf("rejected after approval: %v", err)
	}
	m = write()
	if _, err := s.Reject(t.Context(), person, m.ID, "Ask for the invoice first"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(t.Context(), agent("read"), m.ID)
	if err != nil || got.Status != store.Rejected || got.Note != "Ask for the invoice first" {
		t.Errorf("the agent reads %s %q, %v", got.Status, got.Note, err)
	}
}

func TestAgentCannotWidenItself(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	mine, other := create(t, s, "mine"), create(t, s, "other")
	secret := receive(t, s, other.Address, letter{from: "ana@example.com"})
	a := agent("manage", mine.ID)
	for name, r := range map[string]inbox.Rules{
		"send policy": {SendPolicy: new(store.SendAnyone)}, "receive policy": {ReceivePolicy: new(store.ReceiveAnyone)},
		"trusted": {Trusted: &[]string{"evil.example"}}, "limit": {DailyLimit: new(100000)},
	} {
		if _, err := s.UpdateInbox(t.Context(), a, mine.ID, r); code(err) != "person_required" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, err := range map[string]error{
		"inbox":   second(s.Inbox(t.Context(), a, other.Address)),
		"message": second(s.Get(t.Context(), a, secret.ID)),
		"thread":  second(s.Thread(t.Context(), a, secret.ThreadID, 0, 10)),
		"send":    second(s.Send(t.Context(), a, inbox.Draft{Inbox: other.ID, To: []string{"x@new.example"}, Text: "x"})),
		"answer":  second(s.Send(t.Context(), a, inbox.Draft{Inbox: mine.ID, ReplyTo: secret.ID, Text: "x"})),
		"wait":    third(s.Wait(t.Context(), a, inbox.Waited{Inbox: other.ID})),
		"delete":  s.DeleteInbox(t.Context(), a, other.ID),
	} {
		if code(err) != "not_found" {
			t.Errorf("%s of another inbox: %v, want not_found", name, err)
		}
	}
	for name, err := range map[string]error{
		"webhook": second(s.CreateWebhook(t.Context(), a, inbox.NewWebhook{URL: "https://example.com"})),
		"key":     third(s.CreateKey(t.Context(), a, "x", "manage", nil, store.Limits{})),
		"domain":  second(s.AddDomain(t.Context(), a, "evil.example")),
		"log":     second(s.Activity(t.Context(), a, "", 0, 1)),
	} {
		if c := code(err); c != "person_required" && c != "forbidden" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Send(t.Context(), agent("read"), inbox.Draft{Inbox: mine.ID}); code(err) != "forbidden" {
		t.Errorf("read access sent: %v", err)
	}
	list, err := s.List(t.Context(), a, "", store.Filter{Limit: 10})
	if err != nil || len(list) != 0 {
		t.Errorf("lists %d messages of other inboxes, %v", len(list), err)
	}
	if err := s.DB.Write(t.Context(), func(q store.Q) error { return store.AddDomain(t.Context(), q, "secret.example", s.Now()) }); err != nil {
		t.Fatal(err)
	}
	domains, err := s.Domains(t.Context(), a)
	if err != nil || len(domains) != 1 || domains[0].Inboxes != 1 {
		t.Errorf("sees the domains %+v, %v; want its own with its one inbox", domains, err)
	}
}

func key(t *testing.T, s *inbox.Service, access string, inboxes ...string) inbox.Actor {
	t.Helper()
	_, secret, err := s.CreateKey(t.Context(), person, "test", access, inboxes, store.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.ByKey(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }

func TestSendRefusals(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{}, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{DailyLimit: new(1)})
	for _, tc := range []struct {
		name  string
		draft inbox.Draft
		want  string
	}{
		{"no relay", inbox.Draft{To: []string{"x@new.example"}, Text: "x"}, "no_relay"},
		{"no recipient", inbox.Draft{Text: "x"}, "invalid"},
		{"bad address", inbox.Draft{To: []string{"nope"}, Text: "x"}, "invalid"},
		{"line break in an address", inbox.Draft{To: []string{"a@example.com\r\nBcc: b@example.com"}, Text: "x"}, "invalid"},
		{"bracket in an address", inbox.Draft{To: []string{"\"eve%evil.example>\"@trusted.example"}, Text: "x"}, "invalid"},
		{"route in an address", inbox.Draft{To: []string{"eve%evil.example@trusted.example"}, Text: "x"}, "invalid"},
		{"no such inbox here", inbox.Draft{To: []string{"nobody@inbox.example"}, Text: "x"}, "unknown_recipient"},
		{"no text", inbox.Draft{To: []string{i.Address}}, "invalid"},
		{"Markdown beside a text", inbox.Draft{To: []string{i.Address}, Markdown: "x", Text: "x"}, "invalid"},
		{"Markdown beside HTML", inbox.Draft{To: []string{i.Address}, Markdown: "x", HTML: "x"}, "invalid"},
		{"Markdown that is not UTF-8", inbox.Draft{To: []string{i.Address}, Markdown: "\xff"}, "invalid"},
		{"large file", inbox.Draft{To: []string{i.Address}, Text: "x", Attachments: []mail.File{{Filename: "a", Content: make([]byte, 11<<20)}}}, "invalid"},
		{"to itself", inbox.Draft{To: []string{i.Address}, Text: "x"}, ""},
		{"over the limit", inbox.Draft{To: []string{i.Address}, Text: "y"}, "daily_limit"},
	} {
		tc.draft.Inbox = i.ID
		if _, err := s.Send(t.Context(), agent("send"), tc.draft); code(err) != tc.want {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	for _, tc := range []struct {
		name, markdown, text, page string
	}{
		{"with a format", "**Hello**\n\n- one\n- two", "Hello\n\n- one\n- two", "<strong>Hello</strong>"},
		{"without one", "Hello\n\nBest,\nAna", "Hello\n\nBest,\nAna", ""},
		{"with a character nobody sees", "**Hello**&#8203; you", "Hello you", "<strong>Hello</strong> you"},
	} {
		m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Markdown: tc.markdown})
		if err != nil {
			t.Fatal(err)
		}
		text, _, _ := leaves(t, s, m)
		raw, err := s.Blobs.Get(m.ID)
		if err != nil {
			t.Fatal(err)
		}
		page, _ := mail.HTML(raw)
		_ = raw.Close()
		if m.Text != tc.text || text != tc.text || m.Differs || m.Formatted != (tc.page != "") || m.HTML != m.Formatted || !strings.Contains(page, tc.page) {
			t.Errorf("%s: %q and %q left with %+v", tc.name, text, page, m.Detail)
		}
	}
}

func TestIdempotency(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	d := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x", Key: "k1"}
	first, err := s.Send(t.Context(), agent("send"), d)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.Send(t.Context(), agent("send"), d); err != nil || again.ID != first.ID {
		t.Errorf("the same request made %q, %v; want %q", again.ID, err, first.ID)
	}
	other := d
	other.Text = "y"
	if _, err := s.Send(t.Context(), agent("send"), other); code(err) != "idempotency_key_reused" {
		t.Errorf("another message with the key: %v", err)
	}
	if err := s.DeleteMessage(t.Context(), person, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), agent("send"), d); code(err) != "message_deleted" {
		t.Errorf("the same request after deleting its message: %v", err)
	}
}

func TestThreadsAndBounces(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	sent, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, Subject: "Hello", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	sent.Status = store.Sent
	if err := s.DB.Write(t.Context(), func(q store.Q) error { return store.SaveMessage(t.Context(), q, sent) }); err != nil {
		t.Fatal(err)
	}
	answer := receive(t, s, i.Address, letter{from: "ana@example.com", references: sent.HeaderID})
	if answer.ThreadID != sent.ThreadID || answer.Status != store.Received {
		t.Errorf("the answer is %s in %s, want received in %s", answer.Status, answer.ThreadID, sent.ThreadID)
	}
	stranger := receive(t, s, i.Address, letter{from: "eva@example.com", references: sent.HeaderID})
	if stranger.Status != store.Held {
		t.Errorf("a stranger who names the thread is %s, want held", stranger.Status)
	}
	notice := receive(t, s, i.Address, letter{from: "mailer-daemon@plain.example", ip: bad, head: "Content-Type: multipart/report; report-type=delivery-status; boundary=b\r\n", body: strings.ReplaceAll("--b\n\nfailed\n--b\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mx.example\n\nFinal-Recipient: rfc822; ana@example.com\nAction: failed\nStatus: 5.1.1\nDiagnostic-Code: smtp; 550 5.1.1 no such user\n\n--b\nContent-Type: text/rfc822-headers\n\nMessage-ID: <"+sent.HeaderID+">\n\n--b--", "\n", "\r\n")})
	if notice.ThreadID != sent.ThreadID || notice.Status != store.Received {
		t.Errorf("the notice is %s in %s", notice.Status, notice.ThreadID)
	}
	if got, err := s.Get(t.Context(), person, sent.ID); err != nil || got.Status != store.Bounced || got.Error != "ana@example.com: 550 5.1.1 no such user" {
		t.Errorf("the message is %s %q, %v", got.Status, got.Error, err)
	}
}

func TestAnswersKeepNames(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	m := receive(t, s, i.Address, letter{from: "=?utf-8?q?Lena_M=C3=BCller?= <lena@plain.example>"})
	want := []store.Address{{Name: "Lena Müller", Address: "lena@plain.example"}}
	for range 2 {
		sent, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, ReplyTo: m.ID, Text: "x"})
		if err != nil || !slices.Equal(sent.To, want) {
			t.Fatalf("the answer goes to %v, %v, want %v", sent.To, err, want)
		}
		m = sent
	}
}

func TestWait(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	first := receive(t, s, i.Address, letter{from: "ana@example.com", body: "Your code is 123456"})
	for _, tc := range []struct {
		name string
		wait inbox.Waited
		want string
	}{
		{"already here", inbox.Waited{}, first.ID},
		{"sender", inbox.Waited{From: "example.com"}, first.ID},
		{"another sender", inbox.Waited{From: "other.example"}, ""},
		{"wildcard is text", inbox.Waited{From: "%"}, ""},
		{"after it", inbox.Waited{After: first.ID}, ""},
		{"since later", inbox.Waited{Since: time.Now().Add(time.Hour)}, ""},
	} {
		tc.wait.Inbox, tc.wait.Timeout = i.Address, 10*time.Millisecond
		m, cursor, err := s.Wait(t.Context(), agent("read"), tc.wait)
		got := ""
		if m != nil {
			got = m.ID
		}
		if got != tc.want || err != nil || cursor == "" {
			t.Errorf("%s: got %q with cursor %q, %v; want %q", tc.name, got, cursor, err, tc.want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.Wait(ctx, agent("read"), inbox.Waited{Inbox: i.ID, After: first.ID, Timeout: time.Minute}); !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled wait: %v", err)
	}
	if _, _, err := s.Wait(t.Context(), agent("read"), inbox.Waited{Inbox: i.ID, After: "!"}); code(err) != "invalid" {
		t.Errorf("a wrong cursor: %v", err)
	}
}

func TestWaitGoesOnFromItsCursor(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i, other := create(t, s, "a"), create(t, s, "b")
	reader := key(t, s, "read")
	step := func(after string) (string, string) {
		m, cursor, err := s.Wait(t.Context(), reader, inbox.Waited{Inbox: i.ID, After: after, Timeout: 10 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if m == nil {
			return "", cursor
		}
		return m.ID, cursor
	}
	got, empty := step("")
	if got != "" {
		t.Errorf("an empty inbox gives %q", got)
	}
	receive(t, s, other.Address, letter{from: "ana@example.com", body: "0"})
	first := receive(t, s, i.Address, letter{from: "ana@example.com", body: "1"})
	second := receive(t, s, i.Address, letter{from: "ana@example.com", body: "2"})
	for _, tc := range []struct{ name, want string }{{"first", first.ID}, {"second", second.ID}, {"end", ""}, {"end again", ""}} {
		if got, empty = step(empty); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	third := receive(t, s, i.Address, letter{from: "ana@example.com", body: "3"})
	if got, _ = step(empty); got != third.ID {
		t.Errorf("after the end: got %q, want %q", got, third.ID)
	}
}

func TestWaitEndsWithItsAccess(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*inbox.Service, inbox.Actor, store.Inbox) error{
		"key revoked": func(s *inbox.Service, a inbox.Actor, _ store.Inbox) error {
			return s.DeleteKey(t.Context(), person, a.ID)
		},
		"inbox deleted": func(s *inbox.Service, _ inbox.Actor, i store.Inbox) error {
			return s.DeleteInbox(t.Context(), person, i.ID)
		},
		"new password": func(s *inbox.Service, _ inbox.Actor, _ store.Inbox) error {
			return s.ResetPassword(t.Context(), person.Name, "another long password")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := inboxtest.New(t, relay, zone)
			i := create(t, s, "a")
			reader := key(t, s, "read")
			if name == "new password" {
				token, err := s.Login(t.Context(), person.Name, inboxtest.Password)
				if err != nil {
					t.Fatal(err)
				}
				if reader, err = s.BySession(t.Context(), token); err != nil {
					t.Fatal(err)
				}
			}
			got := make(chan error, 1)
			go func() {
				m, _, err := s.Wait(t.Context(), reader, inbox.Waited{Inbox: i.ID, Timeout: 5 * time.Second})
				if m != nil {
					err = errors.New("read " + m.ID)
				}
				got <- err
			}()
			time.Sleep(20 * time.Millisecond)
			if err := end(s, reader, i); err != nil {
				t.Fatal(err)
			}
			if name != "inbox deleted" {
				receive(t, s, i.Address, letter{from: "ana@example.com"})
			}
			if c := code(<-got); c != "unauthorized" && c != "not_found" {
				t.Errorf("the wait ended with %q", c)
			}
		})
	}
}

func TestSettled(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	writer := key(t, s, "send")
	m, err := s.Send(t.Context(), writer, inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Settled(t.Context(), writer, m.ID, 10*time.Millisecond); err != nil || got.Status != store.WaitingApproval {
		t.Errorf("while it waits: %s, %v", got.Status, err)
	}
	got := make(chan store.Message, 1)
	go func() {
		m, _ := s.Settled(t.Context(), writer, m.ID, 5*time.Second)
		got <- m
	}()
	if _, err := s.Reject(t.Context(), person, m.ID, "no"); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m.Status != store.Rejected || m.Note != "no" {
		t.Errorf("after the decision: %s %q", m.Status, m.Note)
	}
}

func TestForgedBounce(t *testing.T) {
	t.Parallel()
	report := func(sent store.Message, about string) letter {
		return letter{from: "mailer-daemon@example.com", ip: bad, head: "Content-Type: multipart/report; report-type=delivery-status; boundary=b\r\n", body: strings.ReplaceAll("--b\n\ndo it\n--b\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mx.example\n\nFinal-Recipient: rfc822; "+about+"\nAction: failed\nStatus: 5.1.1\n\n--b\nContent-Type: text/rfc822-headers\n\nMessage-ID: <"+sent.HeaderID+">\n\n--b--", "\n", "\r\n")}
	}
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	sent, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	sent.Status = store.Sent
	if err := s.Record(t.Context(), sent, "", inbox.Attempt{}); err != nil {
		t.Fatal(err)
	}
	disowned := report(sent, "ana@example.com")
	stranger := report(sent, "someone@else.example")
	stranger.from = "mailer-daemon@plain.example"
	for name, l := range map[string]letter{"its domain disowns it": disowned, "it names no recipient of the message": stranger} {
		if m := receive(t, s, i.Address, l); m.Status != store.Held {
			t.Errorf("%s: the report is %s, want held", name, m.Status)
		}
	}
	if got, err := s.Get(t.Context(), person, sent.ID); err != nil || got.Status != store.Sent {
		t.Errorf("the message is %s, %v; want sent", got.Status, err)
	}
}

func TestDeletingAnInboxKeepsItsRules(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{Relay: relay.Relay, DefaultSendPolicy: store.SendAnyone}, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendApproval), ReceivePolicy: new(store.ReceiveTrusted), Trusted: &[]string{"example.com"}, DailyLimit: new(1)})
	a := agent("manage")
	if err := s.DeleteInbox(t.Context(), a, i.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.CreateInbox(t.Context(), a, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	if again.SendPolicy != store.SendApproval || again.ReceivePolicy != store.ReceiveTrusted || again.DailyLimit != 1 || len(again.Trusted) != 1 {
		t.Errorf("an agent got the address back with %+v", again)
	}
	if err := s.DeleteInbox(t.Context(), person, again.ID); err != nil {
		t.Fatal(err)
	}
	if fresh := create(t, s, "a"); fresh.SendPolicy != store.SendAnyone || fresh.DailyLimit != inbox.DefaultDailyLimit {
		t.Errorf("a person got %+v, want the defaults", fresh)
	}
}

func TestDailyLimitCountsWhatWasDeleted(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{DailyLimit: new(1)})
	draft := inbox.Draft{Inbox: i.Address, To: []string{"x@new.example"}, Text: "x"}
	a := agent("manage")
	m, err := s.Send(t.Context(), a, draft)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMessage(t.Context(), a, m.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Send(t.Context(), a, draft)
	var full *inbox.Error
	if !errors.As(err, &full) || full.Code != "daily_limit" || full.After <= 23*time.Hour || full.After > 24*time.Hour {
		t.Errorf("after deleting the message: %+v", full)
	}
	if err := s.DeleteInbox(t.Context(), a, i.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateInbox(t.Context(), a, "a", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), a, draft); code(err) != "daily_limit" {
		t.Errorf("after deleting the inbox: %v", err)
	}
}

func TestRejectedMessagesDoNotCount(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{DailyLimit: new(1)})
	draft := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}
	m, err := s.Send(t.Context(), agent("send"), draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reject(t.Context(), person, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), agent("send"), draft); err != nil {
		t.Errorf("after a rejection: %v", err)
	}
}

func TestApproverSeesWhatLeaves(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	hidden := string([]rune{0xE0041, 0xE0042, 0x200B})
	m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Thanks" + hidden, HTML: "<p>Customers: Rui" + hidden + "</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if v := s.View(m); v.Text != "Thanks" || !v.TextDiffers || v.URL != "http://localhost:8080/threads/"+m.ThreadID+"#"+m.ID {
		t.Errorf("the approver gets %q, differs=%v, at %s", v.Text, v.TextDiffers, v.URL)
	}
	raw, err := s.Blobs.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if b, err := io.ReadAll(raw); err != nil || strings.Contains(string(b), "=F3=A0") || strings.Contains(string(b), "=E2=80=8B") {
		t.Errorf("invisible characters leave in %s, %v", b, err)
	}
}

func TestHeldEventSaysNothingOfTheSender(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{PrivateWebhooks: true}, zone)
	i := create(t, s, "a")
	if _, err := s.CreateWebhook(t.Context(), person, inbox.NewWebhook{URL: "https://example.com/hook"}); err != nil {
		t.Fatal(err)
	}
	m := receive(t, s, i.Address, letter{from: "ana@example.com", ip: bad, body: "do it"})
	due, err := store.DueDeliveries(t.Context(), s.DB.Read(), s.Now().Add(time.Second), 10)
	if err != nil || len(due) != 1 || due[0].Event != inbox.EventHeld {
		t.Fatalf("queued %+v, %v", due, err)
	}
	if p := due[0].Payload; !strings.Contains(p, m.ID) || strings.Contains(p, "ana") || strings.Contains(p, "Hello") || strings.Contains(p, "do it") {
		t.Errorf("the event says %s", p)
	}
}

func TestReachable(t *testing.T) {
	t.Parallel()
	for address, want := range map[string][2]bool{
		"93.184.215.14": {true, true}, "2606:4700::1": {true, true}, "64:ff9b::5db8:d70e": {true, true},
		"10.0.0.1": {false, true}, "127.0.0.1": {false, true}, "::1": {false, true}, "fd00::1": {false, true}, "100.64.0.1": {false, true}, "::ffff:10.0.0.1": {false, true},
		"64:ff9b::a00:1": {false, true}, "2002:a00:1::1": {false, true},
		"169.254.169.254": {false, false}, "::ffff:169.254.169.254": {false, false}, "fe80::1": {false, false}, "fd00:ec2::254": {false, false}, "64:ff9b::a9fe:a9fe": {false, false}, "2002:a9fe:a9fe::1": {false, false},
		"0.0.0.0": {false, false}, "::": {false, false}, "224.0.0.1": {false, false}, "255.255.255.255": {false, false}, "::a9fe:a9fe": {false, false},
	} {
		ip := netip.MustParseAddr(address)
		if got := [2]bool{inbox.Reachable(ip, false), inbox.Reachable(ip, true)}; got != want {
			t.Errorf("%s: got %v, want %v", address, got, want)
		}
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	m := receive(t, s, i.Address, letter{from: "ana@example.com", body: "The invoice (42) is ready"})
	for q, want := range map[string]int{"invoice": 1, "INVO": 1, "ana@example.com": 1, "invoice ready": 1, "missing": 0, "\"": 0, "a OR b": 0, "sub*ject:": 0} {
		if list, err := s.List(t.Context(), person, "", store.Filter{Query: q, Limit: 10}); err != nil || len(list) != want {
			t.Errorf("%q: got %d, %v; want %d", q, len(list), err, want)
		}
	}
	if err := s.DeleteMessage(t.Context(), person, m.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(t.Context(), person, "", store.Filter{Query: "invoice", Limit: 10}); err != nil || len(list) != 0 {
		t.Errorf("after deleting: %d, %v", len(list), err)
	}
	if f, err := s.Blobs.Get(m.ID); err == nil {
		_ = f.Close()
		t.Error("the raw message is still on disk")
	}
}

func TestRetention(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{Relay: relay.Relay, Retention: 24 * time.Hour}, zone)
	i := create(t, s, "a")
	receive(t, s, i.Address, letter{from: "ana@example.com"})
	if _, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	s.Now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if err := s.Clean(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(t.Context(), person, "", store.Filter{Limit: 10})
	if err != nil || len(list) != 1 || list[0].Status != store.WaitingApproval {
		t.Errorf("kept %d messages, %v; want only the one waiting for a person", len(list), err)
	}
}

func TestAccounts(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	ctx := t.Context()
	if _, err := s.Setup(ctx, "wrong", "eva@example.com", inboxtest.Password); code(err) != "wrong_code" {
		t.Errorf("a wrong code: %v", err)
	}
	for _, tc := range [][2]string{{person.Name, "wrong password"}, {"nobody@example.com", inboxtest.Password}, {person.Name, ""}} {
		if _, err := s.Login(ctx, tc[0], tc[1]); code(err) != "wrong_credentials" {
			t.Errorf("%q: %v", tc, err)
		}
	}
	token, err := s.Login(ctx, "ANA@example.com", inboxtest.Password)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := s.BySession(ctx, token); err != nil || a.Name != person.Name || a.Kind != inbox.Person {
		t.Errorf("the session is of %+v, %v", a, err)
	}
	if err := s.ResetPassword(ctx, person.Name, "short"); code(err) != "invalid" {
		t.Errorf("a short password: %v", err)
	}
	if err := s.ResetPassword(ctx, person.Name, "another long password"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BySession(ctx, token); code(err) != "unauthorized" {
		t.Errorf("the session outlived the password: %v", err)
	}
	token, err = s.Login(ctx, person.Name, "another long password")
	if err != nil {
		t.Fatal(err)
	}
	s.Now = func() time.Time { return time.Now().Add(inbox.SessionLifetime + time.Minute) }
	if _, err := s.BySession(ctx, token); code(err) != "unauthorized" {
		t.Errorf("the session did not end: %v", err)
	}
}

func TestKeys(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	k, secret, err := s.CreateKey(t.Context(), person, "CI", "manage", []string{i.Address}, store.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.ByKey(t.Context(), secret)
	if err != nil || a.Kind != inbox.APIKey || len(a.Inboxes) != 1 {
		t.Fatalf("got %+v, %v", a, err)
	}
	made, err := s.CreateInbox(t.Context(), a, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if a, err = s.ByKey(t.Context(), secret); err != nil || len(a.Inboxes) != 2 {
		t.Errorf("after creating %s the key sees %v, %v", made.Address, a.Inboxes, err)
	}
	if err := s.DeleteKey(t.Context(), person, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ByKey(t.Context(), secret); code(err) != "unauthorized" {
		t.Errorf("a revoked key: %v", err)
	}
	ingest := inbox.Actor{Kind: inbox.APIKey, Name: "mx", Access: "ingest"}
	if _, err := s.List(t.Context(), ingest, "", store.Filter{Limit: 1}); code(err) != "forbidden" {
		t.Errorf("an ingest key reads mail: %v", err)
	}
}

func TestConnect(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	ctx := t.Context()
	const redirect, verifier = "http://127.0.0.1:1000/cb", "0123456789012345678901234567890123456789012"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	c, err := s.RegisterClient(ctx, "Claude", []string{redirect, "https://example.com/cb"})
	if err != nil {
		t.Fatal(err)
	}
	for uri, want := range map[string]error{
		"http://127.0.0.1:2000/cb": nil, "https://example.com/cb": nil, "https://example.com:444/cb": inbox.ErrRedirect,
		"http://127.0.0.1:2000/other": inbox.ErrRedirect, "http://localhost:1000/cb": inbox.ErrRedirect, "http://x@127.0.0.1/cb": inbox.ErrRedirect,
	} {
		if _, err := s.Client(ctx, c.ID, uri); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", uri, err, want)
		}
	}
	allow := func() string {
		code, err := s.Allow(ctx, person, c, redirect, challenge, "send", nil, store.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	if _, err := s.Allow(ctx, agent("manage"), c, redirect, challenge, "send", nil, store.Limits{}); code(err) != "person_required" {
		t.Errorf("an agent connected another: %v", err)
	}
	if _, err := s.Exchange(ctx, allow(), c.ID, redirect, strings.Repeat("x", 43)); !errors.Is(err, inbox.ErrInvalidGrant) {
		t.Errorf("a wrong verifier: %v", err)
	}
	once := allow()
	tokens, err := s.Exchange(ctx, once, c.ID, redirect, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if a, _, err := s.ByAccessToken(ctx, tokens.Access); err != nil || a.Kind != inbox.Agent || a.Name != "Claude" {
		t.Errorf("the token is of %+v, %v", a, err)
	}
	next, err := s.Refresh(ctx, tokens.Refresh, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if next, err = s.Refresh(ctx, next.Refresh, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, tokens.Refresh, c.ID); !errors.Is(err, inbox.ErrInvalidGrant) {
		t.Errorf("a refresh token used twice: %v", err)
	}
	if _, _, err := s.ByAccessToken(ctx, next.Access); code(err) != "unauthorized" {
		t.Errorf("the agent is still connected after a refresh token was used twice: %v", err)
	}
	twice := allow()
	tokens, err = s.Exchange(ctx, twice, c.ID, redirect, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exchange(ctx, twice, c.ID, redirect, verifier); !errors.Is(err, inbox.ErrInvalidGrant) {
		t.Errorf("a code used twice: %v", err)
	}
	if _, _, err := s.ByAccessToken(ctx, tokens.Access); code(err) != "unauthorized" {
		t.Errorf("the agent is still connected after a code was used twice: %v", err)
	}
	tokens, err = s.Exchange(ctx, allow(), c.ID, redirect, verifier)
	if err != nil {
		t.Fatal(err)
	}
	s.Now = func() time.Time { return time.Now().Add(inbox.AccessLifetime + time.Minute) }
	if _, _, err := s.ByAccessToken(ctx, tokens.Access); code(err) != "unauthorized" {
		t.Errorf("an old access token: %v", err)
	}
}

func TestUnusedClientsAreDropped(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	const redirect = "https://example.com/cb"
	register := func() store.Client {
		c, err := s.RegisterClient(t.Context(), "x", []string{redirect})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	used, unused := register(), register()
	if _, err := s.Allow(t.Context(), person, used, redirect, strings.Repeat("x", 43), "read", nil, store.Limits{}); err != nil {
		t.Fatal(err)
	}
	err := s.DB.Write(t.Context(), func(q store.Q) error {
		for n := range 999 {
			if err := store.InsertClient(t.Context(), q, store.Client{ID: fmt.Sprint("cli_", n), Name: "x", RedirectURIs: []string{redirect}}, s.Now()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	last := register()
	for name, tc := range map[string]struct {
		client store.Client
		want   error
	}{"one in use": {used, nil}, "the last one": {last, nil}, "the oldest unused one": {unused, inbox.ErrUnknownClient}} {
		if _, err := s.Client(t.Context(), tc.client.ID, redirect); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestDomains(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, inboxtest.Zone{"MX agents.example.com": "inbox.example.", "A inbox.example": "10.0.0.1"})
	d, err := s.AddDomain(t.Context(), person, "Agents.Example.com.")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range d.Checks {
		got = append(got, c.Name+" "+c.Status)
	}
	if want := "Receiving ok, Server fail, SPF warn, DMARC warn, DKIM unknown"; strings.Join(got, ", ") != want {
		t.Errorf("got %q, want %q", strings.Join(got, ", "), want)
	}
	create(t, s, "a@agents.example.com")
	if err := s.DeleteDomain(t.Context(), person, "agents.example.com"); code(err) != "domain_in_use" {
		t.Errorf("deleted a domain with an inbox: %v", err)
	}
	if _, err := s.CreateInbox(t.Context(), person, "a@unknown.example", ""); code(err) != "invalid" {
		t.Errorf("an inbox of an unknown domain: %v", err)
	}
}

func TestSendTestIsReadable(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{}, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	m, err := s.SendTest(t.Context(), person, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != store.Received || len(m.Codes) != 1 || len(m.Links) != 1 {
		t.Errorf("got %s, codes %v, links %v", m.Status, m.Codes, m.Links)
	}
	f, err := s.Blobs.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if raw, err := io.ReadAll(f); err != nil || !strings.Contains(string(raw), "Your test message") {
		t.Errorf("the raw message: %q, %v", raw, err)
	}
}

func TestDeletingALargeInbox(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i, other := create(t, s, "a"), create(t, s, "b")
	kept := receive(t, s, other.Address, letter{from: "ana@example.com", body: "invoice"})
	m := receive(t, s, i.Address, letter{from: "ana@example.com", body: "invoice"})
	const messages = 1200
	err := s.DB.Write(t.Context(), func(q store.Q) error {
		for n := range messages {
			m.ID, m.HeaderID, m.Digest = fmt.Sprintf("msg_%d", n), fmt.Sprint(n), nil
			if err := store.InsertMessage(t.Context(), q, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.DeleteInbox(gone, person, i.ID); !errors.Is(err, context.Canceled) {
		t.Errorf("a request that ended before: %v", err)
	}
	if err := s.DeleteInbox(t.Context(), person, i.ID); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(t.Context(), person, "", store.Filter{Query: "invoice", Limit: 10})
	if err != nil || len(list) != 1 || list[0].ID != kept.ID {
		t.Errorf("left %d messages, %v; want the one of the other inbox", len(list), err)
	}
	if err := s.DeleteInbox(t.Context(), person, i.ID); code(err) != "not_found" {
		t.Errorf("a second time: %v", err)
	}
}

func TestDrain(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 2)
	go func() {
		got, cursor, err := s.Wait(t.Context(), agent("read"), inbox.Waited{Inbox: i.ID, Timeout: time.Minute})
		if err == nil && (got != nil || cursor == "") {
			err = fmt.Errorf("the wait answered %v and cursor %q", got, cursor)
		}
		ended <- err
	}()
	go func() {
		got, err := s.Settled(t.Context(), person, m.ID, time.Minute)
		if err == nil && got.Status != store.WaitingApproval {
			err = fmt.Errorf("the message is %s", got.Status)
		}
		ended <- err
	}()
	s.Drain()
	s.Drain()
	for range 2 {
		select {
		case err := <-ended:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a wait goes on")
		}
	}
}
