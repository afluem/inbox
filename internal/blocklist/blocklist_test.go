package blocklist

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type zone map[string]string

func (z zone) LookupNetIP(_ context.Context, network, name string) ([]netip.Addr, error) {
	v, ok := z[name]
	switch {
	case network != "ip4":
		return nil, errors.New("asked for " + network)
	case !ok:
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	case v == "":
		return nil, &net.DNSError{Err: "server misbehaving", Name: name, IsTemporary: true}
	}
	return []netip.Addr{netip.MustParseAddr(v)}, nil
}

// turning is a zone that changes while a list is used.
type turning struct {
	mu  sync.Mutex
	now zone
}

func (z *turning) turn(to zone) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.now = to
}

func (z *turning) LookupNetIP(ctx context.Context, network, name string) ([]netip.Addr, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.now.LookupNetIP(ctx, network, name)
}

func (z zone) with(more zone) zone {
	all := zone{"2.0.0.127.list.example": "127.0.0.2"}
	for k, v := range z {
		all[k] = v
	}
	for k, v := range more {
		all[k] = v
	}
	return all
}

func TestCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		zone zone
		says string
	}{
		"a list that works":            {zone{"2.0.0.127.list.example": "127.0.0.2"}, "a block list is used"},
		"one that knows no address":    {zone{}, "it does not have the test address"},
		"one that has everybody":       {zone{"2.0.0.127.list.example": "127.0.0.2", "1.0.0.127.list.example": "127.0.0.2"}, "it has 127.0.0.1"},
		"one that refuses":             {zone{"2.0.0.127.list.example": "127.255.255.254"}, "it said 127.255.255.254"},
		"one that says too many":       {zone{"2.0.0.127.list.example": "127.255.255.255"}, "it does not answer questions from here"},
		"one whose DNS fails":          {zone{"2.0.0.127.list.example": ""}, "DNS did not answer"},
		"a domain that somebody parks": {zone{"2.0.0.127.list.example": "203.0.113.9", "1.0.0.127.list.example": "203.0.113.9"}, "it does not have the test address"},
	} {
		log := &bytes.Buffer{}
		l := New(tc.zone, []string{"list.example"}, slog.New(slog.NewTextHandler(log, nil)))
		usable := l.Check(t.Context())
		l.Check(t.Context())
		if usable != (name == "a list that works") || strings.Count(log.String(), "\n") != 1 || !strings.Contains(log.String(), tc.says) {
			t.Errorf("%s: %v, %s", name, usable, log)
		}
	}
}

func TestListed(t *testing.T) {
	for name, tc := range map[string]struct {
		zone zone
		ip   string
		want bool
	}{
		"listed":                {zone{"9.113.0.203.list.example": "127.0.0.4"}, "203.0.113.9", true},
		"not listed":            {zone{}, "203.0.113.9", false},
		"mapped into IPv6":      {zone{"9.113.0.203.list.example": "127.0.0.4"}, "::ffff:203.0.113.9", true},
		"IPv6":                  {zone{"9.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.list.example": "127.0.0.2"}, "2001:db8::9", true},
		"an answer from others": {zone{"9.113.0.203.list.example": "203.0.113.80"}, "203.0.113.9", false},
		"an error of the list":  {zone{"9.113.0.203.list.example": "127.255.255.254"}, "203.0.113.9", false},
		"an error of DNS":       {zone{"9.113.0.203.list.example": ""}, "203.0.113.9", false},
	} {
		l := New(tc.zone.with(nil), []string{"list.example"}, slog.New(slog.DiscardHandler))
		l.Check(t.Context())
		if got := l.Listed(t.Context(), netip.MustParseAddr(tc.ip)); (len(got) == 1) != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAListThatChanges(t *testing.T) {
	const test, never, sender = "2.0.0.127.list.example", "1.0.0.127.list.example", "9.113.0.203.list.example"
	ip := netip.MustParseAddr("203.0.113.9")
	for name, bad := range map[string]zone{
		"refuses":           {test: "127.255.255.255", sender: "127.255.255.255"},
		"has everybody":     {test: "127.0.0.2", never: "127.0.0.2", sender: "127.0.0.2"},
		"says 127.0.0.1":    {test: "127.0.0.1", never: "127.0.0.1", sender: "127.0.0.1"},
		"has 127.0.0.1 too": {test: "127.0.0.2", never: "127.0.0.4", sender: "127.0.0.4"},
	} {
		synctest.Test(t, func(t *testing.T) {
			good := zone{test: "127.0.0.2", sender: "127.0.0.4"}
			z := &turning{now: good}
			l := New(z, []string{"list.example"}, slog.New(slog.DiscardHandler))
			ctx, cancel := context.WithCancel(t.Context())
			go l.Run(ctx)
			synctest.Wait()
			if got := l.Listed(ctx, ip); len(got) != 1 {
				t.Errorf("a list that %s: before that %v", name, got)
			}
			z.turn(bad)
			if got := l.Listed(ctx, ip); got != nil {
				t.Errorf("a list that %s marks %v", name, got)
			}
			z.turn(good)
			time.Sleep(again + time.Second)
			synctest.Wait()
			if got := l.Listed(ctx, ip); len(got) != 1 && name != "says 127.0.0.1" {
				t.Errorf("a list that %s is not used again after %s", name, again)
			}
			cancel()
			synctest.Wait()
		})
	}
}

func TestKeyOfAListIsNotShown(t *testing.T) {
	const key = "k7w2m9q4x1c8v5b3n6z0a2s4d6"
	log := &bytes.Buffer{}
	z := zone{"2.0.0.127." + key + ".list.example": "127.0.0.2", "9.113.0.203." + key + ".list.example": "127.0.0.2"}
	l := New(z, []string{key + ".list.example"}, slog.New(slog.NewTextHandler(log, nil)))
	l.Check(t.Context())
	got := l.Listed(t.Context(), netip.MustParseAddr("203.0.113.9"))
	if !slices.Equal(got, []string{"list.example"}) || strings.Contains(log.String(), key) || !strings.Contains(log.String(), "list=list.example") {
		t.Errorf("%v, %s", got, log)
	}
}

func TestListedUsesOnlyWhatPassed(t *testing.T) {
	z := zone{"2.0.0.127.good.example": "127.0.0.2", "9.113.0.203.good.example": "127.0.0.2", "9.113.0.203.bad.example": "127.0.0.2"}
	l := New(z, []string{"bad.example", "good.example"}, slog.New(slog.DiscardHandler))
	ip := netip.MustParseAddr("203.0.113.9")
	if got := l.Listed(t.Context(), ip); got != nil {
		t.Errorf("before the check: %v", got)
	}
	l.Check(t.Context())
	if got := l.Listed(t.Context(), ip); !slices.Equal(got, []string{"good.example"}) {
		t.Errorf("after it: %v", got)
	}
	z["9.113.0.203.good.example"] = "127.255.255.255"
	l.Listed(t.Context(), ip)
	z["9.113.0.203.good.example"] = "127.0.0.2"
	if got := l.Listed(t.Context(), ip); got != nil {
		t.Errorf("after the list refused: %v", got)
	}
	var none *Lists
	if got := none.Listed(t.Context(), ip); got != nil {
		t.Errorf("without lists: %v", got)
	}
}
