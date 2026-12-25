package store

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/afluem/inbox/internal/redact"
)

// MaskedInbox is an inbox that masks parts of its mail, as the search of
// who reads it masked needs it. Version counts the changes of what it
// masks: what was indexed under another one is not looked at. Before is
// 0, or the Seq up to which its mail is not indexed yet.
type MaskedInbox struct {
	ID      string
	Masks   Redactions
	Version int
	Before  int64
}

func (i MaskedInbox) word() string { return word(i.ID) + "v" + strconv.Itoa(i.Version) }

func scanMasked(s scanner) (i MaskedInbox, err error) {
	err = s.Scan(&i.ID, asJSON[Redactions]{&i.Masks}, &i.Version, &i.Before)
	return i, err
}

const maskedColumns = "SELECT id, redactions, masks_version, unindexed_before FROM inboxes "

// MaskedInboxes answers which of the inboxes mask parts of their mail; nil
// asks about every one.
func MaskedInboxes(ctx context.Context, q Q, ids []string) ([]MaskedInbox, error) {
	if ids == nil {
		return all(ctx, q, scanMasked, maskedColumns+"INDEXED BY inboxes_masked WHERE masked = 1")
	}
	var args []any
	return all(ctx, q, scanMasked, maskedColumns+"WHERE masked = 1 AND "+in("id", ids, &args), args...)
}

// Unverified answers the one-time codes that an inbox which masks codes
// keeps from who reads m masked: those of a received message whose sender
// could not be verified, and those m quotes of one.
func (m Message) Unverified() []string {
	if m.Direction != Inbound || m.Authentication.Result == "pass" {
		return m.QuotedCodes
	}
	return slices.Concat(m.Codes, m.QuotedCodes)
}

// Covered answers the codes that the masks of its inbox keep from who
// reads m masked: those of Unverified, and where codes that nobody asked
// for are masked, those too.
func (m Message) Covered() []string { return m.covered(m.Masks) }

func (m Message) covered(masks Redactions) []string {
	codes := m.Unverified()
	if !slices.Contains(masks.Kinds, redact.Unexpected) {
		return codes
	}
	codes = slices.Concat(codes, m.QuotedOthers)
	if m.Direction == Inbound && !m.Expected && !m.Test {
		codes = slices.Concat(codes, m.Codes)
	}
	return codes
}

const (
	quotable    = 200
	quotedCodes = 100
)

// CodesOf answers the codes of the last messages of a thread: those that
// Unverified has, and the others that nobody asked for. Held mail gives
// none: who writes numbers to see which one is masked would learn what no
// agent may read.
func CodesOf(ctx context.Context, q Q, thread string) (unverified, others []string, err error) {
	list, err := all(ctx, q, func(s scanner) (m Message, err error) {
		err = s.Scan(&m.Direction, asJSON[Detail]{&m.Detail})
		return m, err
	}, "SELECT direction, detail FROM messages WHERE thread_id = ? AND status <> 'held' ORDER BY seq DESC LIMIT ?", thread, quotable)
	add := func(codes, more []string) []string {
		for _, c := range more {
			if !slices.Contains(codes, c) && len(codes) < quotedCodes {
				codes = append(codes, c)
			}
		}
		return codes
	}
	for _, m := range list {
		unverified = add(unverified, m.Unverified())
		others = add(others, m.QuotedOthers)
		if m.Direction == Inbound && !m.Expected && !m.Test {
			others = add(others, m.Codes)
		}
	}
	return unverified, others, err
}

// MaskedEntry is what the search of who reads a message masked knows of
// it.
type MaskedEntry struct {
	seq                   int64
	id                    string
	subject, sender, text string
}

// Entry answers m without what the inbox masks. The addresses stay, as
// they do in what an agent reads.
func (i MaskedInbox) Entry(m Message) MaskedEntry {
	if m.Withheld() {
		m = m.Cut(func(site string) string { return site })
	}
	masker, codes := redact.New(i.Masks.Kinds, i.Masks.Patterns), m.covered(i.Masks)
	sender := []string{masker.Blank(m.FromName, codes), m.From}
	for _, a := range m.To {
		sender = append(sender, masker.Blank(a.Name, codes), a.Address)
	}
	text := masker.Blank(m.Text, codes)
	if m.Truncated {
		text = redact.Sure(text)
	}
	return MaskedEntry{m.Seq, m.ID, masker.Blank(m.Subject, codes), strings.Join(sender, " "), text}
}

func indexMasked(ctx context.Context, q Q, seq int64, m Message) error {
	i, err := one(ctx, q, scanMasked, maskedColumns+"WHERE id = ? AND masked = 1", m.InboxID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	m.Seq = seq
	return i.add(ctx, q, i.Entry(m))
}

func (i MaskedInbox) add(ctx context.Context, q Q, e MaskedEntry) error {
	_, err := exec(ctx, q, "INSERT INTO masked_fts (rowid, subject, sender, text, inbox) SELECT ?1, ?2, ?3, ?4, ?5 WHERE EXISTS (SELECT 1 FROM messages WHERE seq = ?1 AND id = ?6)",
		e.seq, e.subject, e.sender, e.text, i.word(), e.id)
	return err
}

// RenewMasks makes what was indexed under other masks of an inbox void,
// after SaveInbox changed them, and its mail one to index again.
func RenewMasks(ctx context.Context, q Q, i Inbox) error {
	return must(ctx, q, `UPDATE inboxes SET masked = ?, masks_version = masks_version + 1,
		unindexed_before = (SELECT coalesce(max(seq), 0) + 1 FROM messages WHERE inbox_id = inboxes.id) WHERE id = ?`, !i.Redactions.Empty(), i.ID)
}

// Unindexed answers an inbox whose mail is not indexed as it masks it: the
// one with an id, or any for "". ErrNotFound means there is none.
func Unindexed(ctx context.Context, q Q, id string) (MaskedInbox, error) {
	if id != "" {
		return one(ctx, q, scanMasked, maskedColumns+"WHERE id = ? AND unindexed_before > 0", id)
	}
	return one(ctx, q, scanMasked, maskedColumns+"INDEXED BY inboxes_unindexed WHERE unindexed_before > 0 LIMIT 1")
}

// IndexMasked puts entries of messages before i.Before in the index, in
// place of older ones, and stores that the mail before left, or none for
// 0, remains. It does nothing when the masks changed since i was read. An
// inbox that masks nothing any more gets no new entry.
func IndexMasked(ctx context.Context, q Q, i MaskedInbox, entries []MaskedEntry, left int64) error {
	n, err := exec(ctx, q, "UPDATE inboxes SET unindexed_before = ? WHERE id = ? AND masks_version = ? AND unindexed_before = ?", left, i.ID, i.Version, i.Before)
	if err != nil || n == 0 {
		return err
	}
	for _, e := range entries {
		if _, err := exec(ctx, q, "DELETE FROM masked_fts WHERE rowid = ?", e.seq); err != nil {
			return err
		}
		if i.Masks.Empty() {
			continue
		}
		if err := i.add(ctx, q, e); err != nil {
			return err
		}
	}
	return nil
}
