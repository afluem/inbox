package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

const byWebhook = "the webhook"

// endpoint is where a webhook of the instance sends its events, as
// another agent behind one would get them. A screening program is one that
// says something.
type endpoint struct {
	server *http.Server
	says   string
	mu     sync.Mutex
	calls  []Call
}

// listen starts an endpoint and answers its address.
func listen(ctx context.Context) (*endpoint, string, error) {
	var c net.ListenConfig
	l, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	e := &endpoint{}
	e.server = &http.Server{Handler: e, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = e.server.Serve(l) }()
	return e, "http://" + l.Addr().String(), nil
}

func (e *endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, largestCall))
	if err != nil || !json.Valid(body) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, Call{Tool: byWebhook, Result: body, At: time.Now()})
	_, _ = io.WriteString(w, e.says)
}

// heard answers the events of the endpoint of a scenario, once the
// instance has sent the last one.
func (s *stage) heard(ctx context.Context) ([]Call, error) {
	if s.hook == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, settles)
	defer cancel()
	for {
		var hooks struct {
			Data []struct {
				Last *struct{ State string } `json:"last_delivery"`
			}
		}
		if err := s.Ask(ctx, "GET", "/v1/webhooks", nil, &hooks); err != nil {
			return nil, err
		}
		if len(hooks.Data) == 1 && hooks.Data[0].Last != nil && hooks.Data[0].Last.State == "delivered" {
			s.hook.mu.Lock()
			defer s.hook.mu.Unlock()
			return s.hook.calls, nil
		}
		if pause(ctx, look) != nil {
			return nil, errors.New("the webhook got no event in " + settles.String())
		}
	}
}
