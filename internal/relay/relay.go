// Package relay sends the queued messages of the instance.
package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
)

const (
	atOnce = 4
	grace  = 10 * time.Second
)

// Worker sends messages until its context ends.
type Worker struct {
	Service  *inbox.Service
	Log      *slog.Logger
	Interval time.Duration
}

// Run sends queued messages as they are due, a few at once. A slow one
// holds up no other.
func (w Worker) Run(ctx context.Context) error {
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { w.Service.Notify(ctx, w.Interval) })
	done := make(chan struct{}, atOnce)
	for busy := 0; ; {
		due, err := w.claim(ctx, atOnce-busy)
		if err != nil && ctx.Err() == nil {
			w.Log.ErrorContext(ctx, "sending", "error", err)
		}
		for _, m := range due {
			busy++
			wg.Go(func() {
				if err := w.attempt(ctx, m); err != nil && ctx.Err() == nil {
					w.Log.ErrorContext(ctx, "sending", "message", m.ID, "error", err)
				}
				done <- struct{}{}
			})
		}
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			busy--
		case <-w.Service.Outbox:
		case <-t.C:
		}
	}
}

func (w Worker) claim(ctx context.Context, n int) (due []store.Message, err error) {
	if n == 0 {
		return nil, nil
	}
	err = w.Service.DB.Write(ctx, func(q store.Q) (err error) {
		due, err = store.ClaimQueued(ctx, q, w.Service.Now(), n)
		return err
	})
	return due, err
}

// attempt sends a message and stores the result. Once the relay may have
// the message, losing the result would send it twice: so the end of ctx
// leaves an attempt some time, and the result is stored as soon as the
// database takes it.
func (w Worker) attempt(ctx context.Context, m store.Message) error {
	sending, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(grace, cancel) })
	defer stop()
	started := time.Now()
	res, err := w.deliver(sending, m)
	if err != nil && sending.Err() != nil {
		return ctx.Err()
	}
	event := settle(&m, res, err, w.Service.Now())
	w.Service.Counts.Delivery.Observe(time.Since(started))
	w.Service.Counts.Deliveries.Add(result(m.Status))
	m.Relayed = tokens(res.Reply)
	if _, mark := w.Service.ReturnPath(m); mark != "" {
		m.Relayed = append(m.Relayed, mark)
	}
	tried := replies(res, err)
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	for {
		err := w.Service.Record(sending, m, event, tried)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err == nil || ctx.Err() != nil {
			return err
		}
		w.Log.ErrorContext(ctx, "sending", "message", m.ID, "error", err)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}

