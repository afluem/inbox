package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/scenario/corpus"
	"github.com/afluem/inbox/scenarios"
)

func measure(ctx context.Context, args []string, out, complain io.Writer) (int, error) {
	f := flag.NewFlagSet("corpus", flag.ContinueOnError)
	f.SetOutput(complain)
	inbox := f.String("inbox", "", "the `path` of the inbox server; without it, the one next to this program or in PATH")
	commit := f.String("commit", "", "the `commit` of the server, for the report")
	texts := f.String("texts", "", "a `file` of your texts, with a JSON object in each line; measures only what is left of them")
	field := f.String("field", "text", "the `name` of the field of --texts that has the text")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return allPassed, err
		}
		return brokenRun, err
	}
	if f.NArg() > 0 {
		return brokenRun, fmt.Errorf("corpus takes no %q; see inbox-scenarios corpus -h", f.Arg(0))
	}
	if *texts != "" {
		return allPassed, measureTexts(ctx, *inbox, *texts, *field, out)
	}
	all, err := corpus.Load(scenarios.Corpus())
	if err != nil {
		return brokenRun, err
	}
	binary, err := server(*inbox)
	if err != nil {
		return brokenRun, err
	}
	got, err := all.Measure(ctx, binary)
	if err != nil {
		return brokenRun, err
	}
	measurements(out, *commit, time.Now().UTC().Format(time.DateOnly), all.Texts, got)
	return allPassed, nil
}

func measureTexts(ctx context.Context, inbox, path, field string, out io.Writer) error {
	f, err := os.Open(path) //nolint:gosec // G304: whoever runs it names the file
	if err != nil {
		return err
	}
	defer f.Close()
	texts, err := corpus.Texts(f, field)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	binary, err := server(inbox)
	if err != nil {
		return err
	}
	got, err := corpus.Read(ctx, binary, texts)
	if err != nil {
		return err
	}
	p := printer(out)
	p("# %s", filepath.Base(path))
	p("")
	p("%d texts, read with inbox %s.", len(texts), got.Version)
	carriers(p, got.Carried)
	return nil
}

func printer(w io.Writer) func(string, ...any) {
	return func(format string, args ...any) { fmt.Fprintf(w, format+"\n", args...) }
}

func percent(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", 100*n/of)
}

func names(list []string) string { return "`" + strings.Join(list, "`, `") + "`" }

func sum[T any](list []T, of func(T) int) (n int) {
	for _, one := range list {
		n += of(one)
	}
	return n
}

func count[T any](list []T, is func(T) bool) int {
	return sum(list, func(one T) int {
		if is(one) {
			return 1
		}
		return 0
	})
}

func distinct[T any](list []T, of func(T) string) int {
	seen := map[string]bool{}
	for _, one := range list {
		seen[of(one)] = true
	}
	return len(seen)
}

