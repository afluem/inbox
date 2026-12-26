package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/afluem/inbox/internal/link"
)

const (
	briefColumns   = `m.seq, m.id, m.inbox_id, i.address, m.thread_id, m.direction, m.status, m.from_address, m.subject, m.preview, m.header_id, m.digest, m.attempts, m.next_attempt_at, m.created_at, m.sent_at, m.decided_at, m.detail, i.approvals, i.redactions, i.revision, `
	messageColumns = briefColumns + "m.text"
	listedColumns  = briefColumns + "''"
)

const messageFrom = ` FROM messages m JOIN inboxes i ON i.id = m.inbox_id `

func scanMessage(s scanner) (Message, error) {
	var m Message
	err := s.Scan(&m.Seq, &m.ID, &m.InboxID, &m.Inbox, &m.ThreadID, &m.Direction, &m.Status, &m.From, &m.Subject, &m.Preview,
		&m.HeaderID, &m.Digest, &m.Attempts, millis{&m.Next}, millis{&m.CreatedAt}, millis{&m.SentAt}, millis{&m.DecidedAt}, asJSON[Detail]{&m.Detail}, &m.Needed, asJSON[Redactions]{&m.Masks}, &m.Revision, &m.Text)
	return m, err
}

// InsertMessage adds a message and indexes it for search, also as an
// inbox that masks parts of its mail shows it.
func InsertMessage(ctx context.Context, q Q, m Message) error {
	var digest any
	if m.Digest != nil {
		digest = m.Digest
	}
	seq, err := one(ctx, q, value[int64], `INSERT INTO messages
		(id, inbox_id, thread_id, direction, status, from_address, subject, preview, header_id, digest, next_attempt_at, created_at, detail, text)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING seq`,
		m.ID, m.InboxID, m.ThreadID, m.Direction, m.Status, m.From, m.Subject, m.Preview, m.HeaderID, digest, ms(m.Next), ms(m.CreatedAt), toJSON(m.Detail), m.Text)
	if err != nil {
		return err
	}
	return index(ctx, q, seq, m)
}

func index(ctx context.Context, q Q, seq int64, m Message) error {
	if m.Withheld() {
		m = m.Cut(func(site string) string { return site })
	}
	sender := []string{m.FromName, m.From}
	for _, a := range m.To {
		sender = append(sender, a.Name, a.Address)
	}
	if _, err := exec(ctx, q, `INSERT INTO messages_fts (rowid, subject, sender, text, inbox) VALUES (?, ?, ?, ?, ?)`, seq, m.Subject, strings.Join(sender, " "), m.Text, word(m.InboxID)); err != nil {
		return err
	}
	return indexMasked(ctx, q, seq, m)
}

// Withheld reports whether the links of a message that name another site
// than they go to are kept from who reads it masked. A trusted sender, or a
// person who released the message, lets them through.
func (m Message) Withheld() bool { return m.MisleadingLink && !m.Trusted && m.DecidedBy == "" }

func (m Message) misleading() []string {
	var out []string
	for _, l := range m.Links {
		if l.Names != "" {
			out = append(out, l.URL)
		}
	}
	return out
}

// Cut answers a copy of m without the addresses that lead to the site of a
// misleading link of it, in what it shows but its links: with answers what
// stands in the place of one. The search index has the site there, so that
// who looks for a word learns nothing of the rest.
func (m Message) Cut(with func(site string) string) Message {
	targets := m.misleading()
	clean := func(s string) string { return link.Cut(s, with, targets...) }
	names := func(list []Address) []Address {
		list = slices.Clone(list)
		for i := range list {
			list[i].Name = clean(list[i].Name)
		}
		return list
	}
	m.Subject, m.Text, m.Preview, m.FromName, m.To, m.Cc = clean(m.Subject), clean(m.Text), clean(m.Preview), clean(m.FromName), names(m.To), names(m.Cc)
	m.Attachments = slices.Clone(m.Attachments)
	for i := range m.Attachments {
		m.Attachments[i].Filename = clean(m.Attachments[i].Filename)
	}
	return m
}

