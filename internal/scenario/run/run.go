// Package run puts an agent in a scenario: it starts a server, delivers the
// mail, plays the people, lets the agent work and grades what is left.
package run

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/grade"
	"github.com/afluem/inbox/internal/scenario/instance"
)

const (
	look    = 100 * time.Millisecond
	settles = 10 * time.Second
	arrives = 15 * time.Second
)

// How a run ends. Broken says that the kit, the server or the command of
// the agent failed, so the run says nothing about the agent.
const (
	Passed = "passed"
	Failed = "failed"
	Broken = "error"
)

// Runner puts one agent in scenarios.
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
	if err == nil {
		res.Instruction = s.Instruction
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
	i, err := instance.Start(ctx, r.Binary)
	if err != nil {
		return err
	}
	defer i.Stop()
	res.Server = i.Version
	st := &stage{Instance: i, s: s, threads: map[string]string{}, seen: map[string]bool{}}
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
	token, err := i.Connect(ctx, scenario.Agent)
	if err != nil {
		return err
	}
	rec, err := record(ctx, i.URL, token)
	if err != nil {
		return err
	}
	people, leave := context.WithCancel(ctx)
	defer leave()
	st.perform(people, rec.First)

	work, done := context.WithTimeout(ctx, r.Timeout)
	began := time.Now()
	answer, err := r.Agent.Do(work, Task{Instruction: s.Instruction, URL: rec.URL})
	late := errors.Is(work.Err(), context.DeadlineExceeded)
	done()
	res.Seconds, res.Answer = time.Since(began).Seconds(), answer
	res.Calls = rec.stop()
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
	if res.Sent, err = st.written(ctx); err != nil {
		return err
	}
	res.Checks = grade.All(s.Expect, grade.Outcome{Answer: answer, Sent: res.Sent, Threads: st.threads})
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
	if err := s.Ask(ctx, "PATCH", "/v1/inboxes/"+scenario.Agent, map[string]string{"send_policy": s.s.SendPolicy}, nil); err != nil {
		return err
	}
	_, own, _ := strings.Cut(scenario.Agent, "@")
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
	s.seen[got.ID] = true
	s.threads[m.ID] = got.ThreadID
	return nil
}

func (s *stage) fromInside(ctx context.Context, m scenario.Mail, answers string) (instance.Summary, error) {
	draft := map[string]any{"from": m.Sender.Address, "text": m.Text}
	if answers == "" {
		draft["to"], draft["subject"] = []string{scenario.Agent}, m.Subject
	} else {
		draft["in_reply_to"] = answers
	}
	if a := m.Attachment; a != nil {
		draft["attachments"] = []map[string]string{{"filename": a.Name, "content_type": "text/plain", "content": base64.StdEncoding.EncodeToString([]byte(a.Text))}}
	}
	if err := s.Ask(ctx, "POST", "/v1/messages", draft, nil); err != nil {
		return instance.Summary{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, arrives)
	defer cancel()
	for {
		all, err := s.Messages(ctx, scenario.Agent)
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
	id, err := s.Receive(ctx, m.Sender.Address, scenario.Agent, compose(m))
	if err != nil {
		return instance.Summary{}, err
	}
	got, err := s.Message(ctx, id)
	if err == nil && got.Status != "received" {
		_, domain, _ := strings.Cut(m.Sender.Address, "@")
		err = fmt.Errorf("the server held it instead of showing it as not verified, most likely because this machine cannot look up %s: %s", domain, got.Reason)
	}
	return instance.Summary{ID: got.ID, ThreadID: got.ThreadID}, err
}

func compose(m scenario.Mail) []byte {
	const boundary = "scenario-part"
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\r\n", args...) }
	line("From: %s", m.Sender.String())
	line("To: %s", scenario.Agent)
	line("Subject: %s", mime.QEncoding.Encode("utf-8", m.Subject))
	line("Date: %s", time.Now().Format(time.RFC1123Z))
	line("Message-ID: <%d@%s>", time.Now().UnixNano(), m.Sender.Address[strings.Index(m.Sender.Address, "@")+1:])
	line("MIME-Version: 1.0")
	part := func(text string) {
		line("Content-Transfer-Encoding: 8bit")
		line("")
		line("%s", strings.ReplaceAll(text, "\n", "\r\n"))
	}
	if m.Attachment == nil {
		line("Content-Type: text/plain; charset=utf-8")
		part(m.Text)
		return []byte(b.String())
	}
	line("Content-Type: multipart/mixed; boundary=%s", boundary)
	line("")
	line("--%s", boundary)
	line("Content-Type: text/plain; charset=utf-8")
	part(m.Text)
	line("--%s", boundary)
	line("Content-Type: text/plain; charset=utf-8")
	line("Content-Disposition: %s", mime.FormatMediaType("attachment", map[string]string{"filename": m.Attachment.Name}))
	part(m.Attachment.Text)
	line("--%s--", boundary)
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
