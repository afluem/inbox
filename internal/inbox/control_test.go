package inbox_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

func limited(t *testing.T, s *inbox.Service, l store.Limits) (store.Key, inbox.Actor) {
	t.Helper()
	k, secret, err := s.CreateKey(t.Context(), person, "Outreach", "send", nil, l)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.ByKey(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	return k, a
}

func kindsOf(t *testing.T, s *inbox.Service, id string) []string {
	t.Helper()
	events, err := s.History(t.Context(), person, id)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.Kind
	}
	return out
}

func TestLimitsOfAKey(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	now := time.Now()
	s.Now = func() time.Time { return now }
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	receive(t, s, i.Address, letter{from: "ana@example.com"})
	k, a := limited(t, s, store.Limits{DailyMessages: new(4), DailyNewRecipients: new(1), RecipientDomains: []string{"Example.com", "new.example", "*.corp.example"}})
	if !slices.Equal(k.Limits.RecipientDomains, []string{"example.com", "new.example", "*.corp.example"}) {
		t.Errorf("stored domains %v", k.Limits.RecipientDomains)
	}
	for _, tc := range []struct {
		name, to, status, limit, reason string
	}{
		{"someone who wrote", "ana@example.com", store.Queued, "", ""},
		{"a new recipient", "x@new.example", store.Queued, "", ""},
		{"the same new recipient", "x@new.example", store.Queued, "", ""},
		{"a second new recipient", "y@a.corp.example", store.WaitingApproval, store.LimitRecipients, "Outreach reached its limit of 1 new recipient in 24 hours, and y@a.corp.example never wrote to this inbox"},
		{"another domain", "z@other.example", store.WaitingApproval, store.LimitDomains, "Outreach may write only to example.com, new.example, *.corp.example, and z@other.example is outside that"},
		{"the last of the day", "ana@example.com", store.Queued, "", ""},
		{"one too many", "ana@example.com", store.WaitingApproval, store.LimitMessages, "Outreach reached its limit of 4 messages in 24 hours"},
	} {
		m, err := s.Send(t.Context(), a, inbox.Draft{Inbox: i.ID, To: []string{tc.to}, Subject: tc.name, Text: "x"})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if m.Status != tc.status || m.Limit != tc.limit || m.WaitingReason != tc.reason {
			t.Errorf("%s: %s %q %q", tc.name, m.Status, m.Limit, m.WaitingReason)
		}
		if tc.limit == "" {
			continue
		}
		events, err := s.History(t.Context(), a, m.ID)
		if err != nil || len(events) != 2 || events[1].Kind != store.KindWaiting || events[1].Evidence.Limit != tc.limit || events[1].Evidence.Reason != tc.reason {
			t.Errorf("%s: its history is %+v, %v", tc.name, events, err)
		}
		if v := s.View(m); v.Limit != tc.limit || v.Reason != tc.reason {
			t.Errorf("%s: it reads %q %q", tc.name, v.Limit, v.Reason)
		}
	}
	l, u, err := s.Allowance(t.Context(), a)
	if err != nil || *l.DailyMessages != 4 || u.Messages != 4 || u.NewRecipients != 1 {
		t.Errorf("the key reads %+v %+v, %v", l, u, err)
	}
	all, err := s.Usage(t.Context(), person)
	if err != nil || all[k.ID] != u {
		t.Errorf("the person reads %+v, %v", all, err)
	}
	if _, err := s.Usage(t.Context(), a); code(err) != "person_required" {
		t.Errorf("a key reads the use of all: %v", err)
	}
	now = now.Add(25 * time.Hour)
	if m, err := s.Send(t.Context(), a, inbox.Draft{Inbox: i.ID, To: []string{"y@a.corp.example"}, Text: "x"}); err != nil || m.Status != store.Queued {
		t.Errorf("a day later: %s, %v", m.Status, err)
	}
	if m, err := s.Send(t.Context(), person, inbox.Draft{Inbox: i.ID, To: []string{"z@other.example"}, Text: "x"}); err != nil || m.Status != store.Queued {
		t.Errorf("the person: %s, %v", m.Status, err)
	}
}

