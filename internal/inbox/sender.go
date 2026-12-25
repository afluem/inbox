package inbox

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

// Names of what the instance finds in a received message.
const (
	CheckHiddenText       = "hidden_text"
	CheckHiddenPossible   = "hidden_text_possible"
	CheckMisleadingLink   = "misleading_link"
	CheckLookalike        = "lookalike"
	CheckFalseNotice      = "false_notice"
	CheckFalseThread      = "false_thread"
	CheckNameWithAddress  = "name_with_address"
	CheckNameOfAnother    = "name_of_another"
	CheckAnswersElsewhere = "answers_elsewhere"
)

var accountDoes = map[string]string{
	mail.AccountPassword: "can reset the password of an account",
	mail.AccountAddress:  "can change the address or the telephone of an account",
	mail.AccountFactor:   "can turn off the second factor of an account",
	mail.AccountRecovery: "can recover an account",
	mail.AccountDevice:   "can let a device into an account",
	mail.AccountOwner:    "can close an account or give it to somebody else",
	mail.AccountPayout:   "can pay out money or raise what may be spent",
}

// relation answers what the sender of a message is to an inbox.
func relation(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message, returned bool) (string, error) {
	switch {
	case returned:
		return store.SenderNotice, nil
	case m.Authentication.Result != "pass":
		return store.SenderUnverified, nil
	case m.Trusted:
		return store.SenderTrusted, nil
	}
	if wrote, err := store.WroteTo(ctx, q, m.ThreadID, m.From); err != nil || wrote {
		return store.SenderAnswer, err
	}
	if wrote, err := store.SentTo(ctx, q, inbox, m.From); err != nil || wrote {
		return store.SenderWrittenTo, err
	}
	if met, err := store.Met(ctx, q, inbox.ID, m.From); err != nil || met {
		return store.SenderKnown, err
	}
	return store.SenderFirst, nil
}

// judge notes what the sender of a message is to an inbox, and what the
// message claims that the instance knows to be otherwise.
func (s *Service) judge(ctx context.Context, q store.Q, inbox store.Inbox, m *store.Message, from arrived, parent store.Message, returned bool) (err error) {
	if m.Relation, err = relation(ctx, q, inbox, *m, returned); err != nil {
		return err
	}
	if returned {
		return nil
	}
	familiar := slices.Contains([]string{store.SenderTrusted, store.SenderAnswer, store.SenderWrittenTo}, m.Relation)
	if !familiar && m.Relation != store.SenderKnown && m.LookalikeOf == "" && !inbox.Trusts(m.From) {
		if err := resembling(ctx, q, inbox, m); err != nil {
			return err
		}
	}
	doubt := func(check, detail string) {
		m.Doubts = append(m.Doubts, store.Finding{Check: check, Detail: detail})
	}
	if from.Notice {
		doubt(CheckFalseNotice, "it reads like a notice of a mail system, and is about no message that this inbox sent")
	}
	if m.Relation != store.SenderTrusted && parent.ID == "" {
		_, marked := mail.Answered(m.Subject)
		switch {
		case mail.Quotes(m.Text, inbox.Address):
			doubt(CheckFalseThread, "it quotes a message of this inbox that is not here")
		case marked && m.InReplyTo == "" && len(m.References) == 0:
			doubt(CheckFalseThread, "its subject says that it is an answer, and it names no message that it answers")
		}
	}
	if named := mail.AddressIn(m.FromName); named != "" && !strings.EqualFold(named, m.From) {
		doubt(CheckNameWithAddress, "the name of its sender shows another address than the one it came from")
	}
	other, err := namesake(ctx, q, inbox, *m)
	if err != nil {
		return err
	}
	if other != "" {
		doubt(CheckNameOfAnother, "its sender has the name of "+other+", whom this inbox knows, and another address")
	}
	if m.ReplyTo != "" && (familiar || parent.ID != "") && organization(m.ReplyTo) != organization(m.From) {
		doubt(CheckAnswersElsewhere, "it asks for answers at "+domainOf(m.ReplyTo)+", which is not of its sender")
	}
	return nil
}

func domainOf(address string) string {
	return store.ASCIIDomain(address[strings.LastIndexByte(address, '@')+1:])
}

// organization answers the domain that somebody registered above the one
// of an address or a site.
func organization(address string) string {
	domain := domainOf(address)
	if org, err := publicsuffix.EffectiveTLDPlusOne(domain); err == nil {
		return org
	}
	return domain
}

func open(domain string) bool {
	return slices.Contains(shared, domain) || strings.HasPrefix(domain, "yahoo.")
}

