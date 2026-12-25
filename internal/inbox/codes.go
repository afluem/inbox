package inbox

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	// Expects is for how long after an agent asks for a code of a service
	// the mail of that service has the code it asked for.
	Expects = 30 * time.Minute

	lookBack = 5 * time.Minute
)

// AwaitedCode is what WaitForCode looks for. From is the domain of the
// service, and After a cursor or the id of a message.
type AwaitedCode struct {
	Inbox   string
	From    string
	After   string
	Timeout time.Duration
}

// Code is what a service sent to sign in or to confirm an address, without
// a word that the service wrote.
type Code struct {
	MessageID  string          `json:"message_id" doc:"The id of the message"`
	From       string          `json:"from" doc:"The address it came from, which was verified"`
	Relation   string          `json:"relation" enum:"notice,trusted,answer,written_to,known,first" doc:"What the sender is to the inbox"`
	Codes      []string        `json:"codes" doc:"What looks like one-time codes, the best candidate first"`
	Links      []CodeLink      `json:"links" doc:"The links that go to the organization of the sender"`
	OtherLinks int             `json:"other_links,omitempty" doc:"How many links go elsewhere. They are in the message"`
	Warnings   []store.Finding `json:"warnings,omitempty" doc:"What the instance found that speaks against the message. other_host: it came from another part of the service than the caller named, which may be of another customer of it"`
	CreatedAt  time.Time       `json:"created_at" doc:"When it came"`
}

// CodeLink is a link that goes to the organization that sent it.
type CodeLink struct {
	URL  string `json:"url" doc:"Where the link goes"`
	Site string `json:"site" doc:"The site it goes to"`
}

// CodeWait is the answer of WaitForCode. Without a Code nothing came in
// time, and Unverified and Held say what else came.
type CodeWait struct {
	Code       *Code
	Service    string
	Cursor     string
	Unverified bool
	Held       bool
}

// CheckOtherHost says that a code came from another part of a service than
// the one somebody waits for.
const CheckOtherHost = "other_host"

// service answers the organization that a domain, an address or a page is
// of, for a wait for one of its codes, and the host that it names.
func service(from string) (org, host string, err error) {
	from = strings.ToLower(strings.TrimSpace(from))
	if strings.Contains(from, "/") {
		from = link.Site(link.Full(from))
	}
	entry, ok := trustedEntry(strings.TrimPrefix(from[strings.LastIndexByte(from, '@')+1:], "*."))
	org, err = publicsuffix.EffectiveTLDPlusOne(entry)
	if !ok || err != nil {
		return "", "", invalid("from: %q is not the domain of a service, such as example.com", clean(from))
	}
	if open(org) {
		return "", "", invalid("from: anyone gets an address at %s; name the domain of the service", org)
	}
	return org, strings.TrimPrefix(entry, "www."), nil
}

// WaitForCode answers the next code or link that a service sent to an
// inbox, waiting for one until the timeout. It takes only mail that was
// verified for the organization of the service, and gives none of its
// words. The call says that somebody asked for the code, so an inbox that
// masks codes nobody asked for shows this one.
func (s *Service) WaitForCode(ctx context.Context, a Actor, w AwaitedCode) (CodeWait, error) {
	out := CodeWait{}
	inbox, err := s.Inbox(ctx, a, w.Inbox)
	if err != nil {
		return out, err
	}
	var host string
	if out.Service, host, err = service(w.From); err != nil {
		return out, err
	}
	began := s.Now()
	after, err := s.start(ctx, a, inbox.ID, Waited{After: w.After, Since: began.Add(-lookBack)})
	if err != nil {
		return out, err
	}
	if err := s.expect(ctx, a, inbox, out.Service); err != nil {
		return out, err
	}
	timeout := time.NewTimer(w.Timeout)
	defer timeout.Stop()
	for {
		changed := s.watch(inbox.ID)
		newest, err := store.Newest(ctx, s.DB.Read(), inbox.ID)
		if err != nil {
			return out, err
		}
		for {
			list, err := store.ListMessages(ctx, s.DB.Read(), store.Filter{Inboxes: []string{inbox.ID}, Direction: store.Inbound, From: out.Service, After: after, Oldest: true, Limit: looked})
			if err != nil {
				return out, err
			}
			for _, m := range list {
				after = m.Seq
				if organization(m.From) != out.Service {
					continue
				}
				verified := m.Authentication.Result == "pass"
				if m.Status == store.Held || !verified {
					out.Held = out.Held || m.Status == store.Held && verified
					out.Unverified = out.Unverified || !verified
					continue
				}
				if c := codeOf(a, m, out.Service, host); len(c.Codes)+len(c.Links) > 0 {
					out.Code, out.Cursor = &c, Cursor(m.Seq)
					return out, s.wanted(ctx, a, m)
				}
			}
			if len(list) < looked {
				break
			}
		}
		after = max(after, newest)
		out.Cursor = Cursor(after)
		select {
		case <-changed:
		case <-timeout.C:
			return out, nil
		case <-s.ending:
			return out, nil
		case <-ctx.Done():
			return out, ctx.Err()
		}
		if a, err = s.Current(ctx, a); err != nil {
			return out, err
		}
		if _, err := s.Inbox(ctx, a, inbox.ID); err != nil {
			return out, err
		}
	}
}

