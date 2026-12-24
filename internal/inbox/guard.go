package inbox

import (
	"context"
	"html"
	"iter"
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
	longestSize = 200
	keptSecrets = 20
	pastSecrets = 2000
	looseBits   = 3
	afterWord   = 80
	fillers     = 5

	foundCode   = "a one-time code that arrived in this inbox in the last 24 hours"
	foundSecret = "a value that arrived in this inbox as a password, a key or another secret"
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
	measured   = regexp.MustCompile(`^(?:#[0-9a-fA-F]{3,8}|[+$\x{20ac}\x{a3}]?\d{1,4}(?:[-/.:,]\d{1,4}){1,3}%?|\S+@\S+\.\S+)$`)
	numbered   = regexp.MustCompile(`^\pL{2,6}[-#]\d+$`)
	layout     = regexp.MustCompile(`[;:{}]|^[-.\d]+[a-z%]*$`)
	others     = strings.Fields("ticket order request case reference ref number phone tel telephone call fax invoice id budget price amount total cost version date pedido chamado protocolo telefone n\u00famero valor data")
	parted     = strings.NewReplacer(":", " : ", "=", " = ")
	edges      = "\"'`()[]{}<>.,;!?*"
)

// disclosure is what a message holds that should not leave without a person
// who looks at it, and the received message that gave it, if one did.
type disclosure struct {
	found string
	from  *store.Origin
}

// discloses answers what a message holds that should not leave without a
// person who looks at it, if anything: a one-time code that arrived in the
// inbox in the last 24 hours, a value that mail of the inbox gave as a
// secret, or one shaped like a credential. It never answers the value. Held
// mail counts for neither, since no agent has read it. It reads the subject,
// the text, the HTML and the files that are text; it knows shapes and does
// not understand prose, so a secret told in words passes.
func (s *Service) discloses(ctx context.Context, inbox store.Inbox, d Draft) (disclosure, error) {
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
		return disclosure{found: found}, nil
	}
	for _, text := range texts {
		if found := credential(text); found != "" {
			return disclosure{found: found}, nil
		}
	}
	content := writtenIn(texts...)
	written := slices.Concat(content, writtenIn(tinted.ReplaceAllString(html.UnescapeString(d.HTML), " ")))
	since, err := store.NewestBefore(ctx, s.DB.Read(), inbox.ID, s.Now().Add(-day))
	if err != nil {
		return disclosure{}, err
	}
	recent, err := store.ListMessages(ctx, s.DB.Read(), store.Filter{Inboxes: []string{inbox.ID}, Direction: store.Inbound, Status: store.Received, After: since, Limit: recentCodes})
	if err != nil {
		return disclosure{}, err
	}
	for _, m := range recent {
		if slices.ContainsFunc(m.Codes, written.carries) {
			return disclosure{foundCode, &store.Origin{ID: m.ID, ThreadID: m.ThreadID}}, nil
		}
	}
	kept, err := store.Secrets(ctx, s.DB.Read(), inbox.ID, pastSecrets)
	if err != nil {
		return disclosure{}, err
	}
	for _, k := range kept {
		in := written
		if layout.MatchString(k.Value) {
			in = content
		}
		if in.carries(k.Value) {
			return disclosure{foundSecret, &k.From}, nil
		}
	}
	return disclosure{}, nil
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
	for found := range labeled(text) {
		return "what looks like a secret, after the words \"" + found.word + "\""
	}
	return ""
}

// label is a value that stands after a word for a secret. It is named when
// nothing but "is", a colon or the like stands between them.
type label struct {
	word, value string
	named       bool
}