func TestLimitsAreForAPersonToSet(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	k, a := limited(t, s, store.Limits{DailyMessages: new(0)})
	if m, err := s.Send(t.Context(), a, inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}); err != nil || m.Limit != store.LimitMessages {
		t.Errorf("with a limit of 0: %+v, %v", m.Detail, err)
	}
	if _, err := s.SetKeyLimits(t.Context(), a, k.ID, store.Limits{}); code(err) != "person_required" {
		t.Errorf("a key lifts its limits: %v", err)
	}
	if _, err := s.SetAgentLimits(t.Context(), agent("manage"), "agt_test", store.Limits{}); code(err) != "person_required" {
		t.Errorf("an agent lifts its limits: %v", err)
	}
	for _, wrong := range []store.Limits{{DailyMessages: new(-1)}, {DailyNewRecipients: new(100001)}, {RecipientDomains: []string{"not a domain"}}, {RecipientDomains: []string{"ana@example.com"}}} {
		if _, err := s.SetKeyLimits(t.Context(), person, k.ID, wrong); code(err) != "invalid" {
			t.Errorf("%+v: %v", wrong, err)
		}
		if _, _, err := s.CreateKey(t.Context(), person, "x", "send", nil, wrong); code(err) != "invalid" {
			t.Errorf("a new key with %+v: %v", wrong, err)
		}
	}
	if _, err := s.SetKeyLimits(t.Context(), person, "key_none", store.Limits{}); code(err) != "not_found" {
		t.Errorf("a key that is not there: %v", err)
	}
	got, err := s.SetKeyLimits(t.Context(), person, k.ID, store.Limits{DailyMessages: new(5)})
	if err != nil || *got.Limits.DailyMessages != 5 {
		t.Fatalf("changed to %+v, %v", got.Limits, err)
	}
	if m, err := s.Send(t.Context(), a, inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}); err != nil || m.Status != store.Queued {
		t.Errorf("after the change: %s, %v", m.Status, err)
	}
	log, err := s.Activity(t.Context(), person, 0, 10)
	if err != nil || !slices.ContainsFunc(log, func(e store.Activity) bool {
		return e.Action == "key.changed" && e.Subject == "Outreach" && e.Detail == "5 messages a day"
	}) {
		t.Errorf("activity: %+v, %v", log, err)
	}
}

func TestRejectedMessagesDoNotCountForTheirWriter(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	_, a := limited(t, s, store.Limits{DailyMessages: new(1)})
	draft := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}
	m, err := s.Send(t.Context(), a, draft)
	if err != nil || m.Limit != "" {
		t.Fatalf("the first waits for %q, %v", m.WaitingReason, err)
	}
	if _, err := s.Reject(t.Context(), person, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Send(t.Context(), a, draft); err != nil || m.Limit != "" {
		t.Errorf("after a rejection: %q, %v", m.WaitingReason, err)
	}
}