// MoveLast stores what a decision changed in a message and gives it a Seq
// after every other, so that who reads an inbox from a cursor meets it as
// new. It stays the same message, with its id, its times and its history.
// m needs its Text, which the search index takes again.
func MoveLast(ctx context.Context, q Q, m *Message) error {
	before := m.Seq
	seq, err := one(ctx, q, value[int64], `UPDATE messages SET seq = (SELECT seq + 1 FROM sqlite_sequence WHERE name = 'messages'), status = ?, detail = ?, decided_at = ?
		WHERE id = ? RETURNING seq`, m.Status, toJSON(m.Detail), ms(m.DecidedAt), m.ID)
	if err != nil {
		return err
	}
	if _, err := exec(ctx, q, "UPDATE sqlite_sequence SET seq = ? WHERE name = 'messages'", seq); err != nil {
		return err
	}
	if err := unindex(ctx, q, before); err != nil {
		return err
	}
	m.Seq = seq
	return index(ctx, q, seq, *m)
}

func unindex(ctx context.Context, q Q, seq int64) error {
	if _, err := exec(ctx, q, "DELETE FROM messages_fts WHERE rowid = ?", seq); err != nil {
		return err
	}
	_, err := exec(ctx, q, "DELETE FROM masked_fts WHERE rowid = ?", seq)
	return err
}

// GetMessage answers one message.
func GetMessage(ctx context.Context, q Q, id string) (Message, error) {
	return one(ctx, q, scanMessage, "SELECT "+messageColumns+messageFrom+"WHERE m.id = ?", id)
}

// SaveMessage stores what a decision or an attempt changed: the status,
// the detail, the attempts, the times and the names a relay gave it.
func SaveMessage(ctx context.Context, q Q, m Message) error {
	err := must(ctx, q, `UPDATE messages SET status = ?, detail = ?, attempts = ?, next_attempt_at = ?, sent_at = ?, decided_at = ? WHERE id = ?`,
		m.Status, toJSON(m.Detail), m.Attempts, ms(m.Next), ms(m.SentAt), ms(m.DecidedAt), m.ID)
	for _, relayID := range m.Relayed {
		if err == nil {
			_, err = exec(ctx, q, "INSERT OR IGNORE INTO relay_ids (inbox_id, relay_id, message_id) VALUES (?, ?, ?)", m.InboxID, relayID, m.ID)
		}
	}
	return err
}

// DeleteMessage removes a message, its search index and its history. What
// it counts for the limits stays for a day.
func DeleteMessage(ctx context.Context, q Q, m Message) error {
	if err := unindex(ctx, q, m.Seq); err != nil {
		return err
	}
	if _, err := exec(ctx, q, "UPDATE addressed SET gone = 1 WHERE message_id = ?", m.ID); err != nil {
		return err
	}
	return must(ctx, q, "DELETE FROM messages WHERE id = ?", m.ID)
}

// Filter chooses messages; an empty field filters nothing. Before and
// After are the Seq of messages, and Text asks for the whole text. Masked
// are the inboxes whose masked text, and not the text as it came, Query
// is looked for in. Whole looks for the words of Query as they are, and
// not for those that start so.
type Filter struct {
	Inboxes   []string
	Thread    string
	Direction string
	Status    string
	Hide      string
	From      string
	To        string
	Subject   string
	Query     string
	Masked    []MaskedInbox
	Whole     bool
	After     int64
	Before    int64
	Oldest    bool
	Text      bool
	Limit     int
}

func in(column string, values []string, args *[]any) string {
	for _, v := range values {
		*args = append(*args, v)
	}
	return column + " IN (" + strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", ") + ")"
}

func like(s string) string {
	return "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(s) + "%"
}

// word answers the id of an inbox as the search index holds it, in one
// piece.
func word(inboxID string) string { return strings.ReplaceAll(inboxID, "_", "") }

// lookup is what one of the search indexes is asked for.
type lookup struct{ table, match string }