// labeled goes through the values that stand after a word for a secret in
// a text. A word that ends its line is followed by the next line that has
// something. After each word it looks at no more than what can hold its
// value, so that the work grows with the length of the text and no faster.
func labeled(text string) iter.Seq[label] {
	return func(yield func(label) bool) {
		lines := strings.Split(linked.ReplaceAllString(text, " "), "\n")
		for i, line := range lines {
			for _, at := range secretWord.FindAllStringSubmatchIndex(line, -1) {
				rest := first(line[at[3]:])
				if len(rest) == len(line)-at[3] && strings.Trim(rest, edges+" \t\r:=-") == "" {
					for _, next := range lines[i+1:] {
						if strings.TrimSpace(next) != "" {
							rest = first(rest + " " + next[:min(len(next), afterWord+longestSize)])
							break
						}
					}
				}
				if value, named := valued(rest); value != "" && !yield(label{strings.ToLower(line[at[2]:at[3]]), value, named}) {
					return
				}
			}
		}
	}
}

// first answers the start of what follows a word: afterWord characters,
// and the rest of the word that they end in.
func first(rest string) string {
	if len(rest) <= afterWord {
		return rest
	}
	last := rest[afterWord:min(len(rest), afterWord+longestSize)]
	if end := strings.IndexAny(last, " \t\r"); end >= 0 {
		last = last[:end]
	}
	return rest[:afterWord+len(last)]
}

// secrets answers the values that a received message gives as secrets. Its
// one-time codes are looked for on their own, for a day, so one of them is
// kept only when the message calls it a password or the like.
func secrets(m mail.Message) []string {
	var list []string
	for found := range labeled(m.Subject + "\n" + m.Text) {
		if len(found.value) <= longestSize && (found.named || !slices.Contains(m.Codes, found.value)) && !slices.Contains(list, found.value) {
			if list = append(list, found.value); len(list) == keptSecrets {
				break
			}
		}
	}
	return list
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

// valued answers the secret that follows a word for one, or "". A value is
// labeled when it comes right after "is", a colon or the like, which stands
// within fillers words of the word for the secret and does not follow a
// word for something else, such as a ticket or a telephone. It is named
// when no other word stands between.
func valued(rest string) (value string, named bool) {
	labeled, words, before := false, 0, ""
	for i, field := range strings.Fields(parted.Replace(strings.ToValidUTF8(rest, " "))) {
		value := strings.Trim(field, edges)
		low := strings.ToLower(value)
		switch {
		case labeled && words == 0 && utf8.RuneCountInString(value) >= labeledSize && strings.ContainsFunc(value, unicode.IsDigit) && (named || !numbered.MatchString(value)) && !measured.MatchString(value):
			return value, named
		case utf8.RuneCountInString(value) >= looseSize && random(value) && !measured.MatchString(value):
			return value, false
		}
		switch {
		case slices.Contains(copula, field) || slices.Contains(copula, low):
			if !slices.Contains(others, before) {
				named = i == 0 || named && words == 0
				labeled, words = labeled || i < fillers, 0
			}
		case labeled:
			words++
		}
		before = low
	}
	return "", false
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

// writing is what a message says, each text also without the spaces and
// the hyphens between its digits.
type writing []string

func writtenIn(texts ...string) writing {
	var w writing
	for _, text := range texts {
		var joined strings.Builder
		runes := []rune(text)
		for i, c := range runes {
			if (c == ' ' || c == '-') && i > 0 && i+1 < len(runes) && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]) {
				continue
			}
			joined.WriteRune(c)
		}
		if w = append(w, text); joined.Len() < len(text) {
			w = append(w, joined.String())
		}
	}
	return w
}

// carries reports whether what is written has a value as a word of its own.
func (w writing) carries(value string) bool {
	if value == "" {
		return false
	}
	for _, in := range w {
		for from := 0; ; {
			at := strings.Index(in[from:], value)
			if at < 0 {
				break
			}
			at += from
			before, _ := utf8.DecodeLastRuneInString(in[:at])
			after, _ := utf8.DecodeRuneInString(in[at+len(value):])
			if !unicode.IsLetter(before) && !unicode.IsDigit(before) && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
				return true
			}
			from = at + len(value)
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
