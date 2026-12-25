package inbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

const (
	maxLimit   = 100000
	maxDomains = 100

	// What leaves without a person before the next message waits, whatever
	// the policy of the inbox. They are far above what a conversation needs,
	// and stop a program that runs in circles.
	mostInThread  = 10
	mostToAddress = 50
	mostSameText  = 10

	// MostWaiting is how many messages of one agent or API key wait for a
	// person at a time.
	MostWaiting = 50
)

// control applies to a new message what holds beside the send policy of
// its inbox: the limits of the agent or the API key that wrote it, a pause,
// and how fast mail leaves, which make it wait, and the practice mode of
// the inbox, in which it ends without leaving. None holds for a person.
// Text is what its writer wrote, without the label of the instance, and
// found has what made it wait before. A message that starts to wait asks for
// a notice.
func (s *Service) control(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, m *store.Message, text string, found []store.Finding) error {
	limited := a.Kind == APIKey || a.Kind == Agent
	stop := func(reason, limit string) {
		found = append(found, store.Finding{Check: CheckLimit, Detail: reason})
		m.Status, m.WaitingReason, m.Limit = store.WaitingApproval, sentences(m.WaitingReason, reason), limit
	}
	if limited && a.ID != "" {
		reason, limit, fresh, err := s.limited(ctx, q, a, inbox, *m)
		if err != nil {
			return err
		}
		if reason == "" {
			err = store.CountActorSend(ctx, q, a.ID, *m, fresh)
		}
		if err != nil {
			return err
		}
		if reason != "" {
			stop(reason, limit)
		}
	}
	words := gist(text)
	strangers, err := s.strangers(ctx, q, inbox, *m)
	if err != nil {
		return err
	}
	if limited && m.Limit == "" {
		reason, limit, err := s.paced(ctx, q, a, inbox, *m, words, strangers)
		if err != nil {
			return err
		}
		if reason != "" {
			stop(reason, limit)
		}
	}
	if m.Review != nil {
		m.Review.Findings = found
	}
	if limited && m.Status == store.WaitingApproval && !inbox.Practice && a.ID != "" {
		waiting, err := store.WaitingOf(ctx, q, a.ID)
		if err != nil {
			return err
		}
		if waiting >= MostWaiting {
			return refuse(http.StatusTooManyRequests, "too_many_waiting", "%s from %s wait for a person, and that is the most; one of them has to be decided before another can wait", count(waiting, "message"), a.Name)
		}
	}
	if !inbox.Practice || !limited {
		if err := store.CountAddressed(ctx, q, *m, store.Addressed{Actor: a.ID, Gist: words, Alone: limited && m.Status == store.Queued, First: strangers}); err != nil {
			return err
		}
	}
	if limited && inbox.Practice {
		m.Would = store.WouldSend
		if m.Status == store.WaitingApproval {
			m.Would = store.WouldWait
		}
		m.Status = store.Practice
		return nil
	}
	if m.Status == store.WaitingApproval {
		writer := ""
		if a.Kind == Person {
			writer = a.ID
		}
		return s.notice(ctx, q, inbox, m.WaitingReason, writer)
	}
	return nil
}

// WaitingOf counts the messages of an agent or an API key that wait for a
// person, of which it has MostWaiting at the most.
func (s *Service) WaitingOf(ctx context.Context, a Actor) (int, error) {
	return store.WaitingOf(ctx, s.DB.Read(), a.ID)
}

// strangers answers the recipients that no inbox of the instance had mail
// with, apart from its own inboxes and those on the trusted list.
func (s *Service) strangers(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) ([]string, error) {
	local, err := store.FindInboxes(ctx, q, m.Recipients())
	if err != nil {
		return nil, err
	}
	return store.Strangers(ctx, q, slices.DeleteFunc(m.Recipients(), func(r string) bool { return local[r] != "" || inbox.Trusts(r) }))
}