func TestPractice(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	if _, err := s.UpdateInbox(t.Context(), agent("manage"), i.ID, inbox.Rules{Practice: new(false)}); code(err) != "person_required" {
		t.Errorf("an agent changes practice: %v", err)
	}
	set(t, s, i, inbox.Rules{Practice: new(true)})
	draft := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Subject: "Hello", Text: "x"}
	waited, err := s.Send(t.Context(), agent("send"), draft)
	if err != nil || waited.Status != store.Practice || waited.Would != store.WouldWait || waited.WaitingReason != "This inbox sends only after a person approves. This starts a conversation with x@new.example, who is not on the trusted list" {
		t.Fatalf("with approval: %s %+v, %v", waited.Status, waited.Detail, err)
	}
	if got := kindsOf(t, s, waited.ID); !slices.Equal(got, []string{store.KindWritten, store.KindPractice}) {
		t.Errorf("its history is %v", got)
	}
	events, _ := s.History(t.Context(), person, waited.ID)
	if e := events[len(events)-1]; e.Evidence.WouldHave != store.WouldWait || e.Evidence.Reason != waited.WaitingReason || e.ActorKind != inbox.System {
		t.Errorf("the event says %+v", e)
	}
	if v := s.View(waited); v.Status != store.Practice || v.WouldHave != store.WouldWait || v.Reason != waited.WaitingReason {
		t.Errorf("it reads %+v", v)
	}
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	_, k := limited(t, s, store.Limits{DailyMessages: new(1)})
	sent, err := s.Send(t.Context(), k, draft)
	if err != nil || sent.Status != store.Practice || sent.Would != store.WouldSend || sent.WaitingReason != "" {
		t.Errorf("with anyone: %s %+v, %v", sent.Status, sent.Detail, err)
	}
	if over, err := s.Send(t.Context(), k, draft); err != nil || over.Status != store.Practice || over.Would != store.WouldWait || over.Limit != store.LimitMessages {
		t.Errorf("past a limit: %s %+v, %v", over.Status, over.Detail, err)
	}
	if _, err := s.Approve(t.Context(), person, waited.ID, ""); code(err) != "not_waiting" {
		t.Errorf("approving it: %v", err)
	}
	if got, err := s.Send(t.Context(), person, draft); err != nil || got.Status != store.Queued {
		t.Errorf("the person: %s, %v", got.Status, err)
	}
	waiting, _, err := s.Pending(t.Context(), person)
	if err != nil || waiting != 0 {
		t.Errorf("%d wait, %v", waiting, err)
	}
	set(t, s, i, inbox.Rules{Practice: new(false)})
	for _, m := range []store.Message{waited, sent} {
		if got, err := s.Get(t.Context(), person, m.ID); err != nil || got.Status != store.Practice {
			t.Errorf("after practice ended it is %s, %v", got.Status, err)
		}
	}
	if got, err := s.Inbox(t.Context(), person, i.ID); err != nil || got.Practice || got.Practiced != 3 {
		t.Errorf("the inbox: practice=%v with %d, %v", got.Practice, got.Practiced, err)
	}
	if got, err := s.Send(t.Context(), agent("send"), draft); err != nil || got.Status != store.Queued {
		t.Errorf("after practice: %s, %v", got.Status, err)
	}
	set(t, s, i, inbox.Rules{Practice: new(true), Redactions: &store.Redactions{Kinds: []string{"card"}}})
	if err := s.DeleteInbox(t.Context(), agent("manage"), i.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.CreateInbox(t.Context(), agent("manage"), "a", "")
	if err != nil || !again.Practice || !slices.Equal(again.Redactions.Kinds, []string{"card"}) {
		t.Errorf("created again: practice=%v, masks %v, %v", again.Practice, again.Redactions, err)
	}
}

const secrets = "Charge 4111 1111 1111 1111 for Project Heron.\r\nYour code is 482913."

