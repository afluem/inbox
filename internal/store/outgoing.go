package store

import (
	"context"
	"slices"
	"strings"
	"time"
)

// After reading what a message that an agent writes waits for a person.
const (
	ReadingOff        = "off"
	ReadingUnverified = "unverified"
)

// Contacts is the kind of content that many addresses or telephones of
// people are, beside the kinds that package redact finds.
const Contacts = "contacts"

// When the instance says in a message that an AI agent wrote it.
const (
	LabelOff        = "off"
	LabelUnattended = "unattended"
	LabelFirst      = "first"
	LabelAlways     = "always"
)

// Label is the sentence that the instance puts at the top of what agents
// and API keys write. Without a Text it is one of the instance, which also
// says whether a person approved the message.
type Label struct {
	When string `json:"when" enum:"off,unattended,first,always" doc:"Which messages have it. unattended: those that leave without a person. first: those too, and the first one of a conversation that each recipient gets, approved or not. always: all that agents and API keys write. What a person writes in the console never has it"`
	Text string `json:"text,omitempty" doc:"The sentence, on one line of at most 300 characters, without links. Without it the instance says that an AI agent wrote the message on behalf of the name of the inbox, or its address, and whether a person approved it"`
}

// Outgoing are the rules of an inbox about what agents and API keys write,
// beside its send policy.
type Outgoing struct {
	Links        []string `json:"links" example:"docs.example.com" doc:"The sites whose links and pictures agents may send, whatever their addresses carry: example.com, or *.example.com for the hosts under one. A link to any other site that can carry data waits for a person, and so does a picture that mail programs load"`
	AnswersCarry bool     `json:"answers_carry" doc:"Let what goes out without a person have calendar files and, under the replies policy, new links and files. Without it they wait unless every recipient is on the trusted list"`
	AfterReading string   `json:"after_reading" enum:"off,unverified" doc:"unverified: once an agent or an API key read a message whose sender could not be verified, what it starts or widens in the next hour waits. A plain answer to a verified sender does not"`
	Kinds        []string `json:"kinds" enum:"card,iban,cpf,cnpj,contacts" doc:"The personal data that makes a message wait: card numbers, IBANs, CPFs and CNPJs that pass their check, and lists of the addresses or telephones of ten people or more"`
	Words        []string `json:"words" doc:"Words that make a message wait, in any case. A * stands for any characters that are not spaces"`
	Label        Label    `json:"label,omitzero" doc:"The sentence at the top of a message that says that an AI agent wrote it. The instance adds it, so an agent cannot leave it out. A change without label keeps the one there is"`
}

// NewOutgoing are the rules of a new inbox.
func NewOutgoing() Outgoing {
	return Outgoing{Links: []string{}, AfterReading: ReadingUnverified, Kinds: []string{"card", "iban", "cpf", Contacts}, Words: []string{}, Label: Label{When: LabelUnattended}}
}

// Same reports whether o has the rules of other.
func (o Outgoing) Same(other Outgoing) bool {
	return o.Label == other.Label && o.AnswersCarry == other.AnswersCarry && o.AfterReading == other.AfterReading && slices.Equal(o.Links, other.Links) && slices.Equal(o.Kinds, other.Kinds) && slices.Equal(o.Words, other.Words)
}

// What a recipient is to an inbox before a message goes out.
const (
	RelationWriter = "writer"
	RelationThread = "thread"
	RelationKnown  = "known"
	RelationNew    = "new"
)

// Where a link of a message to send comes from.
const (
	OriginThread  = "thread"
	OriginAllowed = "allowed"
	OriginNew     = "new"
)

// Recipient is one address a message goes to, and what the instance knows
// about it.
type Recipient struct {
	Address  string `json:"address" doc:"The address"`
	Field    string `json:"field" enum:"to,cc,bcc" doc:"Where the message names it. Nobody else sees who is in bcc"`
	Relation string `json:"relation" enum:"writer,thread,known,new" doc:"writer: it wrote the message this answers, and was verified. thread: it is in the conversation. known: this inbox had mail with it before. new: none of these"`
	Internal bool   `json:"internal,omitempty" doc:"It is an inbox of this instance"`
	Trusted  bool   `json:"trusted,omitempty" doc:"It is on the trusted list of the inbox"`
}

