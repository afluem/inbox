package inbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	maxLabel = 300

	saysAlone    = "This message was written and sent by an AI agent on behalf of %s."
	saysApproved = "This message was written by an AI agent and approved by a person at %s."
)

// marks are what the instance says in a message about who wrote it: the
// label at its top, and whether a person took part, for other programs.
type marks struct{ label, automatic string }

// labels answers the labels of an inbox: the one of a message that
// leaves without a person, and the one of a message that a person approved.
func labels(i store.Inbox) (alone, approved string) {
	if text := i.Outgoing.Label.Text; text != "" {
		return text, text
	}
	name := strings.TrimRight(i.Name, ".")
	if name == "" || len(link.Written(name)) > 0 {
		name = i.Address
	}
	return fmt.Sprintf(saysAlone, name), fmt.Sprintf(saysApproved, name)
}

// alone reports whether a message leaves without a person who wrote or
// approved it, or would have when it is written in practice.
func alone(a Actor, m store.Message) bool {
	return a.Kind != Person && (m.Status == store.Queued || m.Would == store.WouldSend)
}

// marksOf answers the marks of a message. One that waits has those of a
// message that a person approved, since nothing else lets it leave.
func marksOf(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, m store.Message, replied *store.Message) (marks, error) {
	var k marks
	if a.Kind == Person {
		return k, nil
	}
	unattended, when := alone(a, m), inbox.Outgoing.Label.When
	if unattended {
		if k.automatic = mail.Generated; replied != nil && replied.Direction == store.Inbound {
			k.automatic = mail.Replied
		}
	}
	says := when == store.LabelAlways || unattended && when != store.LabelOff
	if when == store.LabelFirst && !says {
		had, err := store.Labelled(ctx, q, m.ThreadID)
		if err != nil {
			return k, err
		}
		says = slices.ContainsFunc(m.Recipients(), func(r string) bool { return !slices.Contains(had, r) })
	}
	if says {
		var approved string
		if k.label, approved = labels(inbox); !unattended {
			k.label = approved
		}
	}
	return k, nil
}

// freeze writes a message in the bytes that leave, with its marks, and
// answers their SHA-256. Called again, it replaces the bytes.
func (s *Service) freeze(m *store.Message, d Draft, inbox store.Inbox, k marks) (string, error) {
	text, page := d.Text, d.HTML
	if k.label != "" {
		unattended, approved := labels(inbox)
		text, page = mail.Labelled(text, page, k.label, unattended, approved)
	}
	m.Text, m.Label = text, k.label
	m.HTML, m.HTMLLeftOut = page != "", page == "" && d.HTML != ""
	m.Formatted = m.HTML && d.Markdown != ""
	m.Differs = m.HTML && !m.Formatted && mail.Differ(text, page)
	raw, err := mail.Compose(mail.Outgoing{
		From: store.Address{Name: m.FromName, Address: m.From}, To: m.To, Cc: m.Cc, Subject: m.Subject, Text: text, HTML: page, MessageID: m.HeaderID,
		InReplyTo: m.InReplyTo, References: m.References, Date: m.CreatedAt, Attachments: d.Attachments, Automatic: k.automatic,
	})
	if err != nil {
		return "", err
	}
	m.Size = len(raw)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), s.Blobs.Put(m.ID, bytes.NewReader(raw))
}

// labelRule answers a rule about the label as it is stored, or what is
// wrong with it. One without a When keeps the rule there is.
func labelRule(next, now store.Label) (store.Label, error) {
	if next.When == "" {
		if next.Text != "" {
			return now, invalid("outgoing: label: say with when which messages have it")
		}
		return now, nil
	}
	if !slices.Contains([]string{store.LabelOff, store.LabelUnattended, store.LabelFirst, store.LabelAlways}, next.When) {
		return now, invalid("outgoing: label: when is off, unattended, first or always")
	}
	text := strings.TrimSpace(next.Text)
	switch {
	case mail.Line(text) != text:
		return now, invalid("outgoing: label: write the text on one line, without control characters")
	case utf8.RuneCountInString(text) > maxLabel:
		return now, invalid("outgoing: label: use at most %d characters", maxLabel)
	case len(link.Written(text)) > 0 || strings.Contains(text, "://"):
		return now, invalid("outgoing: label: write the text without a link")
	}
	return store.Label{When: next.When, Text: text}, nil
}

func describeLabel(l store.Label) string {
	when := map[string]string{
		store.LabelOff: "never", store.LabelUnattended: "what leaves without a person", store.LabelFirst: "that and the first message to each person", store.LabelAlways: "all that agents write",
	}[l.When]
	said := "says that an AI agent wrote it: " + when
	if l.Text != "" {
		said += ", with " + quoted(l.Text)
	}
	return said
}
