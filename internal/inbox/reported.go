package inbox

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/afluem/bounce"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

// Types of a Report.
const (
	ReportBounce    = "bounce"
	ReportComplaint = "complaint"
)

// complaints are the types of a complaint report (RFC 5965) that say that
// a recipient does not want the message.
var complaints = []string{"abuse", "fraud", "virus"}

// Report is what a service that sends the mail of the instance says became
// of a message: it came back, or its recipient complained. MessageID is
// the one the instance wrote or the one the service gave.
type Report struct {
	Type      string
	Address   string
	MessageID string
	Status    string
	Detail    string
}

// Report takes what a sending service says of messages, and answers how
// many of the reports are about a message and a recipient that this
// instance sent. The others change nothing.
func (s *Service) Report(ctx context.Context, a Actor, list []Report) (counted int, err error) {
	if a.Kind != APIKey || a.Access != store.AccessReturns {
		if err := a.Require(store.AccessReturns); err != nil {
			return 0, err
		}
	}
	for _, r := range list {
		var m *store.Message
		err := s.write(ctx, a, func(q store.Q) (err error) {
			if m, err = s.sentTo(ctx, q, r.MessageID, r.Address); err != nil || m == nil {
				return err
			}
			if !a.sees(m.InboxID) {
				m = nil
				return nil
			}
			return s.reported(ctx, q, m, r, a, store.Evidence{Through: a.Name})
		})
		if err != nil {
			return counted, err
		}
		if m != nil {
			counted++
			s.announce(m.ID)
		}
	}
	wake(s.Hooks)
	return counted, nil
}

// sentTo answers the message with a name that left the instance for an
// address outside of it, or nil.
func (s *Service) sentTo(ctx context.Context, q store.Q, name, address string) (*store.Message, error) {
	m, err := sentAs(ctx, q, strings.Trim(name, "<> \t"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && !m.Took(address)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	own, err := store.FindInboxes(ctx, q, []string{inboxAddress(address)})
	if err != nil || len(own) > 0 {
		return nil, err
	}
	return &m, nil
}

// sentAs answers the message with an id, with the Message-ID the instance
// wrote in it, or with the name that the relay gave it.
func sentAs(ctx context.Context, q store.Q, name string) (store.Message, error) {
	local, domain, whole := strings.Cut(name, "@")
	if local == "" {
		return store.Message{}, store.ErrNotFound
	}
	m, err := store.GetMessage(ctx, q, local)
	if err == nil && (!whole || strings.EqualFold(m.HeaderID, local+"@"+domain)) {
		return m, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return m, err
	}
	return store.ByRelayID(ctx, q, local)
}

// reported does with a report what the instance does with mail that came
// back to it: it counts, may keep mail from the address, and may pause who
// wrote it. A bounce without a status says nothing about the address.
func (s *Service) reported(ctx context.Context, q store.Q, m *store.Message, r Report, by Actor, e store.Evidence) error {
	address, detail := strings.ToLower(r.Address), clean(r.Detail)
	if r.Type == ReportComplaint {
		if detail == "" {
			detail = "Reported by " + e.Through
		}
		fresh, err := s.returnedAs(ctx, q, *m, address, store.ReturnComplaint, detail)
		if err != nil || !fresh {
			return err
		}
		e.Status, e.Reason = m.Status, clean(address+": "+detail)
		return s.happened(ctx, q, *m, store.KindComplained, by, e)
	}
	reply := store.Reply{Recipient: address, Code: 550, Text: detail}
	if status, err := bounce.ParseStatus(strings.TrimSpace(r.Status)); err == nil && status.Class() != 2 {
		reply.Enhanced = status.String()
		if status.Class() == 4 {
			reply.Code = 450
		}
		said, err := bounce.NewReply(reply.Code, strings.TrimSpace(reply.Enhanced+" "+detail))
		if err == nil {
			err = s.cameBack(ctx, q, *m, address, bounce.ClassifyReply(said, bounce.StageUnknown), detail)
		}
		if err != nil {
			return err
		}
	}
	e.Replies = []store.Reply{reply}
	return s.turned(ctx, q, m, by, clean(address+": "+strings.TrimSpace(reply.Enhanced+" "+detail)), e)
}

// turned marks a sent message that came back, the first time it does.
func (s *Service) turned(ctx context.Context, q store.Q, m *store.Message, by Actor, why string, e store.Evidence) error {
	if m.Status != store.Sent {
		return nil
	}
	m.Status, m.Error = store.Bounced, why
	if err := store.SaveMessage(ctx, q, *m); err != nil {
		return err
	}
	e.Status, e.Reason = m.Status, m.Error
	if err := s.happened(ctx, q, *m, store.KindBounced, by, e); err != nil {
		return err
	}
	if err := s.emit(ctx, q, EventBounced, *m); err != nil {
		return err
	}
	s.Counts.Returned.Add("")
	return nil
}

// complained takes a complaint report that arrived by mail and proved its
// sender. One from a sender that the inbox trusts, such as a provider,
// counts like any other. Anybody else speaks only for the own address or for
// the own domain: that address gets no more mail, and nobody is paused. Some
// providers leave out who complained; then the report is about a message
// with one recipient.
func (s *Service) complained(ctx context.Context, q store.Q, report store.Message, f *mail.Feedback) error {
	if f == nil || report.Local || report.Test || report.Authentication.Result != "pass" || !slices.Contains(complaints, f.Type) {
		return nil
	}
	to := f.Recipients
	if len(to) == 0 {
		m, err := sentAs(ctx, q, f.MessageID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if to = m.Recipients(); len(to) != 1 {
			return nil
		}
	}
	for _, address := range to[:min(len(to), maxRecipients)] {
		m, err := s.sentTo(ctx, q, f.MessageID, address)
		if err != nil {
			return err
		}
		if m == nil || !report.Trusted && !speaksFor(report.From, address) {
			continue
		}
		r := Report{Type: ReportComplaint, Address: address, Detail: "Reported by " + report.Authentication.Domain + " as " + f.Type}
		e := store.Evidence{Through: report.Authentication.Domain, Notification: report.ID}
		if report.Trusted {
			err = s.reported(ctx, q, m, r, itself, e)
		} else {
			err = s.unwanted(ctx, q, *m, r, e)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// speaksFor reports whether a proven sender may say that an address wants no
// mail: it is its own, or one of its domain where not anyone gets one.
func speaksFor(sender, address string) bool {
	sender, address = strings.ToLower(sender), strings.ToLower(address)
	_, domain, _ := strings.Cut(sender, "@")
	return sender == address || strings.HasSuffix(address, "@"+domain) && !open(domain)
}

// unwanted keeps mail from an address that asked for it, which says nothing
// about who wrote to it.
func (s *Service) unwanted(ctx context.Context, q store.Q, m store.Message, r Report, e store.Evidence) error {
	address := strings.ToLower(r.Address)
	added, err := s.suppress(ctx, q, m, address, store.SuppressedComplaint, r.Detail)
	if err != nil || !added {
		return err
	}
	e.Status, e.Reason = m.Status, clean(address+": "+r.Detail)
	return s.happened(ctx, q, m, store.KindComplained, itself, e)
}
