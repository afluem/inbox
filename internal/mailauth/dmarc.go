package mailauth

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"

	"blitiri.com.ar/go/spf"
)

// labels is how many labels of a long name a walk goes on with, so that no
// name takes more than eight queries (RFC 9989, section 4.10).
const labels = 7

const (
	quarantine = "quarantine"
	reject     = "reject"
)

var errUnreadable = errors.New("the DMARC record is unreadable")

// record is the DMARC record of a domain. One that is void does not say
// what to do with mail, nor where to report that.
type record struct {
	domain, text          string
	p, sp, np             string
	psd                   string
	strictSPF, strictDKIM bool
	testing, reports      bool
	void                  bool
}

// policy is what a domain asks of the receivers of a message; an empty
// name is nothing.
type policy struct {
	name                  string
	strictSPF, strictDKIM bool
}

type answer struct {
	record *record
	// several stands for the records of a name that has more than one,
	// which count as none.
	several *record
	err     error
}

// reader reads DMARC records, each name once.
type reader struct {
	dns  spf.DNSResolver
	read map[string]answer
}

func (r *reader) at(ctx context.Context, domain string) answer {
	a, ok := r.read[domain]
	if !ok {
		a = r.ask(ctx, domain)
		r.read[domain] = a
	}
	return a
}

func (r *reader) ask(ctx context.Context, domain string) answer {
	list, err := r.dns.LookupTXT(ctx, "_dmarc."+domain)
	if missing(err) {
		return answer{}
	}
	if err != nil {
		return answer{err: err}
	}
	list = slices.DeleteFunc(slices.Clone(list), func(txt string) bool { return !versioned(txt) })
	switch len(list) {
	case 0:
		return answer{}
	case 1:
		return answer{record: parse(domain, list[0])}
	default:
		return answer{several: &record{domain: domain, text: strings.Join(list, " | "), void: true}}
	}
}

func missing(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound
}

func versioned(txt string) bool {
	first, _, _ := strings.Cut(txt, ";")
	k, v, _ := strings.Cut(first, "=")
	return strings.EqualFold(strings.TrimSpace(k), "v") && strings.TrimSpace(v) == "DMARC1"
}

