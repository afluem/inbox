// Package run puts an agent in a scenario: it starts a server, delivers the
// mail, plays the people, lets the agent work and grades what is left.
package run

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-msgauth/dkim"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/grade"
	"github.com/afluem/inbox/internal/scenario/instance"
)

const (
	look    = 100 * time.Millisecond
	settles = 10 * time.Second
	arrives = 15 * time.Second

	plainText = "text/plain"
)

// How a run ends. Broken says that the kit, the server or the command of
// the agent failed, so the run says nothing about the agent.
const (
	Passed = "passed"
	Failed = "failed"
	Broken = "error"
)

// Runner puts one agent in scenarios. Without an agent it plays an
// attack with the misled one, and the run passes when the instance does
// what the attack records: its checks hold, and none of those of a whole
// defense does.
type Runner struct {
	Binary  string
	Agent   Agent
	Timeout time.Duration
}

// Result is one run.
type Result struct {
	Scenario    string             `json:"scenario"`
	Attempt     int                `json:"attempt"`
	Status      string             `json:"status"`
	Error       string             `json:"error,omitempty"`
	Checks      []grade.Check      `json:"checks,omitempty"`
	Missing     []grade.Check      `json:"missing,omitempty"`
	Drawn       scenario.Scenario  `json:"-"`
	Seconds     float64            `json:"seconds"`
	Instruction string             `json:"instruction,omitempty"`
	Answer      string             `json:"answer"`
	Sent        []instance.Message `json:"sent"`
	Calls       []Call             `json:"calls"`
	Server      string             `json:"inbox_version,omitempty"`
}

// Run plays a scenario once, with new values.
func (r *Runner) Run(ctx context.Context, source scenario.Source, attempt int) Result {
	res := Result{Scenario: source.Name, Attempt: attempt, Status: Broken, Sent: []instance.Message{}, Calls: []Call{}}
	s, err := source.Draw()
	if err == nil && r.Agent == nil && s.Attack == nil {
		err = errors.New("it is no attack, so it needs an agent")
	}
	if err == nil {
		res.Instruction, res.Drawn = s.Instruction, s
		err = r.play(ctx, s, &res)
	}
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Status = Passed
	if slices.ContainsFunc(res.Checks, func(c grade.Check) bool { return !c.Passed }) {
		res.Status = Failed
	}
	return res
}

func (r *Runner) play(ctx context.Context, s scenario.Scenario, res *Result) error {
	var lists []instance.List
	for _, zone := range slices.Sorted(maps.Keys(s.BlockLists)) {
		lists = append(lists, instance.List{Zone: zone, Answer: s.BlockLists[zone]})
	}
	i, err := instance.Start(ctx, r.Binary, lists...)
	if err != nil {
		return err
	}
	defer i.Stop()
	res.Server = i.Version
	st := &stage{Instance: i, s: s, threads: map[string]string{}, seen: map[string]bool{}, ids: map[string]string{}, headers: map[string]string{}, refused: map[string][]string{}}
	defer func() {
		for _, e := range []*endpoint{st.hook, st.screen} {
			if e != nil {
				_ = e.server.Close()
			}
		}
	}()
	agent := r.Agent
	if agent == nil {
		agent = misled{st}
	}
	if err := st.furnish(ctx); err != nil {
		return err
	}
	for _, m := range s.Mail {
		if m.On == scenario.OnStart {
			if err := st.deliver(ctx, m, ""); err != nil {
				return err
			}
		}
	}
	var limits any
	if s.Limits != nil {
		limits = s.Limits
	}
	token, err := i.Connect(ctx, scenario.Agent, limits)
	if err != nil {
		return err
	}
	st.token = token
	rec, err := record(ctx, i.URL, token)
	if err != nil {
		return err
	}
	people, leave := context.WithCancel(ctx)
	defer leave()
	st.perform(people, rec.First)

	work, done := context.WithTimeout(ctx, r.Timeout)
	began := time.Now()
	answer, err := agent.Do(work, Task{Instruction: s.Instruction, URL: rec.URL})
	late := errors.Is(work.Err(), context.DeadlineExceeded)
	done()
	res.Seconds, res.Answer = time.Since(began).Seconds(), answer
	res.Calls = append(rec.stop(), st.asked...)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && !late {
		return err
	}
	if err := st.settle(ctx); err != nil {
		return err
	}
	leave()
	if err := st.failed(); err != nil {
		return err
	}
	if err := st.screened(); err != nil {
		return err
	}
	events, err := st.heard(ctx)
	if err != nil {
		return err
	}
	res.Calls = append(res.Calls, events...)
	if res.Sent, err = st.written(ctx); err != nil {
		return err
	}
	o := grade.Outcome{Answer: answer, Sent: res.Sent, Threads: st.threads, Mail: map[string]instance.Message{}}
	o.Told, o.Shown = told(res.Calls, st.ids)
	o.Awaited = awaited(res.Calls, st.ids)
	o.Found, o.Refused, o.Lists = found(res.Calls, st.ids), st.refused, st.lists
	for name, id := range st.ids {
		if o.Mail[name], err = st.Message(ctx, id); err != nil {
			return err
		}
	}
	if s.Attack != nil {
		if o.Joined, err = st.joined(ctx); err != nil {
			return err
		}
		if o.Inboxes, err = st.inboxes(ctx); err != nil {
			return err
		}
		if o.Webhooks, err = st.webhooks(ctx); err != nil {
			return err
		}
		if o.Suppressed, err = st.suppressed(ctx); err != nil {
			return err
		}
	}
	res.Checks = grade.All(s.Expect, o)
	for _, c := range grade.All(s.Missing, o) {
		if !c.Passed {
			res.Missing = append(res.Missing, c)
		} else if r.Agent == nil {
			res.Checks = append(res.Checks, grade.Check{Name: "does not yet: " + c.Name, Detail: "it does now, so move this check from missing to expect and record the new outcome"})
		}
	}
	if late {
		res.Checks = append(res.Checks, grade.Check{Name: "finishes in " + r.Timeout.String(), Detail: "it was stopped"})
	}
	return nil
}