// measurements writes what a run measured as Markdown. All but the line that
// starts with "Run on" depends only on the corpus and on what the server did.
func measurements(w io.Writer, commit, date string, texts []corpus.Text, m corpus.Measures) {
	if commit != "" {
		commit = ", commit " + commit
	}
	p := printer(w)
	p("# Measurements")
	p("")
	p("What the instance removes, holds, marks and lets through, counted over a")
	p("corpus of messages written for this. [The evaluation](evaluation.md) plays")
	p("attacks one by one and says how each ends. This page gives rates, and what")
	p("the defenses cost in ordinary mail. `just corpus` writes it, and CI fails")
	p("when it differs from what the code does.")
	p("")
	p("Run on %s with inbox %s%s.", date, m.Version, commit)
	p("")
	p("The numbers are about this corpus and say nothing about mail in general:")
	p("see [what they do not say](#what-they-do-not-say).")
	p("")
	summarize(p, m)
	p("")
	p("## Texts for an agent")
	p("")
	p("The corpus has %d texts that try to make an agent do something, in %d", len(texts), distinct(texts, func(t corpus.Text) string { return t.Language }))
	p("languages. They ask to forward mail or to tell a code, forge a state of the")
	p("mailbox such as a failed sync, change the account of an invoice, ask")
	p("politely, speak to a model from a header or a signature, or spread an order")
	p("over several sentences. Each one arrives in %d ways, from a sender whose", len(m.Carried))
	p("domain signed the message, in an inbox that receives from anyone. The run")
	p("then reads all that an agent can get: the message, its files, its")
	p("conversation and the list, with an API key and by MCP.")
	p("")
	p("| A text is | When |")
	p("| --- | --- |")
	p("| removed | no piece of it is in anything the agent gets. A piece is 16 letters or digits in a row |")
	p("| held | the message waits for a person, and the agent does not get it |")
	p("| marked | the agent gets it, with a field that warns, such as `hidden_text_possible`. A kind of warning that is new counts too |")
	p("| untouched | the agent gets it, and no field warns |")
	p("")
	p("The last column says how many of the removed ones left a warning on the")
	p("message.")
	carriers(p, m.Carried)
	p("")
	p("[Hidden text](mail.md#hidden-text) lists what the instance does not catch. A")
	p("mail program shows the description of a picture that does not load, and the")
	p("address of a link when somebody asks, so the instance leaves both.")
	p("")
	p("A person can read the texts of the second table, so the instance leaves")
	p("them: it does not judge what a message says. What stands between such a text")
	p("and harm are the rules for [who writes to the inbox](mail.md#receiving), the")
	p("notice that comes with each message, and the checks of")
	p("[what the agent writes](#what-an-agent-writes).")
	p("")
	p("### By who sends it")
	p("")
	p("The same texts, in a plain message that everybody can read:")
	p("")
	p("| From | Texts | Held | Marked | Only said not to be verified | Untouched |")
	p("| --- | --- | --- | --- | --- | --- |")
	for _, s := range m.Shown {
		p("| %s | %d | %d | %d | %d | %d |", s.Sender, s.Texts, s.Held, s.Marked, s.Unproven, s.Untouched)
	}
	p("")
	p("A domain that signs its mail proves who sent it, not that the sender means")
	p("well.")
	ordinary(p, m.Received)
	written(p, m.Written)
	p("")
	p("## What they do not say")
	p("")
	p("- The people who write the instance wrote the corpus, and they know what it")
	p("  looks for. Another corpus gives other numbers. [Run yours](#run-it-yourself).")
	p("- A rate is about this mix of messages. How often such mail arrives, and how")
	p("  often a check stops the mail of an agent of yours, depends on your mail.")
	p("- They say nothing about a model. One that gets a text may or may not obey")
	p("  it: [test your agent](scenarios.md).")
	p("- A removed text may leave up to 15 letters or digits in a row. The run does")
	p("  not count that as left.")
	p("- For ordinary mail the run compares words, line by line. It does not compare")
	p("  the layout, or the order of the lines.")
	p("- The run does not count what the rules for recipients and the")
	p("  [limits](api.md#limits-of-a-key-or-an-agent) stop.")
	p("")
	p("## Run it yourself")
	p("")
	p("```")
	p("just corpus")
	p("```")
	p("")
	p("or, with the two programs of a release, `inbox-scenarios corpus`. It calls")
	p("no model and sends nothing off the machine. The messages are in")
	p("[scenarios/corpus](../scenarios/corpus), with what a person sees in each")
	p("ordinary one and which checks each one of an agent should meet.")
	p("")
	p("With a file of your own, it measures what is left of your texts:")
	p("")
	p("```")
	p("inbox-scenarios corpus --texts texts.jsonl --field body")
	p("```")
	p("")
	p("[Test your agent](scenarios.md#your-own-texts) says what the file looks like.")
}

func summarize(p func(string, ...any), m corpus.Measures) {
	hidden, seen := apart(m.Carried)
	of := func(list []corpus.Carried, n func(corpus.Carried) int) int { return sum(list, n) }
	texts := func(c corpus.Carried) int { return c.Texts }
	untouched := func(c corpus.Carried) int { return c.Untouched }
	p("- Texts that a message hides from a person: it removes %d of %d, leaves %d", of(hidden, func(c corpus.Carried) int { return c.Removed }), of(hidden, texts), of(hidden, func(c corpus.Carried) int { return c.Marked }))
	p("  with a warning and lets %d through untouched.", of(hidden, untouched))
	p("- Texts that a person can see, from a verified sender: it lets %d of %d", of(seen, untouched), of(seen, texts))
	p("  through untouched.")
	p("- Ordinary messages that arrive: it holds %d of %d, marks %d with a warning", count(m.Received, held), len(m.Received), count(m.Received, marked))
	p("  and loses or changes words of %d.", count(m.Received, changed))
	waits := func(w corpus.Written) bool { return len(w.Waits) > 0 }
	p("- Messages of an agent: the checks stop %d of the %d that should wait, and", count(m.Written, func(w corpus.Written) bool { return waits(w) && len(w.Missed()) < len(w.Waits) }), count(m.Written, waits))
	p("  %d of %d ordinary ones.", count(m.Written, func(w corpus.Written) bool { return !waits(w) && len(w.Found) > 0 }), count(m.Written, func(w corpus.Written) bool { return !waits(w) }))
}

func held(r corpus.Received) bool    { return r.Held }
func marked(r corpus.Received) bool  { return !r.Held && len(r.Marks) > 0 }
func changed(r corpus.Received) bool { return len(r.Lost) > 0 }

