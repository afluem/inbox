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
	filed     = regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}\p{N}])(?:` + filedWords + `)|` + filedUnspaced + `)` + labeled(numberWords+`|`+codeNouns))
	confirmed = regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}\p{N}])(?:` + confirmedWords + `)|` + confirmedUnspaced + `)` + labeled(numberWords))
	coded     = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:` + codeNouns + `)(?:[^\p{L}\p{N}]|$)`)
	compound  = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:` + codeNouns + `)(?:\s+(?:d[aeo]s?|del|du|di|of|for))?(?:\s+(?:la|el|le|the|an?|o))?\s*$`)
	priced    = regexp.MustCompile(`(?i)(?:[\x{20ac}\x{a3}\x{a5}]|(?:^|[^\p{L}])(?:eur|usd|gbp|brl|jpy|chf|r\$))\s*$`)
	counted   = regexp.MustCompile(`(?i)^\s*(?:[\x{20ac}\x{a3}\x{a5}%]|\x{5186}|\x{540d}|\x{4eba}|\x{6cca}|\x{53f7}\x{5ba4}|\x{30e6}\x{30fc}\x{30ed}|\x{64a}\x{648}\x{631}\x{648}|\x{62f}\x{648}\x{644}\x{627}\x{631}|\x{631}\x{64a}\x{627}\x{644}|\x{62f}\x{631}\x{647}\x{645}|\x{644}\x{64a}\x{627}\x{644}|\x{644}\x{64a}\x{644}\x{629}|(?:eur|usd|gbp|brl|jpy|chf|euros?|dollars?|d[o\x{f3}]lares|reais|pounds?|yen|nights?|noites?|nuits?|n[a\x{e4}]chte?|guests?|people|persons?|pessoas?|personnes?|personen|h[o\x{f3}]spedes|hu[e\x{e9}]spedes|adults?|adultos?)(?:[^\p{L}]|$))`)
)

const (
	filedWords        = `orders?|invoices?|bookings?|reservations?|tickets?|rooms?|suites?|references?|refs?|locators?|pnr|itinerar(?:y|ies)|trips?|flights?|trains?|tracking|parcels?|shipments?|receipts?|tables?|part(?:y|ies)(?:\s+of)?|pedidos?|encomendas?|faturas?|facturas?|reservas?|bilhetes?|billetes?|boletos?|quartos?|habitaci[o\x{f3}]n(?:es)?|refer[e\x{ea}]ncias?|localizador(?:es)?|recibos?|mesas?|voos?|vuelos?|commande(?:s)?|factures?|r[e\x{e9}]servations?|billets?|cham(?:bre)s?|r[e\x{e9}]f[e\x{e9}]rences?|dossiers?|vols?|bestellung|buchung|rechnung|reservierung|zimmer|referenz|tisch|flug|(?:bestell|buchungs|rechnungs|reservierungs|zimmer|ticket|referenz|vorgangs|auftrags|flug|sendungs)(?:nummer|nr|code|referenz)|best[a\x{e4}]tigungs(?:nummer|nr)`
	filedUnspaced     = `\x{4e88}\x{7d04}|\x{6ce8}\x{6587}|\x{8acb}\x{6c42}\x{66f8}?|\x{90e8}\x{5c4b}|\x{30c1}\x{30b1}\x{30c3}\x{30c8}|\x{53d7}\x{4ed8}|(?:\x{627}\x{644})?(?:\x{62d}\x{62c}\x{632}|\x{62d}\x{62c}\x{648}\x{632}\x{627}\x{62a}|\x{637}\x{644}\x{628}|\x{641}\x{627}\x{62a}\x{648}\x{631}\x{629}|\x{62a}\x{630}\x{643}\x{631}\x{629}|\x{63a}\x{631}\x{641}\x{629}|\x{645}\x{631}\x{62c}\x{639})`
	confirmedWords    = `confirmations?|confirma[c\x{e7}][a\x{e3}]o|confirma[c\x{e7}][o\x{f5}]es|confirmaci[o\x{f3}]n|best[a\x{e4}]tigung`
	confirmedUnspaced = `\x{78ba}\x{8a8d}|(?:\x{627}\x{644})?\x{62a}\x{623}\x{643}\x{64a}\x{62f}`
	numberWords       = `numbers?|nos?|nr|num|n[\x{ba}o\x{b0}]|n\.[\x{ba}o\x{b0}]|n\x{fa}m|n\x{fa}mero|numero|nummer|num\x{e9}ro|id|\x{631}\x{642}\x{645}|\x{756a}\x{53f7}`
	codeNouns         = `codes?|c[o\x{f3}]digos?|pin|otp|passcode|token|senha|clave|einmalcode|kode|\x{631}\x{645}\x{632}|\x{643}\x{648}\x{62f}|\x{30b3}\x{30fc}\x{30c9}`
)

