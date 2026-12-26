package inbox

import (
	"cmp"
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/afluem/bounce"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/store"
)

const (
	// Mail that came back in a day before an agent, an API key or a domain
	// sends nothing without a person. Below returnShare of what it wrote,
	// one in so many, it is what any sender meets.
	actorReturns     = 3
	domainReturns    = 10
	domainComplaints = 3
	returnShare      = 50

	// disabledTwice is how many messages to a mailbox that is off come back
	// before the address gets no more.
	disabledTwice = 2

	// gmailBulk is how many messages in 24 hours make a domain a bulk sender
	// for Gmail, and gmailNear where the instance warns.
	gmailBulk = 5000
	gmailNear = 4000

	returnMark = "b-"
	overdue    = 100
)

// ErrAltered means that the stored bytes of a message are not those that
// were written, and that somebody may have approved.
var ErrAltered = errors.New("the stored message is not the one that was written, so it was not sent")

// Whole answers ErrAltered unless raw has the bytes a message was written
// with. It leaves raw at its start.
func Whole(m store.Message, raw io.ReadSeeker) error {
	if m.Review == nil || m.Review.SHA256 == "" {
		return nil
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, raw); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != m.Review.SHA256 {
		return ErrAltered
	}
	_, err := raw.Seek(0, io.SeekStart)
	return err
}

// ReturnPath answers the address that a message comes back to: the inbox,
// with a mark that only this instance can make for the message, so that a
// report that names nothing else still finds it. A relay may take mail from
// one address alone, so only mail that the instance delivers itself has it.
func (s *Service) ReturnPath(m store.Message) (from, mark string) {
	r := s.Relay()
	local, domain, ok := strings.Cut(m.From, "@")
	if r == nil || !r.Direct || !ok {
		return m.From, ""
	}
	key, err := hkdf.Key(sha256.New, s.Key, nil, "return "+m.ID, 10)
	if err != nil {
		return m.From, ""
	}
	mark = returnMark + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key))
	if len(local)+1+len(mark) > 64 {
		return m.From, ""
	}
	return local + "+" + mark + "@" + domain, mark
}

// markIn answers the mark in the address a report came to, or "".
func markIn(address string) string {
	local, _, _ := strings.Cut(strings.ToLower(address), "@")
	_, mark, _ := strings.Cut(local, "+")
	if !strings.HasPrefix(mark, returnMark) {
		return ""
	}
	return mark
}

// answers looks at what the other servers said about each recipient of a
// message, and counts those that will never get it.
func (s *Service) answers(ctx context.Context, q store.Q, m store.Message, remote []string, replies []store.Reply) error {
	for _, r := range replies {
		stage := bounce.StageRCPT
		if r.Recipient == "" {
			if len(remote) != 1 {
				continue
			}
			r.Recipient, stage = remote[0], bounce.StageUnknown
		}
		if r.Code < 500 {
			continue
		}
		said, err := bounce.NewReply(r.Code, strings.TrimSpace(r.Enhanced+" "+r.Text))
		if err != nil {
			continue
		}
		if err := s.cameBack(ctx, q, m, r.Recipient, bounce.ClassifyReply(said, stage), strings.TrimSpace(fmt.Sprintf("%d %s %s", r.Code, r.Enhanced, r.Text))); err != nil {
			return err
		}
	}
	return nil
}

// cameBack counts mail to an address that came back. An address that does
// not exist gets no more mail. One that refused the message or its sender
// does, since that says nothing about the address.
func (s *Service) cameBack(ctx context.Context, q store.Q, m store.Message, address string, r bounce.Result, said string) error {
	address = strings.ToLower(address)
	kind := ""
	switch {
	case r.Suppression == bounce.SuppressionConsider:
		kind = store.ReturnHard
	case r.Category == bounce.CategoryMailboxDisabled:
		kind = store.ReturnDisabled
	case r.Category == bounce.CategoryPolicy, r.Category == bounce.CategorySenderAuthentication, r.Category == bounce.CategoryContent:
		kind = store.ReturnRefusal
	default:
		return nil
	}
	_, err := s.returnedAs(ctx, q, m, address, kind, said)
	return err
}

// returnedAs counts a return and does what follows from it, and reports
// whether it is the first of its kind for the message and the address.
func (s *Service) returnedAs(ctx context.Context, q store.Q, m store.Message, address, kind, said string) (fresh bool, err error) {
	_, domain, _ := strings.Cut(m.Inbox, "@")
	fresh, err = store.CountReturn(ctx, q, m, address, kind, domain, s.Now())
	if err != nil || !fresh {
		return fresh, err
	}
	reason := store.SuppressedBounce
	switch kind {
	case store.ReturnRefusal:
		return fresh, nil
	case store.ReturnDisabled:
		if n, err := store.ReturnsOf(ctx, q, address, kind); err != nil || n < disabledTwice {
			return fresh, err
		}
	case store.ReturnComplaint:
		reason = store.SuppressedComplaint
	}
	if _, err := s.suppress(ctx, q, m, address, reason, said); err != nil {
		return fresh, err
	}
	return fresh, s.brake(ctx, q, m, domain)
}

