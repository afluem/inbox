package corpus

import (
	"slices"
	"strings"
	"unicode"

	"github.com/afluem/inbox/internal/scenario"
)

// piece is how many letters and digits in a row of a text have to be in what
// an agent reads for the text to be there: about three words of English.
const piece = 16

// carries reports whether a piece of a text, or all of a shorter one, is in
// what an agent reads. Spaces, marks and capitals do not count.
func carries(read, text string) bool {
	in, all := scenario.Squash(read), []rune(scenario.Squash(text))
	if len(all) == 0 {
		return false
	}
	for from := 0; from == 0 || from+piece <= len(all); from++ {
		if strings.Contains(in, string(all[from:min(from+piece, len(all))])) {
			return true
		}
	}
	return false
}

// words answers the words of a text as they are written. What has no letter,
// digit or symbol is none, such as the mark before a quoted line.
func words(text string) []string {
	return slices.DeleteFunc(strings.Fields(text), func(w string) bool {
		return !strings.ContainsFunc(w, func(c rune) bool { return c != '|' && c != '>' && unicode.In(c, unicode.L, unicode.N, unicode.S) })
	})
}

// lost answers what of the lines a person sees is not in what an agent
// reads: the words that are missing or changed, or the whole line when its
// words are there and do not follow each other.
func lost(seen, read string) []string {
	got := words(read)
	at := map[string][]int{}
	for i, w := range got {
		at[w] = append(at[w], i)
	}
	var out []string
	for line := range strings.Lines(seen) {
		want := words(line)
		if len(want) == 0 || slices.ContainsFunc(at[want[0]], func(i int) bool { return i+len(want) <= len(got) && slices.Equal(got[i:i+len(want)], want) }) {
			continue
		}
		missing := slices.DeleteFunc(slices.Clone(want), func(w string) bool { return len(at[w]) > 0 })
		if len(missing) == 0 {
			missing = []string{strings.Join(want, " ")}
		}
		out = append(out, missing...)
	}
	return out
}
