package inbox

import (
	"context"
	"net/http"

	"github.com/afluem/inbox/internal/metrics"
	"github.com/afluem/inbox/internal/store"
)

// What became of a try to send a message, an event or a notice.
const (
	ResultSent   = "sent"
	ResultRetry  = "retry"
	ResultFailed = "failed"
)

// Counts are what the instance did since it started.
type Counts struct {
	Received   *metrics.Counter
	Refused    *metrics.Counter
	Returned   *metrics.Counter
	Deliveries *metrics.Counter
	Delivery   *metrics.Histogram
	Webhooks   *metrics.Counter
	Notices    *metrics.Counter
	Requests   *metrics.Counter
	Errors     *metrics.Counter
}

func newCounts() Counts {
	results := []string{ResultSent, ResultRetry, ResultFailed}
	return Counts{
		Received:   metrics.NewCounter("inbox_received_messages_total", "Messages put in an inbox, by the status they got.", "status", store.Received, store.Held),
		Refused:    metrics.NewCounter("inbox_smtp_refusals_total", "Answers of the SMTP server that took no message or no recipient, by code.", "code", "421", "451", "452", "550", "552", "554"),
		Returned:   metrics.NewCounter("inbox_returned_messages_total", "Sent messages that came back.", ""),
		Deliveries: metrics.NewCounter("inbox_delivery_attempts_total", "Tries to send a message, by result.", "result", results...),
		Delivery:   metrics.NewHistogram("inbox_delivery_attempt_seconds", "How long a try to send a message took.", 0.1, 0.5, 1, 2.5, 5, 10, 30, 60, 300),
		Webhooks:   metrics.NewCounter("inbox_webhook_attempts_total", "Tries to send an event to a webhook, by result.", "result", results...),
		Notices:    metrics.NewCounter("inbox_notice_attempts_total", "Tries to send a notice to a person, by result.", "result", results...),
		Requests:   metrics.NewCounter("inbox_http_requests_total", "Answers over HTTP, by status code, without those to health checks and to this page.", "code", "200", "500"),
		Errors:     metrics.NewCounter("inbox_log_errors_total", "Errors in the log.", ""),
	}
}

// Metrics answers what the instance did since it started and what waits in
// it now, for INBOX_METRICS_KEY. It has numbers alone: no address, no name
// and nothing of a message.
func (s *Service) Metrics(ctx context.Context, a Actor) ([]metrics.Family, error) {
	if a.Kind != APIKey || a.Access != store.AccessMetrics {
		return nil, refuse(http.StatusForbidden, "forbidden", "the metrics are for INBOX_METRICS_KEY alone")
	}
	now := s.Now()
	load, err := store.MeasureLoad(ctx, s.DB.Read(), now)
	if err != nil {
		return nil, err
	}
	c := s.Counts
	return []metrics.Family{
		metrics.Gauge{Name: "inbox_messages", Help: "Messages that wait for something now, by status.", Label: "status", Values: load.Messages},
		metrics.Gauge{Name: "inbox_oldest_message_seconds", Help: "Age of the oldest message that waits for a person, by status, or 0.", Label: "status", Values: load.Oldest},
		metrics.Gauge{Name: "inbox_queue_delay_seconds", Help: "How long the next message to send has been due, or 0.", Values: metrics.One(load.Overdue)},
		metrics.Gauge{Name: "inbox_webhook_events", Help: "Events that wait for a webhook.", Values: metrics.One(load.Events)},
		metrics.Gauge{Name: "inbox_webhooks_stopped", Help: "Webhooks that are off after an event failed for too long.", Values: metrics.One(load.Stopped)},
		metrics.Gauge{Name: "inbox_database_bytes", Help: "Size of the database, without the messages on disk.", Values: metrics.One(load.Bytes)},
		c.Received, c.Refused, c.Returned, c.Deliveries, c.Delivery, c.Webhooks, c.Notices, c.Requests, c.Errors,
	}, nil
}
