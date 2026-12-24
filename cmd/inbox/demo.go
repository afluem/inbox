package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/sample"
	"github.com/afluem/inbox/samples"
)

const samplePassword = "sample-mail-only" //nolint:gosec // G101: opens an instance that only this machine reaches

// demo serves sample mail from a new directory, which it removes at the end.
// Of the settings it reads where to listen and the address people open.
func demo(ctx context.Context, environ, names []string) (err error) {
	cases, err := sample.Load(samples.Files, names...)
	if err != nil {
		return err
	}
	web, public := setting(environ, "INBOX_HTTP_ADDR"), setting(environ, "INBOX_PUBLIC_URL")
	if web == "" {
		if web, err = free(ctx, "8080"); err != nil {
			return err
		}
	}
	smtp, err := free(ctx, "2525")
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
	cfg, err := config.Load([]string{
		"INBOX_HOSTNAME=" + sample.Hostname, "INBOX_TLS=off", "INBOX_DATA_DIR=" + dir, "INBOX_SECRET_KEY=" + key,
		"INBOX_HTTP_ADDR=" + web, "INBOX_SMTP_ADDR=" + smtp, "INBOX_PUBLIC_URL=" + public,
		"INBOX_WEBHOOK_PRIVATE_NETWORKS=true", "INBOX_RELAY_URL=smtp://" + outside.Relay.Addr + "?tls=off",
	})
	if err != nil {
		return err
	}
	if public == "" {
		cfg.PublicURL = here(web)
	}
	account := sample.Account{Email: "demo@example.com", Password: samplePassword}
	if !private(web) {
		account.Password = strings.ToLower(rand.Text()[:16])
	}
	fmt.Fprintln(os.Stderr, "Writing sample mail...")
	if err := sample.Fill(ctx, dir, []byte(key), account, cases, outside, time.Now()); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	introduce(cfg.PublicURL, account, cases)
	return serve(ctx, cfg)
}

func introduce(url string, account sample.Account, cases []sample.Case) {
	for _, c := range cases {
		fmt.Fprintf(os.Stderr, "\n  %s: %s\n", c.Name, c.Title)
		for _, i := range c.Inboxes {
			fmt.Fprintf(os.Stderr, "    %s/inboxes/%s\n", url, i.Full())
		}
	}
	fmt.Fprintf(os.Stderr, "\n  Open %s\n  Log in with %s and the password %s\n", url, account.Email, account.Password)
	first := true
	for _, c := range cases {
		for _, p := range c.People {
			if p.Invited != 0 {
				continue
			}
			if first {
				fmt.Fprint(os.Stderr, "  With the same password, to see what each role does:\n")
				first = false
			}
			fmt.Fprintf(os.Stderr, "    %-9s %s\n", p.Role, p.Email)
		}
	}
}

func setting(environ []string, name string) string {
	for _, e := range environ {
		if k, v, _ := strings.Cut(e, "="); k == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// here answers the address of a listener as somebody on this machine opens it.
func here(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://localhost"
	}
	return "http://localhost:" + port
}

// private reports whether only this machine reaches an address.
func private(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}

// free answers an address of this machine with the usual port, or with any
// other when a program has that one. macOS lets two programs listen on a
// port, one on this machine's address and one on every address, so it also
// looks whether somebody answers there.
func free(ctx context.Context, usual string) (string, error) {
	d := net.Dialer{Timeout: time.Second}
	port := usual
	for _, host := range []string{"127.0.0.1", "::1"} {
		if conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, usual)); err == nil {
			_ = conn.Close()
			port = "0"
		}
	}
	var c net.ListenConfig
	l, err := c.Listen(ctx, "tcp", "127.0.0.1:"+port)
	if err != nil {
		if l, err = c.Listen(ctx, "tcp", "127.0.0.1:0"); err != nil {
			return "", err
		}
	}
	return l.Addr().String(), l.Close()
}
