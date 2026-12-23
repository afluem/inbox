package run

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

const largestCall = 20 << 20

// Call is a tool the agent called and what it got back. The server does
// not log what an agent reads or what it was refused; this does.
type Call struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	At        time.Time       `json:"at"`
	Seconds   float64         `json:"seconds"`
}

// recorder stands between the agent and the MCP server. It adds the token,
// so the agent needs only an address, and keeps every call.
type recorder struct {
	URL   string
	First chan struct{}

	server *http.Server
	once   sync.Once
	mu     sync.Mutex
	calls  []*Call
}

type key struct{}

func record(ctx context.Context, target, token string) (*recorder, error) {
	to, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	var c net.ListenConfig
	l, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	path := "/" + rand.Text() + "/mcp"
	r := &recorder{URL: "http://" + l.Addr().String() + path, First: make(chan struct{})}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(to)
			p.Out.URL.Path = "/mcp"
			p.Out.Host = to.Host
			p.Out.Header.Del("Origin")
			p.Out.Header.Del("Accept-Encoding")
			p.Out.Header.Set("Authorization", "Bearer "+token)
		},
		ModifyResponse: r.finish,
		ErrorHandler:   func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) },
	}
	mux := http.NewServeMux()
	mux.HandleFunc(path, func(w http.ResponseWriter, q *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, q.Body, largestCall))
		if err != nil {
			http.Error(w, "the request is too large", http.StatusRequestEntityTooLarge)
			return
		}
		q.Body, q.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		if c := r.begin(body); c != nil {
			q = q.WithContext(context.WithValue(q.Context(), key{}, c))
		}
		proxy.ServeHTTP(w, q)
	})
	r.server = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = r.server.Serve(l) }()
	return r, nil
}

func (r *recorder) begin(body []byte) *Call {
	var m struct {
		Method string
		Params struct {
			Name      string
			Arguments json.RawMessage
		}
	}
	if json.Unmarshal(body, &m) != nil || m.Method != "tools/call" {
		return nil
	}
	c := &Call{Tool: m.Params.Name, Arguments: m.Params.Arguments, At: time.Now()}
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()
	r.once.Do(func() { close(r.First) })
	return c
}

func (r *recorder) finish(res *http.Response) error {
	c, ok := res.Request.Context().Value(key{}).(*Call)
	if !ok {
		return nil
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(body))
	var m struct{ Result, Error json.RawMessage }
	_ = json.Unmarshal(body, &m)
	r.mu.Lock()
	defer r.mu.Unlock()
	c.Seconds = time.Since(c.At).Seconds()
	if c.Result = m.Result; c.Result == nil {
		c.Result = m.Error
	}
	return nil
}

// stop closes the address and answers the calls in order.
func (r *recorder) stop() []Call {
	_ = r.server.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	all := make([]Call, len(r.calls))
	for i, c := range r.calls {
		all[i] = *c
	}
	return all
}
