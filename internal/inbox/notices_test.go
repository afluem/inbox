package inbox_test

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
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
	log, err := n.s.Activity(n.t.Context(), person, 0, 50)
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
