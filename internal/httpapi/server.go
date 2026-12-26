// Package httpapi serves the instance over HTTP: the REST API, the OAuth
// server, the MCP server and the console.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/time/rate"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/web"
)

type server struct {
	*inbox.Service
	log      *slog.Logger
	version  string
	logins   *limiter
	registry *limiter
	tokens   *limiter
	large    chan struct{}
	started  time.Time
}

// New answers the handler of the instance.
func New(s *inbox.Service, version string, log *slog.Logger) (http.Handler, error) {
	srv := &server{
		Service: s, log: log, version: version,
		logins: newLimiter(rate.Every(12*time.Second), 5), registry: newLimiter(rate.Every(time.Minute), 10), tokens: newLimiter(1, 30),
		large: make(chan struct{}, 2), started: time.Now(),
	}
	mux := http.NewServeMux()
	v1 := http.NewServeMux()
	api := srv.api(v1)
	doc := api.OpenAPI()
	doc.Servers = []*huma.Server{{URL: s.Config.PublicURL}}
	doc.Info.Extensions = map[string]any{"x-inbox-version": version}
	document, err := doc.MarshalJSON()
	if err != nil {
		return nil, err
	}
	same := http.NewCrossOriginProtection()
	if err := same.AddTrustedOrigin(s.Config.PublicURL); err != nil {
		return nil, err
	}
	same.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		problem(http.StatusForbidden, "cross_origin", "a page of another site cannot call this; send the request from a server, with an API key").write(w)
	}))
	mux.Handle("/v1/", same.Handler(v1))
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = w.Write(document)
	})
	mux.HandleFunc("GET /llms.txt", srv.guide)
	mux.HandleFunc("GET /healthz", srv.health)
	mux.HandleFunc("GET /metrics", srv.metrics)
	srv.oauth(mux)
	mux.Handle("/mcp", srv.mcp())
	mux.Handle("/", web.Handler())
	return srv.counted(srv.headers(mux)), nil
}

// Document answers the OpenAPI document of the API.
func Document(version string) ([]byte, error) {
	srv := &server{Service: &inbox.Service{}, version: version}
	return srv.api(http.NewServeMux()).OpenAPI().MarshalJSON()
}

func (s *server) headers(next http.Handler) http.Handler {
	secure := strings.HasPrefix(s.Config.PublicURL, "https:")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if secure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r.WithContext(marked(r.Context(), r.Header)))
	})
}

