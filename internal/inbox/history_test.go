package inbox_test

import (
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/store"
)

func history(t *testing.T, s *inbox.Service, id string) []store.Event {
	t.Helper()
	list, err := s.History(t.Context(), person, id)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func kinds(list []store.Event) string {
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.Kind
	}
	return strings.Join(out, " ")
}

func clock(s *inbox.Service) func(time.Duration) time.Time {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	return func(d time.Duration) time.Time {
		now = now.Add(d)
		return now
	}
}

func TestHistoryOfAReleasedMessage(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	pass := clock(s)
	i, other := create(t, s, "a"), create(t, s, "b")
	came := pass(0)
	held := receive(t, s, i.Address, letter{from: "ana@example.com", ip: bad})
	reason := "example.com did not send this message, and asks receivers not to trust such mail"
	list := history(t, s, held.ID)
	if kinds(list) != "received held" {
		t.Fatalf("the history is %q", kinds(list))
	}
	for _, e := range list {
		checks := e.Evidence.Authentication
		if e.ActorKind != inbox.System || e.ActorName != "instance" || !e.At.Equal(came) || checks == nil || checks.Result != "fail" || checks.SPF != "fail" || checks.DMARC != "reject" || e.Evidence.From != "ana@example.com" {
			t.Errorf("%s by %s %s at %s with %+v", e.Kind, e.ActorKind, e.ActorName, e.At, e.Evidence)
		}
	}
	if e := list[0].Evidence; e.Status != store.Held || e.Via != "smtp" {
		t.Errorf("received with %+v", e)
	}
	if e := list[1].Evidence; e.Reason != reason || e.ReceivePolicy != store.ReceiveAnyone {
		t.Errorf("held with %+v", e)
	}
	if _, err := s.History(t.Context(), agent("read"), held.ID); code(err) != "held" {
		t.Errorf("an agent reads the history of a held message: %v", err)
	}
	if _, err := s.Release(t.Context(), person, held.ID, strings.Repeat("x", 1001)); code(err) != "invalid" {
		t.Errorf("a note of 1001 characters: %v", err)
	}

	released := pass(90 * time.Minute)
	got, err := s.Release(t.Context(), person, held.ID, " Ana confirmed it by phone ")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != held.ID || got.Status != store.Received || !got.CreatedAt.Equal(came) || !got.DecidedAt.Equal(released) || got.HeldReason != reason || got.DecidedBy != person.Name || got.Seq <= held.Seq {
		t.Errorf("released: %s, came %s, decided %s by %q, held for %q, seq %d after %d", got.Status, got.CreatedAt, got.DecidedAt, got.DecidedBy, got.HeldReason, got.Seq, held.Seq)
	}
	if v := s.View(got); v.HeldReason != reason || v.Reason != "" || v.DecidedAt == nil || !v.CreatedAt.Equal(came) {
		t.Errorf("it shows %q, %q, %v", v.HeldReason, v.Reason, v.DecidedAt)
	}
	list = history(t, s, held.ID)
	if kinds(list) != "received held released" {
		t.Fatalf("the history is %q", kinds(list))
	}
	if e := list[2]; e.ActorKind != inbox.Person || e.ActorName != person.Name || !e.At.Equal(released) || e.Evidence.Note != "Ana confirmed it by phone" || e.Evidence.Reason != reason {
		t.Errorf("released by %s %s at %s with %+v", e.ActorKind, e.ActorName, e.At, e.Evidence)
	}
	if !list[0].At.Equal(came) {
		t.Errorf("after the release it says it came at %s", list[0].At)
	}

	pass(time.Minute)
	m, _, err := s.Wait(t.Context(), agent("read"), inbox.Waited{Inbox: i.ID, Timeout: time.Millisecond})
	if err != nil || m == nil || m.ID != held.ID {
		t.Errorf("an agent that waits after the release got %v, %v", m, err)
	}
	if list, err := s.History(t.Context(), agent("read", i.ID), held.ID); err != nil || len(list) != 3 {
		t.Errorf("an agent of the inbox reads %d events, %v", len(list), err)
	}
	if _, err := s.History(t.Context(), agent("read", other.ID), held.ID); code(err) != "not_found" {
		t.Errorf("an agent of another inbox reads the history: %v", err)
	}
	if _, err := s.History(t.Context(), inbox.Actor{Kind: inbox.APIKey, Name: "ingest", Access: store.AccessIngest}, held.ID); code(err) != "forbidden" {
		t.Errorf("a key that only hands in mail reads the history: %v", err)
	}

	if err := s.DeleteMessage(t.Context(), person, held.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.History(t.Context(), person, held.ID); code(err) != "not_found" {
		t.Errorf("the history of a deleted message: %v", err)
	}
	if left, err := store.ListEvents(t.Context(), s.DB.Read(), held.ID); err != nil || len(left) != 0 {
		t.Errorf("%d events are left, %v", len(left), err)
	}
	log, err := s.Activity(t.Context(), person, "", 0, 1)
	if err != nil || len(log) != 1 || log[0].Action != "message.deleted" || log[0].Subject != held.ID {
		t.Errorf("activity ends with %+v, %v", log, err)
	}
}

func TestHistoryOfAWrittenMessage(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	pass := clock(s)
	i := create(t, s, "a")
	asked := receive(t, s, i.Address, letter{from: "ana@example.com"})
	wrote := pass(time.Minute)
	m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, ReplyTo: asked.ID, Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	list := history(t, s, m.ID)
	if kinds(list) != "written waiting_approval" {
		t.Fatalf("the history is %q", kinds(list))
	}
	if e := list[0]; e.ActorKind != inbox.Agent || e.ActorName != "Claude" || e.Evidence.Status != store.WaitingApproval || e.Evidence.Answers != asked.ID || strings.Join(e.Evidence.To, " ") != "ana@example.com" {
		t.Errorf("written by %s %s with %+v", e.ActorKind, e.ActorName, e.Evidence)
	}
	if e := list[1]; e.ActorKind != inbox.System || e.Evidence.Reason != m.WaitingReason || e.Evidence.Reason == "" || e.Evidence.SendPolicy != store.SendApproval {
		t.Errorf("it waits by %s with %+v", e.ActorKind, e.Evidence)
	}

	approved := pass(2 * time.Hour)
	got, err := s.Approve(t.Context(), person, m.ID, "The price is right", "")
	if err != nil || !got.CreatedAt.Equal(wrote) || !got.DecidedAt.Equal(approved) {
		t.Fatalf("approved: written %s, decided %s, %v", got.CreatedAt, got.DecidedAt, err)
	}
	left := pass(time.Second)
	got.Status, got.SentAt, got.Attempts = store.Sent, left, 1
	if err := s.Record(t.Context(), got, inbox.EventSent, inbox.Attempt{Replies: []store.Reply{{Text: "queued as 4F2A"}}}); err != nil {
		t.Fatal(err)
	}
	list = history(t, s, m.ID)
	if kinds(list) != "written waiting_approval approved handed" {
		t.Fatalf("the history is %q", kinds(list))
	}
	if e := list[2]; e.ActorKind != inbox.Person || e.ActorName != person.Name || !e.At.Equal(approved) || e.Evidence.Note != "The price is right" || e.Evidence.Status != store.Queued {
		t.Errorf("approved by %s %s at %s with %+v", e.ActorKind, e.ActorName, e.At, e.Evidence)
	}
	if e := list[3]; e.ActorKind != inbox.System || !e.At.Equal(left) || e.Evidence.Through != "127.0.0.1:1" || e.Evidence.Attempt != 1 || len(e.Evidence.Replies) != 1 || e.Evidence.Replies[0].Text != "queued as 4F2A" {
		t.Errorf("handed by %s at %s with %+v", e.ActorKind, e.At, e.Evidence)
	}
	if v := s.View(got); !v.CreatedAt.Equal(wrote) || v.DecidedAt == nil || !v.DecidedAt.Equal(approved) || v.SentAt == nil || !v.SentAt.Equal(left) {
		t.Errorf("it shows written %s, decided %v, sent %v", v.CreatedAt, v.DecidedAt, v.SentAt)
	}
	if note, err := s.Get(t.Context(), agent("read"), m.ID); err != nil || note.Note != "" {
		t.Errorf("the agent reads the note of an approval: %q, %v", note.Note, err)
	}

	notice := receive(t, s, i.Address, letter{from: "mailer-daemon@plain.example", head: "Content-Type: multipart/report; report-type=delivery-status; boundary=b\r\n", body: strings.ReplaceAll("--b\n\nfailed\n--b\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mx.example\n\nFinal-Recipient: rfc822; ana@example.com\nAction: failed\nStatus: 5.1.1\nDiagnostic-Code: smtp; 550 5.1.1 no such user\n\n--b\nContent-Type: text/rfc822-headers\n\nMessage-ID: <"+m.HeaderID+">\n\n--b--", "\n", "\r\n")})
	list = history(t, s, m.ID)
	if kinds(list) != "written waiting_approval approved handed bounced" {
		t.Fatalf("the history is %q", kinds(list))
	}
	want := store.Reply{Recipient: "ana@example.com", Code: 550, Enhanced: "5.1.1", Text: "no such user"}
	if page := string(metrics.Write(s.Counts.Returned)); !strings.Contains(page, "\ninbox_returned_messages_total 1\n") {
		t.Errorf("the message that came back is counted as\n%s", page)
	}
	if e := list[4].Evidence; len(e.Replies) != 1 || e.Replies[0] != want || e.Notification != notice.ID || e.Through != "mx.example" || e.Status != store.Bounced {
		t.Errorf("bounced with %+v", e)
	}

	second, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reject(t.Context(), person, second.ID, "Ask first"); err != nil {
		t.Fatal(err)
	}
	list = history(t, s, second.ID)
	if kinds(list) != "written waiting_approval rejected" || list[2].Evidence.Note != "Ask first" || list[2].ActorName != person.Name {
		t.Errorf("the history is %q, rejected with %+v", kinds(list), list[len(list)-1])
	}
	own, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if list := history(t, s, own.ID); kinds(list) != "written" || list[0].ActorKind != inbox.Person || list[0].Evidence.Status != store.Queued {
		t.Errorf("what a person wrote has %q, %+v", kinds(list), list)
	}
}

func TestHistoryAndStateChangeTogether(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	run := func(query string) {
		t.Helper()
		err := s.DB.Write(t.Context(), func(q store.Q) error { _, err := q.ExecContext(t.Context(), query); return err })
		if err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE TRIGGER full BEFORE INSERT ON message_events WHEN NEW.kind IN ('approved', 'released', 'handed') BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	held := receive(t, s, i.Address, letter{from: "ana@example.com", ip: bad})
	if _, err := s.Release(t.Context(), person, held.ID, ""); err == nil {
		t.Error("a release without its history was stored")
	}
	if got, err := s.Get(t.Context(), person, held.ID); err != nil || got.Status != store.Held || got.Seq != held.Seq {
		t.Errorf("the message is %s at %d, %v; want held at %d", got.Status, got.Seq, err, held.Seq)
	}
	m, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(t.Context(), person, m.ID, "", ""); err == nil {
		t.Error("an approval without its history was stored")
	}
	sent := m
	sent.Status = store.Sent
	if err := s.Record(t.Context(), sent, inbox.EventSent, inbox.Attempt{}); err == nil {
		t.Error("an attempt without its history was stored")
	}
	if got, err := s.Get(t.Context(), person, m.ID); err != nil || got.Status != store.WaitingApproval || got.DecidedBy != "" {
		t.Errorf("the message is %s decided by %q, %v; want waiting", got.Status, got.DecidedBy, err)
	}
	if got := kinds(history(t, s, m.ID)); got != "written waiting_approval" {
		t.Errorf("the history is %q", got)
	}
}
