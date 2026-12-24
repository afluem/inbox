package mail

import (
	"regexp"
	"strings"
	"unicode"
)

const maxIntro = 600

var (
	folded = strings.NewReplacer("\u00a0", " ", "\u202f", " ", "\u3000", " ", "\uff1a", ":", "\u3001", ",", "\uff0c", ",", "\u060c", ",", "\u200e", "", "\u200f", "", "\u061c", "", "\ufeff", "")

	quoteIntro = regexp.MustCompile(`(?i)^(?:` + strings.Join([]string{
		`on .+ wrote ?:`,
		`(?:em|no dia|a) .+ escreveu ?:`,
		`.+ escreveu (?:no dia .+|\(.+\)) ?:`,
		`el .+ escribi\x{f3} ?:`,
		`le .+ a \x{e9}crit ?:`,
		`am .+ schrieb .+:`,
		`.+ schrieb am .+:`,
		`il .+ ha scritto ?:`,
		`op .+ (?:schreef .+|het volgende geschreven ?):`,
		`.+ schreef op .+:`,
		`\d{4}\x{5e74}\d{1,2}\x{6708}\d{1,2}\x{65e5}.*<[^<>\s]+@[^<>\s]+> ?:`,
		`\d{4}/\d{1,2}/\d{1,2}.+\x{306e}\x{30e1}\x{30fc}\x{30eb} ?:`,
		`.+\x{66f8}\x{304d}\x{307e}\x{3057}\x{305f} ?:`,
		`.+(?:\x{5199}\x{9053}|\x{5beb}\x{9053}) ?:`,
		`.+(?:\x{c791}\x{c131}|\x{c4f4} \x{ae00}) ?:`,
		`(?:\x{43f}\x{43d}|\x{432}\x{442}|\x{441}\x{440}|\x{447}\x{442}|\x{43f}\x{442}|\x{441}\x{431}|\x{432}\x{441})\.?,? \d.+<[^<>\s]+@[^<>\s]+> ?:`,
		`.+ (?:\x{43d}\x{430}\x{43f}\x{438}\x{441}\x{430}\x{43b}\x{430}?|\x{43d}\x{430}\x{43f}\x{438}\x{441}\x{430}\x{43b}\(\x{430}\)|\x{43f}\x{438}\x{448}\x{435}\x{442}) ?:`,
		`\x{641}\x{64a} .+ \x{643}\x{62a}\x{628}\S* .+:`,
		`\x{641}\x{64a} .+ \x{628}\x{648}\x{627}\x{633}\x{637}\x{629} .+:`,
	}, "|") + `)$`)

	quoteLine = regexp.MustCompile(`(?i)^-{2,} ?(?:original message|forwarded message|mensagem original|mensaje original|message d'origine|message original|urspr\x{fc}ngliche nachricht|messaggio originale|oorspronkelijk bericht|\x{5143}\x{306e}\x{30e1}\x{30c3}\x{30bb}\x{30fc}\x{30b8}|\x{539f}\x{59cb}\x{90ae}\x{4ef6}|\x{539f}\x{59cb}\x{90f5}\x{4ef6}|\x{c6d0}\x{bcf8} \x{ba54}\x{c2dc}\x{c9c0}|\x{438}\x{441}\x{445}\x{43e}\x{434}\x{43d}\x{43e}\x{435} \x{441}\x{43e}\x{43e}\x{431}\x{449}\x{435}\x{43d}\x{438}\x{435}|\x{627}\x{644}\x{631}\x{633}\x{627}\x{644}\x{629} \x{627}\x{644}\x{623}\x{635}\x{644}\x{64a}\x{629}) ?-{2,}$`)

	quoteFrom = regexp.MustCompile(`(?i)^(?:from|de|von|da|van|\x{5dee}\x{51fa}\x{4eba}|\x{53d1}\x{4ef6}\x{4eba}|\x{5bc4}\x{4ef6}\x{8005}|\x{bcf4}\x{b0b8} \x{c0ac}\x{b78c}|\x{43e}\x{442}|\x{645}\x{646}) ?: ?\S`)
	quoteSent = regexp.MustCompile(`(?i)^(?:sent|date|enviada em|enviado em|enviado el|enviado|envoy\x{e9}|gesendet|inviato|verzonden|datum|data|fecha|\x{9001}\x{4fe1}\x{65e5}\x{6642}|\x{53d1}\x{9001}\x{65f6}\x{95f4}|\x{5bc4}\x{4ef6}\x{65e5}\x{671f}|\x{bcf4}\x{b0b8} \x{b0a0}\x{c9dc}|\x{43e}\x{442}\x{43f}\x{440}\x{430}\x{432}\x{43b}\x{435}\x{43d}\x{43e}|\x{434}\x{430}\x{442}\x{430}|\x{62a}\x{645} \x{627}\x{644}\x{625}\x{631}\x{633}\x{627}\x{644}|\x{627}\x{644}\x{62a}\x{627}\x{631}\x{64a}\x{62e}) ?: ?\S`)

	quoteAddress = regexp.MustCompile(`<[^<>\s]+@[^<>\s]+>`)
)

// WithoutQuote answers text up to the earlier messages quoted below it:
// the line a mail program writes above a quote, in the languages of the
// common ones, the line or the headers Outlook writes above an original
// message, or quoted lines at the end.
func WithoutQuote(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		if introduces(lines, i) {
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

func introLine(lines []string, i int) string {
	if i >= len(lines) || len(lines[i]) > maxIntro {
		return ""
	}
	return strings.TrimSpace(folded.Replace(lines[i]))
}

// introduces reports whether a quote starts at line i. A sentence that
// ends as an introduction does is one only with a date in it and either
// the address of who wrote or a quoted line after it.
func introduces(lines []string, i int) bool {
	line := introLine(lines, i)
	if line == "" {
		return false
	}
	next := introLine(lines, i+1)
	if quoteLine.MatchString(line) || quoteFrom.MatchString(line) && quoteSent.MatchString(next) {
		return true
	}
	for n, s := range []string{line, line + " " + next} {
		if n == 1 && next == "" {
			break
		}
		if !strings.HasSuffix(s, ":") || !strings.ContainsFunc(s, unicode.IsDigit) || !quoteIntro.MatchString(s) {
			continue
		}
		if quoteAddress.MatchString(s) {
			return true
		}
		for _, after := range lines[min(i+n+1, len(lines)):] {
			if after = strings.TrimSpace(after); after != "" {
				if strings.HasPrefix(after, ">") {
					return true
				}
				break
			}
		}
	}
	return false
}
