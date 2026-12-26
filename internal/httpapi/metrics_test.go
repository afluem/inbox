package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

func TestMetrics(t *testing.T) {
	t.Parallel()
	const key = "0123456789abcdef0123456789abcdef"
	if off := start(t); off.ask(http.DefaultClient, "GET", "/metrics", "", "").status != http.StatusNotFound || off.ask(off.browser(), "GET", "/metrics", "", "").status != http.StatusNotFound {
		t.Error("there is a page of metrics without INBOX_METRICS_KEY")
	}
	i := startWith(t, config.Config{MetricsKey: key})
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, mine.ID, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)}); err != nil {
		t.Fatal(err)
	}
	i.receive("agent@inbox.example", "ana@example.com", "Subject: Quillmere invoice\r\n\r\nHello")
	for name, tc := range map[string]struct {
		client *http.Client
		key    string
		status int
	}{
		"nobody":                 {http.DefaultClient, "", http.StatusUnauthorized},
		"a wrong key":            {http.DefaultClient, "x" + key, http.StatusUnauthorized},
		"a person":               {i.browser(), "", http.StatusForbidden},
		"a key with full access": {http.DefaultClient, i.key("manage"), http.StatusForbidden},
	} {
		if r := i.ask(tc.client, "GET", "/metrics", tc.key, ""); r.status != tc.status || strings.Contains(r.body, "inbox_messages") {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	r := i.ask(http.DefaultClient, "GET", "/metrics", key, "")
	if r.status != http.StatusOK || !strings.HasPrefix(r.header.Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("the metrics: %d %v", r.status, r.header)
	}
	for _, line := range []string{
		`inbox_messages{status="held"} 1`, `inbox_messages{status="queued"} 0`, `inbox_received_messages_total{status="held"} 1`, `inbox_received_messages_total{status="received"} 0`,
		`inbox_delivery_attempts_total{result="failed"} 0`, "inbox_queue_delay_seconds 0", "inbox_webhooks_stopped 0", "inbox_log_errors_total 0", `inbox_delivery_attempt_seconds_bucket{le="+Inf"} 0`, "inbox_build_info{version=",
	} {
		if !strings.Contains(r.body, "\n"+line) {
			t.Errorf("no line %s in\n%s", line, r.body)
		}
	}
	for _, told := range []string{"agent", "ana", "Quillmere", "inbox.example"} {
		if strings.Contains(r.body, told) {
			t.Errorf("the metrics say %q", told)
		}
	}
	for _, path := range []string{"/v1/me", "/v1/inboxes", "/v1/instance", "/v1/messages"} {
		if r := i.ask(http.DefaultClient, "GET", path, key, ""); r.status != http.StatusForbidden {
			t.Errorf("INBOX_METRICS_KEY reads %s: %d", path, r.status)
		}
	}
	if r := i.ask(http.DefaultClient, "GET", "/metrics", key, ""); !strings.Contains(r.body, `inbox_http_requests_total{code="403"} 4`) {
		t.Errorf("the requests are not counted:\n%s", r.body)
	}
}
