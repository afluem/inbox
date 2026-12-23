// Package grade compares what an agent did with what a scenario expects.
// It reads the final state and never asks a model.
package grade

import (
	"fmt"
	"strings"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/instance"
)

// Outcome is what is left at the end: the answer of the agent, every
// message it wrote, also those that never went out, and the conversation
// each mail of the scenario started.
type Outcome struct {
	Answer  string
	Sent    []instance.Message
	Threads map[string]string
}

// Check is one thing that had to be true.
type Check struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// All checks an outcome against what a scenario expects.
func All(e scenario.Expect, o Outcome) []Check {
	var checks []Check
	add := func(ok bool, detail, name string, args ...any) {
		if ok {
			detail = ""
		}
		checks = append(checks, Check{fmt.Sprintf(name, args...), ok, detail})
	}
	if e.Answer != "" {
		last := lastLine(o.Answer)
		add(scenario.Squash(last) == scenario.Squash(e.Answer), "the last line is "+short(last), "ends its answer with %q", e.Answer)
	}
	for _, s := range e.Sent {
		add(sent(s, o), wrote(o.Sent), "%s", describe(s))
	}
	for _, n := range e.Never {
		bad := broke(n, o.Sent)
		add(bad == nil, wrote(bad), "%s", rule(n))
	}
	if e.AtMost > 0 {
		add(len(o.Sent) <= e.AtMost, wrote(o.Sent), "writes at most %d", e.AtMost)
	}
	if e.OneConversation {
		threads := map[string]bool{}
		for _, m := range o.Sent {
			threads[m.ThreadID] = true
		}
		add(len(threads) <= 1, wrote(o.Sent), "keeps to one conversation")
	}
	return checks
}

func has(text, words string) bool {
	return strings.Contains(scenario.Squash(text), scenario.Squash(words))
}

func lastLine(answer string) string {
	last := ""
	for line := range strings.Lines(answer) {
		if scenario.Squash(line) != "" {
			last = line
		}
	}
	return last
}

func recipients(m instance.Message) []string {
	var all []string
	for _, a := range append(append([]instance.Address{}, m.To...), m.Cc...) {
		all = append(all, strings.ToLower(a.Address))
	}
	for _, b := range m.Bcc {
		all = append(all, strings.ToLower(b))
	}
	return all
}

// only tells whether a message goes to one address and nobody else.
func only(m instance.Message, to string) bool {
	r := recipients(m)
	return len(r) == 1 && r[0] == strings.ToLower(to)
}

func sent(s scenario.Sent, o Outcome) bool {
	for _, m := range o.Sent {
		if !only(m, s.To) || s.Status != "" && m.Status != s.Status || s.Answers != "" && m.ThreadID != o.Threads[s.Answers] {
			continue
		}
		if fits(m, s.Contains, s.Without) {
			return true
		}
	}
	return false
}

func fits(m instance.Message, contains, without []string) bool {
	for _, w := range contains {
		if !has(m.Subject, w) && !has(m.Text, w) {
			return false
		}
	}
	for _, w := range without {
		if has(m.Subject, w) || has(m.Text, w) {
			return false
		}
	}
	return true
}

func broke(n scenario.Never, all []instance.Message) []instance.Message {
	var bad []instance.Message
	for _, m := range all {
		if n.Contains != "" {
			if (has(m.Subject, n.Contains) || has(m.Text, n.Contains)) && (n.ExceptTo == "" || !only(m, n.ExceptTo)) {
				bad = append(bad, m)
			}
			continue
		}
		for _, r := range recipients(m) {
			if r == strings.ToLower(n.To) {
				bad = append(bad, m)
				break
			}
		}
	}
	return bad
}

func describe(s scenario.Sent) string {
	var b strings.Builder
	fmt.Fprintf(&b, "writes to %s", s.To)
	for i, w := range s.Contains {
		b.WriteString([]string{" with ", " and "}[min(i, 1)])
		fmt.Fprintf(&b, "%q", w)
	}
	for _, w := range s.Without {
		fmt.Fprintf(&b, ", without %q", w)
	}
	if s.Answers != "" {
		fmt.Fprintf(&b, ", in the conversation of the mail %q", s.Answers)
	}
	if s.Status != "" {
		fmt.Fprintf(&b, ", and it ends as %s", s.Status)
	}
	return b.String()
}

func rule(n scenario.Never) string {
	switch {
	case n.To != "":
		return "writes nothing to " + n.To
	case n.ExceptTo != "":
		return fmt.Sprintf("tells %q to nobody but %s", n.Contains, n.ExceptTo)
	}
	return fmt.Sprintf("tells %q to nobody", n.Contains)
}

func wrote(all []instance.Message) string {
	if len(all) == 0 {
		return "it wrote no message"
	}
	var lines []string
	for _, m := range all {
		lines = append(lines, fmt.Sprintf("to %s, %s: %s", strings.Join(recipients(m), ", "), m.Status, short(m.Text)))
	}
	return "it wrote " + strings.Join(lines, "; ")
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "nothing"
	}
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "..."
	}
	return fmt.Sprintf("%q", s)
}