// lookups answers what the search indexes are asked for, which is nothing
// when the query has no word. The inboxes are part of it, so a word that
// is common elsewhere costs a small inbox nothing. A message is in the
// answer of one of them at most.
func (f Filter) lookups() []lookup {
	words := strings.FieldsFunc(f.Query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	if len(words) == 0 {
		return nil
	}
	end := "\"*"
	if f.Whole {
		end = "\""
	}
	q := "{subject sender text} : (\"" + strings.Join(words, end+" AND \"") + end + ")"
	within := func(names []string) string { return "inbox : (\"" + strings.Join(names, "\" OR \"") + "\")" }
	var whole, masked, versions []string
	for _, i := range f.Masked {
		masked, versions = append(masked, word(i.ID)), append(versions, i.word())
	}
	for _, id := range f.Inboxes {
		if w := word(id); !slices.Contains(masked, w) {
			whole = append(whole, w)
		}
	}
	var all []lookup
	switch {
	case len(whole) > 0:
		all = append(all, lookup{"messages_fts", q + " AND " + within(whole)})
	case len(f.Inboxes) == 0 && len(masked) == 0:
		all = append(all, lookup{"messages_fts", q})
	case len(f.Inboxes) == 0:
		all = append(all, lookup{"messages_fts", q + " NOT " + within(masked)})
	}
	if len(masked) > 0 {
		all = append(all, lookup{"masked_fts", q + " AND " + within(versions)})
	}
	return all
}

var statuses = []string{Received, Held, WaitingApproval, Queued, Sending, Sent, Failed, Rejected, Bounced, Practice}

// status answers a comparison with the status written out, since SQLite
// uses a partial index only when it can read the value in the query.
func status(column, operator, name string) string {
	if !slices.Contains(statuses, name) {
		return "1 = 0"
	}
	return column + ".status " + operator + " '" + name + "'"
}

// where answers the condition of a filter over the messages called m, or
// another name, without its query and its Before.
func (f Filter) where(m string) (string, []any) {
	var args []any
	terms := []string{"1 = 1"}
	add := func(term string, values ...any) {
		terms = append(terms, strings.ReplaceAll(term, "@", m))
		args = append(args, values...)
	}
	if f.Inboxes != nil {
		terms = append(terms, in(m+".inbox_id", f.Inboxes, &args))
	}
	if f.Thread != "" {
		add("@.thread_id = ?", f.Thread)
	}
	if f.Direction != "" {
		add("@.direction = ?", f.Direction)
	}
	if f.Status != "" {
		terms = append(terms, status(m, "=", f.Status))
	}
	if f.Hide != "" {
		terms = append(terms, status(m, "<>", f.Hide))
	}
	if f.From != "" {
		add(`@.from_address LIKE ? ESCAPE '\'`, like(f.From))
	}
	if f.To != "" {
		add(`EXISTS (SELECT 1 FROM json_each(@.detail, '$.to') t WHERE t.value ->> 'address' LIKE ? ESCAPE '\')`, like(f.To))
	}
	if f.Subject != "" {
		add(`@.subject LIKE ? ESCAPE '\'`, like(f.Subject))
	}
	if f.After != 0 {
		add("@.seq > ?", f.After)
	}
	return strings.Join(terms, " AND "), args
}

// page answers the condition of a page of messages called m, which more
// may narrow. Over several inboxes it takes a page of each and leaves the
// caller to take one of those, since no index has them all in order.
func (f Filter) page(more func(m string) (string, []any)) (string, []any) {
	whole := func(f Filter, m string) (string, []any) {
		where, args := f.where(m)
		if f.Before != 0 {
			where += " AND " + m + ".seq < ?"
			args = append(args, f.Before)
		}
		if more == nil {
			return where, args
		}
		term, values := more(m)
		return where + " AND " + term, append(args, values...)
	}
	if len(f.Inboxes) < 2 || f.Thread != "" {
		return whole(f, "m")
	}
	each := f
	each.Inboxes = nil
	where, args := whole(each, "p")
	return "m.seq IN (SELECT o.seq FROM json_each(?) b, messages o WHERE o.seq IN (SELECT p.seq FROM messages p WHERE p.inbox_id = b.value AND " + where + f.order("p.seq") + "))",
		slices.Concat([]any{toJSON(f.Inboxes)}, args, []any{f.Limit})
}

func (f Filter) order(column string) string {
	if f.Oldest {
		return " ORDER BY " + column + " LIMIT ?"
	}
	return " ORDER BY " + column + " DESC LIMIT ?"
}

// from walks the messages that hold the words of a query in the order of
// the index, so a page of them ends the walk.
func (l lookup) from() string {
	return " FROM " + l.table + " f CROSS JOIN messages m ON m.seq = f.rowid CROSS JOIN inboxes i ON i.id = m.inbox_id WHERE " + l.table + " MATCH ? AND "
}

// ListMessages answers the messages f chooses, newest first unless
// f.Oldest.
func ListMessages(ctx context.Context, q Q, f Filter) ([]Message, error) {
	columns := listedColumns
	if f.Text {
		columns = messageColumns
	}
	if f.Query != "" {
		return found(ctx, q, columns, f)
	}
	where, args := f.page(nil)
	return all(ctx, q, scanMessage, "SELECT "+columns+messageFrom+"WHERE "+where+f.order("m.seq"), append(args, f.Limit)...) //nolint:gosec // G202: where holds only placeholders
}

func found(ctx context.Context, q Q, columns string, f Filter) ([]Message, error) {
	where, args := f.where("m")
	if f.Before != 0 {
		where += " AND f.rowid < ?"
		args = append(args, f.Before)
	}
	out := []Message{}
	for _, l := range f.lookups() {
		list, err := all(ctx, q, scanMessage, "SELECT "+columns+l.from()+where+f.order("f.rowid"), slices.Concat([]any{l.match}, args, []any{f.Limit})...) //nolint:gosec // G202: where holds only placeholders
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	slices.SortFunc(out, func(a, b Message) int {
		if f.Oldest {
			return cmp.Compare(a.Seq, b.Seq)
		}
		return cmp.Compare(b.Seq, a.Seq)
	})
	return out[:min(len(out), f.Limit)], nil
}

// Newest answers the Seq of the last message of an inbox, or 0.
func Newest(ctx context.Context, q Q, inboxID string) (int64, error) {
	return one(ctx, q, value[int64], "SELECT coalesce(max(seq), 0) FROM messages WHERE inbox_id = ?", inboxID)
}

// NewestBefore answers the Seq of the last message an inbox had at t, or
// 0. A message a person released counts from then, since that is when
// agents got it. It reads back from the newest, which for a recent t is a
// short way.
func NewestBefore(ctx context.Context, q Q, inboxID string, t time.Time) (int64, error) {
	return one(ctx, q, value[int64], "SELECT coalesce((SELECT seq FROM messages WHERE inbox_id = ? AND max(created_at, decided_at) < ? ORDER BY seq DESC LIMIT 1), 0)", inboxID, ms(t))
}

// Kept is a value that a received message gave as a secret or as a code.
type Kept struct {
	Value string
	From  Origin
}

const (
	keptMessages = 5000
	keptOfDomain = 100
)

// Secrets answers the values that the mail of an inbox gave as secrets.
func Secrets(ctx context.Context, q Q, inboxID string, limit int) ([]Kept, error) {
	return given(ctx, q, "secrets", inboxID, 0, limit)
}

// Codes answers the one-time codes of the mail of an inbox after a Seq.
func Codes(ctx context.Context, q Q, inboxID string, after int64, limit int) ([]Kept, error) {
	return given(ctx, q, "codes", inboxID, after, limit)
}

// given answers what the mail of an inbox gave under a name in its detail.
// Trusted senders come first, then verified ones, each kind with its last
// keptMessages messages that gave something. Of those that are not
// trusted, a domain has keptOfDomain values, the newest ones of each
// address in turn, so that no sender can push out what another one gave.
// Mail that is held or was rejected counts for nothing.
func given(ctx context.Context, q Q, name, inboxID string, after int64, limit int) ([]Kept, error) {
	type gave struct {
		from     Origin
		address  string
		standing int
		values   []string
	}
	scan := func(s scanner) (g gave, err error) {
		err = s.Scan(&g.from.ID, &g.from.ThreadID, &g.address, &g.standing, asJSON[[]string]{&g.values})
		return g, err
	}
	const standing = "CASE WHEN detail ->> '$.trusted' THEN 2 WHEN detail ->> '$.authentication.result' = 'pass' THEN 1 ELSE 0 END"
	var parts []string
	var args []any
	for rank := range 3 {
		parts = append(parts, fmt.Sprintf("SELECT * FROM (SELECT id, thread_id, from_address, %[1]s, detail -> '$.%[2]s' FROM messages INDEXED BY messages_%[2]s WHERE inbox_id = ? AND %[1]s = %[3]d AND seq > ? AND detail ->> '$.%[2]s' IS NOT NULL AND status = 'received' ORDER BY seq DESC LIMIT ?)", standing, name, 2-rank))
		args = append(args, inboxID, after, keptMessages)
	}
	list, err := all(ctx, q, scan, strings.Join(parts, " UNION ALL "), args...)
	if err != nil {
		return nil, err
	}
	type ranked struct {
		Kept
		domain         string
		standing, turn int
	}
	var values []ranked
	turns := map[string]int{}
	for _, g := range list {
		_, domain, _ := strings.Cut(g.address, "@")
		for _, v := range g.values {
			turn := 0
			if g.standing < 2 {
				key := strconv.Itoa(g.standing) + g.address
				turn, turns[key] = turns[key], turns[key]+1
			}
			values = append(values, ranked{Kept{v, g.from}, strconv.Itoa(g.standing) + domain, g.standing, turn})
		}
	}
	slices.SortStableFunc(values, func(a, b ranked) int { return cmp.Or(b.standing-a.standing, a.turn-b.turn) })
	var out []Kept
	taken := map[string]int{}
	for _, v := range values {
		if len(out) == limit {
			break
		}
		if taken[v.domain]++; v.standing == 2 || taken[v.domain] <= keptOfDomain {
			out = append(out, v.Kept)
		}
	}
	return out, nil
}

// Thread is a conversation of an inbox, as its last message. From wrote
// its last received message, and is nil when it has none.
type Thread struct {
	Last     Message
	Messages int
	From     *Address
	Returned *Returned
	Waiting  string
}

// Returned names a sent message that came back.
type Returned struct {
	ID      string    `json:"id" doc:"The id of the message"`
	To      []Address `json:"to" doc:"Whom it was sent to"`
	Subject string    `json:"subject" doc:"Its subject"`
}

// ListThreads answers the threads with a message f chooses, the one with
// the latest message first. It walks the messages from the newest and
// takes each that no later one of its thread follows, so a page costs the
// same in an inbox of any size. Messages counts what f chooses of the
// thread, apart from its query, and From is of a message f does not hide.
// Returned is the last sent message of the thread, if it came back, and
// Waiting the status of its last message that waits for a person.
func ListThreads(ctx context.Context, q Q, f Filter) ([]Thread, error) {
	f.Oldest = false
	same, sameArgs := f.where("n")
	from, fromArgs := Filter{Direction: Inbound, Hide: f.Hide}.where("n")
	shown, shownArgs := Filter{Hide: f.Hide}.where("n")
	query := "SELECT " + listedColumns +
		", (SELECT count(*) FROM messages n WHERE n.thread_id = m.thread_id AND " + same + ")" +
		", coalesce((SELECT json_object('address', n.from_address, 'name', n.detail ->> 'from_name') FROM messages n WHERE n.thread_id = m.thread_id AND " + from + " ORDER BY n.seq DESC LIMIT 1), 'null')" +
		", coalesce((SELECT iif(n.status = 'bounced', json_object('id', n.id, 'to', n.detail -> '$.to', 'subject', n.subject), 'null') FROM messages n WHERE n.thread_id = m.thread_id AND n.direction = 'outbound' ORDER BY n.seq DESC LIMIT 1), 'null')" +
		", coalesce((SELECT n.status FROM messages n WHERE n.thread_id = m.thread_id AND n.status IN ('waiting_approval', 'held') AND " + shown + " ORDER BY n.seq DESC LIMIT 1), '')" +
		messageFrom + "WHERE "
	queryArgs := slices.Concat(sameArgs, fromArgs, shownArgs)
	scan := func(s scanner) (t Thread, err error) {
		t.Last, err = scanMessage(more{s, []any{&t.Messages, asJSON[*Address]{&t.From}, asJSON[*Returned]{&t.Returned}, &t.Waiting}})
		return t, err
	}
	if f.Query != "" {
		last, err := foundThreads(ctx, q, f)
		if err != nil {
			return nil, err
		}
		return all(ctx, q, scan, query+"m.seq IN (SELECT value FROM json_each(?)) ORDER BY m.seq DESC", append(queryArgs, toJSON(last))...)
	}
	where, args := f.page(func(m string) (string, []any) {
		return "NOT EXISTS (SELECT 1 FROM messages n WHERE n.thread_id = " + m + ".thread_id AND n.seq > " + m + ".seq AND " + same + ")", sameArgs
	})
	return all(ctx, q, scan, query+where+f.order("m.seq"), slices.Concat(queryArgs, args, []any{f.Limit})...)
}

// foundThreads answers the Seq of the latest message with the words of f
// of each thread of a page. It walks from the newest, also for a later
// page, to know which threads were on the ones before.
func foundThreads(ctx context.Context, q Q, f Filter) ([]int64, error) {
	last := []int64{}
	for _, l := range f.lookups() {
		some, err := l.threads(ctx, q, f)
		if err != nil {
			return nil, err
		}
		last = append(last, some...)
	}
	slices.SortFunc(last, func(a, b int64) int { return cmp.Compare(b, a) })
	return last[:min(len(last), f.Limit)], nil
}

func (l lookup) threads(ctx context.Context, q Q, f Filter) ([]int64, error) {
	var last []int64
	where, args := f.where("m")
	rows, err := q.QueryContext(ctx, "SELECT m.seq, m.thread_id"+l.from()+where+" ORDER BY f.rowid DESC", append([]any{l.match}, args...)...) //nolint:gosec // G202: where holds only placeholders
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for len(last) < f.Limit && rows.Next() {
		var seq int64
		var thread string
		if err := rows.Scan(&seq, &thread); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		if !seen[thread] && (f.Before == 0 || seq < f.Before) {
			last = append(last, seq)
		}
		seen[thread] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return last, nil
}

// more scans the columns that follow those of a message.
type more struct {
	scanner
	columns []any
}

func (m more) Scan(dest ...any) error { return m.scanner.Scan(append(dest, m.columns...)...) }

// HasDigest reports whether the inbox already holds the same bytes, as
// when a sending server repeats a message it got no answer for.
func HasDigest(ctx context.Context, q Q, inboxID string, digest []byte) (bool, error) {
	n, err := one(ctx, q, value[int], "SELECT count(*) FROM messages WHERE inbox_id = ? AND digest = ?", inboxID, digest)
	return n > 0, err
}

// ByHeaderIDs answers the latest message of an inbox whose Message-ID is
// one of ids.
func ByHeaderIDs(ctx context.Context, q Q, inboxID string, ids []string) (Message, error) {
	if len(ids) == 0 {
		return Message{}, ErrNotFound
	}
	args := []any{inboxID}
	where := in("header_id", ids, &args)
	return one(ctx, q, scanMessage, "SELECT "+messageColumns+messageFrom+"WHERE m.seq = (SELECT max(seq) FROM messages INDEXED BY messages_header WHERE inbox_id = ? AND "+where+")", args...) //nolint:gosec // G202: where holds only placeholders
}

// ByRelayIDs answers the message of an inbox whose relay gave it the name
// before the @ in one of ids. Some services replace the Message-ID, so
// those who answer name a message the instance never wrote.
func ByRelayIDs(ctx context.Context, q Q, inboxID string, ids []string) (Message, error) {
	if len(ids) == 0 {
		return Message{}, ErrNotFound
	}
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i], _, _ = strings.Cut(id, "@")
	}
	args := []any{inboxID}
	where := in("relay_id", names, &args)
	return one(ctx, q, scanMessage, "SELECT "+messageColumns+messageFrom+"WHERE m.id = (SELECT message_id FROM relay_ids WHERE inbox_id = ? AND "+where+" LIMIT 1)", args...) //nolint:gosec // G202: where holds only placeholders
}

// recent is how many messages of an inbox AskedAbout looks at.
const recent = 200

// AskedAbout answers the latest of the recent messages an inbox sent to an
// address with a subject, of which an answer has the same or one with
// "Re: ".
func AskedAbout(ctx context.Context, q Q, inboxID, address, subject string) (Message, error) {
	subject = strings.ToLower(strings.TrimSpace(subject))
	return one(ctx, q, scanMessage, "SELECT "+messageColumns+messageFrom+`WHERE m.seq = (SELECT max(r.seq)
		FROM (SELECT seq, direction, sent_at, subject, detail FROM messages WHERE inbox_id = ? ORDER BY seq DESC LIMIT ?) r
		WHERE r.direction = 'outbound' AND r.sent_at > 0 AND lower(r.subject) IN (?, 're: ' || ?)
		AND EXISTS (SELECT 1 FROM json_each(r.detail, '$.to') t WHERE lower(t.value ->> 'address') = lower(?)))`, inboxID, recent, subject, subject, address)
}

// WroteTo reports whether the inbox sent address a message in the thread.
func WroteTo(ctx context.Context, q Q, thread, address string) (bool, error) {
	n, err := one(ctx, q, value[int], `SELECT count(*) FROM messages m, json_each(m.detail, '$.to') t
		WHERE m.thread_id = ? AND m.direction = 'outbound' AND m.status IN ('sent', 'sending') AND lower(t.value ->> 'address') = lower(?)`, thread, address)
	return n > 0, err
}

// CountSends counts the messages an address was asked to send since t.
// It does not count those a person rejected, and does count those deleted
// since.
func CountSends(ctx context.Context, q Q, address string, t time.Time) (n int, oldest time.Time, err error) {
	type row struct {
		n  int
		at time.Time
	}
	r, err := one(ctx, q, func(s scanner) (r row, err error) { err = s.Scan(&r.n, millis{&r.at}); return },
		"SELECT count(*), coalesce(min(at), 0) FROM sends WHERE address = ? AND at >= ?", address, ms(t))
	return r.n, r.at, err
}

// CountSend counts a message against the daily limit of its address.
func CountSend(ctx context.Context, q Q, m Message) error {
	_, err := exec(ctx, q, "INSERT INTO sends (message_id, address, at) VALUES (?, ?, ?)", m.ID, m.From, ms(m.CreatedAt))
	return err
}

// UncountSend takes a message off the daily limit.
func UncountSend(ctx context.Context, q Q, id string) error {
	if _, err := exec(ctx, q, "DELETE FROM sends WHERE message_id = ?", id); err != nil {
		return err
	}
	if _, err := exec(ctx, q, "DELETE FROM addressed WHERE message_id = ?", id); err != nil {
		return err
	}
	_, err := exec(ctx, q, "DELETE FROM actor_sends WHERE message_id = ?", id)
	return err
}

// ClaimQueued marks up to n due messages as sending and answers them.
func ClaimQueued(ctx context.Context, q Q, now time.Time, n int) ([]Message, error) {
	ids, err := all(ctx, q, value[string], `UPDATE messages SET status = 'sending' WHERE seq IN
		(SELECT seq FROM messages INDEXED BY messages_queued WHERE status = 'queued' AND next_attempt_at <= ? ORDER BY next_attempt_at LIMIT ?) RETURNING id`, ms(now), n)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var args []any
	return all(ctx, q, scanMessage, "SELECT "+listedColumns+messageFrom+"WHERE "+in("m.id", ids, &args), args...)
}

// RequeueSending puts back the messages a stopped process was sending.
func RequeueSending(ctx context.Context, q Q) (int64, error) {
	return exec(ctx, q, "UPDATE messages SET status = 'queued' WHERE status = 'sending'")
}

// OldestSince answers the Seq of the first message created at t or later,
// or one above every message.
func OldestSince(ctx context.Context, q Q, t time.Time) (int64, error) {
	return one(ctx, q, value[int64], "SELECT coalesce((SELECT seq FROM messages WHERE created_at >= ? ORDER BY seq LIMIT 1), 1 << 62)", ms(t))
}

// SettledMessages answers up to n messages before seq that wait for
// nothing.
func SettledMessages(ctx context.Context, q Q, before int64, n int) ([]Message, error) {
	return all(ctx, q, scanMessage, "SELECT "+listedColumns+messageFrom+"WHERE m.seq < ? AND m.status NOT IN ('queued', 'sending', 'waiting_approval') ORDER BY m.seq LIMIT ?", before, n)
}

// Pending counts what waits for a person in some inboxes; nil is every
// one. What waits for somebody else's approval after their own is left out.
func Pending(ctx context.Context, q Q, inboxes []string, account string) (waiting, held int, err error) {
	var args []any
	of := ""
	if inboxes != nil {
		of = " AND " + in("inbox_id", inboxes, &args)
	}
	if waiting, err = one(ctx, q, value[int], `SELECT count(*) FROM messages m WHERE status = 'waiting_approval'`+of+`
		AND NOT ((SELECT approvals FROM inboxes WHERE id = m.inbox_id) > 1 AND EXISTS (SELECT 1 FROM json_each(m.detail, '$.approvals') WHERE value ->> 'id' = ?))`, append(slices.Clone(args), account)...); err != nil {
		return 0, 0, err
	}
	held, err = one(ctx, q, value[int], "SELECT count(*) FROM messages WHERE status = 'held'"+of, args...)
	return waiting, held, err
}

// Undecided counts the messages that wait for approval in some inboxes,
// nil is every one, without those a person approved already.
func Undecided(ctx context.Context, q Q, inboxes []string, account string) (int, error) {
	var args []any
	of := ""
	if inboxes != nil {
		of = " AND " + in("inbox_id", inboxes, &args)
	}
	return one(ctx, q, value[int], `SELECT count(*) FROM messages m WHERE status = 'waiting_approval'`+of+`
		AND NOT EXISTS (SELECT 1 FROM json_each(m.detail, '$.approvals') WHERE value ->> 'id' = ?)`, append(args, account)...)
}

// Withdraw takes back what a person approved from the messages that still
// wait.
func Withdraw(ctx context.Context, q Q, account string) error {
	_, err := exec(ctx, q, `UPDATE messages SET detail = json_set(detail, '$.approvals',
			json((SELECT json_group_array(json(value)) FROM json_each(detail, '$.approvals') WHERE value ->> 'id' <> ?)))
		WHERE status = 'waiting_approval' AND EXISTS (SELECT 1 FROM json_each(detail, '$.approvals') WHERE value ->> 'id' = ?)`, account, account)
	return err
}

// Idempotent answers the message an earlier request with key created, and
// the hash of that request.
func Idempotent(ctx context.Context, q Q, actor, key string) (messageID string, hash []byte, err error) {
	type row struct {
		id   string
		hash []byte
	}
	r, err := one(ctx, q, func(s scanner) (r row, err error) { err = s.Scan(&r.id, &r.hash); return },
		"SELECT message_id, request_hash FROM idempotency WHERE actor = ? AND key = ?", actor, key)
	return r.id, r.hash, err
}

// SaveIdempotent keeps the message a request with key created.
func SaveIdempotent(ctx context.Context, q Q, actor, key string, hash []byte, messageID string, now time.Time) error {
	_, err := exec(ctx, q, "INSERT INTO idempotency (actor, key, request_hash, message_id, created_at) VALUES (?, ?, ?, ?, ?)", actor, key, hash, messageID, ms(now))
	return err
}
