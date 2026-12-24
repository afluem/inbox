package inbox

import (
	"context"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
)

const (
	noticeSetting = "notice_address"

	// NoticeEvery is the least time between two notices about one inbox.
	NoticeEvery = 10 * time.Minute

	noticeTries   = 24 * time.Hour
	noticeTimeout = time.Minute
)

// Retries is how long after each failed try to send a message the next
// one comes.
var Retries = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

func (s *Service) noticeFrom() string { return "notices@" + s.Config.Hostname }

// NoticeAddress answers where the instance writes when mail starts to
// wait for a person, or "".
func (s *Service) NoticeAddress(ctx context.Context) (string, error) {
	return store.Setting(ctx, s.DB.Read(), noticeSetting)
}

// SetNoticeAddress sets where the instance writes when a message starts
// to wait for approval or is held; "" stops the notices. A notice that
// waits for another try goes to the new address now.
func (s *Service) SetNoticeAddress(ctx context.Context, a Actor, address string) (string, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return "", err
	}
	if address = strings.TrimSpace(address); address != "" {
		p, err := netmail.ParseAddress(address)
		if err != nil || !deliverable(p.Address) {
			return "", invalid("notice_address: %q is not an email address", address)
		}
		address = strings.ToLower(p.Address)
		if err := s.reachable(ctx, []string{address}); err != nil {
			return "", err
		}
	}
	defer wake(s.Notices)
	return address, s.write(ctx, a, func(q store.Q) error {
		if err := store.SetSetting(ctx, q, noticeSetting, address); err != nil {
			return err
		}
		if err := store.RestartNotices(ctx, q, s.Now()); err != nil {
			return err
		}
		return s.log(ctx, q, a, "notices.changed", address, "")
	})
}

// notice asks, in the write that makes a message of an inbox wait for a
// person, for a notice about it, unless one was asked for within
// NoticeEvery or nobody set an address.
func (s *Service) notice(ctx context.Context, q store.Q, inbox store.Inbox, reason string) error {
	to, err := store.Setting(ctx, q, noticeSetting)
	if err != nil || to == "" {
		return err
	}
	if _, err := store.QueueNotice(ctx, q, store.Notice{InboxID: inbox.ID, At: s.Now(), Reason: reason}, NoticeEvery); err != nil {
		return err
	}
	wake(s.Notices)
	return nil
}

// kept asks for a notice about a received message that is held. A notice
// that is itself held asks for none.
func (s *Service) kept(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) error {
	if m.Status != store.Held || (m.Local && m.From == s.noticeFrom()) {
		return nil
	}
	return s.notice(ctx, q, inbox, m.HeldReason)
}

// Notify sends the notices that are due until ctx ends, looking for them
// when one is asked for and every so often.
func (s *Service) Notify(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.SendNotices(ctx); err != nil && ctx.Err() == nil {
			s.Log.ErrorContext(ctx, "notices", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.Notices:
		case <-t.C:
		}
	}
}