// SentLink is a link, a picture or another address in a message to send.
type SentLink struct {
	URL    string `json:"url" doc:"The whole address"`
	Site   string `json:"site" doc:"The site it goes to"`
	Text   string `json:"text,omitempty" doc:"What a reader clicks"`
	Origin string `json:"origin" enum:"thread,allowed,new" doc:"thread: a message of the conversation has the same address. allowed: its site is on the list of the inbox or is of this instance. new: who wrote the message made it"`
	Loads  bool   `json:"loads,omitempty" doc:"Mail programs ask the site for it when they show the message, before anybody clicks"`
	Doubt  string `json:"doubt,omitempty" example:"with values after its ?" doc:"What about a new address can carry data or hide where it goes"`
}

// SentFile is a file in a message to send.
type SentFile struct {
	Index    int     `json:"index" doc:"The number of the attachment in its message, from 0"`
	SHA256   string  `json:"sha256" doc:"The SHA-256 of its bytes, in hex"`
	Detected string  `json:"detected,omitempty" doc:"The type its bytes say, when that is another than its name or its type says"`
	Received *Origin `json:"received,omitempty" doc:"The message of this inbox that brought the same file, so sending it forwards it"`
	Doubt    string  `json:"doubt,omitempty" enum:"calendar,opens,mail,differs" doc:"What about it a person should look at. calendar: it is an invitation or another calendar file. opens: it can run a program or open a page. mail: it is another message. differs: its bytes are not what its name says"`
}

// Reading is a received message that somebody read shortly before they
// wrote.
type Reading struct {
	Origin
	From string `json:"from" doc:"Who the message says wrote it"`
}

// Review is what the instance found out by itself about a message that an
// agent or an API key wrote. No word of it is by who wrote the message.
type Review struct {
	Recipients []Recipient `json:"recipients" doc:"Every address the message goes to"`
	Links      []SentLink  `json:"links,omitempty" doc:"Every address in its text and its HTML, those with a doubt first"`
	Files      []SentFile  `json:"files,omitempty" doc:"Its files"`
	Read       []Reading   `json:"read,omitempty" doc:"The messages of senders that could not be verified which its writer read in the hour before"`
	Findings   []Finding   `json:"findings,omitempty" doc:"Why it waits, one for each check"`
	Sensitive  bool        `json:"sensitive,omitempty" doc:"Something in it cannot be taken back once it leaves, so who approves it proves who they are first when that was more than 15 minutes ago"`
	SHA256     string      `json:"sha256,omitempty" doc:"The SHA-256 of the message as it leaves, in hex"`
	Digest     string      `json:"digest,omitempty" doc:"What an approval is of: the message, its recipients, who wrote it and the rules its inbox has now. Send it back with the approval, which is refused when one of them changed"`
}

// Finding is something in a message that a person should look at.
type Finding struct {
	Check  string `json:"check" example:"personal_data" doc:"The name of the check, as docs/mail.md lists them"`
	Detail string `json:"detail" example:"This message has a card number" doc:"The same in words"`
}

// NoSubject is the check of a finding that makes no message wait: it says
// that a new message which waits has no subject.
const NoSubject = "no_subject"

// Checks answers the names of what made a message wait.
func (r *Review) Checks() []string {
	var names []string
	for _, f := range r.Findings {
		if f.Check != NoSubject && !slices.Contains(names, f.Check) {
			names = append(names, f.Check)
		}
	}
	return names
}

// Addressed is what the instance counts about a message it was asked to
// send. Gist stands for its words, Alone says that no person decides about
// it, and First are the recipients it had no mail with before.
type Addressed struct {
	Actor string
	Gist  string
	Alone bool
	First []string
}

// CountAddressed counts a message against the limits on how fast mail
// leaves, one row for each address it goes to.
func CountAddressed(ctx context.Context, q Q, m Message, a Addressed) error {
	_, err := exec(ctx, q, `INSERT OR IGNORE INTO addressed (message_id, address, inbox, thread_id, actor, gist, alone, first, at)
		SELECT ?1, value, ?2, ?3, ?4, ?5, ?6, value IN (SELECT value FROM json_each(?7)), ?8 FROM json_each(?9)`,
		m.ID, m.From, m.ThreadID, a.Actor, a.Gist, a.Alone, toJSON(a.First), ms(m.CreatedAt), toJSON(m.Recipients()))
	return err
}

