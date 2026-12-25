package inbox

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/afluem/inbox/internal/clamd"
	"github.com/afluem/inbox/internal/store"
)

const (
	// scans is how many messages the virus scanner gets at once.
	scans       = 4
	scanTimeout = 20 * time.Second

	heldByScreening = "Held by the screening program"
	heldUnanswered  = "Held because the screening program did not answer"
)

// inquiry is what the services that an operator connected say about one
// message that arrives. Unanswered means that the screening program let one
// question of it go, so the inboxes left do not ask it again.
type inquiry struct {
	s          *Service
	found      store.Outside
	unanswered bool
}

// inquire asks the block lists about the server that sent a message, when
// somebody saw it, and the virus scanner about its bytes. None of them can
// refuse it, and an error of one is no finding. A message waits for its turn at
// the scanner as long as its sender does, so mail that keeps the scanner busy
// lets no other pass unseen.
func (s *Service) inquire(ctx context.Context, env Envelope, raw io.ReadSeeker) (*inquiry, error) {
	q := &inquiry{s: s}
	if env.Test {
		return q, nil
	}
	if !env.Local && !env.Handed && Reachable(env.IP, false) {
		q.found.ListedBy = s.Lists.Listed(ctx, env.IP)
	}
	if s.Config.Clamd == "" {
		return q, nil
	}
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return q, err
	}
	done, err := take(ctx, s.scanning)
	if err != nil {
		return q, err
	}
	name, err := s.scan(ctx, raw)
	done()
	if ctx.Err() != nil {
		return q, ctx.Err()
	}
	if err != nil {
		q.found.NotScanned = clean(err.Error())
		s.Log.WarnContext(ctx, "the virus scanner did not look at a message", "problem", q.found.NotScanned)
	}
	if q.found.Virus = clean(name); name != "" && q.found.Virus == "" {
		q.found.Virus = "something without a name"
	}
	return q, nil
}

func (s *Service) scan(ctx context.Context, raw io.Reader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	return clamd.Scanner{Addr: s.Config.Clamd}.Scan(ctx, raw)
}

// bound is a message on its way to one inbox, which to names.
type bound struct {
	to    string
	inbox store.Inbox
	m     store.Message
}

// each writes in the messages what the services say of them. The screening
// program is asked about the first one that it covers, and when it answers,
// about the others at the same time.
func (q *inquiry) each(ctx context.Context, list []bound) (err error) {
	for i := range list {
		b := &list[i]
		if b.m.Outside, err = q.about(ctx, b.inbox, b.m); err != nil {
			return err
		}
		if b.m.Screening != nil {
			q.unanswered, list = b.m.Screening.Action == store.ScreenUnanswered, list[i+1:]
			break
		}
		if i == len(list)-1 {
			return nil
		}
	}
	var wg sync.WaitGroup
	places, errs := make(chan struct{}, asks), make([]error, len(list))
	for i := range list {
		places <- struct{}{}
		wg.Go(func() {
			defer func() { <-places }()
			list[i].m.Outside, errs[i] = q.about(ctx, list[i].inbox, list[i].m)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// about answers what the services say of the message for one inbox, whose
// screening program it asks.
func (q *inquiry) about(ctx context.Context, inbox store.Inbox, m store.Message) (store.Outside, error) {
	o := q.found
	if m.Test {
		return o, nil
	}
	hook, err := q.s.screening(ctx, q.s.DB.Read())
	if err != nil || !hook.covers(inbox) {
		return o, err
	}
	if dup, err := store.HasDigest(ctx, q.s.DB.Read(), inbox.ID, m.Digest); err != nil || dup {
		return o, err
	}
	m.Outside = o
	said := Asked{Action: store.ScreenUnanswered}
	if !q.unanswered {
		about, err := q.s.question(ctx, inbox, m)
		if err != nil {
			return o, err
		}
		if said, err = q.s.ask(ctx, hook, about); err != nil {
			return o, err
		}
	}
	o.Screened = said.Action != store.ScreenUnanswered
	o.Screening = &store.Screening{
		Action: said.Action, Note: said.Note, Shadow: hook.Shadow,
		Holds: said.Action == store.ScreenHold || (!o.Screened && hook.Unanswered == HoldUnanswered),
	}
	return o, nil
}

// narrow holds a message for what the connected services said of it. It
// changes nothing else: no answer of theirs lets a message pass.
func narrow(m *store.Message) {
	var why []string
	if m.Virus != "" {
		why = append(why, "The virus scanner found "+m.Virus+" in it")
	}
	if said := m.Screening; said != nil && said.Holds && !said.Shadow {
		reason := heldByScreening
		if said.Action != store.ScreenHold {
			reason = heldUnanswered
		}
		why = append(why, reason)
	}
	if why != nil {
		m.Status, m.HeldReason = store.Held, sentences(slices.Concat([]string{m.HeldReason}, why)...)
	}
}

// apart leaves out of what an actor reads what the screening program said,
// but for a person: a program outside of the instance wrote it.
func (a Actor) apart(o *store.Outside) {
	if a.Kind != Person {
		o.Screening = nil
	}
}
