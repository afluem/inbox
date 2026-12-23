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
	} {
		var out strings.Builder
		if code := command(t.Context(), strings.Fields(c.args), &out, &out); code != c.code || !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: exit %d\n%s", c.args, code, &out)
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
