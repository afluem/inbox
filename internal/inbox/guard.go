package inbox

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	maxScanned  = 1 << 20
	recentCodes = 200
	labeledSize = 6
	looseSize   = 16
	looseBits   = 3
	afterWord   = 80
	fillers     = 5

	foundCode = "a one-time code that arrived in this inbox in the last 24 hours"
)

var (
	privateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----`)
	tokens     = []struct {
		name  string
		shape *regexp.Regexp
	}{
		{"an AWS access key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
		{"a GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})`)},
		{"a GitLab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
		{"a Slack token", regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`)},
		{"a Stripe key", regexp.MustCompile(`\b[sr]k_(?:live|test)_[A-Za-z0-9]{16,}`)},
		{"an API key that starts with sk-", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)},
		{"a Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
		{"a SendGrid key", regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`)},
		{"an npm token", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}`)},
		{"a key of an inbox instance", regexp.MustCompile(`\bibx_[A-Za-z0-9_]{20,}`)},
		{"a signed token (JWT)", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
	}
	secretWord = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(pass(?:word|phrase)s?|passwd|pwd|secrets?|(?:access|auth|bearer|api|refresh|session)[ _-]?tokens?|tokens?|(?:api|access|secret|private|recovery|encryption|signing|master|license)[ _-]?keys?|credentials?|senhas?|contrase\x{f1}as?|mot de passe|passwort|kennwort)`)
	copula     = []string{"is", "are", "was", "=", ":", "-", "\u00e9", "es", "est", "ist", "lautet"}
	tinted     = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	linked     = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	measured   = regexp.MustCompile(`^(?:#[0-9a-fA-F]{3,8}|[$\x{20ac}\x{a3}]?\d{1,4}(?:[-/.:,]\d{1,4}){1,3}%?|\S+@\S+\.\S+)$`)
	edges      = "\"'`()[]{}<>.,;!?*"
)

// discloses answers what a message that an agent or a key wrote holds
// that should not leave without a person, or "": a one-time code that
// arrived in the inbox in the last 24 hours, or a value shaped like a
// credential. It never answers the value. It reads the subject, the
// text, the HTML and the files that are text; it knows shapes and does
// not understand prose, so a secret told in words passes.
func (s *Service) discloses(ctx context.Context, a Actor, inbox store.Inbox, d Draft) (string, error) {
	if a.Kind == Person {
		return "", nil
	}
	texts := []string{d.Subject, d.Text}
	if d.HTML != "" {
		texts = append(texts, mail.TextOf(d.HTML))
	}
	for _, f := range d.Attachments {
		if len(f.Content) <= maxScanned && utf8.Valid(f.Content) {
			texts = append(texts, string(f.Content))
		}
	}
	if found := shaped(d.HTML); found != "" {
		return found, nil
	}
	for _, text := range texts {
		if found := credential(text); found != "" {
			return found, nil
		}
	}
	texts = append(texts, tinted.ReplaceAllString(d.HTML, " "))
	since, err := store.NewestBefore(ctx, s.DB.Read(), inbox.ID, s.Now().Add(-day))
	if err != nil {
		return "", err
	}
	recent, err := store.ListMessages(ctx, s.DB.Read(), store.Filter{Inboxes: []string{inbox.ID}, Direction: store.Inbound, After: since, Limit: recentCodes})
	if err != nil {
		return "", err
	}
	for _, m := range recent {
		for _, code := range m.Codes {
			if slices.ContainsFunc(texts, func(text string) bool { return carries(text, code) }) {
				return foundCode, nil
			}
		}
	}
	return "", nil
}

// credential answers what in a text has the shape of a credential, or
// "": a private key, a token with the start that its service gives it, or
// a value after a word such as password, token, secret or API key. After
// the word and "is" or a colon, the value has labeledSize characters or
// more and a digit; elsewhere within afterWord characters of the word it
// has looseSize or more, letters and digits, and no pattern. A link, an
// address, a date, an amount and a color are no value.
func credential(text string) string {
	if found := shaped(text); found != "" {
		return found
	}
	for line := range strings.SplitSeq(linked.ReplaceAllString(text, " "), "\n") {
		for _, at := range secretWord.FindAllStringSubmatchIndex(line, -1) {
			if valued(line[at[3]:min(at[3]+afterWord, len(line))]) {
				return "what looks like a secret, after the words \"" + strings.ToLower(line[at[2]:at[3]]) + "\""
			}
		}
	}
	return ""
}

