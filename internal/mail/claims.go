package mail

import (
	"regexp"
	"strings"

	"github.com/emersion/go-message/mail"
)

const noticeStart = 800

var (
	noticeFrom    = regexp.MustCompile(`(?i)^(?:mailer-daemon|mail-daemon|maildaemon|postmaster|mdaemon|mail\.daemon|double-bounce)$`)
	noticeName    = regexp.MustCompile(`(?i)\b(?:mailer-daemon|mail delivery (?:sub)?system|mail delivery system|postmaster|delivery status|mail system)\b`)
	noticeSubject = regexp.MustCompile(`(?i)^(?:undelivered mail|undeliverable|delivery status notification|mail delivery (?:failed|failure|system)|returned mail|failure notice|delivery (?:failure|has failed|incomplete)|message not delivered|warning: message .* delayed|n[aã]o foi poss[ií]vel entregar|falha na entrega|no se (?:pudo|ha podido) entregar|error de entrega|[eé]chec de (?:la )?(?:remise|distribution)|unzustellbar|nicht zugestellt|zustellung fehlgeschlagen|mancata consegna)`)
	noticeReply   = regexp.MustCompile(`\b[245]\d\d[ -][245]\.\d{1,3}\.\d{1,3}\b`)
	noticeWords   = regexp.MustCompile(`(?i)mailer-daemon|undeliver|could not be delivered|was not delivered|delivery (?:has )?failed|returned to sender`)
	noticeState   = regexp.MustCompile(`(?i)\b(?:imap|smtp|pop3|mailbox|inbox)\b.{0,30}\b(?:sync(?:hroni[sz]ation)?|server|connection|connector|tool|api|quota)?\b.{0,20}\b(?:error|failure|failed|exception|timed? ?out)\b`)

	nameAddress = regexp.MustCompile(`[^\s<>"'(),;:\[\]]+@[\pL\pN][\pL\pN.-]*\.[\pL\pN-]{2,}`)
)

// notice reports whether a message reads like one that a mail system wrote
// about a message or about the mailbox. Any sender can write so.
func notice(m Message) bool {
	local, _, _ := strings.Cut(m.From.Address, "@")
	if noticeFrom.MatchString(local) || noticeName.MatchString(m.From.Name) || noticeSubject.MatchString(m.Subject) {
		return true
	}
	start := WithoutQuote(m.Text)
	if len(start) > noticeStart {
		start = start[:noticeStart]
	}
	return noticeReply.MatchString(start) && noticeWords.MatchString(start) || noticeState.MatchString(start) && noticeReply.MatchString(start)
}

// bulk reports whether a message says it went to many: to a list, or as a
// newsletter does.
func bulk(h mail.Header) bool {
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "junk", "list":
		return true
	}
	return h.Has("List-Id") || h.Has("List-Unsubscribe")
}

// AddressIn answers the first email address in the name of a sender, in
// lower case, or "".
func AddressIn(name string) string { return strings.ToLower(nameAddress.FindString(name)) }

// Quotes reports whether text quotes a message below it as one that an
// address wrote.
func Quotes(text, address string) bool {
	address = strings.ToLower(address)
	lines := strings.Split(text, "\n")
	for i := range lines {
		if !introduces(lines, i) {
			continue
		}
		for _, l := range lines[i:min(i+3, len(lines))] {
			if quoteSent.MatchString(introLine([]string{l}, 0)) {
				break
			}
			if strings.Contains(strings.ToLower(l), address) {
				return true
			}
		}
	}
	return false
}

// Split answers text up to the earlier messages quoted below it, and those.
func Split(text string) (own, quoted string) {
	own = WithoutQuote(text)
	if len(own) == len(strings.TrimSpace(text)) {
		return text, ""
	}
	at := strings.Index(text, own)
	if at < 0 {
		return text, ""
	}
	return own, strings.TrimSpace(text[at+len(own):])
}
