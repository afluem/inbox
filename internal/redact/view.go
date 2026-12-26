package redact

import (
	"strconv"
	"unicode"
	"unicode/utf8"
)

// view is a text as the finders read it. A run of spaces is one space, a
// line break takes with it the spaces and the marks of a quote around it,
// a hyphen or a digit of another form is the one of ASCII, and characters
// that nobody sees are left out. At says where each byte of plain starts
// in the text, with one more for the end.
type view struct {
	plain string
	at    []int32
}

func read(text string, decode bool) view {
	plain, at := make([]byte, 0, len(text)), make([]int32, 0, len(text)+1)
	add := func(i, bytes int) {
		for range bytes {
			at = append(at, int32(i)) //nolint:gosec // G115: a text is shorter than 2 GB
		}
	}
	for i := 0; i < len(text); {
		r, n := next(text, i, decode)
		if blank(r) {
			start, kept := i, byte(' ')
			for i < len(text) {
				if r, n = next(text, i, decode); !blank(r) && (kept != '\n' || r != '>') {
					break
				}
				switch {
				case r == '\n' || r == '\r':
					kept = '\n'
				case r == '\t' && kept == ' ':
					kept = '\t'
				}
				i += n
			}
			plain = append(plain, kept)
			add(start, 1)
			continue
		}
		before := len(plain)
		if r = same(r); r == utf8.RuneError && n == 1 {
			plain = append(plain, text[i])
		} else if r >= 0 {
			plain = utf8.AppendRune(plain, r)
		}
		add(i, len(plain)-before)
		i += n
	}
	add(len(text), 1)
	return view{string(plain), at}
}

func blank(r rune) bool {
	return r == ' ' || r == '\n' || r == '\r' || r == '\t' || (r >= utf8.RuneSelf && unicode.IsSpace(r))
}

// same answers the ASCII form of a character that has one, and -1 for one
// that nobody sees.
func same(r rune) rune {
	switch {
	case r < utf8.RuneSelf:
		return r
	case r >= 0x2010 && r <= 0x2015, r == 0x2212:
		return '-'
	case r >= 0xFF01 && r <= 0xFF5E:
		return r - 0xFEE0
	case r == 0xAD, r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x206F, r == 0xFEFF:
		return -1
	case unicode.IsDigit(r):
		return numeral(r)
	}
	return r
}

// numeral answers the ASCII form of a digit of another script. Each has its
// ten in a row, from 0 to 9.
func numeral(r rune) rune {
	n := rune(0)
	for unicode.IsDigit(r - n - 1) {
		n++
	}
	return '0' + n%10
}

// next answers the character at i and how many bytes it takes. With decode
// it reads the escapes of an address (%20), of JSON (\u0020) and of XML
// (&#32;) as the characters they stand for.
func next(text string, i int, decode bool) (rune, int) {
	if c := text[i]; c < utf8.RuneSelf {
		if decode {
			switch c {
			case '%':
				return percent(text, i)
			case '\\':
				return backslash(text, i)
			case '&':
				return reference(text, i)
			}
		}
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(text[i:])
}

func percent(text string, i int) (rune, int) {
	var b [utf8.UTFMax]byte
	n := 0
	for n < len(b) && i+3*n+2 < len(text) && text[i+3*n] == '%' {
		v, err := strconv.ParseUint(text[i+3*n+1:i+3*n+3], 16, 8)
		if err != nil {
			break
		}
		b[n] = byte(v)
		n++
	}
	r, size := utf8.DecodeRune(b[:n])
	if n == 0 || (r == utf8.RuneError && size <= 1) {
		return '%', 1
	}
	return r, 3 * size
}

func backslash(text string, i int) (rune, int) {
	if i+1 < len(text) {
		switch text[i+1] {
		case 'n', 'r':
			return '\n', 2
		case 't':
			return '\t', 2
		case '/', '-', '.', '_', ',', ';':
			return rune(text[i+1]), 2
		case 'u':
			if i+6 <= len(text) {
				if v, err := strconv.ParseUint(text[i+2:i+6], 16, 16); err == nil {
					return rune(v), 6
				}
			}
		}
	}
	return '\\', 1
}

func reference(text string, i int) (rune, int) {
	const longest = 10
	if i+3 >= len(text) || text[i+1] != '#' {
		return '&', 1
	}
	for end := i + 3; end < len(text) && end-i <= longest; end++ {
		if text[end] != ';' {
			continue
		}
		number, base := text[i+2:end], 10
		if number[0] == 'x' || number[0] == 'X' {
			number, base = number[1:], 16
		}
		if v, err := strconv.ParseUint(number, base, 21); err == nil && utf8.ValidRune(rune(v)) { //nolint:gosec // G115: 21 bits
			return rune(v), end + 1 - i //nolint:gosec // G115: 21 bits
		}
		break
	}
	return '&', 1
}
