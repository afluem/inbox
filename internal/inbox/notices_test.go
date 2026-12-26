package inbox_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/store"
)

var (
	later = &smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 3, 0}, Message: "Try again later"}
	never = &smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "No such user"}
)

type noticed struct {
	t     *testing.T
	s     *inbox.Service
	relay *inboxtest.Relay
	inbox store.Inbox
	now   time.Time
}

func notifies(t *testing.T) *noticed {
	t.Helper()
	r := inboxtest.NewRelay(t)
	n := &noticed{t: t, s: inboxtest.New(t, config.Config{Relay: r.Config()}, zone), relay: r, now: time.Now().Truncate(time.Millisecond)}
	n.s.Now = func() time.Time { return n.now }
	n.inbox = create(t, n.s, "a")
	if _, err := n.s.SetNoticeAddress(t.Context(), person, "bia@example.com"); err != nil {
		t.Fatal(err)
	}
	return n
}

func (n *noticed) waits() store.Message {
	n.t.Helper()
	m, err := n.s.Send(n.t.Context(), agent("send"), inbox.Draft{Inbox: n.inbox.ID, To: []string{"x@new.example"}, Subject: "Hello", Text: "x"})
	if err != nil {
		n.t.Fatal(err)
	}
	return m
}

func (n *noticed) after(d time.Duration) (sent int, outcomes []string) {
	n.t.Helper()
	n.now = n.now.Add(d)
	if err := n.s.SendNotices(n.t.Context()); err != nil {
		n.t.Fatal(err)
	}
	log, err := n.s.Activity(n.t.Context(), person, "", 0, 50)
	if err != nil {
		n.t.Fatal(err)
	}
	for _, e := range log {
		if strings.HasPrefix(e.Action, "notice.") {
			outcomes = append(outcomes, e.Action+" "+e.Detail)
		}
	}
	return len(n.relay.Sent()), outcomes
}

func (n *noticed) next() time.Duration {
	n.t.Helper()
	due, err := store.DueNotices(n.t.Context(), n.s.DB.Read(), n.now.Add(72*time.Hour))
	if err != nil {
		n.t.Fatal(err)
	}
	if len(due) == 0 {
		return -1
	}
	return due[0].Next.Sub(n.now)
}

func TestNoticeIsTriedAgain(t *testing.T) {
	t.Parallel()
	n := notifies(t)
	n.relay.Refuse(later)
	n.waits()
	for try, wait := range []time.Duration{time.Minute, 5 * time.Minute} {
		if sent, outcomes := n.after(0); sent != 0 || len(outcomes) != 0 || n.next() != wait {
			t.Fatalf("after try %d: %d sent, %v, next in %s", try+1, sent, outcomes, n.next())
		}
		if sent, _ := n.after(wait - time.Millisecond); sent != 0 || n.next() != time.Millisecond {
			t.Errorf("a try before its time: next in %s", n.next())
		}
		n.now = n.now.Add(time.Millisecond)
	}
	n.waits()
	n.s = restarted(t, n.s, n.s.Key)
	n.s.Now = func() time.Time { return n.now }
	n.relay.Refuse(nil)
	sent, outcomes := n.after(0)
	if sent != 1 || len(outcomes) != 1 || outcomes[0] != "notice.sent about a@inbox.example: 2 to approve" {
		t.Fatalf("after a restart: %d sent, %v", sent, outcomes)
	}
	if got := n.relay.Sent()[0].Raw; !strings.Contains(got, "2 messages in a@inbox.example wait for you") {
		t.Errorf("the notice counts what waited before: %s", got)
	}
	if sent, outcomes := n.after(48 * time.Hour); sent != 1 || len(outcomes) != 1 || n.next() != -1 {
		t.Errorf("two days later: %d sent, %v", sent, outcomes)
	}
}