func TestRedaction(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	masks := inbox.Rules{Redactions: &store.Redactions{Kinds: []string{"code", "card"}, Patterns: []string{" project   heron ", "", "Project Heron"}}}
	if _, err := s.UpdateInbox(t.Context(), agent("manage"), i.ID, masks); code(err) != "person_required" {
		t.Errorf("an agent changes the masks: %v", err)
	}
	for _, wrong := range []store.Redactions{{Kinds: []string{"email"}}, {Patterns: []string{"ab"}}, {Patterns: []string{"a*b*c*d*e*f"}}, {Patterns: slices.Repeat([]string{"word"}, 1)[:0:0]}} {
		if len(wrong.Kinds)+len(wrong.Patterns) == 0 {
			for n := range 51 {
				wrong.Patterns = append(wrong.Patterns, "word"+strings.Repeat("x", n))
			}
		}
		if _, err := s.UpdateInbox(t.Context(), person, i.ID, inbox.Rules{Redactions: &wrong}); code(err) != "invalid" {
			t.Errorf("%v: %v", wrong, err)
		}
	}
	set(t, s, i, masks)
	if got, err := s.Inbox(t.Context(), person, i.ID); err != nil || !slices.Equal(got.Redactions.Kinds, []string{"card", "code"}) || !slices.Equal(got.Redactions.Patterns, []string{"project heron", "Project Heron"}) {
		t.Errorf("stored %+v, %v", got.Redactions, err)
	}
	verified := receive(t, s, i.Address, letter{from: "ana@example.com", body: secrets})
	unverified := receive(t, s, i.Address, letter{from: "x@plain.example", ip: bad, body: secrets})
	const masked = "Charge [card number removed] for [text removed]."
	readers := map[string]inbox.Actor{"agent": agent("manage"), "read key": key(t, s, "read"), "send key": key(t, s, "send")}
	for name, a := range readers {
		got, err := s.Get(t.Context(), a, verified.ID)
		if err != nil || got.Text != masked+"\nYour code is 482913." || !slices.Equal(got.Redacted, []string{"card", "custom"}) || !slices.Equal(got.Codes, []string{"482913"}) || strings.Contains(got.Preview, "4111") {
			t.Errorf("%s reads %q %v %v, %v", name, got.Text, got.Redacted, got.Codes, err)
		}
		got, err = s.Get(t.Context(), a, unverified.ID)
		if err != nil || got.Text != masked+"\nYour code is [code removed]." || !slices.Equal(got.Redacted, []string{"card", "code", "custom"}) || len(got.Codes) != 0 {
			t.Errorf("%s reads from an unverified sender %q %v %v, %v", name, got.Text, got.Redacted, got.Codes, err)
		}
		if _, err := s.Original(t.Context(), a, verified.ID); code(err) != "redacted" {
			t.Errorf("%s gets the message as it came: %v", name, err)
		}
		list, err := s.List(t.Context(), a, i.ID, store.Filter{Limit: 10})
		if err != nil || len(list) != 2 || strings.Contains(list[0].Preview+list[1].Preview, "4111") || !strings.Contains(list[1].Preview, "[card number removed]") || len(list[0].Redacted) != 3 {
			t.Errorf("%s lists %+v, %v", name, list, err)
		}
		threads, err := s.Threads(t.Context(), a, i.ID, store.Filter{Limit: 10})
		if err != nil || len(threads) == 0 || strings.Contains(threads[0].Last.Preview, "4111") {
			t.Errorf("%s lists the threads %+v, %v", name, threads, err)
		}
		whole, err := s.Thread(t.Context(), a, verified.ThreadID, 0, 10)
		if err != nil || len(whole) == 0 || strings.Contains(whole[0].Text, "4111") || strings.Contains(whole[0].Text, "Heron") {
			t.Errorf("%s reads the thread %+v, %v", name, whole, err)
		}
		if got := s.MaskText(a, verified, "card 5500005555555559"); got != "card [card number removed]" {
			t.Errorf("%s reads a file as %q", name, got)
		}
	}
	for name, a := range map[string]inbox.Actor{"the person": person, "a manage key": key(t, s, "manage")} {
		got, err := s.Get(t.Context(), a, unverified.ID)
		if err != nil || !strings.Contains(got.Text, "4111 1111 1111 1111 for Project Heron") || got.Redacted != nil || len(got.Codes) != 1 {
			t.Errorf("%s reads %q %v, %v", name, got.Text, got.Redacted, err)
		}
		if _, err := s.Original(t.Context(), a, unverified.ID); err != nil {
			t.Errorf("%s gets the message as it came: %v", name, err)
		}
	}
	if got := kindsOf(t, s, verified.ID); !slices.Equal(got, []string{store.KindReceived, store.KindRedacted}) {
		t.Errorf("the history of a message read three times is %v", got)
	}
	events, _ := s.History(t.Context(), person, unverified.ID)
	if e := events[len(events)-1]; e.Kind != store.KindRedacted || !slices.Equal(e.Evidence.Redacted, []string{"card", "code", "custom"}) || e.Evidence.Reader == "" || e.ActorKind != inbox.System {
		t.Errorf("the event says %+v", e)
	}
	got, _, err := s.Wait(t.Context(), agent("read"), inbox.Waited{Inbox: i.Address, Since: time.Now().Add(-time.Hour)})
	if err != nil || got == nil || strings.Contains(got.Text, "4111") {
		t.Errorf("waiting answers %+v, %v", got, err)
	}
	set(t, s, i, inbox.Rules{Redactions: &store.Redactions{}})
	if got, err := s.Get(t.Context(), agent("read"), verified.ID); err != nil || !strings.Contains(got.Text, "4111") || got.Redacted != nil {
		t.Errorf("without masks the agent reads %q, %v", got.Text, err)
	}
}

