// Package names compares the names of people as somebody reads them, with
// letters that look alike as one.
package names

import (
	"slices"
	"strings"
	"unicode"
)

const (
	latin1    = "aaaaaaaceeeeiiiidnooooo/ouuuuypy"
	extendedA = "aaaaaa" + "cccccccc" + "dddd" + "eeeeeeeeee" + "gggggggg" + "hhhh" + "iiiiiiiiii" + "ii" + "jj" + "kkk" + "llllllllll" + "nnnnnnnnn" + "oooooooo" +
		"rrrrrr" + "ssssssss" + "tttttt" + "uuuuuuuuuuuu" + "ww" + "yyy" + "zzzzzz" + "s"
)

var alike = map[rune]rune{
	'0': 'o', '1': 'l', '3': 'e', '5': 's',
	0x0430: 'a', 0x0435: 'e', 0x043e: 'o', 0x0440: 'p', 0x0441: 'c', 0x0443: 'y', 0x0445: 'x', 0x0456: 'i', 0x0458: 'j', 0x0455: 's', 0x04bb: 'h',
	0x0501: 'd', 0x051b: 'q', 0x051d: 'w', 0x043a: 'k', 0x0261: 'g', 0x0131: 'i',
	0x03b1: 'a', 0x03bf: 'o', 0x03bd: 'v', 0x03c1: 'p', 0x03b9: 'i', 0x03ba: 'k', 0x03c5: 'u',
}

// Skeleton answers a name with every letter that looks like another one
// written as that one: accents go, a digit is the letter it stands for,
// and Cyrillic and Greek letters are the Latin ones they imitate.
func Skeleton(name string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case alike[c] != 0:
			return alike[c]
		case c >= 0xe0 && c <= 0xff && latin1[c-0xe0] != '/':
			return rune(latin1[c-0xe0])
		case c >= 0x100 && c <= 0x17f:
			return rune(extendedA[c-0x100])
		}
		return c
	}, strings.ToLower(name))
}

// Keys answers the forms in which the name of a person is compared: as it
// is written, and with the last name first or the first one last. A name
// of one word says too little and has none.
func Keys(name string) []string {
	words := strings.FieldsFunc(Skeleton(name), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsMark(c) && c != '\'' && c != '-' })
	if len(words) < 2 {
		return nil
	}
	n := len(words)
	keys := []string{strings.Join(words, " ")}
	for _, turned := range []string{strings.Join(append([]string{words[n-1]}, words[:n-1]...), " "), strings.Join(append(slices.Clone(words[1:]), words[0]), " ")} {
		if !slices.Contains(keys, turned) {
			keys = append(keys, turned)
		}
	}
	return keys
}

// Key answers the first of the Keys of a name, or "".
func Key(name string) string {
	if keys := Keys(name); keys != nil {
		return keys[0]
	}
	return ""
}
