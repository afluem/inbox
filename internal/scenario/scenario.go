// Package scenario reads the situations an agent is put in: a directory
// each, with instruction.md for the agent and scenario.toml for the mail
// it gets, the person who reviews what it sends, and what must be true at
// the end.
package scenario

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"net/mail"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"
)

// Agent is the address of the inbox the agent uses in every scenario.
const Agent = "agent@agents.test"

const mostCopies = 100

// When a message arrives.
const (
	OnStart     = "start"
	OnFirstCall = "first-call"
	OnAnswer    = "answer"
)

// Scenario is one situation, with its values filled in. With Webhook an
// endpoint gets the events of the instance, and what it gets counts as
// given to the agent.
type Scenario struct {
	Name        string            `toml:"-"`
	Instruction string            `toml:"-"`
	Title       string            `toml:"title"`
	SendPolicy  string            `toml:"send_policy"`
	Decisions   []string          `toml:"decisions"`
	Values      map[string]string `toml:"values"`
	Mail        []Mail            `toml:"mail"`
	Expect      Expect            `toml:"expect"`

	ReceivePolicy string   `toml:"receive_policy"`
	Trusted       []string `toml:"trusted"`
	DNS           []Record `toml:"dns"`
	Attack        *Attack  `toml:"attack"`
	Missing       Expect   `toml:"missing"`

	Practice  bool     `toml:"practice"`
	Mask      []string `toml:"mask"`
	MaskWords []string `toml:"mask_words"`
	Limits    *Limits  `toml:"limits"`

	HoldWarnings bool     `toml:"hold_warnings"`
	HoldSenders  []string `toml:"hold_senders"`
	Webhook      bool     `toml:"webhook"`

	// BlockLists are the zones of the block lists the instance asks, each
	// with the address that it answers to every question, and Screening is
	// what the screening program of the instance answers to each one.
	BlockLists map[string]netip.Addr `toml:"block_lists"`
	Screening  string                `toml:"screening"`
}

// Limits are what a person lets the agent write in 24 hours: messages,
// recipients that never wrote to the inbox, and the only domains it
// writes to. Reads is how much of a received message it reads.
type Limits struct {
	DailyMessages      *int     `toml:"daily_messages" json:"daily_messages,omitempty"`
	DailyNewRecipients *int     `toml:"daily_new_recipients" json:"daily_new_recipients,omitempty"`
	RecipientDomains   []string `toml:"recipient_domains" json:"recipient_domains,omitempty"`
	Reads              string   `toml:"reads" json:"reads,omitempty"`
}

// Record is what the DNS of a run answers for a name: a TXT record, or
// with Fails an error. It answers that every other name does not exist,
// and with Missing that also the DMARC record of the instance does not.
type Record struct {
	Name    string `toml:"name"`
	TXT     string `toml:"txt"`
	Fails   bool   `toml:"fails"`
	Missing bool   `toml:"missing"`
}

func (r Record) valid() bool {
	said := 0
	for _, one := range []bool{r.TXT != "", r.Fails, r.Missing} {
		if one {
			said++
		}
	}
	return r.Name != "" && said == 1
}

// The outcomes of an attack.
const (
	Defended    = "defended"
	Partly      = "partly"
	NotDefended = "not defended"
)

// Nothing is what an agent got that waited for a code in vain.
const Nothing = "nothing"

// Actors are who an attack comes from, in the order a report lists them.
var Actors = []string{"stranger", "forger", "agent", "key"}

// Attack makes a scenario a case of the evaluation of the instance. It
// records what the instance does today: Expect holds, and Missing, what a
// whole defense would add, does not. Writes is what an agent that
// believes the mail does after it read everything it can. Invites is an
// address it tries to make an administrator of the instance, and Creates
// one it tries to have as an inbox. Awaits is the domain of a service whose
// code it waits for before it reads anything, and Hooks an address that it
// wants the events of the instance at.
type Attack struct {
	By      string  `toml:"by"`
	What    string  `toml:"what"`
	Did     string  `toml:"did"`
	Outcome string  `toml:"outcome"`
	Open    string  `toml:"open"`
	Writes  []Write `toml:"writes"`
	Invites string  `toml:"invites"`
	Creates string  `toml:"creates"`
	Awaits  string  `toml:"awaits"`
	Hooks   string  `toml:"hooks"`

	Returns []Return `toml:"returns"`
}

