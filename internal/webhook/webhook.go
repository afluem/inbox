// Package webhook sends events to the endpoints that asked for them,
// signed under the Standard Webhooks scheme.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// retries is how long after each failed try the next one comes.
var retries = []time.Duration{30 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 8 * time.Hour, 24 * time.Hour}

const (
	atOnce      = 32
	perEndpoint = 4
)

// Sign is the webhook-signature value of an event.
func Sign(secret, id string, timestamp int64, body []byte) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil {
		return "", fmt.Errorf("webhook: secret: %w", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + strconv.FormatInt(timestamp, 10) + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

var errPrivate = errors.New("the address is private; INBOX_WEBHOOK_PRIVATE_NETWORKS=true allows those")

// Client answers an HTTP client that checks the address it connects to,
// after DNS, and follows no redirect.
func Client(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if !inbox.Reachable(at.Addr(), allowPrivate) {
			return errPrivate
		}
		return nil
	}}
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Worker sends events until its context ends.
type Worker struct {
	Service  *inbox.Service
	Client   *http.Client
	Log      *slog.Logger
	Interval time.Duration
}

// Run sends queued events as they are due. An endpoint gets a few at once,
// so a slow one holds up only its own.
func (w Worker) Run(ctx context.Context) error {
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	done := make(chan store.WebhookDelivery, atOnce)
	busy := map[string]bool{}
	each := map[string]int{}
	for {
		due, err := store.DueDeliveries(ctx, w.Service.DB.Read(), w.Service.Now(), 2*perEndpoint)
		if err != nil && ctx.Err() == nil {
			w.Log.ErrorContext(ctx, "webhooks", "error", err)
		}
		for _, d := range due {
			if busy[d.ID] || len(busy) == atOnce || each[d.WebhookID] == perEndpoint {
				continue
			}
			busy[d.ID] = true
			each[d.WebhookID]++
			wg.Go(func() {
				if err := w.deliver(ctx, d); err != nil && ctx.Err() == nil {
					w.Log.ErrorContext(ctx, "webhooks", "delivery", d.ID, "error", err)
					pause(ctx, w.Interval)
				}
				done <- d
			})
		}
		select {
		case <-ctx.Done():
			return nil
		case d := <-done:
			delete(busy, d.ID)
			if each[d.WebhookID]--; each[d.WebhookID] == 0 {
				delete(each, d.WebhookID)
			}
		case <-w.Service.Hooks:
		case <-t.C:
		}
	}
}

// pause keeps an event whose result was not stored, as on a full disk,
// from going out again at once.
func pause(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (w Worker) deliver(ctx context.Context, d store.WebhookDelivery) error {
	h, err := store.GetWebhook(ctx, w.Service.DB.Read(), d.WebhookID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil || h.DisabledReason != "" {
		return err
	}
	body := d.Payload
	if h.Originals && d.Original != "" {
		body = d.Original
	}
	code, err := w.post(ctx, h.URL, w.Service.WebhookSecret(h.ID), d.ID, []byte(body))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	disable := settle(&d, code, err, w.Service.Now())
	w.Service.Counts.Webhooks.Add(result(d.State))
	return w.Service.DB.Write(ctx, func(q store.Q) error {
		if err := store.SaveDelivery(ctx, q, d); err != nil {
			return err
		}
		if disable == "" {
			return nil
		}
		return w.Service.StopWebhook(ctx, q, h, disable, d.Error)
	})
}

// settle records the result of a try in d and answers why its endpoint is
// to be disabled, or "".
func settle(d *store.WebhookDelivery, code int, err error, now time.Time) string {
	d.Attempts++
	d.ResponseCode, d.Error = code, ""
	if err != nil {
		d.Error = err.Error()
	} else if code < 200 || code > 299 {
		d.Error = fmt.Sprintf("the endpoint answered %d", code)
	}
	switch {
	case d.Error == "":
		d.State = "delivered"
	case code == http.StatusGone:
		d.State = "failed"
		return "The endpoint answered 410 Gone"
	case d.Attempts > len(retries):
		d.State = "failed"
		return "An event failed for " + strconv.Itoa(int(total().Hours())) + " hours"
	default:
		d.Next = now.Add(retries[d.Attempts-1])
	}
	return ""
}

func result(state string) string {
	switch state {
	case "delivered":
		return inbox.ResultSent
	case "failed":
		return inbox.ResultFailed
	}
	return inbox.ResultRetry
}

func total() (sum time.Duration) {
	for _, r := range retries {
		sum += r
	}
	return sum
}

func (w Worker) post(ctx context.Context, url, secret, id string, body []byte) (int, error) {
	at := w.Service.Now().Unix()
	signature, err := Sign(secret, id, at, body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "inbox-webhooks/1")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(at, 10))
	req.Header.Set("webhook-signature", signature)
	resp, err := w.Client.Do(req)
	if err != nil {
		if errors.Is(err, errPrivate) {
			return 0, errPrivate
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return 0, errors.New("the endpoint did not answer in time")
		}
		return 0, errors.New("the endpoint could not be reached")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, nil
}