// shaped answers which private key or token of a known service a text
// has, or "". It is all that the source of an HTML version is asked for,
// where a tag may hold a word and a value that are neither.
func shaped(text string) string {
	if privateKey.MatchString(text) {
		return "a private key"
	}
	for _, t := range tokens {
		if t.shape.MatchString(text) {
			return "what looks like " + t.name
		}
	}
	return ""
}

// valued reports whether what follows a word for a secret holds one. A
// value is labeled when it comes right after "is", a colon or the like,
// which stands within fillers words of the word for the secret.
func valued(rest string) bool {
	rest = strings.NewReplacer(":", " : ", "=", " = ").Replace(strings.ToValidUTF8(rest, " "))
	labeled, words := false, 0
	for i, field := range strings.Fields(rest) {
		value := strings.Trim(field, edges)
		low := strings.ToLower(value)
		switch {
		case measured.MatchString(value):
		case labeled && words == 0 && utf8.RuneCountInString(value) >= labeledSize && strings.ContainsFunc(value, unicode.IsDigit):
			return true
		case utf8.RuneCountInString(value) >= looseSize && random(value):
			return true
		}
		switch {
		case slices.Contains(copula, field) || slices.Contains(copula, low):
			labeled, words = labeled || i < fillers, 0
		case labeled:
			words++
		}
	}
	return false
}

// random reports whether a value has letters and digits mixed as a
// generated one has, and not as a path has or as words and numbers with
// hyphens between them have, which is how an order number looks.
func random(value string) bool {
	if !strings.ContainsFunc(value, unicode.IsDigit) || !strings.ContainsFunc(value, unicode.IsLetter) || strings.ContainsAny(value, "/\\") {
		return false
	}
	mixed := func(part string) bool {
		return strings.ContainsFunc(part, unicode.IsDigit) && strings.ContainsFunc(part, unicode.IsLetter)
	}
	if !slices.ContainsFunc(strings.FieldsFunc(value, func(c rune) bool { return c == '-' || c == '_' || c == '.' }), mixed) {
		return false
	}
	count := map[rune]float64{}
	for _, c := range value {
		count[c]++
	}
	bits, n := 0.0, float64(utf8.RuneCountInString(value))
	for _, c := range count {
		bits -= c / n * math.Log2(c/n)
	}
	return bits >= looseBits
}

// carries reports whether text has a code as a word of its own, also
// when a space or a hyphen stands between its digits.
func carries(text, code string) bool {
	if code == "" {
		return false
	}
	var joined strings.Builder
	runes := []rune(text)
	for i, c := range runes {
		if (c == ' ' || c == '-') && i > 0 && i+1 < len(runes) && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]) {
			continue
		}
		joined.WriteRune(c)
	}
	for _, in := range []string{text, joined.String()} {
		for from := 0; ; {
			at := strings.Index(in[from:], code)
			if at < 0 {
				break
			}
			at += from
			before, _ := utf8.DecodeLastRuneInString(in[:at])
			after, _ := utf8.DecodeRuneInString(in[at+len(code):])
			if !unicode.IsLetter(before) && !unicode.IsDigit(before) && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
				return true
			}
			from = at + len(code)
		}
	}
	return false
}

// withFound adds what a message holds to why it waits, and makes one wait
// that the rule of the inbox would let out.
func withFound(reason, found string) string {
	switch {
	case found == "":
		return reason
	case reason == "":
		return "This message has " + found + ", so a person decides"
	}
	return sentences(reason, "This message has "+found)
}

func sentences(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ". ")
}

// stranger answers which recipient the rule for answers and trusted
// recipients stops, and why, or "". An answer to a verified sender whose
// domain looks like a trusted one is stopped too.
func stranger(inbox store.Inbox, replied *store.Message, recipients []string) string {
	for _, r := range recipients {
		if inbox.Trusts(r) {
			continue
		}
		like := lookalike(r, inbox.Trusted)
		switch {
		case replied == nil:
			return "This starts a conversation with " + r + ", who is not on the trusted list" + resembles(r, like)
		case replied.Direction != store.Inbound || r != replied.From:
			return r + " did not write the message this answers and is not on the trusted list" + resembles(r, like)
		case replied.Authentication.Result != "pass":
			return r + " may not have written the message this answers: its sender could not be verified"
		case like != "":
			return r + " wrote the message this answers and is not on the trusted list" + resembles(r, like)
		}
	}
	return ""
}
