package inbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	maxRecipients  = 50
	maxTextBytes   = 500 << 10
	maxHTMLBytes   = 1 << 20
	maxAttachments = 10 << 20

	day = 24 * time.Hour
)

// Draft is a message to send. Markdown stands in the place of Text and HTML,
// which are written from it. ReplyTo is the id of the message it answers,
// and ReplyAll also copies that message's other recipients.
type Draft struct {
	Inbox       string
	To, Cc, Bcc []string
	Subject     string
	Text        string
	HTML        string
	Markdown    string `json:",omitempty"`
	ReplyTo     string
	ReplyAll    bool `json:",omitempty"`
	Attachments []mail.File
	Key         string `json:"-"`
}

// readied is a draft with everything a message needs, and what the
// instance found out about it.
type readied struct {
	Draft
	to, cc, bcc []store.Address
	replied     *store.Message
	inbox       store.Inbox
	examined
}

// ready completes a draft from the message it answers, checks its fields
// and examines it.
func (s *Service) ready(ctx context.Context, a Actor, inbox store.Inbox, d Draft) (v readied, err error) {
	switch {
	case d.Markdown == "":
		d.Text, d.HTML = mail.Shown(d.Text), mail.Shown(d.HTML)
	case d.Text != "" || d.HTML != "":
		return v, invalid("markdown: write the message here, or in text and html")
	case !utf8.ValidString(d.Markdown):
		return v, invalid("markdown is UTF-8")
	default:
		text, page := mail.Formatted(mail.Shown(d.Markdown))
		d.Text, d.HTML = mail.Shown(text), mail.Shown(page)
	}
	var seen store.Message
	titled := true
	if d.ReplyTo != "" {
		r, err := s.get(ctx, s.DB.Read(), a, d.ReplyTo)
		if err != nil {
			return v, err
		}
		if r.InboxID != inbox.ID {
			return v, invalid("in_reply_to names a message of another inbox")
		}
		if r.Test && len(d.To) == 0 {
			return v, refuse(http.StatusUnprocessableEntity, "unknown_recipient", "this is the test message of the instance, and nobody reads an answer to it; write to another address to try sending")
		}
		if v.replied, titled = &r, d.Subject != ""; a.masked() {
			seen, _ = withhold(r, "")
		} else {
			seen = r
		}
		complete(&d, inbox, seen)
	} else if d.ReplyAll {
		return v, invalid("reply_all: name the message to answer with in_reply_to")
	}
	if v.to, v.cc, v.bcc, err = s.check(ctx, &d); err != nil {
		v.Draft = d
		return v, err
	}
	if !titled && a.masked() {
		d.Subject = replyTitle(seen, slices.Concat(v.to, v.cc, v.bcc))
	}
	if v.inbox, err = foundInbox(store.GetInbox(ctx, s.DB.Read(), inbox.ID)); err != nil {
		return v, err
	}
	v.Draft = d
	v.examined, err = s.examine(ctx, a, v.inbox, d, v.to, v.cc, v.bcc, v.replied)
	return v, err
}

// Precheck answers what a person should look at in a message before they
// send it: what cannot be taken back, and makes a message of an agent wait
// under every rule. It stores nothing but a refusal while sending is off,
// which the activity gets as from Send, since the person stops there.
func (s *Service) Precheck(ctx context.Context, a Actor, d Draft) ([]store.Finding, error) {
	if err := a.RequirePerson(); err != nil {
		return nil, err
	}
	if err := a.Require(store.AccessSend); err != nil {
		return nil, err
	}
	inbox, err := s.Inbox(ctx, a, d.Inbox)
	if err != nil {
		return nil, err
	}
	v, err := s.ready(ctx, a, inbox, d)
	if errors.Is(err, errNoRelay) {
		err = errors.Join(err, s.refusedOff(ctx, a, inbox, v))
	}
	list := []store.Finding{}
	for _, f := range v.counted(v.inbox) {
		if f.grave {
			list = append(list, store.Finding{Check: f.check, Detail: f.says})
		}
	}
	return list, err
}