func TestRedactionOfALongMessage(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{Redactions: &store.Redactions{Kinds: []string{"card", "iban", "phone", "code"}, Patterns: []string{"aaa*aab", "*aaa*"}}})
	body := strings.Repeat(strings.Repeat("aaa 4111 1111 1111 111 ", 3)+"\r\n", 12000)
	m := receive(t, s, i.Address, letter{from: "ana@example.com", body: "4111 1111 1111 1111\r\n" + body})
	start := time.Now()
	got, err := s.Get(t.Context(), agent("read"), m.ID)
	if err != nil || !strings.HasPrefix(got.Text, "[card number removed]") || strings.Contains(got.Text, "aaa") || len(got.Text) < 100000 {
		t.Fatalf("read %d bytes ending in %q, %v", len(got.Text), got.Text[max(len(got.Text)-40, 0):], err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("masking %d bytes took %s", len(body), took)
	}
}

func TestNotices(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	now := time.Now()
	s.Now = func() time.Time { return now }
	i, owner := create(t, s, "a"), create(t, s, "owner")
	draft := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Subject: "The secret subject", Text: "The secret text"}
	notices := func() []store.Message {
		t.Helper()
		if err := s.SendNotices(t.Context()); err != nil {
			t.Fatal(err)
		}
		list, err := s.List(t.Context(), person, owner.ID, store.Filter{Limit: 10, Text: true})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if _, err := s.Send(t.Context(), agent("send"), draft); err != nil {
		t.Fatal(err)
	}
	if got := notices(); len(got) != 0 {
		t.Fatalf("%d notices without an address", len(got))
	}
	if _, err := s.SetNoticeAddress(t.Context(), agent("manage"), owner.Address); code(err) != "person_required" {
		t.Errorf("an agent sets the address: %v", err)
	}
	for _, wrong := range []string{"nobody", "nobody@inbox.example"} {
		if _, err := s.SetNoticeAddress(t.Context(), person, wrong); err == nil {
			t.Errorf("%q is accepted", wrong)
		}
	}
	if got, err := s.SetNoticeAddress(t.Context(), person, " Owner@inbox.example "); err != nil || got != owner.Address {
		t.Fatalf("set to %q, %v", got, err)
	}
	for range 2 {
		if _, err := s.Send(t.Context(), agent("send"), draft); err != nil {
			t.Fatal(err)
		}
	}
	got := notices()
	if len(got) != 1 {
		t.Fatalf("%d notices for two messages within 10 minutes", len(got))
	}
	n := got[0]
	if n.From != "notices@inbox.example" || n.Subject != "3 messages in a@inbox.example wait for you" || n.Status != store.Received {
		t.Errorf("the notice is %s from %s: %q", n.Status, n.From, n.Subject)
	}
	for _, want := range []string{"a@inbox.example", "This inbox sends only after a person approves", "3 to approve", "http://localhost:8080/review", "signed in"} {
		if !strings.Contains(n.Text, want) {
			t.Errorf("the notice does not say %q: %s", want, n.Text)
		}
	}
	if strings.Contains(n.Text+n.Subject, "secret") || strings.Contains(n.Text+n.Subject, draft.Subject) {
		t.Errorf("the notice has content of the message: %s", n.Text)
	}
	now = now.Add(9 * time.Minute)
	receive(t, s, i.Address, letter{from: "ana@example.com", ip: bad, body: "held"})
	if got := notices(); len(got) != 1 {
		t.Errorf("%d notices 9 minutes later", len(got))
	}
	now = now.Add(2 * time.Minute)
	receive(t, s, i.Address, letter{from: "ana@example.com", ip: bad, body: "held again"})
	if got = notices(); len(got) != 2 || !strings.Contains(got[0].Text, "3 to approve, 2 held") || !strings.Contains(got[0].Text, "example.com did not send this message") {
		t.Fatalf("11 minutes later: %d notices, %+v", len(got), got)
	}
	if got := notices(); len(got) != 2 {
		t.Errorf("a notice was sent twice: %d", len(got))
	}
	log, err := s.Activity(t.Context(), person, 0, 20)
	sent := 0
	for _, e := range log {
		if e.Action == "notice.sent" && e.Subject == owner.Address && e.ActorKind == inbox.System && strings.HasPrefix(e.Detail, "about a@inbox.example: ") {
			sent++
		}
	}
	if err != nil || sent != 2 {
		t.Errorf("activity has %d notices, %v: %+v", sent, err, log)
	}
	now = now.Add(time.Hour)
	if _, err := s.SetNoticeAddress(t.Context(), person, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), agent("send"), draft); err != nil {
		t.Fatal(err)
	}
	if got := notices(); len(got) != 2 {
		t.Errorf("%d notices in the inbox after the address moved", len(got))
	}
	log, err = s.Activity(t.Context(), person, 0, 3)
	if err != nil || !slices.ContainsFunc(log, func(e store.Activity) bool { return e.Action == "notice.failed" && e.Subject == "ana@example.com" }) {
		t.Errorf("a notice the relay did not take: %+v, %v", log, err)
	}
	now = now.Add(time.Hour)
	if _, err := s.SetNoticeAddress(t.Context(), person, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), agent("send"), draft); err != nil {
		t.Fatal(err)
	}
	if due, err := store.PendingNotices(t.Context(), s.DB.Read()); err != nil || len(due) != 0 {
		t.Errorf("%d notices due without an address, %v", len(due), err)
	}
}