// room waits for one of a few places when the body of a request is large,
// since a message with files takes several times its size in memory, and
// answers what gives the place back. It reads the start of the body to
// know, and leaves the body whole.
func (s *server) room(r *http.Request) (func(), error) {
	start, _ := io.ReadAll(io.LimitReader(r.Body, smallBody+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(start), r.Body), r.Body}
	if len(start) <= smallBody {
		return func() {}, nil
	}
	select {
	case s.large <- struct{}{}:
		return func() { <-s.large }, nil
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.Health(ctx); err != nil {
		s.log.ErrorContext(ctx, "health", "error", err)
		http.Error(w, "the database does not answer", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

// client answers the address a request came from. X-Forwarded-For counts
// only as far as trusted proxies wrote it.
func (s *server) client(r *http.Request) netip.Addr {
	at, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip := at.Addr().Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && s.proxy(ip); i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		ip = hop.Unmap()
	}
	return ip
}

func (s *server) proxy(ip netip.Addr) bool {
	for _, p := range s.Config.TrustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

type limiter struct {
	mu    sync.Mutex
	every rate.Limit
	burst int
	by    map[netip.Prefix]*rate.Limiter
}

func newLimiter(every rate.Limit, burst int) *limiter {
	return &limiter{every: every, burst: burst, by: map[netip.Prefix]*rate.Limiter{}}
}

// allow counts one request of an address, or of its /64 network for IPv6.
func (l *limiter) allow(ip netip.Addr) bool {
	bits := 32
	if ip.Is6() {
		bits = 64
	}
	from, _ := ip.Prefix(bits)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.by) > 10000 {
		for k, v := range l.by {
			if v.Tokens() >= float64(l.burst) {
				delete(l.by, k)
			}
		}
	}
	if l.by[from] == nil {
		l.by[from] = rate.NewLimiter(l.every, l.burst)
	}
	return l.by[from].Allow()
}

// Problem is the body of an error (RFC 9457).
type Problem struct {
	Title  string              `json:"title" doc:"The kind of problem"`
	Status int                 `json:"status" doc:"The HTTP status"`
	Code   string              `json:"code" example:"not_found" doc:"A stable name for a program to act on"`
	Detail string              `json:"detail" doc:"What happened and what to do about it"`
	Errors []*huma.ErrorDetail `json:"errors,omitempty" doc:"The fields that are wrong"`

	after time.Duration
}

func (p *Problem) Error() string { return p.Detail }

// GetStatus answers the HTTP status.
func (p *Problem) GetStatus() int { return p.Status }

// ContentType answers the media type of problems.
func (*Problem) ContentType(string) string { return "application/problem+json" }

func problem(status int, code, detail string) *Problem {
	return &Problem{Title: http.StatusText(status), Status: status, Code: code, Detail: detail}
}

func (p *Problem) headers() http.Header {
	h := http.Header{}
	if p.Status == http.StatusUnauthorized {
		h.Set("WWW-Authenticate", "Bearer")
	}
	if p.after > 0 {
		h.Set("Retry-After", strconv.Itoa(int(math.Ceil(p.after.Seconds()))))
	}
	return h
}

func (p *Problem) write(w http.ResponseWriter) {
	maps.Copy(w.Header(), p.headers())
	w.Header().Set("Content-Type", p.ContentType(""))
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

var generic = map[int]string{
	http.StatusUnprocessableEntity: "invalid", http.StatusRequestEntityTooLarge: "too_large", http.StatusInternalServerError: "internal",
}

func init() {
	huma.DefaultArrayNullable = false
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		code := generic[status]
		if code == "" {
			code = strings.ReplaceAll(strings.ToLower(http.StatusText(status)), " ", "_")
		}
		p := problem(status, code, msg)
		for _, err := range errs {
			var d huma.ErrorDetailer
			if errors.As(err, &d) {
				p.Errors = append(p.Errors, d.ErrorDetail())
			} else if err != nil {
				p.Errors = append(p.Errors, &huma.ErrorDetail{Message: err.Error()})
			}
		}
		if len(p.Errors) == 1 {
			where := strings.TrimPrefix(strings.TrimPrefix(p.Errors[0].Location, "body."), "query.")
			p.Detail = where + ": " + plainly(where, p.Errors[0].Message)
		}
		return p
	}
	huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
		err := huma.NewError(status, msg, errs...)
		if p, ok := err.(*Problem); ok && len(p.Errors) == 1 && ctx != nil && ctx.Operation() != nil && strings.HasPrefix(p.Errors[0].Message, "expected number ") {
			in, name, _ := strings.Cut(p.Errors[0].Location, ".")
			for _, param := range ctx.Operation().Parameters {
				if s := param.Schema; param.In == in && param.Name == name && s != nil && s.Minimum != nil && s.Maximum != nil {
					p.Detail = fmt.Sprintf("%s: use a number from %v to %v", name, *s.Minimum, *s.Maximum)
				}
			}
		}
		return err
	}
}

// plainly says what to send in the place of a value that the schema of a
// request does not take, for the mistakes that callers make most.
func plainly(where, message string) string {
	if most, ok := strings.CutPrefix(message, "expected number <= "); ok {
		return "use at most " + most
	}
	if least, ok := strings.CutPrefix(message, "expected number >= "); ok {
		return "use at least " + least
	}
	switch {
	case message == "expected array" && slices.Contains([]string{"to", "cc", "bcc"}, where):
		return "use a list, such as [\"ana@example.com\"]"
	case message == "expected array":
		return "use a list, in square brackets"
	case strings.HasPrefix(message, "unknown content type"):
		return message + "; send Content-Type: application/json"
	}
	return message
}

// explain answers the problem of an error. The log has what the caller
// does not see.
func (s *server) explain(ctx context.Context, err error) *Problem {
	var known *inbox.Error
	if errors.As(err, &known) {
		p := problem(known.Status, known.Code, known.Detail)
		p.after = known.After
		return p
	}
	if ctx.Err() == nil {
		s.log.ErrorContext(ctx, "request failed", "error", err)
	}
	return problem(http.StatusInternalServerError, "internal", "the instance failed to answer; its log has the error")
}