// Pace is how much mail left without a person lately.
type Pace struct {
	Recipients int
	Thread     int
	First      int
	Address    string
	ToAddress  int
	Same       int
}

// PaceOf counts what stands beside a new message: Recipients is how many
// addresses the inbox asked to write to in a day, and the others count only
// what went out without a person: messages of its thread in an hour, First
// the addresses the instance had no mail with before in a day, ToAddress
// the messages in a day to the Address among its recipients that got most,
// and Same how many addresses beside its own that the instance had no mail
// with before got the same words in a day.
func PaceOf(ctx context.Context, q Q, m Message, gist string, hour, day time.Time) (p Pace, err error) {
	if p.Recipients, err = one(ctx, q, value[int], "SELECT count(*) FROM addressed WHERE inbox = ? AND at >= ?", m.From, ms(day)); err != nil {
		return p, err
	}
	if p.Thread, err = one(ctx, q, value[int], "SELECT count(DISTINCT message_id) FROM addressed WHERE thread_id = ? AND at >= ? AND alone = 1", m.ThreadID, ms(hour)); err != nil {
		return p, err
	}
	if p.First, err = one(ctx, q, value[int], "SELECT count(DISTINCT address) FROM addressed WHERE first = 1 AND alone = 1 AND at >= ?", ms(day)); err != nil {
		return p, err
	}
	if gist != "" {
		if p.Same, err = one(ctx, q, value[int], "SELECT count(DISTINCT address) FROM addressed WHERE gist = ? AND gist <> '' AND at >= ? AND alone = 1 AND first = 1 AND address NOT IN (SELECT value FROM json_each(?))", gist, ms(day), toJSON(m.Recipients())); err != nil {
			return p, err
		}
	}
	_, err = all(ctx, q, func(s scanner) (_ struct{}, err error) {
		var address string
		var n int
		if err = s.Scan(&address, &n); n > p.ToAddress {
			p.Address, p.ToAddress = address, n
		}
		return struct{}{}, err
	}, "SELECT r.value, (SELECT count(*) FROM addressed WHERE address = r.value AND at >= ? AND alone = 1) FROM json_each(?) r", ms(day), toJSON(m.Recipients()))
	return p, err
}

// Acquainted answers which of the addresses had mail with an inbox: one
// that wrote to it and was verified, or that it sent a message to.
func Acquainted(ctx context.Context, q Q, inbox Inbox, addresses []string) ([]string, error) {
	return all(ctx, q, value[string], `SELECT a.value FROM json_each(?) a WHERE EXISTS
		(SELECT 1 FROM messages m WHERE m.inbox_id = ? AND m.from_address = a.value AND m.direction = 'inbound' AND m.status = 'received' AND m.detail ->> '$.authentication.result' = 'pass')
		OR EXISTS (SELECT 1 FROM addressed d JOIN messages m ON m.id = d.message_id WHERE d.address = a.value AND d.inbox = ? AND m.status = 'sent')`, toJSON(addresses), inbox.ID, inbox.Address)
}

// Strangers answers which of the addresses no inbox of the instance had
// mail with.
func Strangers(ctx context.Context, q Q, addresses []string) ([]string, error) {
	return all(ctx, q, value[string], `SELECT a.value FROM json_each(?) a WHERE NOT EXISTS
		(SELECT 1 FROM messages m WHERE m.from_address = a.value AND m.direction = 'inbound' AND m.status = 'received' AND m.detail ->> '$.authentication.result' = 'pass')
		AND NOT EXISTS (SELECT 1 FROM addressed d JOIN messages m ON m.id = d.message_id WHERE d.address = a.value AND m.status = 'sent')`, toJSON(addresses))
}

// spoken is how many messages of a conversation Conversation looks at.
const spoken = 200

