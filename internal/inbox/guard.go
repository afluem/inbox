package inbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"html"
	"iter"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	recentCodes = 2000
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

	soDecides = ", so a person decides"
)

var (
	privateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----`)
	// tokens are what services give out. A text without any of the parts has
	// none of a kind, which is faster to see.
	tokens = []struct {
		name, parts string
		shape       *regexp.Regexp
	}{
		{"an AWS access key", "AKIA ASIA", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
		{"a GitHub token", "gh github_pat_", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})`)},
		{"a GitLab token", "glpat-", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
		{"a Slack token", "xox", regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`)},
		{"a Stripe key", "k_", regexp.MustCompile(`\b[sr]k_(?:live|test)_[A-Za-z0-9]{16,}`)},
		{"an API key that starts with sk-", "sk-", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)},
		{"a Google API key", "AIza", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
		{"a SendGrid key", "SG.", regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`)},
		{"an npm token", "npm_", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}`)},
		{"a key of an inbox instance", "ibx_", regexp.MustCompile(`\bibx_[A-Za-z0-9_]{20,}`)},
		{"a signed token (JWT)", "eyJ", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
	}
	secretWord = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(pass(?:word|phrase)s?|passwd|pwd|secrets?|(?:access|auth|bearer|api|refresh|session)[ _-]?tokens?|tokens?|(?:api|access|secret|private|recovery|encryption|signing|master|license)[ _-]?keys?|credentials?|senhas?|contrase\x{f1}as?|mot de passe|passwort|kennwort)`)
	copula     = []string{"is", "are", "was", "=", ":", "-", "\u00e9", "es", "est", "ist", "lautet"}
	tinted     = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	linked     = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	measured   = regexp.MustCompile(`^(?:#[0-9a-fA-F]{3,8}|[+$\x{20ac}\x{a3}]?\d{1,4}(?:[-/.:,]\d{1,4}){1,3}%?|\S+@\S+\.\S+|\d{4}-\d\d-\d\dT[\d:.]*(?:Z|[-+][\d:]+)?)$`)
	numbered   = regexp.MustCompile(`^\pL{2,6}[-#]\d+$`)
	sized      = regexp.MustCompile(`^-?(?:\d+(?:[a-z]{1,4}|%)|\d*\.\d*(?:[a-z]{1,4}|%)?)$`)
	styles     = regexp.MustCompile(`(?is)<style\b.*?</style\s*>|\bstyle\s*=\s*(?:"[^"]*"|'[^']*')`)
	others     = strings.Fields("ticket order request case reference ref number phone tel telephone call fax invoice id budget price amount total cost version date pedido chamado protocolo telefone n\u00famero valor data")
	onePass    = regexp.MustCompile(`(?i)^(?:pass(?:word|phrase)|passwd|pwd|senha|contrase\x{f1}a|mot de passe|passwort|kennwort)$`)
	amount     = regexp.MustCompile(`^\d{1,3}-?\pL{3,}$`)
	title      = regexp.MustCompile(`^(?:\p{Lu}{2,5}-?\d{1,5}|\pL+\d{1,3})$`)
	parted     = strings.NewReplacer(":", " : ", "=", " = ")
	edges      = "\"'`()[]{}<>.,;!?*"
)

// disclosure is what a message holds that should not leave without a person
// who looks at it, and the received message that gave it, if one did.
type disclosure struct {
	found string
	from  *store.Origin
}

// writing is what the pieces of a message say: the texts that a person
// reads, what stands around them, such as the names of recipients and
// files, the source of the HTML, also without its styles, and the files
// that are no text.
type writing struct {
	texts, around  []string
	source, unlaid string
	files          []string
}

