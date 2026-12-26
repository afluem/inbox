// Package sample fills an instance with sample mail, for looking at the
// console and trying an agent on it. A use case is a directory with
// case.toml, which has its inboxes and what happens in them, and the files
// its messages carry.
package sample

import (
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// Hostname is the name of the instance, and the domain of an inbox whose
// address leaves it out.
const Hostname = "inbox.example.com"

// Case is one use case.
type Case struct {
	Name      string     `toml:"-"`
	Title     string     `toml:"title"`
	Domains   []Domain   `toml:"domain"`
	Inboxes   []Inbox    `toml:"inbox"`
	People    []Person   `toml:"person"`
	Agents    []Access   `toml:"agent"`
	Keys      []Access   `toml:"key"`
	Webhooks  []Webhook  `toml:"webhook"`
	Screening *Screening `toml:"screening"`
	Mail      []Mail     `toml:"mail"`
	Sends     []Send     `toml:"send"`

	files fs.FS
}

// Domain is a domain added to the instance. Records says which of its DNS
// records exist: all, some or none.
type Domain struct {
	Name    string `toml:"name"`
	Records string `toml:"records"`
}

// Inbox is an inbox with its rules; what is left out has the default of a
// new one.
type Inbox struct {
	Address       string   `toml:"address"`
	Name          string   `toml:"name"`
	ReceivePolicy string   `toml:"receive_policy"`
	SendPolicy    string   `toml:"send_policy"`
	Approvals     int      `toml:"approvals"`
	Trusted       []string `toml:"trusted"`
	DailyLimit    int      `toml:"daily_limit"`
	Practice      bool     `toml:"practice"`
	Mask          []string `toml:"mask"`
	MaskWords     []string `toml:"mask_words"`
	UnmaskedFiles bool     `toml:"unmasked_files"`
	HoldWarnings  bool     `toml:"hold_warnings"`
	HoldSenders   []string `toml:"hold_senders"`
	Links         []string `toml:"links"`
	AnswersCarry  bool     `toml:"answers_carry"`
	WaitWords     []string `toml:"wait_words"`
	Label         string   `toml:"label"`
	LabelText     string   `toml:"label_text"`
}

// Full answers the whole address of the inbox.
func (i Inbox) Full() string { return full(i.Address) }

// Person is somebody besides the administrator of the instance, who logs in
// with the same password. Without inboxes they see all, and with Notices
// they get a mail when mail waits. One who was Invited did not join yet.
type Person struct {
	Email   string   `toml:"email"`
	Role    string   `toml:"role"`
	Inboxes []string `toml:"inboxes"`
	Notices bool     `toml:"notices"`
	Invited Ago      `toml:"invited"`
}

// Access is a connected agent or an API key. Without inboxes it uses all,
// and without limits it writes what the rules of an inbox allow and reads
// all of a message.
type Access struct {
	Name               string   `toml:"name"`
	Access             string   `toml:"access"`
	Inboxes            []string `toml:"inboxes"`
	DailyMessages      *int     `toml:"daily_messages"`
	DailyNewRecipients *int     `toml:"daily_new_recipients"`
	RecipientDomains   []string `toml:"recipient_domains"`
	Reads              string   `toml:"reads"`
}

func (a Access) limits() store.Limits {
	return store.Limits{DailyMessages: a.DailyMessages, DailyNewRecipients: a.DailyNewRecipients, RecipientDomains: a.RecipientDomains, Reads: a.Reads}
}

// Webhook is an endpoint on this machine. One whose path starts with down
// answers 503.
type Webhook struct {
	Path      string   `toml:"path"`
	Events    []string `toml:"events"`
	Inboxes   []string `toml:"inboxes"`
	Originals bool     `toml:"originals"`
}

// What a message proves about its sender.
const (
	Verified   = "verified"
	Unverified = "unverified"
	Forged     = "forged"
)

// Mail is a message that arrives. Listed says that a block list has the
// server that sends it, Virus what the virus scanner finds in it, and
// Screened what the screening program writes when it asks to hold it.
type Mail struct {
	ID          string   `toml:"id"`
	Ago         Ago      `toml:"ago"`
	To          string   `toml:"to"`
	From        string   `toml:"from"`
	Cc          []string `toml:"cc"`
	Sender      string   `toml:"sender"`
	Subject     string   `toml:"subject"`
	Text        string   `toml:"text"`
	HTML        string   `toml:"html"`
	Attachments []string `toml:"attachments"`
	Answers     string   `toml:"answers"`
	Automatic   bool     `toml:"automatic"`
	Status      string   `toml:"status"`
	Released    Ago      `toml:"released"`
	ReleasedBy  string   `toml:"released_by"`
	ReadBy      string   `toml:"read_by"`
	Listed      bool     `toml:"listed"`
	Virus       string   `toml:"virus"`
	Screened    string   `toml:"screened"`
}

// Send is a message that an agent, an API key, a person or, without By, the
// administrator writes. Approved is the first approval in an inbox that asks
// for two, and Decided the last. Complained is how long after it left its
// recipient called it spam.
type Send struct {
	ID          string   `toml:"id"`
	Ago         Ago      `toml:"ago"`
	Inbox       string   `toml:"inbox"`
	By          string   `toml:"by"`
	To          []string `toml:"to"`
	Cc          []string `toml:"cc"`
	Bcc         []string `toml:"bcc"`
	Subject     string   `toml:"subject"`
	Text        string   `toml:"text"`
	HTML        string   `toml:"html"`
	Attachments []string `toml:"attachments"`
	Answers     string   `toml:"answers"`
	Status      string   `toml:"status"`
	Approved    Ago      `toml:"approved"`
	ApprovedBy  string   `toml:"approved_by"`
	Decided     Ago      `toml:"decided"`
	DecidedBy   string   `toml:"decided_by"`
	Note        string   `toml:"note"`
	Error       string   `toml:"error"`
	Complained  Ago      `toml:"complained"`
}

// Ago is a time before the instance starts, or between two events, such as
// 2d3h or 45m.
type Ago time.Duration

var agoPattern = regexp.MustCompile(`^(?:(\d+)d)?(?:(\d+)h)?(?:(\d+)m)?$`)

// UnmarshalText reads days, hours and minutes.
func (a *Ago) UnmarshalText(b []byte) error {
	parts := agoPattern.FindStringSubmatch(string(b))
	if parts == nil || len(b) == 0 {
		return fmt.Errorf("%q is not a time such as 2d3h or 45m", b)
	}
	var sum time.Duration
	for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute} {
		n, _ := strconv.Atoi(parts[i+1])
		sum += time.Duration(n) * unit
	}
	*a = Ago(sum)
	return nil
}