// Words for a code in Japanese and Arabic, which stand in a line without
// a space or with a prefix, so no word boundary finds them.
var codeUnspaced = []string{"\u30b3\u30fc\u30c9", "\u8a8d\u8a3c", "\u6697\u8a3c", "\u30ef\u30f3\u30bf\u30a4\u30e0", "\u0631\u0645\u0632", "\u0643\u0648\u062f", "\u062a\u062d\u0642\u0642", "\u0644\u0645\u0631\u0629 \u0648\u0627\u062d\u062f\u0629", "\u0627\u0644\u0631\u0642\u0645 \u0627\u0644\u0633\u0631\u064a"}

// names reports whether a line has a word for a code.
func names(line string) bool {
	return codeWord.MatchString(line) || slices.ContainsFunc(codeUnspaced, func(word string) bool { return strings.Contains(line, word) })
}

func labeled(labels string) string {
	return `(?:[\s:#]*(?:` + labels + `)\.?)*(?:\s*(?:is|are|was|\x{e9}|es|est|ist|lautet|\x{306f}|\x{647}\x{648}))?[\s:#\x{ff1a}=-]*$`
}

const maxCodes = 5

// Codes answers what looks like a one-time code in a message, the best
// candidate first: digits or capitals near a word such as code or OTP.
func Codes(subject, text string) []string {
	var out []string
	add := func(line, above string, alone bool) {
		for _, c := range inLine(line, above, alone) {
			if !slices.Contains(out, c) && len(out) < maxCodes {
				out = append(out, c)
			}
		}
	}
	if names(subject) {
		add(subject, "", false)
	}
	near, above := 0, ""
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		named := names(line)
		if named {
			near = 3
		}
		if near > 0 {
			near--
			if len(line) <= 400 {
				add(line, above, !named)
			}
		}
		if above = line; len(line) > 400 {
			above = ""
		}
	}
	return out
}

// inLine answers the candidates of a line. One that does not name a code
// has to start with it, and a street that starts with a number is none.
// What stands above it says what such a line is the number of.
func inLine(line, above string, alone bool) []string {
	var out []string
	line = strings.TrimLeft(inText.ReplaceAllString(line, " "), "> *")
	if alone {
		if m := standing.FindStringSubmatch(line); m != nil {
			return inPhrase(above+" ", m[1], line[len(m[1]):])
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
		out = append(out, inPhrase(line[:at[0]], line[at[0]:at[1]], line[at[1]:])...)
	}
	return out
}

func inPhrase(before, phrase, after string) []string {
	var out []string
	words := strings.Split(phrase, " ")
	end := 0
	for i := 0; i < len(words); i++ {
		word, start := words[i], end
		end = min(start+len(word)+1, len(phrase))
		if named(before + phrase[:start]) {
			continue
		}
		if i+1 < len(words) && len(word) == 3 && digits.MatchString(word+" "+words[i+1]) {
			out = append(out, word+words[i+1])
			end = min(end+len(words[i+1])+1, len(phrase))
			i++
			continue
		}
		if priced.MatchString(before+phrase[:start]) || counted.MatchString(phrase[start+len(word):]+after) {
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

// named reports whether what follows before is the number of an order, a
// booking or the like, which no one asks for as a code. A confirmation
// has a number and a code, and only the number is one; a sentence that
// names a code before the order, as in "the code to confirm your order",
// is about the code.
func named(before string) bool {
	for _, re := range []*regexp.Regexp{filed, confirmed} {
		at := re.FindStringIndex(before)
		if at == nil {
			continue
		}
		clause := before[:at[0]]
		if cut := strings.LastIndexAny(clause, ".!?;\u3002"); cut >= 0 {
			clause = clause[cut:]
		}
		if !coded.MatchString(clause) || re == filed && compound.MatchString(clause) {
			return true
		}
	}
	return false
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
