package inbox

import (
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPacked  = 200
	maxUnread  = 1 << 20
	manyLetter = 12
)

var (
	packed = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}={0,2}`)
	escape = regexp.MustCompile(`(?:%[0-9a-fA-F]{2})+`)
	opaque = regexp.MustCompile(`[A-Za-z0-9+/_=-]{200,}|(?:[A-Za-z0-9+/_=-]{40,}[ \t\r]*\n[> \t]*){5,}`)
)

// unpacked answers what is written in the texts in letters that a program
// turns back: in base64, in hex, and with the escapes of an address.
func unpacked(texts ...string) []string {
	var out []string
	for _, text := range texts {
		text = text[:min(len(text), maxUnread)]
		if strings.Contains(text, "%") {
			if plain := unescaped(text); plain != text {
				out = append(out, plain)
				text += "\n" + plain
			}
		}
		for _, run := range packed.FindAllString(text, maxPacked) {
			if plain := unpack(run); plain != "" {
				out = append(out, plain)
			}
		}
	}
	return out
}

// unescaped also reads escapes of escapes, which a site undoes one by one.
func unescaped(text string) string {
	for range 3 {
		plain := escape.ReplaceAllStringFunc(text, func(run string) string {
			b, err := hex.DecodeString(strings.ReplaceAll(run, "%", ""))
			if err != nil || !utf8.Valid(b) {
				return run
			}
			return string(b)
		})
		if plain == text {
			break
		}
		text = plain
	}
	return text
}

// unpack answers the text that a run of base64 or hex stands for, or "".
// The start of a run may be of the word before it, so it tries the first
// places.
func unpack(run string) string {
	run = strings.TrimRight(run, "=")
	if b, err := hex.DecodeString(run); err == nil && legible(b) {
		return string(b)
	}
	run = strings.NewReplacer("-", "+", "_", "/").Replace(run)
	for from := range min(4, len(run)) {
		part := run[from:]
		if len(part)%4 == 1 {
			part = part[:len(part)-1]
		}
		if b, err := base64.RawStdEncoding.DecodeString(part); err == nil && legible(b) {
			return string(b)
		}
	}
	return ""
}

func legible(b []byte) bool {
	return len(b) >= 8 && utf8.Valid(b) && !strings.ContainsFunc(string(b), func(c rune) bool {
		return c == utf8.RuneError || unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t'
	})
}

// unreadable reports whether a text has a long run of what no person
// reads, outside of its links. A line of one mark is none, and neither is
// a long number. Hex has 16 letters and digits, of which a text uses fewer.
func unreadable(text string) bool {
	for _, run := range opaque.FindAllString(linked.ReplaceAllString(text[:min(len(text), maxUnread)], " "), maxPacked) {
		seen := map[rune]bool{}
		for _, c := range run {
			if unicode.IsLetter(c) || unicode.IsDigit(c) {
				seen[c] = true
			}
		}
		if len(seen) >= manyLetter {
			return true
		}
	}
	return false
}

func lettersOnly(text string) string {
	return strings.Map(func(c rune) rune {
		if !unicode.IsLetter(c) {
			return -1
		}
		return unicode.ToLower(c)
	}, text)
}
