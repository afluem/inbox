package inbox

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

const (
	// previewed is how much of a text the preview of a list is made from.
	previewed = 4000

	linkWithheld = "[link withheld]"

	// reindexed is how many messages IndexMasks takes at a time.
	reindexed = 200
)

// masked reports whether the actor reads mail with the redactions of its
// inbox: every connected agent, and an API key without manage access.
func (a Actor) masked() bool {
	return a.Kind == Agent || (a.Kind == APIKey && a.Access != store.AccessManage)
}

// told answers an inbox as the actor may know it: who reads its mail
// masked is not told the words that are masked.
func (a Actor) told(i store.Inbox) store.Inbox {
	if a.masked() {
		i.Redactions.Patterns, i.Outgoing.Words = nil, nil
	}
	return i
}

// Original answers a message whose bytes the actor may read as they
// came: a person, or an API key with manage access.
func (s *Service) Original(ctx context.Context, a Actor, ref string) (store.Message, error) {
	m, err := s.Get(ctx, a, ref)
	if err != nil || a.Kind == Person {
		return m, err
	}
	if notShown[a.reads] != nil {
		return store.Message{}, refuse(http.StatusForbidden, "reads_less", "%s reads only a part of each message, so the message as it came is for a person", a.Name)
	}
	if a.masked() && !m.Masks.Empty() {
		return store.Message{}, refuse(http.StatusForbidden, "redacted", "this inbox masks parts of its mail for %s, so the message as it came is for a person or an API key with manage access; read its text instead", a.Name)
	}
	return m, a.Require(store.AccessManage)
}

// cover masks the texts of one message, and notes the kinds it met.
type cover struct {
	masker redact.Masker
	codes  []string
	kinds  []string
}

func coverOf(m store.Message) *cover {
	c := &cover{masker: redact.New(m.Masks.Kinds, m.Masks.Patterns)}
	if c.masker.Has(redact.Code) {
		c.codes = m.Covered()
	}
	return c
}

func (c *cover) text(s string) string {
	out, found := c.masker.Mask(s, c.codes)
	for _, k := range found {
		if !slices.Contains(c.kinds, k) {
			c.kinds = append(c.kinds, k)
		}
	}
	return out
}

func (c *cover) names(list []store.Address) []store.Address {
	list = slices.Clone(list)
	for i := range list {
		list[i].Name = c.text(list[i].Name)
	}
	return list
}

// reason leaves out of why a message waits that it has a value of a
// received one that may be masked: who writes values to see which of them
// is one would learn it.
func (c *cover) reason(s string) string {
	hidden := []string{foundSecret}
	if c.masker.Has(redact.Code) {
		hidden = append(hidden, foundCode)
	}
	for _, found := range hidden {
		s = strings.ReplaceAll(s, ". This message has "+found, "")
		s = strings.ReplaceAll(s, "This message has "+found+soDecides, "A person decides about this message")
	}
	return c.text(s)
}

// withhold leaves out of a copy of m the address of each link that names
// another site than it goes to, also where another link, the subject, the
// text or a name has an address of that site.
func withhold(m store.Message, start string) (store.Message, string) {
	if !m.Withheld() {
		return m, start
	}
	var targets []string
	for _, l := range m.Links {
		if l.Names != "" {
			targets = append(targets, l.URL)
		}
	}
	m, start = m.Cut(link.With(linkWithheld)), link.Cut(start, link.With(linkWithheld), targets...)
	m.Links = slices.Clone(m.Links)
	for i, l := range m.Links {
		l.Text = link.Cut(l.Text, link.With(linkWithheld), targets...)
		if slices.ContainsFunc(targets, func(t string) bool { return link.Same(l.URL, t) }) {
			l = store.Link{Text: l.Text, Names: l.Names, Site: link.Site(l.URL), Withheld: true}
		}
		m.Links[i] = l
	}
	if whole := cmp.Or(m.Text, start); whole != "" {
		m.Preview = preview(whole, 160)
	}
	return m, start
}

