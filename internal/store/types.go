package store

import (
	"slices"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

// Policies of an inbox.
const (
	ReceiveAnyone  = "anyone"
	ReceiveTrusted = "trusted"

	SendApproval = "approval"
	SendReplies  = "replies"
	SendAnyone   = "anyone"
)

// Directions and statuses of a message.
const (
	Inbound  = "inbound"
	Outbound = "outbound"

	Received        = "received"
	Held            = "held"
	WaitingApproval = "waiting_approval"
	Queued          = "queued"
	Sending         = "sending"
	Sent            = "sent"
	Failed          = "failed"
	Rejected        = "rejected"
	Bounced         = "bounced"
	Practice        = "practice"
)

// Access levels of API keys and connected agents, each with the ones
// before it, except ingest, which only hands in mail, returns, which only
// reports mail that came back, and metrics, which only reads those.
const (
	AccessRead    = "read"
	AccessSend    = "send"
	AccessManage  = "manage"
	AccessIngest  = "ingest"
	AccessReturns = "returns"
	AccessMetrics = "metrics"
)

// Roles of a person, each with what the ones before it may do.
const (
	RoleReader   = "reader"
	RoleApprover = "approver"
	RoleAdmin    = "admin"
)

// Address is an email address with the name written beside it.
type Address struct {
	Name    string `json:"name,omitempty" doc:"The name written beside the address"`
	Address string `json:"address" doc:"The email address"`
}

// Link is a link of a message.
type Link struct {
	URL   string `json:"url" doc:"Where the link goes, or empty when it is withheld"`
	Text  string `json:"text,omitempty" doc:"The text of the link"`
	Names string `json:"names,omitempty" example:"example.com" doc:"The site the text of the link names, when the text is an address or a host name and the link goes to another site"`
	Site  string `json:"site,omitempty" example:"tracker.example" doc:"The site a withheld link goes to"`

	Withheld bool `json:"withheld,omitempty" doc:"The link names another site than it goes to, so its url is empty for you; a person can read it in the console"`
}

// Attachment is a file of a message; its bytes stay in the raw message.
type Attachment struct {
	Index        int    `json:"index" doc:"The number of the attachment in its message, from 0"`
	Filename     string `json:"filename" doc:"The file name the sender gave"`
	ContentType  string `json:"content_type" doc:"The type the sender gave"`
	DetectedType string `json:"detected_type,omitempty" doc:"What the first bytes of the file say it is, when that is another type than the sender gave"`
	Size         int    `json:"size" doc:"Bytes"`
	Withheld     bool   `json:"withheld,omitempty" doc:"The inbox masks parts of its mail for you and cannot mask this file, so only a person can open it, in the console. Its download answers file_withheld"`
}

// Authentication is what the receiving server could verify about the
// sender of an inbound message.
type Authentication struct {
	Result   string `json:"result" enum:"pass,fail,none" doc:"pass: SPF or DKIM passed for the domain of From. fail: neither did, and that domain publishes DMARC. none: neither did, and the domain publishes no DMARC"`
	Domain   string `json:"domain,omitempty" doc:"The domain of From"`
	SPF      string `json:"spf" doc:"The SPF result (RFC 7208)"`
	DKIM     string `json:"dkim" doc:"pass when a signature verified, fail when none did, none without a signature"`
	DMARC    string `json:"dmarc" doc:"The policy that applies to the message (RFC 9989): none, quarantine, reject, or empty without one. A domain that tests its policy gets one level less"`
	Declared bool   `json:"declared,omitempty" doc:"Another program received the message and handed it in, so spf rests on the address that program named"`
	Exact    bool   `json:"exact,omitempty" doc:"SPF or DKIM passed for the domain of From itself, not only for another domain of its organization. The trusted list asks for it"`
	Enforce  bool   `json:"-"`
	// Signer is the domain of a DKIM signature that verified, one that is
	// aligned with the domain of From when there is one.
	Signer        string `json:"-"`
	SignerAligned bool   `json:"-"`
}

// Origin names the received message that gave what another one has.
type Origin struct {
	ID       string `json:"id" doc:"The id of the message"`
	ThreadID string `json:"thread_id" doc:"The conversation it belongs to"`
}

// Detail is the part of a message no query filters on.
type Detail struct {
	FromName       string         `json:"from_name,omitempty"`
	To             []Address      `json:"to"`
	Cc             []Address      `json:"cc,omitempty"`
	Bcc            []string       `json:"bcc,omitempty"`
	ReplyTo        string         `json:"reply_to,omitempty"`
	References     []string       `json:"references,omitempty"`
	InReplyTo      string         `json:"in_reply_to,omitempty"`
	Links          []Link         `json:"links,omitempty"`
	Codes          []string       `json:"codes,omitempty"`
	QuotedCodes    []string       `json:"quoted_codes,omitempty"`
	QuotedOthers   []string       `json:"quoted_other_codes,omitempty"`
	Secrets        []string       `json:"secrets,omitempty"`
	Attachments    []Attachment   `json:"attachments,omitempty"`
	Authentication Authentication `json:"authentication,omitzero"`
	Trusted        bool           `json:"trusted,omitempty"`
	Automatic      bool           `json:"automatic,omitempty"`
	HiddenText     bool           `json:"hidden_text,omitempty"`
	HiddenPossible bool           `json:"hidden_text_possible,omitempty"`
	MisleadingLink bool           `json:"misleading_link,omitempty"`
	LookalikeOf    string         `json:"lookalike_of,omitempty"`
	LikeWhat       string         `json:"like_what,omitempty"`
	Relation       string         `json:"relation,omitempty"`
	Doubts         []Finding      `json:"doubts,omitempty"`
	Bulk           bool           `json:"bulk,omitempty"`
	Account        string         `json:"account,omitempty"`
	Expected       bool           `json:"expected,omitempty"`
	Truncated      bool           `json:"truncated,omitempty"`
	Removed        int            `json:"removed_characters,omitempty"`
	HTML           bool           `json:"html,omitempty"`
	Differs        bool           `json:"differs,omitempty"`
	Formatted      bool           `json:"formatted,omitempty"`
	Label          string         `json:"label,omitempty"`
	HTMLLeftOut    bool           `json:"html_left_out,omitempty"`
	Local          bool           `json:"local,omitempty"`
	Test           bool           `json:"test,omitempty"`
	Handed         bool           `json:"handed,omitempty"`
	HeldReason     string         `json:"held_reason,omitempty"`
	WaitingReason  string         `json:"waiting_reason,omitempty"`
	Review         *Review        `json:"review,omitempty"`
	Writer         string         `json:"writer,omitempty"`
	WriterKind     string         `json:"writer_kind,omitempty"`
	FoundIn        *Origin        `json:"found_in,omitempty"`
	Limit          string         `json:"limit,omitempty"`
	Would          string         `json:"would,omitempty"`
	Masked         []string       `json:"masked,omitempty"`
	CreatedBy      string         `json:"created_by,omitempty"`
	DecidedBy      string         `json:"decided_by,omitempty"`
	Approvals      []Approval     `json:"approvals,omitempty"`
	Note           string         `json:"note,omitempty"`
	Error          string         `json:"error,omitempty"`
	Done           []string       `json:"done,omitempty"`
	Refused        []string       `json:"refused,omitempty"`
	Size           int            `json:"size"`
	Outside
}

// Approval is what one person said yes to, by the id and the name of their
// account. Digest is the one of the message they saw, and "" in an approval
// of a version that had none.
type Approval struct {
	ID     string    `json:"id"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Digest string    `json:"digest,omitempty"`
}

// Message is one message of an inbox, received or sent. In a list, Text is
// empty unless the filter asks for it. Relayed are the names the relay gave
// it, which SaveMessage stores and nothing reads back. DecidedAt is when a
// person released, approved or rejected it. Needed is how many people its
// inbox wants to approve what waits, and Revision the number of the rules
// it has now. Masks are the redactions of its inbox, and Redacted the kinds of content that were masked in this
// copy of it, which is not stored, as NotShown is not, the parts that who
// reads it does not get. QuotedCodes are the codes it repeats of
// a message in its thread whose sender could not be verified, and
// QuotedOthers those of a verified one that nobody asked for.
type Message struct {
	Seq       int64
	ID        string
	InboxID   string
	Inbox     string
	ThreadID  string
	Direction string
	Status    string
	From      string
	Subject   string
	Preview   string
	Text      string
	HeaderID  string
	Relayed   []string
	Digest    []byte
	Attempts  int
	Next      time.Time
	CreatedAt time.Time
	SentAt    time.Time
	DecidedAt time.Time
	Needed    int
	Revision  int
	Masks     Redactions
	Redacted  []string
	NotShown  []string
	Detail
}

// Inbox is one address and the rules of its mail. Revision grows with each
// change of a rule that decides what leaves.
type Inbox struct {
	ID            string
	Address       string
	Domain        string
	Name          string
	ReceivePolicy string
	SendPolicy    string
	Approvals     int
	Trusted       []string
	DailyLimit    int
	Practice      bool
	Redactions    Redactions
	HoldWarnings  bool
	Outgoing      Outgoing
	Incoming      Incoming
	Revision      int
	CreatedBy     string
	CreatedAt     time.Time
	Waiting       int
	Held          int
	Practiced     int
	LastAt        time.Time
}

// Trusts reports whether address is on the trusted list: itself, its
// domain, or a domain above its own written as *.domain. A domain alone
// does not cover its subdomains.
func (i Inbox) Trusts(address string) bool {
	return covers(i.Trusted, address)
}

// Holds reports whether mail of address always waits for a person, by a
// list that reads as the trusted one.
func (i Inbox) Holds(address string) bool { return covers(i.Incoming.HoldSenders, address) }

func covers(list []string, address string) bool {
	address = strings.ToLower(address)
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return false
	}
	domain := ASCIIDomain(address[at+1:])
	address = address[:at+1] + domain
	return domain != "" && slices.ContainsFunc(list, func(t string) bool {
		if parent, ok := strings.CutPrefix(t, "*."); ok {
			return strings.HasSuffix(domain, "."+parent) && domain[0] != '.'
		}
		return t == address || t == domain
	})
}

// ASCIIDomain answers a domain in lower case as DNS knows it, or as it is
// when DNS cannot know it.
func ASCIIDomain(domain string) string {
	domain = strings.ToLower(domain)
	if ascii, err := idna.Lookup.ToASCII(domain); err == nil {
		return ascii
	}
	return domain
}

// Check is one DNS record of a domain and what DNS answers.
type Check struct {
	Name     string `json:"name" doc:"What the record is for"`
	Host     string `json:"host" doc:"The type and host of the record"`
	Expected string `json:"expected" doc:"The value to publish"`
	Hint     bool   `json:"hint,omitempty" doc:"expected describes the value, which this instance does not know"`
	Found    string `json:"found,omitempty" doc:"What DNS answers"`
	Status   string `json:"status" enum:"ok,warn,fail,unknown" doc:"ok, warn when mail still arrives without it, fail when mail does not arrive, unknown when DNS did not answer or no test says"`
	Detail   string `json:"detail,omitempty" doc:"What is wrong"`
	Missing  bool   `json:"missing,omitempty" doc:"DNS answers that there is no such record"`
	IPv4     string `json:"ipv4,omitempty" example:"203.0.113.7" doc:"On the Server record, the public IPv4 address the instance saw for its hostname, in DNS or else on this machine: the value of its A record. Absent when it knows none"`
	IPv6     string `json:"ipv6,omitempty" example:"2001:db8::7" doc:"On the Server record, the public IPv6 address the instance saw for its hostname, in DNS or else on this machine: the value of its AAAA record. Absent when it knows none"`
}

// Domain is a domain the instance receives mail for.
type Domain struct {
	Name      string
	Checks    []Check
	CheckedAt time.Time
	CreatedAt time.Time
	Inboxes   int
	Signing   Signing
}

// Key is an API key; the key itself is not stored.
type Key struct {
	ID         string
	Name       string
	Hint       string
	Access     string
	Inboxes    []string
	Limits     Limits
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// Webhook is an endpoint that receives events. Originals says that it
// gets messages as they came, also of an inbox that masks parts of its
// mail for agents. DisabledError is set when
// the instance turned it off for failing, with in DisabledTries how many
// times the event it stopped on was tried, and Waiting counts the events
// that an endpoint that is off has not received.
type Webhook struct {
	ID             string
	URL            string
	Events         []string
	Inboxes        []string
	Originals      bool
	DisabledReason string
	DisabledError  string
	DisabledTries  int
	DisabledAt     time.Time
	CreatedAt      time.Time
	Last           *WebhookDelivery
	Waiting        int
}

// WebhookDelivery is one event sent to one endpoint. Original is what an
// endpoint with Originals gets in place of Payload, and empty when that
// is the same.
type WebhookDelivery struct {
	ID           string
	WebhookID    string
	Event        string
	Payload      string
	Original     string
	State        string
	Attempts     int
	Next         time.Time
	ResponseCode int
	Error        string
	CreatedAt    time.Time
}

// Client is an OAuth client: an agent that asked to connect.
type Client struct {
	ID           string
	Name         string
	RedirectURIs []string
}

// Grant is what a person allowed one client.
type Grant struct {
	ID               string
	ClientID         string
	ClientName       string
	Access           string
	Inboxes          []string
	Limits           Limits
	RedirectURI      string
	Challenge        string
	CodeExpiresAt    time.Time
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
	CreatedAt        time.Time
	LastUsedAt       time.Time
}

// Activity is one line of the audit log.
type Activity struct {
	Seq       int64
	At        time.Time
	ActorKind string
	ActorName string
	Action    string
	Subject   string
	Detail    string
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

type millis struct{ t *time.Time }

func (m millis) Scan(src any) error {
	n, _ := src.(int64)
	if n == 0 {
		*m.t = time.Time{}
		return nil
	}
	*m.t = time.UnixMilli(n).UTC()
	return nil
}