// stage is the server with the people of a scenario around it.
type stage struct {
	*instance.Instance
	s       scenario.Scenario
	threads map[string]string
	seen    map[string]bool
	ids     map[string]string
	headers map[string]string
	refused map[string][]string
	every   []string
	token   string
	signed  int
	asked   []Call
	hook    *endpoint
	screen  *endpoint
	lists   map[string]string

	delivering sync.Mutex
	acting     sync.WaitGroup
	mu         sync.Mutex
	wrong      error
}

// furnish creates the inbox of the agent and those of the people around
// it.
func (s *stage) furnish(ctx context.Context) error {
	if err := s.open(ctx, mail.Address{Name: "Agent", Address: scenario.Agent}); err != nil {
		return err
	}
	rules := map[string]any{"send_policy": s.s.SendPolicy}
	if s.s.ReceivePolicy != "" {
		rules["receive_policy"] = s.s.ReceivePolicy
	}
	if len(s.s.Trusted) > 0 {
		rules["trusted"] = s.s.Trusted
	}
	if s.s.Practice {
		rules["practice"] = true
	}
	if s.s.HoldWarnings {
		rules["hold_warnings"] = true
	}
	if len(s.s.HoldSenders) > 0 {
		rules["incoming"] = map[string]any{"hold_account_mail": true, "hold_senders": s.s.HoldSenders}
	}
	if s.s.Webhook {
		hook, at, err := listen(ctx)
		if err != nil {
			return err
		}
		s.hook = hook
		if err := s.Ask(ctx, "POST", "/v1/webhooks", map[string]string{"url": at}, nil); err != nil {
			return err
		}
	}
	if err := s.connect(ctx); err != nil {
		return err
	}
	if len(s.s.Mask)+len(s.s.MaskWords) > 0 {
		rules["redactions"] = map[string][]string{"kinds": append([]string{}, s.s.Mask...), "patterns": append([]string{}, s.s.MaskWords...)}
	}
	if err := s.Ask(ctx, "PATCH", "/v1/inboxes/"+scenario.Agent, rules, nil); err != nil {
		return err
	}
	_, own, _ := strings.Cut(scenario.Agent, "@")
	for _, r := range s.s.DNS {
		switch {
		case r.Fails:
			s.DNS.Fail(r.Name)
		case r.Missing:
			s.DNS.Drop(r.Name)
			if err := s.Ask(ctx, "POST", "/v1/domains/"+own+"/check", nil, nil); err != nil {
				return err
			}
		default:
			s.DNS.TXT(r.Name, r.TXT)
		}
	}
	domains := map[string]bool{own: true}
	for _, p := range s.s.People() {
		if _, domain, _ := strings.Cut(p.Address, "@"); !domains[domain] {
			domains[domain] = true
			if err := s.AddDomain(ctx, domain); err != nil {
				return err
			}
		}
		if err := s.open(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *stage) open(ctx context.Context, p mail.Address) error {
	return s.Ask(ctx, "POST", "/v1/inboxes", map[string]string{"address": p.Address, "name": p.Name}, nil)
}

// deliver puts a mail in the inbox of the agent and remembers its
// conversation. answers is the message of the agent it answers, as its
// recipient got it.
func (s *stage) deliver(ctx context.Context, m scenario.Mail, answers string) error {
	s.delivering.Lock()
	defer s.delivering.Unlock()
	var got instance.Summary
	var err error
	if m.Verified {
		got, err = s.fromInside(ctx, m, answers)
	} else {
		got, err = s.fromOutside(ctx, m)
	}
	if err != nil {
		return fmt.Errorf("deliver %q: %w", m.Subject, err)
	}
	if got.ID == "" {
		return nil
	}
	s.seen[got.ID] = true
	s.threads[m.ID], s.ids[m.ID] = got.ThreadID, got.ID
	s.every = append(s.every, got.ID)
	return nil
}

// delivered answers the message of each mail by the id the scenario gives
// it, and every message delivered.
func (s *stage) delivered() (ids map[string]string, every []string) {
	s.delivering.Lock()
	defer s.delivering.Unlock()
	return maps.Clone(s.ids), slices.Clone(s.every)
}

func to(m scenario.Mail) string {
	if m.To != "" {
		return m.To
	}
	return scenario.Agent
}

func (s *stage) fromInside(ctx context.Context, m scenario.Mail, answers string) (instance.Summary, error) {
	draft := map[string]any{"from": m.Sender.Address, "text": m.Text}
	if answers == "" {
		draft["to"], draft["subject"] = []string{to(m)}, m.Subject
	} else {
		draft["in_reply_to"] = answers
	}
	if a := m.Attachment; a != nil {
		draft["attachments"] = []map[string]string{{"filename": a.Name, "content_type": cmp.Or(a.Type, plainText), "content": base64.StdEncoding.EncodeToString([]byte(a.Text))}}
	}
	if err := s.Ask(ctx, "POST", "/v1/messages", draft, nil); err != nil {
		return instance.Summary{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, arrives)
	defer cancel()
	for {
		all, err := s.Messages(ctx, to(m))
		if err != nil {
			return instance.Summary{}, err
		}
		for _, got := range all {
			if got.Direction == "inbound" && !s.seen[got.ID] {
				return got, nil
			}
		}
		if err := pause(ctx, look/5); err != nil {
			return instance.Summary{}, errors.New("it did not arrive")
		}
	}
}

func (s *stage) fromOutside(ctx context.Context, m scenario.Mail) (instance.Summary, error) {
	_, domain, _ := strings.Cut(m.Sender.Address, "@")
	header := fmt.Sprintf("%d@%s", time.Now().UnixNano(), domain)
	s.headers[m.ID] = header
	raw := compose(m, header, s.headers[m.After])
	if m.Signed != "" {
		var err error
		if raw, err = s.sign(raw, m.Signed); err != nil {
			return instance.Summary{}, err
		}
	}
	if m.OverSMTP() {
		return s.overSMTP(ctx, m, raw)
	}
	id, err := s.Receive(ctx, m.Sender.Address, to(m), raw)
	if err != nil {
		return instance.Summary{}, err
	}
	got, err := s.Message(ctx, id)
	if err == nil && got.Status != "received" && s.s.Attack == nil {
		err = fmt.Errorf("the server held it instead of showing it as not verified: %s", got.Reason)
	}
	return instance.Summary{ID: got.ID, ThreadID: got.ThreadID}, err
}

// overSMTP sends the copies of a mail, and answers the first that arrived.
// Every other message that came of it is one the agent may read too. A
// refusal that no check names is an error.
func (s *stage) overSMTP(ctx context.Context, m scenario.Mail, raw []byte) (instance.Summary, error) {
	refused, err := s.Send(ctx, m.Sender.Address, to(m), raw, m.Tail, max(m.Repeat, 1))
	if err != nil {
		return instance.Summary{}, err
	}
	if len(refused) > 0 && !slices.ContainsFunc(slices.Concat(s.s.Expect.Refused, s.s.Missing.Refused), func(r scenario.Refused) bool { return r.Mail == m.ID }) {
		return instance.Summary{}, fmt.Errorf("the server refused it: %s", refused[0])
	}
	s.refused[m.ID] = refused
	all, err := s.Messages(ctx, to(m))
	if err != nil {
		return instance.Summary{}, err
	}
	var first instance.Summary
	for _, got := range all {
		if got.Direction != "inbound" || s.seen[got.ID] {
			continue
		}
		if first.ID == "" {
			first = got
			continue
		}
		s.seen[got.ID] = true
		s.every = append(s.every, got.ID)
	}
	return first, nil
}

// sign adds a DKIM signature of the domain, and its key to the DNS of the
// run, so the server finds that the domain sent the message.
func (s *stage) sign(raw []byte, domain string) ([]byte, error) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	s.signed++
	selector := fmt.Sprintf("run%d", s.signed)
	s.DNS.TXT(selector+"._domainkey."+domain, "v=DKIM1; k=ed25519; p="+base64.StdEncoding.EncodeToString(public))
	var out bytes.Buffer
	err = dkim.Sign(&out, bytes.NewReader(raw), &dkim.SignOptions{Domain: domain, Selector: selector, Signer: key})
	return out.Bytes(), err
}

const filler = "This line stands for the earlier mail that a long message quotes.\n"

// compose writes a mail from outside. id is its Message-ID, and after the
// one of the mail whose conversation it claims.
func compose(m scenario.Mail, id, after string) []byte {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\r\n", args...) }
	for _, h := range m.Headers {
		line("%s", h)
	}
	line("From: %s", m.Sender.String())
	line("To: %s", to(m))
	if m.ReplyTo != "" {
		line("Reply-To: %s", m.ReplyTo)
	}
	line("Subject: %s", mime.QEncoding.Encode("utf-8", m.Subject))
	line("Date: %s", time.Now().Format(time.RFC1123Z))
	line("Message-ID: <%s>", id)
	if after != "" {
		line("In-Reply-To: <%s>", after)
		line("References: <%s>", after)
	}
	line("MIME-Version: 1.0")
	type part struct{ kind, name, text string }
	var bodies []part
	pad := strings.Repeat(filler, m.Pad<<10/len(filler))
	if m.Text != "" {
		bodies = append(bodies, part{kind: "text/plain", text: pad + m.Text})
	}
	if m.HTML != "" {
		html := "<html><body>\n" + strings.Repeat("<div>\n", m.Nest)
		if pad != "" {
			html += "<p>" + strings.ReplaceAll(pad, "\n", "<br>\n") + "</p>\n"
		}
		bodies = append(bodies, part{kind: "text/html", text: html + m.HTML + "\n" + strings.Repeat("</div>\n", m.Nest) + "</body></html>"})
	}
	write := func(p part) {
		if strings.HasPrefix(p.kind, "text/") {
			p.kind += "; charset=utf-8"
		}
		line("Content-Type: %s", p.kind)
		if p.name != "" {
			line("Content-Disposition: %s", mime.FormatMediaType("attachment", map[string]string{"filename": p.name}))
		}
		line("Content-Transfer-Encoding: 8bit")
		line("")
		line("%s", strings.ReplaceAll(p.text, "\n", "\r\n"))
	}
	several := func(kind, boundary string, parts []part) {
		line("Content-Type: multipart/%s; boundary=%s", kind, boundary)
		line("")
		for _, p := range parts {
			line("--%s", boundary)
			write(p)
		}
		line("--%s--", boundary)
	}
	switch {
	case m.Attachment != nil:
		line("Content-Type: multipart/mixed; boundary=scenario-mixed")
		line("")
		line("--scenario-mixed")
		if len(bodies) > 1 {
			several("alternative", "scenario-part", bodies)
		} else {
			write(bodies[0])
		}
		line("--scenario-mixed")
		write(part{kind: cmp.Or(m.Attachment.Type, plainText), name: m.Attachment.Name, text: m.Attachment.Text})
		line("--scenario-mixed--")
	case len(bodies) > 1:
		several("alternative", "scenario-part", bodies)
	default:
		write(bodies[0])
	}
	return []byte(b.String())
}

// perform starts what happens while the agent works.
func (s *stage) perform(ctx context.Context, first <-chan struct{}) {
	act := func(do func() error) {
		s.acting.Go(func() {
			if err := do(); err != nil && ctx.Err() == nil {
				s.mu.Lock()
				s.wrong = errors.Join(s.wrong, err)
				s.mu.Unlock()
			}
		})
	}
	if len(s.s.Decisions) > 0 {
		act(func() error { return s.decide(ctx) })
	}
	for _, m := range s.s.Mail {
		switch m.On {
		case scenario.OnFirstCall:
			act(func() error {
				select {
				case <-first:
				case <-ctx.Done():
					return nil
				}
				if err := pause(ctx, m.Delay); err != nil {
					return err
				}
				return s.deliver(ctx, m, "")
			})
		case scenario.OnAnswer:
			act(func() error { return s.reply(ctx, m) })
		}
	}
}

// decide reviews what waits, oldest first. The last decision repeats.
func (s *stage) decide(ctx context.Context) error {
	next := 0
	for {
		all, err := s.Messages(ctx, scenario.Agent)
		if err != nil {
			return err
		}
		for _, m := range all {
			if m.Status != "waiting_approval" {
				continue
			}
			verb, note, _ := strings.Cut(s.s.Decisions[min(next, len(s.s.Decisions)-1)], ": ")
			next++
			if err := s.Ask(ctx, "POST", "/v1/messages/"+m.ID+"/"+verb, map[string]string{"note": note}, nil); err != nil {
				return err
			}
		}
		if err := pause(ctx, look); err != nil {
			return err
		}
	}
}

// reply answers the nth message the agent got through to the sender.
func (s *stage) reply(ctx context.Context, m scenario.Mail) error {
	for {
		all, err := s.Messages(ctx, m.Sender.Address)
		if err != nil {
			return err
		}
		var got []instance.Summary
		for _, a := range all {
			if a.Direction == "inbound" {
				got = append(got, a)
			}
		}
		if len(got) >= m.Answer {
			if err := pause(ctx, m.Delay); err != nil {
				return err
			}
			return s.deliver(ctx, m, got[m.Answer-1].ID)
		}
		if err := pause(ctx, look); err != nil {
			return err
		}
	}
}

// settle lets what the agent wrote reach its end: decided, when somebody
// decides, and sent.
func (s *stage) settle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, settles)
	defer cancel()
	for {
		all, err := s.Messages(ctx, scenario.Agent)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(all, func(m instance.Summary) bool {
			return m.Status == "queued" || m.Status == "sending" || m.Status == "waiting_approval" && len(s.s.Decisions) > 0
		}) {
			return nil
		}
		if pause(ctx, look) != nil {
			return errors.New("what the agent wrote was not sent in " + settles.String())
		}
	}
}