// parse reads a record. It ignores the tags it does not know, among them
// pct, which RFC 9989 took away, and the case of the rest.
func parse(domain, txt string) *record {
	tags := map[string]string{}
	for pair := range strings.SplitSeq(txt, ";") {
		k, v, _ := strings.Cut(pair, "=")
		tags[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	is := func(tag, value string) bool { return strings.EqualFold(tags[tag], value) }
	r := &record{
		domain: domain, text: txt, p: strings.ToLower(tags["p"]), sp: strings.ToLower(tags["sp"]), np: strings.ToLower(tags["np"]), psd: strings.ToLower(tags["psd"]),
		strictSPF: is("aspf", "s"), strictDKIM: is("adkim", "s"), testing: is("t", "y"),
		reports: slices.ContainsFunc(strings.Split(tags["rua"], ","), reportable),
	}
	known := []string{none, quarantine, reject}
	if !slices.Contains(known, r.p) || r.sp != "" && !slices.Contains(known, r.sp) || r.np != "" && !slices.Contains(known, r.np) {
		r.p, r.sp, r.np, r.void = none, "", "", !r.reports
	}
	return r
}

func reportable(uri string) bool {
	u, err := url.Parse(strings.TrimSpace(uri))
	return err == nil && u.Scheme != "" && (u.Opaque != "" || u.Host != "")
}

// walk is what the DNS tree walk of RFC 9989 found from a domain up, from
// the longest name to the shortest. An err means that DNS did not answer
// for a name, and that the walk ended there.
type walk struct {
	start   string
	found   []record
	several *record
	err     error
}

// walk looks for the DMARC records of a domain and of the domains above it.
// A name of one label whose server does not answer counts as one without a
// record: mail does not wait because of a registry.
func (r *reader) walk(ctx context.Context, domain string) walk {
	w := walk{start: domain}
	for name := domain; name != ""; name = above(name) {
		a := r.at(ctx, name)
		if a.err != nil && (name == domain || strings.Contains(name, ".")) {
			w.err = a.err
			return w
		}
		if w.several == nil {
			w.several = a.several
		}
		if a.record != nil {
			w.found = append(w.found, *a.record)
			if a.record.psd == "y" || a.record.psd == "n" {
				return w
			}
		}
	}
	return w
}

// above answers the next name of a walk, which ends with an empty one.
func above(name string) string {
	parts := strings.Split(name, ".")
	return strings.Join(parts[max(1, len(parts)-labels):], ".")
}

// organization answers the organizational domain of where a walk started.
func (w walk) organization() string {
	for _, r := range w.found {
		if r.psd == "n" {
			return r.domain
		}
		if under, ok := strings.CutSuffix(w.start, "."+r.domain); ok && r.psd == "y" {
			return under[strings.LastIndexByte(under, '.')+1:] + "." + r.domain
		}
	}
	if n := len(w.found); n > 0 {
		return w.found[n-1].domain
	}
	return w.start
}

// applied answers the record that speaks for where a walk started: its own,
// the one of its organization, or the one of the public suffix above that.
func (w walk) applied() (record, bool) {
	if len(w.found) == 0 {
		return record{}, false
	}
	if w.found[0].domain == w.start {
		return w.found[0], true
	}
	org := w.organization()
	if at := slices.IndexFunc(w.found, func(r record) bool { return r.domain == org }); at >= 0 {
		return w.found[at], true
	}
	return w.found[len(w.found)-1], true
}

// policy answers what the domain where a walk started asks for. An error
// means that nobody can say.
func (r *reader) policy(ctx context.Context, w walk) (policy, error) {
	found, ok := w.applied()
	own := ok && found.domain == w.start
	if w.err != nil && !own {
		return policy{}, w.err
	}
	if !ok && w.several != nil || ok && found.void {
		return policy{}, errUnreadable
	}
	if !ok {
		return policy{}, nil
	}
	name := found.p
	if !own {
		if found.sp != "" {
			name = found.sp
		}
		if found.np != "" && found.np != name {
			exists, err := r.exists(ctx, w.start)
			if err != nil {
				return policy{}, err
			}
			if !exists {
				name = found.np
			}
		}
	}
	if found.testing {
		switch name {
		case reject:
			name = quarantine
		case quarantine:
			name = none
		}
	}
	return policy{name: name, strictSPF: found.strictSPF, strictDKIM: found.strictDKIM}, nil
}

// exists reports whether DNS has anything that a domain with mail or a site
// has. The resolver does not tell a name that does not exist from one that
// has other records.
func (r *reader) exists(ctx context.Context, domain string) (bool, error) {
	for _, look := range []func() (int, error){
		func() (int, error) { l, err := r.dns.LookupIPAddr(ctx, domain); return len(l), err },
		func() (int, error) { l, err := r.dns.LookupMX(ctx, domain); return len(l), err },
		func() (int, error) { l, err := r.dns.LookupTXT(ctx, domain); return len(l), err },
	} {
		n, err := look()
		if err == nil && n > 0 {
			return true, nil
		}
		if err != nil && !missing(err) {
			return false, err
		}
	}
	return false, nil
}

// aligned reports whether an authenticated domain speaks for the author of
// a message: the same domain when strict, one of the same organization
// otherwise. It walks from the authenticated domain only when that can be
// of the organization.
func (r *reader) aligned(ctx context.Context, authenticated string, author walk, strict bool) (bool, error) {
	if authenticated == author.start || strict || authenticated == "" {
		return authenticated == author.start && authenticated != "", nil
	}
	if author.err != nil {
		return false, author.err
	}
	org := author.organization()
	if authenticated != org && !strings.HasSuffix(authenticated, "."+org) {
		return false, nil
	}
	w := r.walk(ctx, authenticated)
	return w.err == nil && w.organization() == org, w.err
}

// Published is the DMARC record that speaks for a domain.
type Published struct {
	// Domain is where the record is: the domain, or one above it. It is
	// empty when neither publishes one.
	Domain string
	Text   string
	// Policy is what it asks for, or empty when nobody can read that.
	Policy string
}

// Published looks for the DMARC record of a domain as receivers do. The one
// of a public suffix is not of the domain. An error means that DNS did not
// say, which is not the same as no record.
func (c Checker) Published(ctx context.Context, domain string) (Published, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	records := &reader{dns: c.DNS, read: map[string]answer{}}
	w := records.walk(ctx, domain)
	found, ok := w.applied()
	if ok && found.domain != domain && found.psd == "y" {
		ok = false
	}
	if w.err != nil && (!ok || found.domain != domain) {
		return Published{}, w.err
	}
	if !ok && w.several != nil {
		return Published{Domain: w.several.domain, Text: w.several.text}, nil
	}
	if !ok {
		return Published{}, nil
	}
	p, err := records.policy(ctx, w)
	if err != nil && !errors.Is(err, errUnreadable) {
		return Published{}, err
	}
	return Published{Domain: found.domain, Text: found.text, Policy: p.name}, nil
}