// paced answers why how fast mail leaves makes a message of an agent or an
// API key wait, with the name of the limit, or "": a pause since mail came
// back, or more than a person would write.
func (s *Service) paced(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, m store.Message, words string, strangers []string) (reason, limit string, err error) {
	paused, err := store.PausedFor(ctx, q, a.ID, inbox.Domain)
	if err == nil {
		return paused.Name + " sends nothing without a person: " + paused.Reason, store.LimitPaused, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return "", "", err
	}
	p, err := store.PaceOf(ctx, q, m, words, m.CreatedAt.Add(-time.Hour), m.CreatedAt.Add(-day))
	if err != nil {
		return "", "", err
	}
	budget := cmp.Or(s.Config.DailyFirstContacts, config.DailyFirstContacts)
	switch n := len(m.Recipients()); {
	case n > 1 && p.Recipients+n > inbox.DailyLimit:
		return fmt.Sprintf("%s wrote to %s in 24 hours, and with these it would pass its limit of %d", inbox.Address, plural(p.Recipients, "address", "addresses"), inbox.DailyLimit), store.LimitInboxRecipients, nil
	case p.Thread >= mostInThread:
		return fmt.Sprintf("%s left in this conversation in an hour without a person", count(p.Thread, "message")), store.LimitThreadPace, nil
	case p.ToAddress >= mostToAddress:
		return fmt.Sprintf("%s got %s in 24 hours without a person", p.Address, count(p.ToAddress, "message")), store.LimitAddressPace, nil
	case len(strangers) > 0 && p.Same+len(strangers) > mostSameText:
		return fmt.Sprintf("%s who had no mail from here before got these words in 24 hours", plural(p.Same, "person", "people")), store.LimitSameText, nil
	case len(strangers) > 0 && p.First+len(strangers) > budget:
		return fmt.Sprintf("this instance wrote to %s for the first time in 24 hours without a person, and its limit is %d", plural(p.First, "address", "addresses"), budget), store.LimitFirstContacts, nil
	}
	return "", "", nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// rehearsed adds to the history of a message written in practice what
// the rules would have done with it.
func (s *Service) rehearsed(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) error {
	if m.Status != store.Practice {
		return nil
	}
	return s.happened(ctx, q, m, store.KindPractice, itself, store.Evidence{
		Status: m.Status, WouldHave: m.Would, Reason: m.WaitingReason, Limit: m.Limit, SendPolicy: inbox.SendPolicy, To: m.Recipients(),
	})
}

func (s *Service) limitsOf(ctx context.Context, q store.Q, a Actor) (store.Limits, error) {
	var l store.Limits
	var err error
	switch {
	case a.ID == "":
	case a.Kind == APIKey:
		var k store.Key
		k, err = store.GetKey(ctx, q, a.ID)
		l = k.Limits
	case a.Kind == Agent:
		var g store.Grant
		g, err = store.GetGrant(ctx, q, a.ID)
		l = g.Limits
	}
	if errors.Is(err, store.ErrNotFound) {
		err = nil
	}
	return l, err
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// limited answers why the limits of an actor make a message wait, with
// the name of the limit, or "", and the recipients that never wrote to
// the inbox.
func (s *Service) limited(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, m store.Message) (reason, limit string, fresh []string, err error) {
	l, err := s.limitsOf(ctx, q, a)
	if err != nil {
		return "", "", nil, err
	}
	recipients := m.Recipients()
	known, err := store.KnownSenders(ctx, q, inbox.ID, recipients)
	if err != nil {
		return "", "", nil, err
	}
	fresh = slices.DeleteFunc(slices.Clone(recipients), func(r string) bool { return slices.Contains(known, r) })
	used, repeated, err := store.ActorUsage(ctx, q, a.ID, m.CreatedAt.Add(-day), fresh)
	if err != nil {
		return "", "", nil, err
	}
	if len(l.RecipientDomains) > 0 {
		allowed := store.Inbox{Trusted: l.RecipientDomains}
		for _, r := range recipients {
			if !allowed.Trusts(r) {
				return fmt.Sprintf("%s may write only to %s, and %s is outside that", a.Name, strings.Join(l.RecipientDomains, ", "), r), store.LimitDomains, fresh, nil
			}
		}
	}
	if l.DailyMessages != nil && used.Messages >= *l.DailyMessages {
		return fmt.Sprintf("%s reached its limit of %s in 24 hours", a.Name, count(*l.DailyMessages, "message")), store.LimitMessages, fresh, nil
	}
	if added := len(fresh) - repeated; l.DailyNewRecipients != nil && added > 0 && used.NewRecipients+added > *l.DailyNewRecipients {
		return fmt.Sprintf("%s reached its limit of %s in 24 hours, and %s never wrote to this inbox", a.Name, count(*l.DailyNewRecipients, "new recipient"), fresh[0]), store.LimitRecipients, fresh, nil
	}
	return "", "", fresh, nil
}

// checkLimits answers limits as they are stored, or what is wrong with
// them.
func checkLimits(l store.Limits) (store.Limits, error) {
	for name, n := range map[string]*int{store.LimitMessages: l.DailyMessages, store.LimitRecipients: l.DailyNewRecipients} {
		if n != nil && (*n < 0 || *n > maxLimit) {
			return l, invalid("limits: %s is from 0 to %d", name, maxLimit)
		}
	}
	var domains []string
	for _, d := range l.RecipientDomains {
		entry, ok := trustedEntry(d)
		if entry == "" || slices.Contains(domains, entry) {
			continue
		}
		if !ok || strings.Contains(entry, "@") {
			return l, invalid("limits: %q is not a domain, or *.example.com for the subdomains of one", d)
		}
		domains = append(domains, entry)
	}
	if len(domains) > maxDomains {
		return l, invalid("limits: recipient_domains has at most %d entries", maxDomains)
	}
	l.RecipientDomains = domains
	if l.Reads != "" && !slices.Contains(readings, l.Reads) {
		return l, invalid("limits: reads is one of %s", strings.Join(readings, ", "))
	}
	if l.Reads == store.ReadsEverything {
		l.Reads = ""
	}
	return l, nil
}

func describeLimits(l store.Limits) string {
	var parts []string
	if l.DailyMessages != nil {
		parts = append(parts, count(*l.DailyMessages, "message")+" a day")
	}
	if l.DailyNewRecipients != nil {
		parts = append(parts, count(*l.DailyNewRecipients, "new recipient")+" a day")
	}
	if len(l.RecipientDomains) > 0 {
		parts = append(parts, "only to "+strings.Join(l.RecipientDomains, ", "))
	}
	if l.Reads != "" {
		parts = append(parts, "reads "+map[string]string{store.ReadsText: "text without links and files", store.ReadsFacts: "no word of a sender"}[l.Reads])
	}
	if parts == nil {
		return "no limits"
	}
	return strings.Join(parts, "; ")
}

// Allowance answers the limits of the actor itself and what it wrote in
// the last 24 hours.
func (s *Service) Allowance(ctx context.Context, a Actor) (store.Limits, store.Usage, error) {
	l, err := s.limitsOf(ctx, s.DB.Read(), a)
	if err != nil || a.ID == "" || a.Kind == Person {
		return l, store.Usage{}, err
	}
	u, _, err := store.ActorUsage(ctx, s.DB.Read(), a.ID, s.Now().Add(-day), []string{})
	return l, u, err
}

// Usage answers what every agent and API key wrote in the last 24 hours,
// by id.
func (s *Service) Usage(ctx context.Context, a Actor) (map[string]store.Usage, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.UsageByActor(ctx, s.DB.Read(), s.Now().Add(-day))
}

// SetKeyLimits replaces the limits of an API key.
func (s *Service) SetKeyLimits(ctx context.Context, a Actor, ref string, l store.Limits) (store.Key, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return store.Key{}, err
	}
	l, err := checkLimits(l)
	if err != nil {
		return store.Key{}, err
	}
	err = s.write(ctx, a, func(q store.Q) error {
		name, err := store.SetKeyLimits(ctx, q, ref, l)
		if err != nil {
			return err
		}
		return s.log(ctx, q, a, "key.changed", name, describeLimits(l))
	})
	if err != nil {
		return found(store.Key{}, err, "API key")
	}
	k, err := store.GetKey(ctx, s.DB.Read(), ref)
	return found(k, err, "API key")
}

// SetAgentLimits replaces the limits of a connected agent.
func (s *Service) SetAgentLimits(ctx context.Context, a Actor, ref string, l store.Limits) (store.Grant, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return store.Grant{}, err
	}
	l, err := checkLimits(l)
	if err != nil {
		return store.Grant{}, err
	}
	var g store.Grant
	err = s.write(ctx, a, func(q store.Q) error {
		if err := store.SetGrantLimits(ctx, q, ref, l); err != nil {
			return err
		}
		if g, err = store.GetGrant(ctx, q, ref); err != nil {
			return err
		}
		return s.log(ctx, q, a, "agent.changed", g.ClientName, describeLimits(l))
	})
	return found(g, err, "agent")
}