// SendNotices writes to the notice address about each inbox with a notice
// due: which inbox, why its mail waits, how much of it waits, and where a
// person decides. It says nothing of what a message has in it. A notice
// that nothing waits for any more is dropped.
func (s *Service) SendNotices(ctx context.Context) error {
	due, err := store.DueNotices(ctx, s.DB.Read(), s.Now())
	if err != nil || len(due) == 0 {
		return err
	}
	to, err := s.NoticeAddress(ctx)
	if err != nil {
		return err
	}
	for _, n := range due {
		inbox, err := store.GetInbox(ctx, s.DB.Read(), n.InboxID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err != nil || to == "" || inbox.Waiting+inbox.Held == 0 {
			if err := s.DB.Write(ctx, func(q store.Q) error { return store.DropNotice(ctx, q, n) }); err != nil {
				return err
			}
			continue
		}
		if err := s.tryNotice(ctx, to, inbox, n); err != nil {
			return err
		}
	}
	return nil
}

// tryNotice sends one notice. One that fails for a reason that may pass
// is tried again when other mail is, for up to noticeTries since the
// first try. Activity records what became of it in the end, and not each try.
func (s *Service) tryNotice(ctx context.Context, to string, inbox store.Inbox, n store.Notice) error {
	trying, cancel := context.WithTimeout(ctx, noticeTimeout)
	failure := s.sendNotice(trying, to, inbox, n.Reason)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := s.Now()
	if n.Attempts == 0 {
		n.Since = now
	}
	action, detail := "notice.sent", "about "+inbox.Address+": "+waiting(inbox)
	if failure != nil {
		said := clean(strings.ReplaceAll(failure.Error(), "\n", "; "))
		next := now.Add(Retries[min(n.Attempts, len(Retries)-1)])
		if !permanent(failure) && next.Sub(n.Since) <= noticeTries {
			s.Log.WarnContext(ctx, "notice", "inbox", inbox.Address, "failed", n.Attempts+1, "next", next, "error", said)
			return s.DB.Write(ctx, func(q store.Q) error { return store.DeferNotice(ctx, q, n, next) })
		}
		action, detail = "notice.failed", "about "+inbox.Address
		if n.Attempts > 0 {
			detail += ", tried " + count(n.Attempts+1, "time") + " in " + span(now.Sub(n.Since))
		}
		detail += ": " + said
	}
	return s.DB.Write(ctx, func(q store.Q) error {
		if err := store.SettleNotice(ctx, q, n, now, NoticeEvery); err != nil {
			return err
		}
		return s.log(ctx, q, itself, action, to, detail)
	})
}

func span(d time.Duration) string {
	if d >= time.Hour {
		return count(int(d.Hours()), "hour")
	}
	return count(int(d.Minutes()), "minute")
}

// permanent reports whether an error to send says that another try would
// end the same: a refusal of the instance, or an answer of the other
// server from 500 on.
func permanent(err error) bool {
	var refusal *Error
	if errors.As(err, &refusal) || errors.Is(err, errRefused) {
		return true
	}
	said, ok := transport.Answered(err)
	return ok && said.Code >= 500
}

var errRefused = errors.New("refused")

func waiting(i store.Inbox) string {
	var parts []string
	if i.Waiting > 0 {
		parts = append(parts, fmt.Sprintf("%d to approve", i.Waiting))
	}
	if i.Held > 0 {
		parts = append(parts, fmt.Sprintf("%d held", i.Held))
	}
	return strings.Join(parts, ", ")
}

func (s *Service) sendNotice(ctx context.Context, to string, inbox store.Inbox, reason string) error {
	review := s.Config.PublicURL + "/review"
	if inbox.Waiting == 0 {
		review += "?tab=held"
	}
	subject := count(inbox.Waiting+inbox.Held, "message") + " in " + inbox.Address
	if inbox.Waiting+inbox.Held == 1 {
		subject += " waits for you"
	} else {
		subject += " wait for you"
	}
	raw, err := mail.Compose(mail.Outgoing{
		From: store.Address{Name: "Inbox", Address: s.noticeFrom()}, To: []store.Address{{Address: to}}, Subject: subject,
		MessageID: id.New("notice") + "@" + s.Config.Hostname, Date: s.Now(),
		Text: "Mail in " + inbox.Address + " waits for a person.\n\nWhy: " + reason + "\nWaiting: " + waiting(inbox) + "\n\nReview: " + review +
			"\n\nApproving and releasing happen in the console, signed in. This notice has nothing of the messages themselves, and nobody reads an answer to it.\n",
	})
	if err != nil {
		return err
	}
	local, remote, err := s.Local(ctx, []string{to})
	if err != nil {
		return err
	}
	if len(local) > 0 {
		_, err := s.Receive(ctx, Envelope{To: local, Local: true}, strings.NewReader(string(raw)))
		return err
	}
	res, err := s.Submit(ctx, s.noticeFrom(), remote, strings.NewReader(string(raw)))
	if err == nil && len(res.Refused) > 0 {
		err = fmt.Errorf("%w: %s", errRefused, strings.Join(res.Refused, "; "))
	}
	return err
}
