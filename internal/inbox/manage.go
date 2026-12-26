package inbox

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"blitiri.com.ar/go/spf"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

// DefaultDailyLimit is how many messages a new inbox may send in 24
// hours.
const DefaultDailyLimit = 100

var localPart = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._-]{0,62}[a-z0-9])?$`)

// Inboxes answers the inboxes the actor sees whose address or name has
// text in it, by address, from the first after an address.
func (s *Service) Inboxes(ctx context.Context, a Actor, text, after string, limit int) ([]store.Inbox, error) {
	if err := a.Require(store.AccessRead); err != nil {
		return nil, err
	}
	list, err := store.ListInboxes(ctx, s.DB.Read(), a.Inboxes, text, after, limit)
	for n, i := range list {
		list[n] = a.told(i)
	}
	return list, err
}

// Inbox answers the inbox with an id or an address.
func (s *Service) Inbox(ctx context.Context, a Actor, ref string) (store.Inbox, error) {
	if err := a.Require(store.AccessRead); err != nil {
		return store.Inbox{}, err
	}
	i, err := store.GetInbox(ctx, s.DB.Read(), s.whole(ref))
	if errors.Is(err, store.ErrNotFound) || err == nil && !a.sees(i.ID) {
		return store.Inbox{}, a.unknown("inbox", ref)
	}
	return a.told(i), err
}

// whole answers the address that names an inbox by the part before the @
// alone, as CreateInbox takes it, and any other reference as it is.
func (s *Service) whole(ref string) string {
	if ref = strings.TrimSpace(ref); ref == "" || strings.Contains(ref, "@") || strings.HasPrefix(ref, "inb_") {
		return ref
	}
	return ref + "@" + s.Config.Hostname
}

// Deleted reports whether an address was an inbox that somebody deleted,
// to an actor that sees every inbox and may delete them.
func (s *Service) Deleted(ctx context.Context, a Actor, ref string) (bool, error) {
	if a.Require(store.AccessManage) != nil || a.Inboxes != nil {
		return false, nil
	}
	return store.WasInbox(ctx, s.DB.Read(), strings.ToLower(s.whole(ref)))
}

// CreateInbox adds an inbox. The address may leave out the domain, for
// the one of the instance, or be empty, for a random one. The rules of
// the new inbox are the defaults of the instance, or those a deleted one
// had under the same address unless a person creates it: only a person
// changes rules. One that an agent or an API key creates sends nothing
// without a person, whatever the default, or it could give itself a way out.
func (s *Service) CreateInbox(ctx context.Context, a Actor, address, name string) (store.Inbox, error) {
	if err := a.Require(store.AccessManage); err != nil {
		return store.Inbox{}, err
	}
	local, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(address)), "@")
	if !ok {
		domain = s.Config.Hostname
	}
	if local == "" {
		local = "agent-" + word(6)
	}
	if !localPart.MatchString(local) || strings.Contains(local, "..") {
		return store.Inbox{}, invalid("address: %q may have letters, digits, dots, hyphens and underscores", local)
	}
	name = mail.Line(name)
	if utf8.RuneCountInString(name) > 100 {
		return store.Inbox{}, invalid("name: use at most 100 characters")
	}
	i := store.Inbox{
		ID: id.New("inb"), Address: local + "@" + domain, Domain: domain, Name: name, ReceivePolicy: store.ReceiveAnyone, SendPolicy: s.Config.DefaultSendPolicy, Approvals: 1,
		Trusted: []string{}, DailyLimit: DefaultDailyLimit, Outgoing: store.NewOutgoing(), Incoming: store.NewIncoming(), CreatedBy: a.Name, CreatedAt: s.Now(),
	}
	if a.Kind != Person {
		i.SendPolicy = store.SendApproval
	}
	if i.Address == s.noticeFrom() {
		return store.Inbox{}, invalid("address: the instance writes from %s, and agents would read what comes back to it; use another one", i.Address)
	}
	err := s.write(ctx, a, func(q store.Q) error {
		if _, err := store.GetDomain(ctx, q, domain); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return invalid("address: %s is not a domain of this instance", domain)
			}
			return err
		}
		if _, err := store.GetInbox(ctx, q, i.Address); !errors.Is(err, store.ErrNotFound) {
			if err != nil {
				return err
			}
			return refuse(http.StatusConflict, "address_taken", "%s already exists", i.Address)
		}
		detail, before := "", i
		past, err := store.PastRules(ctx, q, &before)
		switch {
		case err != nil:
			return err
		case past && a.Kind != Person:
			i, detail = before, "with the rules it had before"
		case past && before.Approvals > i.Approvals:
			i.Approvals, detail = before.Approvals, "with the approval of two people, as before"
		}
		if err := store.InsertInbox(ctx, q, i); err != nil {
			return err
		}
		if a.Inboxes != nil {
			if err := store.Widen(ctx, q, a.ID, i.ID); err != nil {
				return err
			}
		}
		return s.log(ctx, q, a, "inbox.created", i.Address, detail)
	})
	if err != nil {
		return store.Inbox{}, err
	}
	i, err = store.GetInbox(ctx, s.DB.Read(), i.ID)
	return a.told(i), err
}

func word(n int) string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

// Rules are the changes to an inbox; a nil field keeps its value.
type Rules struct {
	Name          *string
	ReceivePolicy *string
	SendPolicy    *string
	Approvals     *int
	Trusted       *[]string
	DailyLimit    *int
	Practice      *bool
	Redactions    *store.Redactions
	HoldWarnings  *bool
	Outgoing      *store.Outgoing
	Incoming      *store.Incoming
}

// MostApprovals is the most people an inbox asks to approve a message.
const MostApprovals = 2

// enough answers an error when fewer people can approve in an inbox than
// it asks for, so that nothing would leave it.
func (s *Service) enough(ctx context.Context, q store.Q, i store.Inbox) error {
	people, err := store.ListAccounts(ctx, q, s.site())
	if err != nil {
		return err
	}
	n := 0
	for _, p := range people {
		if approves(p, i.ID) {
			n++
		}
	}
	if n < i.Approvals {
		return refuse(http.StatusConflict, "too_few_people", "%s can approve in this inbox; invite another approver, who joins first", count(n, "person"))
	}
	return nil
}

// approves reports whether a person may approve in an inbox.
func approves(p store.Account, inboxID string) bool {
	a := person(p)
	return a.RequireRole(store.RoleApprover) == nil && a.sees(inboxID)
}

// UpdateInbox changes an inbox. An API key with manage access may change
// its name; the rules are for a person, so no agent widens its own. Where
// two people approve, a person proves who they are first, so that somebody
// who finds a browser logged in cannot lift that.
func (s *Service) UpdateInbox(ctx context.Context, a Actor, ref string, r Rules) (store.Inbox, error) {
	if err := a.Require(store.AccessManage); err != nil {
		return store.Inbox{}, err
	}
	rules := r != Rules{Name: r.Name}
	if rules {
		if err := a.RequireRole(store.RoleAdmin); err != nil {
			return store.Inbox{}, err
		}
	}
	i, err := s.Inbox(ctx, a, ref)
	if err != nil {
		return i, err
	}
	masks := false
	err = s.write(ctx, a, func(q store.Q) error {
		var err error
		if i, err = foundInbox(store.GetInbox(ctx, q, i.ID)); err != nil {
			return err
		}
		before := i
		if rules && before.Approvals > 1 {
			if err := s.proved(ctx, q, a); err != nil {
				return err
			}
		}
		changed, err := r.apply(&i)
		if err != nil || len(changed) == 0 {
			return err
		}
		if i.Approvals > before.Approvals {
			if err := s.enough(ctx, q, i); err != nil {
				return err
			}
		}
		if i.SendPolicy != before.SendPolicy || !slices.Equal(i.Trusted, before.Trusted) || !i.Outgoing.Same(before.Outgoing) {
			i.Revision++
		}
		if err := store.SaveInbox(ctx, q, i); err != nil {
			return err
		}
		if masks = !before.Redactions.Same(i.Redactions); masks {
			if err := store.RenewMasks(ctx, q, i); err != nil {
				return err
			}
		}
		return s.log(ctx, q, a, "inbox.changed", i.Address, strings.Join(changed, "; "))
	})
	if err == nil && masks {
		if _, err := s.IndexMasks(ctx, i.ID); err != nil {
			s.Log.ErrorContext(ctx, "search of masked mail", "inbox", i.Address, "error", err)
		}
		wake(s.Masks)
	}
	return a.told(i), err
}

func (r Rules) apply(i *store.Inbox) (changed []string, err error) {
	if r.Name != nil {
		if i.Name = mail.Line(*r.Name); utf8.RuneCountInString(i.Name) > 100 {
			return nil, invalid("name: use at most 100 characters")
		}
		changed = append(changed, "name: "+i.Name)
	}
	if r.ReceivePolicy != nil {
		if i.ReceivePolicy = *r.ReceivePolicy; !slices.Contains([]string{store.ReceiveAnyone, store.ReceiveTrusted}, i.ReceivePolicy) {
			return nil, invalid("receive_policy is anyone or trusted")
		}
		changed = append(changed, "receives from: "+i.ReceivePolicy)
	}
	if r.SendPolicy != nil {
		if i.SendPolicy = *r.SendPolicy; !slices.Contains([]string{store.SendApproval, store.SendReplies, store.SendAnyone}, i.SendPolicy) {
			return nil, invalid("send_policy is approval, replies or anyone")
		}
		changed = append(changed, "sends without approval: "+map[string]string{store.SendApproval: "never", store.SendReplies: "answers", store.SendAnyone: "to anyone"}[i.SendPolicy])
	}
	if r.Approvals != nil && *r.Approvals != i.Approvals {
		if i.Approvals = *r.Approvals; i.Approvals < 1 || i.Approvals > MostApprovals {
			return nil, invalid("approvals is 1 or %d", MostApprovals)
		}
		changed = append(changed, "approvals: "+map[int]string{1: "one person", 2: "two people"}[i.Approvals])
	}
	if r.Trusted != nil {
		if i.Trusted, err = senders("trusted", *r.Trusted); err != nil {
			return nil, err
		}
		changed = append(changed, "trusted: "+strings.Join(i.Trusted, ", "))
	}
	if r.DailyLimit != nil {
		if i.DailyLimit = *r.DailyLimit; i.DailyLimit < 0 || i.DailyLimit > 100000 {
			return nil, invalid("daily_limit is from 0 to 100000")
		}
		changed = append(changed, "daily limit")
	}
	return r.controls(i, changed)
}

// DeleteInbox removes an inbox with its mail, also when the caller does
// not wait for the end.
func (s *Service) DeleteInbox(ctx context.Context, a Actor, ref string) error {
	if err := a.Require(store.AccessManage); err != nil {
		return err
	}
	i, err := s.Inbox(ctx, a, ref)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	err = s.purge(ctx, func(q store.Q) ([]store.Message, error) {
		return store.ListMessages(ctx, q, store.Filter{Inboxes: []string{i.ID}, Oldest: true, Limit: purged})
	}, func(q store.Q) error {
		if err := store.DeleteInbox(ctx, q, i.ID); err != nil {
			return err
		}
		return s.log(ctx, q, a, "inbox.deleted", i.Address, "")
	})
	s.announce(i.ID)
	_, err = found(i, err, "inbox")
	return err
}

// scope narrows a filter to what the actor may read: an agent and an API
// key see no held message and only their inboxes, and who reads an inbox
// masked searches its masked text.
func (s *Service) scope(ctx context.Context, a Actor, inbox string, f *store.Filter) error {
	if err := a.Require(store.AccessRead); err != nil {
		return err
	}
	f.Inboxes = a.Inboxes
	if inbox != "" {
		i, err := s.Inbox(ctx, a, inbox)
		if err != nil {
			return err
		}
		f.Inboxes = []string{i.ID}
	}
	if a.Kind != Person {
		if f.Status == store.Held {
			return errHeld
		}
		f.Hide = store.Held
	}
	if f.Query != "" && a.reads == store.ReadsFacts {
		return errFacts
	}
	if f.Query != "" && a.reads == store.ReadsText {
		if f.Whole = true; mixes(f.Query) {
			return errWholeWords
		}
	}
	if !a.masked() || f.Query == "" {
		return nil
	}
	var err error
	f.Masked, err = store.MaskedInboxes(ctx, s.DB.Read(), f.Inboxes)
	return err
}

// mixes reports whether a word of a search has letters and digits, as the
// secret of a link does: who may not read one would find it out, a part at
// a time, by what a search answers.
func mixes(query string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(query, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) }), func(word string) bool {
		return strings.ContainsFunc(word, unicode.IsLetter) && strings.ContainsFunc(word, unicode.IsNumber)
	})
}

var errHeld = &Error{Status: http.StatusForbidden, Code: "held", Detail: "held messages are for a person, who releases or deletes them in the console; an inbox says how many it has"}

// List answers the messages a filter chooses among those the actor sees.
func (s *Service) List(ctx context.Context, a Actor, inbox string, f store.Filter) ([]store.Message, error) {
	if err := s.scope(ctx, a, inbox, &f); err != nil {
		return nil, err
	}
	list, err := store.ListMessages(ctx, s.DB.Read(), f)
	if err != nil {
		return nil, err
	}
	each := make([]*store.Message, len(list))
	for i := range list {
		each[i] = &list[i]
	}
	if err := s.standing(ctx, s.DB.Read(), each...); err != nil {
		return nil, err
	}
	if err := s.expose(ctx, a, each...); err != nil {
		return nil, err
	}
	return list, s.mask(ctx, a, f.Text, each...)
}

// Threads answers the conversations with a message the filter chooses.
func (s *Service) Threads(ctx context.Context, a Actor, inbox string, f store.Filter) ([]store.Thread, error) {
	if err := s.scope(ctx, a, inbox, &f); err != nil {
		return nil, err
	}
	list, err := store.ListThreads(ctx, s.DB.Read(), f)
	if err != nil {
		return nil, err
	}
	each := make([]*store.Message, len(list))
	for i := range list {
		if err := s.maskThread(ctx, a, &list[i]); err != nil {
			return nil, err
		}
		each[i] = &list[i].Last
	}
	if err := s.standing(ctx, s.DB.Read(), each...); err != nil {
		return nil, err
	}
	if err := s.expose(ctx, a, each...); err != nil {
		return nil, err
	}
	return list, s.mask(ctx, a, false, each...)
}

// maskThread masks what a thread says apart from its last message: the
// name of who wrote, and the message that came back. No name keeps an
// address in it, which a misleading link may go to.
func (s *Service) maskThread(ctx context.Context, a Actor, t *store.Thread) (err error) {
	if a.reads == store.ReadsFacts {
		if t.From != nil {
			t.From = &store.Address{Address: wordless(t.From.Address)}
		}
		if t.Returned != nil {
			t.Returned = &store.Returned{ID: t.Returned.ID}
		}
		return nil
	}
	limited := notShown[a.reads] != nil
	if !a.masked() && !limited {
		return nil
	}
	c := &cover{}
	if a.masked() {
		c = coverOf(t.Last)
	}
	cut := func(s string) string {
		if limited {
			return linkless(s)
		}
		return s
	}
	name := func(who store.Address) store.Address {
		return store.Address{Name: c.text(cut(link.Strip(who.Name, link.With(linkWithheld)))), Address: who.Address}
	}
	if c.masker.Has(redact.Code) && t.Returned != nil {
		unverified, others, err := store.CodesOf(ctx, s.DB.Read(), t.Last.ThreadID)
		if err != nil {
			return err
		}
		if c.codes = unverified; c.masker.Has(redact.Unexpected) {
			c.codes = slices.Concat(unverified, others)
		}
	}
	if t.From != nil {
		t.From = new(name(*t.From))
	}
	if t.Returned != nil {
		back := store.Returned{ID: t.Returned.ID, Subject: c.text(cut(t.Returned.Subject))}
		for _, to := range t.Returned.To {
			back.To = append(back.To, name(to))
		}
		t.Returned = &back
	}
	return nil
}

// Get answers one message, with what the inbox masks for the actor left
// out.
func (s *Service) Get(ctx context.Context, a Actor, ref string) (store.Message, error) {
	m, err := s.get(ctx, s.DB.Read(), a, ref)
	if err != nil {
		return m, err
	}
	if err := s.expose(ctx, a, &m); err != nil {
		return m, err
	}
	return m, s.mask(ctx, a, true, &m)
}

func (s *Service) get(ctx context.Context, q store.Q, a Actor, ref string) (store.Message, error) {
	if err := a.Require(store.AccessRead); err != nil {
		return store.Message{}, err
	}
	m, err := a.message(ctx, q, ref)
	if err != nil {
		return m, err
	}
	if m.Status == store.Held && a.Kind != Person {
		return store.Message{}, refuse(http.StatusForbidden, "held", "this message is held until a person releases it in the console")
	}
	return m, s.standing(ctx, q, &m)
}

// Thread answers the last messages of a conversation before one of them,
// newest first; before 0 is the end.
func (s *Service) Thread(ctx context.Context, a Actor, ref string, before int64, limit int) ([]store.Message, error) {
	list, err := s.List(ctx, a, "", store.Filter{Thread: ref, Before: before, Text: true, Limit: limit})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, a.unknown("thread", ref)
	}
	return list, nil
}

// DeleteMessage removes a message for good. Who decides about held mail
// may delete a message that is held.
func (s *Service) DeleteMessage(ctx context.Context, a Actor, ref string) error {
	var m store.Message
	if err := a.Require(store.AccessRead); err != nil {
		return err
	}
	err := s.write(ctx, a, func(q store.Q) error {
		var err error
		if m, err = s.get(ctx, q, a, ref); err != nil {
			return err
		}
		if a.Kind == Person && m.Status == store.Held {
			err = a.RequireRole(store.RoleApprover)
		} else {
			err = a.Require(store.AccessManage)
		}
		if err != nil {
			return err
		}
		if m.Status == store.Sending || m.Status == store.Queued {
			return refuse(http.StatusConflict, "being_sent", "this message is being sent")
		}
		if err := store.DeleteMessage(ctx, q, m); err != nil {
			return err
		}
		return s.log(ctx, q, a, "message.deleted", m.ID, "in "+m.Inbox)
	})
	if err != nil {
		return err
	}
	s.announce(m.ID)
	return s.Blobs.Remove(m.ID)
}

// Pending answers how many messages wait for a person in the inboxes a
// person sees.
func (s *Service) Pending(ctx context.Context, a Actor) (waiting, held int, err error) {
	if err := a.RequireRole(store.RoleReader); err != nil {
		return 0, 0, err
	}
	return store.Pending(ctx, s.DB.Read(), a.Inboxes, a.ID)
}

// Undecided answers how many messages wait for the approval of the person
// who asks: those of the inboxes they see, without the ones they approved.
func (s *Service) Undecided(ctx context.Context, a Actor) (int, error) {
	if err := a.RequireRole(store.RoleReader); err != nil {
		return 0, err
	}
	return store.Undecided(ctx, s.DB.Read(), a.Inboxes, a.ID)
}

// Domain answers one of the domains that Domains answers.
func (s *Service) Domain(ctx context.Context, a Actor, name string) (store.Domain, error) {
	list, err := s.Domains(ctx, a)
	if err != nil {
		return store.Domain{}, err
	}
	name = strings.ToLower(strings.TrimSpace(name))
	at := slices.IndexFunc(list, func(d store.Domain) bool { return d.Name == name })
	if at < 0 {
		return store.Domain{}, missing("domain")
	}
	return list[at], nil
}

// Domains answers the domains of the instance, or those of its inboxes for
// an actor that is limited to some.
func (s *Service) Domains(ctx context.Context, a Actor) ([]store.Domain, error) {
	if err := a.Require(store.AccessRead); err != nil {
		return nil, err
	}
	list, err := store.ListDomains(ctx, s.DB.Read())
	if err != nil || a.Inboxes == nil {
		return list, err
	}
	mine, err := s.Inboxes(ctx, a, "", "", len(a.Inboxes))
	if err != nil {
		return nil, err
	}
	own := map[string]int{}
	for _, i := range mine {
		own[i.Domain]++
	}
	for i := range list {
		list[i].Inboxes = own[list[i].Name]
	}
	return slices.DeleteFunc(list, func(d store.Domain) bool { return own[d.Name] == 0 }), nil
}

// AddDomain lets the instance receive mail for a domain and checks it.
func (s *Service) AddDomain(ctx context.Context, a Actor, name string) (store.Domain, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return store.Domain{}, err
	}
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if !config.ValidDomain(name) {
		return store.Domain{}, invalid("name: %q is not a domain such as agents.example.com", name)
	}
	if s.Config.Hostname == config.Local {
		return store.Domain{}, refuse(http.StatusConflict, "no_hostname", "set INBOX_HOSTNAME to the name of this server before adding a domain")
	}
	err := s.write(ctx, a, func(q store.Q) error {
		if _, err := store.GetDomain(ctx, q, name); !errors.Is(err, store.ErrNotFound) {
			if err != nil {
				return err
			}
			return refuse(http.StatusConflict, "domain_exists", "%s is already here", name)
		}
		if err := store.AddDomain(ctx, q, name, s.Now()); err != nil {
			return err
		}
		return s.log(ctx, q, a, "domain.added", name, "")
	})
	if err != nil {
		return store.Domain{}, err
	}
	return s.CheckDomain(ctx, a, name)
}

// DeleteDomain removes a domain without inboxes.
func (s *Service) DeleteDomain(ctx context.Context, a Actor, name string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		d, err := foundDomain(store.GetDomain(ctx, q, name))
		if err != nil {
			return err
		}
		if name == s.Config.Hostname {
			return refuse(http.StatusConflict, "domain_in_use", "%s is the hostname of the instance", name)
		}
		if d.Inboxes > 0 {
			return refuse(http.StatusConflict, "domain_in_use", "%s has inboxes; delete them first", name)
		}
		if err := store.DeleteDomain(ctx, q, name); err != nil {
			return err
		}
		if err := store.SetSetting(ctx, q, handedSetting+name, ""); err != nil {
			return err
		}
		return s.log(ctx, q, a, "domain.deleted", name, "")
	})
}

// CheckDomain asks DNS for the records of a domain and stores the answer.
func (s *Service) CheckDomain(ctx context.Context, a Actor, name string) (store.Domain, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return store.Domain{}, err
	}
	d, err := foundDomain(store.GetDomain(ctx, s.DB.Read(), name))
	if err != nil {
		return d, err
	}
	if name != config.Local {
		if err := s.refresh(ctx, d); err != nil {
			return d, err
		}
	}
	return store.GetDomain(ctx, s.DB.Read(), name)
}

const (
	receiving = "Receiving"
	server    = "Server"
)

func (s *Service) checkMX(ctx context.Context, name string) (store.Check, error) {
	host := s.Config.Hostname
	c := store.Check{Name: receiving, Host: "MX " + name, Expected: "10 " + host, Status: "fail", Detail: "No MX record"}
	records, err := s.Mail.DNS.LookupMX(ctx, name)
	for _, r := range records {
		got := strings.ToLower(strings.TrimSuffix(r.Host, "."))
		c.Found, c.Detail = got, "The MX record names another server"
		if got == host {
			c.Status, c.Detail = "ok", ""
			return c, nil
		}
	}
	if s.receivesOverHTTP(ctx, name) {
		return overHTTP(c), nil
	}
	if strings.HasSuffix(c.Found, ".mx.cloudflare.net") {
		c.Detail = "Cloudflare receives this mail; it arrives here once an Email Worker hands it in"
	}
	return c, unanswered(err)
}

func (s *Service) checkServer(ctx context.Context, _ string) (store.Check, error) {
	c := store.Check{Name: server, Host: "A " + s.Config.Hostname, Expected: "The address of this server", Hint: true, Status: "fail", Detail: "No A or AAAA record"}
	ips, err := s.Mail.DNS.LookupIPAddr(ctx, s.Config.Hostname)
	if len(ips) > 0 {
		c.Found, c.Status, c.Detail = ips[0].String(), "ok", ""
		if private(ips[0].IP) {
			c.Status, c.Detail = "fail", "This address is not reachable from the internet"
		}
	}
	seen := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		seen = append(seen, ip.IP)
	}
	if c.IPv4, c.IPv6 = public(seen); c.IPv4 == "" && c.IPv6 == "" && s.Addresses != nil {
		c.IPv4, c.IPv6 = public(s.Addresses())
	}
	return c, unanswered(err)
}

// public answers the first IPv4 and the first IPv6 address of a list that
// the internet reaches, "" without one.
func public(ips []net.IP) (v4, v6 string) {
	for _, ip := range ips {
		switch four := ip.To4(); {
		case ip == nil || private(ip) || !ip.IsGlobalUnicast():
		case four != nil && v4 == "":
			v4 = four.String()
		case four == nil && v6 == "":
			v6 = ip.String()
		}
	}
	return v4, v6
}

// Machine answers the addresses of the network interfaces of this machine.
func Machine() []net.IP {
	list, _ := net.InterfaceAddrs()
	var ips []net.IP
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok {
			ips = append(ips, n.IP)
		}
	}
	return ips
}

func (s *Service) text(ctx context.Context, name, prefix string) (string, error) {
	list, err := s.Mail.DNS.LookupTXT(ctx, name)
	for _, v := range list {
		if strings.HasPrefix(strings.ToLower(v), prefix) {
			return v, nil
		}
	}
	return "", unanswered(err)
}

func (s *Service) checkSPF(ctx context.Context, name string) (store.Check, error) {
	c := store.Check{Name: "SPF", Host: "TXT " + name, Expected: "Given by your sending service", Hint: true, Status: "ok"}
	var err error
	c.Found, err = s.text(ctx, name, "v=spf1")
	if !s.delivers() {
		if c.Found == "" {
			c.Status, c.Detail = "warn", "Mail then depends on the DKIM signature of the service. A test on the Sending page tells whether that is enough"
		}
		return c, err
	}
	c.Expected, c.Hint = "v=spf1 a:"+s.Config.Hostname+" -all", false
	if c.Found == "" {
		c.Status, c.Detail = "warn", "Sent mail may be marked as spam"
		return c, err
	}
	ips, err := s.Mail.DNS.LookupIPAddr(ctx, s.Config.Hostname)
	for _, ip := range ips {
		got, err := spf.CheckHostWithSender(ip.IP, s.Config.Hostname, "test@"+name, spf.WithContext(ctx), spf.WithResolver(s.Mail.DNS))
		if got == spf.TempError {
			return c, err
		}
		if got != spf.Pass {
			c.Status, c.Detail = "warn", "This record does not allow "+ip.String()+", the address of this server"
			return c, nil
		}
	}
	return c, unanswered(err)
}

const (
	handedSetting  = "handed_in "
	handedLifetime = 30 * 24 * time.Hour
)

// overHTTP is the check of a domain whose mail another program receives
// and hands in, so its MX record names that program.
func overHTTP(c store.Check) store.Check {
	c.Status, c.Detail, c.Expected, c.Hint = "ok", "", "Handed in over HTTP", true
	return c
}

// handed answers when mail for a domain last came in over HTTP, to the
// day.
func (s *Service) handed(ctx context.Context, domain string) (time.Time, error) {
	text, err := store.Setting(ctx, s.DB.Read(), handedSetting+domain)
	if err != nil || text == "" {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, text)
}

func (s *Service) receivesOverHTTP(ctx context.Context, domain string) bool {
	at, err := s.handed(ctx, domain)
	return err == nil && s.Now().Sub(at) < handedLifetime
}

func (s *Service) noteHanded(ctx context.Context, addresses []string) error {
	var domains []string
	for _, address := range addresses {
		_, domain, _ := strings.Cut(strings.ToLower(strings.TrimSpace(address)), "@")
		domains = append(domains, domain)
	}
	slices.Sort(domains)
	for _, name := range slices.Compact(domains) {
		at, err := s.handed(ctx, name)
		if err != nil {
			return err
		}
		if s.Now().Sub(at) < 24*time.Hour {
			continue
		}
		err = s.DB.Write(ctx, func(q store.Q) error {
			d, err := store.GetDomain(ctx, q, name)
			if err != nil {
				return err
			}
			d.Checks = slices.DeleteFunc(d.Checks, func(c store.Check) bool { return c.Name == server })
			for i, c := range d.Checks {
				if c.Name == receiving && c.Status != "ok" {
					d.Checks[i] = overHTTP(c)
				}
			}
			if err := store.SaveChecks(ctx, q, name, d.Checks, d.CheckedAt); err != nil {
				return err
			}
			return store.SetSetting(ctx, q, handedSetting+name, s.Now().Format(time.RFC3339))
		})
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}

func private(ip net.IP) bool { return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() }
