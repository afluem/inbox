// Command inbox runs email inboxes for agents in one process.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/httpapi"
)

var version = "dev"

const usage = //nolint:gosec // G101: an example, not a password
`inbox runs email inboxes for agents.

Usage:
  inbox [serve]                 run the instance
  inbox demo [USE CASE ...]     run one full of sample mail on this machine, removed at the end
  inbox reset-password EMAIL    set a new password, read from standard input
  inbox backup FILE             write a .tar.gz with the database, the mail and the key
  inbox healthcheck             ask the running instance whether it answers
  inbox openapi                 print the OpenAPI document
  inbox version                 print the version

Settings are environment variables, all optional:
  INBOX_HOSTNAME                the name of this server, such as inbox.example.com
  INBOX_RELAY_URL               the SMTP server that sends mail, smtp://user:password@host:587;
                                without it, a person chooses in the console
  INBOX_DATA_DIR                where everything is stored (data)

docs/configuration.md lists the others.
`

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
	if command == "demo" {
		return demo(ctx, os.Environ(), args)
	}
	arguments := map[string]int{"reset-password": 1, "backup": 1}
	if len(args) != arguments[command] {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("wrong arguments")
	}
	switch command {
	case "version", "--version":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		fmt.Print(usage)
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
	case "healthcheck":
		return healthcheck(ctx, cfg)
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("no such command: %s", command)
}