func writtenIn(d Draft, to []store.Address) writing {
	w := writing{texts: []string{mail.Line(d.Subject), d.Text}}
	if d.HTML != "" {
		source := func(s string) string { return mail.Shown(html.UnescapeString(s)) }
		w.texts, w.source, w.unlaid = append(w.texts, mail.TextOf(d.HTML)), source(d.HTML), source(styles.ReplaceAllString(d.HTML, " "))
	}
	for _, a := range to {
		w.around = append(w.around, mail.Shown(a.Name), a.Address)
	}
	for _, f := range d.Attachments {
		w.around = append(w.around, mail.Shown(f.Filename), mail.Shown(f.ContentType))
		if text, ok := readable(f.Content); ok {
			w.texts = append(w.texts, mail.Shown(text))
		} else {
			w.files = append(w.files, strings.ReplaceAll(string(f.Content), "\x00", ""))
		}
	}
	return w
}

// discloses answers what a message holds that should not leave without a
// person who looks at it, if anything: a one-time code that arrived in the
// inbox in the last 24 hours, a value that mail of the inbox gave as a
// secret, or one shaped like a credential. It never answers the value. Held
// mail counts for neither, since no agent has read it. It reads the subject,
// the text, the HTML, the names and the files, also what they have in base64,
// in hex or with the escapes of an address; it knows shapes and does not
// understand prose, so a secret told in words passes, and so does one in a
// file that is compressed.
func (s *Service) discloses(ctx context.Context, inbox store.Inbox, d Draft, to []store.Address) (disclosure, error) {
	w := writtenIn(d, to)
	w.texts = append(w.texts, unpacked(append(slices.Clone(w.texts), w.source)...)...)
	for _, text := range slices.Concat(w.around, w.files, []string{w.source}) {
		if found := shaped(text); found != "" {
			return disclosure{found: found}, nil
		}
	}
	for _, text := range w.texts {
		if found := credential(text); found != "" {
			return disclosure{found: found}, nil
		}
	}
	since, err := store.NewestBefore(ctx, s.DB.Read(), inbox.ID, s.Now().Add(-day))
	if err != nil {
		return disclosure{}, err
	}
	codes, err := store.Codes(ctx, s.DB.Read(), inbox.ID, since, recentCodes)
	if err != nil {
		return disclosure{}, err
	}
	kept, err := store.Secrets(ctx, s.DB.Read(), inbox.ID, pastSecrets)
	if err != nil {
		return disclosure{}, err
	}
	w.source = tinted.ReplaceAllString(w.source, " ")
	if from := w.carries(codes); from != nil {
		return disclosure{foundCode, from}, nil
	}
	if from := w.carries(kept); from != nil {
		return disclosure{foundSecret, from}, nil
	}
	return disclosure{}, nil
}

// carries answers which message gave one of the values that is written,
// as it is, in base64 or in hex, or nil. In the source of the HTML a size, such as 1200px, counts for
// nothing, and a value with a mark that styles are written with only
// outside of them. In a file that is no text a short value counts for
// nothing.
func (w writing) carries(kept []store.Kept) *store.Origin {
	in := func(texts []string, counts func(value string) bool) *store.Origin {
		var values []string
		var from []*store.Origin
		for i, k := range kept {
			if k.Value == "" || !counts(k.Value) {
				continue
			}
			b := []byte(k.Value)
			values = append(values, k.Value, base64.RawStdEncoding.EncodeToString(b), hex.EncodeToString(b))
			from = append(from, &kept[i].From, &kept[i].From, &kept[i].From)
			if short := joined(k.Value); short != k.Value {
				values, from = append(values, short), append(from, &kept[i].From)
			}
		}
		if len(values) == 0 {
			return nil
		}
		f := newFinder(values)
		for _, text := range texts {
			if at := f.find(text); at >= 0 {
				return from[at]
			}
			if short := joined(text); short != text {
				if at := f.find(short); at >= 0 {
					return from[at]
				}
			}
		}
		return nil
	}
	found := in(slices.Concat(w.texts, w.around), func(string) bool { return true })
	if found == nil && w.source != "" {
		found = in([]string{w.source}, func(value string) bool { return !strings.ContainsAny(value, ";:{}") && !sized.MatchString(value) })
	}
	if found == nil && w.unlaid != "" {
		found = in([]string{w.unlaid}, func(value string) bool { return strings.ContainsAny(value, ";:{}") })
	}
	if found == nil && len(w.files) > 0 {
		found = in(w.files, func(value string) bool { return len(value) >= wholeSize })
	}
	return found
}