func (s *Service) refusedOff(ctx context.Context, a Actor, inbox store.Inbox, v readied) error {
	return s.write(ctx, a, func(q store.Q) error {
		return s.log(ctx, q, a, "message.refused", "", "to "+strings.Join(slices.Concat(v.To, v.Cc, v.Bcc), ", ")+" from "+inbox.Address+", sending is off")
	})
}

// Send writes a message from an inbox. The rules of the inbox decide
// whether it goes out or waits for a person. One that a person writes goes
// out, unless the inbox asks for two people: then it waits like any other,
// with the approval of who wrote it. Its bytes are written once: as they
// leave without a person, or as they do after one approved them. A request
// with a Key already used by the actor answers the message of the first one.
func (s *Service) Send(ctx context.Context, a Actor, d Draft) (store.Message, error) {
	m, _, err := s.SendOnce(ctx, a, d)
	return m, err
}

// SendOnce is Send, and also reports whether the Key of the draft was used
// before, so that the answer is the message of that request and nothing
// was written now.
func (s *Service) SendOnce(ctx context.Context, a Actor, d Draft) (m store.Message, repeated bool, err error) {
	if err := a.Require(store.AccessSend); err != nil {
		return m, false, err
	}
	inbox, err := s.Inbox(ctx, a, d.Inbox)
	if err != nil {
		return m, false, err
	}
	body, err := json.Marshal(d)
	if err != nil {
		return m, false, err
	}
	hash := sha256.Sum256(body)
	if first, err := s.repeated(ctx, s.DB.Read(), a, d.Key, hash[:]); err != nil || first != "" {
		m, err = s.again(ctx, a, first, err)
		return m, err == nil, err
	}
	ready, err := s.ready(ctx, a, inbox, d)
	if errors.Is(err, errNoRelay) {
		return m, false, errors.Join(err, s.refusedOff(ctx, a, inbox, ready))
	}
	if err != nil {
		return m, false, err
	}
	d, to, cc, bcc, replied, exam := ready.Draft, ready.to, ready.cc, ready.bcc, ready.replied, ready.examined
	now := s.Now()
	m = store.Message{
		ID: id.New("msg"), InboxID: inbox.ID, Inbox: inbox.Address, ThreadID: id.New("thr"), Direction: store.Outbound, Status: store.Queued,
		From: inbox.Address, Subject: mail.Line(d.Subject), Preview: preview(d.Text, 160), CreatedAt: now, Next: now,
		Detail: store.Detail{FromName: inbox.Name, To: to, Cc: cc, CreatedBy: a.Name, Writer: a.ID, WriterKind: a.Kind},
	}
	m.HeaderID = m.ID + "@" + inbox.Domain
	for _, b := range bcc {
		m.Bcc = append(m.Bcc, b.Address)
	}
	for i, f := range d.Attachments {
		m.Attachments = append(m.Attachments, store.Attachment{Index: i, Filename: f.Filename, ContentType: f.ContentType, Size: len(f.Content)})
	}
	if replied != nil {
		m.ThreadID, m.InReplyTo = replied.ThreadID, replied.HeaderID
		if m.InReplyTo != "" {
			m.References = append(slices.Clone(replied.References), replied.HeaderID)
		}
	}
	expected := m
	if reason, _ := exam.reasons(a, ready.inbox, replied, m); reason != "" {
		expected.Status = store.WaitingApproval
	}
	said, err := marksOf(ctx, s.DB.Read(), a, ready.inbox, expected, replied)
	if err != nil {
		return m, false, err
	}
	if exam.review.SHA256, err = s.freeze(&m, d, ready.inbox, said); err != nil {
		return m, false, err
	}
	first := ""
	err = s.write(ctx, a, func(q store.Q) error {
		var err error
		if first, err = s.repeated(ctx, q, a, d.Key, hash[:]); err != nil || first != "" {
			return err
		}
		if inbox, err = foundInbox(store.GetInbox(ctx, q, inbox.ID)); err != nil {
			return err
		}
		sent, oldest, err := store.CountSends(ctx, q, inbox.Address, now.Add(-day))
		if err != nil {
			return err
		}
		if sent >= inbox.DailyLimit {
			full := &Error{Status: http.StatusTooManyRequests, Code: "daily_limit", After: day}
			full.Detail = fmt.Sprintf("%s sent %d messages in 24 hours and its limit is %d; a person can raise it in the console", inbox.Address, sent, inbox.DailyLimit)
			if sent == inbox.DailyLimit && sent > 0 {
				full.After = oldest.Add(day).Sub(now)
			}
			return full
		}
		if err := store.CountSend(ctx, q, m); err != nil {
			return err
		}
		m.Revision = inbox.Revision
		if !decides(a, inbox) {
			m.Review, m.FoundIn = &exam.review, exam.from
			m.Review.Sensitive = exam.sensitive(inbox)
		}
		if says := s.undeclared(ctx, q, a, inbox, m.Recipients()); says != "" {
			exam.found = slices.Insert(exam.found, 0, finding{check: CheckDMARC, says: says})
		}
		var list []store.Finding
		if m.WaitingReason, list = exam.reasons(a, inbox, replied, m); m.WaitingReason != "" {
			m.Status = store.WaitingApproval
			if a.Kind == Person {
				m.Approvals = []store.Approval{{ID: a.ID, By: a.Name, At: now, Digest: digest(m)}}
			}
		}
		if err := s.control(ctx, q, a, inbox, &m, d.Text, list); err != nil {
			return err
		}
		if m.WaitingReason != "" && m.Subject == "" && replied == nil {
			if m.WaitingReason = sentences(m.WaitingReason, noSubject); m.Review != nil {
				m.Review.Findings = append(m.Review.Findings, store.Finding{Check: CheckSubject, Detail: noSubject})
			}
		}
		if final, err := marksOf(ctx, q, a, inbox, m, replied); err != nil {
			return err
		} else if final != said {
			if exam.review.SHA256, err = s.freeze(&m, d, inbox, final); err != nil {
				return err
			}
		}
		if err := quote(ctx, q, &m); err != nil {
			return err
		}
		if err := store.InsertMessage(ctx, q, m); err != nil {
			return err
		}
		if err := s.wrote(ctx, q, a, inbox, m, replied); err != nil {
			return err
		}
		if err := s.rehearsed(ctx, q, inbox, m); err != nil {
			return err
		}
		if d.Key != "" {
			if err := store.SaveIdempotent(ctx, q, a.ID, d.Key, hash[:], m.ID, now); err != nil {
				return err
			}
		}
		if err := s.log(ctx, q, a, "message.written", m.ID, "to "+strings.Join(m.Recipients(), ", ")+" from "+inbox.Address); err != nil {
			return err
		}
		if m.Status == store.WaitingApproval {
			return s.emit(ctx, q, EventWaiting, m)
		}
		return nil
	})
	if err != nil || first != "" {
		m, err = s.again(ctx, a, first, errors.Join(err, s.Blobs.Remove(m.ID)))
		return m, err == nil, err
	}
	wake(s.Outbox)
	wake(s.Hooks)
	m, err = s.Get(ctx, a, m.ID)
	return m, false, err
}

