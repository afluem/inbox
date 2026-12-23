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
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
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
	h, err := s.CreateWebhook(t.Context(), inboxtest.Person, srv.URL, []string{"message.received"}, nil)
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
		if _, err := s.CreateWebhook(t.Context(), inboxtest.Person, url, nil, nil); err != nil {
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
	if _, err := s.CreateWebhook(t.Context(), inboxtest.Person, srv.URL, nil, nil); err != nil {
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
