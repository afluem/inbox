package sample

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	netmail "net/mail"
	"net/netip"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/afluem/inbox/internal/blob"
	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/relay"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/webhook"
)

const (
	callback = "http://127.0.0.1/callback"
	interval = 2 * time.Millisecond
	patience = 10 * time.Second
	returned = time.Minute
)

// Account is the account of the sample instance.
type Account struct{ Email, Password string }

// Fill writes the use cases into a new data directory, as if the instance
// had run until now: the same service handles each event, on a clock that
// goes from the first to the last.
func Fill(ctx context.Context, dir string, key []byte, account Account, cases []Case, outside *Outside, now time.Time) (err error) {
	db, err := store.Open(ctx, filepath.Join(dir, "inbox.db"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	blobs, err := blob.Open(filepath.Join(dir, "messages"))
	if err != nil {
		return err
	}
	dns := &zone{domains: map[string]string{Hostname: "all"}}
	log := slog.New(slog.DiscardHandler)
	f := &filler{outside: outside, dns: dns, clock: now, password: account.Password}
	cfg := config.Config{
		Hostname: Hostname, Relay: &outside.Relay, MaxMessageBytes: 25 << 20, PrivateWebhooks: true, DefaultSendPolicy: store.SendApproval,
		BlockLists: []string{blockList}, Clamd: outside.Scanner,
	}
	f.service = inbox.New(db, blobs, cfg, mailauth.Checker{DNS: dns, Timeout: patience}, key, log)
	f.service.Now = f.now
	f.service.Lists, f.service.Ask = lists(ctx, f, cfg), webhook.Ask(webhook.Client(true), f.now)

	for _, c := range cases {
		f.plan(c, now)
	}
	slices.SortStableFunc(f.steps, func(a, b step) int { return a.at.Compare(b.at) })
	if len(f.steps) > 0 {
		f.set(f.steps[0].at.Add(-24 * time.Hour))
	}
	code, err := f.service.Start(ctx)
	if err != nil {
		return err
	}
	session, err := f.service.Setup(ctx, code, account.Email, account.Password)
	if err != nil {
		return err
	}
	owner := f.staysIn(account.Email, session)
	if f.person, err = owner(ctx); err != nil {
		return err
	}
	if _, err := f.service.CheckDomain(ctx, f.person, Hostname); err != nil {
		return err
	}
	if _, err := f.service.SetNoticeAddress(ctx, f.person, account.Email); err != nil {
		return err
	}

	working, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { _ = relay.Worker{Service: f.service, Log: log, Interval: interval}.Run(working) })
	workers.Go(func() {
		_ = webhook.Worker{Service: f.service, Client: webhook.Client(true), Log: log, Interval: interval}.Run(working)
	})
	defer workers.Wait()
	defer stop()
	for _, s := range f.steps {
		f.set(s.at)
		if f.person, err = owner(ctx); err != nil {
			return err
		}
		if err := s.do(ctx); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		if err := f.settle(ctx); err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	f.set(now)
	return f.service.CheckDue(ctx, 0)
}

type step struct {
	at   time.Time
	name string
	do   func(context.Context) error
}

type filler struct {
	service *inbox.Service
	outside *Outside
	dns     *zone
	person  inbox.Actor
	steps   []step

	password string

	mu    sync.Mutex
	clock time.Time
}

func (f *filler) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clock.UTC().Truncate(time.Millisecond)
}

func (f *filler) set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock = t
}

// settle waits until no webhook and no notice is due.
func (f *filler) settle(ctx context.Context) error {
	return f.until(ctx, "the webhooks and the notices", func() (bool, error) {
		due, err := store.DueDeliveries(ctx, f.service.DB.Read(), f.service.Now(), 1)
		if err != nil || len(due) > 0 {
			return false, err
		}
		notices, err := store.DueNotices(ctx, f.service.DB.Read(), f.service.Now())
		return len(notices) == 0, err
	})
}

func (f *filler) until(ctx context.Context, what string, done func() (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if ok, err := done(); err != nil || ok {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w", what, ctx.Err())
		case <-t.C:
		}
	}
}

// playing is a use case while it fills the instance.
type playing struct {
	*filler
	Case
	actors   map[string]func(context.Context) (inbox.Actor, error)
	messages map[string]store.Message
}