func TestNoticeIsGivenUp(t *testing.T) {
	t.Parallel()
	n := notifies(t)
	n.relay.Refuse(later)
	n.waits()
	begun, tries := n.now, 0
	for tries < 20 {
		_, outcomes := n.after(0)
		tries++
		if len(outcomes) > 0 {
			if len(outcomes) != 1 || !strings.HasPrefix(outcomes[0], "notice.failed about a@inbox.example, tried 8 times in 22 hours: ") || !strings.HasSuffix(outcomes[0], "Try again later") {
				t.Errorf("the outcome is %q", outcomes)
			}
			break
		}
		if n.now = n.now.Add(n.next()); n.now.Sub(begun) > 24*time.Hour {
			t.Fatalf("still tried %s later", n.now.Sub(begun))
		}
	}
	if tries != 8 || n.next() != -1 {
		t.Errorf("%d tries, next in %s", tries, n.next())
	}
	if page := string(metrics.Write(n.s.Counts.Notices)); !strings.Contains(page, `{result="retry"} 7`) || !strings.Contains(page, `{result="failed"} 1`) {
		t.Errorf("the tries are counted as\n%s", page)
	}
	n.relay.Refuse(nil)
	n.now = n.now.Add(inbox.NoticeEvery)
	n.waits()
	if sent, _ := n.after(0); sent != 1 {
		t.Errorf("the next message sends %d notices", sent)
	}

	n.relay.Refuse(never)
	n.now = n.now.Add(inbox.NoticeEvery)
	n.waits()
	if _, outcomes := n.after(0); len(outcomes) != 3 || !strings.HasPrefix(outcomes[0], "notice.failed about a@inbox.example: ") || !strings.HasSuffix(outcomes[0], "No such user") || n.next() != -1 {
		t.Errorf("a refusal for good: %v, next in %s", outcomes, n.next())
	}
}