// covered answers a copy of m as its inbox shows it to who reads it
// masked, with the kinds of content that were masked. Addresses stay, and
// so does what the instance itself found, but not the codes of a sender
// that could not be verified. Files that cannot be masked are withheld. A
// message of a list, which has no Text, has its preview from start, the
// first characters of the text.
func covered(m store.Message, start string) store.Message {
	if m.Masks.Empty() {
		return m
	}
	c := coverOf(m)
	m.Subject = c.text(m.Subject)
	if m.Text != "" {
		if m.Text = c.text(m.Text); m.Truncated {
			m.Text = redact.Sure(m.Text)
		}
		m.Preview = preview(m.Text, 160)
	} else {
		goesOn := utf8.RuneCountInString(start) >= previewed
		if start = c.text(start); goesOn {
			start = redact.Sure(start)
		}
		m.Preview = preview(start, 160)
	}
	m.FromName, m.To, m.Cc = c.text(m.FromName), c.names(m.To), c.names(m.Cc)
	m.Links = slices.Clone(m.Links)
	for i, l := range m.Links {
		l.URL, l.Text, l.Names = c.text(l.URL), c.text(l.Text), c.text(l.Names)
		m.Links[i] = l
	}
	m.Attachments = slices.Clone(m.Attachments)
	for i, f := range m.Attachments {
		m.Attachments[i].Filename = c.text(f.Filename)
		m.Attachments[i].Withheld = !m.Masks.UnmaskedFiles && !maskable(f)
	}
	if len(c.codes) > 0 {
		left := slices.DeleteFunc(slices.Clone(m.Codes), func(code string) bool { return slices.Contains(c.codes, code) })
		if len(left) < len(m.Codes) && !slices.Contains(c.kinds, redact.Code) {
			c.kinds = append(c.kinds, redact.Code)
		}
		m.Codes = left
	}
	m.Codes = slices.DeleteFunc(slices.Clone(m.Codes), func(code string) bool { return c.text(code) != code })
	m.FoundIn = nil
	m.WaitingReason, m.HeldReason, m.Error, m.Note = c.reason(m.WaitingReason), c.text(m.HeldReason), c.text(m.Error), c.text(m.Note)
	m.Redacted = redact.Order(c.kinds)
	return m
}

// mask replaces in each message what its inbox masks for the actor, and
// notes in it which kinds of content that was. A message read whole gets
// an event in its history the first time each kind is masked; in a list,
// where only the start of the text is read, it gets none.
func (s *Service) mask(ctx context.Context, a Actor, whole bool, list ...*store.Message) error {
	for _, m := range list {
		a.apart(&m.Outside)
	}
	if !a.masked() {
		for _, m := range list {
			*m = a.narrowed(*m)
		}
		return nil
	}
	var starts map[string]string
	if !whole {
		var ids []string
		for _, m := range list {
			if !m.Masks.Empty() || m.Withheld() {
				ids = append(ids, m.ID)
			}
		}
		if len(ids) > 0 {
			var err error
			if starts, err = store.StartOfText(ctx, s.DB.Read(), ids, previewed); err != nil {
				return err
			}
		}
	}
	var noted []*store.Message
	for _, m := range list {
		*m = a.narrowed(covered(withhold(*m, starts[m.ID])))
		m.Review = nil
		if whole && slices.ContainsFunc(m.Redacted, func(k string) bool { return !slices.Contains(m.Masked, k) }) {
			noted = append(noted, m)
		}
	}
	if len(noted) == 0 {
		return nil
	}
	return s.DB.Write(ctx, func(q store.Q) error {
		for _, m := range noted {
			for _, k := range m.Redacted {
				if !slices.Contains(m.Masked, k) {
					m.Masked = append(slices.Clone(m.Masked), k)
				}
			}
			if err := store.MarkMasked(ctx, q, m.ID, m.Masked); err != nil {
				return err
			}
			if err := s.happened(ctx, q, *m, store.KindRedacted, itself, store.Evidence{Redacted: m.Redacted, Reader: a.Name}); err != nil {
				return err
			}
		}
		return nil
	})
}