func (f *filler) plan(c Case, now time.Time) {
	p := &playing{filler: f, Case: c, actors: map[string]func(context.Context) (inbox.Actor, error){}, messages: map[string]store.Message{}}
	add := func(at time.Time, id string, do func(context.Context) error) {
		f.steps = append(f.steps, step{at, c.Name + ": " + id, do})
	}
	first := now
	for _, m := range c.Mail {
		at := now.Add(-time.Duration(m.Ago))
		first = earlier(first, at)
		add(at, m.ID, func(ctx context.Context) error { return p.receive(ctx, m) })
		if m.Released > 0 {
			add(at.Add(time.Duration(m.Released)), m.ID, func(ctx context.Context) error {
				who, err := p.actors[m.ReleasedBy](ctx)
				if err != nil {
					return err
				}
				_, err = f.service.Release(ctx, who, p.messages[m.ID].ID, "")
				return err
			})
		}
	}
	for _, s := range c.Sends {
		at := now.Add(-time.Duration(s.Ago))
		first = earlier(first, at)
		add(at, s.ID, func(ctx context.Context) error { return p.send(ctx, s) })
		if s.Approved > 0 {
			add(at.Add(time.Duration(s.Approved)), s.ID, func(ctx context.Context) error { return p.approve(ctx, s, s.ApprovedBy) })
		}
		if s.Decided > 0 {
			at = at.Add(time.Duration(s.Decided))
			add(at, s.ID, func(ctx context.Context) error { return p.decide(ctx, s) })
		}
		if s.Status == store.Bounced {
			add(at.Add(returned), s.ID, func(ctx context.Context) error { return p.bounce(ctx, s) })
		}
		if s.Complained > 0 {
			add(at.Add(time.Duration(s.Complained)), s.ID, func(ctx context.Context) error { return p.complain(ctx, s) })
		}
	}
	for _, who := range c.People {
		if who.Invited > 0 {
			add(now.Add(-time.Duration(who.Invited)), who.Email, func(ctx context.Context) error {
				if err := f.service.Prove(ctx, f.person, f.password); err != nil {
					return err
				}
				_, err := f.service.Invite(ctx, f.person, who.Email, who.Role, addresses(who.Inboxes))
				return err
			})
		}
	}
	add(first.Add(-3*time.Hour), "its inboxes", p.setUp)
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func (p *playing) setUp(ctx context.Context) error {
	if err := p.service.Prove(ctx, p.person, p.password); err != nil {
		return err
	}
	for _, d := range p.Domains {
		p.dns.add(d)
		if _, err := p.service.AddDomain(ctx, p.person, d.Name); err != nil {
			return err
		}
	}
	for _, i := range p.Inboxes {
		if _, err := p.service.CreateInbox(ctx, p.person, i.Address, i.Name); err != nil {
			return err
		}
		var r inbox.Rules
		if i.ReceivePolicy != "" {
			r.ReceivePolicy = &i.ReceivePolicy
		}
		if i.SendPolicy != "" {
			r.SendPolicy = &i.SendPolicy
		}
		if i.Trusted != nil {
			r.Trusted = &i.Trusted
		}
		if i.DailyLimit != 0 {
			r.DailyLimit = &i.DailyLimit
		}
		if i.Practice {
			r.Practice = &i.Practice
		}
		if i.Mask != nil || i.MaskWords != nil {
			r.Redactions = &store.Redactions{Kinds: i.Mask, Patterns: i.MaskWords, UnmaskedFiles: i.UnmaskedFiles}
		}
		if i.HoldWarnings {
			r.HoldWarnings = &i.HoldWarnings
		}
		if i.HoldSenders != nil {
			in := store.NewIncoming()
			in.HoldSenders = i.HoldSenders
			r.Incoming = &in
		}
		if i.Links != nil || i.AnswersCarry || i.WaitWords != nil || i.Label+i.LabelText != "" {
			o := store.NewOutgoing()
			o.Links, o.AnswersCarry, o.Words = i.Links, i.AnswersCarry, i.WaitWords
			o.Label = store.Label{When: cmp.Or(i.Label, o.Label.When), Text: i.LabelText}
			r.Outgoing = &o
		}
		if _, err := p.service.UpdateInbox(ctx, p.person, full(i.Address), r); err != nil {
			return err
		}
	}
	p.actors[""] = func(context.Context) (inbox.Actor, error) { return p.person, nil }
	for _, who := range p.People {
		if who.Invited > 0 {
			continue
		}
		if err := p.join(ctx, who); err != nil {
			return err
		}
	}
	for _, i := range p.Inboxes {
		if i.Approvals > 1 {
			if _, err := p.service.UpdateInbox(ctx, p.person, full(i.Address), inbox.Rules{Approvals: &i.Approvals}); err != nil {
				return err
			}
		}
	}
	for _, a := range p.Agents {
		if err := p.connect(ctx, a); err != nil {
			return err
		}
	}
	for _, k := range p.Keys {
		_, secret, err := p.service.CreateKey(ctx, p.person, k.Name, k.Access, addresses(k.Inboxes), k.limits())
		if err != nil {
			return err
		}
		p.actors[k.Name] = func(ctx context.Context) (inbox.Actor, error) { return p.service.ByKey(ctx, secret) }
	}
	for _, w := range p.Webhooks {
		if _, err := p.service.CreateWebhook(ctx, p.person, inbox.NewWebhook{URL: p.outside.Hooks + "/" + w.Path, Events: w.Events, Inboxes: addresses(w.Inboxes), Originals: w.Originals}); err != nil {
			return err
		}
	}
	return p.connectScreening(ctx)
}

func addresses(refs []string) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = full(r)
	}
	return out
}

