package smtpd

import (
	"net/netip"
	"sync"
	"time"
)

const (
	// perMinute and perDay are how many messages one network may hand over,
	// and perInbox how many an inbox takes in 24 hours. One inbox takes more
	// than one network can send, so that nobody alone shuts it for others.
	perMinute = 60
	perDay    = 5_000
	perInbox  = 10_000

	day = 24 * time.Hour

	// maxCounted is how many networks or inboxes a window remembers.
	maxCounted = 10_000
)

// window counts what each key did, in memory, for a stretch of time that
// starts with the first thing it did.
type window[K comparable] struct {
	span time.Duration
	most int
	mu   sync.Mutex
	seen map[K]tally
}

type tally struct {
	from time.Time
	n    int
}

func newWindow[K comparable](span time.Duration, most int) *window[K] {
	return &window[K]{span: span, most: most, seen: map[K]tally{}}
}

func (w *window[K]) over(t tally, now time.Time) bool { return now.Sub(t.from) >= w.span }

// full reports whether a key has done all it may for now.
func (w *window[K]) full(key K, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.seen[key]
	return t.n >= w.most && !w.over(t, now)
}

func (w *window[K]) add(key K, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, known := w.seen[key]
	if !known && len(w.seen) >= maxCounted {
		w.prune(now)
	}
	if !known || w.over(t, now) {
		t = tally{from: now}
	}
	t.n++
	w.seen[key] = t
}

// prune forgets the keys whose time is over, and without one, the key that
// did least, so that nobody gets a new start by coming from many places.
func (w *window[K]) prune(now time.Time) {
	var least K
	fewest := 0
	for key, t := range w.seen {
		if w.over(t, now) {
			delete(w.seen, key)
			continue
		}
		if fewest == 0 || t.n < fewest {
			least, fewest = key, t.n
		}
	}
	if len(w.seen) >= maxCounted {
		delete(w.seen, least)
	}
}

// limits are what the server remembers of who sends and what receives.
type limits struct {
	minute, day *window[netip.Prefix]
	inboxes     *window[string]
}

func newLimits() limits {
	return limits{newWindow[netip.Prefix](time.Minute, perMinute), newWindow[netip.Prefix](day, perDay), newWindow[string](day, perInbox)}
}

// sends notes a message from a network, unless it has sent too many.
func (l limits) sends(from netip.Prefix, now time.Time) bool {
	if l.minute.full(from, now) || l.day.full(from, now) {
		return false
	}
	l.minute.add(from, now)
	l.day.add(from, now)
	return true
}
