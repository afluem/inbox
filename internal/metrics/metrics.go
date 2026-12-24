// Package metrics counts what the instance does and writes it in the text
// format that Prometheus reads.
package metrics

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"
)

// ContentType is the type of what Write answers.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// Family is one metric with its samples.
type Family interface{ write(b *bytes.Buffer) }

// Write answers the families as one page.
func Write(families ...Family) []byte {
	var b bytes.Buffer
	for _, f := range families {
		f.write(&b)
	}
	return b.Bytes()
}

func head(b *bytes.Buffer, name, kind, help string) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
}

func sample(b *bytes.Buffer, name, label, value string, n float64) {
	b.WriteString(name)
	if label != "" {
		fmt.Fprintf(b, "{%s=%q}", label, value)
	}
	b.WriteString(" " + number(n) + "\n")
}

func number(n float64) string { return strconv.FormatFloat(n, 'g', -1, 64) }

// Counter counts things since the process started, apart for each value of
// a label. It is safe for use by several goroutines.
type Counter struct {
	name, help, label string

	mu     sync.Mutex
	counts map[string]float64
}

// NewCounter answers a counter that starts at 0 for each of the values.
// Without a label it counts under the value "".
func NewCounter(name, help, label string, values ...string) *Counter {
	c := &Counter{name: name, help: help, label: label, counts: map[string]float64{}}
	if label == "" {
		values = []string{""}
	}
	for _, v := range values {
		c.counts[v] = 0
	}
	return c
}

// Add counts one more for a value of the label.
func (c *Counter) Add(value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.counts[value]++
}

func (c *Counter) write(b *bytes.Buffer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	head(b, c.name, "counter", c.help)
	for _, v := range slices.Sorted(maps.Keys(c.counts)) {
		sample(b, c.name, c.label, v, c.counts[v])
	}
}

// Histogram counts how long things took. It is safe for use by several
// goroutines.
type Histogram struct {
	name, help string
	bounds     []float64

	mu     sync.Mutex
	counts []uint64
	sum    float64
}

// NewHistogram answers a histogram with buckets up to each of the bounds,
// in seconds, which ascend.
func NewHistogram(name, help string, bounds ...float64) *Histogram {
	return &Histogram{name: name, help: help, bounds: bounds, counts: make([]uint64, len(bounds)+1)}
}

// Observe counts one that took d.
func (h *Histogram) Observe(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	at, _ := slices.BinarySearch(h.bounds, d.Seconds())
	h.counts[at]++
	h.sum += d.Seconds()
}

func (h *Histogram) write(b *bytes.Buffer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	head(b, h.name, "histogram", h.help)
	total := uint64(0)
	for i, n := range h.counts {
		total += n
		bound := "+Inf"
		if i < len(h.bounds) {
			bound = number(h.bounds[i])
		}
		sample(b, h.name+"_bucket", "le", bound, float64(total))
	}
	sample(b, h.name+"_sum", "", "", h.sum)
	sample(b, h.name+"_count", "", "", float64(total))
}

// Gauge is a metric as it is now, apart for each value of a label.
type Gauge struct {
	Name, Help, Label string
	Values            map[string]float64
}

// One answers the values of a gauge without a label.
func One(n float64) map[string]float64 { return map[string]float64{"": n} }

func (g Gauge) write(b *bytes.Buffer) {
	head(b, g.Name, "gauge", g.Help)
	for _, v := range slices.Sorted(maps.Keys(g.Values)) {
		sample(b, g.Name, g.Label, v, g.Values[v])
	}
}

type counted struct {
	slog.Handler
	errors *Counter
}

// Errors answers a log handler that counts each error it is given in c, and
// passes everything on to next.
func Errors(next slog.Handler, c *Counter) slog.Handler { return counted{next, c} }

func (h counted) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		h.errors.Add("")
	}
	return h.Handler.Handle(ctx, r)
}

func (h counted) WithAttrs(attrs []slog.Attr) slog.Handler {
	return counted{h.Handler.WithAttrs(attrs), h.errors}
}

func (h counted) WithGroup(name string) slog.Handler {
	return counted{h.Handler.WithGroup(name), h.errors}
}
