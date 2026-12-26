package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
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
	unknown := store.Reply{Recipient: "unknown@example.com", Code: 550, Enhanced: "5.1.1", Text: "no such user"}
	for _, tc := range []struct {
		name   string
		to     []string
		data   error
		status string
		detail string
		kind   string
		reply  store.Reply
	}{
		{"taken", []string{"ana@example.com"}, nil, store.Sent, "", store.KindHanded, store.Reply{Text: "OK: queued"}},
		{"one unknown", []string{"ana@example.com", "unknown@example.com"}, nil, store.Sent, "unknown@example.com: 550 5.1.1 no such user", store.KindHanded, unknown},
		{"all unknown", []string{"unknown@example.com"}, nil, store.Failed, "The server answered 550 5.1.1: no such user", store.KindFailed, store.Reply{Code: 550, Enhanced: "5.1.1", Text: "no such user"}},
		{"refused", []string{"ana@example.com"}, &smtp.SMTPError{Code: 554, EnhancedCode: smtp.EnhancedCode{5, 7, 1}, Message: "spam"}, store.Failed, "The server answered 554 5.7.1: spam", store.KindFailed, store.Reply{Code: 554, Enhanced: "5.7.1", Text: "spam"}},
		{"busy", []string{"ana@example.com"}, &smtp.SMTPError{Code: 451, Message: "later"}, store.Queued, "The server answered 451 4.0.0: later", store.KindDeferred, store.Reply{Code: 451, Enhanced: "4.0.0", Text: "later"}},
		{"inbox of the instance", []string{"other@inbox.example"}, nil, store.Sent, "", store.KindDelivered, store.Reply{}},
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
			if _, err := s.UpdateInbox(t.Context(), inboxtest.Person, "agent@inbox.example", inbox.Rules{SendPolicy: new(store.SendAnyone)}); err != nil {
				t.Fatal(err)
			}
			writer := inbox.Actor{Kind: inbox.Agent, ID: inboxtest.Agent, Name: "Claude", Access: store.AccessSend}
			m, err := s.Send(t.Context(), writer, inbox.Draft{Inbox: "agent@inbox.example", To: tc.to, Subject: "Hi", Text: "hello"})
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
			list, err := s.History(t.Context(), inboxtest.Person, m.ID)
			if err != nil || len(list) != 2 || list[0].Kind != store.KindWritten || list[1].Kind != tc.kind {
				t.Fatalf("the history is %+v, %v; want written and %s", list, err, tc.kind)
			}
			e := list[1].Evidence
			if e.Status != tc.status || e.Attempt != 1 || (tc.reply != store.Reply{} && (len(e.Replies) == 0 || e.Replies[0] != tc.reply)) {
				t.Errorf("%s with %+v, want the reply %+v", tc.kind, e, tc.reply)
			}
			if local := tc.name == "inbox of the instance"; local != (e.Through == "this instance") || !local && e.Through != r.Addr {
				t.Errorf("it went through %q", e.Through)
			}
			if (tc.kind == store.KindDeferred) != (e.NextAttemptAt != nil) || (tc.status == store.Sent) != (e.Reason == "") {
				t.Errorf("%s with the reason %q and the next attempt at %v", tc.kind, e.Reason, e.NextAttemptAt)
			}
			counted := map[string]string{store.Sent: "sent", store.Failed: "failed", store.Queued: "retry"}[tc.status]
			if page := string(metrics.Write(s.Counts.Deliveries, s.Counts.Delivery)); !strings.Contains(page, `{result="`+counted+`"} 1`) || !strings.Contains(page, "_seconds_count 1") {
				t.Errorf("not counted as %s:\n%s", counted, page)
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
	for range inbox.Retries {
		if event := settle(&m, transport.Result{}, down, now); event != "" || m.Status != store.Queued || !m.Next.After(now) {
			t.Fatalf("attempt %d: %s, next %v", m.Attempts, m.Status, m.Next)
		}
	}
	if event := settle(&m, transport.Result{}, down, now); event != inbox.EventFailed || m.Status != store.Failed {
		t.Errorf("after %d attempts: %s, %q", m.Attempts, m.Status, event)
	}
}

func TestSettlePartly(t *testing.T) {
	now := time.Now()
	later := &smtp.SMTPError{Code: 451, Message: "later"}
	m := store.Message{}
	settle(&m, transport.Result{Done: []string{"a@x", "b@x"}, Refused: []string{"b@x: 550 no such user"}}, later, now)
	if m.Status != store.Queued || len(m.Done) != 2 {
		t.Fatalf("after a partial delivery: %s, done %v", m.Status, m.Done)
	}
	m.Attempts = len(inbox.Retries)
	if event := settle(&m, transport.Result{}, later, now); event != inbox.EventSent || m.Status != store.Sent || m.Error != "b@x: 550 no such user; The server answered 451: later" {
		t.Errorf("at the end: %s %q, %q", m.Status, m.Error, event)
	}
}

func TestTokens(t *testing.T) {
	for reply, want := range map[string]string{
		"Ok 0100018f7a3b2c1d-1a2b3c4d-5e6f-7081-92a3-b4c5d6e7f809-000000": "0100018f7a3b2c1d-1a2b3c4d-5e6f-7081-92a3-b4c5d6e7f809-000000",
		"OK": "", "queued by the next server": "",
	} {
		if got := strings.Join(tokens(reply), " "); got != want {
			t.Errorf("%q: got %q, want %q", reply, got, want)
		}
	}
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

func TestSlowNoticeHoldsUpNoOther(t *testing.T) {
	srv, r := start(t)
	srv.slow = make(chan struct{})
	s := inboxtest.New(t, config.Config{Relay: r}, nil)
	if _, err := s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetNoticeAddress(t.Context(), inboxtest.Person, "slow@example.com"); err != nil {
		t.Fatal(err)
	}
	draft := inbox.Draft{Inbox: "agent@inbox.example", To: []string{"ana@example.com"}, Text: "x"}
	if _, err := s.Send(t.Context(), inbox.Actor{Kind: inbox.Agent, ID: "agt_test", Name: "Claude", Access: store.AccessSend}, draft); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Worker{Service: s, Log: slog.New(slog.DiscardHandler), Interval: time.Hour}.Run(ctx)
	}()
	for range 6 {
		m, err := s.Send(t.Context(), inboxtest.Person, draft)
		if err != nil {
			t.Fatal(err)
		}
		if m, err = s.Settled(t.Context(), inboxtest.Person, m.ID, 5*time.Second); err != nil || m.Status != store.Sent {
			t.Errorf("beside a slow notice: %s, %v", m.Status, err)
		}
	}
	select {
	case srv.slow <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Error("no notice was on its way")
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

func TestOnlyWhatWasWrittenLeaves(t *testing.T) {
	srv, r := start(t)
	s, w, m := queued(t, r, "ana@example.com")
	m.Review = &store.Review{SHA256: strings.Repeat("0", 64)}
	if err := w.attempt(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(t.Context(), inboxtest.Person, m.ID)
	if err != nil || got.Status != store.Failed || got.Error != inbox.ErrAltered.Error() || len(srv.to) != 0 {
		t.Errorf("a message with other bytes is %s %q after %d copies, %v", got.Status, got.Error, len(srv.to), err)
	}
}

func TestASuppressedAddressGetsNothingThatWaited(t *testing.T) {
	srv, r := start(t)
	s, w, m := queued(t, r, "gone@example.com")
	if _, err := s.Suppress(t.Context(), inboxtest.Person, "Gone@example.com", "She asked for no more"); err != nil {
		t.Fatal(err)
	}
	if err := w.attempt(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(t.Context(), inboxtest.Person, m.ID)
	if err != nil || got.Status != store.Failed || got.Error != "gone@example.com: This address gets no mail from here: an administrator added it" || len(srv.to) != 0 {
		t.Errorf("it is %s %q after %d copies, %v", got.Status, got.Error, len(srv.to), err)
	}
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
