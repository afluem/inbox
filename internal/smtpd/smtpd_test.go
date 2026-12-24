package smtpd_test

import (
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/smtpd"
	"github.com/afluem/inbox/internal/store"
)

func start(t *testing.T) (*inbox.Service, string) {
	t.Helper()
	s := inboxtest.New(t, config.Config{MaxMessageBytes: 2000}, inboxtest.Zone{"example.com": "v=spf1 ip4:127.0.0.1 -all", "_dmarc.example.com": "v=DMARC1; p=reject"})
	if _, err := s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := smtpd.New(s, &tls.Config{MinVersion: tls.VersionTLS12}, slog.New(slog.DiscardHandler))
	done := make(chan error, 1)
	go func() { done <- srv.Serve(smtpd.Limit(l)) }()
	t.Cleanup(func() {
		_ = srv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return s, l.Addr().String()
}

func send(t *testing.T, addr, from, to, raw string) error {
	t.Helper()
	c, err := smtp.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.SendMail(from, []string{to}, strings.NewReader(raw))
}

func status(err error) int {
	var reply *smtp.SMTPError
	if errors.As(err, &reply) {
		return reply.Code
	}
	return 0
}

func TestReceive(t *testing.T) {
	s, addr := start(t)
	for _, tc := range []struct {
		name, from, to, raw string
		code                int
	}{
		{"an inbox", "ana@example.com", "agent@inbox.example", "From: ana@example.com\r\nSubject: Hi\r\n\r\nhello\r\n", 0},
		{"a tag", "ana@example.com", "Agent+x@Inbox.Example", "From: ana@example.com\r\nSubject: Tag\r\n\r\nhello\r\n", 0},
		{"no such inbox", "ana@example.com", "nobody@inbox.example", "From: ana@example.com\r\n\r\nx\r\n", 550},
		{"another server", "ana@example.com", "x@example.org", "From: ana@example.com\r\n\r\nx\r\n", 550},
		{"too large", "ana@example.com", "agent@inbox.example", "From: ana@example.com\r\n\r\n" + strings.Repeat("x\r\n", 1000), 552},
		{"two authors", "ana@example.com", "agent@inbox.example", "From: ana@example.com\r\nFrom: b@example.com\r\n\r\nx\r\n", 554},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := send(t, addr, tc.from, tc.to, tc.raw); status(err) != tc.code || (tc.code == 0 && err != nil) {
				t.Errorf("got %v, want %d", err, tc.code)
			}
		})
	}
	list, err := s.List(t.Context(), inboxtest.Person, "", store.Filter{Limit: 10})
	if err != nil || len(list) != 2 {
		t.Fatalf("%d messages, %v; want 2", len(list), err)
	}
	if a := list[0].Authentication; a.SPF != "pass" || a.Result != "pass" {
		t.Errorf("authentication: %+v", a)
	}
	page := string(metrics.Write(s.Counts.Received, s.Counts.Refused))
	for _, line := range []string{`{status="received"} 2`, `{code="550"} 2`, `{code="552"} 1`, `{code="554"} 1`, `{code="451"} 0`} {
		if !strings.Contains(page, line) {
			t.Errorf("no %s in\n%s", line, page)
		}
	}
}

func TestLimit(t *testing.T) {
	_, addr := start(t)
	var open []net.Conn
	dial := func() (string, error) {
		c, err := new(net.Dialer).DialContext(t.Context(), "tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 3)
		_, err = c.Read(b)
		return string(b), err
	}
	for n := range 10 {
		if got, err := dial(); got != "220" {
			t.Fatalf("connection %d: %q, %v", n, got, err)
		}
	}
	if got, err := dial(); err == nil {
		t.Errorf("connection 11 got %q", got)
	}
	_ = open[0].Close()
	for range 50 {
		if got, _ := dial(); got == "220" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, c := range open {
		_ = c.Close()
	}
}