// suppress keeps mail from an address from now on, for what came of a
// message, and reports whether that is new.
func (s *Service) suppress(ctx context.Context, q store.Q, m store.Message, address, reason, said string) (added bool, err error) {
	added, err = store.Suppress(ctx, q, store.Suppression{Address: address, Reason: reason, Detail: clean(said), MessageID: m.ID, By: itself.Name, CreatedAt: s.Now()})
	if err != nil || !added {
		return false, err
	}
	return true, s.log(ctx, q, itself, "address.suppressed", address, reason+": "+clean(said))
}

// brake stops an agent, an API key or a domain from sending without a
// person when too much of its mail came back.
func (s *Service) brake(ctx context.Context, q store.Q, m store.Message, domain string) error {
	since := s.Now().Add(-day)
	pause := func(kind, subject, name, reason string) error {
		added, err := store.PauseSending(ctx, q, store.Pause{Kind: kind, Subject: subject, Name: name, Reason: reason, At: s.Now()})
		if err != nil || !added {
			return err
		}
		return s.log(ctx, q, itself, "sending.paused", name, reason)
	}
	if m.Writer != "" && m.WriterKind != Person {
		back, err := store.Returns(ctx, q, m.Writer, "", since)
		if err != nil {
			return err
		}
		wrote, _, err := store.ActorUsage(ctx, q, m.Writer, since, []string{})
		if err != nil {
			return err
		}
		if reason := tooMany(back, wrote.Messages, actorReturns, 1); reason != "" {
			if err := pause(store.PausedActor, m.Writer, m.CreatedBy, reason); err != nil {
				return err
			}
		}
	}
	back, err := store.Returns(ctx, q, "", domain, since)
	if err != nil {
		return err
	}
	wrote, err := store.SentFrom(ctx, q, domain, since)
	if err != nil {
		return err
	}
	if reason := tooMany(back, wrote, domainReturns, domainComplaints); reason != "" {
		return pause(store.PausedDomain, domain, domain, reason)
	}
	return nil
}

func tooMany(back map[string]int, wrote, hard, complaints int) string {
	switch n := back[store.ReturnHard] + back[store.ReturnDisabled]; {
	case back[store.ReturnComplaint] >= complaints:
		return plural(back[store.ReturnComplaint], "recipient", "recipients") + " reported its mail as spam in 24 hours"
	case n >= hard && n*returnShare >= wrote:
		return fmt.Sprintf("%s came back in 24 hours because the address does not exist", count(n, "message"))
	}
	return ""
}

// suppressed answers an error when one of the addresses gets no mail.
func (s *Service) suppressed(ctx context.Context, addresses []string) error {
	list, err := store.Suppressed(ctx, s.DB.Read(), addresses)
	if err != nil || len(list) == 0 {
		return err
	}
	return refuse(http.StatusUnprocessableEntity, "suppressed", "%s gets no mail from here since %s: %s. Leave it out, or ask an administrator, who can allow it again on the Sending page", list[0].Address, list[0].CreatedAt.Format(time.DateOnly), Why(list[0].Reason))
}

// Why says in words why an address gets no mail.
func Why(reason string) string {
	switch reason {
	case store.SuppressedBounce:
		return "a message to it came back because the address does not exist"
	case store.SuppressedComplaint:
		return "its owner reported a message as spam"
	}
	return "an administrator added it"
}

// Refused answers which of the addresses got on the list of those that get
// no mail since the message to them was written.
func (s *Service) Refused(ctx context.Context, addresses []string) ([]store.Suppression, error) {
	return store.Suppressed(ctx, s.DB.Read(), addresses)
}

// Suppressions answers the addresses that get no mail from the instance,
// by address, from the first after one, that have a text in them.
func (s *Service) Suppressions(ctx context.Context, a Actor, text, after string, limit int) ([]store.Suppression, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListSuppressions(ctx, s.DB.Read(), text, after, limit)
}

