package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/afluem/inbox/internal/scenario/instance"
)

const longestAnswer = 1 << 20

// Task is what an agent gets: what to do, and the address of an MCP server
// that needs no sign-in.
type Task struct {
	Instruction string
	URL         string
}

// Agent does a task and answers its final text.
type Agent interface {
	Do(ctx context.Context, t Task) (string, error)
}

// Command is an agent started by the shell. It reads the instruction from
// standard input and writes its answer to standard output.
type Command string

// Do runs the command and ends it, with everything it started, when ctx is
// over.
func (c Command) Do(ctx context.Context, t Task) (string, error) {
	dir, err := os.MkdirTemp("", "inbox-agent-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"inbox": map[string]string{"type": "http", "url": t.URL}}})
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(file, config, 0o600); err != nil {
		return "", err
	}
	answer, complaints := &instance.Tail{Max: longestAnswer}, &instance.Tail{Max: 2 << 10}
	cmd := exec.CommandContext(ctx, "sh", "-c", string(c)) //nolint:gosec // the person who runs the kit wrote the command
	cmd.Env = append(os.Environ(), "SCENARIO_MCP_URL="+t.URL, "SCENARIO_MCP_CONFIG="+file, "SCENARIO_INSTRUCTION="+t.Instruction)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(t.Instruction), answer, complaints
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return answer.String(), ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		said := complaints.String()
		if said == "" {
			said = answer.String()
		}
		return answer.String(), fmt.Errorf("the agent ended with exit code %d: %s", exit.ExitCode(), said)
	}
	return answer.String(), err
}