// Conversation answers the links and the addresses of people in the last
// messages of a conversation, of those that agents may read and those that
// left.
func Conversation(ctx context.Context, q Q, thread string) (links, people []string, err error) {
	list, err := all(ctx, q, func(s scanner) (m Message, err error) {
		err = s.Scan(&m.From, asJSON[Detail]{&m.Detail})
		return m, err
	}, "SELECT from_address, detail FROM messages WHERE thread_id = ? AND status IN ('received', 'queued', 'sending', 'sent', 'bounced') ORDER BY seq DESC LIMIT ?", thread, spoken)
	for _, m := range list {
		for _, l := range m.Links {
			links = append(links, l.URL)
		}
		if m.Review != nil {
			for _, l := range m.Review.Links {
				links = append(links, l.URL)
			}
		}
		people = append(append(people, m.From), m.Recipients()...)
	}
	return links, people, err
}

// Labelled answers who got a message with a label in the last ones of a
// conversation.
func Labelled(ctx context.Context, q Q, thread string) ([]string, error) {
	list, err := all(ctx, q, func(s scanner) (d Detail, err error) { err = s.Scan(asJSON[Detail]{&d}); return d, err },
		"SELECT detail FROM messages WHERE thread_id = ? AND status = 'sent' AND detail ->> '$.label' <> '' ORDER BY seq DESC LIMIT ?", thread, spoken)
	var got []string
	for _, d := range list {
		m := Message{Detail: d}
		got = append(got, slices.DeleteFunc(m.Recipients(), func(r string) bool {
			return slices.ContainsFunc(d.Refused, func(said string) bool { return strings.HasPrefix(said, r+":") })
		})...)
	}
	return got, err
}

// KeepFiles stores which files a received message brought, by the SHA-256
// of each.
func KeepFiles(ctx context.Context, q Q, m Message, digests []string) error {
	if len(digests) == 0 {
		return nil
	}
	_, err := exec(ctx, q, "INSERT OR IGNORE INTO received_files (inbox_id, digest, message_id) SELECT ?, value, ? FROM json_each(?)", m.InboxID, m.ID, toJSON(digests))
	return err
}

// ReceivedFile answers the first message that brought an inbox a file.
func ReceivedFile(ctx context.Context, q Q, inboxID, digest string) (Origin, error) {
	return one(ctx, q, func(s scanner) (o Origin, err error) { err = s.Scan(&o.ID, &o.ThreadID); return o, err },
		"SELECT m.id, m.thread_id FROM received_files f JOIN messages m ON m.id = f.message_id WHERE f.inbox_id = ? AND f.digest = ? ORDER BY m.seq LIMIT 1", inboxID, digest)
}

// Expose stores that an actor read some messages now.
func Expose(ctx context.Context, q Q, actor string, list []Reading, now time.Time) error {
	for _, r := range list {
		if _, err := exec(ctx, q, "INSERT OR REPLACE INTO exposures (actor, message_id, thread_id, from_address, at) VALUES (?, ?, ?, ?, ?)", actor, r.ID, r.ThreadID, r.From, ms(now)); err != nil {
			return err
		}
	}
	return nil
}

// Exposed answers what an actor read since t, of the messages Expose was
// told of, the last one first.
func Exposed(ctx context.Context, q Q, actor string, t time.Time, limit int) ([]Reading, error) {
	return all(ctx, q, func(s scanner) (r Reading, err error) { err = s.Scan(&r.ID, &r.ThreadID, &r.From); return r, err },
		"SELECT message_id, thread_id, from_address FROM exposures WHERE actor = ? AND at >= ? ORDER BY at DESC LIMIT ?", actor, ms(t), limit)
}

// WaitingOf counts the messages of an actor that wait for a person.
func WaitingOf(ctx context.Context, q Q, actor string) (int, error) {
	return one(ctx, q, value[int], "SELECT count(*) FROM messages WHERE status = 'waiting_approval' AND detail ->> '$.writer' = ?", actor)
}

// Overdue answers up to n messages that wait for a person since before t.
func Overdue(ctx context.Context, q Q, t time.Time, n int) ([]Message, error) {
	return all(ctx, q, scanMessage, "SELECT "+listedColumns+messageFrom+"WHERE m.status = 'waiting_approval' AND m.created_at < ? ORDER BY m.seq LIMIT ?", ms(t), n)
}
