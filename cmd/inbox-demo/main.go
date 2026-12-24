// Command inbox-demo runs an instance with sample mail on this machine. No
// message leaves it, and its data is removed at the end.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/afluem/inbox/internal/sample"
	"github.com/afluem/inbox/samples"
)

// account opens an instance that only this machine reaches.
var account = sample.Account{Email: "demo@example.com", Password: "sample-mail-only"} //nolint:gosec // G101: printed on every start

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "inbox-demo: "+err.Error())
		os.Exit(1)
	}
}

func run() (err error) {
	server := flag.String("server", "inbox", "the inbox program to run")
	port := flag.String("port", "", "the port of the console (8080, or a free one)")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), "Usage: inbox-demo [flags] [use case ...]\n\nRuns an instance with sample mail. Without a use case it has all of samples/.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cases, err := sample.Load(samples.Files, flag.Args()...)
	if err != nil {
		return err
	}
	web, err := free(ctx, *port, "8080")
	if err != nil {
		return err
	}
	smtp, err := free(ctx, "", "2525")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "inbox-demo-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	outside, err := sample.NewOutside(ctx, cases)
	if err != nil {
		return err
	}
	defer outside.Close()
	key := rand.Text() + rand.Text()
	if err := sample.Fill(ctx, dir, []byte(key), account, cases, outside, time.Now()); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	url := "http://localhost:" + web
	for _, c := range cases {
		fmt.Fprintf(os.Stderr, "\n  %s: %s\n", c.Name, c.Title)
		for _, i := range c.Inboxes {
			fmt.Fprintf(os.Stderr, "    %s/inboxes/%s\n", url, i.Full())
		}
	}
	fmt.Fprintf(os.Stderr, "\n  Log in with %s and the password %s\n", account.Email, account.Password)
	fmt.Fprint(os.Stderr, "  With the same password, to see what each role does:\n")
	for _, c := range cases {
		for _, p := range c.People {
			if p.Invited == 0 {
				fmt.Fprintf(os.Stderr, "    %-9s %s\n", p.Role, p.Email)
			}
		}
	}

	cmd := exec.CommandContext(ctx, *server) //nolint:gosec // G204: the person names the program
	cmd.Env = append(others(os.Environ()),
		"INBOX_HOSTNAME="+sample.Hostname, "INBOX_TLS=off", "INBOX_DATA_DIR="+dir, "INBOX_SECRET_KEY="+key, "INBOX_PUBLIC_URL="+url,
		"INBOX_HTTP_ADDR=127.0.0.1:"+web, "INBOX_SMTP_ADDR=127.0.0.1:"+smtp, "INBOX_WEBHOOK_PRIVATE_NETWORKS=true", "INBOX_RELAY_URL=smtp://"+outside.Relay.Addr+"?tls=off")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("%s: %w", *server, err)
	}
	return nil
}

// free answers the port asked for, or without one the usual port, or any
// other when a program has that one. macOS lets two programs listen on a
// port, one on this machine's address and one on every address, so it also
// looks whether somebody answers there.
func free(ctx context.Context, asked, usual string) (string, error) {
	var c net.ListenConfig
	d := net.Dialer{Timeout: time.Second}
	try := func(port string) (string, error) {
		for _, host := range []string{"127.0.0.1", "::1"} {
			if conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port)); err == nil {
				_ = conn.Close()
				return "", fmt.Errorf("another program has port %s", port)
			}
		}
		l, err := c.Listen(ctx, "tcp", "127.0.0.1:"+port)
		if err != nil {
			return "", err
		}
		defer l.Close()
		_, got, err := net.SplitHostPort(l.Addr().String())
		return got, err
	}
	if asked != "" {
		return try(asked)
	}
	if got, err := try(usual); err == nil {
		return got, nil
	}
	return try("0")
}

func others(env []string) []string {
	var out []string
	for _, e := range env {
		if !strings.HasPrefix(e, "INBOX_") {
			out = append(out, e)
		}
	}
	return out
}
