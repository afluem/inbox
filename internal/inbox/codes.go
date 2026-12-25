package inbox

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/afluem/inbox/internal/link"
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
	Warnings   []store.Finding `json:"warnings,omitempty" doc:"What the instance found that speaks against the message"`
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

// service answers the organization that a domain, an address or a page is
// of, for a wait for one of its codes.
func service(from string) (string, error) {
	from = strings.ToLower(strings.TrimSpace(from))
	if strings.Contains(from, "/") {
		from = link.Site(link.Full(from))
	}
	entry, ok := trustedEntry(strings.TrimPrefix(from[strings.LastIndexByte(from, '@')+1:], "*."))
	org, err := publicsuffix.EffectiveTLDPlusOne(entry)
	if !ok || err != nil {
		return "", invalid("from: %q is not the domain of a service, such as example.com", clean(from))
	}
	if open(org) {
		return "", invalid("from: anyone gets an address at %s; name the domain of the service", org)
	}
	return org, nil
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
	if out.Service, err = service(w.From); err != nil {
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
				if c := codeOf(m, out.Service); len(c.Codes)+len(c.Links) > 0 {
					out.Code, out.Cursor = &c, Cursor(m.Seq)
					return out, s.asked(ctx, a, m)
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

// asked notes that somebody asked for the codes of a message.
func (s *Service) asked(ctx context.Context, a Actor, m store.Message) error {
	if m.Expected {
		return nil
	}
	return s.write(ctx, a, func(q store.Q) error { return store.MarkExpected(ctx, q, m.ID) })
}

func codeOf(m store.Message, service string) Code {
	c := Code{MessageID: m.ID, From: m.From, Relation: m.Relation, Codes: slices.Clone(m.Codes), Links: []CodeLink{}, Warnings: warnings(m), CreatedAt: m.CreatedAt}
	if c.Codes == nil {
		c.Codes = []string{}
	}
	if c.Relation == "" {
		c.Relation = store.SenderKnown
	}
	for _, l := range m.Links {
		if site := link.Site(l.URL); site != "" && l.Names == "" && organization(site) == service {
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

// notShown names the parts of a message that a reader does not get.
var notShown = map[string][]string{store.ReadsText: {"links", "files"}, store.ReadsFacts: {"text", "links", "files"}}

// narrowed answers a copy of m with what an actor may read of it: all, its
// text without the addresses and the files in it, or only what the
// instance itself knows. What an agent or a person here wrote stays, apart
// from a subject that came from somebody else.
func (a Actor) narrowed(m store.Message) store.Message {
	left := notShown[a.reads]
	if left == nil {
		return m
	}
	facts := a.reads == store.ReadsFacts
	if m.Direction == store.Outbound {
		if facts && m.InReplyTo != "" {
			m.Subject = ""
		}
		return m
	}
	m.Links, m.NotShown = nil, left
	m.Attachments = slices.Clone(m.Attachments)
	for i := range m.Attachments {
		m.Attachments[i].Withheld = true
		if facts {
			m.Attachments[i].Filename = ""
		}
	}
	if !facts {
		cut := func(text string) string { return link.Strip(text, link.With(linkWithheld)) }
		m.Subject, m.Preview, m.Text, m.FromName = cut(m.Subject), cut(m.Preview), cut(m.Text), cut(m.FromName)
		return m
	}
	m.Subject, m.Preview, m.Text, m.FromName, m.Codes, m.Redacted = "", "", "", "", nil, nil
	nameless := func(list []store.Address) []store.Address {
		list = slices.Clone(list)
		for i := range list {
			list[i].Name = ""
		}
		return list
	}
	m.To, m.Cc = nameless(m.To), nameless(m.Cc)
	return m
}
