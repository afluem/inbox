package transport

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/emersion/go-msgauth/dkim"

	"github.com/afluem/carrier"
)

const (
	domainsAtOnce    = 4
	hostsTried       = 4
	addressesPerHost = 2
)

// Direct hands messages to the servers that receive mail for each
// recipient. It reaches public addresses only, unless Allowed is set. With
// Policies it does what the domains with an MTA-STS policy ask for; TLS to
// the others hides the mail and does not prove who takes it.
type Direct struct {
	Resolver carrier.Resolver
	Dialer   carrier.Dialer
	Policies *Policies
	Allowed  func(netip.Addr) bool
}

// probed is a domain with mail servers that always answer.
const probed = "gmail.com"

// Check reports whether this machine reaches port 25 of other servers,
// which many networks block. It connects to one of Gmail and sends
// nothing.
func (d Direct) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	hosts, err := carrier.MailHosts(ctx, d.Resolver, probed)
	if err != nil {
		return err
	}
	for _, host := range hosts[:min(len(hosts), 2)] {
		var addresses []netip.Addr
		if addresses, err = d.Resolver.LookupNetIP(ctx, "ip4", host); err != nil || len(addresses) == 0 {
			continue
		}
		var session *carrier.Session
		if session, err = d.Dialer.Dial(ctx, host, addresses[0].Unmap()); err == nil {
			return session.Close()
		}
	}
	return fmt.Errorf("this server cannot reach port 25 of other servers, which AWS, Google Cloud and Azure block by default; use a relay on port 587 or 465, or ask your provider: %w", cmp.Or(err, errors.New("no mail server has an address")))
}

// Send delivers a signed message to every domain of its recipients. An
// error is about the recipients that are not in Done, which may take it
// later.
func (d Direct) Send(ctx context.Context, from string, to []string, raw []byte) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	byDomain := map[string][]string{}
	for _, address := range to {
		domain := address[strings.LastIndexByte(address, '@')+1:]
		byDomain[domain] = append(byDomain[domain], address)
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		res      Result
		problems []error
		places   = make(chan struct{}, domainsAtOnce)
	)
	for domain, recipients := range byDomain {
		wg.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			one, err := d.deliver(ctx, domain, carrier.Message{From: from, To: recipients, Raw: raw})
			mu.Lock()
			defer mu.Unlock()
			res.Done = append(res.Done, one.Done...)
			res.Refused = append(res.Refused, one.Refused...)
			res.Answers = append(res.Answers, one.Answers...)
			res.Reply = cmp.Or(res.Reply, one.Reply)
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", domain, err))
			}
		})
	}
	wg.Wait()
	slices.Sort(res.Refused)
	slices.SortFunc(res.Answers, func(a, b Answer) int { return cmp.Compare(a.Recipient, b.Recipient) })
	slices.SortFunc(problems, func(a, b error) int { return cmp.Compare(a.Error(), b.Error()) })
	return res, errors.Join(problems...)
}

// deliver tries the servers of one domain until one of them takes or
// refuses the message.
func (d Direct) deliver(ctx context.Context, domain string, m carrier.Message) (Result, error) {
	hosts, err := carrier.MailHosts(ctx, d.Resolver, domain)
	if err != nil {
		return settled(m.To, carrier.Result{}, err)
	}
	policy, err := d.policy(ctx, domain)
	if err != nil {
		return Result{}, err
	}
	dialer := d.Dialer
	if policy != nil && policy.Enforce {
		dialer.TLS = carrier.TLSRequired
		if hosts = slices.DeleteFunc(hosts, func(host string) bool { return !policy.Matches(host) }); len(hosts) == 0 {
			return Result{}, fmt.Errorf("the domain %w", errUnnamed)
		}
	}
	last := errors.New("no server for its mail has an address")
	for _, host := range hosts[:min(len(hosts), hostsTried)] {
		addresses, err := d.Resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			last = err
			continue
		}
		for _, address := range addresses[:min(len(addresses), addressesPerHost)] {
			if !d.allows(address.Unmap()) {
				last = fmt.Errorf("%s has an address that is not public, %s", host, address)
				continue
			}
			session, err := dialer.Dial(ctx, host, address.Unmap())
			if err != nil {
				last = explained(host, err)
				continue
			}
			d.report(ctx, domain, policy, session)
			res, err := session.Send(ctx, m)
			_ = session.Close()
			var failure *carrier.Error
			if errors.As(err, &failure) && failure.Session {
				last = err
				continue
			}
			return settled(m.To, res, err)
		}
	}
	return Result{}, last
}

func (d Direct) allows(a netip.Addr) bool {
	if d.Allowed != nil {
		return d.Allowed(a)
	}
	return carrier.PublicOnly(a)
}

// settled sorts the recipients into those that are done and those that may
// take the message later, which the error is about.
func settled(to []string, got carrier.Result, err error) (Result, error) {
	var res Result
	refusals := map[string]*carrier.Error{}
	for _, r := range got.Refused {
		refusals[r.To] = r.Err
	}
	var whole *carrier.Error
	if err != nil && !errors.As(err, &whole) {
		return res, err
	}
	var later error
	for _, address := range to {
		refusal := cmp.Or(refusals[address], whole)
		switch {
		case refusal == nil:
			res.Done, res.Reply = append(res.Done, address), got.Reply.Text
		case refusal.Temporary:
			later = refusal
		default:
			res.Done = append(res.Done, address)
			a := Answer{Recipient: address, Code: refusal.Reply.Code, Enhanced: refusal.Reply.Enhanced, Text: refusal.Reply.Text}
			if a.Code == 0 {
				a.Text = refusal.Error()
			}
			res.Refused, res.Answers = append(res.Refused, address+": "+a.String()), append(res.Answers, a)
		}
	}
	return res, later
}

// signed are the fields a signature covers, also the absent ones, so that
// nobody adds them on the way.
var signed = []string{
	"From", "To", "Cc", "Subject", "Date", "Message-ID", "In-Reply-To", "References", "Reply-To", "MIME-Version", "Content-Type", "Content-Transfer-Encoding", "Auto-Submitted",
}

// Sign answers the message with a DKIM signature of domain.
func Sign(raw io.Reader, domain, selector string, key crypto.Signer) ([]byte, error) {
	var out bytes.Buffer
	err := dkim.Sign(&out, raw, &dkim.SignOptions{
		Domain: domain, Selector: selector, Signer: key, Hash: crypto.SHA256, HeaderKeys: signed,
		HeaderCanonicalization: dkim.CanonicalizationRelaxed, BodyCanonicalization: dkim.CanonicalizationRelaxed,
	})
	return out.Bytes(), err
}