// expect notes that an actor waits for a code of a service.
func (s *Service) expect(ctx context.Context, a Actor, inbox store.Inbox, service string) error {
	now := s.Now()
	return s.write(ctx, a, func(q store.Q) error {
		first, err := store.Expect(ctx, q, inbox.ID, service, a.ID, now, now.Add(Expects))
		if err != nil || !first {
			return err
		}
		return s.log(ctx, q, a, "code.awaited", inbox.Address, "from "+service)
	})
}

// wanted notes that somebody asked for the codes of a message.
func (s *Service) wanted(ctx context.Context, a Actor, m store.Message) error {
	if m.Expected {
		return nil
	}
	return s.write(ctx, a, func(q store.Q) error { return store.MarkExpected(ctx, q, m.ID) })
}

// codeOf answers the codes and the links of a message for who waits for
// them. What else the inbox masks for the reader stays masked, and a link
// with a masked part, which would lead nowhere, is one of the others.
func codeOf(a Actor, m store.Message, service, host string) Code {
	shown := m
	if a.masked() {
		m.Expected = true
		shown = covered(withhold(m, ""))
	}
	c := Code{MessageID: m.ID, From: m.From, Relation: m.Relation, Codes: slices.Clone(shown.Codes), Links: []CodeLink{}, Warnings: warnings(m), CreatedAt: m.CreatedAt}
	if c.Codes == nil {
		c.Codes = []string{}
	}
	if c.Relation == "" {
		c.Relation = store.SenderKnown
	}
	if from := domainOf(m.From); host != service && from != service && !strings.HasSuffix("."+from, "."+host) && !strings.HasSuffix("."+host, "."+from) {
		c.Warnings = append(c.Warnings, store.Finding{Check: CheckOtherHost, Detail: "it came from " + from + ", and you named " + host + "; other customers of " + service + " may write from there"})
	}
	for i, l := range m.Links {
		if site := link.Site(l.URL); site != "" && l.Names == "" && organization(site) == service && shown.Links[i].URL == l.URL {
			c.Links = append(c.Links, CodeLink{URL: l.URL, Site: site})
		} else {
			c.OtherLinks++
		}
	}
	return c
}

// What an agent or an API key reads of a message.
var readings = []string{store.ReadsEverything, store.ReadsText, store.ReadsFacts}

var errFacts = &Error{Status: http.StatusForbidden, Code: "reads_facts", Detail: "you read what the instance knows about a message and none of its words, so you cannot search them; a person changes that in the console"}

var errWholeWords = &Error{Status: http.StatusForbidden, Code: "reads_less", Detail: "you read messages without the addresses of their links, so a search of yours finds whole words and whole numbers, and none that mixes letters and digits"}

// notShown names the parts of a message that a reader does not get.
var notShown = map[string][]string{store.ReadsText: {"links", "files"}, store.ReadsFacts: {"text", "links", "files"}}

