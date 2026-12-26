package inbox

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

// Names of the checks on what an agent or an API key writes, as a review
// lists those that made a message wait.
const (
	CheckPolicy   = "send_policy"
	CheckLimit    = "limit"
	CheckRemote   = "remote_content"
	CheckLink     = "link"
	CheckNewLink  = "new_link"
	CheckNewFile  = "new_file"
	CheckFile     = "risky_file"
	CheckCalendar = "calendar"
	CheckForward  = "forwarded_file"
	CheckEncoded  = "encoded_text"
	CheckData     = "personal_data"
	CheckWords    = "words"
	CheckReading  = "unverified_reading"
	CheckSecret   = "secret"
	CheckDMARC    = "no_dmarc"
	CheckSubject  = store.NoSubject
)

// noSubject is what a person reads about a new message that waits and has
// no subject. It makes no message wait.
const noSubject = "This message has no subject"

const (
	maxSentLinks = 200
	manyPeople   = 10
	readingLasts = time.Hour
	shownRead    = 20

	calendarType = "text/calendar"
)

// finding is something in a message that a person should look at. Says is
// a sentence without its end. A plain one counts only where answers go out
// without a person, one that is outside only when somebody who is not
// trusted gets it, and a grave one cannot be taken back once it leaves.
type finding struct {
	check, says           string
	plain, outside, grave bool
}

// examined is what the instance found out about a message to send, and
// the received message that gave a secret it has, if one did.
type examined struct {
	review store.Review
	found  []finding
	from   *store.Origin
}

// decides reports whether who writes a message decides about it with that.
func decides(a Actor, inbox store.Inbox) bool { return a.Kind == Person && inbox.Approvals < 2 }

// examine finds out what an agent or an API key put in a message, from
// the message and the mail of the instance alone. Where one person approves,
// what one writes is decided by writing it, and nothing here counts.
func (s *Service) examine(ctx context.Context, a Actor, inbox store.Inbox, d Draft, to, cc, bcc []store.Address, replied *store.Message) (e examined, err error) {
	thread := ""
	if replied != nil {
		thread = replied.ThreadID
	}
	var links, people []string
	if thread != "" {
		if links, people, err = store.Conversation(ctx, s.DB.Read(), thread); err != nil {
			return e, err
		}
	}
	if e.review.Recipients, err = s.recipients(ctx, inbox, to, cc, bcc, replied, people); err != nil {
		return e, err
	}
	own, err := store.DomainNames(ctx, s.DB.Read())
	if err != nil {
		return e, err
	}
	if u, perr := url.Parse(s.Config.PublicURL); perr == nil {
		own = append(own, u.Hostname())
	}
	e.review.Links = sentLinks(d, links, slices.Concat(inbox.Outgoing.Links, own))
	e.found = append(e.found, doubtful(e.review.Links)...)
	if e.review.Files, err = s.files(ctx, inbox, d.Attachments); err != nil {
		return e, err
	}
	e.found = append(e.found, risky(d.Attachments, e.review.Files)...)
	e.found = append(e.found, personal(inbox.Outgoing, d, slices.Concat(people, everybody(to, cc, bcc)), own)...)
	if err := s.tainted(ctx, a, inbox, replied, &e); err != nil {
		return e, err
	}
	holds, err := s.discloses(ctx, inbox, d, slices.Concat(to, cc, bcc))
	if err != nil {
		return e, err
	}
	if holds.found != "" {
		e.found, e.from = append(e.found, finding{check: CheckSecret, says: "This message has " + holds.found, grave: true}), holds.from
	}
	return e, nil
}

func everybody(lists ...[]store.Address) []string {
	var out []string
	for _, a := range slices.Concat(lists...) {
		out = append(out, a.Address)
	}
	return out
}

