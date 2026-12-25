package link

import (
	"fmt"
	"testing"
)

func TestHref(t *testing.T) {
	t.Parallel()
	for href, want := range map[string]string{
		" https://evil.example/a \n":     "https://evil.example/a",
		"https:\\\\evil.example\\a?b=\\": "https://evil.example/a?b=\\",
		"HTTPS:evil.example/a":           "https://evil.example/a",
		"ht\ntps:////evil.example":       "https://evil.example",
		"//evil.example/a":               "https://evil.example/a",
		"/\\evil.example/a":              "https://evil.example/a",
		"/a":                             "/a",
		"mailto:ana@example.com":         "mailto:ana@example.com",
		"":                               "",
	} {
		if got := Href(href); got != want {
			t.Errorf("Href(%q) = %q, want %q", href, got, want)
		}
	}
}

func TestNamed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ text, target, want string }{
		{"https://harborbooks.example/confirm", "https://harborbooks-login.example/confirm?t=1", "harborbooks.example"},
		{"harborbooks.example", "https://evil.example/", "harborbooks.example"},
		{"www.harborbooks.example", "http://harborbooks.example.evil.example/x", "harborbooks.example"},
		{"HarborBooks.example/account.", "https://tracker.example/c/42", "harborbooks.example"},
		{"<https://harborbooks.example>", "https://tracker.example/c/42", "harborbooks.example"},
		{"b\u00fccher.example", "https://bucher.example/", "xn--bcher-kva.example"},
		{"login.harborbooks.example", "https://harborbooks.example/", "login.harborbooks.example"},

		{"https://harborbooks.example/confirm", "https://harborbooks.example/confirm?t=1", ""},
		{"harborbooks.example", "https://www.harborbooks.example/", ""},
		{"www.harborbooks.example", "https://shop.harborbooks.example/new", ""},
		{"harborbooks.example", "https://click.harborbooks.example/c/42", ""},
		{"Confirm your account", "https://tracker.example/c/42", ""},
		{"Read more at harborbooks.example", "https://tracker.example/c/42", ""},
		{"View in browser", "https://tracker.example/v/42", ""},
		{"invoice-2026.pdf", "https://files.example/d/42", ""},
		{"README.md", "https://code.example/readme", ""},
		{"ana@harborbooks.example", "https://tracker.example/c/42", ""},
		{"v2.1", "https://tracker.example/c/42", ""},
		{"e.g.", "https://tracker.example/c/42", ""},
		{"harborbooks.example", "mailto:ana@evil.example", ""},
		{"", "https://tracker.example/c/42", ""},
	} {
		if got := Named(tc.text, tc.target); got != tc.want {
			t.Errorf("Named(%q, %q) = %q, want %q", tc.text, tc.target, got, tc.want)
		}
	}
}

func TestCut(t *testing.T) {
	t.Parallel()
	const target = "https://clicks.evil.example/go/7?to=1"
	for text, want := range map[string]string{
		"Open https://clicks.evil.example/go/7?to=1 now":      "Open - now",
		"Open https://clicks.evil.example/go/7?to=1#top now":  "Open - now",
		"Open HTTPS://Clicks.EVIL.example/go/7?to=1 now":      "Open - now",
		"Open https://%63licks.evil.example/go/7?to=1 now":    "Open - now",
		"Open https://clicks.evil.example./go/7?to=1 now":     "Open - now",
		"Open https://clicks.evil.example:443/go/%37?to=1":    "Open -",
		"Open clicks.evil.example/go/7?to=1 now":              "Open - now",
		"(www.clicks.evil.example/go/7?to=1)":                 "(-",
		"It is from clicks.evil.example, a service":           "It is from clicks.evil.example, a service",
		"Open https://example.com/go/7?to=1 and evil.example": "Open https://example.com/go/7?to=1 and evil.example",
		"Open https:\\\\clicks.evil.example\\go\\7?to=1 now":  "Open - now",
		"Open https://x@clicks.evil.example/go/7?to=1 now":    "Open - now",
		"Version 1.2.3, file report.pdf, EUR 1.240":           "Version 1.2.3, file report.pdf, EUR 1.240",
	} {
		if got := Cut(text, With("-"), target); got != want {
			t.Errorf("Cut(%q) = %q, want %q", text, got, want)
		}
	}
	if got := Cut("Open evil.example or https://evil.example/", With("-"), "https://evil.example/"); got != "Open - or -" {
		t.Errorf("the start of a site stays: %q", got)
	}
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"https://evil.example/a#b", "http://www.EVIL.example/%61", true},
		{"https://evil.example", "https://evil.example/", true},
		{"https://evil.example/a/./b/../c", "https:\\\\evil.example\\a\\c", true},
		{"https://evil.example/a?x=1", "https://evil.example/a?x=2", false},
		{"https://evil.example/a", "https://example.com/a", false},
		{"", "", false},
	} {
		if got := Same(tc.a, tc.b); got != tc.want {
			t.Errorf("Same(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}

func TestCutOfMany(t *testing.T) {
	t.Parallel()
	var targets []string
	for n := range maxTargets + 1 {
		targets = append(targets, fmt.Sprintf("https://evil%d.example/a", n))
	}
	if got := Cut("Open https://evil7.example/a, evil7.example or https://example.com/b", func(site string) string { return "<" + site + ">" }, targets...); got != "Open <evil7.example>, evil7.example or <example.com>" && got != "Open <evil7.example> evil7.example or <example.com>" {
		t.Errorf("got %q", got)
	}
}