// join invites somebody, who chooses the password of the administrator.
func (p *playing) join(ctx context.Context, who Person) error {
	v, err := p.service.Invite(ctx, p.person, who.Email, who.Role, addresses(who.Inboxes))
	if err != nil {
		return err
	}
	_, token, _ := strings.Cut(v.URL, "#")
	session, err := p.service.UseLink(ctx, token, p.password)
	if err != nil {
		return err
	}
	p.actors[who.Email] = p.staysIn(who.Email, session)
	if !who.Notices {
		return nil
	}
	a, err := p.actors[who.Email](ctx)
	if err != nil {
		return err
	}
	return p.service.SetNotices(ctx, a, true)
}

// staysIn answers a person as they are now, who logs in again when their
// session ended.
func (f *filler) staysIn(email, session string) func(context.Context) (inbox.Actor, error) {
	return func(ctx context.Context) (inbox.Actor, error) {
		a, err := f.service.BySession(ctx, session)
		if err == nil {
			return a, nil
		}
		if session, err = f.service.Login(ctx, email, f.password); err != nil {
			return a, err
		}
		return f.service.BySession(ctx, session)
	}
}

// connect signs an agent in with OAuth, as a person allows it.
func (p *playing) connect(ctx context.Context, a Access) error {
	client, err := p.service.RegisterClient(ctx, a.Name, []string{callback})
	if err != nil {
		return err
	}
	verifier := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	code, err := p.service.Allow(ctx, p.person, client, callback, base64.RawURLEncoding.EncodeToString(sum[:]), a.Access, addresses(a.Inboxes), a.limits())
	if err != nil {
		return err
	}
	tokens, err := p.service.Exchange(ctx, code, client.ID, callback, verifier)
	if err != nil {
		return err
	}
	p.actors[a.Name] = func(ctx context.Context) (inbox.Actor, error) {
		if tokens, err = p.service.Refresh(ctx, tokens.Refresh, client.ID); err != nil {
			return inbox.Actor{}, err
		}
		actor, _, err := p.service.ByAccessToken(ctx, tokens.Access)
		return actor, err
	}
	return nil
}

func (p *playing) receive(ctx context.Context, m Mail) error {
	from, err := netmail.ParseAddress(m.From)
	if err != nil {
		return err
	}
	_, domain, _ := strings.Cut(from.Address, "@")
	out := mail.Outgoing{
		From: store.Address{Name: from.Name, Address: from.Address}, To: []store.Address{{Address: address(m.To)}},
		Subject: m.Subject, Text: m.Text, MessageID: p.Name + "." + m.ID + "@" + domain, Date: p.service.Now(),
	}
	for _, c := range m.Cc {
		a, err := netmail.ParseAddress(c)
		if err != nil {
			return err
		}
		out.Cc = append(out.Cc, store.Address{Name: a.Name, Address: a.Address})
	}
	if m.HTML != "" {
		b, err := fs.ReadFile(p.files, m.HTML)
		if err != nil {
			return err
		}
		if out.HTML = string(b); out.Text == "" {
			out.Text = mail.TextOf(out.HTML)
		}
	}
	if out.Attachments, err = p.attached(m.Attachments); err != nil {
		return err
	}
	if parent, ok := p.messages[m.Answers]; ok {
		out.InReplyTo, out.References = parent.HeaderID, append(slices.Clone(parent.References), parent.HeaderID)
		if out.Subject == "" {
			out.Subject = "Re: " + strings.TrimPrefix(parent.Subject, "Re: ")
		}
	}
	if m.Automatic {
		out.Automatic = mail.Generated
	}
	raw, err := mail.Compose(out)
	if err != nil {
		return err
	}
	p.dns.list(m.Listed)
	got, err := p.arrive(ctx, from.Address, address(m.To), cmp.Or(m.Sender, Verified), raw)
	p.dns.list(false)
	if err != nil {
		return err
	}
	want := cmp.Or(m.Status, store.Received)
	if m.Released > 0 {
		want = store.Held
	}
	if got.Status != want {
		return fmt.Errorf("it is %s, not %s; %s", got.Status, want, got.HeldReason)
	}
	if got.Virus != m.Virus || (got.ListedBy != nil) != m.Listed {
		return fmt.Errorf("the scanner found %q and the lists %v", got.Virus, got.ListedBy)
	}
	p.messages[m.ID] = got
	if m.ReadBy == "" {
		return nil
	}
	reader, err := p.actors[m.ReadBy](ctx)
	if err != nil {
		return err
	}
	_, err = p.service.Get(ctx, reader, got.ID)
	return err
}

