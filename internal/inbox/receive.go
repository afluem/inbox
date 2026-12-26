package inbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/afluem/bounce"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/store"
)

// Envelope is how a message arrived. Local marks one that an inbox of the
// instance sent, whose sender needs no check, Test one that the instance
// itself wrote, which every inbox takes, and Handed one that another
// program received and handed in.
type Envelope struct {
	mailauth.Envelope
	To     []string
	Local  bool
	Test   bool
	Handed bool
}

// Resolve answers the inbox that takes mail for an address: agent+x@d is
// agent@d.
func (s *Service) Resolve(ctx context.Context, address string) (store.Inbox, error) {
	i, err := store.GetInbox(ctx, s.DB.Read(), inboxAddress(address))
	return found(i, err, "inbox")
}

func inboxAddress(address string) string {
	local, domain, _ := strings.Cut(strings.ToLower(strings.TrimSpace(address)), "@")
	local, _, _ = strings.Cut(local, "+")
	return local + "@" + domain
}

// Takes answers the inbox that takes mail for an address when the actor
// may use it.
func (s *Service) Takes(ctx context.Context, a Actor, address string) (store.Inbox, error) {
	i, err := s.Resolve(ctx, address)
	if err == nil && !a.sees(i.ID) {
		return store.Inbox{}, missing("inbox")
	}
	return i, err
}

// Receive puts a message in the inbox of every recipient and answers the
// ids of the new messages. The same bytes sent again to an inbox are
// received once.
func (s *Service) Receive(ctx context.Context, env Envelope, raw io.ReadSeeker) ([]string, error) {
	a, err := s.read(ctx, raw)
	if err != nil {
		return nil, err
	}
	auth := store.Authentication{Result: "pass", SPF: "none", DKIM: "none", Exact: true}
	_, auth.Domain, _ = strings.Cut(a.From.Address, "@")
	if !env.Local && !env.Test {
		auth = s.Mail.Check(ctx, env.Envelope, a.From.Address, raw)
	}
	outside, err := s.inquire(ctx, env, raw)
	if err != nil {
		return nil, err
	}
	if !env.Local && auth.Result == "pass" && auth.Exact {
		a.Links, a.MisleadingLink = owned(a.Links, a.Named, a.From.Address)
	}
	auth.Declared = env.Handed
	var ids, done []string
	var list []bound
	for _, to := range env.To {
		if !env.Local && s.returned(ctx, to, auth) {
			continue
		}
		inbox, err := s.Resolve(ctx, to)
		if err != nil {
			return ids, err
		}
		if slices.Contains(done, inbox.ID) {
			continue
		}
		done = append(done, inbox.ID)
		list = append(list, bound{to, inbox, store.Message{
			ID: id.New("msg"), InboxID: inbox.ID, Inbox: inbox.Address, Direction: store.Inbound, From: a.From.Address, Subject: a.Subject, Preview: preview(a.Text, 160),
			Text: a.Text, HeaderID: a.MessageID, Digest: a.digest, CreatedAt: s.Now(),
			Detail: store.Detail{
				FromName: a.From.Name, To: a.To, Cc: a.Cc, ReplyTo: a.ReplyTo, References: a.References, InReplyTo: a.InReplyTo, Links: a.Links, Codes: a.Codes, Secrets: a.kept,
				Attachments: a.Attachments, Authentication: auth, Automatic: a.Automatic, Bulk: a.Bulk, Account: a.Account, HiddenText: a.HiddenText, HiddenPossible: a.HiddenPossible, MisleadingLink: a.MisleadingLink, Truncated: a.Truncated, Removed: a.Removed, HTML: a.HTML, Local: env.Local, Test: env.Test, Handed: env.Handed, Size: a.size,
			},
		}})
	}
	if err := outside.each(ctx, list); err != nil {
		return nil, err
	}
	for _, b := range list {
		if _, err := raw.Seek(0, io.SeekStart); err != nil {
			return ids, err
		}
		added, err := s.put(ctx, b.inbox, b.m, a, env.Test, markIn(b.to), raw)
		if err != nil {
			return ids, err
		}
		if added {
			ids = append(ids, b.m.ID)
			s.announce(b.inbox.ID)
		}
	}
	wake(s.Hooks)
	if env.Handed {
		return ids, s.noteHanded(ctx, env.To)
	}
	return ids, nil
}

