package mail

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	nonJoiner = 0x200C
	joiner    = 0x200D
	blackFlag = 0x1F3F4
	keycap    = 0x20E3

	// maxJoiners is how many joiners a word or an emoji can have in a row.
	maxJoiners = 3
)

var (
	// flags are the ones of England, Scotland and Wales, the only text that
	// Unicode tags still write.
	flags = []string{tagged("gbeng"), tagged("gbsct"), tagged("gbwls")}

	// pictorial has the characters that a variation selector turns into an
	// emoji, or back into a sign.
	pictorial = &unicode.RangeTable{
		R16: []unicode.Range16{
			{0x00A9, 0x00AE, 5}, {0x203C, 0x2049, 13}, {0x2122, 0x2139, 23}, {0x2194, 0x21AA, 1}, {0x231A, 0x23FF, 1}, {0x24C2, 0x24C2, 1}, {0x25AA, 0x27BF, 1},
			{0x2934, 0x2935, 1}, {0x2B05, 0x2B55, 1}, {0x3030, 0x303D, 13}, {0x3297, 0x3299, 2},
		},
		R32:         []unicode.Range32{{0x1F000, 0x1FAFF, 1}},
		LatinOffset: 1,
	}
)

func tagged(region string) string {
	flag := []rune{blackFlag}
	for _, c := range region {
		flag = append(flag, 0xE0000+c)
	}
	return string(append(flag, 0xE007F))
}

// swept is a text without the characters a person does not see, how many
// went, and whether some of them could carry words to a model: Unicode tags
// and supplementary variation selectors.
type swept struct {
	text     string
	removed  int
	smuggled bool
}

// visible removes the characters a person does not see. A joiner stays
// where a script or an emoji needs it, and so does a variation selector in
// an emoji.
func visible(s string) swept {
	if !strings.ContainsFunc(s, func(c rune) bool { return c >= 0x7F || c < ' ' && c != '\n' && c != '\t' }) {
		return swept{text: s}
	}
	s = strings.ToValidUTF8(s, replacement)
	var out strings.Builder
	out.Grow(len(s))
	var w swept
	last, joiners := rune(0), []rune{}
	join := func(next rune) {
		if n := len(joiners); n > maxJoiners || n > 0 && alphanumeric(last) && alphanumeric(next) {
			w.removed += n
		} else {
			out.WriteString(string(joiners))
		}
		joiners = joiners[:0]
	}
	for i := 0; i < len(s); {
		c, size := utf8.DecodeRuneInString(s[i:])
		rest := s[i:]
		i += size
		switch {
		case c == nonJoiner || c == joiner:
			joiners = append(joiners, c)
			continue
		case c == blackFlag:
			if at := slices.IndexFunc(flags, func(flag string) bool { return strings.HasPrefix(rest, flag) }); at >= 0 {
				size = len(flags[at])
				i += size - utf8.RuneLen(c)
			}
		case c == 0xFE0E || c == 0xFE0F:
			next, _ := utf8.DecodeRuneInString(rest[size:])
			if !unicode.Is(pictorial, last) && (next != keycap || !strings.ContainsRune("0123456789#*", last)) {
				w.removed++
				continue
			}
		case unseen(c):
			w.removed++
			w.smuggled = w.smuggled || c >= 0xE0000 && (c < 0xE0100 || !unicode.Is(unicode.Han, last))
			continue
		}
		join(c)
		out.WriteString(rest[:size])
		last = c
	}
	join(0)
	w.text = out.String()
	return w
}

func alphanumeric(c rune) bool {
	return c < 0x80 && (unicode.IsLetter(c) || unicode.IsDigit(c))
}

// unseen reports whether nothing on a screen shows a character: controls,
// marks that only set how the text around them stands, selectors, and
// letters and signs that are blank.
func unseen(c rune) bool {
	switch {
	case c == '\n' || c == '\t' || c > ' ' && c < 0x7F:
		return false
	case unicode.Is(unicode.Prepended_Concatenation_Mark, c):
		return false
	}
	return unicode.IsControl(c) || slices.Contains(blanks, c) ||
		unicode.In(c, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// Line answers s on one line, without control or invisible characters.
func Line(s string) string { return line(s).text }

func line(s string) swept {
	w := visible(s)
	w.text = strings.Join(strings.Fields(w.text), " ")
	return w
}

// Shown answers s without the characters a person does not see.
func Shown(s string) string { return visible(s).text }
