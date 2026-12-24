package store

import (
	"context"
	"time"
)

// Names of the limits of an agent or an API key, as a message that one of
// them made wait says which.
const (
	LimitMessages   = "daily_messages"
	LimitRecipients = "daily_new_recipients"
	LimitDomains    = "recipient_domains"
)

// What a message written in practice would have done.
const (
	WouldSend = "sent"
	WouldWait = "waited"
)

// Limits are what a person lets one agent or one API key write, whatever
// the rules of the inbox allow. A nil number and an empty list limit
// nothing.
type Limits struct {
	DailyMessages      *int     `json:"daily_messages,omitempty" minimum:"0" maximum:"100000" doc:"The most messages it writes in 24 hours before a person approves each; absent is no limit"`
	DailyNewRecipients *int     `json:"daily_new_recipients,omitempty" minimum:"0" maximum:"100000" doc:"The most addresses that never wrote to the inbox it writes to in 24 hours before a person approves each message; absent is no limit"`
	RecipientDomains   []string `json:"recipient_domains,omitempty" doc:"The only domains it writes to without a person, as example.com or *.example.com for the subdomains of one; absent is every domain"`
}

// Usage is what an agent or an API key wrote in the last 24 hours, without
// the messages a person rejected.
type Usage struct {
	Messages      int
	NewRecipients int
}

// Redactions are what an inbox masks in the mail agents read.
type Redactions struct {
	Kinds    []string `json:"kinds" enum:"card,iban,phone,code" doc:"What is masked: card numbers that pass the Luhn check, IBANs that pass their check, phone numbers, and the one-time codes of senders that could not be verified"`
	Patterns []string `json:"patterns" doc:"Words to mask, in any case. A * stands for any characters that are not spaces"`
}

// Empty reports whether nothing is masked.
func (r Redactions) Empty() bool { return len(r.Kinds) == 0 && len(r.Patterns) == 0 }

// KnownSenders answers which of the addresses wrote a message the inbox
// received.
func KnownSenders(ctx context.Context, q Q, inboxID string, addresses []string) ([]string, error) {
	return all(ctx, q, value[string], `SELECT a.value FROM json_each(?) a WHERE EXISTS
		(SELECT 1 FROM messages m WHERE m.inbox_id = ? AND m.from_address = a.value AND m.direction = 'inbound' AND m.status = 'received')`, toJSON(addresses), inboxID)
}

// ActorUsage counts what an agent or an API key wrote since t: its
// messages, and the new recipients among fresh that it already wrote to.
func ActorUsage(ctx context.Context, q Q, actor string, t time.Time, fresh []string) (u Usage, repeated int, err error) {
	_, err = one(ctx, q, func(s scanner) (struct{}, error) {
		return struct{}{}, s.Scan(&u.Messages, &u.NewRecipients, &repeated)
	}, `SELECT count(*) FILTER (WHERE address = ''), count(DISTINCT address) FILTER (WHERE address <> ''),
		count(DISTINCT address) FILTER (WHERE address IN (SELECT value FROM json_each(?)))
		FROM actor_sends WHERE actor = ? AND at >= ?`, toJSON(fresh), actor, ms(t))
	return u, repeated, err
}

// UsageByActor counts what every agent and API key wrote since t, by id.
func UsageByActor(ctx context.Context, q Q, t time.Time) (map[string]Usage, error) {
	out := map[string]Usage{}
	_, err := all(ctx, q, func(s scanner) (struct{}, error) {
		var actor string
		var u Usage
		err := s.Scan(&actor, &u.Messages, &u.NewRecipients)
		out[actor] = u
		return struct{}{}, err
	}, `SELECT actor, count(*) FILTER (WHERE address = ''), count(DISTINCT address) FILTER (WHERE address <> '')
		FROM actor_sends WHERE at >= ? GROUP BY actor`, ms(t))
	return out, err
}

// CountActorSend counts a message, and the new recipients among those it
// goes to, against the limits of who wrote it.
func CountActorSend(ctx context.Context, q Q, actor string, m Message, fresh []string) error {
	_, err := exec(ctx, q, "INSERT INTO actor_sends (message_id, actor, address, at) SELECT ?, ?, value, ? FROM json_each(?)",
		m.ID, actor, ms(m.CreatedAt), toJSON(append([]string{""}, fresh...)))
	return err
}

// SetKeyLimits stores the limits of an API key and answers its name.
func SetKeyLimits(ctx context.Context, q Q, id string, l Limits) (string, error) {
	return one(ctx, q, value[string], "UPDATE api_keys SET limits = ? WHERE id = ? RETURNING name", toJSON(l), id)
}

// SetGrantLimits stores the limits of a connected agent.
func SetGrantLimits(ctx context.Context, q Q, id string, l Limits) error {
	return must(ctx, q, "UPDATE oauth_grants SET limits = ? WHERE id = ? AND access_hash IS NOT NULL", toJSON(l), id)
}

// StartOfText answers the first characters of the text of messages, by id.
func StartOfText(ctx context.Context, q Q, ids []string, n int) (map[string]string, error) {
	out := map[string]string{}
	args := []any{n}
	where := in("id", ids, &args)
	_, err := all(ctx, q, func(s scanner) (struct{}, error) {
		var id, text string
		err := s.Scan(&id, &text)
		out[id] = text
		return struct{}{}, err
	}, "SELECT id, substr(text, 1, ?) FROM messages WHERE "+where, args...) //nolint:gosec // G202: where holds only placeholders
	return out, err
}

// MarkMasked stores which kinds of content the history of a message says
// were masked for an agent.
func MarkMasked(ctx context.Context, q Q, id string, kinds []string) error {
	return must(ctx, q, "UPDATE messages SET detail = json_set(detail, '$.masked', json(?)) WHERE id = ?", toJSON(kinds), id)
}

// Notice is a message to a person that mail of an inbox waits for them.
type Notice struct {
	InboxID string
	At      time.Time
	Reason  string
}

// QueueNotice asks for a notice about an inbox unless one was asked for
// less than every ago, and reports whether it did.
func QueueNotice(ctx context.Context, q Q, n Notice, every time.Duration) (bool, error) {
	changed, err := exec(ctx, q, `INSERT INTO notices (inbox_id, at, reason, pending) VALUES (?, ?, ?, 1)
		ON CONFLICT (inbox_id) DO UPDATE SET at = excluded.at, reason = excluded.reason, pending = 1 WHERE notices.at <= ?`,
		n.InboxID, ms(n.At), n.Reason, ms(n.At.Add(-every)))
	return changed > 0, err
}

// PendingNotices answers the notices that were not sent yet.
func PendingNotices(ctx context.Context, q Q) ([]Notice, error) {
	return all(ctx, q, func(s scanner) (n Notice, err error) {
		err = s.Scan(&n.InboxID, millis{&n.At}, &n.Reason)
		return n, err
	}, "SELECT inbox_id, at, reason FROM notices INDEXED BY notices_pending WHERE pending = 1")
}

// SettleNotice marks the notice of an inbox as dealt with.
func SettleNotice(ctx context.Context, q Q, inboxID string) error {
	_, err := exec(ctx, q, "UPDATE notices SET pending = 0 WHERE inbox_id = ?", inboxID)
	return err
}
