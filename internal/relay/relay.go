// Package relay sends the queued messages of the instance through its
// SMTP relay.
package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// retries is how long after each failed attempt the next one comes.
var retries = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

const (
	atOnce      = 4
	sendTimeout = 5 * time.Minute
	grace       = 10 * time.Second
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
	refused, err := w.deliver(sending, m)
	if err != nil && sending.Err() != nil {
		return ctx.Err()
	}
	event := settle(&m, refused, err, w.Service.Now())
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	for {
		err := w.Service.Record(sending, m, event)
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

// settle records the result of an attempt in m and answers the event it
// causes.
func settle(m *store.Message, refused []string, err error, now time.Time) string {
	m.Attempts++
	var reply *smtp.SMTPError
	permanent := errors.As(err, &reply) && reply.Code >= 500
	switch {
	case err == nil:
		m.Status, m.SentAt, m.Error = store.Sent, now, strings.Join(refused, "; ")
		return inbox.EventSent
	case permanent || m.Attempts > len(retries):
		m.Status, m.Error = store.Failed, describe(err)
		return inbox.EventFailed
	default:
		m.Status, m.Error, m.Next = store.Queued, describe(err), now.Add(retries[m.Attempts-1])
		return ""
	}
}

func describe(err error) string {
	var reply *smtp.SMTPError
	if errors.As(err, &reply) {
		return fmt.Sprintf("The relay answered %d: %s", reply.Code, reply.Message)
	}
	return "The relay did not take the message: " + err.Error()
}

// deliver sends m and answers the recipients the relay refused while it
// took others.
func (w Worker) deliver(ctx context.Context, m store.Message) (refused []string, err error) {
	local, remote, err := w.Service.Local(ctx, m.Recipients())
	if err != nil {
		return nil, err
	}
	raw, err := w.Service.Blobs.Get(m.ID)
	if err != nil {
		return nil, err
	}
	defer raw.Close()
	spool, err := w.Service.Blobs.Spool(raw)
	if err != nil {
		return nil, err
	}
	defer spool.Close()
	if len(local) > 0 {
		if _, err := w.Service.Receive(ctx, inbox.Envelope{To: local, Local: true}, spool); err != nil {
			return nil, err
		}
		if _, err := spool.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	if len(remote) == 0 {
		return nil, nil
	}
	if w.Service.Config.Relay == nil {
		return nil, &smtp.SMTPError{Code: 550, Message: "this instance has no relay"}
	}
	return submit(ctx, *w.Service.Config.Relay, w.Service.Config.Hostname, m.From, remote, spool)
}

func submit(ctx context.Context, r config.Relay, hello, from string, to []string, raw io.Reader) (refused []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 30 * time.Second}).DialContext(ctx, "tcp", r.Addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	c, err := open(ctx, conn, r)
	if err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	defer c.Close()
	if err := c.Hello(hello); err != nil {
		return nil, err
	}
	if r.Username != "" {
		if err := c.Auth(sasl.NewPlainClient("", r.Username, r.Password)); err != nil {
			var reply *smtp.SMTPError
			if errors.As(err, &reply) {
				return nil, fmt.Errorf("it refused the user name or the password of INBOX_RELAY_URL: %d %s", reply.Code, reply.Message)
			}
			return nil, err
		}
	}
	if err := c.Mail(from, nil); err != nil {
		return nil, err
	}
	var last error
	for _, address := range to {
		err := c.Rcpt(address, nil)
		var reply *smtp.SMTPError
		if errors.As(err, &reply) {
			refused, last = append(refused, fmt.Sprintf("%s: %d %s", address, reply.Code, reply.Message)), err
			continue
		}
		if err != nil {
			return nil, err
		}
	}
	if len(refused) == len(to) {
		return nil, last
	}
	d, err := c.Data()
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(d, raw); err != nil {
		return nil, err
	}
	if err := d.Close(); err != nil {
		return nil, err
	}
	_ = c.Quit()
	return refused, nil
}

func open(ctx context.Context, conn net.Conn, r config.Relay) (*smtp.Client, error) {
	switch {
	case r.Implicit:
		t := tlsClient(conn, r)
		if err := t.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		return smtp.NewClient(t), nil
	case r.Plain:
		if r.Username != "" && !inbox.Loopback(r.Host) {
			return nil, errors.New("tls=off with a password is only for a relay on this machine")
		}
		return smtp.NewClient(conn), nil
	default:
		return smtp.NewClientStartTLS(conn, r.TLS())
	}
}
