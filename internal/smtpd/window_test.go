package smtpd

import (
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
)

func TestWindow(t *testing.T) {
	start := time.Now()
	w := newWindow[string](time.Minute, 3)
	for n := range 3 {
		if w.full("a", start) {
			t.Errorf("full after %d", n)
		}
		w.add("a", start.Add(time.Duration(n)*time.Second))
	}
	if !w.full("a", start.Add(59*time.Second)) || w.full("b", start) || w.full("a", start.Add(time.Minute)) {
		t.Error("the window does not end with its minute")
	}
	w.add("a", start.Add(time.Minute))
	if w.seen["a"].n != 1 {
		t.Errorf("a new minute starts with %d", w.seen["a"].n)
	}
}

func TestWindowIsBounded(t *testing.T) {
	now := time.Now()
	w := newWindow[string](time.Minute, 3)
	for range 3 {
		w.add("busy", now)
	}
	for n := range 2 * maxCounted {
		w.add(fmt.Sprint(n), now)
		if len(w.seen) > maxCounted {
			t.Fatalf("it remembers %d", len(w.seen))
		}
		if n > maxCounted+100 {
			break
		}
	}
	if !w.full("busy", now) {
		t.Error("who did most is forgotten")
	}
	w.add("later", now.Add(time.Minute))
	if len(w.seen) != 1 {
		t.Errorf("%d are left when their time is over", len(w.seen))
	}
}

func TestLimitsOfANetwork(t *testing.T) {
	now := time.Now()
	l := newLimits()
	from := func(ip string) netip.Prefix { return networkOf(netip.MustParseAddr(ip)) }
	sent := 0
	for range 24 * 60 {
		for range 2 * perMinute {
			if l.sends(from("2001:db8:1:2::1"), now) {
				sent++
			}
		}
		now = now.Add(time.Minute - time.Second)
	}
	if sent != perDay {
		t.Errorf("a network sends %d in a day, want %d", sent, perDay)
	}
	if l.sends(from("2001:db8:1:2:3::9"), now) {
		t.Error("another address of the network has a quota of its own")
	}
	for _, other := range []string{"2001:db8:1:3::1", "192.0.2.1", "192.0.2.2"} {
		if !l.sends(from(other), now) {
			t.Errorf("%s has the quota of another network", other)
		}
	}
	if !l.sends(from("2001:db8:1:2::1"), now.Add(24*time.Hour)) {
		t.Error("a day later the network is still full")
	}
}

func TestWhoCounts(t *testing.T) {
	for _, tc := range []struct {
		hostname, ip string
		want         bool
	}{
		{"inbox.example", "192.0.2.1", true},
		{"inbox.example", "2001:db8::1", true},
		{"inbox.example", "127.0.0.1", true},
		{"inbox.example", "10.0.0.1", false},
		{config.Local, "127.0.0.1", false},
		{config.Local, "::1", false},
		{config.Local, "192.0.2.1", true},
	} {
		s := &session{backend: &backend{service: inboxtest.New(t, config.Config{Hostname: tc.hostname}, nil)}, ip: netip.MustParseAddr(tc.ip)}
		if got := s.counts(); got != tc.want {
			t.Errorf("%s at %s: %v", tc.ip, tc.hostname, got)
		}
	}
}

func TestInboxTakesTooMuch(t *testing.T) {
	s := inboxtest.New(t, config.Config{}, nil)
	for _, name := range []string{"agent", "other"} {
		if _, err := s.CreateInbox(t.Context(), inboxtest.Person, name, ""); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	s.Now = func() time.Time { return now }
	srv := New(s, nil, slog.New(slog.DiscardHandler))
	b, ok := srv.Backend.(*backend)
	if !ok {
		t.Fatalf("a %T", srv.Backend)
	}
	b.limits.inboxes.most = 2
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = srv.Serve(l)
		close(done)
	}()
	defer func() {
		_ = srv.Close()
		<-done
	}()
	sent := 0
	send := func(raw string, to ...string) string {
		c, err := smtp.Dial(l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return fmt.Sprint(c.SendMail("ana@example.com", to, strings.NewReader(raw)))
	}
	letter := func() string {
		sent++
		return fmt.Sprintf("From: ana@example.com\r\nMessage-ID: <%d@example.com>\r\n\r\nHello\r\n", sent)
	}
	same := letter()
	for range 3 {
		if got := send(same, "agent@inbox.example", "agent+tag@inbox.example"); got != "<nil>" {
			t.Fatalf("the same message again: %s", got)
		}
	}
	if got := send("Subject: no author\r\n\r\nHello\r\n", "agent@inbox.example"); !strings.Contains(got, "malformed") {
		t.Errorf("a message that is refused: %s", got)
	}
	if got := send(letter(), "agent@inbox.example"); got != "<nil>" {
		t.Errorf("the second message: %s", got)
	}
	if got := send(letter(), "agent@inbox.example"); !strings.Contains(got, "too many messages") {
		t.Errorf("the third message: %s", got)
	}
	if got := send(letter(), "other@inbox.example"); got != "<nil>" {
		t.Errorf("to another inbox: %s", got)
	}
	now = now.Add(24 * time.Hour)
	if got := send(letter(), "agent@inbox.example"); got != "<nil>" {
		t.Errorf("a day later: %s", got)
	}
}
