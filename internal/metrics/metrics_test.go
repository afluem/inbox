package metrics

import (
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

func TestWrite(t *testing.T) {
	t.Parallel()
	tries := NewCounter("tries_total", "Tries.", "result", "sent", "failed")
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() { tries.Add("sent") })
	}
	wg.Wait()
	tries.Add("a \"b\"\n\\")
	took := NewHistogram("try_seconds", "How long a try took.", 0.5, 2)
	for _, d := range []time.Duration{100 * time.Millisecond, 500 * time.Millisecond, time.Second, 30 * time.Second} {
		took.Observe(d)
	}
	errors := NewCounter("errors_total", "Errors.", "")
	log := slog.New(Errors(slog.NewTextHandler(io.Discard, nil), errors))
	log.Info("fine")
	log.With("a", 1).WithGroup("b").Error("broken")
	log.Error("broken")
	const want = `# HELP tries_total Tries.
# TYPE tries_total counter
tries_total{result="a \"b\"\n\\"} 1
tries_total{result="failed"} 0
tries_total{result="sent"} 40
# HELP try_seconds How long a try took.
# TYPE try_seconds histogram
try_seconds_bucket{le="0.5"} 2
try_seconds_bucket{le="2"} 3
try_seconds_bucket{le="+Inf"} 4
try_seconds_sum 31.6
try_seconds_count 4
# HELP errors_total Errors.
# TYPE errors_total counter
errors_total 2
# HELP bytes Bytes.
# TYPE bytes gauge
bytes 1.5e+09
`
	if got := string(Write(tries, took, errors, Gauge{Name: "bytes", Help: "Bytes.", Values: One(1.5e9)})); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