var (
	plainLocal = regexp.MustCompile(`^[A-Za-z0-9._+=-]{1,64}$`)
	plainHost  = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
	replyCode  = regexp.MustCompile(`\b[245]\d\d\b(?:[ -][245]\.\d{1,3}\.\d{1,3}\b)?|\b[245]\.\d{1,3}\.\d{1,3}\b`)

	knownTypes = []string{
		"application/json", "application/msword", "application/octet-stream", "application/pdf", "application/pgp-signature", "application/rtf", "application/vnd.ms-excel",
		"application/vnd.ms-powerpoint", "application/vnd.openxmlformats-officedocument.presentationml.presentation", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/xml", "application/zip", "audio/mpeg", "audio/ogg", "image/gif", "image/heic", "image/jpeg",
		"image/png", "image/svg+xml", "image/webp", "message/rfc822", "text/calendar", "text/csv", "text/html", "text/markdown", "text/plain", "text/vcard", "video/mp4",
	}
)

// linkless answers a text without what a reader could open.
func linkless(text string) string { return link.All(text, link.With(linkWithheld)) }

// wordless answers an address for who reads no words of a sender. The part
// before the @ may be a whole sentence between quotes.
func wordless(address string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 || plainLocal.MatchString(address[:at]) {
		return address
	}
	return "[withheld]" + address[at:]
}

// refusal answers the codes in what another server said, or that it said
// something.
func refusal(said string) string {
	if said == "" {
		return ""
	}
	if code := replyCode.FindString(said); code != "" {
		return "another server answered " + code
	}
	return "it did not arrive; a person reads why in the console"
}

// narrowed answers a copy of m with what an actor may read of it: all, its
// text without the addresses and the files in it, or only what the
// instance itself knows. What an agent or a person here wrote stays, apart
// from what came from somebody else: the subject of an answer, the names
// of its recipients and what their servers said.
func (a Actor) narrowed(m store.Message) store.Message {
	left := notShown[a.reads]
	if left == nil {
		return m
	}
	facts := a.reads == store.ReadsFacts
	each := func(list []store.Address) []store.Address {
		list = slices.Clone(list)
		for i, who := range list {
			if facts {
				list[i] = store.Address{Address: wordless(who.Address)}
			} else {
				list[i].Name = linkless(who.Name)
			}
		}
		return list
	}
	m.To, m.Cc = each(m.To), each(m.Cc)
	if m.Direction == store.Outbound {
		_, answers := mail.Answered(m.Subject)
		switch answers = answers || m.InReplyTo != ""; {
		case facts && answers:
			m.Subject = ""
		case answers:
			m.Subject = linkless(m.Subject)
		}
		if facts {
			m.Error = refusal(m.Error)
		} else {
			m.Error = linkless(m.Error)
		}
		return m
	}
	m.Links, m.NotShown = nil, left
	m.Attachments = slices.Clone(m.Attachments)
	for i := range m.Attachments {
		f := &m.Attachments[i]
		f.Withheld = true
		if !facts {
			continue
		}
		if f.Filename = ""; !slices.Contains(knownTypes, f.ContentType) {
			f.ContentType = "application/octet-stream"
		}
	}
	if !facts {
		m.Subject, m.Preview, m.Text, m.FromName = linkless(m.Subject), linkless(m.Preview), linkless(m.Text), linkless(m.FromName)
		return m
	}
	if from := wordless(m.From); from != m.From {
		m.HeldReason, m.From = strings.ReplaceAll(m.HeldReason, m.From, from), from
	}
	m.ReplyTo = wordless(m.ReplyTo)
	m.Subject, m.Preview, m.Text, m.FromName, m.Codes, m.Redacted = "", "", "", "", nil, nil
	return m
}

// recounted answers what an event says for an actor who does not read all
// of a message.
func (a Actor) recounted(kind string, e store.Evidence) store.Evidence {
	if notShown[a.reads] == nil {
		return e
	}
	facts := a.reads == store.ReadsFacts
	e.Replies = slices.Clone(e.Replies)
	for i := range e.Replies {
		if e.Replies[i].Text = linkless(e.Replies[i].Text); facts {
			e.Replies[i].Text = ""
		}
	}
	if !facts {
		e.Reason = linkless(e.Reason)
		return e
	}
	switch kind {
	case store.KindDeferred, store.KindFailed, store.KindBounced:
		e.Reason = refusal(e.Reason)
	case store.KindComplained:
		e.Reason = "a recipient reported it as spam"
	}
	if from := wordless(e.From); from != e.From {
		e.Reason, e.From = strings.ReplaceAll(e.Reason, e.From, from), from
	}
	if (e.Notification != "" || kind == store.KindBounced) && !plainHost.MatchString(e.Through) {
		e.Through = ""
	}
	return e
}