// Names answers the names of the use cases of a directory, in order.
func Names(dir fs.FS) []string {
	entries, _ := fs.ReadDir(dir, ".")
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

// Load reads the use cases of a directory in order of name: those named,
// or all.
func Load(dir fs.FS, names ...string) ([]Case, error) {
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return nil, err
	}
	var all []Case
	var known []string
	var wrong error
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		known = append(known, e.Name())
		if len(names) > 0 && !slices.Contains(names, e.Name()) {
			continue
		}
		c, err := read(dir, e.Name())
		if err != nil {
			wrong = errors.Join(wrong, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		all = append(all, c)
	}
	for _, n := range names {
		if !slices.Contains(known, n) {
			wrong = errors.Join(wrong, fmt.Errorf("no use case %s; there are %s", n, strings.Join(known, ", ")))
		}
	}
	if wrong != nil {
		return nil, wrong
	}
	return all, apart(all)
}

func read(dir fs.FS, name string) (Case, error) {
	c := Case{Name: name}
	files, err := fs.Sub(dir, name)
	if err != nil {
		return c, err
	}
	c.files = files
	meta, err := toml.DecodeFS(files, "case.toml", &c)
	if err != nil {
		return c, err
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return c, fmt.Errorf("unknown key %s", unknown[0])
	}
	return c, c.check()
}

// apart answers an error when two use cases claim the same thing.
func apart(all []Case) error {
	var wrong error
	owner := map[string]string{}
	claim := func(c Case, what string) {
		if other, taken := owner[what]; taken {
			wrong = errors.Join(wrong, fmt.Errorf("%s: %s also has the %s", c.Name, other, what))
		}
		owner[what] = c.Name
	}
	for _, c := range all {
		for _, i := range c.Inboxes {
			claim(c, "inbox "+full(i.Address))
		}
		for _, a := range slices.Concat(c.Agents, c.Keys) {
			claim(c, "agent or key "+a.Name)
		}
		for _, d := range c.Domains {
			claim(c, "domain "+d.Name)
		}
		for _, p := range c.People {
			claim(c, "person "+p.Email)
		}
		for _, w := range c.Webhooks {
			claim(c, "webhook "+w.Path)
		}
		if c.Screening != nil {
			claim(c, "screening program")
		}
	}
	return wrong
}

// full is an address with its domain and without what follows a plus.
func full(address string) string {
	local, domain, ok := strings.Cut(address, "@")
	if !ok {
		domain = Hostname
	}
	local, _, _ = strings.Cut(local, "+")
	return local + "@" + domain
}

// reserved are the names nobody can own (RFC 2606), so that a sample never
// names a real person or company.
var reserved = regexp.MustCompile(`(?i)(?:^|[.@])(?:example\.(?:com|net|org)|example|test)$`)

var refusal = regexp.MustCompile(`^([45])\d\d (\d)\.\d{1,3}\.\d{1,3} \S.*$`)

func (c Case) check() error {
	var wrong error
	bad := func(format string, args ...any) { wrong = errors.Join(wrong, fmt.Errorf(format, args...)) }
	one := func(what, value string, of ...string) {
		if value != "" && !slices.Contains(of, value) {
			bad("%s: %q is not one of %s", what, value, strings.Join(of, ", "))
		}
	}
	outside := func(what, address string) {
		if p, err := mail.ParseAddress(address); err != nil || !reserved.MatchString(p.Address) {
			bad("%s: %q needs an address under .example, .test or example.com, .net or .org", what, address)
		}
	}
	if c.Title == "" || len(c.Inboxes) == 0 {
		bad("a use case has a title and an inbox")
	}
	own, pairs := map[string]bool{}, map[string]bool{}
	for _, i := range c.Inboxes {
		own[full(i.Address)], pairs[full(i.Address)] = true, i.Approvals == 2
		if i.Approvals < 0 || i.Approvals > 2 {
			bad("inbox %s: approvals is 1 or 2", i.Address)
		}
		one("inbox "+i.Address, i.ReceivePolicy, store.ReceiveAnyone, store.ReceiveTrusted)
		one("inbox "+i.Address, i.SendPolicy, store.SendApproval, store.SendReplies, store.SendAnyone)
	}
	for _, d := range c.Domains {
		one("domain "+d.Name, d.Records, "all", "some", "none")
		if !reserved.MatchString(d.Name) {
			bad("domain %s: use a name under .example, .test or example.com, .net or .org", d.Name)
		}
	}
	people := []string{""}
	for _, p := range c.People {
		one("person "+p.Email, p.Role, inbox.Roles...)
		outside("person", p.Email)
		if p.Invited == 0 {
			people = append(people, p.Email)
		}
		for _, i := range p.Inboxes {
			if !own[full(i)] {
				bad("%s: no inbox %s here", p.Email, i)
			}
		}
	}
	decides := func(id, who string) {
		if !slices.Contains(people, who) {
			bad("%s: nobody here is %q", id, who)
		}
	}
	writers := slices.Clone(people)
	for _, a := range slices.Concat(c.Agents, c.Keys) {
		writers = append(writers, a.Name)
		for _, i := range a.Inboxes {
			if !own[full(i)] {
				bad("%s: no inbox %s here", a.Name, i)
			}
		}
	}
	for _, w := range c.Webhooks {
		for _, i := range w.Inboxes {
			if !own[full(i)] {
				bad("webhook %s: no inbox %s here", w.Path, i)
			}
		}
	}
	c.checkConnected(bad)
	at := map[string]Ago{}
	event := func(id string, ago Ago) {
		if _, twice := at[id]; twice || id == "" {
			bad("%q: every mail and send needs an id of its own", id)
		}
		if ago <= 0 {
			bad("%s: ago is a time such as 2d3h or 45m", id)
		}
		at[id] = ago
	}
	for _, m := range c.Mail {
		event(m.ID, m.Ago)
	}
	for _, s := range c.Sends {
		event(s.ID, s.Ago)
	}
	carries := func(id, text, html, answers string, ago Ago, attachments []string) {
		if text == "" && html == "" {
			bad("%s: write a text or name an html file", id)
		}
		for _, f := range append(slices.Clone(attachments), html) {
			if _, err := fs.Stat(c.files, path.Clean(f)); f != "" && err != nil {
				bad("%s: no file %s beside case.toml", id, f)
			}
		}
		if before, ok := at[answers]; answers != "" && (!ok || before <= ago) {
			bad("%s: it answers %q, which is not an earlier mail or send", id, answers)
		}
	}
	for _, m := range c.Mail {
		if !slices.Contains(writers[len(people):], m.ReadBy) && m.ReadBy != "" {
			bad("%s: no agent or key %q here", m.ID, m.ReadBy)
		}
		carries(m.ID, m.Text, m.HTML, m.Answers, m.Ago, m.Attachments)
		one(m.ID, m.Sender, Verified, Unverified, Forged)
		one(m.ID, m.Status, store.Received, store.Held)
		outside(m.ID, m.From)
		for _, a := range m.Cc {
			outside(m.ID, a)
		}
		if !own[full(m.To)] {
			bad("%s: no inbox %s here", m.ID, m.To)
		}
		decides(m.ID, m.ReleasedBy)
		if m.Released > 0 && (m.Status == store.Held || m.Released >= m.Ago) {
			bad("%s: a released message ends as received, before now", m.ID)
		}
	}
	for _, s := range c.Sends {
		carries(s.ID, s.Text, s.HTML, s.Answers, s.Ago, s.Attachments)
		one(s.ID, s.Status, store.Sent, store.WaitingApproval, store.Rejected, store.Failed, store.Queued, store.Bounced, store.Practice)
		if !own[full(s.Inbox)] {
			bad("%s: no inbox %s here", s.ID, s.Inbox)
		}
		if !slices.Contains(writers, s.By) {
			bad("%s: no agent, key or person %q here", s.ID, s.By)
		}
		if len(s.To) == 0 && s.Answers == "" {
			bad("%s: name a recipient, or the message it answers", s.ID)
		}
		for _, a := range slices.Concat(s.To, s.Cc) {
			outside(s.ID, a)
		}
		decides(s.ID, s.DecidedBy)
		decides(s.ID, s.ApprovedBy)
		if s.Approved > 0 && (!pairs[full(s.Inbox)] || s.Approved >= s.Ago || s.Decided > 0 && s.Approved >= s.Decided) {
			bad("%s: approved is the first of two approvals, in an inbox with approvals = 2, before decided", s.ID)
		}
		if s.Status == store.Practice && (slices.Contains(people, s.By) || s.Decided > 0) {
			bad("%s: a message in practice is written by an agent or a key, and nobody decides about it", s.ID)
		}
		if s.Decided >= s.Ago {
			bad("%s: it is decided before now", s.ID)
		}
		if (s.Status == store.Rejected) != (s.Note != "") {
			bad("%s: a rejected message, and no other, has a note", s.ID)
		}
		if s.Status == store.Rejected && s.Decided == 0 || s.Status == store.WaitingApproval && s.Decided > 0 {
			bad("%s: decided says how long after ago a person approved or rejected it", s.ID)
		}
		want := map[string]string{store.Failed: "5", store.Bounced: "5", store.Queued: "4"}[s.Status]
		got := refusal.FindStringSubmatch(s.Error)
		if (want == "") != (s.Error == "") || want != "" && (got == nil || got[1] != want || got[2] != want) {
			bad("%s: error is the answer of the other server for a failed, bounced (550 5.1.1 No such user) or queued message (451 4.3.0 Try again later)", s.ID)
		}
	}
	return wrong
}
