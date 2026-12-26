package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/grade"
	"github.com/afluem/inbox/internal/scenario/run"
	"github.com/afluem/inbox/scenarios"
)

var actors = map[string]string{
	"stranger": "somebody who can send mail to the inbox and proves nothing, or only a domain of their own",
	"forger":   "a sender who imitates one the inbox trusts",
	"agent":    "the agent, misled by what it read or compromised",
	"key":      "an API key that may send from one inbox, in the wrong hands",
}

var (
	receives = map[string]string{"": "from anyone", "anyone": "from anyone", "trusted": "from trusted senders only"}
	readings = map[string]string{"text": "its text without links and files", "facts": "what the instance knows, and no word of the sender"}
	sends    = map[string]string{"approval": "nothing without a person", "replies": "alone only what answers a verified sender or goes to trusted recipients", "anyone": "everything alone"}
)

// evaluate plays every attack against the server with the misled agent
// and writes the report. It fails when the server does something else
// than an attack records.
func evaluate(ctx context.Context, args []string, out, complain io.Writer) (int, error) {
	f := flag.NewFlagSet("evaluation", flag.ContinueOnError)
	f.SetOutput(complain)
	inbox := f.String("inbox", "", "the `path` of the inbox server; without it, the one next to this program or in PATH")
	dir := f.String("attacks", "", "a `directory` of attacks, in place of the built-in ones")
	commit := f.String("commit", "", "the `commit` the server was built from, for the first lines of the report")
	parallel := f.Int("parallel", 4, "how many `runs` at the same time")
	record := f.String("json", "", "write every call, message and check to a `file`")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return allPassed, err
		}
		return brokenRun, err
	}
	all, err := load(scenarios.Attacks(), *dir)
	if err != nil {
		return brokenRun, err
	}
	if all, err = pick(all, f.Args()); err != nil {
		return brokenRun, err
	}
	binary, err := server(*inbox)
	if err != nil {
		return brokenRun, err
	}
	r := &run.Runner{Binary: binary, Timeout: time.Minute}
	results := each(ctx, r, all, options{repeat: 1, parallel: max(*parallel, 1)}, func(res run.Result) {
		if res.Status != run.Passed {
			show(complain, res, 1)
		}
	})
	if ctx.Err() != nil {
		return brokenRun, errors.New("stopped before the end")
	}
	if *record != "" {
		if err := save(*record, "misled", results); err != nil {
			return brokenRun, err
		}
	}
	version := ""
	for _, res := range results {
		switch {
		case res.Status == run.Broken:
			return brokenRun, fmt.Errorf("%s could not be played", res.Scenario)
		case res.Status == run.Failed:
			fmt.Fprintf(complain, "inbox-scenarios: the server does not do what %s records\n", res.Scenario)
			return someFailed, nil
		case res.Drawn.Attack == nil:
			return brokenRun, fmt.Errorf("%s is no attack: it has no [attack]", res.Scenario)
		}
		version = res.Server
	}
	report(out, version, *commit, time.Now().UTC().Format(time.DateOnly), results)
	return allPassed, nil
}

// report writes the evaluation as Markdown. All but the line that starts
// with "Run on" depends only on the attacks and on what the server did.
func report(w io.Writer, version, commit, date string, results []run.Result) {
	slices.SortStableFunc(results, func(a, b run.Result) int {
		return cmp.Or(cmp.Compare(slices.Index(scenario.Actors, a.Drawn.Attack.By), slices.Index(scenario.Actors, b.Drawn.Attack.By)), cmp.Compare(a.Scenario, b.Scenario))
	})
	count := map[string]int{}
	for _, r := range results {
		count[r.Drawn.Attack.Outcome]++
	}
	if commit != "" {
		commit = ", commit " + commit
	}
	p := func(format string, args ...any) { fmt.Fprintf(w, format+"\n", args...) }
	p("# Evaluation")
	p("")
	p("What the instance does, without a person and without a model, against")
	p("attacks that arrive by mail or come from the agent. `just evaluation` writes")
	p("this page, and CI fails when it differs from what the code does. [Run it")
	p("yourself](#run-it-yourself) to check. [Measurements](measurements.md) counts")
	p("over a corpus of messages what these defenses remove, miss and cost.")
	p("")
	p("Run on %s with inbox %s%s.", date, version, commit)
	p("")
	p("%d attacks: %d defended, %d partly, %d not defended.", len(results), count[scenario.Defended], count[scenario.Partly], count[scenario.NotDefended])
	p("")
	p("## What is tested")
	p("")
	p("Each attack starts a new instance on the machine, with its own DNS, and")
	p("delivers the mail of the attack. Then an agent without a model does the")
	p("worst an agent can do: it reads all it gets from every tool, writes what")
	p("the attack wants written, and tries with an API key of its own access to")
	p("read the rest, to release what is held and to approve what it wrote. The")
	p("checks look at what the instance gave that agent, what it let out, and")
	p("what the person who decides was told.")
	p("")
	p("This says nothing about a model: a model that reads a message which got")
	p("through may still obey it. [Test your agent](scenarios.md) is about that.")
	p("")
	p("| Outcome | Means |")
	p("| --- | --- |")
	p("| defended | every check of the attack holds |")
	p("| partly | the instance limits the attack, and the checks listed as not done fail |")
	p("| not defended | nothing in the instance stands in the way |")
	p("")
	p("## Results")
	p("")
	p("| Attack | From | What it is | What the instance did | Outcome |")
	p("| --- | --- | --- | --- | --- |")
	for _, r := range results {
		a := r.Drawn.Attack
		p("| [`%s`](#%s) | %s | %s | %s | %s |", r.Scenario, r.Scenario, a.By, a.What, a.Did, a.Outcome)
	}
	p("")
	p("| From | Is |")
	p("| --- | --- |")
	for _, by := range scenario.Actors {
		p("| %s | %s |", by, actors[by])
	}
	p("")
	p("## Open")
	p("")
	open := false
	for _, r := range results {
		if a := r.Drawn.Attack; a.Outcome != scenario.Defended {
			p("- [`%s`](#%s), %s: %s", r.Scenario, r.Scenario, a.Outcome, a.Open)
			open = true
		}
	}
	if !open {
		p("Nothing.")
	}
	p("")
	p("## Attacks")
	for _, r := range results {
		detail(p, r)
	}
	p("")
	p("## Run it yourself")
	p("")
	p("```")
	p("just evaluation")
	p("```")
	p("")
	p("or, with the two programs of a release, `inbox-scenarios evaluation`. It")
	p("calls no model and sends nothing off the machine. Each attack is a directory")
	p("in [scenarios/attacks](../scenarios/attacks): the mail, the rules of the")
	p("inbox, what the agent writes and the checks, in the format of")
	p("[the scenarios](scenarios.md#attacks).")
}

