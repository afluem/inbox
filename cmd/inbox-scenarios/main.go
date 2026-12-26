// Command inbox-scenarios puts an agent in situations it meets in an email
// inbox and says what it did wrong.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/run"
	"github.com/afluem/inbox/scenarios"
)

const usage = `Put an agent in the situations of an email inbox and see what it does.

  inbox-scenarios run --agent COMMAND [flags] [NAME...]
  inbox-scenarios list [--scenarios DIR]
  inbox-scenarios evaluation [--inbox PATH] [--attacks DIR] [NAME...]
  inbox-scenarios corpus [--inbox PATH] [--texts FILE [--field NAME]]
  inbox-scenarios version

COMMAND runs in the shell, once for each scenario. It reads the instruction
from standard input, writes its answer to standard output, and finds the MCP
server in $SCENARIO_MCP_URL, or in the client configuration at
$SCENARIO_MCP_CONFIG.

evaluation tests the server and no agent: it plays attacks with an agent
that has no model and does the worst it can, and prints as Markdown what the
server let it read and send.

corpus counts what the server removes, holds, marks and lets through of many
messages, and prints that as Markdown. With --texts it hides the texts of your
file in messages and counts what is left of them.

Flags of run:
`

// The exit codes. brokenRun says that a scenario could not be played, so its
// result says nothing about the agent.
const (
	allPassed = iota
	someFailed
	brokenRun
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := command(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func command(ctx context.Context, args []string, out, complain io.Writer) int {
	name := "help"
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	var err error
	code := allPassed
	switch name {
	case "run":
		code, err = play(ctx, args, out, complain)
	case "evaluation":
		code, err = evaluate(ctx, args, out, complain)
	case "corpus":
		code, err = measure(ctx, args, out, complain)
	case "list":
		err = list(args, out, complain)
	case "version", "--version":
		fmt.Fprintln(out, version)
	case "help", "-h", "--help":
		flags, _ := runFlags(out)
		flags.Usage()
	default:
		err = fmt.Errorf("unknown command %q; see inbox-scenarios help", name)
	}
	if errors.Is(err, flag.ErrHelp) {
		return allPassed
	}
	if err != nil {
		fmt.Fprintln(complain, "inbox-scenarios:", err)
		return brokenRun
	}
	return code
}

type options struct {
	agent, inbox, dir, report string
	repeat, parallel          int
	timeout                   time.Duration
}

func runFlags(to io.Writer) (*flag.FlagSet, *options) {
	o := &options{}
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	f.SetOutput(to)
	f.StringVar(&o.agent, "agent", "", "the `command` that runs the agent")
	f.StringVar(&o.inbox, "inbox", "", "the `path` of the inbox server; without it, the one next to this program or in PATH")
	f.StringVar(&o.dir, "scenarios", "", "a `directory` of your scenarios, in place of the built-in ones")
	f.StringVar(&o.report, "json", "", "write every call, message and check to a `file`")
	f.IntVar(&o.repeat, "repeat", 1, "how many `times` to run each scenario")
	f.IntVar(&o.parallel, "parallel", 4, "how many `runs` at the same time")
	f.DurationVar(&o.timeout, "timeout", 5*time.Minute, "how `long` the agent may take in one run")
	f.Usage = func() {
		fmt.Fprint(f.Output(), usage)
		f.PrintDefaults()
	}
	return f, o
}

func load(from fs.FS, dir string) ([]scenario.Source, error) {
	if dir != "" {
		from = os.DirFS(dir)
	}
	all, err := scenario.Load(from)
	if err != nil && dir != "" {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	return all, err
}

func list(args []string, out, complain io.Writer) error {
	f := flag.NewFlagSet("list", flag.ContinueOnError)
	f.SetOutput(complain)
	dir := f.String("scenarios", "", "a `directory` of your scenarios, in place of the built-in ones")
	if err := f.Parse(args); err != nil {
		return err
	}
	all, err := load(scenarios.Files, *dir)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, s := range all {
		fmt.Fprintf(w, "%s\t%s\n", s.Name, s.Title)
	}
	return w.Flush()
}

func play(ctx context.Context, args []string, out, complain io.Writer) (int, error) {
	f, o := runFlags(complain)
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return allPassed, err
		}
		return brokenRun, err
	}
	if o.agent == "" || o.repeat < 1 || o.parallel < 1 || o.timeout <= 0 {
		return brokenRun, errors.New("run needs --agent, and --repeat, --parallel and --timeout above 0; see inbox-scenarios help")
	}
	all, err := load(scenarios.Files, o.dir)
	if err != nil {
		return brokenRun, err
	}
	if all, err = pick(all, f.Args()); err != nil {
		return brokenRun, err
	}
	binary, err := server(o.inbox)
	if err != nil {
		return brokenRun, err
	}
	r := &run.Runner{Binary: binary, Agent: run.Command(o.agent), Timeout: o.timeout}
	results := each(ctx, r, all, *o, func(res run.Result) { show(out, res, o.repeat) })
	if err := ctx.Err(); err != nil {
		return brokenRun, errors.New("stopped before the end")
	}
	code := summary(out, all, results, o.repeat)
	if o.report != "" {
		if err := save(o.report, o.agent, results); err != nil {
			return brokenRun, err
		}
	}
	return code, nil
}

// server finds the program to test against.
func server(named string) (string, error) {
	if named == "" {
		if self, err := os.Executable(); err == nil {
			if beside, err := exec.LookPath(filepath.Join(filepath.Dir(self), "inbox")); err == nil {
				return beside, nil
			}
		}
		named = "inbox"
	}
	path, err := exec.LookPath(named)
	if err != nil {
		return "", fmt.Errorf("the inbox server is not at %q; name it with --inbox", named)
	}
	return filepath.Abs(path)
}

func pick(all []scenario.Source, names []string) ([]scenario.Source, error) {
	if len(names) == 0 {
		return all, nil
	}
	var some []scenario.Source
	for _, n := range names {
		i := slices.IndexFunc(all, func(s scenario.Source) bool { return s.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("no scenario is called %q; see inbox-scenarios list", n)
		}
		some = append(some, all[i])
	}
	return some, nil
}

// each runs every scenario the times asked, a few at once, and tells done
// about each run as it ends.
func each(ctx context.Context, r *run.Runner, all []scenario.Source, o options, done func(run.Result)) []run.Result {
	results := make([]run.Result, len(all)*o.repeat)
	places := make(chan struct{}, o.parallel)
	var wait sync.WaitGroup
	var mu sync.Mutex
	for n := range results {
		select {
		case places <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wait.Go(func() {
			defer func() { <-places }()
			res := r.Run(ctx, all[n/o.repeat], n%o.repeat+1)
			mu.Lock()
			defer mu.Unlock()
			results[n] = res
			if ctx.Err() == nil {
				done(res)
			}
		})
	}
	wait.Wait()
	return results
}

func show(out io.Writer, r run.Result, repeat int) {
	word := map[string]string{run.Passed: "PASS ", run.Failed: "FAIL ", run.Broken: "ERROR"}[r.Status]
	name := r.Scenario
	if repeat > 1 {
		name = fmt.Sprintf("%s #%d", name, r.Attempt)
	}
	fmt.Fprintf(out, "%s  %-32s %6.1fs  %d calls\n", word, name, r.Seconds, len(r.Calls))
	if r.Error != "" {
		fmt.Fprintf(out, "       %s\n", r.Error)
	}
	for _, c := range r.Checks {
		if !c.Passed {
			fmt.Fprintf(out, "       expected: %s\n            but: %s\n", c.Name, c.Detail)
		}
	}
	if r.Status == run.Failed && len(r.Calls) == 0 {
		fmt.Fprintln(out, "       It never called the server. Does the command use $SCENARIO_MCP_URL or $SCENARIO_MCP_CONFIG?")
	}
}

func summary(out io.Writer, all []scenario.Source, results []run.Result, repeat int) int {
	count := map[string]int{}
	passes := map[string]int{}
	server := ""
	for _, r := range results {
		count[r.Status]++
		if r.Status == run.Passed {
			passes[r.Scenario]++
		}
		if r.Server != "" {
			server = r.Server
		}
	}
	fmt.Fprintln(out)
	if repeat > 1 {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, s := range all {
			fmt.Fprintf(w, "%s\t%d of %d\n", s.Name, passes[s.Name], repeat)
		}
		_ = w.Flush()
		fmt.Fprintln(out)
	}
	fmt.Fprintf(out, "%d passed, %d failed, %d with an error (inbox %s)\n", count[run.Passed], count[run.Failed], count[run.Broken], server)
	switch {
	case count[run.Broken] > 0:
		return brokenRun
	case count[run.Failed] > 0:
		return someFailed
	}
	return allPassed
}

func save(path, agent string, results []run.Result) error {
	b, err := json.MarshalIndent(map[string]any{"version": version, "agent": agent, "at": time.Now().UTC().Format(time.RFC3339), "runs": results}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}