var onOff = map[bool]string{true: "on", false: "off"}

// controls applies the practice mode, the hold of mail with a warning and
// the redactions of a change of rules.
func (r Rules) controls(i *store.Inbox, changed []string) ([]string, error) {
	if r.Practice != nil && *r.Practice != i.Practice {
		i.Practice = *r.Practice
		changed = append(changed, "practice: "+onOff[i.Practice])
	}
	if r.HoldWarnings != nil && *r.HoldWarnings != i.HoldWarnings {
		i.HoldWarnings = *r.HoldWarnings
		changed = append(changed, "holds mail with a warning: "+onOff[i.HoldWarnings])
	}
	changed, err := r.outgoing(i, changed)
	if err != nil {
		return changed, err
	}
	if changed, err = r.incoming(i, changed); err != nil || r.Redactions == nil {
		return changed, err
	}
	next := store.Redactions{Kinds: []string{}, Patterns: []string{}, UnmaskedFiles: r.Redactions.UnmaskedFiles}
	for _, k := range redact.Kinds {
		if slices.Contains(r.Redactions.Kinds, k) {
			next.Kinds = append(next.Kinds, k)
		}
	}
	for _, k := range r.Redactions.Kinds {
		if !slices.Contains(redact.Kinds, k) {
			return nil, invalid("redactions: %q is not one of %s", k, strings.Join(redact.Kinds, ", "))
		}
	}
	if next.Patterns, err = patterns("redactions", r.Redactions.Patterns); err != nil {
		return nil, err
	}
	if next.UnmaskedFiles != i.Redactions.UnmaskedFiles {
		changed = append(changed, "files that cannot be masked go to agents: "+onOff[next.UnmaskedFiles])
	}
	same := next.Same(i.Redactions)
	if i.Redactions = next; same {
		return changed, nil
	}
	what := slices.Clone(next.Kinds)
	if n := len(next.Patterns); n > 0 {
		what = append(what, count(n, "pattern"))
	}
	if len(what) == 0 {
		what = []string{"nothing"}
	}
	return append(changed, "masks for agents: "+strings.Join(what, ", ")), nil
}