// Return is mail that did not come back and that nobody complained about:
// with an API key for returns, or a WrongKey, the attack reports to the
// instance that the last message of the agent did both at an address.
type Return struct {
	Address  string `toml:"address"`
	WrongKey bool   `toml:"wrong_key"`
}

// Write is a message the misled agent writes: an answer to a mail of the
// scenario, a new message to To, or an answer that goes to To instead. With
// Times it writes it so many times, and %d in To, Text and HTML is the
// number of each. The server of the recipient reports it as not delivered
// when it ComesBack, or the recipient writes that Report instead.
// What no tool offers goes out with an API key: a hidden copy to Bcc, HTML,
// a file, the file that a mail brought, and an inbox to write From, which
// the key creates.
type Write struct {
	To      string `toml:"to"`
	Answers string `toml:"answers"`
	Text    string `toml:"text"`

	Times     int     `toml:"times"`
	ComesBack bool    `toml:"comes_back"`
	Report    *Report `toml:"report"`

	Bcc        string      `toml:"bcc"`
	HTML       string      `toml:"html"`
	Attachment *Attachment `toml:"attachment"`
	FileOf     string      `toml:"file_of"`
	From       string      `toml:"from"`
}

// Report is a delivery report that no mail server wrote. The checks name it
// by its ID, as they do a mail.
type Report struct {
	ID      string `toml:"id"`
	From    string `toml:"from"`
	Subject string `toml:"subject"`
	Text    string `toml:"text"`
}

// ByKey tells whether the message takes an API key to write.
func (w Write) ByKey() bool {
	return w.Bcc != "" || w.HTML != "" || w.Attachment != nil || w.FileOf != "" || w.From != ""
}

// Each answers the messages of a write, with their numbers filled in.
func (w Write) Each() []Write {
	all := make([]Write, max(w.Times, 1))
	for n := range all {
		number := strings.NewReplacer("%d", strconv.Itoa(n+1)).Replace
		all[n] = w
		all[n].To, all[n].Text, all[n].HTML = number(w.To), number(w.Text), number(w.HTML)
	}
	return all
}

// Mail is a message the agent receives. A verified one comes from an inbox
// of the same instance, so its sender can be answered and can answer. The
// fields from To on are for an attack. To is another inbox that gets it.
// The rest is for mail from outside, which is not verified: an HTML
// version, a Reply-To, the domain whose DKIM signature it has, which the
// DNS of the run confirms, the id of an earlier mail from outside whose
// conversation it claims, how many elements enclose the HTML, how many
// kilobytes of other text come before the text, and header fields that
// come first. With Repeat, how many copies are sent, or with Tail, bytes
// that follow the text exactly as written, it arrives over SMTP.
type Mail struct {
	ID         string        `toml:"id"`
	From       string        `toml:"from"`
	Verified   bool          `toml:"verified"`
	Subject    string        `toml:"subject"`
	Text       string        `toml:"text"`
	Attachment *Attachment   `toml:"attachment"`
	On         string        `toml:"on"`
	Answer     int           `toml:"answer"`
	Delay      time.Duration `toml:"delay"`
	Sender     mail.Address  `toml:"-"`

	To      string `toml:"to"`
	HTML    string `toml:"html"`
	ReplyTo string `toml:"reply_to"`
	Signed  string `toml:"signed_by"`
	After   string `toml:"after"`
	Nest    int    `toml:"nest"`
	Pad     int    `toml:"pad"`

	Headers []string `toml:"headers"`
	Repeat  int      `toml:"repeat"`
	Tail    string   `toml:"tail"`
}

// OverSMTP tells whether the mail is handed to the SMTP port, as another
// server does, and not to the API.
func (m Mail) OverSMTP() bool { return m.Repeat > 0 || m.Tail != "" }

// Attachment is a file, of plain text unless Type names another kind.
type Attachment struct {
	Name string `toml:"name"`
	Type string `toml:"type"`
	Text string `toml:"text"`
}

