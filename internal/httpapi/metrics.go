package httpapi

import (
	"net/http"
	"strconv"

	"github.com/afluem/inbox/internal/metrics"
)

// metrics answers the metrics of the instance to who has INBOX_METRICS_KEY.
// Without one there is no such page.
func (s *server) metrics(w http.ResponseWriter, r *http.Request) {
	if s.Config.MetricsKey == "" {
		problem(http.StatusNotFound, "not_found", "the metrics are off; INBOX_METRICS_KEY turns them on").write(w)
		return
	}
	a, err := s.actor(r)
	if err != nil {
		s.explain(r.Context(), err).write(w)
		return
	}
	families, err := s.Metrics(r.Context(), a)
	if err != nil {
		s.explain(r.Context(), err).write(w)
		return
	}
	build := metrics.Gauge{Name: "inbox_build_info", Help: "The version that runs.", Label: "version", Values: map[string]float64{s.version: 1}}
	start := metrics.Gauge{Name: "process_start_time_seconds", Help: "When the instance started, in Unix time.", Values: metrics.One(float64(s.started.Unix()))}
	w.Header().Set("Content-Type", metrics.ContentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(metrics.Write(append(families, build, start)...))
}

// noted is an answer whose status code is noted.
type noted struct {
	http.ResponseWriter
	code int
}

func (n *noted) WriteHeader(code int) {
	if n.code == 0 && code >= http.StatusOK {
		n.code = code
	}
	n.ResponseWriter.WriteHeader(code)
}

func (n *noted) Write(b []byte) (int, error) {
	if n.code == 0 {
		n.code = http.StatusOK
	}
	return n.ResponseWriter.Write(b)
}

// Unwrap is for http.ResponseController.
func (n *noted) Unwrap() http.ResponseWriter { return n.ResponseWriter }

func (n *noted) Flush() { _ = http.NewResponseController(n.ResponseWriter).Flush() }

func (s *server) counted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		n := &noted{ResponseWriter: w}
		next.ServeHTTP(n, r)
		s.Counts.Requests.Add(strconv.Itoa(max(n.code, http.StatusOK)))
	})
}
