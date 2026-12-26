// Package redact masks parts of a text before an agent reads it: card
// numbers, IBANs, phone numbers, one-time codes and the words a person
// lists. It finds them also where a line breaks, where the name of a file
// or an address writes them, and where two overlap. The time grows with the
// length of the text and not faster, and a person writes no regular
// expression.
package redact

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kinds of content. Custom is what the patterns of a person match.
const (
	Card   = "card"
	IBAN   = "iban"
	Phone  = "phone"
	Code   = "code"
	Custom = "custom"

	// Unexpected are the codes that nobody asked for, beside those of Code.
	// They are masked as codes.
	Unexpected = "unexpected_code"
)

// Kinds are the kinds a person turns on, in the order a message names
// them.
var Kinds = []string{Card, IBAN, Phone, Code, Unexpected}

// Limits of the patterns of an inbox.
const (
	MaxPatterns      = 50
	MaxPatternLength = 100
	minLiteral       = 3
	maxWildcards     = 4

	maxWhole = 15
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

// phrase is a pattern as the finders look for it: the parts between its *,
// each in lower case. One of several words is looked for among words that
// something else than a space may join.
type phrase struct {
	parts        []string
	open, closed bool
}

// Masker masks the kinds and the patterns of one inbox.
type Masker struct {
	kinds    []string
	patterns []phrase
}

// New answers a masker for kinds and patterns that Pattern accepted.
func New(kinds, patterns []string) Masker {
	m := Masker{kinds: kinds}
	if m.Has(Unexpected) && !m.Has(Code) {
		m.kinds = append(slices.Clone(kinds), Code)
	}
	for _, p := range patterns {
		parts := strings.Split(fold(read(p, false).plain), "*")
		one := phrase{open: parts[0] == "", closed: parts[len(parts)-1] == ""}
		for _, part := range parts {
			if strings.Contains(part, " ") {
				part = loosen(part)
			}
			if part != "" {
				one.parts = append(one.parts, part)
			}
		}
		if len(one.parts) > 0 {
			m.patterns = append(m.patterns, one)
		}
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
	return replace(text, m.find(text, codes), Label)
}

// Blank answers text without its matches and without a label for them, as
// the search of who reads it masked knows it.
func (m Masker) Blank(text string, codes []string) string {
	out, _ := replace(text, m.find(text, codes), func(string) string { return " " })
	return out
}

// Quoted answers which of the codes stand in text, as Mask finds them.
func Quoted(text string, codes []string) []string {
	var out []string
	views := []view{read(text, false)}
	if strings.ContainsAny(text, escapes) {
		views = append(views, read(text, true))
	}
	for _, v := range views {
		loose := loosen(fold(v.plain))
		for _, c := range codes {
			if !slices.Contains(out, c) && len(code(loose, loosen(fold(c)))) > 0 {
				out = append(out, c)
			}
		}
	}
	return out
}

// Sure answers the start of a masked text that was cut without its end,
// where a part to mask may begin that was not found.
func Sure(s string) string {
	s = s[:max(len(s)-utf8.UTFMax*MaxPatternLength, 0)]
	return s[:max(strings.LastIndexAny(s, " \n\t"), 0)]
}

// escapes are the characters that start one that is written as others.
const escapes = "%\\&"

// find answers every match in text, in order. Two that overlap are one,
// with the kind of the first, so no part of either is left. A text with
// characters written as escapes, as an address and JSON have them, is
// read a second time with those decoded.
func (m Masker) find(text string, codes []string) []span {
	if text == "" || (len(m.kinds) == 0 && len(m.patterns) == 0) {
		return nil
	}
	found := m.in(read(text, false), codes)
	if strings.ContainsAny(text, escapes) {
		found = append(found, m.in(read(text, true), codes)...)
	}
	slices.SortStableFunc(found, func(a, b span) int { return a.from - b.from })
	out := found[:0]
	for _, s := range found {
		if last := len(out) - 1; last >= 0 && s.from < out[last].to {
			out[last].to = max(out[last].to, s.to)
			continue
		}
		out = append(out, s)
	}
	return out
}

func (m Masker) in(v view, codes []string) []span {
	var found, numbered []span
	if m.Has(Card) {
		numbered = cards(v.plain)
		found = append(found, numbered...)
	}
	if m.Has(IBAN) {
		found = append(found, ibans(v.plain)...)
	}
	if m.Has(Phone) {
		found = append(found, phones(v.plain, numbered)...)
	}
	found = append(found, m.numbers(v.plain)...)
	folded, loose := "", ""
	if len(m.patterns) > 0 || (m.Has(Code) && len(codes) > 0) {
		folded = fold(v.plain)
		loose = loosen(folded)
	}
	if m.Has(Code) {
		for _, c := range codes {
			found = append(found, code(loose, loosen(fold(c)))...)
		}
	}
	for _, p := range m.patterns {
		found = append(found, p.in(folded, loose)...)
	}
	for i, s := range found {
		found[i].from, found[i].to = int(v.at[s.from]), int(v.at[s.to])
	}
	return found
}

func replace(text string, found []span, with func(kind string) string) (string, []string) {
	if len(found) == 0 {
		return text, nil
	}
	var b strings.Builder
	var kinds []string
	at := 0
	for _, s := range found {
		b.WriteString(text[at:s.from])
		b.WriteString(with(s.kind))
		at = s.to
		if !slices.Contains(kinds, s.kind) {
			kinds = append(kinds, s.kind)
		}
	}
	b.WriteString(text[at:])
	return b.String(), Order(kinds)
}

// Order sorts kinds as Kinds has them, Custom last.
func Order(kinds []string) []string {
	order := append(slices.Clone(Kinds), CPF, CNPJ, Custom)
	slices.SortFunc(kinds, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
	return kinds
}

// fold answers s in lower case, with every character as long as before.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if low := unicode.ToLower(r); utf8.RuneLen(low) == utf8.RuneLen(r) {
			return low
		}
		return r
	}, s)
}

