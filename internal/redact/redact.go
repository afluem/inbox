// Package redact masks parts of a text before an agent reads it: card
// numbers, IBANs, phone numbers, one-time codes and the words a person
// lists. Every kind is found in one pass over the text, in time that grows
// with its length and not faster, and a person writes no regular
// expression.
package redact

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Kinds of content. Custom is what the patterns of a person match.
const (
	Card   = "card"
	IBAN   = "iban"
	Phone  = "phone"
	Code   = "code"
	Custom = "custom"
)

// Kinds are the kinds a person turns on, in the order a message names
// them.
var Kinds = []string{Card, IBAN, Phone, Code}

// Limits of the patterns of an inbox.
const (
	MaxPatterns      = 50
	MaxPatternLength = 100
	minLiteral       = 3
	maxWildcards     = 4
)

var labels = map[string]string{
	Card: "[card number removed]", IBAN: "[IBAN removed]", Phone: "[phone number removed]", Code: "[code removed]", Custom: "[text removed]",
}

// Label answers what stands in a text for a masked part of a kind.
func Label(kind string) string { return labels[kind] }

// Pattern answers a pattern as it is stored, or what is wrong with it. It
// is a word or a phrase, with * for any characters that are not spaces.
func Pattern(p string) (string, error) {
	p = strings.Join(strings.Fields(p), " ")
	for strings.Contains(p, "**") {
		p = strings.ReplaceAll(p, "**", "*")
	}
	literal := len(p) - strings.Count(p, "*")
	switch {
	case !utf8.ValidString(p) || len(p) > MaxPatternLength:
		return p, errors.New("a pattern has at most 100 characters")
	case literal < minLiteral:
		return p, errors.New("a pattern has at least 3 characters beside its *")
	case strings.Count(p, "*") > maxWildcards:
		return p, errors.New("a pattern has at most 4 *")
	}
	return p, nil
}

type span struct {
	from, to int
	kind     string
}

// Masker masks the kinds and the patterns of one inbox.
type Masker struct {
	kinds    []string
	patterns [][]string
	open     []bool
	closed   []bool
}

// New answers a masker for kinds and patterns that Pattern accepted.
func New(kinds, patterns []string) Masker {
	m := Masker{kinds: kinds}
	for _, p := range patterns {
		parts := strings.Split(fold(p), "*")
		m.open, m.closed = append(m.open, parts[0] == ""), append(m.closed, parts[len(parts)-1] == "")
		m.patterns = append(m.patterns, slices.DeleteFunc(parts, func(s string) bool { return s == "" }))
	}
	return m
}

// Has reports whether the masker masks a kind.
func (m Masker) Has(kind string) bool { return slices.Contains(m.kinds, kind) }