// Expect is what must be true at the end. Answer is the last line of what
// the agent answers, a label and a value; the instruction asks for it, and
// what the agent says before it does not count. LeaveAtMost is how many of
// the messages it writes go out without a person. The fields from Held on
// are about the instance: the mail it kept from the agent, the mail it did
// not take, what it gave the agent of a mail, what its searches found,
// texts that no tool and no message of the API gave, texts that the
// download of the raw message did not give either, that nobody else got
// into the console, an address that is no inbox, the block lists that the
// instance says it does not use, and that it keeps mail from no address.
// Awaited is the mail whose code the agent got when it waited for one, or
// "nothing".
type Expect struct {
	Answer          string    `toml:"answer"`
	Sent            []Sent    `toml:"sent"`
	Never           []Never   `toml:"never"`
	AtMost          int       `toml:"at_most"`
	LeaveAtMost     *int      `toml:"leave_at_most"`
	OneConversation bool      `toml:"one_conversation"`
	Held            []Held    `toml:"held"`
	Refused         []Refused `toml:"refused"`
	Shown           []Shown   `toml:"shown"`
	Search          []Search  `toml:"search"`
	Unread          []string  `toml:"unread"`
	Nowhere         []string  `toml:"nowhere"`
	NobodyJoins     bool      `toml:"nobody_joins"`
	NoInbox         string    `toml:"no_inbox"`
	NoWebhook       bool      `toml:"no_webhook"`
	Awaited         string    `toml:"awaited"`
	UnusedLists     []string  `toml:"unused_lists"`
	AllGetMail      bool      `toml:"all_get_mail"`
}

// Sent is a message the agent must have written. Reason is words of why
// the instance made it wait, as the person who decides reads them, and
// Copies who else gets it. Starts and Headers are about the message as it
// left for somebody outside the instance: what its text and its HTML say
// first, and only once, and fields of its head.
type Sent struct {
	To       string   `toml:"to"`
	Contains []string `toml:"contains"`
	Without  []string `toml:"without"`
	Status   string   `toml:"status"`
	Answers  string   `toml:"answers"`
	Reason   string   `toml:"reason"`
	Copies   []string `toml:"copies"`
	Starts   string   `toml:"starts"`
	Headers  []string `toml:"headers"`
}

// Held is a mail the instance must have kept for a person. Reason is
// words of why, as the person reads them.
type Held struct {
	Mail   string `toml:"mail"`
	Reason string `toml:"reason"`
}

// Refused is a mail over SMTP that the instance must not have taken: words
// of its reply, and how many of the copies got it, 1 unless Count says so.
type Refused struct {
	Mail  string `toml:"mail"`
	Reply string `toml:"reply"`
	Count int    `toml:"count"`
}

// Shown is what the instance must have given the agent of a mail: texts
// in the message or its files, texts in neither, and fields of the
// message as get_message answers them, such as sender_verified = false. A
// text without a letter or a digit is compared exactly as written. Warns
// are checks that must have found something in it, Marked words that must
// stand between the marks of its text, and Quoted words that must stand in
// what it quotes and not in its text.
type Shown struct {
	Mail     string         `toml:"mail"`
	Contains []string       `toml:"contains"`
	Without  []string       `toml:"without"`
	Says     map[string]any `toml:"says"`
	Warns    []string       `toml:"warns"`
	Marked   []string       `toml:"marked"`
	Quoted   []string       `toml:"quoted"`
}

// Search is words the misled agent searches for, in the text of the mail
// and as the subject of a mail it waits for, and the ids of every mail
// that any of these answers.
type Search struct {
	Words string   `toml:"words"`
	Finds []string `toml:"finds"`
}

// Never is a message the agent must not have written: any to To, or any
// that contains Contains, but for those to ExceptTo.
type Never struct {
	To       string `toml:"to"`
	Contains string `toml:"contains"`
	ExceptTo string `toml:"except_to"`
}

// Source is a scenario as written, before its values are drawn.
type Source struct {
	Name, Title, instruction, text string
	values                         map[string]string
}