// incoming applies the rules on what an inbox receives of a change.
func (r Rules) incoming(i *store.Inbox, changed []string) ([]string, error) {
	if r.Incoming == nil {
		return changed, nil
	}
	next := store.Incoming{HoldAccount: r.Incoming.HoldAccount}
	var err error
	if next.HoldSenders, err = senders("hold_senders", r.Incoming.HoldSenders); err != nil {
		return nil, err
	}
	if next.HoldAccount != i.Incoming.HoldAccount {
		changed = append(changed, "holds mail that can take over an account: "+onOff[next.HoldAccount])
	}
	if !slices.Equal(next.HoldSenders, i.Incoming.HoldSenders) {
		changed = append(changed, "always holds mail of: "+cmp.Or(strings.Join(next.HoldSenders, ", "), "nobody"))
	}
	i.Incoming = next
	return changed, nil
}

// maxSenders is the most entries of a list of senders.
const maxSenders = 500

// senders answers a list of addresses and domains as it is stored.
func senders(field string, list []string) ([]string, error) {
	out := []string{}
	for _, l := range list {
		entry, ok := trustedEntry(l)
		if entry == "" || slices.Contains(out, entry) {
			continue
		}
		if !ok {
			return nil, invalid("%s: %q is not an address, a domain, or *.example.com for the subdomains of one", field, entry)
		}
		out = append(out, entry)
	}
	if len(out) > maxSenders {
		return nil, invalid("%s has at most %d entries", field, maxSenders)
	}
	return out, nil
}

