package inbox_test

import (
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/store"
)

// pair is an inbox where two people approve, an administrator and an
// approver.
type pair struct {
	*testing.T

	s           *inbox.Service
	i           store.Inbox
	ana, marina inbox.Actor
}

func twoApprove(t *testing.T) pair {
	t.Helper()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	marina, _ := inboxtest.Join(t, s, "marina@example.com", store.RoleApprover, i.ID)
	set(t, s, i, inbox.Rules{Approvals: new(2)})
	return pair{t, s, i, person, marina}
}

func (p pair) write(a inbox.Actor) store.Message {
	p.Helper()
	m, err := p.s.Send(p.Context(), a, inbox.Draft{Inbox: p.i.ID, To: []string{"x@new.example"}, Text: "hi"})
	if err != nil {
		p.Fatal(err)
	}
	return m
}

// waits counts what the badge of a person says there is to approve.
func (p pair) waits(a inbox.Actor) int {
	p.Helper()
	n, _, err := p.s.Pending(p.Context(), a)
	if err != nil {
		p.Fatal(err)
	}
	return n
}

func by(m store.Message) string {
	var names []string
	for _, a := range m.Approvals {
		names = append(names, a.By)
	}
	return strings.Join(names, " ")
}

func TestTwoPeopleApprove(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := twoApprove(t)
	m := p.write(agent("send"))
	if m.Status != store.WaitingApproval || m.Needed != 2 || len(m.Approvals) != 0 || !strings.Contains(m.WaitingReason, "two people") {
		t.Fatalf("an agent wrote %s for %d, %q", m.Status, m.Needed, m.WaitingReason)
	}
	got, err := p.s.Approve(ctx, p.marina, m.ID, "I checked the amount", "")
	if err != nil || got.Status != store.WaitingApproval || got.DecidedBy != "" || !got.DecidedAt.IsZero() || by(got) != p.marina.Name {
		t.Fatalf("after one approval it is %s, approved by %q and decided by %q, %v", got.Status, by(got), got.DecidedBy, err)
	}
	if v := p.s.View(got); v.ApprovalsNeeded != 2 || len(v.Approvals) != 1 || v.Approvals[0].By != p.marina.Name || v.Approvals[0].At.IsZero() {
		t.Errorf("the API says %+v of %d", v.Approvals, v.ApprovalsNeeded)
	}
	if v := inbox.Summarize(got); v.ApprovalsNeeded != 2 || len(v.Approvals) != 1 {
		t.Errorf("a list says %+v of %d", v.Approvals, v.ApprovalsNeeded)
	}
	if mine, others := p.waits(p.marina), p.waits(p.ana); mine != 0 || others != 1 {
		t.Errorf("%d wait for who approved, and %d for somebody else", mine, others)
	}
	if _, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); code(err) != "already_approved" {
		t.Errorf("the same person again: %v", err)
	}
	got, err = p.s.Approve(ctx, p.ana, m.ID, "", "")
	if err != nil || got.Status != store.Queued || got.DecidedBy != p.ana.Name || by(got) != p.marina.Name+" "+p.ana.Name {
		t.Fatalf("after two approvals it is %s, approved by %q and decided by %q, %v", got.Status, by(got), got.DecidedBy, err)
	}
	if v := p.s.View(got); v.ApprovalsNeeded != 0 || len(v.Approvals) != 2 {
		t.Errorf("the API says %+v of %d", v.Approvals, v.ApprovalsNeeded)
	}
	list := history(t, p.s, m.ID)
	if kinds(list) != "written waiting_approval approved approved" {
		t.Fatalf("the history is %s", kinds(list))
	}
	first, second := list[2], list[3]
	if e := first.Evidence; first.ActorName != p.marina.Name || e.Status != store.WaitingApproval || e.Approvals != 1 || e.ApprovalsNeeded != 2 || e.Note != "I checked the amount" {
		t.Errorf("the first approval is %+v", first)
	}
	if e := second.Evidence; second.ActorName != p.ana.Name || e.Status != store.Queued || e.Approvals != 2 {
		t.Errorf("the second approval is %+v", second)
	}
}

func TestWhoWritesApprovesOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := twoApprove(t)
	m := p.write(p.marina)
	if m.Status != store.WaitingApproval || by(m) != p.marina.Name {
		t.Fatalf("a person wrote %s, approved by %q", m.Status, by(m))
	}
	if mine, others := p.waits(p.marina), p.waits(p.ana); mine != 0 || others != 1 {
		t.Errorf("%d wait for who wrote, and %d for somebody else", mine, others)
	}
	if _, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); code(err) != "already_approved" {
		t.Errorf("who wrote it approves: %v", err)
	}
	if got, err := p.s.Approve(ctx, p.ana, m.ID, "", ""); err != nil || got.Status != store.Queued || by(got) != p.marina.Name+" "+p.ana.Name {
		t.Errorf("somebody else approves: %s by %q, %v", got.Status, by(got), err)
	}
	m = p.write(p.marina)
	if got, err := p.s.Reject(ctx, p.marina, m.ID, ""); err != nil || got.Status != store.Rejected {
		t.Errorf("who wrote it takes it back: %s, %v", got.Status, err)
	}
	m = p.write(agent("send"))
	if _, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := p.s.Reject(ctx, p.ana, m.ID, "No"); err != nil || got.Status != store.Rejected || got.DecidedBy != p.ana.Name {
		t.Errorf("one person rejects what another approved: %s, %v", got.Status, err)
	}
}

