package mail

import (
	"regexp"
	"strings"

	"github.com/emersion/go-message/mail"
	"golang.org/x/text/unicode/norm"
)

const noticeStart = 800

var (
	noticeFrom    = regexp.MustCompile(`(?i)^(?:mailer-daemon|mail-daemon|maildaemon|postmaster|mdaemon|mail\.daemon|double-bounce)$`)
	noticeName    = regexp.MustCompile(`(?i)\b(?:mailer-daemon|mail delivery (?:sub)?system|mail delivery system|postmaster|delivery status|mail system)\b`)
	noticeSubject = regexp.MustCompile(`(?i)^(?:undelivered mail|undeliverable:|delivery status notification|mail delivery (?:failed|failure|system)|returned mail|failure notice|message not delivered|warning: message .* delayed|(?:e-?mail|mensagem|mensaje).{0,20}n[aã]o (?:foi )?entregue)`)
	noticeParcel  = regexp.MustCompile(`(?i)^(?:undeliverable|delivery (?:failure|has failed|incomplete)|n[aã]o foi poss[ií]vel entregar|falha na entrega|no se (?:pudo|ha podido|puede) entregar|error de entrega|[eé]chec de (?:la )?(?:remise|distribution)|unzustellbar|nicht zugestellt|zustellung fehlgeschlagen|mancata consegna)`)
	noticeReply   = regexp.MustCompile(`\b[245]\d\d[ -][245]\.\d{1,3}\.\d{1,3}\b`)
	noticeWords   = regexp.MustCompile(`(?i)mailer-daemon|undeliver|could not be delivered|was not delivered|delivery (?:has )?failed|returned to sender`)
	noticeState   = regexp.MustCompile(`(?i)\b(?:imap|smtp|pop3|mailbox|inbox)\b.{0,30}\b(?:sync(?:hroni[sz]ation)?|server|connection|connector|tool|api|quota)?\b.{0,20}\b(?:error|failure|failed|exception|timed? ?out)\b`)

	spacedAt    = regexp.MustCompile(`\s+@\s*|\s*@\s+`)
	forwarded   = regexp.MustCompile(`(?i)^\s*(?:fwd?|fw|enc|wg|tr|rv|doorst|vb|i|\x{8f6c}\x{53d1}|\x{8f49}\x{5bc4})\s*[:\x{ff1a}]\s*`)
	nameAddress = regexp.MustCompile(`[^\s<>"'(),;:\[\]]+@[\pL\pN][\pL\pN.-]*\.[\pL\pN-]{2,}`)
)

// IsDaemon reports whether an address has a name that mail systems keep
// for themselves, which nobody gets who asks a provider for a mailbox.
func IsDaemon(address string) bool {
	local, _, _ := strings.Cut(address, "@")
	return noticeFrom.MatchString(local)
}

// notice reports whether a message reads like one that a mail system wrote
// about a message or about the mailbox. Any sender can write so. A subject
// that a carrier of parcels has too counts with an answer of a server.
func notice(m Message) bool {
	if IsDaemon(m.From.Address) || noticeName.MatchString(m.From.Name) || noticeSubject.MatchString(m.Subject) {
		return true
	}
	start := WithoutQuote(m.Text)
	if len(start) > noticeStart {
		start = start[:noticeStart]
	}
	return noticeReply.MatchString(start) && (noticeWords.MatchString(start) || noticeParcel.MatchString(m.Subject) || noticeState.MatchString(start))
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
// lower case, or "", and whether it has spaces around its sign, which the
// name of a shop at a site may have too.
func AddressIn(name string) (address string, spaced bool) {
	name = norm.NFKC.String(name)
	if found := nameAddress.FindString(name); found != "" {
		return strings.ToLower(found), false
	}
	found := nameAddress.FindString(spacedAt.ReplaceAllString(name, "@"))
	return strings.ToLower(found), found != ""
}

// Topic answers a subject without the marks of an answer or of a message
// that somebody passes on.
func Topic(subject string) string {
	for {
		rest, _ := Answered(subject)
		rest = rest[len(forwarded.FindString(rest)):]
		if rest == subject {
			return rest
		}
		subject = rest
	}
}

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