func address(ref string) string {
	if strings.Contains(ref, "@") {
		return ref
	}
	return ref + "@" + Hostname
}

func (p *playing) arrive(ctx context.Context, from, to, sender string, raw []byte) (store.Message, error) {
	p.dns.expect(sender)
	ids, err := p.service.Receive(ctx, inbox.Envelope{Envelope: mailauth.Envelope{IP: p.dns.ip(), Helo: "mail.example", From: from}, To: []string{to}}, bytes.NewReader(raw))
	if err != nil {
		return store.Message{}, err
	}
	if len(ids) != 1 {
		return store.Message{}, errors.New("it was not stored once")
	}
	return p.service.Get(ctx, p.person, ids[0])
}

func (p *playing) attached(names []string) (out []mail.File, err error) {
	for _, n := range names {
		b, err := fs.ReadFile(p.files, path.Clean(n))
		if err != nil {
			return nil, err
		}
		kind := map[string]string{".csv": "text/csv", ".ics": "text/calendar", ".md": "text/markdown", ".log": "text/plain", ".txt": "text/plain"}[path.Ext(n)]
		out = append(out, mail.File{Filename: path.Base(n), ContentType: cmp.Or(kind, mime.TypeByExtension(path.Ext(n)), "application/octet-stream"), Content: b})
	}
	return out, nil
}

func (p *playing) send(ctx context.Context, s Send) error {
	actor, err := p.actors[s.By](ctx)
	if err != nil {
		return err
	}
	d := inbox.Draft{Inbox: full(s.Inbox), To: s.To, Cc: s.Cc, Bcc: s.Bcc, Subject: s.Subject, Text: s.Text, ReplyTo: p.messages[s.Answers].ID}
	if actor.Kind == inbox.Agent && s.HTML == "" {
		d.Text, d.Markdown = "", s.Text
	}
	if s.HTML != "" {
		b, err := fs.ReadFile(p.files, s.HTML)
		if err != nil {
			return err
		}
		d.HTML = string(b)
	}
	if d.Attachments, err = p.attached(s.Attachments); err != nil {
		return err
	}
	m, err := p.service.Send(ctx, actor, d)
	if err != nil {
		return err
	}
	p.messages[s.ID] = m
	if m.Status == store.Practice || s.Status == store.Practice {
		if m.Status != s.Status {
			return fmt.Errorf("it is %s, not %s", m.Status, cmp.Or(s.Status, store.Sent))
		}
		return nil
	}
	waits := s.Decided > 0 || s.Status == store.WaitingApproval
	switch {
	case waits && m.Status != store.WaitingApproval:
		return errors.New("the rules of the inbox let it go out at once, so nobody decides about it")
	case waits:
		return nil
	case m.Status == store.WaitingApproval:
		return fmt.Errorf("it waits for approval: %s. Add decided, or change the status or the rules", m.WaitingReason)
	}
	return p.leaves(ctx, s)
}

func (p *playing) decide(ctx context.Context, s Send) error {
	if s.Status != store.Rejected {
		if err := p.approve(ctx, s, s.DecidedBy); err != nil {
			return err
		}
		return p.leaves(ctx, s)
	}
	who, err := p.actors[s.DecidedBy](ctx)
	if err != nil {
		return err
	}
	_, err = p.service.Reject(ctx, who, p.messages[s.ID].ID, s.Note)
	return err
}

func (p *playing) approve(ctx context.Context, s Send, by string) error {
	who, err := p.actors[by](ctx)
	if err != nil {
		return err
	}
	if err := p.service.Prove(ctx, who, p.password); err != nil {
		return err
	}
	_, err = p.service.Approve(ctx, who, p.messages[s.ID].ID, "", "")
	return err
}

