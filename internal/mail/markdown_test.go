package mail

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFormatted(t *testing.T) {
	for _, tc := range []struct {
		name, source, text string
		page               []string
	}{
		{"a list", "The order:\n- 2 lamps\n- 1 cable\n  - 3 m\n\nBest,\nAna", "The order:\n\n- 2 lamps\n- 1 cable\n  - 3 m\n\nBest,\nAna", []string{"<ul", ">2 lamps</li>", ">Best,<br>\nAna</p>"}},
		{"a list with numbers", "3. One\n4. Two\n\n   More", "3. One\n\n4. Two\n\n   More", []string{`<ol start="3"`, ">More</p>"}},
		{"bold, italics and code", "**Friday** at *ten*, `a < b`", "Friday at ten, a < b", []string{"<strong>Friday</strong>", "<em>ten</em>", "a &lt; b</code>"}},
		{"a heading", "## Prices\n\nNone", "Prices\n\nNone", []string{"<h2", ">Prices</h2>"}},
		{"a link with words", "See [the order](https://shop.example/a?b=1&c=2).", "See the order (https://shop.example/a?b=1&c=2).", []string{`<a href="https://shop.example/a?b=1&amp;c=2">the order</a>`}},
		{"a link with its address", "**Now** [shop.example](https://shop.example/)", "Now shop.example", []string{`<a href="https://shop.example/">shop.example</a>`}},
		{"a link with the address of another page", "[https://bank.example](https://evil.example)", "https://bank.example (https://evil.example)", []string{`<a href="https://evil.example">https://bank.example</a>`}},
		{"a link that runs code", "[here](javascript:alert(1))", "here (javascript:alert(1))", []string{">here (javascript:alert(1))</p>"}},
		{"an address to write to", "[Ana](mailto:ana@example.com)", "Ana (ana@example.com)", []string{`<a href="mailto:ana@example.com">Ana</a>`}},
		{"a picture", "![The plan](https://shop.example/a.png)", "The plan (https://shop.example/a.png)", []string{`<a href="https://shop.example/a.png">The plan</a>`}},
		{"a quote", "> One\n> two\n\nYes", "> One\n> two\n\nYes", []string{"<blockquote", ">One<br>\ntwo</p>"}},
		{"code", "```sh\na  <b>\n\nc\n```", "a  <b>\n\nc", []string{"<pre", ">a  &lt;b&gt;\n\nc</pre>"}},
		{"a table", "| Item | Price |\n| --- | --: |\n| Lamp, *red* | 12 |", "Item       Price\nLamp, red  12", []string{"<table", "text-align:left;padding-right:16px\">Item</th>", "font-size:14px", "text-align:right\">12</td>"}},
		{"HTML", "**a** <b onclick=x>b</b> <!-- c -->\n\n<script>d</script>", "a <b onclick=x>b</b> <!-- c -->\n\n<script>d</script>", []string{"&lt;b onclick=x&gt;b&lt;/b&gt; &lt;!-- c --&gt;", "&lt;script&gt;d&lt;/script&gt;"}},
		{"signs that are written out", "**a** \\*b\\* &lt;c&gt; 5 * 3", "a *b* <c> 5 * 3", []string{"</strong> *b* &lt;c&gt; 5 * 3"}},
		{"a script read from the right", "- مرحبا\n- شكرا", "- مرحبا\n- شكرا", []string{`dir="rtl"`, "padding-right:24px"}},
		{"signs of a sum beside a format", "**a** 2*3*4 is 2**3 * 4**1, x*y*z", "a 2*3*4 is 2**3 * 4**1, x*y*z", []string{"</strong> 2*3*4 is 2**3 * 4**1, x*y*z"}},
		{"an address of another kind", "**a** <javascript:alert(1)> ftp://shop.example/a", "a <javascript:alert(1)> ftp://shop.example/a", []string{"&lt;javascript:alert(1)&gt; ftp://shop.example/a</p>"}},
		{"paragraphs", "Hello,\n\nit is https://shop.example/a.\n\nBest,\nAna", "", nil},
		{"a name after a dash", "Thank you.\n\n- Ana", "", nil},
		{"a sentence that starts with a year", "2026. It was a good year.", "", nil},
		{"a line under a name", "Ana\n---\nShop", "", nil},
		{"spaces before a line", "Hello\n\n    Ana", "", nil},
		{"signs inside words", "a_b_c 2*3*4 #1 C:\\*", "", nil},
		{"what looks like the address of a link", "[1]: https://shop.example/a", "", nil},
		{"HTML alone", "<b>a</b>", "", nil},
	} {
		text, page := Formatted(tc.source)
		if tc.page == nil {
			tc.text = tc.source
		}
		if text != tc.text || (page == "") != (tc.page == nil) {
			t.Errorf("%s: the text is %q, want %q; the page is %s", tc.name, text, tc.text, page)
		}
		for _, part := range tc.page {
			if !strings.Contains(page, part) {
				t.Errorf("%s: no %s in %s", tc.name, part, page)
			}
		}
	}
}

func TestFormattedInTime(t *testing.T) {
	for name, source := range map[string]string{
		"brackets": strings.Repeat("[", 500_000), "quotes": strings.Repeat("> ", 250_000), "signs": strings.Repeat("*a_ ", 125_000),
		"signs in paragraphs": strings.Repeat(strings.Repeat("*a_ ", 4000)+"\n\n", 6), "links in paragraphs": strings.Repeat(strings.Repeat("[a](", 4000)+"\n\n", 6),
		"lists in quotes": strings.Repeat("> - ", 20_000) + "a", "a long table": "|a|b|\n|-|-|\n" + strings.Repeat("|", 90_000),
	} {
		start := time.Now()
		if text, _ := Formatted(source); time.Since(start) > 20*time.Second || text == "" {
			t.Errorf("%s: %v, a text of %d bytes", name, time.Since(start), len(text))
		}
	}
}

func FuzzFormatted(f *testing.F) {
	for _, seed := range []string{
		"- a\n  - b\n\n1. c", "**a** [b](https://c.example) ![d](https://e.example/f.png)", "| a | b |\n|--|:-:|\n| c | d |", "> a\n>\n> - b", "```\na\n```\n# b", "<img src=https://a.example> *b*", "- [a](data:text/html,b)\n- &#8203;c",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		source = Shown(strings.ToValidUTF8(source, ""))
		text, page := Formatted(source)
		if page == "" {
			if text != source {
				t.Errorf("a text without a format became %q", text)
			}
			return
		}
		page = Shown(page)
		if fromHTML(page, "").hidden {
			t.Errorf("the page hides words: %s", page)
		}
		if slices.ContainsFunc(References(page), func(r Reference) bool {
			return r.Loads || !strings.HasPrefix(strings.ToLower(r.URL), "http") && !strings.HasPrefix(strings.ToLower(r.URL), "mailto:") && !strings.HasPrefix(strings.ToLower(r.URL), "tel:")
		}) {
			t.Errorf("the page loads or opens something else: %s", page)
		}
	})
}
