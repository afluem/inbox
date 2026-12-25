package inbox

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/store"
)

const (
	dmarc   = "DMARC"
	dkim    = "DKIM"
	reverse = "Reverse DNS"

	// checkedFor is how long the answer of DNS about a domain with inboxes
	// stands, missedFor how long one without the DMARC record or without
	// an answer does, and pendingFor how long one with a new key does.
	checkedFor = 24 * time.Hour
	missedFor  = time.Hour
	pendingFor = 10 * time.Minute

	unknown = "unknown"
	silent  = "DNS did not answer"
)

// unanswered answers an error only when DNS did not say, which is not the
// same as saying that there is no such record.
func unanswered(err error) error {
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		return nil
	}
	return err
}

// delivers reports whether the instance hands mail to the servers of the
// recipients itself.
func (s *Service) delivers() bool {
	r := s.Relay()
	return r != nil && r.Direct
}

// KeepChecked asks DNS about the domains with inboxes, a day after the last
// time, until ctx ends.
func (s *Service) KeepChecked(ctx context.Context, every time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every + rand.N(every/2)): //nolint:gosec // G404: spreads lookups, and guards nothing
		}
		if err := s.CheckDue(ctx, 2*time.Second); err != nil && ctx.Err() == nil {
			s.Log.ErrorContext(ctx, "checks of the domains", "error", err)
		}
	}
}

// CheckDue checks the domains whose last answer is old, one after the other
// with a pause of up to the one given, so that many do not ask at once.
func (s *Service) CheckDue(ctx context.Context, pause time.Duration) error {
	list, err := store.ListDomains(ctx, s.DB.Read())
	if err != nil {
		return err
	}
	for _, d := range list {
		if !s.due(d) {
			continue
		}
		if err := s.refresh(ctx, d); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rand.N(pause + 1)): //nolint:gosec // G404: spreads lookups, and guards nothing
		}
	}
	return nil
}

func (s *Service) due(d store.Domain) bool {
	if d.Name == config.Local {
		return false
	}
	age := s.Now().Sub(d.CheckedAt)
	sends, delivers := s.Relay() != nil, s.delivers()
	if delivers && d.Signing.Next != nil {
		return age >= pendingFor
	}
	if d.Inboxes == 0 {
		return false
	}
	record, known := checkNamed(d.Checks, dmarc)
	_, reversed := checkNamed(d.Checks, reverse)
	if sends && !known || delivers != reversed {
		return true
	}
	if sends && (record.Missing || record.Status == unknown) {
		return age >= missedFor
	}
	return age >= checkedFor
}

func checkNamed(checks []store.Check, name string) (store.Check, bool) {
	at := slices.IndexFunc(checks, func(c store.Check) bool { return c.Name == name })
	if at < 0 {
		return store.Check{}, false
	}
	return checks[at], true
}

// refresh asks DNS about a domain and its keys, and stores the answer. A
// new key whose record DNS answers signs from then on.
func (s *Service) refresh(ctx context.Context, d store.Domain) error {
	published, gone := false, []string(nil)
	if s.delivers() {
		published, gone = s.keysInDNS(ctx, d)
	}
	keys := turned(d.Signing, published, gone, s.Now())
	checks := s.records(ctx, store.Domain{Name: d.Name, Checks: d.Checks, Signing: keys})
	return s.DB.Write(ctx, func(q store.Q) error {
		now, err := store.GetSigning(ctx, q, d.Name)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := store.SaveChecks(ctx, q, d.Name, checks, s.Now()); err != nil || !published && len(gone) == 0 {
			return err
		}
		published = published && now.Next != nil && now.Next.Selector == d.Signing.Next.Selector
		if err := store.SaveSigning(ctx, q, d.Name, turned(now, published, gone, s.Now())); err != nil || !published {
			return err
		}
		return s.log(ctx, q, itself, "domain.key_used", d.Name, now.Next.Selector)
	})
}