// token is a name a server gave a message it took, such as the one Amazon
// SES puts in the Message-ID that recipients see.
var token = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._-]{14,}[A-Za-z0-9]`)

func tokens(reply string) []string {
	found := token.FindAllString(reply, 3)
	return slices.DeleteFunc(found, func(t string) bool { return !strings.ContainsAny(t, "0123456789") })
}

// settle records the result of an attempt in m and answers the event it
// causes.
func settle(m *store.Message, res transport.Result, err error, now time.Time) string {
	m.Attempts++
	m.Done, m.Refused = append(m.Done, res.Done...), append(m.Refused, res.Refused...)
	var reply *smtp.SMTPError
	permanent := errors.As(err, &reply) && reply.Code >= 500 || errors.Is(err, inbox.ErrAltered)
	taken := len(m.Done) > len(m.Refused)
	switch {
	case err == nil && (taken || len(m.Refused) == 0):
		m.Status, m.SentAt, m.Error = store.Sent, now, strings.Join(m.Refused, "; ")
		return inbox.EventSent
	case err == nil:
		m.Status, m.Error = store.Failed, strings.Join(m.Refused, "; ")
		return inbox.EventFailed
	case permanent || m.Attempts > len(inbox.Retries):
		m.Error = strings.Join(append(slices.Clone(m.Refused), describe(err)), "; ")
		if taken {
			m.Status, m.SentAt = store.Sent, now
			return inbox.EventSent
		}
		m.Status = store.Failed
		return inbox.EventFailed
	default:
		m.Status, m.Error, m.Next = store.Queued, describe(err), now.Add(inbox.Retries[m.Attempts-1])
		return ""
	}
}

func result(status string) string {
	switch status {
	case store.Sent:
		return inbox.ResultSent
	case store.Failed:
		return inbox.ResultFailed
	}
	return inbox.ResultRetry
}

func describe(err error) string {
	var reply *smtp.SMTPError
	if a, ok := transport.Answered(err); ok && errors.As(err, &reply) {
		return strings.TrimSpace(fmt.Sprintf("The server answered %d %s", a.Code, a.Enhanced)) + ": " + a.Text
	}
	if errors.Is(err, inbox.ErrAltered) {
		return err.Error()
	}
	return "The message was not taken: " + strings.ReplaceAll(err.Error(), "\n", "; ")
}

// replies answers what the other servers said in an attempt, in the parts
// the history of a message keeps: about each refused recipient, about the
// message when one took it, and about the attempt when it failed.
func replies(res transport.Result, err error) inbox.Attempt {
	var a inbox.Attempt
	for _, r := range res.Answers {
		a.Replies = append(a.Replies, store.Reply{Recipient: r.Recipient, Code: r.Code, Enhanced: r.Enhanced, Text: r.Text})
	}
	if res.Reply != "" {
		a.Replies = append(a.Replies, store.Reply{Text: res.Reply})
	}
	switch said, ok := transport.Answered(err); {
	case ok:
		a.Replies = append(a.Replies, store.Reply{Code: said.Code, Enhanced: said.Enhanced, Text: said.Text})
	case err != nil:
		a.Replies = append(a.Replies, store.Reply{Text: strings.ReplaceAll(err.Error(), "\n", "; ")})
	}
	return a
}

// deliver sends m to the recipients that need it and answers what became
// of them.
func (w Worker) deliver(ctx context.Context, m store.Message) (res transport.Result, err error) {
	local, remote, err := w.Service.Local(ctx, m.Recipients())
	if err != nil {
		return res, err
	}
	settled := func(a string) bool { return slices.Contains(m.Done, a) }
	local, remote = slices.DeleteFunc(local, settled), slices.DeleteFunc(remote, settled)
	raw, err := w.Service.Blobs.Get(m.ID)
	if err != nil {
		return res, err
	}
	defer raw.Close()
	spool, err := w.Service.Blobs.Spool(raw)
	if err != nil {
		return res, err
	}
	defer spool.Close()
	if err := inbox.Whole(m, spool); err != nil {
		return res, err
	}
	barred, err := w.Service.Refused(ctx, remote)
	if err != nil {
		return res, err
	}
	for _, b := range barred {
		a := transport.Answer{Recipient: b.Address, Text: "This address gets no mail from here: " + inbox.Why(b.Reason)}
		res.Done, res.Refused, res.Answers = append(res.Done, b.Address), append(res.Refused, b.Address+": "+a.Text), append(res.Answers, a)
		remote = slices.DeleteFunc(remote, func(r string) bool { return strings.EqualFold(r, b.Address) })
	}
	if len(local) > 0 {
		if _, err := w.Service.Receive(ctx, inbox.Envelope{To: local, Local: true}, spool); err != nil {
			return res, err
		}
		if _, err := spool.Seek(0, io.SeekStart); err != nil {
			return res, err
		}
	}
	if len(remote) > 0 {
		from, _ := w.Service.ReturnPath(m)
		sent, serr := w.Service.Submit(ctx, from, remote, spool)
		res.Done, res.Refused, res.Answers, res.Reply, err = append(res.Done, sent.Done...), append(res.Refused, sent.Refused...), append(res.Answers, sent.Answers...), sent.Reply, serr
	}
	res.Done = append(res.Done, local...)
	return res, err
}