// repeated answers the id of the message that an earlier request with a
// key wrote, or "".
func (s *Service) repeated(ctx context.Context, q store.Q, a Actor, key string, hash []byte) (string, error) {
	if key == "" {
		return "", nil
	}
	if len(key) > 255 {
		return "", invalid("Idempotency-Key has more than 255 characters")
	}
	ref, before, err := store.Idempotent(ctx, q, a.ID, key)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !bytes.Equal(before, hash) {
		return "", refuse(http.StatusUnprocessableEntity, "idempotency_key_reused", "this Idempotency-Key was used for a different message")
	}
	if _, err = store.GetMessage(ctx, q, ref); errors.Is(err, store.ErrNotFound) {
		return "", refuse(http.StatusConflict, "message_deleted", "a request with this Idempotency-Key wrote %s, which was deleted since; this one sent nothing", ref)
	}
	return ref, err
}

// again answers the message of an earlier request as the actor reads it.
func (s *Service) again(ctx context.Context, a Actor, ref string, err error) (store.Message, error) {
	if err != nil {
		return store.Message{}, err
	}
	return s.Get(ctx, a, ref)
}

func (s *Service) check(ctx context.Context, d *Draft) (to, cc, bcc []store.Address, err error) {
	seen := map[string]bool{}
	parse := func(field string, in []string) []store.Address {
		out := []store.Address{}
		for _, raw := range in {
			p, perr := netmail.ParseAddress(raw)
			if perr != nil || !deliverable(p.Address) {
				err = errors.Join(err, invalid("%s: %q is not an email address", field, raw))
				continue
			}
			address := strings.ToLower(p.Address)
			if seen[address] {
				continue
			}
			seen[address] = true
			out = append(out, store.Address{Name: mail.Line(p.Name), Address: address})
		}
		return out
	}
	to, cc, bcc = parse("to", d.To), parse("cc", d.Cc), parse("bcc", d.Bcc)
	total := 0
	for _, f := range d.Attachments {
		total += len(f.Content)
		if f.Filename == "" {
			err = errors.Join(err, invalid("attachments: every file needs a filename"))
		}
	}
	switch {
	case err != nil:
		return nil, nil, nil, invalid("%s", strings.ReplaceAll(err.Error(), "\n", "; "))
	case len(to) == 0:
		return nil, nil, nil, invalid("to: name at least one address, or answer a message with in_reply_to")
	case len(seen) > maxRecipients:
		return nil, nil, nil, invalid("a message has at most %d recipients", maxRecipients)
	case len(d.Text) > maxTextBytes || len(d.HTML) > maxHTMLBytes:
		return nil, nil, nil, invalid("text has at most 500 KB and html 1 MB")
	case total > maxAttachments:
		return nil, nil, nil, invalid("attachments have at most 10 MB together")
	case !utf8.ValidString(d.Text) || !utf8.ValidString(d.HTML):
		return nil, nil, nil, invalid("text and html are UTF-8")
	case utf8.RuneCountInString(d.Subject) > 500:
		return nil, nil, nil, invalid("subject has at most 500 characters")
	}
	if err := s.reachable(ctx, slices.Collect(maps.Keys(seen))); err != nil {
		return nil, nil, nil, err
	}
	if strings.TrimSpace(d.Text) == "" {
		if d.Text = mail.TextOf(d.HTML); d.Text == "" {
			return nil, nil, nil, invalid("text: write the message")
		}
	}
	return to, cc, bcc, nil
}

