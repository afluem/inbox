package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/afluem/carrier"

	"github.com/afluem/inbox/internal/store"
)

const (
	policyBytes = 64 << 10
	// policyTimeout is for the whole of a policy: its address, the
	// connection and the file.
	policyTimeout = 10 * time.Second
	// policyRefresh is the age at which a policy is fetched again though its
	// id did not change.
	policyRefresh = 24 * time.Hour
	// policyPause is how long after a failed fetch the next one waits.
	policyPause = 5 * time.Minute
	// policyLongest is the longest max_age there is, a year.
	policyLongest = 31557600 * time.Second
)

// Policies finds the MTA-STS policies (RFC 8461) of the domains mail goes
// to, and keeps them for as long as each asks.
type Policies struct {
	DB       *store.DB
	Resolver interface {
		LookupTXT(ctx context.Context, name string) ([]string, error)
		LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	}
	Log *slog.Logger
	Now func() time.Time
	// Allowed chooses the addresses a policy may come from; without it they
	// are the public ones.
	Allowed func(netip.Addr) bool
	// Dial connects to such an address, and Roots verify who answers; both
	// have a default.
	Dial  func(ctx context.Context, network, address string) (net.Conn, error)
	Roots *x509.CertPool

	mu     sync.Mutex
	paused map[string]time.Time
}

// For answers the policy of a domain, or nil without one. A policy that is
// kept applies until it expires, also when DNS or its server does not
// answer; only a domain never seen before then counts as one without.
func (p *Policies) For(ctx context.Context, domain string) (*carrier.TLSPolicy, error) {
	kept, err := store.GetTLSPolicy(ctx, p.DB.Read(), domain)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	now := p.Now()
	if !now.Before(kept.ExpiresAt) {
		kept = store.TLSPolicy{}
	}
	id := p.id(ctx, domain)
	if id == "" || id == kept.ID && now.Sub(kept.FetchedAt) < policyRefresh || p.waits(domain, now) {
		return read(kept)
	}
	body, err := p.fetch(ctx, domain)
	var policy *carrier.TLSPolicy
	var lasts time.Duration
	if err == nil {
		policy, lasts, err = parsePolicy(id, body)
	}
	if err != nil {
		p.pause(domain, now)
		p.Log.WarnContext(ctx, "no MTA-STS policy from its server", "domain", domain, "kept", kept.Body != "", "error", err)
		return read(kept)
	}
	return policy, p.DB.Write(ctx, func(q store.Q) error {
		return store.SaveTLSPolicy(ctx, q, store.TLSPolicy{Domain: domain, ID: id, Body: body, FetchedAt: now, ExpiresAt: now.Add(lasts)})
	})
}

var errUnnamed = errors.New("asks for verified TLS (MTA-STS), and its policy names none of its mail servers")

func (d Direct) policy(ctx context.Context, domain string) (*carrier.TLSPolicy, error) {
	if d.Policies == nil {
		return nil, nil
	}
	return d.Policies.For(ctx, strings.ToLower(domain))
}

// explained says why a server that has to prove its name got nothing.
func explained(host string, err error) error {
	switch {
	case errors.Is(err, carrier.ErrNoStartTLS):
		return fmt.Errorf("the domain asks for verified TLS (MTA-STS), and %s offers none: %w", host, err)
	case errors.Is(err, carrier.ErrTLSHandshake):
		return fmt.Errorf("the certificate or the TLS of %s does not hold: %w", host, err)
	}
	return err
}

// report logs what a policy that its domain still tests would refuse.
func (d Direct) report(ctx context.Context, domain string, policy *carrier.TLSPolicy, s *carrier.Session) {
	if policy == nil || policy.Enforce || policy.Matches(s.Host()) && s.Verified() {
		return
	}
	d.Policies.Log.InfoContext(ctx, "the MTA-STS policy that this domain tests would refuse its server", "domain", domain, "server", s.Host(), "named", policy.Matches(s.Host()), "verified", s.Verified())
}