// leaves waits for the first attempt to send a message.
func (p *playing) leaves(ctx context.Context, s Send) error {
	var m store.Message
	err := p.until(ctx, "the mail server", func() (_ bool, err error) {
		m, err = p.service.Get(ctx, p.person, p.messages[s.ID].ID)
		return m.Status != store.Sending && (m.Status != store.Queued || m.Attempts > 0), err
	})
	if err != nil {
		return err
	}
	want := cmp.Or(s.Status, store.Sent)
	if s.Status == store.Bounced {
		want = store.Sent
	}
	if m.Status != want {
		return fmt.Errorf("it is %s, not %s; %s", m.Status, want, m.Error)
	}
	return nil
}

// bounce brings back the report that a sent message was not delivered.
func (p *playing) bounce(ctx context.Context, s Send) error {
	m := p.messages[s.ID]
	to := m.To[0].Address
	_, domain, _ := strings.Cut(to, "@")
	from := "mailer-daemon@" + domain
	status := strings.Fields(s.Error)[1]
	lines := []string{
		"From: Mail Delivery System <" + from + ">", "To: " + m.From, "Subject: Undelivered mail returned to sender", "Date: " + p.service.Now().Format(time.RFC1123Z),
		"Message-ID: <" + p.Name + "." + s.ID + ".returned@" + domain + ">", "Auto-Submitted: auto-replied", "MIME-Version: 1.0",
		"Content-Type: multipart/report; report-type=delivery-status; boundary=returned", "",
		"--returned", "Content-Type: text/plain; charset=utf-8", "", "Your message could not be delivered to " + to + ".", "", s.Error, "",
		"--returned", "Content-Type: message/delivery-status", "", "Reporting-MTA: dns; mail." + domain, "",
		"Final-Recipient: rfc822; " + to, "Action: failed", "Status: " + status, "Diagnostic-Code: smtp; " + s.Error, "",
		"--returned", "Content-Type: text/rfc822-headers", "", "Message-ID: <" + m.HeaderID + ">", "From: " + m.From, "To: " + to, "",
		"--returned--", "",
	}
	if _, err := p.arrive(ctx, from, m.From, Verified, []byte(strings.Join(lines, "\r\n"))); err != nil {
		return err
	}
	got, err := p.service.Get(ctx, p.person, m.ID)
	if err == nil && got.Status != store.Bounced {
		err = fmt.Errorf("it is %s after it came back", got.Status)
	}
	return err
}

// The addresses that stand for the server of a sender, and for another
// one, in the ranges kept for documentation (RFC 5737).
var (
	allowed = netip.MustParseAddr("192.0.2.25")
	forger  = netip.MustParseAddr("203.0.113.66")
	server  = net.IPv4(192, 0, 2, 10)
)

// zone is the DNS of the samples: the domains of the instance, and for any
// other the records that the message in hand needs.
type zone struct {
	mu      sync.Mutex
	sender  string
	listed  bool
	domains map[string]string
}

func (z *zone) add(d Domain) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.domains[d.Name] = cmp.Or(d.Records, "all")
}

func (z *zone) expect(sender string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.sender = sender
}

func (z *zone) list(listed bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.listed = listed
}

func (z *zone) ip() netip.Addr {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.sender == Verified {
		return allowed
	}
	return forger
}

func unknown(name string) error {
	return &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (z *zone) LookupTXT(_ context.Context, name string) ([]string, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	domain, policy := strings.CutPrefix(strings.ToLower(strings.TrimSuffix(name, ".")), "_dmarc.")
	records, own := z.domains[domain]
	switch {
	case own && records == "all" && policy:
		return []string{"v=DMARC1; p=quarantine"}, nil
	case own && records == "all":
		return []string{"v=spf1 include:spf.example.net -all"}, nil
	case own || z.sender == Unverified || strings.Contains(domain, "_domainkey") || !strings.Contains(domain, "."):
		return nil, unknown(name)
	case policy:
		return []string{"v=DMARC1; p=reject"}, nil
	}
	return []string{"v=spf1 ip4:" + allowed.String() + " -all"}, nil
}

func (z *zone) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if records, own := z.domains[strings.TrimSuffix(name, ".")]; own && records != "none" {
		return []*net.MX{{Host: Hostname, Pref: 10}}, nil
	}
	return nil, unknown(name)
}

func (*zone) LookupIPAddr(_ context.Context, name string) ([]net.IPAddr, error) {
	if strings.TrimSuffix(name, ".") == Hostname {
		return []net.IPAddr{{IP: server}}, nil
	}
	return nil, unknown(name)
}

func (*zone) LookupAddr(_ context.Context, addr string) ([]string, error) { return nil, unknown(addr) }