// Local splits addresses into those that are inboxes of the instance and
// the rest.
func (s *Service) Local(ctx context.Context, addresses []string) (local, remote []string, err error) {
	asked := make([]string, len(addresses))
	for i, a := range addresses {
		asked[i] = inboxAddress(a)
	}
	known, err := store.FindInboxes(ctx, s.DB.Read(), asked)
	for i, a := range addresses {
		if _, ok := known[asked[i]]; ok {
			local = append(local, a)
		} else {
			remote = append(remote, a)
		}
	}
	return local, remote, err
}

func (s *Service) reachable(ctx context.Context, addresses []string) error {
	_, remote, err := s.Local(ctx, addresses)
	if err != nil || len(remote) == 0 {
		return err
	}
	own, err := store.DomainNames(ctx, s.DB.Read())
	if err != nil {
		return err
	}
	slices.Sort(remote)
	for _, r := range remote {
		if _, domain, _ := strings.Cut(r, "@"); slices.Contains(own, domain) {
			return refuse(http.StatusUnprocessableEntity, "unknown_recipient", "%s is not an inbox of this instance, which receives the mail of that domain", r)
		}
	}
	if s.Relay() == nil {
		return errNoRelay
	}
	return s.suppressed(ctx, remote)
}

// recipientLocal leaves out what a relay could read as another
// destination: quotes, brackets and the old routes with % and !.
var recipientLocal = regexp.MustCompile(`^[a-z0-9#$&'*+/=?^_{}~-]+(?:\.[a-z0-9#$&'*+/=?^_{}~-]+)*$`)