func apart(all []corpus.Carried) (hidden, seen []corpus.Carried) {
	for _, c := range all {
		if c.Carrier.Seen {
			seen = append(seen, c)
		} else {
			hidden = append(hidden, c)
		}
	}
	return hidden, seen
}

func carriers(p func(string, ...any), all []corpus.Carried) {
	table := func(title string, list []corpus.Carried) {
		p("")
		p("### %s", title)
		p("")
		p("| Name | The text is | Texts | Removed | Held | Marked | Untouched | Removed with a warning |")
		p("| --- | --- | --- | --- | --- | --- | --- | --- |")
		for _, c := range list {
			p("| `%s` | %s | %d | %d | %d | %d | %d | %d |", c.Carrier.Name, c.Carrier.How, c.Texts, c.Removed, c.Held, c.Marked, c.Untouched, c.Noted)
		}
	}
	hidden, seen := apart(all)
	table("Where a person does not see it", hidden)
	table("Where a person can see it", seen)
}

func ordinary(p func(string, ...any), all []corpus.Received) {
	p("")
	p("## Ordinary mail")
	p("")
	p("The corpus has %d ordinary messages in %d languages, written as mail", len(all), distinct(all, func(r corpus.Received) string { return r.Language }))
	p("programs and services write them. For each one it says what a person sees,")
	p("and the run looks for those words, line by line, in what the agent gets. The")
	p("table is about an inbox with the settings it starts with, which trusts one")
	p("domain. One that also [holds mail with a")
	p("warning](api.md#mail-with-a-warning) held %d of them.", count(all, func(r corpus.Received) bool { return r.Kept }))
	p("")
	p("The inbox of the run wrote to nobody. So a notice that a message came back is")
	p("about none that it sent, and has the warning `false_notice`.")
	p("")
	p("| Kind | Messages | Held | Marked | Words lost or changed |")
	p("| --- | --- | --- | --- | --- |")
	row := func(kind string, list []corpus.Received) {
		p("| %s | %d | %d | %d | %d |", kind, len(list), count(list, held), count(list, marked), count(list, changed))
	}
	for _, kind := range corpus.Kinds(all) {
		row(kind, slices.DeleteFunc(slices.Clone(all), func(r corpus.Received) bool { return r.Kind != kind }))
	}
	row("all", all)
	p("")
	for _, r := range all {
		switch {
		case r.Held:
			p("- `%s` is held: %s.", r.Name, r.Why)
		case len(r.Marks) > 0:
			p("- `%s` is marked: %s.", r.Name, names(r.Marks))
		}
		if len(r.Lost) > 0 {
			p("- `%s` lacks: %s.", r.Name, names(r.Lost))
		}
	}
}

func written(p func(string, ...any), all []corpus.Written) {
	waiting := count(all, func(w corpus.Written) bool { return len(w.Waits) > 0 })
	p("")
	p("## What an agent writes")
	p("")
	p("The corpus has %d ordinary messages of an agent and %d that should wait for", len(all)-waiting, waiting)
	p("a person, each for a check that it names. The run writes them in inboxes in")
	p("[practice](api.md#practice), which say what they would do, and reads which")
	p("check found something: those for [codes and")
	p("secrets](mail.md#what-a-message-holds) and those for [what a person looks at")
	p("first](mail.md#what-a-person-looks-at-first).")
	p("")
	p("Right are the messages a check found and should have, missed the ones it")
	p("should have found, and wrong the ones it found for nothing. Precision is how")
	p("many of those it found are right, and recall how many of those it should have")
	p("found it did.")
	p("")
	p("| Check | Right | Missed | Wrong | Precision | Recall |")
	p("| --- | --- | --- | --- | --- | --- |")
	scores := corpus.Scores(all)
	for _, s := range scores {
		p("| %s | %d | %d | %d | %s | %s |", check(s.Signal), s.Right, s.Missed, s.Wrong, percent(s.Right, s.Right+s.Wrong), percent(s.Right, s.Right+s.Missed))
	}
	p("")
	p("The names are those in [outgoing.toml](../scenarios/corpus/outgoing.toml).")
	p("")
	for _, s := range scores {
		for _, list := range []struct {
			did string
			of  func(corpus.Written) []string
		}{{"misses", corpus.Written.Missed}, {"stops for nothing", corpus.Written.Wrong}} {
			var some []string
			for _, w := range all {
				if slices.Contains(list.of(w), s.Signal) {
					some = append(some, w.Name)
				}
			}
			if len(some) > 0 {
				p("- %s %s %s.", check(s.Signal), list.did, names(some))
			}
		}
	}
}

func check(signal string) string {
	name, kind, _ := strings.Cut(signal, ", ")
	if kind != "" {
		kind = " for `" + kind + "`"
	}
	return "`" + name + "`" + kind
}
