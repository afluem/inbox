// Package mailauth checks who sent a message: SPF (RFC 7208), DKIM (RFC
// 6376) and DMARC alignment (RFC 7489).
package mailauth

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"blitiri.com.ar/go/spf"
	"github.com/emersion/go-msgauth/dkim"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/afluem/inbox/internal/store"
)

const (
	pass = "pass"
	fail = "fail"
	none = "none"
)

// Envelope is what the sending server said about itself. A zero IP means
// nobody recorded it, and SPF is not checked.
type Envelope struct {
	IP   netip.Addr
	Helo string
	From string
}

// Resolver asks DNS for the name it is given and for no other: a search
// domain of the server must not answer for the domain of a sender.
type Resolver struct{ *net.Resolver }

func rooted(name string) string { return strings.TrimSuffix(name, ".") + "." }

// LookupTXT answers the TXT records of a name.
func (r Resolver) LookupTXT(ctx context.Context, name string) ([]string, error) {
	return r.Resolver.LookupTXT(ctx, rooted(name))
}

// LookupMX answers the mail servers of a name.
func (r Resolver) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	return r.Resolver.LookupMX(ctx, rooted(name))
}

// LookupIPAddr answers the addresses of a name.
func (r Resolver) LookupIPAddr(ctx context.Context, name string) ([]net.IPAddr, error) {
	return r.Resolver.LookupIPAddr(ctx, rooted(name))
}

// LookupNetIP answers the addresses of a name in one family, or both.
func (r Resolver) LookupNetIP(ctx context.Context, network, name string) ([]netip.Addr, error) {
	return r.Resolver.LookupNetIP(ctx, network, rooted(name))
}

// Checker checks messages with one DNS resolver.
type Checker struct {
	DNS     spf.DNSResolver
	Timeout time.Duration
}

// Check answers what the message proves about the domain of its From
// address. Exact is set when the proof is for that domain itself, and
// not only for another domain of its organization, which DMARC takes
// unless the domain asks for strict alignment. Enforce is set when that domain asks receivers not to trust
// the message, or when DNS or its record could not say.
func (c Checker) Check(ctx context.Context, env Envelope, from string, raw io.Reader) store.Authentication {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	domain := domainOf(from)
	a := store.Authentication{Result: none, Domain: domain, SPF: none, DKIM: none}
	if ascii, err := idna.Lookup.ToASCII(domain); err != nil || ascii != domain {
		a.Enforce = true
		return a
	}
	var p policy
	var err error
	var wg sync.WaitGroup
	wg.Go(func() { p, err = c.policy(ctx, domain) })
	wg.Go(func() {
		if env.IP.IsValid() {
			result, _ := spf.CheckHostWithSender(net.IP(env.IP.Unmap().AsSlice()), env.Helo, env.From, spf.WithContext(ctx), spf.WithResolver(c.DNS))
			a.SPF = string(result)
		}
	})
	signatures, _ := dkim.VerifyWithOptions(raw, &dkim.VerifyOptions{MaxVerifications: 5, LookupTXT: func(name string) ([]string, error) { return c.DNS.LookupTXT(ctx, name) }})
	wg.Wait()

	a.DMARC = p.name
	spfDomain := env.Helo
	if d := domainOf(env.From); d != "" {
		spfDomain = d
	}
	aligned := a.SPF == pass && Aligned(spfDomain, domain, p.strictSPF)
	a.Exact = a.SPF == pass && Aligned(spfDomain, domain, true)
	for _, s := range signatures {
		if s.Err != nil {
			if a.DKIM == none {
				a.DKIM = fail
			}
			continue
		}
		a.DKIM = pass
		aligned = aligned || Aligned(s.Domain, domain, p.strictDKIM)
		a.Exact = a.Exact || Aligned(s.Domain, domain, true)
	}
	switch {
	case aligned:
		a.Result = pass
	case err != nil:
		a.Enforce = true
	case p.name != "":
		a.Result = fail
		a.Enforce = p.name != none
	}
	return a
}

// domainOf answers the domain of an address as DNS knows it, or as it is
// when DNS cannot know it.
func domainOf(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return ""
	}
	domain := strings.ToLower(address[at+1:])
	if ascii, err := idna.Lookup.ToASCII(domain); err == nil {
		return ascii
	}
	return domain
}

// policy is what a domain asks of the receivers of its mail; an empty
// name is nothing.
type policy struct {
	name                  string
	strictSPF, strictDKIM bool
}

var errUnreadable = errors.New("the DMARC record is unreadable")

// policy answers the DMARC policy of a domain, or of its organization
// when it has none.
func (c Checker) policy(ctx context.Context, domain string) (policy, error) {
	p, err := c.record(ctx, domain, "p")
	if org := organization(domain); err == nil && p.name == "" && org != domain {
		return c.record(ctx, org, "sp")
	}
	return p, err
}

// record reads the DMARC record of a domain. It ignores the tags it does
// not know and the case of the rest, since a domain that wrote p=Reject
// did ask for something; of several records, the strictest counts.
func (c Checker) record(ctx context.Context, domain, tag string) (policy, error) {
	var found policy
	list, err := c.DNS.LookupTXT(ctx, "_dmarc."+domain)
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		return found, nil
	}
	if err != nil {
		return found, err
	}
	names := []string{"", none, "quarantine", "reject"}
	for _, txt := range list {
		tags := map[string]string{}
		for pair := range strings.SplitSeq(strings.ToLower(txt), ";") {
			k, v, _ := strings.Cut(pair, "=")
			tags[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
		if first, _, _ := strings.Cut(strings.ToLower(txt), ";"); strings.Join(strings.Fields(first), "") != "v=dmarc1" {
			continue
		}
		name := tags["p"]
		if v := tags[tag]; v != "" {
			name = v
		}
		if name == "" || !slices.Contains(names, name) {
			return policy{}, errUnreadable
		}
		if slices.Index(names, name) > slices.Index(names, found.name) {
			found.name = name
		}
		found.strictSPF = found.strictSPF || tags["aspf"] == "s"
		found.strictDKIM = found.strictDKIM || tags["adkim"] == "s"
	}
	return found, nil
}

// Aligned reports whether an authenticated domain speaks for the domain
// of From: the same one when strict, the same organization otherwise.
func Aligned(authenticated, from string, strict bool) bool {
	authenticated = strings.ToLower(strings.TrimSuffix(authenticated, "."))
	if authenticated == "" || from == "" {
		return false
	}
	return authenticated == from || (!strict && organization(authenticated) == organization(from))
}

func organization(domain string) string {
	org, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil {
		return domain
	}
	return org
}