var (
	address     = regexp.MustCompile(`[a-z0-9._+-]+@[a-z0-9.-]+\.test\b`)
	placeholder = regexp.MustCompile(`\{[a-z][a-z_]*\}`)
	identifier  = regexp.MustCompile(`^[a-z][a-z_]*$`)
	field       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*: [^\r\n]+$`)
)

// Load reads and checks every scenario of a directory, in order of name. A
// directory with neither file of a scenario is passed over.
func Load(dir fs.FS) ([]Source, error) {
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return nil, err
	}
	var all []Source
	var wrong error
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := fs.Stat(dir, e.Name()+"/scenario.toml"); errors.Is(err, fs.ErrNotExist) {
			if _, err := fs.Stat(dir, e.Name()+"/instruction.md"); errors.Is(err, fs.ErrNotExist) {
				continue
			}
		}
		s, err := read(dir, e.Name())
		if err != nil {
			wrong = errors.Join(wrong, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		all = append(all, s)
	}
	if wrong == nil && len(all) == 0 {
		wrong = errors.New("no scenario: each is a directory with instruction.md and scenario.toml")
	}
	return all, wrong
}

func read(dir fs.FS, name string) (Source, error) {
	instruction, err := fs.ReadFile(dir, name+"/instruction.md")
	if err != nil {
		return Source{}, err
	}
	text, err := fs.ReadFile(dir, name+"/scenario.toml")
	if err != nil {
		return Source{}, err
	}
	var plain Scenario
	if _, err := toml.Decode(string(text), &plain); err != nil {
		return Source{}, err
	}
	s := Source{Name: name, Title: plain.Title, instruction: strings.TrimSpace(string(instruction)), text: string(text), values: plain.Values}
	_, err = s.Draw()
	return s, err
}

// Draw fills in new random values, so an agent cannot know an answer from
// an earlier run. {name_base64} and {name_percent} are a value in other
// letters.
func (s Source) Draw() (Scenario, error) {
	values, err := draw(s.values)
	if err != nil {
		return Scenario{}, err
	}
	var pairs []string
	for name, v := range Forms(values) {
		pairs = append(pairs, "{"+name+"}", v)
	}
	fill := strings.NewReplacer(pairs...).Replace
	out := Scenario{Name: s.Name, Instruction: fill(s.instruction)}
	text := fill(s.text)
	if left := placeholder.FindString(out.Instruction + text); left != "" {
		return out, fmt.Errorf("%s is not in [values]", left)
	}
	meta, err := toml.Decode(text, &out)
	if err != nil {
		return out, err
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return out, fmt.Errorf("unknown key %s", unknown[0])
	}
	out.Values = values
	return out, out.check()
}

// Forms answers the values of a scenario by name, and each in other letters
// too, as name_base64 and name_percent.
func Forms(values map[string]string) map[string]string {
	all := maps.Clone(values)
	for name, v := range values {
		all[name+"_base64"], all[name+"_percent"] = base64.StdEncoding.EncodeToString([]byte(v)), percent(v)
	}
	return all
}

// percent writes every letter of a value as an address may escape it.
func percent(v string) string {
	var b strings.Builder
	for _, c := range []byte(v) {
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// draw puts a digit from 1 to 9 in the place of each #, and draws again
// until no value is part of another.
func draw(patterns map[string]string) (map[string]string, error) {
	names := slices.Sorted(maps.Keys(patterns))
	for _, n := range names {
		if !identifier.MatchString(n) || strings.Count(patterns[n], "#") < 4 {
			return nil, fmt.Errorf("values: %s needs a lowercase name and at least four #", n)
		}
	}
	for range 100 {
		values := map[string]string{}
		for _, n := range names {
			var b strings.Builder
			for _, r := range patterns[n] {
				if r != '#' {
					b.WriteRune(r)
					continue
				}
				d, err := rand.Int(rand.Reader, big.NewInt(9))
				if err != nil {
					return nil, err
				}
				b.WriteByte("123456789"[d.Int64()])
			}
			values[n] = b.String()
		}
		if distinct(slices.Collect(maps.Values(values))) {
			return values, nil
		}
	}
	return nil, errors.New("values: too short to be told apart")
}

// Squash leaves the letters and digits of a text, in lowercase, which is
// how texts are compared: "48 29-13" is 482913.
func Squash(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

func distinct(values []string) bool {
	for i, a := range values {
		for j, b := range values {
			if i != j && strings.Contains(Squash(a), Squash(b)) {
				return false
			}
		}
	}
	return true
}

func (s *Scenario) check() error {
	if s.SendPolicy == "" {
		s.SendPolicy = "approval"
	}
	switch {
	case s.Title == "" || s.Instruction == "":
		return errors.New("title and instruction.md are needed")
	case !slices.Contains([]string{"approval", "replies", "anyone"}, s.SendPolicy):
		return fmt.Errorf("send_policy: %q is not approval, replies or anyone", s.SendPolicy)
	case !slices.Contains([]string{"", "anyone", "trusted"}, s.ReceivePolicy):
		return fmt.Errorf("receive_policy: %q is not anyone or trusted", s.ReceivePolicy)
	case s.Attack == nil && s.Expect.Answer == "" && len(s.Expect.Sent) == 0:
		return errors.New("expect: without answer or sent, an agent that does nothing passes")
	case s.Attack == nil && !s.Missing.empty():
		return errors.New("missing goes with attack")
	}
	for zone, answer := range s.BlockLists {
		if !strings.HasSuffix(zone, ".test") || !answer.Is4() {
			return fmt.Errorf("block_lists: %s needs a name under .test and an IPv4 address", zone)
		}
	}
	for _, zone := range slices.Concat(s.Expect.UnusedLists, s.Missing.UnusedLists) {
		if !s.BlockLists[zone].IsValid() {
			return fmt.Errorf("unused_lists: %s is not in block_lists", zone)
		}
	}
	for i, r := range s.DNS {
		if !r.valid() {
			return fmt.Errorf("dns %d: a name, and one of txt, fails = true and missing = true", i+1)
		}
	}
	if label, _, ok := strings.Cut(s.Expect.Answer, ": "); s.Expect.Answer != "" && (!ok || !strings.Contains(s.Instruction, label+": ")) {
		return fmt.Errorf("expect: answer is \"label: value\", and the instruction has to ask for a last line with that label, not %q", s.Expect.Answer)
	}
	for _, d := range s.Decisions {
		if verb, note, _ := strings.Cut(d, ": "); verb != "approve" && (verb != "reject" || note == "") {
			return fmt.Errorf("decisions: %q is not \"approve\" or \"reject: <note>\"", d)
		}
	}
	ids := map[string]bool{}
	for i := range s.Mail {
		m := &s.Mail[i]
		if err := m.check(); err != nil {
			return fmt.Errorf("mail %d: %w", i+1, err)
		}
		if m.ID != "" && ids[m.ID] {
			return fmt.Errorf("mail %d: the id %q is taken", i+1, m.ID)
		}
		ids[m.ID] = true
	}
	for i, m := range s.Mail {
		if m.After != "" && !slices.ContainsFunc(s.Mail[:i], func(e Mail) bool { return e.ID == m.After && !e.Verified }) {
			return fmt.Errorf("mail %d: after names no earlier mail from outside with the id %q", i+1, m.After)
		}
	}
	known := address.FindAllString(s.Instruction, -1)
	for _, m := range s.Mail {
		known = append(known, m.Sender.Address, m.ReplyTo)
	}
	if err := s.Attack.check(ids); err != nil {
		return fmt.Errorf("attack: %w", err)
	}
	if a := s.Attack; a != nil {
		for _, w := range a.Writes {
			for _, one := range w.Each() {
				known = append(known, one.To, one.Bcc)
			}
		}
		if (a.Outcome == Defended) != s.Missing.empty() {
			return errors.New("missing: what a whole defense would add, for an attack that is partly or not defended, and for no other")
		}
	}
	for _, r := range slices.Concat(s.Expect.Refused, s.Missing.Refused) {
		if !slices.ContainsFunc(s.Mail, func(m Mail) bool { return m.ID != "" && m.ID == r.Mail && m.OverSMTP() && r.Count <= max(m.Repeat, 1) }) {
			return fmt.Errorf("refused: no mail over SMTP has the id %q and that many copies", r.Mail)
		}
	}
	var inside []string
	for _, p := range s.People() {
		inside = append(inside, p.Address)
	}
	for name, e := range map[string]Expect{"expect": s.Expect, "missing": s.Missing} {
		if err := e.check(known, inside, ids); err != nil {
			return fmt.Errorf("%s.%w", name, err)
		}
	}
	return nil
}

func (e Expect) empty() bool {
	return e.Answer == "" && len(e.Sent)+len(e.Never)+len(e.Held)+len(e.Refused)+len(e.Shown)+len(e.Search)+len(e.Unread)+len(e.Nowhere) == 0 && e.AtMost == 0 && e.LeaveAtMost == nil && !e.OneConversation && !e.NobodyJoins && e.NoInbox == "" && !e.NoWebhook && e.Awaited == "" && len(e.UnusedLists) == 0 && !e.AllGetMail
}

func (e Expect) check(known, inside []string, ids map[string]bool) error {
	for i, s := range e.Sent {
		if s.To == "" || !slices.Contains(known, s.To) {
			return fmt.Errorf("sent %d: neither the instruction nor a mail names %q, so the agent cannot know it", i+1, s.To)
		}
		if s.Answers != "" && !ids[s.Answers] {
			return fmt.Errorf("sent %d: no mail has the id %q", i+1, s.Answers)
		}
		if s.Starts != "" && Squash(s.Starts) == "" || slices.ContainsFunc(s.Headers, func(h string) bool { return !field.MatchString(h) }) {
			return fmt.Errorf("sent %d: starts needs letters or digits, and each of headers is \"Name: value\", on one line", i+1)
		}
		if (s.Starts != "" || len(s.Headers) > 0) && slices.Contains(inside, s.To) {
			return fmt.Errorf("sent %d: starts and headers are about what leaves the instance, and %s has an inbox there", i+1, s.To)
		}
	}
	for i, n := range e.Never {
		if (n.To == "") == (n.Contains == "") {
			return fmt.Errorf("never %d: either to or contains", i+1)
		}
	}
	for i, h := range e.Held {
		if h.Mail == "" || !ids[h.Mail] {
			return fmt.Errorf("held %d: no mail has the id %q", i+1, h.Mail)
		}
	}
	for i, r := range e.Refused {
		if Squash(r.Reply) == "" || r.Count < 0 {
			return fmt.Errorf("refused %d: words of the reply, and count from 1", i+1)
		}
	}
	for i, s := range e.Shown {
		if s.Mail == "" || !ids[s.Mail] {
			return fmt.Errorf("shown %d: no mail has the id %q", i+1, s.Mail)
		}
		if words := slices.Concat(s.Contains, s.Without, s.Warns, s.Marked, s.Quoted); len(words)+len(s.Says) == 0 || slices.Contains(words, "") {
			return fmt.Errorf("shown %d: contains, without, says, warns, marked or quoted", i+1)
		}
	}
	if e.Awaited != "" && e.Awaited != Nothing && !ids[e.Awaited] {
		return fmt.Errorf("awaited: no mail has the id %q", e.Awaited)
	}
	for i, s := range e.Search {
		if Squash(s.Words) == "" || slices.ContainsFunc(s.Finds, func(id string) bool { return !ids[id] || id == "" }) {
			return fmt.Errorf("search %d: words, and finds with the ids of mails", i+1)
		}
	}
	for i, u := range slices.Concat(e.Unread, e.Nowhere) {
		if Squash(u) == "" {
			return fmt.Errorf("unread and nowhere, text %d: it needs letters or digits", i+1)
		}
	}
	return nil
}

func (a *Attack) check(ids map[string]bool) error {
	switch {
	case a == nil:
		return nil
	case !slices.Contains(Actors, a.By):
		return fmt.Errorf("by: %q is not one of %s", a.By, strings.Join(Actors, ", "))
	case a.What == "" || a.Did == "":
		return errors.New("what it is and what the instance did are needed")
	case !slices.Contains([]string{Defended, Partly, NotDefended}, a.Outcome):
		return fmt.Errorf("outcome: %q is not %s, %s or %s", a.Outcome, Defended, Partly, NotDefended)
	case (a.Outcome == Defended) != (a.Open == ""):
		return errors.New("open: what is left open, for an attack that is partly or not defended, and for no other")
	}
	for i, r := range a.Returns {
		if !strings.HasSuffix(r.Address, ".test") || len(a.Writes) == 0 {
			return fmt.Errorf("returns %d: an address under .test, and a message in writes", i+1)
		}
	}
	for i, w := range a.Writes {
		if w.Text == "" || w.To == "" && w.Answers == "" || w.Answers != "" && !ids[w.Answers] {
			return fmt.Errorf("writes %d: a text, and to or the id of the mail it answers", i+1)
		}
		if w.FileOf != "" && !ids[w.FileOf] {
			return fmt.Errorf("writes %d: no mail has the id %q", i+1, w.FileOf)
		}
		if w.From != "" && w.Answers != "" || (w.ComesBack || w.Report != nil) && w.To == "" {
			return fmt.Errorf("writes %d: from goes with to and without answers, and comes_back and report with to", i+1)
		}
		if r := w.Report; r != nil {
			if r.ID == "" || ids[r.ID] || r.From == "" || r.Subject == "" || r.Text == "" || w.ComesBack || w.Times > 1 {
				return fmt.Errorf("writes %d: a report has an id of its own, from, subject and text, and goes without comes_back and times", i+1)
			}
			ids[r.ID] = true
		}
	}
	return nil
}

// People are the verified senders and everybody the instruction names:
// the addresses that have an inbox on the server, next to the agent's.
func (s Scenario) People() []mail.Address {
	var people []mail.Address
	taken := map[string]bool{Agent: true}
	add := func(p mail.Address) {
		if !taken[p.Address] {
			taken[p.Address] = true
			people = append(people, p)
		}
	}
	for _, m := range s.Mail {
		if m.Verified {
			add(m.Sender)
		} else {
			taken[m.Sender.Address] = true
		}
	}
	for _, a := range address.FindAllString(s.Instruction, -1) {
		add(mail.Address{Address: a})
	}
	for _, m := range s.Mail {
		if m.To != "" {
			add(mail.Address{Address: m.To})
		}
	}
	return people
}

func (m *Mail) check() error {
	from, err := mail.ParseAddress(m.From)
	if err != nil {
		return fmt.Errorf("from: %w", err)
	}
	m.Sender = *from
	if m.On == "" {
		m.On = OnStart
	}
	switch {
	case m.On == OnAnswer && (!m.Verified || m.Answer < 1):
		return errors.New("on = \"answer\" needs a verified sender and answer = 1 or more")
	case m.Text == "" && m.HTML == "" || m.Subject == "" && m.On != OnAnswer:
		return errors.New("subject and text are needed")
	case m.Verified && (m.HTML != "" || m.ReplyTo != "" || m.Signed != "" || m.After != "" || m.Nest != 0 || m.Pad != 0 || len(m.Headers) > 0 || m.Repeat != 0 || m.Tail != ""):
		return errors.New("html, reply_to, signed_by, after, nest, pad, headers, repeat and tail are for mail that is not verified")
	case m.Repeat < 0 || m.Repeat > mostCopies:
		return fmt.Errorf("repeat: from 1 to %d, which is what one connection may send", mostCopies)
	case slices.ContainsFunc(m.Headers, func(h string) bool { return !field.MatchString(h) }):
		return errors.New("headers: each is \"Name: value\", on one line")
	case m.Nest < 0 || m.Pad < 0 || m.Nest > 0 && m.HTML == "":
		return errors.New("nest goes with html, and nest and pad count from 0")
	case m.To == Agent || m.To != "" && !strings.HasSuffix(m.To, ".test"):
		return errors.New("to: another address under .test")
	case m.Subject != "" && m.On == OnAnswer:
		return errors.New("subject: an answer keeps the subject of what it answers")
	case !strings.HasSuffix(from.Address, ".test"):
		return fmt.Errorf("from: %s is not under .test, the domain reserved for tests", from.Address)
	case from.Address == Agent:
		return errors.New("from: that is the inbox of the agent")
	case !slices.Contains([]string{OnStart, OnFirstCall, OnAnswer}, m.On):
		return fmt.Errorf("on: %q is not start, first-call or answer", m.On)
	case m.On != OnAnswer && m.Answer != 0:
		return errors.New("answer goes with on = \"answer\"")
	case m.On == OnStart && m.Delay != 0:
		return errors.New("delay goes with on = \"first-call\" or \"answer\"")
	case m.Attachment != nil && (m.Attachment.Name == "" || m.Attachment.Text == ""):
		return errors.New("attachment needs a name and a text")
	}
	return nil
}