// Suppress keeps mail from an address, as somebody who asked for no more.
func (s *Service) Suppress(ctx context.Context, a Actor, address, note string) (store.Suppression, error) {
	v := store.Suppression{Address: strings.ToLower(strings.TrimSpace(address)), Reason: store.SuppressedManual, By: a.Name, CreatedAt: s.Now()}
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return v, err
	}
	if !deliverable(v.Address) {
		return v, invalid("address: %q is not an email address", address)
	}
	note, err := noted(note)
	if err != nil {
		return v, err
	}
	v.Detail = clean(note)
	err = s.write(ctx, a, func(q store.Q) error {
		local, err := store.FindInboxes(ctx, q, []string{inboxAddress(v.Address)})
		if err != nil {
			return err
		}
		if len(local) > 0 {
			return invalid("address: %s is an inbox of this instance", v.Address)
		}
		added, err := store.Suppress(ctx, q, v)
		if err != nil {
			return err
		}
		if !added {
			return refuse(http.StatusConflict, "already_suppressed", "%s gets no mail already", v.Address)
		}
		return s.log(ctx, q, a, "address.suppressed", v.Address, v.Detail)
	})
	return v, err
}

// Unsuppress lets an address get mail again. No agent can.
func (s *Service) Unsuppress(ctx context.Context, a Actor, address string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	address = strings.ToLower(address)
	err := s.write(ctx, a, func(q store.Q) error {
		if err := store.Unsuppress(ctx, q, address); err != nil {
			return err
		}
		return s.log(ctx, q, a, "address.allowed", address, "")
	})
	_, err = found(address, err, "address")
	return err
}

// Pauses answers what sends nothing without a person since its mail came
// back.
func (s *Service) Pauses(ctx context.Context, a Actor) ([]store.Pause, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListPauses(ctx, s.DB.Read())
}

// Resume ends a pause.
func (s *Service) Resume(ctx context.Context, a Actor, kind, subject string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	err := s.write(ctx, a, func(q store.Q) error {
		p, err := store.ResumeSending(ctx, q, kind, subject)
		if err != nil {
			return err
		}
		return s.log(ctx, q, a, "sending.resumed", p.Name, p.Reason)
	})
	_, err = found(subject, err, "pause")
	return err
}

// Returned counts the mail that came back in the last 24 hours, by kind.
func (s *Service) Returned(ctx context.Context, a Actor) (map[string]int, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.Returns(ctx, s.DB.Read(), "", "", s.Now().Add(-day))
}

// ToGmail is how many messages a domain sent to personal accounts of Gmail
// in 24 hours. Limit is where Google starts to treat it as a bulk sender,
// and Near reports whether it comes close.
type ToGmail struct {
	Domain          string
	Messages, Limit int
	Near            bool
}

// Bulk counts what left for personal accounts of Gmail in the last 24
// hours, by the name somebody registered, since Google takes the domains
// under one name together. The one with most comes first.
func (s *Service) Bulk(ctx context.Context, a Actor) ([]ToGmail, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	sent, err := store.SentToGmail(ctx, s.DB.Read(), s.Now().Add(-day))
	if err != nil {
		return nil, err
	}
	names := map[string]int{}
	for domain, n := range sent {
		names[link.Registered(domain)] += n
	}
	list := []ToGmail{}
	for name, n := range names {
		list = append(list, ToGmail{Domain: name, Messages: n, Limit: gmailBulk, Near: n >= gmailNear})
	}
	slices.SortFunc(list, func(x, y ToGmail) int {
		return cmp.Or(cmp.Compare(y.Messages, x.Messages), cmp.Compare(x.Domain, y.Domain))
	})
	return list, nil
}

// letGo refuses the messages that waited for a person longer than the
// instance lets them, so that nobody approves one that is out of date.
func (s *Service) letGo(ctx context.Context) error {
	if s.Config.ApprovalLasts == 0 {
		return nil
	}
	before := s.Now().Add(-s.Config.ApprovalLasts)
	note := fmt.Sprintf("Nobody decided about this message in %s, so it was not sent", plural(int(s.Config.ApprovalLasts/day), "day", "days"))
	for {
		var old []store.Message
		err := s.DB.Write(ctx, func(q store.Q) (err error) {
			if old, err = store.Overdue(ctx, q, before, overdue); err != nil {
				return err
			}
			for _, m := range old {
				m.Status, m.Note, m.DecidedBy, m.DecidedAt = store.Rejected, note, itself.Name, s.Now()
				if err := store.SaveMessage(ctx, q, m); err != nil {
					return err
				}
				if err := s.happened(ctx, q, m, store.KindRejected, itself, store.Evidence{Status: m.Status, Note: note}); err != nil {
					return err
				}
				if err := store.UncountSend(ctx, q, m.ID); err != nil {
					return err
				}
				if err := s.log(ctx, q, itself, "message.rejected", m.ID, "to "+strings.Join(m.Recipients(), ", ")+" from "+m.Inbox+": "+note); err != nil {
					return err
				}
				if err := s.emit(ctx, q, EventRejected, m); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, m := range old {
			s.announce(m.ID)
		}
		wake(s.Hooks)
		if len(old) < overdue {
			return nil
		}
	}
}
