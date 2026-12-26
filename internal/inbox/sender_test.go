package inbox_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

var wide = func() inboxtest.Zone {
	z := maps.Clone(zone)
	for _, d := range []string{"ferraz.example", "feraz.example", "hub.example", "gmail.com", "ymail.com", "inbox.test", "other.example"} {
		z[d] = "v=spf1 ip4:192.0.2.1 -all"
	}
	return z
}()

func wrote(t *testing.T, s *inbox.Service, i store.Inbox, to string) store.Message {
	t.Helper()
	m, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.Address, To: []string{to}, Subject: "The boxes", Text: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Write(t.Context(), func(q store.Q) error {
		got, err := store.GetMessage(t.Context(), q, m.ID)
		if err != nil {
			return err
		}
		got.Status, got.SentAt = store.Sent, time.Now()
		m = got
		return store.SaveMessage(t.Context(), q, got)
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

func doubts(s *inbox.Service, m store.Message) string {
	var names []string
	for _, f := range s.View(m).Warnings {
		names = append(names, f.Check)
	}
	return strings.Join(names, " ")
}

func TestRelation(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, wide)
	i := create(t, s, "agent")
	set(t, s, i, inbox.Rules{Trusted: &[]string{"bia@example.com"}})
	want := func(what, relation string, l letter) store.Message {
		t.Helper()
		m := receive(t, s, i.Address, l)
		if m.Relation != relation {
			t.Errorf("%s: %q, want %q", what, m.Relation, relation)
		}
		return m
	}
	want("on the list", store.SenderTrusted, letter{from: "bia@example.com"})
	want("on the list, not proved", store.SenderUnverified, letter{from: "x@plain.example", ip: bad})
	want("a stranger", store.SenderFirst, letter{from: "ana@example.com"})
	want("again", store.SenderKnown, letter{from: "ana@example.com", subject: "Again"})
	sent := wrote(t, s, i, "tiago@ferraz.example")
	want("who we wrote to", store.SenderWrittenTo, letter{from: "tiago@ferraz.example", subject: "News"})
	want("an answer", store.SenderAnswer, letter{from: "tiago@ferraz.example", subject: "Re: The boxes", references: sent.HeaderID})
	want("another in the thread", store.SenderFirst, letter{from: "eva@ferraz.example", subject: "Re: The boxes", references: sent.HeaderID})
	held := create(t, s, "held")
	set(t, s, held, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	m := receive(t, s, held.Address, letter{from: "ana@example.com"})
	if m.Relation != store.SenderFirst || m.Status != store.Held {
		t.Fatalf("held: %s %s", m.Relation, m.Status)
	}
	if m = receive(t, s, held.Address, letter{from: "ana@example.com", subject: "Still held"}); m.Relation != store.SenderFirst {
		t.Errorf("held mail makes nobody known: %s", m.Relation)
	}
	if _, err := s.Release(t.Context(), person, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if m = receive(t, s, held.Address, letter{from: "ana@example.com", subject: "After a release"}); m.Relation != store.SenderKnown {
		t.Errorf("after a release: %s", m.Relation)
	}
}

func TestWhatASenderClaims(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, wide)
	i := create(t, s, "agent")
	set(t, s, i, inbox.Rules{Trusted: &[]string{"bia@example.com"}})
	receive(t, s, i.Address, letter{from: "Bia Rocha <bia@example.com>"})
	receive(t, s, i.Address, letter{from: "Tiago Ferraz <tiago@ferraz.example>"})
	receive(t, s, i.Address, letter{from: "Nobody Known <nobody@other.example>"})
	sent := wrote(t, s, i, "tiago@ferraz.example")
	for _, tc := range []struct {
		name string
		l    letter
		want string
	}{
		{"ordinary", letter{from: "Ana Souza <ana@example.com>", body: "Hello"}, ""},
		{"a notice about nothing", letter{from: "Mail Delivery System <mailer-daemon@hub.example>", body: "x"}, "false_notice"},
		{"an answer to nothing", letter{from: "ana@example.com", subject: "Re: The refund", body: "As agreed"}, "false_thread"},
		{"a quote of what is not here", letter{from: "ana@example.com", subject: "The refund", references: "none@x", body: "Thanks\n\nOn Mon, 1 Jun 2026 Agent <" + i.Address + "> wrote:\n> I will pay today"}, "false_thread"},
		{"a real answer", letter{from: "Tiago Ferraz <tiago@ferraz.example>", subject: "Re: The boxes", references: sent.HeaderID, body: "Yes\n\nOn Mon, 1 Jun 2026 Agent <" + i.Address + "> wrote:\n> Hello"}, ""},
		{"an address in the name", letter{from: "\"bia@example.com\" <x@hub.example>"}, "name_with_address"},
		{"its own address in the name", letter{from: "\"ana@example.com\" <ana@example.com>"}, ""},
		{"the name of a trusted person", letter{from: "Bia Rocha <bia.rocha@gmail.com>"}, "name_of_another"},
		{"the name turned", letter{from: "\"Rocha, Bia\" <rb@hub.example>"}, "name_of_another"},
		{"the name of somebody we wrote to, in other letters", letter{from: "T\xc3\xadago Ferraz <t@gmail.com>"}, "name_of_another"},
		{"the name of somebody who only wrote", letter{from: "Nobody Known <x@gmail.com>"}, ""},
		{"a name of one word", letter{from: "Bia <x@gmail.com>"}, ""},
		{"answers elsewhere in a thread", letter{from: "Tiago Ferraz <tiago@ferraz.example>", subject: "Re: The boxes", references: sent.HeaderID, head: "Reply-To: pay@hub.example\r\n"}, "answers_elsewhere"},
		{"answers elsewhere of a stranger", letter{from: "shop@other.example", head: "Reply-To: help@hub.example\r\n"}, ""},
		{"like a domain we write to", letter{from: "x@feraz.example"}, "lookalike"},
		{"like a domain of the instance", letter{from: "x@lnbox.example"}, "lookalike"},
		{"two services that sound alike", letter{from: "x@ymail.com"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := doubts(s, receive(t, s, i.Address, tc.l)); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	set(t, s, i, inbox.Rules{HoldWarnings: new(true)})
	m := receive(t, s, i.Address, letter{from: "mailer-daemon@hub.example", subject: "Undelivered mail"})
	if m.Status != store.Held || !strings.HasSuffix(m.HeldReason, "it reads like a notice of a mail system, and is about no message that this inbox sent") {
		t.Errorf("with a hold on warnings: %s %q", m.Status, m.HeldReason)
	}
}

func TestMailThatTakesOverAnAccount(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, wide)
	i := create(t, s, "agent")
	set(t, s, i, inbox.Rules{Trusted: &[]string{"hub.example"}})
	reset := letter{from: "Hub <no-reply@hub.example>", subject: "Reset your password", body: "https://hub.example/password_reset/9f8a7b6c5d4e3f2a1b0c"}
	m := receive(t, s, i.Address, reset)
	if m.Status != store.Held || m.HeldReason != "Whoever opens this message can reset the password of an account" || m.Account != "password" {
		t.Errorf("a reset of a trusted sender: %s %q %s", m.Status, m.HeldReason, m.Account)
	}
	if m = receive(t, s, i.Address, letter{from: reset.from, subject: "Your sign-in code", body: "Your code is 482913."}); m.Status != store.Received {
		t.Errorf("a code to sign in: %s %q", m.Status, m.HeldReason)
	}
	set(t, s, i, inbox.Rules{Incoming: &store.Incoming{HoldSenders: []string{" *.Hub.example", "ana@example.com", "ana@example.com"}}})
	if got, err := s.Inbox(t.Context(), person, i.ID); err != nil || got.Incoming.HoldAccount || !slices.Equal(got.Incoming.HoldSenders, []string{"*.hub.example", "ana@example.com"}) {
		t.Fatalf("rules: %+v %v", got.Incoming, err)
	}
	reset.id = "again@test"
	if m = receive(t, s, i.Address, reset); m.Status != store.Received || m.Account != "password" {
		t.Errorf("with the rule off: %s", m.Status)
	}
	if m = receive(t, s, i.Address, letter{from: "ana@example.com"}); m.Status != store.Held || m.HeldReason != "This inbox always holds mail of ana@example.com" {
		t.Errorf("a sender on the list: %s %q", m.Status, m.HeldReason)
	}
	if _, err := s.UpdateInbox(t.Context(), person, i.ID, inbox.Rules{Incoming: &store.Incoming{HoldSenders: []string{"not a domain"}}}); code(err) != "invalid" {
		t.Errorf("a bad entry: %v", err)
	}
	if _, err := s.UpdateInbox(t.Context(), agent("manage"), i.ID, inbox.Rules{Incoming: &store.Incoming{}}); code(err) != "person_required" {
		t.Errorf("an agent changes it: %v", err)
	}
}

func TestWaitForCode(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, wide)
	i := create(t, s, "agent")
	set(t, s, i, inbox.Rules{Redactions: &store.Redactions{Kinds: []string{"unexpected_code"}}})
	mail := letter{from: "Hub <no-reply@mail.hub.example>", subject: "Your code", body: "Your code is 482913.\nhttps://hub.example/verify?t=1\nhttps://elsewhere.example/x"}
	wide["mail.hub.example"] = "v=spf1 ip4:192.0.2.1 -all"
	wait := func(from, after string) (inbox.CodeWait, error) {
		return s.WaitForCode(t.Context(), agent("read"), inbox.AwaitedCode{Inbox: i.Address, From: from, After: after, Timeout: 30 * time.Millisecond})
	}
	for _, from := range []string{"", "gmail.com", "com", "not a domain"} {
		if _, err := wait(from, ""); code(err) != "invalid" {
			t.Errorf("from %q: %v", from, err)
		}
	}
	early := receive(t, s, i.Address, letter{from: "Other <x@other.example>", subject: "Your code", body: "Your code is 731904."})
	seen, err := s.Get(t.Context(), agent("read"), early.ID)
	if err != nil || len(seen.Codes) != 0 || strings.Contains(seen.Text, "731904") || !slices.Equal(seen.Redacted, []string{"code"}) {
		t.Errorf("a code nobody asked for: %v %q %v", seen.Codes, seen.Text, err)
	}
	got, err := wait("https://hub.example/signup", "")
	if err != nil || got.Code != nil || got.Cursor == "" || got.Service != "hub.example" {
		t.Fatalf("nothing came: %+v %v", got, err)
	}
	receive(t, s, i.Address, letter{from: mail.from, subject: mail.subject, body: mail.body, ip: bad})
	if got, err = wait("hub.example", got.Cursor); err != nil || got.Code != nil || !got.Unverified {
		t.Errorf("a forged code: %+v %v", got, err)
	}
	m := receive(t, s, i.Address, mail)
	if got, err = wait("HUB.example", got.Cursor); err != nil || got.Code == nil {
		t.Fatalf("the code: %+v %v", got, err)
	}
	if c := got.Code; c.MessageID != m.ID || !slices.Equal(c.Codes, []string{"482913"}) || len(c.Links) != 1 || c.Links[0].URL != "https://hub.example/verify?t=1" || c.OtherLinks != 1 {
		t.Errorf("the code: %+v", c)
	}
	if seen, err = s.Get(t.Context(), agent("read"), m.ID); err != nil || !seen.Expected || !slices.Equal(seen.Codes, []string{"482913"}) || len(seen.Redacted) != 0 {
		t.Errorf("the message with it: %v %v %v", seen.Codes, seen.Redacted, err)
	}
	if got, err = wait("other.example", ""); err != nil || got.Code == nil || got.Code.Codes[0] != "731904" {
		t.Errorf("a code that came just before: %+v %v", got, err)
	}
	if seen, err = s.Get(t.Context(), agent("read"), early.ID); err != nil || len(seen.Codes) != 1 {
		t.Errorf("and its message: %v %v", seen.Codes, err)
	}
	if _, err := s.WaitForCode(t.Context(), agent("read", "inb_x"), inbox.AwaitedCode{Inbox: i.Address, From: "hub.example"}); code(err) != "not_found" {
		t.Errorf("another inbox: %v", err)
	}
	set(t, s, i, inbox.Rules{Incoming: &store.Incoming{HoldSenders: []string{"mail.hub.example"}}})
	mail.id = "held@test"
	receive(t, s, i.Address, mail)
	if got, err = wait("hub.example", inbox.Cursor(m.Seq)); err != nil || got.Code != nil || !got.Held {
		t.Errorf("a held code: %+v %v", got, err)
	}
}

func TestReadsLess(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, wide)
	i := create(t, s, "agent")
	set(t, s, i, inbox.Rules{})
	raw := letter{from: "Ana Souza <ana@example.com>", subject: "Look at https://example.com/a?b=c", head: "Content-Type: multipart/mixed; boundary=b\r\n",
		body: "--b\r\n\r\nPay at https://example.com/pay?x=1 now. Your code is 4821\r\n--b\r\nContent-Type: text/csv; name=pay.csv\r\n\r\na,b\r\n--b--"}
	m := receive(t, s, i.Address, raw)
	actor := func(reads string) inbox.Actor {
		t.Helper()
		k, _, err := s.CreateKey(t.Context(), person, "k "+reads, "manage", nil, store.Limits{Reads: reads})
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.Current(t.Context(), inbox.Actor{Kind: inbox.APIKey, ID: k.ID})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if _, _, err := s.CreateKey(t.Context(), person, "k", "read", nil, store.Limits{Reads: "some"}); code(err) != "invalid" {
		t.Errorf("an unknown reading: %v", err)
	}
	all, text, facts := actor("everything"), actor("text"), actor("facts")
	if got, err := s.Get(t.Context(), all, m.ID); err != nil || got.Text != m.Text || got.NotShown != nil {
		t.Errorf("everything: %+v %v", got, err)
	}
	got, err := s.Get(t.Context(), text, m.ID)
	if v := s.View(got); err != nil || strings.Contains(v.Text+v.Subject, "?") || !strings.Contains(v.Text, "Your code is 4821") || v.Links != nil || !v.Attachments[0].Withheld || !slices.Equal(v.NotShown, []string{"links", "files"}) {
		t.Errorf("text: %+v %v", v, err)
	}
	got, err = s.Get(t.Context(), facts, m.ID)
	if v := s.View(got); err != nil || v.Text+v.Subject+v.From.Name+v.Attachments[0].Filename != "" || v.Codes != nil || v.Relation != "first" || v.From.Address != "ana@example.com" || v.Attachments[0].Size == 0 {
		t.Errorf("facts: %+v %v", v, err)
	}
	list, err := s.List(t.Context(), facts, "", store.Filter{Limit: 5})
	if err != nil || len(list) != 1 || list[0].Preview+list[0].Subject+list[0].FromName != "" {
		t.Errorf("a list of facts: %+v %v", list, err)
	}
	threads, err := s.Threads(t.Context(), facts, "", store.Filter{Limit: 5})
	if err != nil || len(threads) != 1 || threads[0].From.Name+threads[0].Last.Subject+threads[0].Last.Preview != "" {
		t.Errorf("threads of facts: %+v %v", threads, err)
	}
	if _, err := s.List(t.Context(), facts, "", store.Filter{Query: "pay", Limit: 5}); code(err) != "reads_facts" {
		t.Errorf("a search: %v", err)
	}
	if _, _, err := s.Wait(t.Context(), facts, inbox.Waited{Inbox: i.Address, Subject: "Look"}); code(err) != "reads_facts" {
		t.Errorf("a wait for a subject: %v", err)
	}
	if _, err := s.Original(t.Context(), text, m.ID); code(err) != "reads_less" {
		t.Errorf("the message as it came: %v", err)
	}
	for _, a := range []inbox.Actor{text, facts} {
		if _, err := s.File(t.Context(), a, m.ID, 0); code(err) != "file_withheld" {
			t.Errorf("a file: %v", err)
		}
	}
	if got, err := s.WaitForCode(t.Context(), facts, inbox.AwaitedCode{Inbox: i.Address, From: "example.com", Timeout: time.Second}); err != nil || got.Code == nil || got.Code.Codes[0] != "4821" {
		t.Errorf("a code: %+v %v", got, err)
	}
}
