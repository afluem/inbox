package inbox

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/store"
)

// itself is the instance as the one that did something.
var itself = Actor{Kind: System, Name: "instance"}

// Attempt is what the other servers answered to an attempt to send a
// message.
type Attempt struct {
	Replies []store.Reply
}

// History answers what happened to a message, oldest first, to who may
// read the message.
func (s *Service) History(ctx context.Context, a Actor, ref string) ([]store.Event, error) {
	m, err := s.get(ctx, s.DB.Read(), a, ref)
	if err != nil {
		return nil, err
	}
	list, err := store.ListEvents(ctx, s.DB.Read(), m.ID)
	if err != nil {
		return nil, err
	}
	for n := range list {
		list[n].Evidence = a.recounted(list[n].Kind, list[n].Evidence)
		a.apart(&list[n].Evidence.Outside)
	}
	if !a.masked() {
		return list, nil
	}
	for n := range list {
		list[n].Evidence.Checks, list[n].Evidence.Digest = nil, ""
	}
	if m.Masks.Empty() {
		return list, nil
	}
	c := coverOf(m)
	for n := range list {
		e := &list[n].Evidence
		e.Reason, e.Note = c.reason(e.Reason), c.text(e.Note)
		for r := range e.Replies {
			e.Replies[r].Text = c.text(e.Replies[r].Text)
		}
	}
	return list, nil
}

// happened adds an event to the history of a message, in the transaction
// that changes the message.
func (s *Service) happened(ctx context.Context, q store.Q, m store.Message, kind string, by Actor, e store.Evidence) error {
	return store.InsertEvent(ctx, q, store.Event{MessageID: m.ID, At: s.Now(), Kind: kind, ActorKind: by.Kind, ActorName: by.Name, Evidence: e})
}

// arrived adds to the history of a received message how it came and what
// the sender checks said, and why it is held when it is.
func (s *Service) arrived(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) error {
	via := "smtp"
	switch {
	case m.Test:
		via = "test"
	case m.Local:
		via = "local"
	case m.Handed:
		via = "ingest"
	}
	var doubts []string
	for _, f := range m.Doubts {
		doubts = append(doubts, f.Check)
	}
	checks := m.Authentication
	e := store.Evidence{Status: m.Status, Via: via, From: m.From, Authentication: &checks, Trusted: m.Trusted, HiddenText: m.HiddenText, Automatic: m.Automatic,
		HiddenPossible: m.HiddenPossible, MisleadingLink: m.MisleadingLink, LookalikeOf: m.LookalikeOf, Checks: doubts, Outside: m.Outside}
	if err := s.happened(ctx, q, m, store.KindReceived, itself, e); err != nil || m.Status != store.Held {
		return err
	}
	return s.happened(ctx, q, m, store.KindHeld, itself, store.Evidence{
		Reason: m.HeldReason, From: m.From, Authentication: &checks, ReceivePolicy: inbox.ReceivePolicy, HoldWarnings: inbox.HoldWarnings,
		HiddenText: m.HiddenText, HiddenPossible: m.HiddenPossible, MisleadingLink: m.MisleadingLink, LookalikeOf: m.LookalikeOf, Checks: doubts, Outside: m.Outside,
	})
}

// tried adds the result of an attempt to send a message to its history.
func (s *Service) tried(ctx context.Context, q store.Q, m store.Message, a Attempt, local bool) error {
	e := store.Evidence{Status: m.Status, Attempt: m.Attempts, Replies: a.Replies, Through: "this instance"}
	relay := s.Relay()
	if !local && relay != nil {
		e.Through = through(*relay)
	}
	var kind string
	switch m.Status {
	case store.Sent:
		kind = store.KindHanded
		if local || (relay != nil && relay.Direct) {
			kind = store.KindDelivered
		}
	case store.Failed:
		kind, e.Reason = store.KindFailed, m.Error
	case store.Queued:
		kind, e.Reason, e.NextAttemptAt = store.KindDeferred, m.Error, &m.Next
	default:
		return nil
	}
	return s.happened(ctx, q, m, kind, itself, e)
}

func noted(note string) (string, error) {
	if utf8.RuneCountInString(note) > 1000 {
		return "", invalid("note has at most 1000 characters")
	}
	return strings.TrimSpace(note), nil
}