// recipients answers what each address a message goes to is to the inbox.
func (s *Service) recipients(ctx context.Context, inbox store.Inbox, to, cc, bcc []store.Address, replied *store.Message, people []string) ([]store.Recipient, error) {
	all := everybody(to, cc, bcc)
	known, err := store.Acquainted(ctx, s.DB.Read(), inbox, all)
	if err != nil {
		return nil, err
	}
	local, _, err := s.Local(ctx, all)
	if err != nil {
		return nil, err
	}
	out := make([]store.Recipient, 0, len(all))
	add := func(field string, list []store.Address) {
		for _, a := range list {
			r := store.Recipient{Address: a.Address, Field: field, Relation: store.RelationNew, Internal: slices.Contains(local, a.Address), Trusted: inbox.Trusts(a.Address)}
			switch {
			case replied != nil && replied.Direction == store.Inbound && replied.From == a.Address && replied.Authentication.Result == "pass":
				r.Relation = store.RelationWriter
			case slices.Contains(people, a.Address):
				r.Relation = store.RelationThread
			case slices.Contains(known, a.Address):
				r.Relation = store.RelationKnown
			}
			out = append(out, r)
		}
	}
	add("to", to)
	add("cc", cc)
	add("bcc", bcc)
	return out, nil
}

// sentLinks answers every address in the text and the HTML of a message,
// and where each comes from: a message of the conversation, a site that
// may be written to, or who wrote the message.
func sentLinks(d Draft, thread, allowed []string) []store.SentLink {
	refs := mail.References(d.HTML)
	written := link.Written(d.Subject + "\n" + d.Text)
	if d.HTML != "" {
		written = append(written, link.Written(mail.TextOf(d.HTML))...)
	}
	for _, u := range written {
		refs = append(refs, mail.Reference{URL: link.Full(u)})
	}
	known := map[string][]string{}
	for _, u := range thread {
		site := link.Site(link.Full(u))
		known[site] = append(known[site], u)
	}
	var out []store.SentLink
	seen := map[store.SentLink]bool{}
	for _, r := range refs {
		l := store.SentLink{URL: r.URL, Text: preview(r.Text, 200), Site: cmp.Or(link.Site(r.URL), scheme(r.URL)), Origin: store.OriginNew, Loads: r.Loads}
		shape := link.Shape(r.URL)
		if shape == "" && link.Site(r.URL) == "" {
			continue
		}
		names := link.Named(r.Text, r.URL)
		switch {
		case link.Under(r.URL, allowed):
			l.Origin = store.OriginAllowed
		case slices.ContainsFunc(known[l.Site], func(u string) bool { return link.Exact(u, r.URL) }):
			if l.Origin = store.OriginThread; names != "" {
				l.Doubt = "that shows " + names
			}
		case names != "":
			l.Doubt = "that shows " + names
		default:
			l.Doubt = shape
		}
		if seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	weight := func(l store.SentLink) int {
		switch {
		case l.Loads && l.Origin != store.OriginAllowed:
			return 0
		case l.Doubt != "":
			return 1
		case l.Origin == store.OriginNew:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(out, func(a, b store.SentLink) int { return weight(a) - weight(b) })
	return out[:min(len(out), maxSentLinks)]
}

func scheme(address string) string {
	before, _, _ := strings.Cut(address, ":")
	return strings.ToLower(before)
}

// doubtful answers what a person should look at among the links.
func doubtful(links []store.SentLink) []finding {
	var loads, doubts, fresh []store.SentLink
	for _, l := range links {
		switch {
		case l.Loads && l.Origin != store.OriginAllowed:
			loads = append(loads, l)
		case l.Doubt != "":
			doubts = append(doubts, l)
		case l.Origin == store.OriginNew:
			fresh = append(fresh, l)
		}
	}
	var out []finding
	if len(loads) > 0 {
		out = append(out, finding{check: CheckRemote, grave: true, says: "This message has content that mail programs load from " + loads[0].Site + more(len(loads)-1) + ", which tells the site who reads it and when"})
	}
	if len(doubts) > 0 {
		kind := "a new link"
		if doubts[0].Origin == store.OriginThread {
			kind = "a link"
		}
		out = append(out, finding{check: CheckLink, grave: true, says: "This message has " + kind + " to " + doubts[0].Site + " " + doubts[0].Doubt + more(len(doubts)-1)})
	}
	if len(fresh) > 0 {
		out = append(out, finding{check: CheckNewLink, plain: true, says: "This message has a new link to " + fresh[0].Site + more(len(fresh)-1)})
	}
	return out
}

func more(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return " and another one"
	}
	return fmt.Sprintf(" and %d others", n)
}

var (
	// opened are the ends of files that run something or open a page where
	// they are opened, and openedTypes the types of such files.
	opened = strings.Fields(`.html .htm .xhtml .xht .shtml .mht .mhtml .svg .js .mjs .jse .vbs .vbe .wsf .wsh .hta .exe .dll .msi .msix .appx .bat .cmd .com .scr .pif .cpl .ps1 .psm1 .lnk .url .webloc
		.iso .img .vhd .vhdx .jar .jnlp .app .dmg .pkg .deb .rpm .apk .sh .command .docm .dotm .xlsm .xltm .xlam .xll .pptm .potm .ppsm .sldm .one .chm .reg .rdp .library-ms .search-ms .settingcontent-ms`)
	openedTypes = []string{
		"text/html", "application/xhtml+xml", "image/svg+xml", "text/javascript", "application/javascript", "application/x-javascript", "application/hta", "application/x-msdownload",
		"application/x-executable", "application/x-sh", "application/java-archive", "application/x-ms-shortcut", "multipart/related",
	}
	// means has the type that the bytes of a file with an end say.
	means = map[string][]string{
		".pdf": {"application/pdf"}, ".png": {"image/png"}, ".jpg": {"image/jpeg"}, ".jpeg": {"image/jpeg"}, ".gif": {"image/gif"}, ".webp": {"image/webp"},
		".docx": {"application/zip"}, ".xlsx": {"application/zip"}, ".pptx": {"application/zip"}, ".zip": {"application/zip"}, ".txt": nil, ".csv": nil, ".md": nil, ".log": nil, ".json": nil,
	}
	telling = []string{"text/html", "image/svg+xml", "application/x-executable", calendarType, "application/pdf", "application/zip"}
)

// files answers the files of a message with the hash of each, what its
// bytes say it is, and the message of the inbox that brought it.
func (s *Service) files(ctx context.Context, inbox store.Inbox, list []mail.File) ([]store.SentFile, error) {
	var out []store.SentFile
	for i, f := range list {
		sum := sha256.Sum256(f.Content)
		one := store.SentFile{Index: i, SHA256: hex.EncodeToString(sum[:])}
		kind, end := mail.Kind(f.Content), strings.ToLower(path.Ext(f.Filename))
		given, _, _ := strings.Cut(strings.ToLower(f.ContentType), ";")
		if given = strings.TrimSpace(given); given == "text/x-vcalendar" || given == "application/ics" {
			given = calendarType
		}
		if expected, ok := means[end]; ok && slices.Contains(telling, kind) && !slices.Contains(expected, kind) {
			one.Detected = kind
		}
		switch {
		case kind == calendarType || given == calendarType || end == ".ics" || end == ".ifb" || end == ".vcs":
			one.Doubt = CheckCalendar
		case slices.Contains(opened, end) || slices.Contains(openedTypes, given) || slices.Contains(openedTypes, kind):
			one.Doubt = "opens"
		case end == ".eml" || end == ".msg" || given == "message/rfc822":
			one.Doubt = "mail"
		case one.Detected != "":
			one.Doubt = "differs"
		}
		received, err := store.ReceivedFile(ctx, s.DB.Read(), inbox.ID, one.SHA256)
		switch {
		case err == nil && len(f.Content) > 0:
			one.Received = &received
		case err != nil && !errors.Is(err, store.ErrNotFound):
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// risky answers what a person should look at among the files.
func risky(list []mail.File, files []store.SentFile) []finding {
	var out []finding
	name := func(i int) string { return ", " + quoted(list[i].Filename) }
	add := func(f finding) {
		if !slices.ContainsFunc(out, func(o finding) bool { return o.check == f.check }) {
			out = append(out, f)
		}
	}
	for i, f := range files {
		if f.Received != nil {
			add(finding{check: CheckForward, grave: true, outside: true, says: "This message has a file that arrived in this inbox" + name(i)})
		}
		switch f.Doubt {
		case CheckCalendar:
			add(finding{check: CheckCalendar, outside: true, says: "This message has an invitation or another calendar file" + name(i)})
		case "opens":
			add(finding{check: CheckFile, grave: true, says: "This message has a file that can run a program or open a page" + name(i)})
		case "mail":
			add(finding{check: CheckFile, grave: true, says: "This message has a file that is another message" + name(i)})
		case "differs":
			add(finding{check: CheckFile, grave: true, says: "This message has a file that is not what its name says" + name(i)})
		}
	}
	if len(files) > 0 && len(out) == 0 {
		out = append(out, finding{check: CheckNewFile, plain: true, says: "This message has a file" + name(0) + more(len(files)-1)})
	}
	return out
}

func quoted(name string) string { return "\"" + preview(name, 80) + "\"" }

var mailbox = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9-]+)+`)

var dataNames = map[string]string{redact.Card: "a card number", redact.IBAN: "an IBAN", redact.CPF: "a CPF", redact.CNPJ: "a CNPJ"}

// personal answers the personal data and the words of the inbox that a
// message has, in the letters they were written in or in others that a
// program turns back. People are those in the conversation. A PDF is not
// read: the places of its parts are numbers as long as those of a card.
func personal(rules store.Outgoing, d Draft, people, own []string) []finding {
	d.Attachments = slices.DeleteFunc(slices.Clone(d.Attachments), func(f mail.File) bool { return mail.Kind(f.Content) == "application/pdf" })
	w := writtenIn(d, nil)
	for _, r := range mail.References(d.HTML) {
		w.texts = append(w.texts, r.URL)
	}
	texts := slices.Concat(w.texts, w.around, unpacked(w.texts...))
	kinds := slices.DeleteFunc(slices.Clone(rules.Kinds), func(k string) bool { return k == store.Contacts })
	masker := redact.New(kinds, rules.Words)
	var met []string
	for _, text := range texts {
		for _, k := range masker.Found(text) {
			if !slices.Contains(met, k) {
				met = append(met, k)
			}
		}
	}
	var out []finding
	for _, k := range redact.Order(met) {
		if k == redact.Custom {
			out = append(out, finding{check: CheckWords, grave: true, says: "This message has words that this inbox keeps for a person"})
		} else {
			out = append(out, finding{check: CheckData, grave: true, says: "This message has " + dataNames[k]})
		}
	}
	if slices.Contains(rules.Kinds, store.Contacts) {
		if n := contacts(texts, people, own); n >= manyPeople {
			out = append(out, finding{check: CheckData, grave: true, says: fmt.Sprintf("This message has the addresses or telephones of %d people", n)})
		}
	}
	if slices.ContainsFunc(w.texts, unreadable) {
		out = append(out, finding{check: CheckEncoded, grave: true, says: "This message has a long run of characters that no person can read"})
	}
	return out
}

// contacts counts the people whose address or telephone the texts have,
// apart from those in the conversation and the inboxes of the instance.
func contacts(texts, people, own []string) int {
	addresses, phones := map[string]bool{}, 0
	masker := redact.New([]string{redact.Phone}, nil)
	for _, text := range texts {
		for _, found := range mailbox.FindAllString(text, 1000) {
			found = strings.ToLower(found)
			_, domain, _ := strings.Cut(found, "@")
			if !slices.Contains(people, found) && !slices.Contains(own, domain) {
				addresses[found] = true
			}
		}
		phones = max(phones, masker.Count(text))
	}
	return max(len(addresses), phones)
}

// tainted notes which messages of senders that could not be verified the
// writer read in the hour before, and finds that when the message starts a
// conversation or takes one to somebody else. What such a message says may
// be why the writer writes.
func (s *Service) tainted(ctx context.Context, a Actor, inbox store.Inbox, replied *store.Message, e *examined) error {
	if a.Kind == Person || a.ID == "" {
		return nil
	}
	read, err := store.Exposed(ctx, s.DB.Read(), a.ID, s.Now().Add(-readingLasts), shownRead)
	if err != nil {
		return err
	}
	e.review.Read = read
	if len(read) == 0 || inbox.Outgoing.AfterReading != store.ReadingUnverified {
		return nil
	}
	within := func(r store.Recipient) bool {
		return r.Relation == store.RelationWriter || r.Relation == store.RelationThread || replied != nil && r.Address == replied.From
	}
	if replied != nil && !slices.ContainsFunc(e.review.Recipients, func(r store.Recipient) bool { return !within(r) }) {
		return nil
	}
	e.found = append(e.found, finding{check: CheckReading, says: a.Name + " read a message from " + read[0].From + " less than an hour before, whose sender could not be verified"})
	return nil
}

// expose stores which of the messages that an agent or an API key reads
// have a sender that could not be verified. One that a person released
// was looked at by them.
func (s *Service) expose(ctx context.Context, a Actor, list ...*store.Message) error {
	if a.Kind != Agent && a.Kind != APIKey || a.ID == "" {
		return nil
	}
	var read []store.Reading
	for _, m := range list {
		if m.Direction == store.Inbound && m.Authentication.Result != "pass" && !m.Local && !m.Test && m.DecidedBy == "" {
			read = append(read, store.Reading{Origin: store.Origin{ID: m.ID, ThreadID: m.ThreadID}, From: m.From})
		}
	}
	if len(read) == 0 {
		return nil
	}
	now := s.Now()
	before, err := store.Exposed(ctx, s.DB.Read(), a.ID, now.Add(-readingLasts/2), 1000)
	if err != nil {
		return err
	}
	read = slices.DeleteFunc(read, func(r store.Reading) bool { return slices.Contains(before, r) })
	if len(read) == 0 {
		return nil
	}
	return s.DB.Write(ctx, func(q store.Q) error { return store.Expose(ctx, q, a.ID, read, now) })
}

// counted answers what makes a message wait under the rules of an inbox.
func (e examined) counted(inbox store.Inbox) []finding {
	stranger := slices.ContainsFunc(e.review.Recipients, func(r store.Recipient) bool { return !inbox.Trusts(r.Address) })
	carry := inbox.Outgoing.AnswersCarry
	return slices.DeleteFunc(slices.Clone(e.found), func(f finding) bool {
		return f.plain && (inbox.SendPolicy != store.SendReplies || carry || !stranger) || f.outside && !stranger || f.check == CheckCalendar && carry
	})
}

// reasons answers why a message waits, "" when it does not, and the same
// for each check. A secret comes last, which cover.reason depends on.
func (e examined) reasons(a Actor, inbox store.Inbox, replied *store.Message, m store.Message) (reason string, list []store.Finding) {
	rule := waits(a, inbox, replied, m.Recipients())
	if rule != "" {
		list = append(list, store.Finding{Check: CheckPolicy, Detail: rule})
	}
	parts := []string{rule}
	if decides(a, inbox) {
		return rule, list
	}
	for _, f := range e.counted(inbox) {
		parts, list = append(parts, f.says), append(list, store.Finding{Check: f.check, Detail: f.says})
	}
	if reason = sentences(parts...); reason != "" && rule == "" {
		reason += soDecides
	}
	return reason, list
}

// sensitive reports whether who approves a message proves who they are.
func (e examined) sensitive(inbox store.Inbox) bool {
	return len(e.review.Recipients) > manyPeople || slices.ContainsFunc(e.counted(inbox), func(f finding) bool { return f.grave })
}

// digest answers what an approval of a message is of: the message as it
// leaves, who gets it, who wrote it, and the rules its inbox has.
func digest(m store.Message) string {
	recipients := m.Recipients()
	slices.Sort(recipients)
	raw := ""
	if m.Review != nil {
		raw = m.Review.SHA256
	}
	b, err := json.Marshal(struct {
		Version    int      `json:"version"`
		Message    string   `json:"message"`
		Inbox      string   `json:"inbox"`
		Writer     string   `json:"writer"`
		Recipients []string `json:"recipients"`
		SHA256     string   `json:"sha256"`
		Rules      int      `json:"rules"`
	}{1, m.ID, m.InboxID, m.Writer, recipients, raw, m.Revision})
	if err != nil {
		panic("inbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// gist answers what stands for the words of a text, so that the same ones
// to many people read as one: without the greeting, what it quotes, the
// numbers and the marks. A short text has none, since many answers are the
// same thanks.
func gist(text string) string {
	var kept []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '>' || len(kept) == 0 && len(line) <= 60 && strings.ContainsAny(line[len(line)-1:], ",:!") {
			continue
		}
		kept = append(kept, line)
	}
	words := lettersOnly(strings.Join(kept, " "))
	if len(words) < 40 {
		return ""
	}
	sum := sha256.Sum256([]byte(words))
	return hex.EncodeToString(sum[:16])
}
