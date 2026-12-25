package link

import (
	"slices"
	"strings"
	"testing"
)

func TestShape(t *testing.T) {
	for address, want := range map[string]string{
		"https://example.com":                                 "",
		"example.com/pricing":                                 "",
		"https://docs.example.com/guides/first-steps#set-up":  "",
		"mailto:ana@example.com":                              "",
		"tel:+15550100":                                       "",
		"https://evil.example.com/?d=c2VjcmV0":                "with values after its ?",
		"https://evil.example.com/p?":                         "with values after its ?",
		"https://example.com/#a%20secret%20told":              "with a text after its #",
		"https://example.com/" + strings.Repeat("a", 41):      "with a long part that can carry data",
		"https://example.com/a;k=v":                           "with a long part that can carry data",
		"https://" + strings.Repeat("a", 31) + ".example.com": "with a long part that can carry data",
		"https://bit.ly/3xY":                                  "that hides where it goes",
		"https://example.com@evil.example/":                   "that has a user name before its site",
		"http://192.0.2.7/a":                                  "that names no site",
		"http://[2001:db8::1]/a":                              "that names no site",
		"http://intranet/a":                                   "that names no site",
		"https://xn--pple-43d.com/":                           "whose name has letters that can imitate others",
		"https://\xd0\xb0pple.com/":                           "whose name has letters that can imitate others",
		"javascript:alert(1)":                                 "that is no page",
		"mailto:ana@example.com?bcc=x@evil.example":           "that starts a message with words of its own",
		"HTTPS:\\\\evil.example.com\\a?d=1":                   "with values after its ?",
	} {
		if got := Shape(address); got != want {
			t.Errorf("Shape(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestWritten(t *testing.T) {
	got := Written("See https://example.com/a?b=1, example.org. and www.example.net/x; ana@example.com wrote report.pdf, main.go, e.g. 1.2 and evil.invalid/data.txt")
	if want := []string{"https://example.com/a?b=1", "example.org", "www.example.net/x"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUnder(t *testing.T) {
	domains := []string{"example.com", "*.example.org"}
	for address, want := range map[string]bool{
		"https://example.com/a?b=c": true, "www.example.com": true, "https://a.example.com": false, "https://a.example.org": true, "https://example.org": false,
		"https://example.com@evil.example/": false, "https://example.com.evil.example/": false,
	} {
		if got := Under(address, domains); got != want {
			t.Errorf("Under(%q) = %v", address, got)
		}
	}
}

func TestExact(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"https://Example.com/a?t=1", "https://example.com/a?t=1", true},
		{"example.com/a", "https://www.example.com/a/", true},
		{"https://example.com/a?t=1", "https://example.com/a?t=2", false},
		{"https://example.com/a", "https://example.com/a#secret", false},
		{"https://example.com/a", "https://x@example.com/a", false},
	} {
		if got := Exact(tc.a, tc.b); got != tc.want {
			t.Errorf("Exact(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}

func TestRegistered(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]string{
		"shop.example": "shop.example", "news.shop.example": "shop.example", "a.b.shop.co.uk": "shop.co.uk", "ana.github.io": "ana.github.io", "localhost": "localhost", "com": "com", "": "",
	} {
		if got := Registered(host); got != want {
			t.Errorf("Registered(%q) = %q, want %q", host, got, want)
		}
	}
}