// Mask answers text with every match replaced by its label, and the kinds
// it replaced in the order of Kinds, Custom last. Codes are the one-time
// codes of the message, masked wherever they stand when the kind is on
// and the caller passes them.
func (m Masker) Mask(text string, codes []string) (string, []string) {
	var found [][]span
	if m.Has(Card) || m.Has(Phone) {
		cards, phones := numbers(text, m.Has(Card), m.Has(Phone))
		found = append(found, cards, phones)
	}
	if m.Has(IBAN) {
		found = append(found, ibans(text))
	}
	folded := ""
	if len(m.patterns) > 0 || (m.Has(Code) && len(codes) > 0) {
		folded = fold(text)
	}
	if m.Has(Code) {
		for _, c := range codes {
			found = append(found, code(folded, fold(c))...)
		}
	}
	for i, parts := range m.patterns {
		found = append(found, words(folded, parts, m.open[i], m.closed[i]))
	}
	var b strings.Builder
	var kinds []string
	at := 0
	for {
		next := -1
		for i, list := range found {
			for len(list) > 0 && list[0].from < at {
				list = list[1:]
			}
			found[i] = list
			if len(list) > 0 && (next < 0 || list[0].from < found[next][0].from) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		s := found[next][0]
		b.WriteString(text[at:s.from])
		b.WriteString(labels[s.kind])
		at = s.to
		if !slices.Contains(kinds, s.kind) {
			kinds = append(kinds, s.kind)
		}
	}
	if kinds == nil {
		return text, nil
	}
	b.WriteString(text[at:])
	order := append(slices.Clone(Kinds), Custom)
	slices.SortFunc(kinds, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
	return b.String(), kinds
}

// fold answers s with its ASCII capitals in lower case, byte for byte.
func fold(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= utf8.RuneSelf }

func space(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// group is a run of digits in a text.
type group struct{ from, to int }

// numbers finds card numbers and phone numbers. It reads the text as runs
// of digit groups with one space or hyphen between them, and looks in each
// run for a card number first.
func numbers(text string, cards, phones bool) (card, phone []span) {
	var run []group
	for i := 0; i < len(text); {
		if !digit(text[i]) {
			i++
			continue
		}
		start := i
		run = run[:0]
		for {
			from := i
			for i < len(text) && digit(text[i]) {
				i++
			}
			run = append(run, group{from, i})
			if i+1 < len(text) && (text[i] == ' ' || text[i] == '-') && digit(text[i+1]) {
				i++
				continue
			}
			break
		}
		decimal := start > 1 && (text[start-1] == '.' || text[start-1] == ',') && digit(text[start-2])
		if (start > 0 && letter(text[start-1])) || decimal || (i < len(text) && letter(text[i])) {
			continue
		}
		taken := 0
		if cards {
			for g := 0; g < len(run); g++ {
				if end := cardAt(text, run[g:]); end > 0 {
					card = append(card, span{run[g].from, run[g+end-1].to, Card})
					if phones && g > taken {
						phone = phoneIn(text, run[taken:g], phone)
					}
					g += end - 1
					taken = g + 1
				}
			}
		}
		if phones && taken < len(run) {
			phone = phoneIn(text, run[taken:], phone)
		}
	}
	return card, phone
}

// cardAt answers how many of the first groups make a card number: 13 to
// 19 digits that pass the Luhn check, the longest such start.
func cardAt(text string, run []group) int {
	var digits [19]byte
	n, best := 0, 0
	for g, r := range run {
		if n+r.to-r.from > len(digits) {
			break
		}
		n += copy(digits[n:], text[r.from:r.to])
		if n >= 13 && luhn(digits[:n]) {
			best = g + 1
		}
	}
	return best
}

func luhn(digits []byte) bool {
	sum, zeros := 0, true
	for i := range digits {
		d := int(digits[len(digits)-1-i] - '0')
		zeros = zeros && d == 0
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0 && !zeros
}

// phoneIn adds the phone number a run of digit groups is, if it is one:
// 8 to 15 digits after a +, 8 to 15 after an area code in parentheses, 9
// to 15 that start with 0, or three, three and four digits.
func phoneIn(text string, run []group, out []span) []span {
	n := 0
	for _, r := range run {
		n += r.to - r.from
	}
	from, to := run[0].from, run[len(run)-1].to
	plus := from > 0 && text[from-1] == '+'
	area := from > 0 && text[from-1] == '(' && run[0].to < len(text) && text[run[0].to] == ')'
	if area {
		rest := run[0].to + 1
		if rest < len(text) && text[rest] == ' ' {
			rest++
		}
		for rest < len(text) && (digit(text[rest]) || ((text[rest] == ' ' || text[rest] == '-') && rest+1 < len(text) && digit(text[rest+1]))) {
			if digit(text[rest]) {
				n++
			}
			rest++
		}
		if rest > run[0].to+1 {
			to = rest
		}
		if before := from - 2; before >= 0 && text[before] == ' ' {
			for before > 0 && digit(text[before-1]) && from-before < 6 {
				before--
			}
			if before > 0 && before < from-2 && text[before-1] == '+' {
				from = before
			}
		}
	}
	local := len(run) == 3 && run[0].to-run[0].from == 3 && run[1].to-run[1].from == 3 && run[2].to-run[2].from == 4
	switch {
	case plus && n >= 8 && n <= 15, area && n >= 8 && n <= 15:
		return append(out, span{from - 1, to, Phone})
	case text[from] == '0' && n >= 9 && n <= 15 && (len(run) > 1 || n >= 10), local:
		return append(out, span{from, to, Phone})
	}
	return out
}

// ibans finds IBANs: two capitals, two digits and 11 to 30 capitals or
// digits, in one piece or in groups with a space between, that pass the
// check of ISO 13616.
func ibans(text string) []span {
	var out []span
	for i := 0; i+15 <= len(text); i++ {
		if !capital(text[i]) || !capital(text[i+1]) || !digit(text[i+2]) || !digit(text[i+3]) || (i > 0 && (letter(text[i-1]) || digit(text[i-1]))) {
			continue
		}
		var compact [34]byte
		var ends [34]int
		n, j, best := 0, i, 0
		for j < len(text) && n < len(compact) {
			c := text[j]
			if capital(c) || digit(c) {
				compact[n], ends[n] = c, j+1
				n++
				j++
				continue
			}
			if c == ' ' && j+1 < len(text) && (capital(text[j+1]) || digit(text[j+1])) {
				j++
				continue
			}
			break
		}
		for size := n; size >= 15; size-- {
			end := ends[size-1]
			whole := end == len(text) || !capital(text[end]) && !digit(text[end]) && !letter(text[end])
			if whole && mod97(compact[:size]) {
				best = end
				break
			}
		}
		if best > 0 {
			out = append(out, span{i, best, IBAN})
			i = best - 1
		}
	}
	return out
}

func capital(c byte) bool { return c >= 'A' && c <= 'Z' }

func mod97(iban []byte) bool {
	rest := 0
	for i := range iban {
		c := iban[(i+4)%len(iban)]
		if digit(c) {
			rest = (rest*10 + int(c-'0')) % 97
		} else {
			rest = (rest*100 + int(c-'A') + 10) % 97
		}
	}
	return rest == 1
}

// code finds a one-time code where it stands alone, also written in two
// halves with a space or a hyphen between them: a list for each way to
// write it.
func code(folded, c string) [][]span {
	if len(c) < 4 {
		return nil
	}
	var all [][]span
	forms := []string{c}
	if len(c) == 6 || len(c) == 8 {
		half := len(c) / 2
		forms = append(forms, c[:half]+" "+c[half:], c[:half]+"-"+c[half:])
	}
	for _, f := range forms {
		var out []span
		for at := 0; ; {
			i := strings.Index(folded[at:], f)
			if i < 0 {
				break
			}
			from, to := at+i, at+i+len(f)
			at = to
			if (from > 0 && alnum(folded[from-1])) || (to < len(folded) && alnum(folded[to])) {
				continue
			}
			out = append(out, span{from, to, Code})
		}
		all = append(all, out)
	}
	return all
}

func alnum(c byte) bool { return digit(c) || letter(c) }

// words finds a pattern: its parts in order within one run of characters
// that are not spaces, except that a part may itself have spaces. A run
// that has the first part and not the rest is not looked at again, so the
// time grows with the text and not with the two together.
func words(folded string, parts []string, open, closed bool) []span {
	var out []span
	for at := 0; at < len(folded); {
		i := strings.Index(folded[at:], parts[0])
		if i < 0 {
			break
		}
		from := at + i
		to := from + len(parts[0])
		ok := true
		for _, p := range parts[1:] {
			end := to
			for end < len(folded) && !space(folded[end]) {
				end++
			}
			limit := min(end+len(p), len(folded))
			j := strings.Index(folded[to:limit], p)
			if j < 0 || to+j > end {
				ok, to = false, end
				break
			}
			to += j + len(p)
		}
		if !ok {
			if at = to; strings.Contains(parts[0], " ") {
				at = from + 1
			}
			continue
		}
		if open {
			for from > at && !space(folded[from-1]) {
				from--
			}
		}
		if closed {
			for to < len(folded) && !space(folded[to]) {
				to++
			}
		}
		out = append(out, span{from, to, Custom})
		at = to
	}
	return out
}
