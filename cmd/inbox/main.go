// Command inbox runs email inboxes for agents in one process.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/httpapi"
	"github.com/afluem/inbox/internal/sample"
	"github.com/afluem/inbox/samples"
)

var version = "dev"

// commands are the lines of the usage, by command.
var commands = [][2]string{
	{"serve", "inbox [serve]                 run the instance"},
	{"demo", "inbox demo [USE CASE ...]     run one full of sample mail on this machine, removed at the end"},
	{"reset-password", "inbox reset-password EMAIL    set a new password, read from standard input"},
	{"backup", "inbox backup FILE             write a .tar.gz with the database, the mail and the key"},
	{"healthcheck", "inbox healthcheck             ask the running instance whether it answers"},
	{"openapi", "inbox openapi                 print the OpenAPI document"},
	{"version", "inbox version                 print the version"},
	{"help", "inbox help                    print this"},
}

const variables = //nolint:gosec // G101: an example, not a password
`
Settings are environment variables, all optional:
  INBOX_HOSTNAME                the name of this server, such as inbox.example.com
  INBOX_RELAY_URL               the SMTP server that sends mail, smtp://user:password@host:587;
                                without it, a person chooses in the console
  INBOX_DATA_DIR                where everything is stored (data)
`

// usage answers what inbox help prints.
func usage() string {
	var b strings.Builder
	b.WriteString("inbox runs email inboxes for agents.\n\nUsage:\n")
	for _, c := range commands {
		b.WriteString("  " + c[1] + "\n")
		if c[0] == "demo" {
			b.WriteString("                                use cases: " + strings.Join(sample.Names(samples.Files), ", ") + "; all when none is named\n")
		}
	}
	return b.String() + variables + "\n" + httpapi.Docs(version) + "/configuration.md lists the others.\n"
}

// line answers how to call a command.
func line(command string) string {
	for _, c := range commands {
		if c[0] == command {
			return strings.TrimSpace(c[1][:30])
		}
	}
	return ""
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "inbox: "+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	command := "serve"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	asks := func(a string) bool { return a == "help" || a == "--help" || a == "-h" }
	if asks(command) || slices.ContainsFunc(args, asks) {
		fmt.Print(usage())
		return nil
	}
	if command == "demo" {
		return demo(ctx, os.Environ(), args)
	}
	if command == "--version" || command == "-v" {
		command = "version"
	}
	if line(command) == "" {
		return fmt.Errorf("no such command: %s; inbox help lists them", command)
	}
	takes := ""
	switch command {
	case "reset-password":
		takes = "the email address of an account"
	case "backup":
		takes = "a file"
	}
	switch {
	case takes == "" && len(args) > 0:
		return fmt.Errorf("%s takes no arguments: %s", command, line(command))
	case takes != "" && len(args) != 1:
		return fmt.Errorf("%s takes %s: %s", command, takes, line(command))
	}
	switch command {
	case "version":
		fmt.Println(version)
		return nil
	case "openapi":
		b, err := httpapi.Document("v1")
		if err != nil {
			return err
		}
		var out bytes.Buffer
		if err := json.Indent(&out, b, "", "  "); err != nil {
			return err
		}
		fmt.Println(strings.TrimSpace(out.String()))
		return nil
	}
	cfg, err := config.Load(os.Environ())
	if err != nil {
		return err
	}
	switch command {
	case "serve":
		return serve(ctx, cfg)
	case "reset-password":
		return resetPassword(ctx, cfg, args[0])
	case "backup":
		return backup(ctx, cfg, args[0])
	}
	return healthcheck(ctx, cfg)
}
