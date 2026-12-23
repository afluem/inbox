package relay

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

type server struct {
	mu   sync.Mutex
	to   []string
	body string
	data error
	slow chan struct{}
}

func (s *server) NewSession(*smtp.Conn) (smtp.Session, error) { return s, nil }
func (*server) Reset()                                        {}
func (*server) Logout() error                                 { return nil }
func (*server) Mail(string, *smtp.MailOptions) error          { return nil }

func (s *server) Rcpt(to string, _ *smtp.RcptOptions) error {
	if strings.HasPrefix(to, "unknown") {
		return &smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "no such user"}
	}
	if strings.HasPrefix(to, "slow") {
		<-s.slow
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.to = append(s.to, to)
	return nil
}

func (s *server) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body = string(b)
	if err != nil {
		return err
	}
	return s.data
}

func start(t *testing.T) (*server, *config.Relay) {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{}
	srv := smtp.NewServer(s)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	t.Cleanup(func() {
		_ = srv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return s, &config.Relay{Addr: l.Addr().String(), Host: "127.0.0.1", Plain: true}
}

func TestSend(t *testing.T) {
	for _, tc := range []struct {
		name   string
		to     []string
		data   error
		status string
		detail string
	}{
		{"taken", []string{"ana@example.com"}, nil, store.Sent, ""},
		{"one unknown", []string{"ana@example.com", "unknown@example.com"}, nil, store.Sent, "unknown@example.com: 550 no such user"},
		{"all unknown", []string{"unknown@example.com"}, nil, store.Failed, "The relay answered 550: no such user"},
		{"refused", []string{"ana@example.com"}, &smtp.SMTPError{Code: 554, Message: "spam"}, store.Failed, "The relay answered 554: spam"},
		{"busy", []string{"ana@example.com"}, &smtp.SMTPError{Code: 451, Message: "later"}, store.Queued, "The relay answered 451: later"},
		{"inbox of the instance", []string{"other@inbox.example"}, nil, store.Sent, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, r := start(t)
			srv.data = tc.data
			s := inboxtest.New(t, config.Config{Relay: r}, nil)
			for _, a := range []string{"agent", "other"} {
				if _, err := s.CreateInbox(t.Context(), inboxtest.Person, a, ""); err != nil {
					t.Fatal(err)
				}
			}
			m, err := s.Send(t.Context(), inboxtest.Person, inbox.Draft{Inbox: "agent@inbox.example", To: tc.to, Subject: "Hi", Text: "hello"})
			if err != nil {
				t.Fatal(err)
			}
			w := Worker{Service: s, Log: slog.New(slog.DiscardHandler), Interval: time.Hour}
			due, err := w.claim(t.Context(), atOnce)
			if err != nil || len(due) != 1 {
				t.Fatalf("claimed %d, %v", len(due), err)
			}
			if err := w.attempt(t.Context(), due[0]); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(t.Context(), inboxtest.Person, m.ID)
			if err != nil || got.Status != tc.status || got.Error != tc.detail || got.Attempts != 1 {
				t.Errorf("got %s %q after %d attempts, %v; want %s %q", got.Status, got.Error, got.Attempts, err, tc.status, tc.detail)
			}
			if tc.name == "taken" && (!strings.Contains(srv.body, "Message-Id: <"+m.HeaderID+">") || strings.Contains(srv.body, "Bcc")) {
				t.Errorf("the relay got %s", srv.body)
			}
			if tc.name == "inbox of the instance" {
				list, err := s.List(t.Context(), inboxtest.Person, "other@inbox.example", store.Filter{Limit: 1})
				if err != nil || len(list) != 1 || list[0].Authentication.Result != "pass" || !list[0].Automatic {
					t.Errorf("the other inbox has %+v, %v", list, err)
				}
			}
		})
	}
}

func TestSettleGivesUp(t *testing.T) {
	m, now := store.Message{}, time.Now()
	down := errors.New("connection refused")
	for range retries {
		if event := settle(&m, nil, down, now); event != "" || m.Status != store.Queued || !m.Next.After(now) {
			t.Fatalf("attempt %d: %s, next %v", m.Attempts, m.Status, m.Next)
		}
	}
	if event := settle(&m, nil, down, now); event != inbox.EventFailed || m.Status != store.Failed {
		t.Errorf("after %d attempts: %s, %q", m.Attempts, m.Status, event)
	}
}

func TestPasswordNeedsTLS(t *testing.T) {
	_, r := start(t)
	r.Username, r.Host = "user", "relay.example.com"
	if _, err := submit(t.Context(), *r, "x", "a@x", []string{"b@x"}, strings.NewReader("")); err == nil || !strings.Contains(err.Error(), "tls=off") {
		t.Errorf("tls=off with a password: %v", err)
	}
	r.Plain = false
	if _, err := submit(t.Context(), *r, "x", "a@x", []string{"b@x"}, strings.NewReader("")); err == nil {
		t.Error("a relay without STARTTLS took the message")
	}
}

func TestSubmitEncrypted(t *testing.T) {
	web := httptest.NewUnstartedServer(nil)
	web.StartTLS()
	defer web.Close()
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())
	for _, implicit := range []bool{false, true} {
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		s := &server{}
		srv := smtp.NewServer(authenticated{s})
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: web.TLS.Certificates}
		addr := l.Addr().String()
		if implicit {
			l = tls.NewListener(l, srv.TLSConfig)
		}
		done := make(chan error, 1)
		go func() { done <- srv.Serve(l) }()
		r := config.Relay{Addr: addr, Host: "example.com", Username: "user", Password: "right", Implicit: implicit, Roots: roots}
		if _, err := submit(t.Context(), r, "inbox.example", "a@inbox.example", []string{"b@example.com"}, strings.NewReader("Subject: x\r\n\r\nhi\r\n")); err != nil || !strings.Contains(s.body, "hi") {
			t.Errorf("implicit=%v: %v, body %q", implicit, err, s.body)
		}
		r.Password = "wrong"
		if _, err := submit(t.Context(), r, "inbox.example", "a@inbox.example", []string{"b@example.com"}, strings.NewReader("")); err == nil || !strings.Contains(err.Error(), "INBOX_RELAY_URL") {
			t.Errorf("implicit=%v with a wrong password: %v", implicit, err)
		}
		r.Roots = nil
		if _, err := submit(t.Context(), r, "inbox.example", "a@inbox.example", []string{"b@example.com"}, strings.NewReader("")); err == nil {
			t.Errorf("implicit=%v: took a certificate nobody trusts", implicit)
		}
		_ = srv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

type authenticated struct{ *server }

func (a authenticated) NewSession(*smtp.Conn) (smtp.Session, error) { return login(a), nil }

type login struct{ *server }

func (login) AuthMechanisms() []string { return []string{sasl.Plain} }

func (login) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, password string) error {
		if user != "user" || password != "right" {
			return smtp.ErrAuthFailed
		}
		return nil
	}), nil
}

