package inbox_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/store"
)

func deliver(t *testing.T, s *inbox.Service, i store.Inbox, from, head string) store.Message {
	t.Helper()
	raw := "From: " + from + "\r\nMessage-ID: <" + strings.NewReplacer("\r\n", ".", " ", "", "<", "", ">", "").Replace(from+head) + "@test>\r\n" + head + "\r\nhi\r\n"
	sender := from
	if _, rest, named := strings.Cut(from, "<"); named {
		sender = strings.TrimSuffix(rest, ">")
	}
	ids, err := s.Receive(t.Context(), inbox.Envelope{Envelope: mailauth.Envelope{IP: good, Helo: "mx.example", From: sender}, To: []string{i.Address}}, strings.NewReader(raw))
	if err != nil || len(ids) != 1 {
		t.Fatalf("received %v, %v", ids, err)
	}
	m, err := s.Get(t.Context(), person, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func addresses(list []store.Address) string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.Address)
	}
	return strings.Join(out, " ")
}

func TestAnswerEveryone(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	local, domain, _ := strings.Cut(i.Address, "@")
	tagged := local + "+orders@" + domain
	others := "To: " + strings.ToUpper(local) + "@" + domain + ", Bo Reis <bo@reis.example>\r\nCc: cy@new.example, " + tagged + ", Bo <BO@reis.example>\r\nSubject: Hello\r\n"
	asked := deliver(t, s, i, "Ana Prado <ana@example.com>", others)
	diverted := deliver(t, s, i, "eva@example.com", "Reply-To: list@reis.example\r\n"+others)
	alone := deliver(t, s, i, "ana@example.com", "To: "+i.Address+"\r\nSubject: Alone\r\n")
	sent, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, Cc: []string{"bo@reis.example"}, Bcc: []string{"dee@reis.example"}, Subject: "x", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		draft  inbox.Draft
		to, cc string
	}{
		{"the sender alone by default", inbox.Draft{ReplyTo: asked.ID}, "ana@example.com", ""},
		{"everyone", inbox.Draft{ReplyTo: asked.ID, ReplyAll: true}, "ana@example.com", "bo@reis.example cy@new.example"},
		{"everyone when nobody else is named", inbox.Draft{ReplyTo: alone.ID, ReplyAll: true}, "ana@example.com", ""},
		{"everyone where Reply-To points", inbox.Draft{ReplyTo: diverted.ID, ReplyAll: true}, "list@reis.example", "bo@reis.example cy@new.example"},
		{"everyone with another recipient", inbox.Draft{ReplyTo: asked.ID, ReplyAll: true, To: []string{"cy@new.example"}}, "cy@new.example", "ana@example.com bo@reis.example"},
		{"everyone with a copy of its own", inbox.Draft{ReplyTo: asked.ID, ReplyAll: true, Cc: []string{"dee@reis.example"}, Bcc: []string{"bo@reis.example"}}, "ana@example.com", "dee@reis.example cy@new.example"},
		{"everyone of a message the inbox sent", inbox.Draft{ReplyTo: sent.ID, ReplyAll: true}, "ana@example.com", "bo@reis.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.draft.Inbox, tc.draft.Text = i.ID, "hi"
			m, err := s.Send(t.Context(), person, tc.draft)
			if err != nil {
				t.Fatal(err)
			}
			if to, cc := addresses(m.To), addresses(m.Cc); to != tc.to || cc != tc.cc {
				t.Errorf("it goes to %q with copies to %q, want %q and %q", to, cc, tc.to, tc.cc)
			}
		})
	}
	everyone, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, ReplyTo: asked.ID, ReplyAll: true, Text: "hi"})
	if want := []store.Address{{Name: "Bo Reis", Address: "bo@reis.example"}, {Address: "cy@new.example"}}; err != nil || !slices.Equal(everyone.Cc, want) {
		t.Errorf("the copies are %+v, %v, want %+v", everyone.Cc, err, want)
	}
	if _, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, ReplyAll: true, Subject: "x", Text: "hi"}); code(err) != "invalid" {
		t.Errorf("everyone of no message: %v", err)
	}
	for _, tc := range []struct {
		name    string
		trusted []string
		reason  string
	}{
		{"a stranger in the copies", []string{"reis.example"}, "cy@new.example did not write the message this answers and is not on the trusted list"},
		{"nobody trusted", nil, "bo@reis.example did not write the message this answers and is not on the trusted list"},
		{"every copy trusted", []string{"reis.example", "cy@new.example"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set(t, s, i, inbox.Rules{SendPolicy: new(store.SendReplies), Trusted: &tc.trusted})
			m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, ReplyTo: asked.ID, ReplyAll: true, Text: "hi"})
			if err != nil {
				t.Fatal(err)
			}
			if waits := m.Status == store.WaitingApproval; waits != (tc.reason != "") || m.WaitingReason != tc.reason {
				t.Errorf("got %s %q, want %q", m.Status, m.WaitingReason, tc.reason)
			}
		})
	}
}

func TestAnswerSubjects(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	for head, want := range map[string]string{
		"":                               "Re:",
		"Subject: \r\n":                  "Re:",
		"Subject: Re:\r\n":               "Re:",
		"Subject: Hello\r\n":             "Re: Hello",
		"Subject: RE: Hello\r\n":         "Re: Hello",
		"Subject: AW: AW: Hello\r\n":     "Re: Hello",
		"Subject: RES: Re[2]: Hello\r\n": "Re: Hello",
		"Subject: Fwd: Hello\r\n":        "Re: Fwd: Hello",
	} {
		m := deliver(t, s, i, "ana@example.com", "To: "+i.Address+"\r\n"+head)
		for range 2 {
			sent, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, ReplyTo: m.ID, Text: "x"})
			if err != nil || sent.Subject != want {
				t.Fatalf("an answer to %q has the subject %q, %v, want %q", m.Subject, sent.Subject, err, want)
			}
			m = sent
		}
	}
	m := deliver(t, s, i, "ana@example.com", "To: "+i.Address+"\r\nSubject: AW: Hello\r\nX-Other: 1\r\n")
	if sent, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, ReplyTo: m.ID, Subject: "AW: Hello", Text: "x"}); err != nil || sent.Subject != "AW: Hello" {
		t.Errorf("a subject of its own became %q, %v", sent.Subject, err)
	}
}
