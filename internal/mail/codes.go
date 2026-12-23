package mail

import (
	"regexp"
	"slices"
	"strings"
)

var (
	codeWord  = regexp.MustCompile(`(?i)\b(?:codes?|c[oó]digos?|otp|one[- ]time|passcode|pin|2fa|verification|verifica[cç][aã]o|verificaci[oó]n|confirm\w*|authenti\w+|token|senha|clave|einmalcode|best[aä]tigungscode)\b`)
	candidate = regexp.MustCompile(`[A-Za-z0-9]+(?:[- ][A-Za-z0-9]+)*`)
	digits    = regexp.MustCompile(`^(?:\d{4,8}|\d{3}[- ]\d{3})$`)
	mixed     = regexp.MustCompile(`^(?:[A-Z0-9]{5,8}|[A-Z0-9]{2,4}-[A-Z0-9]{3,5})$`)
	prefixed  = regexp.MustCompile(`^[A-Z]-(\d{4,8})$`)
	standing  = regexp.MustCompile(`^((?:[A-Z0-9]{1,4}-)?[A-Z0-9]{3,8}|\d{3} \d{3})(?:\W*$|[^\p{L}\p{N}]+\p{Ll})`)
	year      = regexp.MustCompile(`^(?:19|20)\d\d$`)
	filed     = regexp.MustCompile(`(?i)^(?:orders?|invoices?|bookings?|reservations?|tickets?|rooms?|pedidos?|encomendas?|faturas?|facturas?|reservas?|bestellung|buchung|rechnung|zimmer|commande|facture)$`)
	number    = regexp.MustCompile(`(?i)^(?:no|nr|number|número|numero|nummer|numéro)$`)
)

const maxCodes = 5

// Codes answers what looks like a one-time code in a message, the best
// candidate first: digits or capitals near a word such as code or OTP.
func Codes(subject, text string) []string {
	var out []string
	add := func(line string, alone bool) {
		for _, c := range inLine(line, alone) {
			if !slices.Contains(out, c) && len(out) < maxCodes {
				out = append(out, c)
			}
		}
	}
	if codeWord.MatchString(subject) {
		add(subject, false)
	}
	near := 0
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		named := codeWord.MatchString(line)
		if named {
			near = 3
		}
		if near > 0 {
			near--
			if len(line) <= 400 {
				add(line, !named)
			}
		}
	}
	return out
}

// inLine answers the candidates of a line. One that does not name a code
// has to start with it, and a street that starts with a number is none.
func inLine(line string, alone bool) []string {
	var out []string
	line = strings.TrimLeft(inText.ReplaceAllString(line, " "), "> *")
	if alone {
		if m := standing.FindStringSubmatch(line); m != nil {
			return inPhrase(m[1])
		}
		return nil
	}
	for _, at := range candidate.FindAllStringIndex(line, -1) {
		if at[0] > 0 && strings.ContainsRune("$#/.,@_&=+", rune(line[at[0]-1])) {
			continue
		}
		if at[1]+1 < len(line) && strings.ContainsRune(",.:/@", rune(line[at[1]])) && line[at[1]+1] != ' ' {
			continue
		}
		out = append(out, inPhrase(line[at[0]:at[1]])...)
	}
	return out
}

func inPhrase(phrase string) []string {
	var out []string
	words := strings.Split(phrase, " ")
	for i := 0; i < len(words); i++ {
		word := words[i]
		if named(words[:i]) {
			continue
		}
		if i+1 < len(words) && len(word) == 3 && digits.MatchString(word+" "+words[i+1]) {
			out = append(out, word+words[i+1])
			i++
			continue
		}
		switch g := prefixed.FindStringSubmatch(word); {
		case g != nil:
			out = append(out, g[1])
		case digits.MatchString(word) && !year.MatchString(word):
			out = append(out, strings.ReplaceAll(word, "-", ""))
		case mixed.MatchString(word) && strings.ContainsAny(word, "0123456789") && strings.ContainsAny(word, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"):
			out = append(out, word)
		}
	}
	return out
}

// named reports whether what follows words is the number of an order or
// the like, which no one asks for as a code.
func named(words []string) bool {
	if n := len(words); n > 0 && number.MatchString(words[n-1]) {
		words = words[:n-1]
	}
	return len(words) > 0 && filed.MatchString(words[len(words)-1])
}

var quoteIntro = regexp.MustCompile(`(?i)^(?:(?:on|em|el|le|am|il|op)\b.{5,200}\b(?:wrote|escreveu|escribió|a écrit|schrieb|ha scritto|schreef)\s*:|-{2,}\s*(?:original message|mensagem original|forwarded message)\s*-{2,})$`)

// WithoutQuote answers text up to the earlier messages quoted below it.
func WithoutQuote(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		two := line
		if i+1 < len(lines) {
			two += " " + strings.TrimSpace(lines[i+1])
		}
		if quoteIntro.MatchString(line) || quoteIntro.MatchString(two) {
			if kept := strings.TrimSpace(strings.Join(lines[:i], "\n")); kept != "" {
				return kept
			}
			return text
		}
	}
	end := len(lines)
	for end > 0 {
		line := strings.TrimSpace(lines[end-1])
		if line != "" && !strings.HasPrefix(line, ">") {
			break
		}
		end--
	}
	if end == 0 {
		return text
	}
	return strings.TrimSpace(strings.Join(lines[:end], "\n"))
}