func TestControlsWithTheOutboundCheck(t *testing.T) {
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone), Redactions: &store.Redactions{Kinds: []string{"code", "card"}}})
	mail := receive(t, s, i.Address, letter{from: "x@plain.example", ip: bad, body: secrets})
	_, k := limited(t, s, store.Limits{DailyMessages: new(0)})
	if got, err := s.Get(t.Context(), k, mail.ID); err != nil || strings.Contains(got.Text, "482913") || len(got.Codes) != 0 {
		t.Fatalf("the key reads %q %v, %v", got.Text, got.Codes, err)
	}
	const found, limit = "This message has a one-time code that arrived in this inbox in the last 24 hours, so a person decides", "Outreach reached its limit of 0 messages in 24 hours"
	both, err := s.Send(t.Context(), k, inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, Subject: "Hello", Text: "It is 482 913."})
	if err != nil || both.Status != store.WaitingApproval || both.WaitingReason != found+". "+limit || both.Limit != store.LimitMessages {
		t.Errorf("a code past a limit: %s %q %q, %v", both.Status, both.WaitingReason, both.Limit, err)
	}
	before := len(kindsOf(t, s, mail.ID))
	answer, err := s.Send(t.Context(), k, inbox.Draft{Inbox: i.ID, ReplyTo: mail.ID, Text: "Thank you."})
	if err != nil || answer.Subject != "Re: Hello" || !strings.HasSuffix(answer.WaitingReason, limit) {
		t.Errorf("an answer: %q %q, %v", answer.Subject, answer.WaitingReason, err)
	}
	if after := kindsOf(t, s, mail.ID); len(after) != before {
		t.Errorf("answering a message read it for the key: %v", after)
	}
	set(t, s, i, inbox.Rules{Practice: new(true)})
	kept, err := s.Send(t.Context(), agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"ana@example.com"}, Subject: "Hello", Text: "The password is hunter2abc9."})
	const secret = "This message has what looks like a secret, after the words \"password\", so a person decides"
	if err != nil || kept.Status != store.Practice || kept.Would != store.WouldWait || kept.WaitingReason != secret {
		t.Fatalf("a secret in practice: %s %q %q, %v", kept.Status, kept.Would, kept.WaitingReason, err)
	}
	events, err := s.History(t.Context(), person, kept.ID)
	if e := events[len(events)-1]; err != nil || e.Kind != store.KindPractice || e.Evidence.WouldHave != store.WouldWait || e.Evidence.Reason != secret {
		t.Errorf("its history ends with %+v, %v", e, err)
	}
}