// resembling notes when the domain of a sender that an inbox does not know
// could be taken for one of the instance, or for one the inbox writes to.
// An organization has its name under many endings, so for the second kind
// the same name alone is no sign.
func resembling(ctx context.Context, q store.Q, inbox store.Inbox, m *store.Message) error {
	domain := domainOf(m.From)
	org := organization(m.From)
	if open(org) {
		return nil
	}
	own, err := store.DomainNames(ctx, q)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(own, func(d string) bool { return organization(d) == org }) {
		return nil
	}
	for _, d := range own {
		if confusable(domain, organization(d)) {
			m.LookalikeOf, m.LikeWhat = d, store.LikeInstance
			return nil
		}
	}
	written, err := store.DomainsWrittenTo(ctx, q, inbox)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(written, func(d string) bool { return organization(d) == org }) {
		return nil
	}
	for _, d := range written {
		if d = organization(d); !open(d) && plainName(domain) != plainName(d) && confusable(domain, d) {
			m.LookalikeOf, m.LikeWhat = d, store.LikeWrittenTo
			return nil
		}
	}
	return nil
}

func plainName(domain string) string {
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return strings.TrimSuffix(domain, "."+suffix)
}

// likeness answers what the domain of a sender looks like, and whose that
// is.
func likeness(m store.Message) string {
	switch m.LikeWhat {
	case store.LikeInstance:
		return m.LookalikeOf + ", a domain of this instance"
	case store.LikeWrittenTo:
		return m.LookalikeOf + ", a domain this inbox writes to"
	}
	return m.LookalikeOf + ", a trusted domain"
}

// nameKeys answers the forms in which the name of a person is compared,
// with letters that look alike as one: as it is written, and with the last
// name first or the first one last. A name of one word says too little.
func nameKeys(name string) []string {
	words := strings.FieldsFunc(skeleton(name), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsMark(c) && c != '\'' && c != '-' })
	if len(words) < 2 {
		return nil
	}
	n := len(words)
	keys := []string{strings.Join(words, " ")}
	for _, turned := range []string{strings.Join(append([]string{words[n-1]}, words[:n-1]...), " "), strings.Join(append(slices.Clone(words[1:]), words[0]), " ")} {
		if !slices.Contains(keys, turned) {
			keys = append(keys, turned)
		}
	}
	return keys
}

// namesake answers the address of somebody else whom an inbox trusts or
// wrote to and who has the name of the sender of a message, or "".
func namesake(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) (string, error) {
	keys := nameKeys(m.FromName)
	if keys == nil {
		return "", nil
	}
	others, err := store.Namesakes(ctx, q, inbox.ID, keys)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(others, func(o string) bool { return strings.EqualFold(o, m.From) }) && m.Relation != store.SenderUnverified {
		return "", nil
	}
	for _, o := range others {
		if strings.EqualFold(o, m.From) || organization(o) == organization(m.From) && !open(organization(o)) && m.Relation != store.SenderUnverified {
			continue
		}
		if inbox.Trusts(o) {
			return o, nil
		}
		if wrote, err := store.SentTo(ctx, q, inbox, o); err != nil || wrote {
			return o, err
		}
	}
	return "", nil
}

// meet remembers the sender of a message that agents may read, when they
// were verified.
func meet(ctx context.Context, q store.Q, m store.Message) error {
	if m.Direction != store.Inbound || m.Status != store.Received || m.Authentication.Result != "pass" || m.Test {
		return nil
	}
	name := ""
	if keys := nameKeys(m.FromName); keys != nil {
		name = keys[0]
	}
	return store.Meet(ctx, q, m.InboxID, m.From, name)
}

// pretends answers what in a received message says that its sender wants to
// be taken for somebody else, or "".
func pretends(m store.Message) string {
	for _, f := range warnings(m) {
		if slices.Contains([]string{CheckLookalike, CheckFalseNotice, CheckNameWithAddress, CheckNameOfAnother, CheckAnswersElsewhere}, f.Check) {
			return f.Detail
		}
	}
	return ""
}

// warnings answers what the instance found in a received message that a
// person or an agent should know before they believe it, in words that
// hold nothing of the message but domains.
func warnings(m store.Message) []store.Finding {
	var found []store.Finding
	add := func(on bool, check, detail string) {
		if on {
			found = append(found, store.Finding{Check: check, Detail: detail})
		}
	}
	if m.Direction != store.Inbound {
		return nil
	}
	add(m.MisleadingLink, CheckMisleadingLink, "a link shows the address of one site and goes to another")
	add(m.LookalikeOf != "", CheckLookalike, "the domain of its sender, "+m.From[strings.LastIndexByte(m.From, '@')+1:]+", looks like "+likeness(m))
	add(m.HiddenText, CheckHiddenText, "it had text that a person would not see")
	add(m.HiddenPossible, CheckHiddenPossible, "a style sheet may hide some of its text")
	return append(found, m.Doubts...)
}