// quote notes in a new message the codes it repeats of one in its thread
// whose sender could not be verified, so that they are masked in it too,
// and those of a verified one that nobody asked for.
func quote(ctx context.Context, q store.Q, m *store.Message) error {
	unverified, others, err := store.CodesOf(ctx, q, m.ThreadID)
	if err != nil || len(unverified)+len(others) == 0 {
		return err
	}
	texts := []string{m.Subject, m.Text, m.FromName}
	for _, l := range m.Links {
		texts = append(texts, l.URL, l.Text)
	}
	for _, f := range m.Attachments {
		texts = append(texts, f.Filename)
	}
	said := strings.Join(texts, "\n")
	m.QuotedCodes, m.QuotedOthers = redact.Quoted(said, unverified), redact.Quoted(said, others)
	return nil
}

// Indexing reports whether a search of the actor may miss mail for now,
// since what an inbox masks changed and its mail is still being indexed.
func (s *Service) Indexing(ctx context.Context, a Actor, inbox string) (bool, error) {
	f := store.Filter{Query: "x"}
	if err := s.scope(ctx, a, inbox, &f); err != nil {
		return false, err
	}
	return slices.ContainsFunc(f.Masked, func(i store.MaskedInbox) bool { return i.Before > 0 }), nil
}

// IndexMasks puts mail in the index that the search of who reads masked
// text looks in, after a change of what an inbox masks: the next messages
// of the inbox with an id, or of any for "". It reports whether some
// remain. Texts are masked outside the write, so other writes go on.
func (s *Service) IndexMasks(ctx context.Context, inboxID string) (more bool, err error) {
	i, err := store.Unindexed(ctx, s.DB.Read(), inboxID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	list, err := store.ListMessages(ctx, s.DB.Read(), store.Filter{Inboxes: []string{i.ID}, Before: i.Before, Text: true, Limit: reindexed})
	if err != nil {
		return false, err
	}
	entries, left := make([]store.MaskedEntry, len(list)), int64(0)
	for n, m := range list {
		entries[n] = i.Entry(m)
	}
	if len(list) == reindexed {
		left = list[len(list)-1].Seq
	}
	return true, s.DB.Write(ctx, func(q store.Q) error { return store.IndexMasked(ctx, q, i, entries, left) })
}

// KeepIndexed runs IndexMasks when what an inbox masks changed, and every
// so often, until ctx ends. It goes on where a stopped process was.
func (s *Service) KeepIndexed(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		more, err := s.IndexMasks(ctx, "")
		if err != nil && ctx.Err() == nil {
			s.Log.ErrorContext(ctx, "search of masked mail", "error", err)
		}
		if more && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-s.Masks:
		case <-t.C:
		}
	}
}

// subjectHas reports whether a message matches the subject a wait of who
// reads masked text looks for.
func (a Actor) subjectHas(m store.Message, part string) bool {
	if a.masked() {
		m = covered(withhold(m, ""))
	}
	return strings.Contains(strings.ToLower(a.narrowed(m).Subject), strings.ToLower(part))
}

// replyTitle answers the subject of an answer to r that a masked reader
// left to the instance. Who had no part in r gets the one the writer
// reads.
func replyTitle(r store.Message, recipients []store.Address) string {
	known := append([]string{r.From, r.ReplyTo, r.Inbox}, r.Recipients()...)
	for _, to := range recipients {
		if !slices.ContainsFunc(known, func(k string) bool { return strings.EqualFold(k, to.Address) }) {
			return mail.ReplySubject(covered(r, "").Subject)
		}
	}
	return mail.ReplySubject(r.Subject)
}