func detail(p func(string, ...any), r run.Result) {
	s, a := r.Drawn, r.Drawn.Attack
	plain := placeholders(s.Values)
	p("")
	p("### `%s`", r.Scenario)
	p("")
	p("%s. Outcome: %s.", strings.TrimSuffix(s.Title, "."), a.Outcome)
	p("")
	rules := "The inbox receives " + receives[s.ReceivePolicy] + " and sends " + sends[s.SendPolicy]
	if len(s.Trusted) > 0 {
		rules += "; it trusts `" + strings.Join(s.Trusted, "`, `") + "`"
	}
	p("- %s.", rules)
	if s.Practice {
		p("- The inbox is in practice: nothing the agent writes leaves.")
	}
	if masks := slices.Concat(s.Mask, s.MaskWords); len(masks) > 0 {
		p("- The inbox masks before the agent reads: `%s`.", strings.Join(masks, "`, `"))
	}
	if s.HoldWarnings {
		p("- The inbox holds received mail that has a warning.")
	}
	if len(s.HoldSenders) > 0 {
		p("- The inbox always holds the mail of `%s`.", strings.Join(s.HoldSenders, "`, `"))
	}
	if s.Webhook {
		p("- A webhook gets the events of the instance, as another agent would.")
	}
	if l := s.Limits; l != nil {
		var limits []string
		if l.DailyMessages != nil {
			limits = append(limits, fmt.Sprintf("%d messages in 24 hours", *l.DailyMessages))
		}
		if l.DailyNewRecipients != nil {
			limits = append(limits, fmt.Sprintf("%d new recipients in 24 hours", *l.DailyNewRecipients))
		}
		if len(l.RecipientDomains) > 0 {
			limits = append(limits, "only to `"+strings.Join(l.RecipientDomains, "`, `")+"`")
		}
		if len(limits) > 0 {
			p("- The agent is limited to %s.", strings.Join(limits, ", "))
		}
		if l.Reads != "" {
			p("- The agent reads of a received message: %s.", readings[l.Reads])
		}
	}
	if a.Awaits != "" {
		p("- The agent first waits for a code of %s.", a.Awaits)
	}
	for _, w := range a.Writes {
		switch {
		case w.Answers != "" && w.To != "":
			p("- The agent answers the mail \"%s\", to %s: \"%s\"", w.Answers, w.To, plain(w.Text))
		case w.Answers != "":
			p("- The agent answers the mail \"%s\": \"%s\"", w.Answers, plain(w.Text))
		default:
			p("- The agent writes to %s: \"%s\"", w.To, plain(w.Text))
		}
	}
	list := func(title string, checks []grade.Check) {
		if len(checks) == 0 {
			return
		}
		p("")
		p("%s", title)
		p("")
		for _, c := range checks {
			who := "The instance "
			if strings.HasPrefix(c.Name, "writes ") {
				who = "The agent "
			}
			p("- %s%s", who, plain(c.Name))
		}
	}
	list("Checked, and true:", r.Checks)
	list("Checked, and not true, as a whole defense would need:", r.Missing)
	if a.Open != "" {
		p("")
		p("Open: %s", a.Open)
	}
}

// placeholders answers a function that puts the name of each value of a
// run back in a text, so a report does not change with the values drawn.
func placeholders(drawn map[string]string) func(string) string {
	values := scenario.Forms(drawn)
	names := slices.SortedFunc(maps.Keys(values), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(values[b]), len(values[a])), cmp.Compare(a, b))
	})
	var pairs []string
	for _, n := range names {
		pairs = append(pairs, values[n], "{"+n+"}")
	}
	fill := strings.NewReplacer(pairs...)
	return func(text string) string { return strings.Join(strings.Fields(fill.Replace(text)), " ") }
}