func deliverable(address string) bool {
	local, domain, _ := strings.Cut(strings.ToLower(address), "@")
	return len(address) <= 254 && len(local) <= 64 && recipientLocal.MatchString(local) && (domain == config.Local || config.ValidDomain(domain))
}

// trustedEntry answers an entry of the trusted list as it is stored: an
// address, a domain, or *.domain for the subdomains of one, in lower case
// and with an internationalized domain in its ASCII form.
func trustedEntry(s string) (entry string, ok bool) {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@")
	if at := strings.LastIndexByte(s, '@'); at >= 0 {
		s = s[:at+1] + store.ASCIIDomain(s[at+1:])
		return s, deliverable(s)
	}
	name, subdomains := strings.CutPrefix(s, "*.")
	name = store.ASCIIDomain(name)
	if subdomains {
		return "*." + name, config.ValidDomain(name)
	}
	return name, config.ValidDomain(name)
}

// waits answers why the rule of the inbox makes a message wait for a
// person before it goes out, or "". Under the rule that a person approves
// everything, it also says which recipient the other rules would stop.
func waits(a Actor, inbox store.Inbox, replied *store.Message, recipients []string) string {
	if decides(a, inbox) {
		return ""
	}
	if inbox.SendPolicy == store.SendApproval {
		who := "a person approves"
		if inbox.Approvals > 1 {
			who = "two people approve"
		}
		return sentences("This inbox sends only after "+who, stranger(inbox, replied, recipients))
	}
	if replied != nil && replied.Automatic && !replied.Local {
		return "This answers a message that a program sent, so a person decides"
	}
	if inbox.SendPolicy == store.SendAnyone {
		return ""
	}
	return stranger(inbox, replied, recipients)
}

// Approve lets a waiting message go out, once as many people did as its
// inbox asks for. Its history keeps note, which nobody else reads. Seen is
// the digest of the message as the person looked at it, or ""; one that is
// not the digest it has now approves nothing. What cannot be taken back
// asks the person to have proved lately who they are.
func (s *Service) Approve(ctx context.Context, a Actor, ref, note, seen string) (store.Message, error) {
	return s.decide(ctx, a, ref, "message.approved", store.KindApproved, note, func(q store.Q, m *store.Message, _ string) (string, error) {
		now := digest(*m)
		if seen != "" && seen != now {
			return "", refuse(http.StatusConflict, "changed", "the rules of %s changed since you opened this message; look at it again before you approve it", m.Inbox)
		}
		if m.Review != nil && m.Review.Sensitive {
			if err := s.proved(ctx, q, a); err != nil {
				return "", err
			}
		}
		if err := s.standing(ctx, q, m); err != nil {
			return "", err
		}
		before := slices.ContainsFunc(m.Approvals, func(g store.Approval) bool { return g.ID == a.ID })
		if !before {
			m.Approvals = append(m.Approvals, store.Approval{ID: a.ID, By: a.Name, At: s.Now(), Digest: now})
		}
		if len(m.Approvals) >= m.Needed {
			m.Status, m.Next = store.Queued, s.Now()
		} else if before {
			return "", refuse(http.StatusConflict, "already_approved", "you approved this message, and it waits for another person")
		}
		return "", nil
	})
}

// standing leaves in messages that wait the approvals that count: those of
// people who could approve in the inbox now, under the rules it has now.
func (s *Service) standing(ctx context.Context, q store.Q, list ...*store.Message) error {
	var people []store.Account
	var required bool
	for _, m := range list {
		if m.Status != store.WaitingApproval || len(m.Approvals) == 0 {
			continue
		}
		if people == nil {
			var err error
			if people, err = store.ListAccounts(ctx, q, s.site()); err != nil {
				return err
			}
			if required, err = passkeysRequired(ctx, q); err != nil {
				return err
			}
		}
		now := digest(*m)
		m.Approvals = slices.DeleteFunc(m.Approvals, func(g store.Approval) bool {
			return g.Digest != "" && g.Digest != now || !slices.ContainsFunc(people, func(p store.Account) bool {
				return p.ID == g.ID && approves(p, m.InboxID) && (p.Passkeys > 0 || !required)
			})
		})
	}
	return nil
}