// shared has the domains where anyone gets an address, so that who writes
// from one does not speak for its sites.
var shared = strings.Fields(`gmail.com googlemail.com outlook.com hotmail.com live.com msn.com yahoo.com ymail.com rocketmail.com aol.com
	icloud.com me.com mac.com proton.me protonmail.com pm.me tuta.com tutanota.com fastmail.com hey.com zoho.com zohomail.com gmx.com gmx.net gmx.de web.de mail.com
	t-online.de freenet.de posteo.de mailbox.org orange.fr wanadoo.fr free.fr laposte.net sfr.fr libero.it virgilio.it tiscali.it terra.com.br uol.com.br bol.com.br ig.com.br globo.com
	globomail.com mail.ru bk.ru list.ru inbox.ru yandex.ru yandex.com ya.ru rambler.ru wp.pl o2.pl onet.pl interia.pl seznam.cz centrum.cz qq.com foxmail.com 163.com 126.com sina.com
	sohu.com naver.com daum.net hanmail.net kakao.com rediffmail.com comcast.net verizon.net att.net btinternet.com sky.com telus.net shaw.ca bigpond.com optusnet.com.au`)

// owned takes the warning from the links that name the domain of a verified
// sender, or a host under it: who writes for a site chose where a link that
// names it goes, such as a service that counts clicks. At a domain where
// anyone gets an address the sender is not who writes for the site. Named
// has every site that a link of the message names, past those in links.
func owned(links []store.Link, named []string, from string) (list []store.Link, misleading bool) {
	_, domain, _ := strings.Cut(strings.ToLower(from), "@")
	mine := func(site string) bool {
		return !open(domain) && (site == domain || strings.HasSuffix(site, "."+domain))
	}
	list = slices.Clone(links)
	for i, l := range list {
		if mine(l.Names) {
			list[i].Names = ""
		}
	}
	return list, slices.ContainsFunc(named, func(site string) bool { return !mine(site) })
}

type arrived struct {
	mail.Message
	digest []byte
	size   int
	dsn    *bounce.DSN
	fault  *mail.Feedback
	kept   []string

	// about says that it is a report about a message of the inbox, and
	// proven that a mail server which had that message wrote it.
	about, proven bool
}

// read parses a message, a few at a time, since each may take as much
// memory as it is long. It leaves raw at its start.
func (s *Service) read(ctx context.Context, raw io.ReadSeeker) (a arrived, err error) {
	done, err := take(ctx, s.parsing)
	if err != nil {
		return a, err
	}
	defer done()
	if a.Message, err = mail.Parse(raw); err != nil {
		return a, err
	}
	if _, err = raw.Seek(0, io.SeekStart); err != nil {
		return a, err
	}
	a.kept = secrets(a.Message)
	a.dsn, _ = bounce.ParseDSN(raw)
	if _, err = raw.Seek(0, io.SeekStart); err != nil {
		return a, err
	}
	a.fault = mail.ParseFeedback(raw)
	if _, err = raw.Seek(0, io.SeekStart); err != nil {
		return a, err
	}
	hash := sha256.New()
	size, err := io.Copy(hash, raw)
	if err != nil {
		return a, err
	}
	a.digest, a.size = hash.Sum(nil), int(size)
	_, err = raw.Seek(0, io.SeekStart)
	return a, err
}