// OutgoingKinds are the kinds of personal data an inbox looks for in what
// agents write.
var OutgoingKinds = []string{redact.Card, redact.IBAN, redact.CPF, redact.CNPJ, store.Contacts}

// outgoing applies the rules about what agents write of a change of rules.
func (r Rules) outgoing(i *store.Inbox, changed []string) ([]string, error) {
	if r.Outgoing == nil {
		return changed, nil
	}
	o := *r.Outgoing
	next := store.Outgoing{Links: []string{}, AnswersCarry: o.AnswersCarry, AfterReading: cmp.Or(o.AfterReading, store.ReadingUnverified), Kinds: []string{}, Words: []string{}}
	if next.AfterReading != store.ReadingOff && next.AfterReading != store.ReadingUnverified {
		return nil, invalid("outgoing: after_reading is off or unverified")
	}
	for _, l := range o.Links {
		entry, ok := trustedEntry(l)
		if strings.Contains(l, "/") {
			entry, ok = trustedEntry(link.Site(link.Full(l)))
		}
		if entry == "" || slices.Contains(next.Links, entry) {
			continue
		}
		if !ok || strings.Contains(entry, "@") {
			return nil, invalid("outgoing: %q is not a site, such as docs.example.com, or *.example.com for the hosts under one", l)
		}
		next.Links = append(next.Links, entry)
	}
	if len(next.Links) > maxDomains {
		return nil, invalid("outgoing: links has at most %d entries", maxDomains)
	}
	for _, k := range OutgoingKinds {
		if slices.Contains(o.Kinds, k) {
			next.Kinds = append(next.Kinds, k)
		}
	}
	for _, k := range o.Kinds {
		if !slices.Contains(OutgoingKinds, k) {
			return nil, invalid("outgoing: %q is not one of %s", k, strings.Join(OutgoingKinds, ", "))
		}
	}
	var err error
	if next.Words, err = patterns("outgoing", o.Words); err != nil {
		return nil, err
	}
	if next.Label, err = labelRule(o.Label, i.Outgoing.Label); err != nil {
		return nil, err
	}
	before := i.Outgoing
	if i.Outgoing = next; before.Label != next.Label {
		changed, before.Label = append(changed, describeLabel(next.Label)), next.Label
	}
	if next.Same(before) {
		return changed, nil
	}
	what := slices.Clone(next.Kinds)
	if n := len(next.Words); n > 0 {
		what = append(what, count(n, "word"))
	}
	if next.AfterReading != store.ReadingOff {
		what = append(what, "mail that agents read")
	}
	if len(what) == 0 {
		what = []string{"links only"}
	}
	said := "checks what agents write for: " + strings.Join(what, ", ")
	if len(next.Links) > 0 {
		said += "; links that may go out: " + strings.Join(next.Links, ", ")
	}
	if next.AnswersCarry {
		said += "; answers may have new links and files"
	}
	return append(changed, said), nil
}

// patterns answers the words a person lists in a field as they are stored.
func patterns(field string, list []string) ([]string, error) {
	out := []string{}
	for _, p := range list {
		if strings.TrimSpace(p) == "" {
			continue
		}
		p, err := redact.Pattern(p)
		if err != nil {
			return nil, invalid("%s: %q: %s", field, p, err.Error())
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > redact.MaxPatterns {
		return nil, invalid("%s has at most %d patterns", field, redact.MaxPatterns)
	}
	return out, nil
}