func TestAPersonWaitsWhereAnAgentWould(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := twoApprove(t)
	asked := receive(t, p.s, p.i.Address, letter{from: "ana@example.com"})
	set(t, p.s, p.i, inbox.Rules{SendPolicy: new(store.SendReplies)})
	if m, err := p.s.Send(ctx, p.marina, inbox.Draft{Inbox: p.i.ID, ReplyTo: asked.ID, Text: "hi"}); err != nil || m.Status != store.Queued {
		t.Errorf("an answer to a verified sender: %s, %v", m.Status, err)
	}
	if m := p.write(p.marina); m.Status != store.WaitingApproval {
		t.Errorf("a message to a stranger: %s", m.Status)
	}
	set(t, p.s, p.i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	if m := p.write(p.marina); m.Status != store.Queued {
		t.Errorf("a message to anyone: %s", m.Status)
	}
	if m, err := p.s.Send(ctx, p.marina, inbox.Draft{Inbox: p.i.ID, To: []string{"x@new.example"}, Text: "The password is hunter22-Kx9"}); err != nil || m.Status != store.WaitingApproval || by(m) != p.marina.Name {
		t.Errorf("a message with a password to anyone: %s, %v", m.Status, err)
	}
	set(t, p.s, p.i, inbox.Rules{SendPolicy: new(store.SendApproval), Practice: new(true)})
	if m := p.write(p.marina); m.Status != store.WaitingApproval {
		t.Errorf("a person in an inbox in practice: %s", m.Status)
	}
}

func TestApprovalOfSomebodyWhoLeft(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for name, leave := range map[string]func(p pair, bia inbox.Actor) error{
		"removed": func(p pair, bia inbox.Actor) error { return p.s.RemovePerson(ctx, p.ana, bia.ID) },
		"a reader now": func(p pair, bia inbox.Actor) error {
			return errOf(p.s.ChangePerson(ctx, p.ana, bia.ID, new(store.RoleReader), nil))
		},
		"with a new password from the command line": func(p pair, bia inbox.Actor) error {
			return p.s.ResetPassword(ctx, bia.Name, "a new password for bia")
		},
		"of other inboxes now": func(p pair, bia inbox.Actor) error {
			other := create(p.T, p.s, "other")
			return errOf(p.s.ChangePerson(ctx, p.ana, bia.ID, nil, &[]string{other.ID}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := twoApprove(t)
			bia, _ := inboxtest.Join(t, p.s, "bia@example.com", store.RoleApprover, p.i.ID)
			m := p.write(agent("send"))
			if _, err := p.s.Approve(ctx, bia, m.ID, "", ""); err != nil {
				t.Fatal(err)
			}
			if err := leave(p, bia); err != nil {
				t.Fatal(err)
			}
			if got, err := p.s.Get(ctx, p.marina, m.ID); err != nil || len(got.Approvals) != 0 {
				t.Errorf("the message says %q approved it, %v", by(got), err)
			}
			list, err := p.s.List(ctx, p.marina, "", store.Filter{Status: store.WaitingApproval, Limit: 5})
			if err != nil || len(list) != 1 || len(list[0].Approvals) != 0 {
				t.Errorf("the list says %+v, %v", list, err)
			}
			threads, err := p.s.Threads(ctx, p.marina, "", store.Filter{Status: store.WaitingApproval, Limit: 5})
			if err != nil || len(threads) != 1 || len(threads[0].Last.Approvals) != 0 {
				t.Errorf("the threads say %+v, %v", threads, err)
			}
			if got, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); err != nil || got.Status != store.WaitingApproval || by(got) != p.marina.Name {
				t.Errorf("one approval that counts: %s by %q, %v", got.Status, by(got), err)
			}
			if got, err := p.s.Approve(ctx, p.ana, m.ID, "", ""); err != nil || got.Status != store.Queued {
				t.Errorf("two that count: %s, %v", got.Status, err)
			}
		})
	}
}

func TestTheRuleFollowsTheInbox(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := twoApprove(t)
	m := p.write(agent("send"))
	if _, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	set(t, p.s, p.i, inbox.Rules{Approvals: new(1)})
	if n := p.waits(p.marina); n != 1 {
		t.Errorf("%d wait for who approved, once one person is enough", n)
	}
	if got, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); err != nil || got.Status != store.Queued || by(got) != p.marina.Name {
		t.Errorf("one person is enough: %s by %q, %v", got.Status, by(got), err)
	}
	if m := p.write(p.marina); m.Status != store.Queued || len(m.Approvals) != 0 {
		t.Errorf("a person writes: %s", m.Status)
	}
	m = p.write(agent("send"))
	set(t, p.s, p.i, inbox.Rules{Approvals: new(2)})
	if got, err := p.s.Approve(ctx, p.ana, m.ID, "", ""); err != nil || got.Status != store.WaitingApproval {
		t.Errorf("what waits follows the new rule: %s, %v", got.Status, err)
	}
	if err := p.s.DeleteInbox(ctx, agent("manage"), p.i.ID); err != nil {
		t.Fatal(err)
	}
	again, err := p.s.CreateInbox(ctx, agent("manage"), "a", "")
	if err != nil || again.Approvals != 2 {
		t.Errorf("an agent made the inbox again with %d approvals, %v", again.Approvals, err)
	}
	set(t, p.s, again, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	if err := p.s.DeleteInbox(ctx, p.ana, again.ID); err != nil {
		t.Fatal(err)
	}
	again, err = p.s.CreateInbox(ctx, p.ana, "a", "")
	if err != nil || again.Approvals != 2 || again.SendPolicy != store.SendApproval {
		t.Errorf("a person made the inbox again with %d approvals, which sends %s, %v", again.Approvals, again.SendPolicy, err)
	}
	log, err := p.s.Activity(ctx, p.ana, "", 0, 1)
	if err != nil || log[0].Action != "inbox.created" || !strings.Contains(log[0].Detail, "two people") {
		t.Errorf("the log says %+v, %v", log, err)
	}
}

func TestTheRuleStartsWhileAPersonWrites(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := twoApprove(t)
	set(t, p.s, p.i, inbox.Rules{SendPolicy: new(store.SendAnyone), Approvals: new(1)})
	now, started := p.s.Now, false
	p.s.Now = func() time.Time {
		if !started {
			started = true
			set(t, p.s, p.i, inbox.Rules{Approvals: new(2)})
		}
		return now()
	}
	m, err := p.s.Send(ctx, p.marina, inbox.Draft{Inbox: p.i.ID, To: []string{"x@new.example"}, Text: "The password is hunter22-Kx9"})
	if err != nil || !started || m.Status != store.WaitingApproval {
		t.Errorf("a message with a password, written as the rule starts: %s, %v", m.Status, err)
	}
}

func TestApprovalWithoutThePasskeyEveryoneNeeds(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p := twoApprove(t)
	p.s.Passkeys = passkey.New("https://inbox.example")
	addPasskey(t, p.s, p.ana, "Phone")
	m := p.write(agent("send"))
	if _, err := p.s.Approve(ctx, p.marina, m.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.s.RequirePasskeys(ctx, p.ana, true); err != nil {
		t.Fatal(err)
	}
	if got, err := p.s.Approve(ctx, p.ana, m.ID, "", ""); err != nil || got.Status != store.WaitingApproval || by(got) != p.ana.Name {
		t.Errorf("without the passkey of who approved first: %s by %q, %v", got.Status, by(got), err)
	}
}

func TestWhoAsksForTwoPeople(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i, other := create(t, s, "a"), create(t, s, "other")
	if i.Approvals != 1 {
		t.Errorf("a new inbox asks for %d", i.Approvals)
	}
	two := func(a inbox.Actor) error { return errOf(s.UpdateInbox(ctx, a, i.ID, inbox.Rules{Approvals: new(2)})) }
	inboxtest.Join(t, s, "reader@example.com", store.RoleReader)
	inboxtest.Join(t, s, "elsewhere@example.com", store.RoleApprover, other.ID)
	if err := two(person); code(err) != "too_few_people" || !strings.Contains(err.Error(), "1 person can") {
		t.Errorf("with one person who can approve: %v", err)
	}
	marina, _ := inboxtest.Join(t, s, "marina@example.com", store.RoleApprover)
	for name, err := range map[string]error{"an approver": two(marina), "an agent": two(agent("manage"))} {
		if c := code(err); c != "role_required" && c != "person_required" {
			t.Errorf("%s asks for two people: %v", name, err)
		}
	}
	if err := two(person); err != nil {
		t.Error(err)
	}
	for _, n := range []int{0, 3, -1} {
		if _, err := s.UpdateInbox(ctx, person, i.ID, inbox.Rules{Approvals: &n}); code(err) != "invalid" {
			t.Errorf("%d approvals: %v", n, err)
		}
	}
	if log := actions(t, s); log[0] != "inbox.changed "+i.Address {
		t.Errorf("the log says %q", log[0])
	}
}