func (s *Service) put(ctx context.Context, inbox store.Inbox, m store.Message, from arrived, test bool, mark string, raw io.Reader) (bool, error) {
	if dup, err := store.HasDigest(ctx, s.DB.Read(), inbox.ID, m.Digest); err != nil || dup {
		return false, err
	}
	if err := s.Blobs.Put(m.ID, raw); err != nil {
		return false, err
	}
	added := false
	var returned *store.Message
	err := s.DB.Write(ctx, func(q store.Q) error {
		if dup, err := store.HasDigest(ctx, q, inbox.ID, m.Digest); err != nil || dup {
			return err
		}
		parent, err := answered(ctx, q, inbox, m)
		if err != nil {
			return err
		}
		if !m.Authentication.Enforce {
			if returned, err = s.bounced(ctx, q, inbox, from.dsn, mark, m.ID); err != nil {
				return err
			}
		}
		if from.about = returned != nil; from.about {
			if from.proven, err = s.reports(ctx, q, m, *returned, mark); err != nil {
				return err
			}
		}
		switch {
		case returned != nil:
			m.ThreadID = returned.ThreadID
		case parent.ID != "":
			m.ThreadID = parent.ThreadID
		default:
			m.ThreadID = id.New("thr")
		}
		if inbox, err = foundInbox(store.GetInbox(ctx, q, inbox.ID)); err != nil {
			return err
		}
		if m.Authentication.Result == "pass" && len(m.Codes)+len(m.Links) > 0 {
			if m.Expected, err = store.Expected(ctx, q, inbox.ID, organization(m.From), m.CreatedAt); err != nil {
				return err
			}
		}
		if m.Status, m.HeldReason, err = s.admit(ctx, q, inbox, &m, from, parent, test); err != nil {
			return err
		}
		narrow(&m)
		if err := s.complained(ctx, q, m, from.fault); err != nil {
			return err
		}
		if err := quote(ctx, q, &m); err != nil {
			return err
		}
		if err := store.InsertMessage(ctx, q, m); err != nil {
			return err
		}
		if err := store.KeepFiles(ctx, q, m, from.Files); err != nil {
			return err
		}
		if err := s.arrived(ctx, q, inbox, m); err != nil {
			return err
		}
		if err := s.kept(ctx, q, inbox, m); err != nil {
			return err
		}
		if err := meet(ctx, q, m); err != nil {
			return err
		}
		added = true
		event := EventReceived
		if m.Status == store.Held {
			event = EventHeld
		}
		return s.emit(ctx, q, event, m)
	})
	if err != nil || !added {
		return false, errors.Join(err, s.Blobs.Remove(m.ID))
	}
	s.Counts.Received.Add(m.Status)
	if returned != nil {
		s.announce(returned.ID)
	}
	return true, nil
}

// answered finds the message that m answers: by the ids it names, by those
// a relay gave, or for a verified sender, by the subject of what the inbox
// wrote to them. A message without a parent is the zero one.
func answered(ctx context.Context, q store.Q, inbox store.Inbox, m store.Message) (store.Message, error) {
	named := slices.DeleteFunc(append(slices.Clone(m.References), m.InReplyTo), func(id string) bool { return id == "" })
	if len(named) == 0 {
		return store.Message{}, nil
	}
	parent, err := store.ByHeaderIDs(ctx, q, inbox.ID, named)
	if errors.Is(err, store.ErrNotFound) {
		parent, err = store.ByRelayIDs(ctx, q, inbox.ID, named)
	}
	if subject := answerTo(m.Subject); errors.Is(err, store.ErrNotFound) && subject != "" && m.Authentication.Result == "pass" {
		parent, err = store.AskedAbout(ctx, q, inbox.ID, m.From, subject)
	}
	if errors.Is(err, store.ErrNotFound) {
		return store.Message{}, nil
	}
	return parent, err
}

// answerTo answers a subject without the prefixes of an answer, or "" for
// one that has none.
func answerTo(subject string) string {
	rest, marked := mail.Answered(subject)
	if !marked {
		return ""
	}
	return rest
}

