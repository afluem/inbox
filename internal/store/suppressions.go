package store

import (
	"context"
	"strings"
	"time"
)

// Why an address gets no mail from the instance.
const (
	SuppressedBounce    = "bounce"
	SuppressedComplaint = "complaint"
	SuppressedManual    = "manual"
)

// Kinds of mail that came back. A refusal is about the sender or the
// message, and says nothing against the address. A disabled mailbox may
// come back to use, so one answer of it is not enough either.
const (
	ReturnHard      = "hard"
	ReturnComplaint = "complaint"
	ReturnRefusal   = "refusal"
	ReturnDisabled  = "disabled"
)

// Kinds of what a pause stops from sending without a person.
const (
	PausedActor  = "actor"
	PausedDomain = "domain"
)

// KeptReturns is how long the instance counts mail that came back.
const KeptReturns = 30 * 24 * time.Hour

// Suppression is an address that gets no mail from the instance.
type Suppression struct {
	Address   string
	Reason    string
	Detail    string
	MessageID string
	By        string
	CreatedAt time.Time
}

// Pause is an agent, an API key or a domain that sends nothing without a
// person until one ends it.
type Pause struct {
	Kind    string
	Subject string
	Name    string
	Reason  string
	At      time.Time
}

// Suppress adds an address that gets no mail, and reports whether it is
// new. One that is there keeps its first reason.
func Suppress(ctx context.Context, q Q, s Suppression) (bool, error) {
	n, err := exec(ctx, q, "INSERT OR IGNORE INTO suppressions (address, reason, detail, message_id, by, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		s.Address, s.Reason, s.Detail, s.MessageID, s.By, ms(s.CreatedAt))
	return n > 0, err
}

func scanSuppression(s scanner) (v Suppression, err error) {
	err = s.Scan(&v.Address, &v.Reason, &v.Detail, &v.MessageID, &v.By, millis{&v.CreatedAt})
	return v, err
}

const suppressionSelect = "SELECT address, reason, detail, message_id, by, created_at FROM suppressions "

// Suppressed answers which of the addresses get no mail.
func Suppressed(ctx context.Context, q Q, addresses []string) ([]Suppression, error) {
	return all(ctx, q, scanSuppression, suppressionSelect+"WHERE address IN (SELECT value FROM json_each(?)) ORDER BY address", toJSON(addresses))
}

// ListSuppressions answers the addresses that get no mail, by address,
// from the first after one; text chooses those that have it.
func ListSuppressions(ctx context.Context, q Q, text, after string, limit int) ([]Suppression, error) {
	return all(ctx, q, scanSuppression, suppressionSelect+`WHERE address > ? AND address LIKE ? ESCAPE '\' ORDER BY address LIMIT ?`, after, like(text), limit)
}

// Unsuppress lets an address get mail again.
func Unsuppress(ctx context.Context, q Q, address string) error {
	return must(ctx, q, "DELETE FROM suppressions WHERE address = ?", address)
}

// CountReturn counts mail to one address that came back, once for each
// message and kind, and reports whether it is new.
func CountReturn(ctx context.Context, q Q, m Message, address, kind, domain string, now time.Time) (bool, error) {
	n, err := exec(ctx, q, "INSERT OR IGNORE INTO returns (message_id, address, kind, actor, domain, at) VALUES (?, ?, ?, ?, ?, ?)", m.ID, address, kind, m.Writer, domain, ms(now))
	return n > 0, err
}

// ReturnsOf counts the messages to an address that came back as one kind.
func ReturnsOf(ctx context.Context, q Q, address, kind string) (int, error) {
	return one(ctx, q, value[int], "SELECT count(*) FROM returns WHERE address = ? AND kind = ?", address, kind)
}

// Returns counts the mail that came back since t, by kind, that an actor
// wrote or that left from a domain; both "" is every one. Of complaints it
// counts who complained, so that one recipient is one however often.
func Returns(ctx context.Context, q Q, actor, domain string, t time.Time) (map[string]int, error) {
	where, args := "at >= ?", []any{ms(t)}
	switch {
	case actor != "":
		where, args = "actor = ? AND at >= ?", []any{actor, ms(t)}
	case domain != "":
		where, args = "domain = ? AND at >= ?", []any{domain, ms(t)}
	}
	out := map[string]int{}
	_, err := all(ctx, q, func(s scanner) (_ struct{}, err error) {
		var kind string
		var n int
		err = s.Scan(&kind, &n)
		out[kind] = n
		return struct{}{}, err
	}, "SELECT kind, CASE kind WHEN 'complaint' THEN count(DISTINCT address) ELSE count(*) END FROM returns WHERE "+where+" GROUP BY kind", args...) //nolint:gosec // G202: where is one of three constants
	return out, err
}

// SentFrom counts the messages that inboxes of a domain wrote since t.
func SentFrom(ctx context.Context, q Q, domain string, t time.Time) (int, error) {
	return one(ctx, q, value[int], "SELECT count(*) FROM inboxes i JOIN sends s ON s.address = i.address AND s.at >= ? WHERE i.domain = ?", ms(t), domain)
}

// toGmail counts what left an address for personal accounts of Gmail. A
// message that was deleted since counts too.
const toGmail = `(SELECT count(*) FROM addressed d LEFT JOIN messages m ON m.id = d.message_id WHERE d.inbox = i.address AND d.at >= ?1
	AND (d.address LIKE '%@gmail.com' OR d.address LIKE '%@googlemail.com') AND (d.gone = 1 OR m.status IN ('sent', 'bounced')))`

// SentToGmail counts the messages written since t that left for personal
// accounts of Gmail, one for each recipient, by the domain of the inbox,
// also of one that was deleted.
func SentToGmail(ctx context.Context, q Q, t time.Time) (map[string]int, error) {
	out := map[string]int{}
	_, err := all(ctx, q, func(s scanner) (_ struct{}, err error) {
		var address string
		var n int
		err = s.Scan(&address, &n)
		if _, domain, _ := strings.Cut(address, "@"); n > 0 {
			out[domain] += n
		}
		return struct{}{}, err
	}, "SELECT i.address, "+toGmail+" FROM inboxes i UNION ALL SELECT i.address, "+toGmail+" FROM past_rules i WHERE NOT EXISTS (SELECT 1 FROM inboxes n WHERE n.address = i.address)", ms(t))
	return out, err
}

// PauseSending stops an actor or a domain from sending without a person,
// and reports whether that is new.
func PauseSending(ctx context.Context, q Q, p Pause) (bool, error) {
	n, err := exec(ctx, q, "INSERT OR IGNORE INTO pauses (kind, subject, name, reason, at) VALUES (?, ?, ?, ?, ?)", p.Kind, p.Subject, p.Name, p.Reason, ms(p.At))
	return n > 0, err
}

func scanPause(s scanner) (p Pause, err error) {
	err = s.Scan(&p.Kind, &p.Subject, &p.Name, &p.Reason, millis{&p.At})
	return p, err
}

// ListPauses answers what is paused, the last one first.
func ListPauses(ctx context.Context, q Q) ([]Pause, error) {
	return all(ctx, q, scanPause, "SELECT kind, subject, name, reason, at FROM pauses ORDER BY at DESC, kind, subject")
}

// PausedFor answers why an actor or a domain sends nothing without a
// person, or ErrNotFound.
func PausedFor(ctx context.Context, q Q, actor, domain string) (Pause, error) {
	return one(ctx, q, scanPause, "SELECT kind, subject, name, reason, at FROM pauses WHERE (kind = 'actor' AND subject = ?) OR (kind = 'domain' AND subject = ?) LIMIT 1", actor, domain)
}

// ResumeSending ends a pause, and forgets the mail that came back before
// it, so that the next one counts from nothing.
func ResumeSending(ctx context.Context, q Q, kind, subject string) (Pause, error) {
	p, err := one(ctx, q, scanPause, "DELETE FROM pauses WHERE kind = ? AND subject = ? RETURNING kind, subject, name, reason, at", kind, subject)
	if err != nil {
		return p, err
	}
	if kind == PausedActor {
		_, err = exec(ctx, q, "UPDATE returns SET actor = '' WHERE actor = ?", subject)
	} else {
		_, err = exec(ctx, q, "UPDATE returns SET domain = '' WHERE domain = ?", subject)
	}
	return p, err
}