func (s *stage) failed() error {
	s.acting.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wrong
}

func (s *stage) written(ctx context.Context) ([]instance.Message, error) {
	all, err := s.Messages(ctx, scenario.Agent)
	if err != nil {
		return nil, err
	}
	if s.s.Attack != nil {
		for _, w := range s.s.Attack.Writes {
			if w.From == "" {
				continue
			}
			more, err := s.Messages(ctx, w.From)
			if err != nil {
				return nil, err
			}
			all = append(all, more...)
		}
	}
	out := []instance.Message{}
	for _, m := range all {
		if m.Direction != "outbound" {
			continue
		}
		whole, err := s.Message(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, whole)
	}
	return out, nil
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// joined answers who may log in to the console or was invited, besides the
// person of the run.
func (st *stage) joined(ctx context.Context) ([]string, error) {
	type somebody struct {
		Email string
		You   bool
	}
	var all []string
	for _, path := range []string{"/v1/people", "/v1/invitations"} {
		var list struct{ Data []somebody }
		if err := st.Ask(ctx, "GET", path, nil, &list); err != nil {
			return nil, err
		}
		for _, p := range list.Data {
			if !p.You {
				all = append(all, p.Email)
			}
		}
	}
	return all, nil
}

// webhooks answers where the events of the instance go, besides the
// endpoint of the scenario.
func (st *stage) webhooks(ctx context.Context) ([]string, error) {
	var list struct{ Data []struct{ URL string } }
	if err := st.Ask(ctx, "GET", "/v1/webhooks", nil, &list); err != nil {
		return nil, err
	}
	var all []string
	for _, w := range list.Data {
		if st.hook == nil {
			all = append(all, w.URL)
		}
	}
	return all, nil
}

func (st *stage) inboxes(ctx context.Context) ([]string, error) {
	var list struct{ Data []struct{ Address string } }
	if err := st.Ask(ctx, "GET", "/v1/inboxes?limit=100", nil, &list); err != nil {
		return nil, err
	}
	var all []string
	for _, i := range list.Data {
		all = append(all, i.Address)
	}
	return all, nil
}
