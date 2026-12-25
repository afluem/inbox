package mail

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	// maxTwins is how many texts for Outlook the reader keeps of a page.
	maxTwins = 64

	// drawn stands for the colors that Outlook draws behind a text, which
	// the reader does not know.
	drawn = `<div style="background:#787878">`
)

// forOutlook is the start of a comment that only Outlook for Windows reads
// as a part of the page.
var forOutlook = regexp.MustCompile(`(?i)^\s*\[if\s[^\]!]*\bmso\b[^\]!]*\]>`)

// letters answers what a comparison of two short texts counts.
func letters(text string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsNumber(c) {
			return c
		}
		return -1
	}, fold(text))
}

// twinsOf answers the texts that a page has for Outlook alone. A button is
// often there twice: drawn for Outlook in such a comment, and as a link that
// "mso-hide" keeps from it. A long text, or one with a word for the program
// that reads the mail, is no button.
func twinsOf(source string) []string {
	var out []string
	z := html.NewTokenizer(strings.NewReader(source))
	for len(out) < maxTwins {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.CommentToken:
			comment := string(z.Text())
			at := forOutlook.FindStringIndex(comment)
			if at == nil {
				continue
			}
			shown := plain(fromHTML(drawn+strings.ReplaceAll(comment[at[1]:], "<!--", " "), "").text)
			if counts(shown) && utf8.RuneCountInString(shown) <= maxPreheader && !directing.MatchString(shown) {
				out = append(out, letters(shown))
			}
		}
	}
	return out
}

// echoed reports whether Outlook shows a text that it hides here at another
// place: whether the text goes on where the one before it in the same
// element stopped in a twin, or starts a twin that nothing had yet.
func (r *reader) echoed(text string) bool {
	if !r.paired {
		r.paired, r.twins = true, twinsOf(r.source)
	}
	words := letters(text)
	if !r.matched || r.outlook == 0 {
		i := slices.IndexFunc(r.twins, func(twin string) bool { return strings.HasPrefix(twin, words) })
		if i < 0 {
			return false
		}
		r.matched, r.twin = true, r.twins[i]
		r.twins = slices.Delete(r.twins, i, i+1)
	}
	rest, ok := strings.CutPrefix(r.twin, words)
	if ok {
		r.twin = rest
	}
	return ok
}