// loosen answers s with a space for each character that joins words, as
// in the name of a file or in an address, and for a line break.
func loosen(s string) string {
	b := []byte(s)
	for i, c := range b {
		if joiner(c) {
			b[i] = ' '
		}
	}
	return string(b)
}

func joiner(c byte) bool {
	return space(c) || c == '-' || c == '_' || c == '.' || c == '+'
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

func capital(c byte) bool { return c >= 'A' && c <= 'Z' }

func small(c byte) bool { return c >= 'a' && c <= 'z' }

func letter(c byte) bool { return capital(c) || small(c) }

func alnum(c byte) bool { return digit(c) || letter(c) }

func space(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

// group is a run of digits in a text.
type group struct{ from, to int }

func (g group) size() int { return g.to - g.from }

// groups answers the digit groups from i on that one character between
// each two of them joins, as joins allows, and where they end.
func groups(text string, i int, run []group, joins func(before group, at int) bool) ([]group, int) {
	for {
		g := group{from: i}
		for i < len(text) && digit(text[i]) {
			i++
		}
		g.to = i
		run = append(run, g)
		if i+1 >= len(text) || !digit(text[i+1]) || !joins(g, i) {
			return run, i
		}
		i++
	}
}

// apart reports whether the digits from one group to another stand alone:
// no letter touches them, and they are no digits after a decimal mark.
func apart(text string, first, last group) bool {
	from, to := first.from, last.to
	if from > 1 && first.size() > 6 && decimal(text[:from]) {
		return false
	}
	return (from == 0 || !letter(text[from-1])) && (to == len(text) || !letter(text[to]))
}

// decimal reports whether a text ends with the start of a decimal number. A
// number has one mark, so a comma before the digits of it makes a list, as
// in a row of a table.
func decimal(before string) bool {
	at := len(before) - 1
	if before[at] == '.' {
		return digit(before[at-1])
	}
	start := at
	for start > 0 && at-start < maxWhole && digit(before[start-1]) {
		start--
	}
	return before[at] == ',' && start < at && (start == 0 || before[start-1] != ',')
}

// cards finds card numbers: 13 to 19 digits that pass the Luhn check, in
// one piece or in groups with a space or a hyphen between them. A dot, an
// underscore or a plus joins only groups as long as those of a card, and a
// line break joins them once. 13 digits after a + are a telephone, as one
// of Brazil has.
func cards(text string) []span {
	joins := func(before group, at int) bool {
		switch text[at] {
		case ' ', '-', '\n':
			return true
		case '.', '_', '+':
			next := at + 1
			for next < len(text) && next-at < 8 && digit(text[next]) {
				next++
			}
			after := next - at - 1
			return before.size() >= 4 && before.size() <= 6 && after >= 3 && after <= 6
		}
		return false
	}
	var out []span
	var run []group
	for i := 0; i < len(text); {
		if !digit(text[i]) {
			i++
			continue
		}
		run, i = groups(text, i, run[:0], joins)
		for g := 0; g < len(run); g++ {
			n, sure := cardAt(text, run[g:])
			if n == 0 {
				continue
			}
			out = append(out, span{run[g].from, run[g+n-1].to, Card})
			if sure {
				g += n - 1
			}
		}
	}
	return out
}

// cardAt answers how many of the first groups make a card number, the
// longest such start, and whether their lengths are those of one. Of
// groups of other lengths, a number that starts later may be the card.
func cardAt(text string, run []group) (best int, sure bool) {
	var digits [19]byte
	n, lines, shaped := 0, 0, true
	plus := run[0].from > 0 && text[run[0].from-1] == '+'
	for g, r := range run {
		if n+r.size() > len(digits) {
			break
		}
		if g > 0 {
			shaped = shaped && run[g-1].size() >= 4
			if text[r.from-1] == '\n' {
				lines++
			}
		}
		n += copy(digits[n:], text[r.from:r.to])
		if n < 13 || n == 13 && plus || lines > 1 || (lines == 1 && g < 2) || !luhn(digits[:n]) || !apart(text, run[0], r) {
			continue
		}
		best, sure = g+1, shaped
	}
	return best, sure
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

// phones finds phone numbers in the digit groups that are no card number.
// A dot or an underscore joins groups only after a + or when there are
// three, three and four digits.
func phones(text string, cards []span) []span {
	end := len(text)
	joins := func(marks string) func(group, int) bool {
		return func(_ group, at int) bool { return at+1 < end && strings.IndexByte(marks, text[at]) >= 0 }
	}
	narrow, wide := joins(" -"), joins(" -._")
	var out []span
	var run, dotted []group
	for i := 0; i < len(text); {
		if !digit(text[i]) {
			i++
			continue
		}
		for len(cards) > 0 && cards[0].to <= i {
			cards = cards[1:]
		}
		end = len(text)
		if len(cards) > 0 {
			if cards[0].from <= i {
				i = cards[0].to
				continue
			}
			end = cards[0].from
		}
		start := i
		run, i = groups(text, start, run[:0], narrow)
		if i+1 < end && (text[i] == '.' || text[i] == '_') && digit(text[i+1]) {
			var after int
			dotted, after = groups(text, start, dotted[:0], wide)
			if before := len(out); (start > 0 && text[start-1] == '+' && len(dotted) > 2) || local(dotted) {
				if out = phoneIn(text, whole(text, dotted), out); len(out) > before {
					i = after
					continue
				}
			}
		}
		out = phoneIn(text, whole(text, run), out)
	}
	return out
}

// whole answers a run without a first or a last group that belongs to
// something else, such as a word or a price.
func whole(text string, run []group) []group {
	if from := run[0].from; from > 0 && (letter(text[from-1]) || (from > 1 && (text[from-1] == '.' || text[from-1] == ',') && digit(text[from-2]))) {
		run = run[1:]
	}
	if n := len(run); n > 0 && run[n-1].to < len(text) && letter(text[run[n-1].to]) {
		run = run[:n-1]
	}
	return run
}

func local(run []group) bool {
	return len(run) == 3 && run[0].size() == 3 && run[1].size() == 3 && run[2].size() == 4
}

// phoneIn adds the phone number a run of digit groups is, if it is one:
// 8 to 15 digits after a +, 8 to 15 after an area code in parentheses, 9
// to 15 that start with 0, or three, three and four digits.
func phoneIn(text string, run []group, out []span) []span {
	if len(run) == 0 {
		return out
	}
	n := 0
	for _, r := range run {
		n += r.size()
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
	switch {
	case plus && n >= 8 && n <= 15, area && n >= 8 && n <= 15:
		return append(out, span{from - 1, to, Phone})
	case text[from] == '0' && n >= 9 && n <= 15 && (len(run) > 1 || n >= 10), local(run):
		return append(out, span{from, to, Phone})
	}
	return out
}

// ibans finds IBANs: two capitals, two digits and 11 to 30 capitals or
// digits, in one piece or in groups with one character between, that pass
// the check of ISO 13616. In lower case it finds those in one piece.
func ibans(text string) []span {
	var out []span
	for i := 0; i+15 <= len(text); i++ {
		if !letter(text[i]) || capital(text[i]) != capital(text[i+1]) || !letter(text[i+1]) || !digit(text[i+2]) || !digit(text[i+3]) || (i > 0 && alnum(text[i-1])) {
			continue
		}
		part, joined := capital, true
		if small(text[i]) {
			part, joined = small, false
		}
		var compact [34]byte
		var ends [34]int
		n, j, best := 0, i, 0
		for j < len(text) && n < len(compact) {
			c := text[j]
			if part(c) || digit(c) {
				if small(c) {
					c -= 'a' - 'A'
				}
				compact[n], ends[n] = c, j+1
				n++
				j++
				continue
			}
			if joined && joiner(c) && c != '\t' && j+1 < len(text) && (capital(text[j+1]) || digit(text[j+1])) {
				j++
				continue
			}
			break
		}
		for size := n; size >= 15; size-- {
			end := ends[size-1]
			if (end == len(text) || !alnum(text[end])) && mod97(compact[:size]) {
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
// halves with one character between them.
func code(loose, c string) []span {
	if len(c) < 4 {
		return nil
	}
	forms := []string{c}
	if half := len(c) / 2; (len(c) == 6 || len(c) == 8) && !strings.Contains(c, " ") {
		forms = append(forms, c[:half]+" "+c[half:])
	}
	var out []span
	for _, f := range forms {
		for at := 0; ; {
			i := strings.Index(loose[at:], f)
			if i < 0 {
				break
			}
			from, to := at+i, at+i+len(f)
			at = to
			if (from == 0 || !alnum(loose[from-1])) && (to == len(loose) || !alnum(loose[to])) {
				out = append(out, span{from, to, Code})
			}
		}
	}
	return out
}

// in finds a pattern: its parts in order within one run of characters
// that are not spaces, except that a part may itself have spaces. A run
// that has the first part and not the rest is not looked at again, so the
// time grows with the text and not with the two together.
func (p phrase) in(folded, loose string) []span {
	where := func(part string) string {
		if strings.Contains(part, " ") {
			return loose
		}
		return folded
	}
	var out []span
	first := p.parts[0]
	for at := 0; at < len(folded); {
		i := strings.Index(where(first)[at:], first)
		if i < 0 {
			break
		}
		from := at + i
		to := from + len(first)
		ok := true
		for _, part := range p.parts[1:] {
			end := to
			for end < len(folded) && !space(folded[end]) {
				end++
			}
			limit := min(end+len(part), len(folded))
			j := strings.Index(where(part)[to:limit], part)
			if j < 0 || to+j > end {
				ok, to = false, end
				break
			}
			to += j + len(part)
		}
		if !ok {
			if at = to; strings.Contains(first, " ") {
				at = from + 1
			}
			continue
		}
		if p.open {
			for from > at && !space(folded[from-1]) {
				from--
			}
		}
		if p.closed {
			for to < len(folded) && !space(folded[to]) {
				to++
			}
		}
		out = append(out, span{from, to, Custom})
		at = to
	}
	return out
}
