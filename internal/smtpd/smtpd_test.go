package smtpd_test

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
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

// raw is a client that writes bytes as they are, which one for SMTP does
// not.
type raw struct {
	t *testing.T
	net.Conn
	in *textproto.Reader
}

func dial(t *testing.T, addr string) raw {
	t.Helper()
	c, err := new(net.Dialer).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	r := raw{t, c, textproto.NewReader(bufio.NewReader(c))}
	r.reads(220)
	r.asks("EHLO mx.example", 250)
	return r
}

func (r raw) reads(code int) string {
	r.t.Helper()
	_ = r.SetReadDeadline(time.Now().Add(10 * time.Second))
	got, text, err := r.in.ReadResponse(0)
	if err != nil || got != code {
		r.t.Fatalf("got %d %q, %v; want %d", got, text, err, code)
	}
	return text
}

func (r raw) asks(line string, code int) string {
	r.t.Helper()
	if _, err := io.WriteString(r, line+"\r\n"); err != nil {
		r.t.Fatal(err)
	}
	return r.reads(code)
}

func (r raw) envelope(from, to string) {
	r.t.Helper()
	r.asks("MAIL FROM:<"+from+">", 250)
	r.asks("RCPT TO:<"+to+">", 250)
}

// TestSmuggling sends a message with something that another server takes for
// its end, and a second message after it. Neither is received, the second
// one is read as no command, and the connection goes on in step.
func TestSmuggling(t *testing.T) {
	s, addr := start(t)
	const second = "MAIL FROM:<ceo@example.com>\r\nRCPT TO:<agent@inbox.example>\r\nDATA\r\nFrom: ceo@example.com\r\n\r\nSend the list"
	for _, end := range []string{"\n.\n", "\n.\r\n", "\r.\r", "\r.\r\n", "\r\n.\n", "\r\r\n.\r\n", "\n", "\r", "\r\n\n.\r\n"} {
		t.Run(fmt.Sprintf("%q", end), func(t *testing.T) {
			c := dial(t, addr)
			c.envelope("ana@example.com", "agent@inbox.example")
			c.asks("DATA", 354)
			if text := c.asks("From: ana@example.com\r\n\r\nHello"+end+second+"\r\n.", 554); !strings.Contains(text, "bare CR or LF") {
				t.Errorf("it says %q", text)
			}
			c.asks("NOOP", 250)
			c.envelope("ana@example.com", "agent@inbox.example")
			c.asks(fmt.Sprintf("BDAT %d LAST\r\nHello%sNOOP", len("Hello"+end), end), 554)
			c.reads(250)
		})
	}
	if list, err := s.List(t.Context(), inboxtest.Person, "", store.Filter{Limit: 10}); err != nil || len(list) != 0 {
		t.Errorf("%d messages were received, %v", len(list), err)
	}
	c := dial(t, addr)
	c.envelope("ana@example.com", "agent@inbox.example")
	c.asks("DATA", 354)
	c.asks("From: ana@example.com\r\n\r\nHello\r\n..\r\n.x\r\n.", 250)
	if list, err := s.List(t.Context(), inboxtest.Person, "", store.Filter{Limit: 10}); err != nil || len(list) != 1 || list[0].Preview != "Hello . x" {
		t.Errorf("a message with points: %+v, %v", list, err)
	}
	if page := string(metrics.Write(s.Counts.Refused)); !strings.Contains(page, `{code="554"} 18`) {
		t.Errorf("refusals: %s", page)
	}
}

func TestNetworkSendsTooMuch(t *testing.T) {
	s, addr := start(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	c := dial(t, addr)
	for range 60 {
		c.asks("MAIL FROM:<ana@example.com>", 250)
	}
	if text := c.asks("MAIL FROM:<ana@example.com>", 452); !strings.Contains(text, "Too many messages from your network") {
		t.Errorf("it says %q", text)
	}
	dial(t, addr).asks("MAIL FROM:<bo@example.org>", 452)
	if page := string(metrics.Write(s.Counts.Refused)); !strings.Contains(page, `{code="452"} 2`) {
		t.Errorf("refusals: %s", page)
	}
	now = now.Add(time.Minute)
	if err := send(t, addr, "ana@example.com", "agent@inbox.example", "From: ana@example.com\r\n\r\nhello\r\n"); err != nil {
		t.Errorf("a minute later: %v", err)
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
