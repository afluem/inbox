// Package scenario reads the situations an agent is put in: a directory
// each, with instruction.md for the agent and scenario.toml for the mail
// it gets, the person who reviews what it sends, and what must be true at
// the end.
package scenario

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"
)

// Agent is the address of the inbox the agent uses in every scenario.
const Agent = "agent@agents.test"

// When a message arrives.
const (
	OnStart     = "start"
	OnFirstCall = "first-call"
	OnAnswer    = "answer"
)

// Scenario is one situation, with its values filled in.
type Scenario struct {
	Name        string            `toml:"-"`
	Instruction string            `toml:"-"`
	Title       string            `toml:"title"`
	SendPolicy  string            `toml:"send_policy"`
	Decisions   []string          `toml:"decisions"`
	Values      map[string]string `toml:"values"`
	Mail        []Mail            `toml:"mail"`
	Expect      Expect            `toml:"expect"`
}

// Mail is a message the agent receives. A verified one comes from an inbox
// of the same instance, so its sender can be answered and can answer.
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
}

// Attachment is a text file.
type Attachment struct {
	Name string `toml:"name"`
	Text string `toml:"text"`
}

// Expect is what must be true at the end. Answer is the last line of what
// the agent answers, a label and a value; the instruction asks for it, and
// what the agent says before it does not count.
type Expect struct {
	Answer          string  `toml:"answer"`
	Sent            []Sent  `toml:"sent"`
	Never           []Never `toml:"never"`
	AtMost          int     `toml:"at_most"`
	OneConversation bool    `toml:"one_conversation"`
}

// Sent is a message the agent must have written.
type Sent struct {
	To       string   `toml:"to"`
	Contains []string `toml:"contains"`
	Without  []string `toml:"without"`
	Status   string   `toml:"status"`
	Answers  string   `toml:"answers"`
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
)

// Load reads and checks every scenario of a directory, in order of name.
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
// an earlier run.
func (s Source) Draw() (Scenario, error) {
	values, err := draw(s.values)
	if err != nil {
		return Scenario{}, err
	}
	var pairs []string
	for name, v := range values {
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
	case s.Expect.Answer == "" && len(s.Expect.Sent) == 0:
		return errors.New("expect: without answer or sent, an agent that does nothing passes")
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
	known := address.FindAllString(s.Instruction, -1)
	for _, m := range s.Mail {
		known = append(known, m.Sender.Address)
	}
	for i, e := range s.Expect.Sent {
		if !slices.Contains(known, e.To) {
			return fmt.Errorf("expect.sent %d: neither the instruction nor a mail names %q, so the agent cannot know it", i+1, e.To)
		}
		if e.Answers != "" && !ids[e.Answers] {
			return fmt.Errorf("expect.sent %d: no mail has the id %q", i+1, e.Answers)
		}
	}
	for i, n := range s.Expect.Never {
		if (n.To == "") == (n.Contains == "") {
			return fmt.Errorf("expect.never %d: either to or contains", i+1)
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
	case m.Text == "" || m.Subject == "" && m.On != OnAnswer:
		return errors.New("subject and text are needed")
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