func TestNoticeWithNothingToSayIsDropped(t *testing.T) {
	t.Parallel()
	n := notifies(t)
	n.relay.Refuse(later)
	m := n.waits()
	n.after(0)
	if _, err := n.s.Reject(t.Context(), person, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	n.relay.Refuse(nil)
	if sent, outcomes := n.after(time.Minute); sent != 0 || len(outcomes) != 0 || n.next() != -1 {
		t.Errorf("once decided: %d sent, %v, next in %s", sent, outcomes, n.next())
	}
	n.waits()
	if sent, _ := n.after(0); sent != 1 {
		t.Errorf("the next message sends %d notices", sent)
	}

	n.relay.Refuse(later)
	n.now = n.now.Add(inbox.NoticeEvery)
	n.waits()
	n.after(0)
	n.relay.Refuse(nil)
	if _, err := n.s.SetNoticeAddress(t.Context(), person, "eva@example.com"); err != nil {
		t.Fatal(err)
	}
	if sent, _ := n.after(0); sent != 2 || n.relay.Sent()[1].To[0] != "eva@example.com" {
		t.Errorf("with another address: %+v", n.relay.Sent())
	}

	n.relay.Refuse(later)
	n.now = n.now.Add(inbox.NoticeEvery)
	n.waits()
	n.after(0)
	if err := n.s.DeleteInbox(t.Context(), person, n.inbox.ID); err != nil {
		t.Fatal(err)
	}
	if sent, _ := n.after(time.Hour); sent != 2 || n.next() != -1 {
		t.Errorf("without its inbox: %d sent, next in %s", sent, n.next())
	}
}

func (n *noticed) to() []string {
	n.t.Helper()
	before := len(n.relay.Sent())
	n.after(0)
	var to []string
	for _, m := range n.relay.Sent()[before:] {
		if len(m.To) != 1 {
			n.t.Errorf("one notice goes to %v", m.To)
		}
		to = append(to, m.To[0])
	}
	slices.Sort(to)
	return to
}

func TestNoticesOfPeople(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := notifies(t)
	b := create(t, n.s, "b")
	tove, _ := inboxtest.Join(t, n.s, "tove@example.com", store.RoleApprover, n.inbox.ID)
	helena, _ := inboxtest.Join(t, n.s, "helena@example.com", store.RoleApprover)
	ravi, _ := inboxtest.Join(t, n.s, "ravi@example.com", store.RoleReader)
	for actor, refusal := range map[*inbox.Actor]string{new(agent("manage")): "person_required", &ravi: "role_required", &tove: "", &helena: ""} {
		if err := n.s.SetNotices(ctx, *actor, true); code(err) != refusal {
			t.Errorf("%s turns notices on: %v", actor.Name, err)
		}
	}
	waits := func(i store.Inbox) {
		t.Helper()
		n.now = n.now.Add(inbox.NoticeEvery)
		if _, err := n.s.Send(ctx, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(what string, i store.Inbox, to ...string) {
		t.Helper()
		waits(i)
		if got := n.to(); !slices.Equal(got, to) {
			t.Errorf("%s: notices go to %v, not %v", what, got, to)
		}
	}
	invitations := len(n.relay.Sent())
	want("an inbox all see", n.inbox, "bia@example.com", "helena@example.com", "tove@example.com")
	for _, m := range n.relay.Sent()[invitations:] {
		if own := strings.Contains(strings.ReplaceAll(m.Raw, "=\r\n", ""), "Turn them off in Settings"); own != (m.To[0] != "bia@example.com") {
			t.Errorf("the notice to %s says how to turn it off: %v", m.To[0], own)
		}
	}
	want("an inbox one does not see", b, "bia@example.com", "helena@example.com")
	if got := n.to(); len(got) != 0 {
		t.Errorf("sent again to %v", got)
	}
	if _, err := n.s.SetNoticeAddress(ctx, person, "helena@example.com"); err != nil {
		t.Fatal(err)
	}
	want("the notice address is a person", b, "helena@example.com")
	if _, err := n.s.SetNoticeAddress(ctx, person, ""); err != nil {
		t.Fatal(err)
	}
	want("without a notice address", n.inbox, "helena@example.com", "tove@example.com")

	for _, tc := range []struct {
		name string
		do   func() error
	}{
		{"loses the inbox", func() error { _, err := n.s.ChangePerson(ctx, person, tove.ID, nil, &[]string{b.ID}); return err }},
		{"becomes a reader", func() error {
			_, err := n.s.ChangePerson(ctx, person, tove.ID, new(store.RoleReader), nil)
			return err
		}},
		{"turns notices off", func() error { return n.s.SetNotices(ctx, tove, false) }},
		{"is removed", func() error { return n.s.RemovePerson(ctx, person, tove.ID) }},
	} {
		if _, err := n.s.ChangePerson(ctx, person, tove.ID, new(store.RoleApprover), &[]string{n.inbox.ID}); err != nil {
			t.Fatal(err)
		}
		if err := n.s.SetNotices(ctx, tove, true); err != nil {
			t.Fatal(err)
		}
		waits(n.inbox)
		if err := tc.do(); err != nil {
			t.Fatal(err)
		}
		if got := n.to(); !slices.Equal(got, []string{"helena@example.com"}) || n.next() != -1 {
			t.Errorf("a person who %s before the notice leaves: sent to %v, next in %s", tc.name, got, n.next())
		}
	}
	if err := n.s.SetNotices(ctx, helena, false); err != nil {
		t.Fatal(err)
	}
	want("nobody wants them", n.inbox)
}

func TestNoNoticeForWhoWrites(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := notifies(t)
	tove, _ := inboxtest.Join(t, n.s, "tove@example.com", store.RoleApprover)
	helena, _ := inboxtest.Join(t, n.s, "helena@example.com", store.RoleApprover)
	for _, a := range []inbox.Actor{tove, helena} {
		if err := n.s.SetNotices(ctx, a, true); err != nil {
			t.Fatal(err)
		}
	}
	set(t, n.s, n.inbox, inbox.Rules{Approvals: new(2)})
	writes := func(a inbox.Actor) {
		t.Helper()
		n.now = n.now.Add(inbox.NoticeEvery)
		if _, err := n.s.Send(ctx, a, inbox.Draft{Inbox: n.inbox.ID, To: []string{"x@new.example"}, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	writes(tove)
	if got := n.to(); !slices.Equal(got, []string{"bia@example.com", "helena@example.com"}) {
		t.Errorf("tove writes: notices go to %v", got)
	}
	writes(helena)
	if got := n.to(); !slices.Equal(got, []string{"bia@example.com", "tove@example.com"}) {
		t.Errorf("helena writes, and one of tove waits for her: notices go to %v", got)
	}
	if _, err := n.s.SetNoticeAddress(ctx, person, tove.Name); err != nil {
		t.Fatal(err)
	}
	writes(tove)
	if got := n.to(); !slices.Equal(got, []string{"helena@example.com"}) {
		t.Errorf("tove has the notice address and writes: notices go to %v", got)
	}
}

func TestNoticesOfPeopleAreTriedApart(t *testing.T) {
	t.Parallel()
	n := notifies(t)
	tove, _ := inboxtest.Join(t, n.s, "tove@example.com", store.RoleApprover)
	if err := n.s.SetNotices(t.Context(), tove, true); err != nil {
		t.Fatal(err)
	}
	n.relay.Refuse(later)
	n.waits()
	n.after(0)
	n.relay.Refuse(nil)
	if _, err := n.s.SetNoticeAddress(t.Context(), person, "eva@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := n.to(); !slices.Equal(got, []string{"eva@example.com"}) || n.next() != time.Minute {
		t.Errorf("a new notice address sends to %v, next in %s", got, n.next())
	}
	n.now = n.now.Add(time.Minute)
	if got := n.to(); !slices.Equal(got, []string{"tove@example.com"}) || n.next() != -1 {
		t.Errorf("a minute later to %v, next in %s", got, n.next())
	}
}