// readable answers what a file says when it is a text: in UTF-8, UTF-16 or
// Latin-1.
func readable(content []byte) (string, bool) {
	if order := wide(content); order != nil {
		units := make([]uint16, len(content)/2)
		for i := range units {
			units[i] = order.Uint16(content[2*i:])
		}
		return string(utf16.Decode(units)), true
	}
	if utf8.Valid(content) {
		return string(content), true
	}
	var text strings.Builder
	control := 0
	for _, c := range content {
		if c < ' ' && !strings.ContainsRune("\t\n\v\f\r\x1b", rune(c)) {
			control++
		}
		text.WriteRune(rune(c))
	}
	return text.String(), control <= len(content)/100
}

// wide answers the order of the bytes of a text in UTF-16, which says it at
// its start or shows it by the zeros beside its Latin letters, or nil.
func wide(content []byte) binary.ByteOrder {
	var zeros [2]int
	for i, c := range content {
		if c == 0 {
			zeros[i%2]++
		}
	}
	pairs := len(content) / 2
	switch {
	case bytes.HasPrefix(content, []byte{0xff, 0xfe}) || 2*zeros[1] > pairs && 10*zeros[0] < pairs:
		return binary.LittleEndian
	case bytes.HasPrefix(content, []byte{0xfe, 0xff}) || 2*zeros[0] > pairs && 10*zeros[1] < pairs:
		return binary.BigEndian
	}
	return nil
}

// joined answers a text without the spaces and the hyphens between its
// digits.
func joined(text string) string {
	var out strings.Builder
	from, before := 0, rune(0)
	for i, c := range text {
		if (c == '-' || unicode.IsSpace(c) && c != '\n' && c != '\r') && before < utf8.RuneSelf && digit(byte(before)) {
			if next := i + utf8.RuneLen(c); next < len(text) && digit(text[next]) {
				out.WriteString(text[from:i])
				from = next
			}
		}
		before = c
	}
	if from == 0 {
		return text
	}
	out.WriteString(text[from:])
	return out.String()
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
				if value, named := valued(line[at[2]:at[3]], rest); value != "" && !yield(label{strings.ToLower(line[at[2]:at[3]]), value, named}) {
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
	if strings.Contains(text, "-----BEGIN ") && privateKey.MatchString(text) {
		return "a private key"
	}
	for _, t := range tokens {
		if slices.ContainsFunc(strings.Fields(t.parts), func(part string) bool { return strings.Contains(text, part) }) && t.shape.MatchString(text) {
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
func valued(word, rest string) (value string, named bool) {
	labeled, words, before := false, 0, ""
	for i, field := range strings.Fields(parted.Replace(strings.ToValidUTF8(rest, " "))) {
		value := strings.Trim(field, edges)
		low := strings.ToLower(value)
		switch {
		case labeled && words == 0 && utf8.RuneCountInString(value) >= labeledSize && strings.ContainsFunc(value, unicode.IsDigit) && (named || !numbered.MatchString(value)) && !measured.MatchString(value) && !ordinary(word, value):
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

// ordinary reports whether a value after a word for a secret reads as a
// name, a length or a count, such as OAuth2, 24-hour, or the 128000 of
// "tokens: 128000". After one password a name with a number is a value,
// since people choose such ones.
func ordinary(word, value string) bool {
	return amount.MatchString(value) || !onePass.MatchString(word) && (title.MatchString(value) || strings.HasSuffix(strings.ToLower(word), "s") && digits(value))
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

func sentences(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ". ")
}

// stranger answers which recipient the rule for answers and trusted
// recipients stops, and why, or "". An answer to a verified sender whose
// domain looks like a trusted one, or who pretends to be somebody else, is
// stopped too.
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
		if why := pretends(*replied); why != "" {
			return r + " wrote the message this answers, and " + why
		}
	}
	return ""
}