// Reject refuses a waiting message, also one that somebody approved. The
// agent that wrote it reads note.
func (s *Service) Reject(ctx context.Context, a Actor, ref, note string) (store.Message, error) {
	return s.decide(ctx, a, ref, "message.rejected", store.KindRejected, note, func(_ store.Q, m *store.Message, note string) (string, error) {
		m.Status, m.Note = store.Rejected, note
		return EventRejected, nil
	})
}

// wrote adds to the history of a new message who wrote it, and why it
// waits for a person when it does.
func (s *Service) wrote(ctx context.Context, q store.Q, a Actor, inbox store.Inbox, m store.Message, replied *store.Message) error {
	e := store.Evidence{Status: m.Status, To: m.Recipients()}
	if replied != nil {
		e.Answers, e.AnswersAutomatic = replied.ID, replied.Automatic
	}
	if err := s.happened(ctx, q, m, store.KindWritten, a, e); err != nil || m.Status != store.WaitingApproval {
		return err
	}
	e.Reason, e.SendPolicy, e.Limit = m.WaitingReason, inbox.SendPolicy, m.Limit
	if m.Review != nil {
		e.Checks = m.Review.Checks()
	}
	if inbox.Approvals > 1 {
		e.Approvals, e.ApprovalsNeeded = len(m.Approvals), inbox.Approvals
	}
	return s.happened(ctx, q, m, store.KindWaiting, itself, e)
}

// decided says who decided about a message before the person who comes
// second, or what the message is when nobody did.
func decided(m store.Message, otherwise string) string {
	switch {
	case m.DecidedBy == "":
		return otherwise
	case m.Status == store.Rejected:
		return m.DecidedBy + " already rejected this message"
	case m.Direction == store.Inbound:
		return m.DecidedBy + " already released this message"
	}
	return m.DecidedBy + " already approved this message"
}

func (s *Service) decide(ctx context.Context, a Actor, ref, action, kind, note string, change func(store.Q, *store.Message, string) (event string, err error)) (store.Message, error) {
	var m store.Message
	if err := a.RequireRole(store.RoleApprover); err != nil {
		return m, err
	}
	err := s.write(ctx, a, func(q store.Q) error {
		var err error
		if m, err = a.message(ctx, q, ref); err != nil {
			return err
		}
		if m.Status != store.WaitingApproval {
			return refuse(http.StatusConflict, "not_waiting", "%s", decided(m, "this message is "+strings.ReplaceAll(m.Status, "_", " ")+", not waiting for approval"))
		}
		if note, err = noted(note); err != nil {
			return err
		}
		event, err := change(q, &m, note)
		if err != nil {
			return err
		}
		if m.Status != store.WaitingApproval {
			m.DecidedBy, m.DecidedAt = a.Name, s.Now()
		}
		if err := store.SaveMessage(ctx, q, m); err != nil {
			return err
		}
		e, about := store.Evidence{Status: m.Status, Note: note}, "to "+strings.Join(m.Recipients(), ", ")+" from "+m.Inbox
		if kind == store.KindApproved {
			e.Digest = digest(m)
			about += ", digest " + e.Digest[:16]
			if m.Needed > 1 {
				e.Approvals, e.ApprovalsNeeded = len(m.Approvals), m.Needed
				about += fmt.Sprintf(", %d of %d approvals", e.Approvals, e.ApprovalsNeeded)
			}
		}
		if err := s.happened(ctx, q, m, kind, a, e); err != nil {
			return err
		}
		if m.Status == store.Rejected {
			if err := store.UncountSend(ctx, q, m.ID); err != nil {
				return err
			}
		}
		if err := s.log(ctx, q, a, action, m.ID, about); err != nil {
			return err
		}
		if event == "" {
			return nil
		}
		return s.emit(ctx, q, event, m)
	})
	if err != nil {
		return m, err
	}
	s.announce(m.ID)
	wake(s.Outbox)
	wake(s.Hooks)
	return s.Get(ctx, a, m.ID)
}
