package mail

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxTokens = 50_000
	maxNested = 8
	maxFilled = 1_000
	maxVars   = 16
)

// oneBreak makes one kind of line break of the ones that CSS takes alike.
var oneBreak = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\f", "\n")

type kind byte

const (
	tokEOF kind = iota
	tokBlank
	tokWord
	tokCall
	tokAt
	tokHash
	tokString
	tokURL
	tokNumber
	tokBad
	tokSign
)

type token struct {
	kind   kind
	named  bool
	signed bool
	whole  bool
	text   string
	size   float64
}

func (t token) is(text string) bool { return t.kind == tokSign && t.text == text }

func (t token) says(name string) bool { return t.kind == tokWord && strings.EqualFold(t.text, name) }

type scanner struct {
	rest    string
	held    []token
	full    bool
	layered bool
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isName(c byte) bool {
	return c >= 0x80 || c|0x20 >= 'a' && c|0x20 <= 'z' || isDigit(c) || c == '_' || c == '-' || c == 0
}

func escapes(s string) bool { return s != "" && s[0] == '\\' && (len(s) == 1 || s[1] != '\n') }

func startsName(s string) bool {
	if s != "" && s[0] == '-' {
		s = s[1:]
		return s != "" && s[0] == '-' || startsName(strings.TrimPrefix(s, "-"))
	}
	return s != "" && isName(s[0]) && !isDigit(s[0]) || escapes(s)
}

func startsNumber(s string) bool {
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	s = strings.TrimPrefix(s, ".")
	return s != "" && isDigit(s[0])
}

func (s *scanner) next() token {
	for strings.HasPrefix(s.rest, "/*") {
		_, s.rest, _ = strings.Cut(s.rest[2:], "*/")
	}
	if s.rest == "" {
		return token{}
	}
	switch c := s.rest[0]; {
	case isBlank(c):
		s.rest = strings.TrimLeft(s.rest, " \t\n\r\f")
		return token{kind: tokBlank}
	case c == '"' || c == '\'':
		return s.text(c)
	case c == '#' && len(s.rest) > 1 && (isName(s.rest[1]) || escapes(s.rest[1:])):
		s.rest = s.rest[1:]
		named := startsName(s.rest)
		return token{kind: tokHash, named: named, text: s.name()}
	case c == '@' && startsName(s.rest[1:]):
		s.rest = s.rest[1:]
		return token{kind: tokAt, text: strings.ToLower(s.name())}
	case startsNumber(s.rest):
		return s.number()
	case strings.HasPrefix(s.rest, "<!--"):
		s.rest = s.rest[4:]
		return token{kind: tokSign, text: "<!--"}
	case strings.HasPrefix(s.rest, "-->"):
		s.rest = s.rest[3:]
		return token{kind: tokSign, text: "-->"}
	case startsName(s.rest):
		name := s.name()
		if !strings.HasPrefix(s.rest, "(") {
			return token{kind: tokWord, text: name}
		}
		s.rest = s.rest[1:]
		if strings.EqualFold(name, "url") {
			s.rest = strings.TrimLeft(s.rest, " \t\n\r\f")
			if s.rest == "" || s.rest[0] != '"' && s.rest[0] != '\'' {
				return s.url()
			}
		}
		return token{kind: tokCall, text: strings.ToLower(name)}
	}
	t := token{kind: tokSign, text: s.rest[:1]}
	s.rest = s.rest[1:]
	return t
}

func (s *scanner) name() string {
	end := 0
	for end < len(s.rest) && isName(s.rest[end]) {
		end++
	}
	plain := s.rest[:end]
	if s.rest = s.rest[end:]; !escapes(s.rest) {
		return plain
	}
	var out strings.Builder
	out.WriteString(plain)
	for s.rest != "" {
		if escapes(s.rest) {
			out.WriteRune(s.escape())
		} else if isName(s.rest[0]) {
			out.WriteByte(s.rest[0])
			s.rest = s.rest[1:]
		} else {
			break
		}
	}
	return out.String()
}

func (s *scanner) escape() rune {
	s.rest = s.rest[1:]
	end := 0
	for end < min(len(s.rest), 6) && strings.IndexByte("0123456789abcdefABCDEF", s.rest[end]) >= 0 {
		end++
	}
	if end == 0 {
		c, size := utf8.DecodeRuneInString(s.rest)
		s.rest = s.rest[size:]
		return c
	}
	code, _ := strconv.ParseUint(s.rest[:end], 16, 32)
	if s.rest = s.rest[end:]; s.rest != "" && isBlank(s.rest[0]) {
		s.rest = s.rest[1:]
	}
	if c := rune(code & 0xffffff); c != 0 && utf8.ValidRune(c) {
		return c
	}
	return utf8.RuneError
}

func (s *scanner) text(end byte) token {
	s.rest = s.rest[1:]
	var out strings.Builder
	for {
		at := strings.IndexAny(s.rest, "\"'\\\n")
		if at < 0 {
			out.WriteString(s.rest)
			s.rest = ""
			return token{kind: tokString, text: out.String()}
		}
		out.WriteString(s.rest[:at])
		s.rest = s.rest[at:]
		switch c := s.rest[0]; {
		case c == end:
			s.rest = s.rest[1:]
			return token{kind: tokString, text: out.String()}
		case c == '\n':
			return token{kind: tokBad}
		case strings.HasPrefix(s.rest, "\\\n"):
			s.rest = s.rest[2:]
		case c == '\\' && len(s.rest) > 1:
			out.WriteRune(s.escape())
		default:
			out.WriteByte(c)
			s.rest = s.rest[1:]
		}
	}
}

func (s *scanner) url() token {
	var out strings.Builder
	good := true
	for s.rest != "" && s.rest[0] != ')' {
		switch c := s.rest[0]; {
		case escapes(s.rest):
			out.WriteRune(s.escape())
			continue
		case isBlank(c):
			s.rest = strings.TrimLeft(s.rest, " \t\n\r\f")
			good = good && (s.rest == "" || s.rest[0] == ')')
			continue
		case c == '"' || c == '\'' || c == '(' || c == '\\':
			good = false
		}
		out.WriteByte(s.rest[0])
		s.rest = s.rest[1:]
	}
	s.rest = strings.TrimPrefix(s.rest, ")")
	if !good {
		return token{kind: tokBad}
	}
	return token{kind: tokURL, text: out.String()}
}

func (s *scanner) number() token {
	end := 0
	digits := func() {
		for end < len(s.rest) && isDigit(s.rest[end]) {
			end++
		}
	}
	signed, whole := s.rest[0] == '+' || s.rest[0] == '-', true
	if signed {
		end++
	}
	digits()
	if end+1 < len(s.rest) && s.rest[end] == '.' && isDigit(s.rest[end+1]) {
		end++
		whole = false
		digits()
	}
	if power := s.rest[end:]; power != "" && power[0]|0x20 == 'e' && startsNumber(power[1:]) && !strings.HasPrefix(strings.TrimLeft(power[1:], "+-"), ".") {
		end += 2
		whole = false
		digits()
	}
	size, _ := strconv.ParseFloat(s.rest[:end], 64)
	if math.Abs(size) < 1e-6 {
		size = 0
	}
	t := token{kind: tokNumber, signed: signed, whole: whole, size: max(-1e9, min(size, 1e9))}
	s.rest = s.rest[end:]
	if strings.HasPrefix(s.rest, "%") {
		t.text, s.rest = "%", s.rest[1:]
	} else if startsName(s.rest) {
		t.text = strings.ToLower(s.name())
	}
	return t
}

func nest(closers []byte, t token) []byte {
	if n := len(closers); n > 0 && t.kind == tokSign && t.text == string(closers[n-1:]) {
		return closers[:n-1]
	}
	switch {
	case t.kind == tokCall || t.is("("):
		return append(closers, ')')
	case t.is("["):
		return append(closers, ']')
	case t.is("{"):
		return append(closers, '}')
	}
	return closers
}

func (s *scanner) until(first token, stops string) ([]token, string) {
	out := s.held[:0]
	var closers []byte
	for t := first; t.kind != tokEOF; t = s.next() {
		if len(closers) == 0 && t.kind == tokSign && strings.Contains(stops, t.text) && (t.text != "{" || stops == "{" || !isCustom(out)) {
			s.held = out
			return out, t.text
		}
		closers = nest(closers, t)
		if len(out) == maxTokens {
			s.full = true
			continue
		}
		out = append(out, t)
	}
	for _, c := range slices.Backward(closers[:min(len(closers), maxTokens)]) {
		out = append(out, token{kind: tokSign, text: string(c)})
	}
	s.held = out
	return out, ""
}

func isCustom(tokens []token) bool {
	return len(tokens) > 1 && tokens[0].kind == tokWord && strings.HasPrefix(tokens[0].text, "--") && trim(tokens[1:min(3, len(tokens))])[0].is(":")
}

// skip passes over a block, and notes whether it names a layer.
func (s *scanner) skip() {
	for closers := []byte{'}'}; len(closers) > 0; {
		t := s.next()
		if t.kind == tokEOF {
			return
		}
		s.layered = s.layered || t.kind == tokAt && t.text == "layer"
		closers = nest(closers, t)
	}
}

func closing(tokens []token, from int) int {
	var closers []byte
	for i := from; i < len(tokens); i++ {
		if closers = nest(closers, tokens[i]); len(closers) == 0 {
			return i
		}
	}
	return len(tokens)
}

func trim(tokens []token) []token {
	for len(tokens) > 0 && tokens[0].kind == tokBlank {
		tokens = tokens[1:]
	}
	for len(tokens) > 0 && tokens[len(tokens)-1].kind == tokBlank {
		tokens = tokens[:len(tokens)-1]
	}
	return tokens
}

func unspaced(tokens []token) []token {
	return slices.DeleteFunc(slices.Clone(tokens), func(t token) bool { return t.kind == tokBlank })
}

func divide(tokens []token, by string) [][]token {
	var out [][]token
	var closers []byte
	from := 0
	for i, t := range tokens {
		if len(closers) == 0 && t.is(by) {
			out, from = append(out, tokens[from:i]), i+1
			continue
		}
		closers = nest(closers, t)
	}
	return append(out, tokens[from:])
}

func spell(tokens []token) string {
	var out strings.Builder
	for _, t := range tokens {
		switch t.kind {
		case tokBlank:
			continue
		case tokCall:
			out.WriteString(t.text + "(")
		case tokHash:
			out.WriteString("#" + strings.ToLower(t.text))
		case tokString:
			out.WriteString("''")
		case tokURL:
			out.WriteString("url()")
		case tokNumber:
			out.WriteString(strconv.FormatFloat(t.size, 'f', -1, 64) + t.text)
		default:
			out.WriteString(strings.ToLower(t.text))
		}
		out.WriteByte(' ')
	}
	return strings.TrimSuffix(out.String(), " ")
}
