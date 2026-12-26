package webhook

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/store"
)

// The vector is the one of the Standard Webhooks reference libraries.
func TestSign(t *testing.T) {
	got, err := Sign("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, []byte(`{"test": 2432232314}`))
	if want := "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="; err != nil || got != want {
		t.Errorf("got %s, %v; want %s", got, err, want)
	}
}

func TestDeliver(t *testing.T) {
	answer := http.StatusOK
	var got *http.Request
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, body = r, string(b)
		w.WriteHeader(answer)
	}))
	defer srv.Close()
	s := inboxtest.New(t, config.Config{PrivateWebhooks: true}, nil)
	i, err := s.CreateInbox(t.Context(), inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.CreateWebhook(t.Context(), inboxtest.Person, inbox.NewWebhook{URL: srv.URL, Events: []string{"message.received"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendTest(t.Context(), inboxtest.Person, i.ID); err != nil {
		t.Fatal(err)
	}
	w := Worker{Service: s, Client: Client(true), Log: slog.New(slog.DiscardHandler)}
	if n := round(t, w); n != 1 {
		t.Fatalf("sent %d", n)
	}
	at, _ := strconv.ParseInt(got.Header.Get("webhook-timestamp"), 10, 64)
	want, _ := Sign(s.WebhookSecret(h.ID), got.Header.Get("webhook-id"), at, []byte(body))
	if got.Header.Get("webhook-signature") != want || !strings.Contains(body, `"type":"message.received"`) || !strings.Contains(body, "verification code") {
		t.Errorf("got %v %s", got.Header, body)
	}
	last := func() store.Webhook {
		list, err := s.Webhooks(t.Context(), inboxtest.Person)
		if err != nil {
			t.Fatal(err)
		}
		return list[0]
	}
	if l := last().Last; l.State != "delivered" || l.ResponseCode != 200 {
		t.Errorf("recorded %+v", l)
	}
	answer = http.StatusInternalServerError
	if err := s.TestWebhook(t.Context(), inboxtest.Person, h.ID); err != nil {
		t.Fatal(err)
	}
	round(t, w)
	if l := last().Last; l.State != "queued" || l.Error != "the endpoint answered 500" {
		t.Errorf("recorded %+v", l)
	}
	for range retries {
		s.Now = func() time.Time { return time.Now().Add(72 * time.Hour) }
		now := s.Now()
		d := *last().Last
		d.Next = now
		if err := s.DB.Write(t.Context(), func(q store.Q) error { return store.SaveDelivery(t.Context(), q, d) }); err != nil {
			t.Fatal(err)
		}
		round(t, w)
	}
	if h := last(); h.Last.State != "failed" || h.DisabledReason != "An event failed for 34 hours" {
		t.Errorf("after the last try: %q %+v", h.DisabledReason, h.Last)
	}
	page := string(metrics.Write(s.Counts.Webhooks))
	for _, line := range []string{`{result="sent"} 1`, `{result="retry"} 6`, `{result="failed"} 1`} {
		if !strings.Contains(page, line) {
			t.Errorf("no %s in\n%s", line, page)
		}
	}
}

func TestOriginalsFollowTheWebhook(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, string(b))
	}))
	defer srv.Close()
	s := inboxtest.New(t, config.Config{PrivateWebhooks: true}, nil)
	i, err := s.CreateInbox(t.Context(), inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateInbox(t.Context(), inboxtest.Person, i.ID, inbox.Rules{Redactions: &store.Redactions{Patterns: []string{"receives mail"}}}); err != nil {
		t.Fatal(err)
	}
	h, err := s.CreateWebhook(t.Context(), inboxtest.Person, inbox.NewWebhook{URL: srv.URL, Events: []string{"message.received"}})
	if err != nil {
		t.Fatal(err)
	}
	w := Worker{Service: s, Client: Client(true), Log: slog.New(slog.DiscardHandler)}
	for _, tc := range []struct {
		name              string
		queued, delivered bool
		want              string
	}{
		{"by default", false, false, "This inbox [text removed]."},
		{"with originals", true, true, "This inbox receives mail."},
		{"with originals turned off since", true, false, "This inbox [text removed]."},
		{"with originals turned on since", false, true, "This inbox [text removed]."},
	} {
		set := func(originals bool) {
			t.Helper()
			if _, err := s.UpdateWebhook(t.Context(), inboxtest.Person, h.ID, inbox.WebhookChanges{Originals: &originals}); err != nil {
				t.Fatal(err)
			}
		}
		got = nil
		set(tc.queued)
		if _, err := s.SendTest(t.Context(), inboxtest.Person, i.ID); err != nil {
			t.Fatal(err)
		}
		set(tc.delivered)
		if round(t, w); len(got) != 1 || !strings.Contains(got[0], tc.want) || strings.Contains(got[0], `"redacted":["custom"]`) != strings.Contains(tc.want, "removed") {
			t.Errorf("%s it gets %s", tc.name, got)
		}
	}
}