// admit decides whether an agent may read a message at once: by its
// sender, by what it lets who opens it do with an account, and in an inbox
// that holds mail with a warning by what the instance found in it, whoever
// sent it.
func (s *Service) admit(ctx context.Context, q store.Q, inbox store.Inbox, m *store.Message, from arrived, parent store.Message, test bool) (status, reason string, err error) {
	if test {
		return store.Received, "", nil
	}
	if status, reason, err = s.admitSender(ctx, q, inbox, m, from.about); err != nil {
		return status, reason, err
	}
	if err := s.judge(ctx, q, inbox, m, from, parent); err != nil {
		return status, reason, err
	}
	hold := func(why string) { status, reason = store.Held, sentences(reason, why) }
	if inbox.Holds(m.From) {
		hold("This inbox always holds mail of " + m.From)
	}
	if m.Account != "" && inbox.Incoming.HoldAccount && !m.Local {
		hold("Whoever opens this message " + accountDoes[m.Account])
	}
	var details []string
	for _, f := range warnings(*m) {
		if f.Check != CheckVirus {
			details = append(details, f.Detail)
		}
	}
	if details != nil && inbox.HoldWarnings {
		hold("This inbox holds mail with a warning: " + strings.Join(details, "; "))
	}
	return status, reason, nil
}

// admitSender decides by who sent it whether an agent may read a message.
// A report that a sent message came back needs no trusted sender, but one
// that its domain disowns is held like any other. A sender is trusted
// when it is on the trusted list and the proof is for the domain of its
// address itself: a subdomain that signs for its organization, as DMARC
// allows, does not speak for an entry of the list. A sender that is not
// on the list, from a domain that looks like one that is, is marked.
func (s *Service) admitSender(ctx context.Context, q store.Q, inbox store.Inbox, m *store.Message, returned bool) (status, reason string, err error) {
	listed := inbox.Trusts(m.From)
	if !listed {
		m.LookalikeOf = lookalike(m.From, inbox.Trusted)
	}
	if m.Authentication.Enforce {
		if m.Authentication.Result == "fail" {
			return store.Held, m.Authentication.Domain + " did not send this message, and asks receivers not to trust such mail", nil
		}
		return store.Held, "It was not possible to check whether " + m.Authentication.Domain + " sent this message", nil
	}
	verified := m.Authentication.Result == "pass"
	m.Trusted = verified && m.Authentication.Exact && listed
	if inbox.ReceivePolicy == store.ReceiveAnyone || m.Trusted || returned {
		return store.Received, "", nil
	}
	if verified && listed {
		return store.Held, "The proof of this message is for another domain of the organization of " + m.Authentication.Domain + ", not for " + m.Authentication.Domain + " itself, as the trusted list asks", nil
	}
	if verified {
		wrote, err := store.WroteTo(ctx, q, m.ThreadID, m.From)
		if err != nil || wrote {
			return store.Received, "", err
		}
		return store.Held, m.From + " is not on the trusted list of this inbox" + resembles(m.From, m.LookalikeOf), nil
	}
	return store.Held, m.From + " could not be verified, and this inbox takes mail from trusted senders only", nil
}

