package webhook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const longestAnswer = 16 << 10

// Ask answers a function that posts a question to an endpoint, signed as an
// event is, and reads what it said. It asks once.
func Ask(client *http.Client, now func() time.Time) func(ctx context.Context, url, secret, id string, body []byte) ([]byte, error) {
	return func(ctx context.Context, url, secret, id string, body []byte) ([]byte, error) {
		resp, err := send(ctx, client, now(), url, secret, id, body)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, fmt.Errorf("the endpoint answered %d", resp.StatusCode)
		}
		said, err := io.ReadAll(io.LimitReader(resp.Body, longestAnswer+1))
		if err != nil {
			return nil, plain(err)
		}
		if len(said) > longestAnswer {
			return nil, errors.New("the answer is too long")
		}
		return said, nil
	}
}

func send(ctx context.Context, client *http.Client, now time.Time, url, secret, id string, body []byte) (*http.Response, error) {
	signature, err := Sign(secret, id, now.Unix(), body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "inbox-webhooks/1")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(now.Unix(), 10))
	req.Header.Set("webhook-signature", signature)
	resp, err := client.Do(req)
	if err != nil {
		return nil, plain(err)
	}
	return resp, nil
}

func plain(err error) error {
	if errors.Is(err, errPrivate) {
		return errPrivate
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return errors.New("the endpoint did not answer in time")
	}
	return errors.New("the endpoint could not be reached")
}