func TestStoppedWebhookKeepsItsEvents(t *testing.T) {
	var answer, calls atomic.Int32
	answer.Store(http.StatusServiceUnavailable)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(int(answer.Load()))
	}))
	defer srv.Close()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PrivateWebhooks: true}, nil)
	now := time.Now().Truncate(time.Millisecond)
	s.Now = func() time.Time { return now }
	i, err := s.CreateInbox(ctx, inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.CreateWebhook(ctx, inboxtest.Person, inbox.NewWebhook{URL: srv.URL, Events: []string{"message.received"}})
	if err != nil {
		t.Fatal(err)
	}
	event := func() {
		t.Helper()
		if _, err := s.SendTest(ctx, inboxtest.Person, i.ID); err != nil {
			t.Fatal(err)
		}
	}
	hook := func() store.Webhook {
		t.Helper()
		list, err := s.Webhooks(ctx, inboxtest.Person)
		if err != nil {
			t.Fatal(err)
		}
		return list[0]
	}
	queued := func() (n int) {
		t.Helper()
		if err := s.DB.Read().QueryRowContext(ctx, "SELECT COUNT(*) FROM webhook_deliveries WHERE state = 'queued'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	event()
	now = now.Add(time.Second)
	event()
	w := Worker{Service: s, Client: Client(true), Log: slog.New(slog.DiscardHandler)}
	if n := round(t, w); n != 2 {
		t.Fatalf("sent %d events", n)
	}
	first, err := store.DueDeliveries(ctx, s.DB.Read(), now.Add(time.Hour), 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("due %+v, %v", first, err)
	}
	for n := range retries {
		d := first[0]
		d.Attempts, d.Next = n+1, now
		if err := s.DB.Write(ctx, func(q store.Q) error { return store.SaveDelivery(ctx, q, d) }); err != nil {
			t.Fatal(err)
		}
		if sent := round(t, w); sent != 1 {
			t.Fatalf("try %d sent %d events", n+2, sent)
		}
	}
	got := hook()
	if got.DisabledReason != "An event failed for 34 hours" || got.DisabledError != "the endpoint answered 503" || got.DisabledTries != len(retries)+1 || !got.DisabledAt.Equal(now) || got.Waiting != 1 {
		t.Errorf("stopped: %q %q after %d tries at %v, %d events wait", got.DisabledReason, got.DisabledError, got.DisabledTries, got.DisabledAt, got.Waiting)
	}
	log, err := s.Activity(ctx, inboxtest.Person, "", 0, 1)
	if want := (store.Activity{ActorKind: inbox.System, ActorName: "instance", Action: "webhook.stopped", Subject: srv.URL, Detail: "An event failed for 34 hours: the endpoint answered 503"}); err != nil || len(log) != 1 || log[0].ActorKind != want.ActorKind || log[0].ActorName != want.ActorName || log[0].Action != want.Action || log[0].Subject != want.Subject || log[0].Detail != want.Detail {
		t.Errorf("activity %+v, %v; want %+v", log, err, want)
	}
	now = now.Add(48 * time.Hour)
	event()
	if n, sent := queued(), round(t, w); n != 1 || sent != 0 {
		t.Errorf("while it is off %d events wait and %d went out", n, sent)
	}
	answer.Store(http.StatusOK)
	before := calls.Load()
	if on, err := s.UpdateWebhook(ctx, inboxtest.Person, h.ID, inbox.WebhookChanges{Enabled: new(true)}); err != nil || on.DisabledReason != "" || on.DisabledError != "" || on.DisabledTries != 0 || !on.DisabledAt.IsZero() || on.Waiting != 0 {
		t.Fatalf("turned on: %+v, %v", on, err)
	}
	if sent := round(t, w); sent != 1 || calls.Load() != before+1 {
		t.Errorf("turned on, %d events went out in %d requests", sent, calls.Load()-before)
	}
	if got := hook(); got.Last.State != "delivered" || got.Last.Attempts != 1 || got.Waiting != 0 || queued() != 0 {
		t.Errorf("after it is on: %+v, %d wait", got.Last, got.Waiting)
	}
	event()
	if off, err := s.UpdateWebhook(ctx, inboxtest.Person, h.ID, inbox.WebhookChanges{Enabled: new(false)}); err != nil || off.DisabledReason != "Turned off" || off.DisabledError != "" || !off.DisabledAt.Equal(now) {
		t.Fatalf("turned off: %+v, %v", off, err)
	}
	for _, tc := range []struct {
		after time.Duration
		want  int
	}{{store.KeptDeliveries - time.Hour, 1}, {store.KeptDeliveries + time.Hour, 0}} {
		if err := s.DB.Write(ctx, func(q store.Q) error { return store.Expire(ctx, q, now.Add(tc.after)) }); err != nil {
			t.Fatal(err)
		}
		if got := hook(); got.Waiting != tc.want || queued() != tc.want {
			t.Errorf("%v after the event %d wait, want %d", tc.after, got.Waiting, tc.want)
		}
	}
}

func round(t *testing.T, w Worker) int {
	t.Helper()
	due, err := store.DueDeliveries(t.Context(), w.Service.DB.Read(), w.Service.Now(), perEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if err := w.deliver(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	return len(due)
}

func TestSlowEndpointHoldsUpNoOther(t *testing.T) {
	slow, most, now := make(chan struct{}), 0, 0
	var mu sync.Mutex
	stuck := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		<-slow
		mu.Lock()
		now--
		mu.Unlock()
	}))
	defer stuck.Close()
	got := make(chan struct{}, 100)
	quick := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got <- struct{}{} }))
	defer quick.Close()
	s := inboxtest.New(t, config.Config{PrivateWebhooks: true}, nil)
	i, err := s.CreateInbox(t.Context(), inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{stuck.URL, quick.URL} {
		if _, err := s.CreateWebhook(t.Context(), inboxtest.Person, inbox.NewWebhook{URL: url}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Worker{Service: s, Client: Client(true), Log: slog.New(slog.DiscardHandler), Interval: time.Hour}.Run(ctx)
	}()
	const events = 40
	for range events {
		if _, err := s.SendTest(t.Context(), inboxtest.Person, i.ID); err != nil {
			t.Fatal(err)
		}
	}
	for n := range events {
		select {
		case <-got:
		case <-time.After(5 * time.Second):
			t.Fatalf("the quick endpoint got %d of %d events", n, events)
		}
	}
	close(slow)
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if most != perEndpoint {
		t.Errorf("the slow endpoint got %d at once, want %d", most, perEndpoint)
	}
}

func TestClientRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	s := inboxtest.New(t, config.Config{}, nil)
	w := Worker{Service: s, Client: Client(false)}
	if _, err := w.post(t.Context(), srv.URL, "whsec_", "x", nil); err == nil || err.Error() != errPrivate.Error() {
		t.Errorf("got %v, want %v", err, errPrivate)
	}
}

func TestFailedWriteDoesNotRepeatAnEvent(t *testing.T) {
	got := make(chan struct{}, 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got <- struct{}{} }))
	defer srv.Close()
	s := inboxtest.New(t, config.Config{PrivateWebhooks: true}, nil)
	i, err := s.CreateInbox(t.Context(), inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWebhook(t.Context(), inboxtest.Person, inbox.NewWebhook{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendTest(t.Context(), inboxtest.Person, i.ID); err != nil {
		t.Fatal(err)
	}
	err = s.DB.Write(t.Context(), func(q store.Q) error {
		_, err := q.ExecContext(t.Context(), "CREATE TRIGGER full BEFORE UPDATE ON webhook_deliveries BEGIN SELECT RAISE(ABORT, 'disk full'); END")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Worker{Service: s, Client: Client(true), Log: slog.New(slog.DiscardHandler), Interval: time.Hour}.Run(ctx)
	}()
	<-got
	time.Sleep(200 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if n := len(got); n != 0 {
		t.Errorf("the endpoint got the event %d more times", n)
	}
}