// bounced marks the sent message a delivery status notification is about
// and answers it, or nil when it is about none: the notification has to
// name the message, or come to the address with the mark of one, and name
// one of its recipients. notice is the id of the message that carries the
// notification.
func (s *Service) bounced(ctx context.Context, q store.Q, inbox store.Inbox, dsn *bounce.DSN, mark, notice string) (*store.Message, error) {
	if dsn == nil {
		return nil, nil
	}
	var named []string
	if ids := dsn.OriginalHeader["Message-Id"]; len(ids) > 0 {
		named = append(named, strings.Trim(ids[0], "<>\t "))
	}
	m, err := store.ByHeaderIDs(ctx, q, inbox.ID, named)
	if mark != "" {
		named = append(named, mark)
	}
	if errors.Is(err, store.ErrNotFound) {
		m, err = store.ByRelayIDs(ctx, q, inbox.ID, named)
	}
	if errors.Is(err, store.ErrNotFound) || (err == nil && m.Direction != store.Outbound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	about := false
	for _, r := range dsn.Recipients {
		if !slices.ContainsFunc(m.Recipients(), func(to string) bool {
			return strings.EqualFold(to, r.FinalRecipient.Address) || strings.EqualFold(to, r.OriginalRecipient.Address)
		}) {
			continue
		}
		about = true
		if r.Action != bounce.ActionFailed {
			continue
		}
		address := r.FinalRecipient.Address
		if !slices.ContainsFunc(m.Recipients(), func(to string) bool { return strings.EqualFold(to, address) }) {
			address = r.OriginalRecipient.Address
		}
		if err := s.cameBack(ctx, q, m, address, r.Classify(), r.Diagnostic.Text); err != nil {
			return nil, err
		}
		reply := store.Reply{Recipient: r.FinalRecipient.Address, Text: clean(r.Diagnostic.Text)}
		if !r.Status.IsZero() {
			reply.Enhanced = r.Status.String()
		}
		if said := r.Diagnostic.Reply; said != nil {
			reply.Code, reply.Text = said.Code, clean(said.Text())
		}
		e := store.Evidence{Through: clean(dsn.ReportingMTA.Name), Replies: []store.Reply{reply}, Notification: notice}
		if err := s.turned(ctx, q, &m, itself, clean(fmt.Sprintf("%s: %s", r.FinalRecipient.Address, r.Diagnostic.Text)), e); err != nil {
			return nil, err
		}
	}
	if !about {
		return nil, nil
	}
	return &m, nil
}

// reports reports whether a mail server that had a message wrote the
// report m about it: the report came to the address that only such a server
// knows, or from the name that mail systems keep for themselves, verified,
// at the relay or at the domain of a recipient. Whoever got the message can
// write a report that names it.
func (s *Service) reports(ctx context.Context, q store.Q, m, about store.Message, mark string) (bool, error) {
	if mark != "" {
		sent, err := store.ByRelayIDs(ctx, q, m.InboxID, []string{mark})
		if err == nil && sent.ID == about.ID {
			return true, nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
	}
	if m.Authentication.Result != "pass" || !mail.IsDaemon(m.From) {
		return false, nil
	}
	from := organization(m.From)
	if r := s.Relay(); r != nil && !r.Direct && (from == organization(r.Host) || from == "amazonses.com" && organization(r.Host) == "amazonaws.com") {
		return true, nil
	}
	return slices.ContainsFunc(about.Recipients(), func(to string) bool { return organization(to) == from }), nil
}

func clean(s string) string {
	s = mail.Line(s)
	if r := []rune(s); len(r) > 500 {
		return string(r[:500])
	}
	return s
}

// Release lets agents read a held message. For them it arrives now, so an
// agent that waits for mail gets it; the message keeps the time it came
// and the reason it was held, and its history says who released it, when,
// and with which note.
func (s *Service) Release(ctx context.Context, a Actor, ref, note string) (store.Message, error) {
	if err := a.RequireRole(store.RoleApprover); err != nil {
		return store.Message{}, err
	}
	note, err := noted(note)
	if err != nil {
		return store.Message{}, err
	}
	var m store.Message
	err = s.write(ctx, a, func(q store.Q) error {
		var err error
		if m, err = a.message(ctx, q, ref); err != nil {
			return err
		}
		if m.Status != store.Held {
			return refuse(http.StatusConflict, "not_held", "%s", decided(m, "this message is "+strings.ReplaceAll(m.Status, "_", " ")+", not held"))
		}
		m.Status, m.DecidedBy, m.DecidedAt = store.Received, a.Name, s.Now()
		if err := store.MoveLast(ctx, q, &m); err != nil {
			return err
		}
		if err := s.happened(ctx, q, m, store.KindReleased, a, store.Evidence{Status: m.Status, Reason: m.HeldReason, Note: note}); err != nil {
			return err
		}
		if err := meet(ctx, q, m); err != nil {
			return err
		}
		if err := s.log(ctx, q, a, "message.released", m.ID, "from "+m.From+" in "+m.Inbox); err != nil {
			return err
		}
		return s.emit(ctx, q, EventReceived, m)
	})
	if err != nil {
		return m, err
	}
	s.announce(m.InboxID)
	wake(s.Hooks)
	return s.Get(ctx, a, m.ID)
}

// SendTest puts a message in an inbox as if someone had written to it.
func (s *Service) SendTest(ctx context.Context, a Actor, ref string) (store.Message, error) {
	if err := a.Require(store.AccessManage); err != nil {
		return store.Message{}, err
	}
	inbox, err := s.Inbox(ctx, a, ref)
	if err != nil {
		return store.Message{}, err
	}
	var n [3]byte
	_, _ = rand.Read(n[:])
	code := 100000 + (int(n[0])<<16|int(n[1])<<8|int(n[2]))%900000
	raw, err := mail.Compose(mail.Outgoing{
		From: store.Address{Name: "Inbox", Address: "test@" + s.Config.Hostname}, To: []store.Address{{Address: inbox.Address}},
		Subject: "Your test message", MessageID: id.New("test") + "@" + s.Config.Hostname, Date: s.Now(), Automatic: mail.Generated,
		Text: fmt.Sprintf("This inbox receives mail.\n\nYour verification code is %d.\n\nAn agent reads this text, the code and this link:\n%s/openapi.json\n\nThe instance wrote this message, so nobody reads an answer to it.\n", code, s.Config.PublicURL),
	})
	if err != nil {
		return store.Message{}, err
	}
	ids, err := s.Receive(ctx, Envelope{To: []string{inbox.Address}, Test: true}, strings.NewReader(string(raw)))
	if err != nil {
		return store.Message{}, err
	}
	return s.Get(ctx, a, ids[0])
}

// Cursor names a place among the messages of the instance.
func Cursor(seq int64) string { return strconv.FormatInt(seq, 36) }

// ParseCursor answers the place a cursor names.
func ParseCursor(cursor string) (int64, error) {
	seq, err := strconv.ParseInt(cursor, 36, 64)
	if err != nil || seq < 0 {
		return 0, invalid("%q is not a cursor this instance gave", clean(cursor))
	}
	return seq, nil
}

// Waited is what Wait looks for; an empty field accepts every message.
// After is a cursor or the id of a message.
type Waited struct {
	Inbox   string
	From    string
	To      string
	Subject string
	After   string
	Since   time.Time
	Timeout time.Duration
}

// Wait answers the first received message that matches, waiting for one
// until the timeout, and then nil. Without After or Since it also looks at
// the last five minutes, for mail that came before the call. The cursor
// is the After of the next call, which sees neither this message nor one
// that Wait passed over.
func (s *Service) Wait(ctx context.Context, a Actor, w Waited) (m *store.Message, cursor string, err error) {
	inbox, err := s.Inbox(ctx, a, w.Inbox)
	if err != nil {
		return nil, "", err
	}
	if w.Subject != "" && a.reads == store.ReadsFacts {
		return nil, "", errFacts
	}
	f := store.Filter{Inboxes: []string{inbox.ID}, Direction: store.Inbound, Status: store.Received, From: w.From, To: w.To, Oldest: true}
	if f.After, err = s.start(ctx, a, inbox.ID, w); err != nil {
		return nil, "", err
	}
	timeout := time.NewTimer(w.Timeout)
	defer timeout.Stop()
	for {
		changed := s.watch(inbox.ID)
		newest, err := store.Newest(ctx, s.DB.Read(), inbox.ID)
		if err != nil {
			return nil, "", err
		}
		m, err := s.next(ctx, a, f, w.Subject)
		if err != nil {
			return nil, "", err
		}
		if m != nil {
			if err := s.expose(ctx, a, m); err != nil {
				return nil, "", err
			}
			return m, Cursor(m.Seq), s.mask(ctx, a, true, m)
		}
		f.After = max(f.After, newest)
		select {
		case <-changed:
		case <-timeout.C:
			return nil, Cursor(f.After), nil
		case <-s.ending:
			return nil, Cursor(f.After), nil
		case <-ctx.Done():
			return nil, "", ctx.Err()
		}
		if a, err = s.Current(ctx, a); err != nil {
			return nil, "", err
		}
		if _, err := s.Inbox(ctx, a, inbox.ID); err != nil {
			return nil, "", err
		}
	}
}

// looked is how many messages next compares the subject of at a time.
const looked = 100

// next answers the first message a filter chooses with part of a subject,
// or nil. For who reads masked text, or less than all of it, the subject is
// the one that they read.
func (s *Service) next(ctx context.Context, a Actor, f store.Filter, subject string) (*store.Message, error) {
	if subject == "" || !a.masked() && notShown[a.reads] == nil {
		f.Subject, f.Text, f.Limit = subject, true, 1
		list, err := store.ListMessages(ctx, s.DB.Read(), f)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return &list[0], nil
	}
	for f.Limit = looked; ; {
		list, err := store.ListMessages(ctx, s.DB.Read(), f)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			f.After = m.Seq
			if !a.subjectHas(m, subject) {
				continue
			}
			if m, err = store.GetMessage(ctx, s.DB.Read(), m.ID); !errors.Is(err, store.ErrNotFound) {
				return &m, err
			}
		}
		if len(list) < looked {
			return nil, nil
		}
	}
}

func (s *Service) start(ctx context.Context, a Actor, inboxID string, w Waited) (int64, error) {
	if strings.HasPrefix(w.After, "msg_") {
		m, err := s.Get(ctx, a, w.After)
		return m.Seq, err
	}
	if w.After != "" {
		return ParseCursor(w.After)
	}
	if w.Since.IsZero() {
		w.Since = s.Now().Add(-5 * time.Minute)
	}
	return store.NewestBefore(ctx, s.DB.Read(), inboxID, w.Since)
}

// Moving reports whether a person or the relay still has something to do
// about a message with a status.
func Moving(status string) bool {
	return slices.Contains([]string{store.WaitingApproval, store.Queued, store.Sending}, status)
}

// Settled answers a message once neither a person nor the relay has
// anything left to do about it, or as it is after the timeout.
func (s *Service) Settled(ctx context.Context, a Actor, ref string, timeout time.Duration) (store.Message, error) {
	m, err := s.Get(ctx, a, ref)
	if err != nil || timeout <= 0 || !Moving(m.Status) {
		return m, err
	}
	end := time.NewTimer(timeout)
	defer end.Stop()
	for {
		changed := s.watch(m.ID)
		if m, err = s.Get(ctx, a, ref); err != nil || !Moving(m.Status) {
			return m, err
		}
		select {
		case <-changed:
		case <-end.C:
			return m, nil
		case <-s.ending:
			return m, nil
		case <-ctx.Done():
			return m, ctx.Err()
		}
		if a, err = s.Current(ctx, a); err != nil {
			return m, err
		}
	}
}

// Record stores what an attempt to send changed in a message, adds the
// attempt to its history and tells who waits for it.
func (s *Service) Record(ctx context.Context, m store.Message, event string, a Attempt) error {
	_, remote, err := s.Local(ctx, m.Recipients())
	if err != nil {
		return err
	}
	err = s.DB.Write(ctx, func(q store.Q) error {
		if err := store.SaveMessage(ctx, q, m); err != nil {
			return err
		}
		if err := s.tried(ctx, q, m, a, len(remote) == 0); err != nil {
			return err
		}
		if err := s.answers(ctx, q, m, remote, a.Replies); err != nil {
			return err
		}
		if event == "" {
			return nil
		}
		return s.emit(ctx, q, event, m)
	})
	s.announce(m.ID)
	wake(s.Hooks)
	return err
}