// records asks DNS for everything at once.
func (s *Service) records(ctx context.Context, d store.Domain) []store.Check {
	ctx, cancel := context.WithTimeout(ctx, s.Mail.Timeout)
	defer cancel()
	looks := []func(context.Context, string) (store.Check, error){s.checkMX}
	if !s.receivesOverHTTP(ctx, d.Name) {
		looks = append(looks, s.checkServer)
	}
	switch {
	case s.delivers():
		looks = append(looks, s.checkSPF, s.checkDMARC, func(ctx context.Context, name string) (store.Check, error) { return s.checkDKIM(ctx, name, d.Signing) }, s.checkReverse)
	case s.Relay() != nil:
		looks = append(looks, s.checkSPF, s.checkDMARC, func(context.Context, string) (store.Check, error) { return s.checkRelayed(d.Name, d.Signing), nil })
	}
	checks := make([]store.Check, len(looks))
	var wg sync.WaitGroup
	for i, look := range looks {
		wg.Go(func() {
			c, err := look(ctx, d.Name)
			if err != nil {
				c = stands(c, d.Checks)
			}
			checks[i] = c
		})
	}
	wg.Wait()
	return checks
}

// stands answers what a check without an answer of DNS says: what the last
// one said, when that was not that the record is missing.
func stands(c store.Check, before []store.Check) store.Check {
	last, ok := checkNamed(before, c.Name)
	if ok && last.Status != unknown && !last.Missing && last.Host == c.Host {
		last.Detail = silent + ". This is what it said before"
		return last
	}
	c.Status, c.Detail, c.Found, c.Missing = unknown, silent, "", false
	return c
}

// declaration is the DMARC record to publish for a domain that has none. It
// asks for no reports, since only a person knows an address that reads them.
const declaration = "v=DMARC1; p=quarantine"

func (s *Service) checkDMARC(ctx context.Context, name string) (store.Check, error) {
	c := store.Check{Name: dmarc, Host: "TXT _dmarc." + name, Expected: declaration, Status: "warn"}
	p, err := s.Mail.Published(ctx, name)
	if err != nil {
		return c, err
	}
	c.Found = p.Text
	switch {
	case p.Domain == "":
		c.Missing, c.Detail = true, "Others can send mail that looks like yours. What an agent writes to other servers waits for a person"
	case p.Policy == "":
		c.Detail = "Receivers cannot read what this record asks for"
	default:
		c.Host, c.Expected, c.Status = "TXT _dmarc."+p.Domain, p.Text, "ok"
	}
	return c, nil
}

// checkDKIM looks for the key that signs mail of a domain.
func (s *Service) checkDKIM(ctx context.Context, name string, keys store.Signing) (store.Check, error) {
	c := store.Check{Name: dkim, Host: "TXT " + keyHost(selectorOf(keys), name), Status: "warn"}
	var err error
	if c.Expected, err = s.keyRecord(ctx, keys); err != nil {
		c.Detail = "The signing key cannot be read"
		return c, nil
	}
	c.Found, err = s.text(ctx, keyHost(selectorOf(keys), name), "v=dkim1")
	switch {
	case c.Found == "":
		c.Missing, c.Detail = err == nil, "Gmail and Yahoo refuse unsigned mail from those who send a lot"
	case !sameKey(c.Found, c.Expected):
		c.Detail = "This is another key"
	default:
		c.Status = "ok"
	}
	return c, err
}

// checkRelayed says whether the relay signs with a domain, as the last test
// that came back shows. DNS cannot tell, since the relay chose the selector.
func (s *Service) checkRelayed(name string, keys store.Signing) store.Check {
	c := store.Check{Name: dkim, Host: "TXT _domainkey." + name, Expected: "Given by your sending service", Hint: true, Status: unknown, Detail: "A test on the Sending page tells whether your service signs with this domain"}
	last, r := keys.Relayed, s.Relay()
	if last == nil || r == nil || last.Through != through(*r) {
		return c
	}
	c.Status, c.Detail = "warn", unaligned(last.Signer, name)
	if last.Signer != "" {
		c.Found = "d=" + last.Signer
	}
	if last.Aligned {
		c.Status, c.Detail = "ok", ""
	}
	return c
}

