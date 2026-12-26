// Package blocklist asks DNS block lists (RFC 5782) about the servers that
// send mail here. A list that does not answer, or answers with an error,
// lists nobody.
package blocklist

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	timeout = 3 * time.Second
	hourly  = time.Hour
	again   = 5 * time.Minute

	shortestKey = 20
)

var (
	answers = netip.MustParsePrefix("127.0.0.0/8")
	refused = netip.MustParsePrefix("127.255.255.0/24")

	known = netip.MustParseAddr("127.0.0.2")
	never = netip.MustParseAddr("127.0.0.1")
)

// Resolver asks DNS for the addresses of a name.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, name string) ([]netip.Addr, error)
}

// Lists are the block lists of an instance. It uses one only while the
// list passes the test of RFC 5782: it has 127.0.0.2 and not 127.0.0.1.
type Lists struct {
	dns   Resolver
	zones []string
	log   *slog.Logger

	// lost says that a list was taken out of use between two checks.
	lost chan struct{}

	mu     sync.Mutex
	usable map[string]bool
	said   map[string]string
}

// New answers the lists of the zones. None is used before Check.
func New(dns Resolver, zones []string, log *slog.Logger) *Lists {
	return &Lists{dns: dns, zones: zones, log: log, lost: make(chan struct{}, 1), usable: map[string]bool{}, said: map[string]string{}}
}

// Run checks the lists every hour until ctx ends, and sooner while one is
// not used.
func (l *Lists) Run(ctx context.Context) {
	if l == nil || len(l.zones) == 0 {
		return
	}
	for {
		wait := again
		if l.Check(ctx) {
			wait = hourly
		}
		if !l.rest(ctx, wait) {
			return
		}
	}
}

// rest waits for the next check, which comes sooner when a list is lost
// meanwhile. It reports whether ctx still runs.
func (l *Lists) rest(ctx context.Context, wait time.Duration) bool {
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case <-l.lost:
			t.Reset(again)
		}
	}
}

// Check tests every list and reports whether all of them are used.
func (l *Lists) Check(ctx context.Context) bool {
	var wg sync.WaitGroup
	for _, zone := range l.zones {
		wg.Go(func() {
			problem := l.test(ctx, zone)
			if ctx.Err() == nil {
				l.settle(ctx, zone, problem)
			}
		})
	}
	wg.Wait()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, zone := range l.zones {
		if !l.usable[zone] {
			return false
		}
	}
	return true
}

func (l *Lists) test(ctx context.Context, zone string) string {
	has, err := l.ask(ctx, zone, known)
	switch {
	case err != nil:
		return err.Error()
	case !has:
		return "it does not have the test address 127.0.0.2"
	}
	has, err = l.ask(ctx, zone, never)
	switch {
	case err != nil:
		return err.Error()
	case has:
		return everybody
	}
	return ""
}

func (l *Lists) settle(ctx context.Context, zone, problem string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	was, before := l.said[zone]
	l.usable[zone], l.said[zone] = problem == "", problem
	switch {
	case before && was == problem:
	case problem != "":
		l.log.WarnContext(ctx, "a block list is not used", "list", named(zone), "problem", problem)
	default:
		l.log.InfoContext(ctx, "a block list is used", "list", named(zone))
	}
}

// Listed answers the lists that have an address, in the order of the
// setting. An error is no listing, and one that a list gives together with
// everybody else counts for nobody.
func (l *Lists) Listed(ctx context.Context, ip netip.Addr) []string {
	if l == nil {
		return nil
	}
	found := make([]string, len(l.zones))
	var wg sync.WaitGroup
	for i, zone := range l.zones {
		l.mu.Lock()
		use := l.usable[zone]
		l.mu.Unlock()
		if !use {
			continue
		}
		wg.Go(func() {
			has, err := l.ask(ctx, zone, ip)
			if has && err == nil {
				var all bool
				if all, err = l.ask(ctx, zone, never); err == nil && all {
					l.lose(ctx, zone, everybody)
					return
				}
			}
			switch {
			case errors.Is(err, errRefused):
				l.lose(ctx, zone, err.Error())
			case has:
				found[i] = named(zone)
			}
		})
	}
	wg.Wait()
	var lists []string
	for _, zone := range found {
		if zone != "" {
			lists = append(lists, zone)
		}
	}
	return lists
}

const everybody = "it has 127.0.0.1, so it may have every address"

var errRefused = errors.New("it does not answer questions from here")

// lose takes a list out of use until it passes the test again.
func (l *Lists) lose(ctx context.Context, zone, problem string) {
	l.settle(ctx, zone, problem)
	select {
	case l.lost <- struct{}{}:
	default:
	}
}

func (l *Lists) ask(ctx context.Context, zone string, ip netip.Addr) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	got, err := l.dns.LookupNetIP(ctx, "ip4", reversed(ip)+"."+zone)
	var missing *net.DNSError
	if errors.As(err, &missing) && missing.IsNotFound {
		return false, nil
	}
	if err != nil {
		return false, errors.New("DNS did not answer for it")
	}
	has := false
	for _, a := range got {
		a = a.Unmap()
		if refused.Contains(a) {
			return false, fmt.Errorf("%w: it said %s", errRefused, a)
		}
		has = has || answers.Contains(a) && a != never
	}
	return has, nil
}

// named answers a zone without the key that some lists take as its first
// label, since messages and the log show it.
func named(zone string) string {
	if key, rest, ok := strings.Cut(zone, "."); ok && len(key) >= shortestKey {
		return rest
	}
	return zone
}

func reversed(ip netip.Addr) string {
	ip = ip.Unmap().WithZone("")
	var parts []string
	if ip.Is4() {
		for _, b := range ip.As4() {
			parts = append([]string{fmt.Sprint(b)}, parts...)
		}
		return strings.Join(parts, ".")
	}
	b := ip.As16()
	for _, digit := range hex.EncodeToString(b[:]) {
		parts = append([]string{string(digit)}, parts...)
	}
	return strings.Join(parts, ".")
}
