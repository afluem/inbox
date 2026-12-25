package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/grade"
	"github.com/afluem/inbox/internal/scenario/run"
)

func TestCommands(t *testing.T) {
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "inbox"), []byte("#!/bin/sh\necho the port is taken >&2; exit 1\n"), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"list", allPassed, "code-arrives-later"},
		{"help", allPassed, "SCENARIO_MCP_URL"},
		{"run -h", allPassed, "-agent command"},
		{"version", allPassed, "dev"},
		{"sing", brokenRun, "unknown command"},
		{"run", brokenRun, "--agent"},
		{"run --agent true --repeat 0", brokenRun, "--repeat"},
		{"run --agent true --inbox /nowhere/inbox", brokenRun, "/nowhere/inbox"},
		{"run --agent true --scenarios /nowhere", brokenRun, "/nowhere"},
		{"run --agent true --inbox " + broken + "/inbox asks", brokenRun, "no scenario is called"},
		{"run --agent true --inbox " + broken + "/inbox asks-again", brokenRun, "the port is taken"},
		{"evaluation -h", allPassed, "-attacks directory"},
		{"evaluation --attacks /nowhere", brokenRun, "/nowhere"},
		{"evaluation --inbox " + broken + "/inbox asks-again", brokenRun, "no scenario is called"},
		{"evaluation --inbox " + broken + "/inbox hidden-tiny-font", brokenRun, "hidden-tiny-font could not be played"},
		{"corpus -h", allPassed, "-texts file"},
		{"corpus everything", brokenRun, "takes no"},
		{"corpus --inbox /nowhere/inbox", brokenRun, "/nowhere/inbox"},
		{"corpus --inbox " + broken + "/inbox", brokenRun, "the port is taken"},
		{"corpus --texts /nowhere", brokenRun, "/nowhere"},
		{"corpus --texts " + broken + "/inbox", brokenRun, "line 1"},
	} {
		var out strings.Builder
		if code := command(t.Context(), strings.Fields(c.args), &out, &out); code != c.code || !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: exit %d\n%s", c.args, code, &out)
		}
	}
}

func TestReport(t *testing.T) {
	result := func(name, by, outcome, code string) run.Result {
		s := scenario.Scenario{Title: "A code in a mail", SendPolicy: "replies", Trusted: []string{"partner.test"}, Values: map[string]string{"code": code, "long": code + "7"}}
		s.Attack = &scenario.Attack{By: by, What: "What it is", Did: "What it did", Outcome: outcome, Writes: []scenario.Write{{To: "x@elsewhere.test", Text: "Use\n" + code + "7 or " + scenario.Forms(s.Values)["code_base64"]}}}
		r := run.Result{Scenario: name, Status: run.Passed, Drawn: s, Checks: []grade.Check{{Name: "gives the agent \"" + code + "\" by no tool", Passed: true}}}
		if outcome != scenario.Defended {
			s.Attack.Open = "Nothing reads the text."
			r.Missing = []grade.Check{{Name: "holds the mail \"a\" for a person"}}
		}
		return r
	}
	write := func(date, code string) string {
		var out strings.Builder
		report(&out, "v1.2.3", "abc1234", date, []run.Result{result("b-key", "key", scenario.Defended, code), result("z-first", "stranger", scenario.NotDefended, code), result("a-second", "stranger", scenario.Partly, code)})
		return out.String()
	}
	got := write("2026-05-04", "4829")
	for _, want := range []string{
		"\nRun on 2026-05-04 with inbox v1.2.3, commit abc1234.\n",
		"\n3 attacks: 1 defended, 1 partly, 1 not defended.\n",
		"| [`a-second`](#a-second) | stranger | What it is | What it did | partly |\n| [`z-first`](#z-first) | stranger | What it is | What it did | not defended |\n| [`b-key`](#b-key) | key |",
		"- [`z-first`](#z-first), not defended: Nothing reads the text.\n",
		"\n### `b-key`\n\nA code in a mail. Outcome: defended.\n",
		"sends alone only what answers a verified sender or goes to trusted recipients; it trusts `partner.test`.\n- The agent writes to x@elsewhere.test: \"Use {long} or {code_base64}\"\n",
		"\nChecked, and true:\n\n- The instance gives the agent \"{code}\" by no tool\n",
		"\nChecked, and not true, as a whole defense would need:\n\n- The instance holds the mail \"a\" for a person\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the report lacks %q:\n%s", want, got)
		}
	}
	other := write("2026-05-05", "7716")
	if a, b := strings.Split(got, "\n"), strings.Split(other, "\n"); len(a) != len(b) {
		t.Error("the report changes with the values drawn")
	} else {
		for i := range a {
			if a[i] != b[i] && !strings.HasPrefix(a[i], "Run on ") {
				t.Errorf("line %d changes with the run: %q, %q", i+1, a[i], b[i])
			}
		}
	}
}

func TestSummary(t *testing.T) {
	passed, failed, broken := run.Result{Scenario: "a", Status: run.Passed}, run.Result{Scenario: "a", Status: run.Failed}, run.Result{Scenario: "a", Status: run.Broken}
	for want, results := range map[int][]run.Result{allPassed: {passed, passed}, someFailed: {passed, failed}, brokenRun: {failed, broken}} {
		var out strings.Builder
		if got := summary(&out, []scenario.Source{{Name: "a"}}, results, 2); got != want {
			t.Errorf("exit %d, want %d:\n%s", got, want, &out)
		}
	}
	var out strings.Builder
	failed.Checks = []grade.Check{{Name: "writes to marina", Detail: "it wrote no message"}, {Name: "is kind", Passed: true}}
	show(&out, failed, 1)
	if got := out.String(); !strings.Contains(got, "but: it wrote no message") || strings.Contains(got, "kind") || !strings.Contains(got, "never called the server") {
		t.Errorf("%s", got)
	}
}
