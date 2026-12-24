package inbox

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

const (
	maxLimit   = 100000
	maxDomains = 100
)

// control applies to a new message what a person set beside the send
// policy of its inbox: the limits of the agent or the API key that wrote
// it, which make it wait, and the practice mode of the inbox, in which it
// ends without leaving. Neither holds for a person. A message that starts to
// wait asks for a notice.
func (s *Service) control(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, m *store.Message) error {
	limited := a.Kind == APIKey || a.Kind == Agent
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
			m.Status, m.WaitingReason, m.Limit = store.WaitingApproval, sentences(m.WaitingReason, reason), limit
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
	if r.Redactions == nil {
		return changed, nil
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
	for _, p := range r.Redactions.Patterns {
		if strings.TrimSpace(p) == "" {
			continue
		}
		p, err := redact.Pattern(p)
		if err != nil {
			return nil, invalid("redactions: %q: %s", p, err.Error())
		}
		if !slices.Contains(next.Patterns, p) {
			next.Patterns = append(next.Patterns, p)
		}
	}
	if len(next.Patterns) > redact.MaxPatterns {
		return nil, invalid("redactions has at most %d patterns", redact.MaxPatterns)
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