func read(kept store.TLSPolicy) (*carrier.TLSPolicy, error) {
	if kept.Body == "" {
		return nil, nil
	}
	policy, _, err := parsePolicy(kept.ID, kept.Body)
	return policy, err
}

var policyID = regexp.MustCompile("^[A-Za-z0-9]{1,32}$")

// id answers the id of the policy that DNS announces, or nothing when it
// announces none or does not answer.
func (p *Policies) id(ctx context.Context, domain string) string {
	list, err := p.Resolver.LookupTXT(ctx, "_mta-sts."+domain)
	if err != nil {
		return ""
	}
	list = slices.DeleteFunc(slices.Clone(list), func(txt string) bool {
		first, _, _ := strings.Cut(txt, ";")
		return strings.TrimRight(first, " \t") != "v=STSv1"
	})
	if len(list) != 1 {
		return ""
	}
	for pair := range strings.SplitSeq(list[0], ";") {
		if k, v, _ := strings.Cut(strings.TrimSpace(pair), "="); k == "id" && policyID.MatchString(v) {
			return v
		}
	}
	return ""
}

func (p *Policies) waits(domain string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.paused[domain])
}

func (p *Policies) pause(domain string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused == nil {
		p.paused = map[string]time.Time{}
	}
	for d, until := range p.paused {
		if !now.Before(until) {
			delete(p.paused, d)
		}
	}
	p.paused[domain] = now.Add(policyPause)
}

// fetch asks the server of a policy for it, over HTTPS with a certificate
// that verifies. It follows no redirect.
func (p *Policies) fetch(ctx context.Context, domain string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, policyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://mta-sts."+domain+"/.well-known/mta-sts.txt", http.NoBody)
	if err != nil {
		return "", err
	}
	client := http.Client{
		Transport:     &http.Transport{DialContext: p.connect, DisableKeepAlives: true, MaxResponseHeaderBytes: policyBytes, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: p.Roots}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("it answered %s", res.Status)
	}
	if kind, _, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err != nil || kind != "text/plain" {
		return "", fmt.Errorf("it answered %q and not text/plain", res.Header.Get("Content-Type"))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, policyBytes+1))
	if err == nil && len(body) > policyBytes {
		err = errors.New("it is longer than 64 KB")
	}
	return string(body), err
}

func (p *Policies) connect(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := p.Resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	allowed, dial := p.Allowed, p.Dial
	if allowed == nil {
		allowed = carrier.PublicOnly
	}
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	last := errors.New("it has no address")
	for _, a := range addresses[:min(len(addresses), addressesPerHost)] {
		if a = a.Unmap(); !allowed(a) {
			last = fmt.Errorf("it has an address that is not public, %s", a)
			continue
		}
		conn, err := dial(ctx, network, net.JoinHostPort(a.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

// parsePolicy reads a policy and how long it lasts; a policy in mode none
// is nil. Of a field that is there twice the first counts, and an unknown
// one is ignored.
func parsePolicy(id, body string) (*carrier.TLSPolicy, time.Duration, error) {
	fields := map[string]string{}
	var hosts []string
	for line := range strings.Lines(body) {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if _, twice := fields[k]; !twice {
			fields[k] = v
		}
		if k == "mx" {
			hosts = append(hosts, v)
		}
	}
	seconds, err := strconv.ParseUint(fields["max_age"], 10, 63)
	mode := fields["mode"]
	switch {
	case fields["version"] != "STSv1":
		return nil, 0, errors.New("the policy has no version STSv1")
	case err != nil:
		return nil, 0, errors.New("the policy has no max_age")
	case !slices.Contains([]string{"enforce", "testing", "none"}, mode):
		return nil, 0, errors.New("the policy has no mode")
	case mode != "none" && len(hosts) == 0:
		return nil, 0, errors.New("the policy names no mail server")
	}
	lasts := time.Duration(min(seconds, uint64(policyLongest/time.Second))) * time.Second
	if mode == "none" {
		return nil, lasts, nil
	}
	return &carrier.TLSPolicy{Type: carrier.PolicySTS, ID: id, Enforce: mode == "enforce", MX: hosts}, lasts, nil
}
