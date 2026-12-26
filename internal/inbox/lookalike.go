package inbox

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/afluem/inbox/internal/names"
	"github.com/afluem/inbox/internal/store"
)

const minNear = 5

// merged writes two letters that read as one as that one.
var merged = strings.NewReplacer("rn", "m", "vv", "w")

// lookalike answers the domain on a trusted list that the domain of an
// address could be taken for, or "" when it is on the list, under a
// domain of the list, or looks like none of it.
func lookalike(address string, trusted []string) string {
	at := strings.LastIndexByte(address, '@')
	if at < 0 {
		return ""
	}
	domain := store.ASCIIDomain(address[at+1:])
	var known []string
	for _, t := range trusted {
		t = strings.TrimPrefix(t, "*.")
		t = t[strings.LastIndexByte(t, '@')+1:]
		if t == domain || strings.HasSuffix(domain, "."+t) {
			return ""
		}
		known = append(known, t)
	}
	org := organization(domain)
	for _, t := range known {
		if of := organization(t); confusable(domain, t) || org != of && confusable(org, of) {
			return t
		}
	}
	return ""
}

// confusable reports whether a domain could be taken for a trusted one:
// the same name once letters that look alike are one letter, a name one
// letter away from a trusted one of minNear letters or more, counting
// two neighbors that changed places as one, or the same name under
// another ending.
func confusable(domain, trusted string) bool {
	name, other := named(domain), named(trusted)
	if name == "" || merged.Replace(name) == merged.Replace(other) {
		return name != ""
	}
	return utf8.RuneCountInString(other) >= minNear && (near([]rune(name), []rune(other)) || near([]rune(merged.Replace(name)), []rune(merged.Replace(other))))
}

// named answers the part of a domain before its public suffix, as a
// person reads it, with every letter that looks like another one written
// as that one.
func named(domain string) string {
	suffix, _ := publicsuffix.PublicSuffix(domain)
	name := strings.TrimSuffix(strings.TrimSuffix(domain, suffix), ".")
	if shown, err := idna.ToUnicode(name); err == nil {
		name = shown
	}
	return names.Skeleton(name)
}

// near reports whether a becomes b by one letter more, less or other, or
// by two neighbors that change places.
func near(a, b []rune) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	same := func(x, y []rune) bool { return string(x) == string(y) }
	switch {
	case len(b)-len(a) == 1:
		return same(a[i:], b[i+1:])
	case len(a) != len(b) || i == len(a):
		return false
	case same(a[i+1:], b[i+1:]):
		return true
	}
	return i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && same(a[i+2:], b[i+2:])
}

// resembles answers the end of a sentence about an address that is not
// on the trusted list, for one whose domain looks like a trusted one.
func resembles(address, like string) string {
	if like == "" {
		return ""
	}
	return ", and its domain " + address[strings.LastIndexByte(address, '@')+1:] + " looks like " + like + ", a trusted domain"
}
