package store

import (
	"context"
	"slices"
	"time"
)

// Names of the limits of an agent or an API key, as a message that one of
// them made wait says which.
const (
	LimitMessages   = "daily_messages"
	LimitRecipients = "daily_new_recipients"
	LimitDomains    = "recipient_domains"

	// The names of the limits that hold for every agent and API key.
	LimitInboxRecipients = "daily_recipients"
	LimitFirstContacts   = "daily_first_contacts"
	LimitThreadPace      = "thread_pace"
	LimitAddressPace     = "recipient_pace"
	LimitSameText        = "same_text"
	LimitPaused          = "paused"
)

// What a message written in practice would have done.
const (
	WouldSend = "sent"
	WouldWait = "waited"
)

// How much of a received message an agent or an API key reads.
const (
	ReadsEverything = "everything"
	ReadsText       = "text"
	ReadsFacts      = "facts"
)

// Limits are what a person lets one agent or one API key write and read,
// whatever the rules of the inbox allow. A nil number and an empty list or
// text limit nothing.
type Limits struct {
	Reads              string   `json:"reads,omitempty" enum:"everything,text,facts" doc:"How much of a received message it reads. everything, also when absent: all of it. text: its text without the links and the files. facts: what the instance knows, such as the sender, the checks and the time, and no word of the sender; the codes it asks for with a wait for a code still come"`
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
	Kinds    []string `json:"kinds" enum:"card,iban,phone,code,unexpected_code" doc:"What is masked: card numbers that pass the Luhn check, IBANs that pass their check, phone numbers, and with code the one-time codes of senders that could not be verified. unexpected_code masks those and every other code that no agent waited for"`
	Patterns []string `json:"patterns" doc:"Words to mask, in any case. A * stands for any characters that are not spaces"`

	// UnmaskedFiles gives agents the files that cannot be masked.
	UnmaskedFiles bool `json:"unmasked_files,omitempty" doc:"Give agents also the files that cannot be masked, such as images and PDFs, as they came. Without it those are for a person while anything is masked"`
}

// Empty reports whether nothing is masked.
func (r Redactions) Empty() bool { return len(r.Kinds) == 0 && len(r.Patterns) == 0 }

// Same reports whether r masks what other masks.
func (r Redactions) Same(other Redactions) bool {
	return slices.Equal(r.Kinds, other.Kinds) && slices.Equal(r.Patterns, other.Patterns)
}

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
// AccountID is the person, or "" for the notice address of the instance.
// At is when it was last asked for, Since when the tries to send it
// began, and Next when the next one is due.
type Notice struct {
	InboxID   string
	AccountID string
	At        time.Time
	Since     time.Time
	Next      time.Time
	Reason    string
	Attempts  int
}

// QueueNotice asks for a notice to somebody about an inbox unless one was
// asked for less than every ago, and reports whether it did. One that still waits
// for another try keeps its schedule.
func QueueNotice(ctx context.Context, q Q, n Notice, every time.Duration) (bool, error) {
	changed, err := exec(ctx, q, `INSERT INTO notices (inbox_id, account_id, at, since, next_at, reason, pending) VALUES (?1, ?5, ?2, ?2, ?2, ?3, 1)
		ON CONFLICT (inbox_id, account_id) DO UPDATE SET at = excluded.at, reason = excluded.reason, pending = 1, attempts = iif(notices.pending, notices.attempts, 0),
			since = iif(notices.pending, notices.since, excluded.since), next_at = iif(notices.pending, notices.next_at, excluded.next_at)
		WHERE notices.at <= ?4`, n.InboxID, ms(n.At), n.Reason, ms(n.At.Add(-every)), n.AccountID)
	return changed > 0, err
}

// DueNotices answers the notices to send now, the one that waits longest
// first.
func DueNotices(ctx context.Context, q Q, now time.Time) ([]Notice, error) {
	return all(ctx, q, func(s scanner) (n Notice, err error) {
		err = s.Scan(&n.InboxID, &n.AccountID, millis{&n.At}, millis{&n.Since}, millis{&n.Next}, &n.Reason, &n.Attempts)
		return n, err
	}, "SELECT inbox_id, account_id, at, since, next_at, reason, attempts FROM notices INDEXED BY notices_due WHERE pending = 1 AND next_at <= ? ORDER BY next_at", ms(now))
}

// SettleNotice ends the tries of a notice, which was sent or given up
// now. One asked for since n was read waits until the next may go out.
func SettleNotice(ctx context.Context, q Q, n Notice, now time.Time, every time.Duration) error {
	_, err := exec(ctx, q, "UPDATE notices SET pending = at > ?1, at = ?2, since = ?2, next_at = ?3, attempts = 0 WHERE inbox_id = ?4 AND account_id = ?5", ms(n.At), ms(now), ms(now.Add(every)), n.InboxID, n.AccountID)
	return err
}

// DropNotice forgets a notice that has nothing to say any more, so the
// next message that waits asks for one at once.
func DropNotice(ctx context.Context, q Q, n Notice) error {
	_, err := exec(ctx, q, "DELETE FROM notices WHERE inbox_id = ? AND account_id = ? AND at = ?", n.InboxID, n.AccountID, ms(n.At))
	return err
}

// DeferNotice stores that a try of a notice failed, when its tries began,
// and when the next one comes, unless RestartNotices ran since n was read.
func DeferNotice(ctx context.Context, q Q, n Notice, next time.Time) error {
	_, err := exec(ctx, q, "UPDATE notices SET attempts = attempts + 1, since = ?, next_at = ? WHERE inbox_id = ? AND account_id = ? AND next_at = ?", ms(n.Since), ms(next), n.InboxID, n.AccountID, ms(n.Next))
	return err
}

// RestartNotices makes the notices to the notice address that wait for
// another try due now, as if they had not been tried.
func RestartNotices(ctx context.Context, q Q, now time.Time) error {
	_, err := exec(ctx, q, "UPDATE notices SET attempts = 0, since = ?1, next_at = ?1 WHERE pending = 1 AND account_id = ''", ms(now))
	return err
}

func forgetNotices(ctx context.Context, q Q, account string) error {
	_, err := exec(ctx, q, "DELETE FROM notices WHERE account_id = ?", account)
	return err
}

// SetNotices turns the notices of a person on or off. Off, the ones that
// wait are forgotten.
func SetNotices(ctx context.Context, q Q, account string, on bool) error {
	if !on {
		if err := forgetNotices(ctx, q, account); err != nil {
			return err
		}
	}
	return must(ctx, q, "UPDATE accounts SET notices = ? WHERE id = ?", on, account)
}

// HideFirstSteps keeps whether a person hid the first steps of the console.
func HideFirstSteps(ctx context.Context, q Q, account string, hidden bool) error {
	return must(ctx, q, "UPDATE accounts SET first_steps_hidden = ? WHERE id = ?", hidden, account)
}

// ListNoticed answers the people who asked for notices and decide about
// mail.
func ListNoticed(ctx context.Context, q Q) ([]Account, error) {
	return all(ctx, q, scanAccount, "SELECT "+accountColumns+" FROM accounts a WHERE a.notices = 1 AND a.role <> 'reader'")
}
