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
)

const (
	noticeSetting = "notice_address"

	// NoticeEvery is the least time between two notices about one inbox.
	NoticeEvery = 10 * time.Minute
)

func (s *Service) noticeFrom() string { return "notices@" + s.Config.Hostname }

// NoticeAddress answers where the instance writes when mail starts to
// wait for a person, or "".
func (s *Service) NoticeAddress(ctx context.Context) (string, error) {
	return store.Setting(ctx, s.DB.Read(), noticeSetting)
}

// SetNoticeAddress sets where the instance writes when a message starts
// to wait for approval or is held; "" stops the notices.
func (s *Service) SetNoticeAddress(ctx context.Context, a Actor, address string) (string, error) {
	if err := a.RequirePerson(); err != nil {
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
	return address, s.DB.Write(ctx, func(q store.Q) error {
		if err := store.SetSetting(ctx, q, noticeSetting, address); err != nil {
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
// leaves as other mail does, is tried once, and Activity records what
// became of it.
func (s *Service) SendNotices(ctx context.Context) error {
	due, err := store.PendingNotices(ctx, s.DB.Read())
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
		action, detail := "", ""
		if err == nil && to != "" && inbox.Waiting+inbox.Held > 0 {
			action, detail = "notice.sent", "about "+inbox.Address+": "+waiting(inbox)
			if err := s.sendNotice(ctx, to, inbox, n.Reason); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				action, detail = "notice.failed", "about "+inbox.Address+": "+clean(strings.ReplaceAll(err.Error(), "\n", "; "))
			}
		}
		err = s.DB.Write(ctx, func(q store.Q) error {
			if err := store.SettleNotice(ctx, q, n.InboxID); err != nil || action == "" {
				return err
			}
			return s.log(ctx, q, itself, action, to, detail)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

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
		err = errors.New(strings.Join(res.Refused, "; "))
	}
	return err
}