func TestSlowMessageHoldsUpNoOther(t *testing.T) {
	srv, r := start(t)
	srv.slow = make(chan struct{})
	s := inboxtest.New(t, config.Config{Relay: r}, nil)
	if _, err := s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	send := func(to string) string {
		m, err := s.Send(t.Context(), inboxtest.Person, inbox.Draft{Inbox: "agent@inbox.example", To: []string{to}, Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	stuck := send("slow@example.com")
	go func() {
		done <- Worker{Service: s, Log: slog.New(slog.DiscardHandler), Interval: time.Hour}.Run(ctx)
	}()
	for range 6 {
		if m, err := s.Settled(t.Context(), inboxtest.Person, send("ana@example.com"), 5*time.Second); err != nil || m.Status != store.Sent {
			t.Errorf("beside a slow message: %s, %v", m.Status, err)
		}
	}
	if m, err := s.Get(t.Context(), inboxtest.Person, stuck); err != nil || m.Status != store.Sending {
		t.Errorf("the slow message is %s, %v", m.Status, err)
	}
	close(srv.slow)
	if m, err := s.Settled(t.Context(), inboxtest.Person, stuck, 5*time.Second); err != nil || m.Status != store.Sent {
		t.Errorf("the slow message ends %s, %v", m.Status, err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestRunEnds(t *testing.T) {
	s := inboxtest.New(t, config.Config{}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Worker{Service: s, Log: slog.New(slog.DiscardHandler), Interval: time.Hour}.Run(ctx)
	}()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the worker did not end")
	}
}

// broken makes the database refuse the result of a sent message until the
// answer is called.
func broken(t *testing.T, s *inbox.Service) func() {
	t.Helper()
	run := func(query string) {
		t.Helper()
		err := s.DB.Write(t.Context(), func(q store.Q) error { _, err := q.ExecContext(t.Context(), query); return err })
		if err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE TRIGGER full BEFORE UPDATE ON messages WHEN NEW.status = 'sent' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	return func() { run("DROP TRIGGER full") }
}

func queued(t *testing.T, r *config.Relay, to string) (*inbox.Service, Worker, store.Message) {
	t.Helper()
	s := inboxtest.New(t, config.Config{Relay: r}, nil)
	if _, err := s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), inboxtest.Person, inbox.Draft{Inbox: "agent@inbox.example", To: []string{to}, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	w := Worker{Service: s, Log: slog.New(slog.DiscardHandler), Interval: time.Millisecond}
	due, err := w.claim(t.Context(), 1)
	if err != nil || len(due) != 1 {
		t.Fatalf("claimed %d, %v", len(due), err)
	}
	return s, w, due[0]
}

func TestResultIsStoredOnceTheDatabaseTakesIt(t *testing.T) {
	srv, r := start(t)
	s, w, m := queued(t, r, "ana@example.com")
	repair := broken(t, s)
	done := make(chan error, 1)
	go func() { done <- w.attempt(t.Context(), m) }()
	select {
	case err := <-done:
		t.Fatalf("the attempt ended without its result: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	repair()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(t.Context(), inboxtest.Person, m.ID)
	if err != nil || got.Status != store.Sent || len(srv.to) != 1 {
		t.Errorf("the message is %s after %d copies, %v", got.Status, len(srv.to), err)
	}
}

func TestEndWaitsForTheRelay(t *testing.T) {
	srv, r := start(t)
	srv.slow = make(chan struct{})
	s, w, m := queued(t, r, "slow@example.com")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.attempt(ctx, m) }()
	srv.slow <- struct{}{}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(t.Context(), inboxtest.Person, m.ID); err != nil || got.Status != store.Sent {
		t.Errorf("the message is %s, %v; want sent", got.Status, err)
	}
}

func TestDeletedWhileSending(t *testing.T) {
	srv, r := start(t)
	srv.slow = make(chan struct{})
	s, w, m := queued(t, r, "slow@example.com")
	done := make(chan error, 1)
	go func() { done <- w.attempt(t.Context(), m) }()
	if err := s.DeleteInbox(t.Context(), inboxtest.Person, "agent@inbox.example"); err != nil {
		t.Fatal(err)
	}
	close(srv.slow)
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the attempt goes on for a message that is gone")
	}
}
