package store

import (
	"context"
	"slices"
	"time"
)

// Incoming are the rules of an inbox on what it receives, beside its
// receive policy.
type Incoming struct {
	HoldAccount bool     `json:"hold_account_mail" doc:"Hold for a person, whoever sent it, a message that lets who opens it take over an account: a link or a code that resets a password, changes an address, turns off a second factor, approves a device or gives the account away. Codes to sign in and to confirm a new account are not held"`
	HoldSenders []string `json:"hold_senders" example:"billing.example.com" doc:"Senders whose mail always waits for a person, also when they are on the trusted list: addresses, domains, and *.example.com for the subdomains of one"`
}

// NewIncoming are the rules of a new inbox on what it receives.
func NewIncoming() Incoming { return Incoming{HoldAccount: true, HoldSenders: []string{}} }

// Same reports whether i holds what other holds.
func (i Incoming) Same(other Incoming) bool {
	return i.HoldAccount == other.HoldAccount && slices.Equal(i.HoldSenders, other.HoldSenders)
}

// What the sender of a received message is to its inbox.
const (
	SenderNotice     = "notice"
	SenderUnverified = "unverified"
	SenderTrusted    = "trusted"
	SenderAnswer     = "answer"
	SenderWrittenTo  = "written_to"
	SenderKnown      = "known"
	SenderFirst      = "first"
)

// Whose domain a lookalike imitates, beside one on the trusted list.
const (
	LikeInstance  = "instance"
	LikeWrittenTo = "written_to"
)

// Meet notes that an inbox got mail of a verified sender. Name is the name
// they wrote, in the form Namesakes looks for, and "" for one that says
// little.
func Meet(ctx context.Context, q Q, inboxID, address, name string) error {
	_, err := exec(ctx, q, "INSERT INTO correspondents (inbox_id, address, name) VALUES (?, lower(?), ?) ON CONFLICT DO UPDATE SET name = excluded.name WHERE excluded.name <> ''", inboxID, address, name)
	return err
}

// Met reports whether an inbox got mail of an address before that was
// verified.
func Met(ctx context.Context, q Q, inboxID, address string) (bool, error) {
	n, err := one(ctx, q, value[int], "SELECT count(*) FROM correspondents WHERE inbox_id = ? AND address = lower(?)", inboxID, address)
	return n > 0, err
}

// SentTo reports whether an inbox sent a message to an address.
func SentTo(ctx context.Context, q Q, inbox Inbox, address string) (bool, error) {
	n, err := one(ctx, q, value[int], `SELECT EXISTS (SELECT 1 FROM addressed d JOIN messages m ON m.id = d.message_id
		WHERE d.address = lower(?) AND d.inbox = ? AND m.status = 'sent')`, address, inbox.Address)
	return n > 0, err
}

// Namesakes answers the addresses, but for one, of the correspondents of an
// inbox who have one of the names and whom the inbox trusts or wrote to.
func Namesakes(ctx context.Context, q Q, inbox Inbox, address string, names []string) ([]string, error) {
	return all(ctx, q, value[string], `SELECT c.address FROM json_each(?) n JOIN correspondents c ON c.inbox_id = ? AND c.name = n.value AND c.name <> ''
		WHERE c.address <> lower(?) AND (EXISTS (SELECT 1 FROM json_each(?) t WHERE t.value IN (c.address, substr(c.address, instr(c.address, '@') + 1))
			OR t.value LIKE '*.%' AND substr(c.address, -length(t.value) + 1) = substr(t.value, 2))
		OR EXISTS (SELECT 1 FROM addressed d JOIN messages m ON m.id = d.message_id WHERE d.address = c.address AND d.inbox = ? AND m.status = 'sent'))
		ORDER BY c.address LIMIT 50`, toJSON(names), inbox.ID, address, toJSON(inbox.Trusted), inbox.Address)
}

// SentIn reports whether an inbox sent a message in a thread.
func SentIn(ctx context.Context, q Q, thread string) (bool, error) {
	n, err := one(ctx, q, value[int], "SELECT EXISTS (SELECT 1 FROM messages WHERE thread_id = ? AND direction = 'outbound' AND status IN ('sent', 'sending', 'bounced'))", thread)
	return n > 0, err
}

// writtenTo is how many of the last messages of an inbox DomainsWrittenTo
// looks at.
const writtenTo = 1000

// DomainsWrittenTo answers the domains an inbox sent mail to lately.
func DomainsWrittenTo(ctx context.Context, q Q, inbox Inbox) ([]string, error) {
	return all(ctx, q, value[string], `SELECT DISTINCT substr(d.address, instr(d.address, '@') + 1) FROM
		(SELECT address, message_id FROM addressed WHERE inbox = ? ORDER BY at DESC LIMIT ?) d JOIN messages m ON m.id = d.message_id WHERE m.status = 'sent'`, inbox.Address, writtenTo)
}

// Expect notes until when an actor waits for a code of an organization in
// an inbox, and reports whether nobody did.
func Expect(ctx context.Context, q Q, inboxID, domain, actor string, now, until time.Time) (first bool, err error) {
	expected, err := Expected(ctx, q, inboxID, domain, now)
	if err != nil {
		return false, err
	}
	_, err = exec(ctx, q, "INSERT OR REPLACE INTO expectations (inbox_id, domain, actor, until) VALUES (?, ?, ?, ?)", inboxID, domain, actor, ms(until))
	return !expected, err
}

// Expected reports whether somebody waits for a code of an organization in
// an inbox.
func Expected(ctx context.Context, q Q, inboxID, domain string, now time.Time) (bool, error) {
	n, err := one(ctx, q, value[int], "SELECT count(*) FROM expectations WHERE inbox_id = ? AND domain = ? AND until > ?", inboxID, domain, ms(now))
	return n > 0, err
}

// MarkExpected notes that somebody asked for the codes of a message.
func MarkExpected(ctx context.Context, q Q, id string) error {
	return must(ctx, q, "UPDATE messages SET detail = json_set(detail, '$.expected', json('true')) WHERE id = ?", id)
}
