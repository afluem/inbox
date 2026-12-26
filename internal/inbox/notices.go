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

// SetNotices turns on or off that the instance writes to the person who
// asks when mail starts to wait in an inbox they see.
func (s *Service) SetNotices(ctx context.Context, a Actor, on bool) error {
	if err := a.RequireRole(store.RoleApprover); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		p, err := foundPerson(store.GetAccount(ctx, q, a.ID))
		if err != nil || p.Notices == on {
			return err
		}
		if err := store.SetNotices(ctx, q, p.ID, on); err != nil {
			return err
		}
		action := "account.notices_off"
		if on {
			action = "account.notices_on"
		}
		return s.log(ctx, q, a, action, p.Email, "")
	})
}

// HideFirstSteps keeps for the person who asks whether the console shows
// them its first steps, in every browser.
func (s *Service) HideFirstSteps(ctx context.Context, a Actor, hidden bool) error {
	if err := a.RequirePerson(); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		_, err := found(0, store.HideFirstSteps(ctx, q, a.ID, hidden), "person")
		return err
	})
}

// notice asks, in the write that makes a message of an inbox wait for a
// person, for a notice about it to the notice address and to each person
// who wants one and sees the inbox, unless one was asked for within
// NoticeEvery. The message does not wait for the person who wrote it, whose
// account is writer.
func (s *Service) notice(ctx context.Context, q store.Q, inbox store.Inbox, reason, writer string) error {
	address, err := store.Setting(ctx, q, noticeSetting)
	if err != nil {
		return err
	}
	people, err := store.ListNoticed(ctx, q)
	if err != nil {
		return err
	}
	var accounts []string
	if address != "" {
		owner, err := ownerOf(ctx, q, address)
		if err != nil {
			return err
		}
		if writer == "" || owner != writer {
			accounts = append(accounts, "")
		}
	}
	for _, p := range people {
		if p.Email != address && p.ID != writer && person(p).sees(inbox.ID) {
			accounts = append(accounts, p.ID)
		}
	}
	for _, account := range accounts {
		if _, err := store.QueueNotice(ctx, q, store.Notice{InboxID: inbox.ID, AccountID: account, At: s.Now(), Reason: reason}, NoticeEvery); err != nil {
			return err
		}
	}
	if len(accounts) > 0 {
		wake(s.Notices)
	}
	return nil
}

// ownerOf answers the account with an address, or "" when it is of nobody
// here.
func ownerOf(ctx context.Context, q store.Q, address string) (string, error) {
	p, err := store.AccountByEmail(ctx, q, address)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	return p.ID, err
}

// noticed answers the address a notice goes to, or "" when nobody wants
// it any more or the person may not see the inbox now.
func (s *Service) noticed(ctx context.Context, n store.Notice) (string, error) {
	if n.AccountID == "" {
		return s.NoticeAddress(ctx)
	}
	p, err := store.GetAccount(ctx, s.DB.Read(), n.AccountID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "", nil
	case err != nil:
		return "", err
	case !p.Notices || person(p).RequireRole(store.RoleApprover) != nil || !person(p).sees(n.InboxID):
		return "", nil
	}
	return p.Email, nil
}

// kept asks for a notice about a received message that is held. A notice
// that is itself held asks for none.
func (s *Service) kept(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) error {
	if m.Status != store.Held || (m.Local && m.From == s.noticeFrom()) {
		return nil
	}
	return s.notice(ctx, q, inbox, m.HeldReason, "")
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

// SendNotices writes to the notice address and to the people who want
// notices about each inbox with one due: which inbox, why its mail waits, how much of it waits, and where a
// person decides. What a person already approved does not wait for them. It
// says nothing of what a message has in it. A notice that nothing waits for
// any more is dropped.
func (s *Service) SendNotices(ctx context.Context) error {
	due, err := store.DueNotices(ctx, s.DB.Read(), s.Now())
	if err != nil || len(due) == 0 {
		return err
	}
	for _, n := range due {
		to, err := s.noticed(ctx, n)
		if err != nil {
			return err
		}
		inbox, err := store.GetInbox(ctx, s.DB.Read(), n.InboxID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err == nil {
			account := n.AccountID
			if account == "" {
				if account, err = ownerOf(ctx, s.DB.Read(), to); err != nil {
					return err
				}
			}
			if inbox.Waiting, inbox.Held, err = store.Pending(ctx, s.DB.Read(), []string{n.InboxID}, account); err != nil {
				return err
			}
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
	failure := s.sendNotice(trying, to, inbox, n)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := s.Now()
	if n.Attempts == 0 {
		n.Since = now
	}
	action, detail, result := "notice.sent", "about "+inbox.Address+": "+waiting(inbox), ResultSent
	if failure != nil {
		said := clean(strings.ReplaceAll(failure.Error(), "\n", "; "))
		next := now.Add(Retries[min(n.Attempts, len(Retries)-1)])
		if !permanent(failure) && next.Sub(n.Since) <= noticeTries {
			s.Counts.Notices.Add(ResultRetry)
			s.Log.WarnContext(ctx, "notice", "inbox", inbox.Address, "failed", n.Attempts+1, "next", next, "error", said)
			return s.DB.Write(ctx, func(q store.Q) error { return store.DeferNotice(ctx, q, n, next) })
		}
		action, detail, result = "notice.failed", "about "+inbox.Address, ResultFailed
		if n.Attempts > 0 {
			detail += ", tried " + count(n.Attempts+1, "time") + " in " + span(now.Sub(n.Since))
		}
		detail += ": " + said
	}
	s.Counts.Notices.Add(result)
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

func (s *Service) sendNotice(ctx context.Context, to string, inbox store.Inbox, n store.Notice) error {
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
	end := "\n"
	if n.AccountID != "" {
		end = "\n\nYou turned these notices on. Turn them off in Settings: " + s.Config.PublicURL + "/settings\n"
	}
	raw, err := mail.Compose(mail.Outgoing{
		From: store.Address{Name: "Inbox", Address: s.noticeFrom()}, To: []store.Address{{Address: to}}, Subject: subject,
		MessageID: id.New("notice") + "@" + s.Config.Hostname, Date: s.Now(), Automatic: mail.Generated,
		Text: "Mail in " + inbox.Address + " waits for a person.\n\nWhy: " + n.Reason + "\nWaiting: " + waiting(inbox) + "\n\nReview: " + review +
			"\n\nApproving and releasing happen in the console, signed in. This notice has nothing of the messages themselves, and nobody reads an answer to it." + end,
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
