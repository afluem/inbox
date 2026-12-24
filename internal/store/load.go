package store

import (
	"context"
	"time"
)

// Load is what waits in the instance: messages by status, how old the
// oldest one that waits for a person is, how long the next message to send
// has been due, events for webhooks, webhooks that stopped, and the size of
// the database. Times are in seconds.
type Load struct {
	Messages map[string]float64
	Oldest   map[string]float64
	Overdue  float64
	Events   float64
	Stopped  float64
	Bytes    float64
}

// MeasureLoad answers the load at a time.
func MeasureLoad(ctx context.Context, q Q, now time.Time) (Load, error) {
	type row struct {
		queued, sending, waiting, held     float64
		waits, holds, due, events, stopped int64
		bytes                              int64
	}
	r, err := one(ctx, q, func(s scanner) (r row, err error) {
		err = s.Scan(&r.queued, &r.sending, &r.waiting, &r.held, &r.waits, &r.holds, &r.due, &r.events, &r.stopped, &r.bytes)
		return r, err
	}, `SELECT (SELECT count(*) FROM messages WHERE status = 'queued'), (SELECT count(*) FROM messages WHERE status = 'sending'),
		(SELECT count(*) FROM messages WHERE status = 'waiting_approval'), (SELECT count(*) FROM messages WHERE status = 'held'),
		coalesce((SELECT created_at FROM messages WHERE status = 'waiting_approval' ORDER BY seq LIMIT 1), 0),
		coalesce((SELECT created_at FROM messages WHERE status = 'held' ORDER BY seq LIMIT 1), 0),
		coalesce((SELECT min(next_attempt_at) FROM messages INDEXED BY messages_queued WHERE status = 'queued'), 0),
		(SELECT coalesce(sum((SELECT count(*) FROM webhook_deliveries d WHERE d.webhook_id = w.id AND d.state = 'queued')), 0) FROM webhooks w WHERE disabled_reason = ''),
		(SELECT count(*) FROM webhooks WHERE disabled_reason <> ''),
		(SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size())`)
	if err != nil {
		return Load{}, err
	}
	since := func(at int64) float64 {
		if at == 0 {
			return 0
		}
		return max(0, float64(ms(now)-at)/1000)
	}
	return Load{
		Messages: map[string]float64{Queued: r.queued, Sending: r.sending, WaitingApproval: r.waiting, Held: r.held},
		Oldest:   map[string]float64{WaitingApproval: since(r.waits), Held: since(r.holds)},
		Overdue:  since(r.due), Events: float64(r.events), Stopped: float64(r.stopped), Bytes: float64(r.bytes),
	}, nil
}