// unaligned says what is wrong with mail of a domain that no signature of
// that domain covers.
func unaligned(signer, domain string) string {
	if signer == "" {
		return "The message has no DKIM signature that verifies. Set up DKIM for " + domain + ", since SPF alone fails when a message is forwarded"
	}
	return "The DKIM signature is of " + signer + " and not of " + domain + ". Verify " + domain + " at your sending service, since SPF alone fails when a message is forwarded"
}

// signedBy notes the signature of a test message that a relay sent, once it
// came back.
func (s *Service) signedBy(ctx context.Context, domain string, auth store.Authentication) error {
	r := s.Relay()
	if r == nil || r.Direct {
		return nil
	}
	return s.DB.Write(ctx, func(q store.Q) error {
		d, err := store.GetDomain(ctx, q, domain)
		if err != nil {
			return err
		}
		d.Signing.Relayed = &store.RelayedKey{Through: through(*r), Signer: auth.Signer, Aligned: auth.SignerAligned}
		if err := store.SaveSigning(ctx, q, domain, d.Signing); err != nil || d.CheckedAt.IsZero() {
			return err
		}
		d.Checks = slices.DeleteFunc(d.Checks, func(c store.Check) bool { return c.Name == dkim })
		return store.SaveChecks(ctx, q, domain, append(d.Checks, s.checkRelayed(domain, d.Signing)), d.CheckedAt)
	})
}

// checkReverse looks from the name of the server to its addresses and back,
// as receivers do.
func (s *Service) checkReverse(ctx context.Context, _ string) (store.Check, error) {
	c := store.Check{Name: reverse, Host: "PTR of this server", Expected: s.Config.Hostname, Status: "warn", Detail: "Gmail and others refuse mail without it; your server provider sets it"}
	ips, err := s.Mail.DNS.LookupIPAddr(ctx, s.Config.Hostname)
	if len(ips) == 0 {
		return c, unanswered(err)
	}
	for _, ip := range ips {
		names, err := s.Mail.DNS.LookupAddr(ctx, ip.String())
		c.Host, c.Found = "PTR "+ip.String(), ""
		if unanswered(err) != nil {
			return c, err
		}
		if !slices.ContainsFunc(names, func(n string) bool {
			c.Found = strings.ToLower(strings.TrimSuffix(n, "."))
			return c.Found == s.Config.Hostname
		}) {
			return c, nil
		}
	}
	c.Status, c.Detail = "ok", ""
	return c, nil
}

// undeclared answers why a message of a key or an agent waits though the
// rules let it out, or "": its domain publishes no DMARC record, so it goes
// to spam or is refused, and others write as the domain. It uses what DNS
// said last and asks nothing.
func (s *Service) undeclared(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, recipients []string) string {
	if a.Kind != APIKey && a.Kind != Agent || inbox.Domain == config.Local {
		return ""
	}
	d, err := store.GetDomain(ctx, q, inbox.Domain)
	if err == nil {
		if c, _ := checkNamed(d.Checks, dmarc); !c.Missing {
			return ""
		}
		asked := make([]string, len(recipients))
		for i, r := range recipients {
			asked[i] = inboxAddress(r)
		}
		var known map[string]string
		if known, err = store.FindInboxes(ctx, q, asked); err == nil {
			if !slices.ContainsFunc(asked, func(r string) bool { return known[r] == "" }) {
				return ""
			}
			return inbox.Domain + " has no DMARC record, so others can write as it. Publish " + declaration + " as a TXT record at _dmarc." + inbox.Domain
		}
	}
	s.Log.ErrorContext(ctx, "the DMARC record of a sender", "domain", inbox.Domain, "error", err)
	return ""
}
