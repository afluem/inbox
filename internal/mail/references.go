package mail

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/afluem/inbox/internal/link"
)

// Reference is an address in the HTML of a message to send. Loads says
// that a mail program may ask its site for something when it shows the
// message, before anybody clicks.
type Reference struct {
	URL   string
	Text  string
	Loads bool
}

const (
	// maxAddresses is how many addresses References answers.
	maxAddresses = 500

	sniffed = 512
)

var (
	// carried are the schemes of what comes with the message itself.
	carried = []string{"data", "cid", "about"}
	// texts are attributes whose value is a text and no address.
	texts    = []string{"alt", "title", "class", "id", "name", "content", "summary", "value", "placeholder", "label", "abbr", "lang", "itemtype", "itemid", "vocab", "typeof", "property", "prefix"}
	inStyle  = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)"']*))\s*\)?|@import\s+(?:"([^"]*)"|'([^']*)')|image-set\(\s*(?:"([^"]*)"|'([^']*)')`)
	cssNote  = regexp.MustCompile(`(?s)/\*.*?(?:\*/|$)`)
	cssCode  = regexp.MustCompile(`\\([0-9a-fA-F]{1,6}[ \t\r\n\f]?|.)`)
	refresh  = regexp.MustCompile(`(?i)url\s*=\s*['"]?([^'"]+)`)
	schemed  = regexp.MustCompile(`^(?i)[a-z][a-z0-9+.-]*:`)
	launched = regexp.MustCompile(`^(?:MZ|\x7fELF|#!)`)
)

// References answers every address in the HTML of a message to send, also
// in its styles, in the comments that some programs read as HTML, and in
// elements that no reader shows. An address in a place it does not know
// counts as one that loads. One without a site, such as logo.png, leads
// nowhere from a message.
func References(source string) []Reference {
	var out []Reference
	add := func(address string, loads bool) bool {
		address = link.Href(address)
		if !schemed.MatchString(address) || len(out) == maxAddresses {
			return false
		}
		if scheme, _, _ := strings.Cut(strings.ToLower(address), ":"); loads && slices.Contains(carried, scheme) {
			return false
		}
		out = append(out, Reference{URL: address, Loads: loads})
		return true
	}
	style := func(css string) {
		css = cssCode.ReplaceAllStringFunc(cssNote.ReplaceAllString(css, ""), func(code string) string {
			n, err := strconv.ParseInt(strings.TrimSpace(code[1:]), 16, 32)
			if err != nil {
				return code[1:]
			}
			return string(rune(n))
		})
		for _, m := range inStyle.FindAllStringSubmatch(css, -1) {
			add(strings.Join(m[1:], ""), true)
		}
	}
	z := html.NewTokenizer(strings.NewReader(source))
	open, sheet := -1, false
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return out
		}
		t := z.Token()
		switch kind {
		case html.CommentToken:
			if strings.Contains(strings.ToLower(t.Data), "[if") {
				out = append(out, References(t.Data)...)
			}
		case html.TextToken:
			if sheet {
				style(t.Data)
			} else if open >= 0 {
				out[open].Text += t.Data
			}
		case html.EndTagToken:
			if t.DataAtom == atom.A {
				open = -1
			}
			sheet = false
		case html.StartTagToken, html.SelfClosingTagToken:
			sheet = t.DataAtom == atom.Style
			anchor := t.DataAtom == atom.A || t.DataAtom == atom.Area
			if t.DataAtom == atom.A {
				open = -1
			}
			for _, a := range t.Attr {
				switch key := strings.ToLower(a.Key); {
				case key == "style":
					style(a.Val)
				case key == "srcset", key == "imagesrcset", key == "ping", key == "archive":
					for one := range strings.FieldsFuncSeq(a.Val, func(c rune) bool { return c == ',' || c <= ' ' }) {
						add(one, true)
					}
				case t.DataAtom == atom.Meta && key == "content":
					if m := refresh.FindStringSubmatch(a.Val); m != nil {
						add(m[1], true)
					}
				case slices.Contains(texts, key) || strings.HasPrefix(key, "xmlns") || strings.HasPrefix(key, "data-") || strings.HasPrefix(key, "aria-"):
				case anchor && key == "href" || key == "cite" || key == "longdesc":
					if add(a.Val, false) && t.DataAtom == atom.A && key == "href" {
						open = len(out) - 1
					}
				default:
					add(a.Val, true)
				}
			}
		}
	}
}

// Kind answers what the bytes of a file say that it is: a type without
// parameters, or "" when they say nothing sure.
func Kind(content []byte) string {
	head := string(content[:min(len(content), sniffed)])
	low := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(head, "\xef\xbb\xbf")))
	switch {
	case strings.HasPrefix(low, "begin:vcalendar"):
		return "text/calendar"
	case strings.HasPrefix(low, "<svg"), strings.HasPrefix(low, "<?xml") && strings.Contains(low, "<svg"):
		return "image/svg+xml"
	case launched.MatchString(head):
		return "application/x-executable"
	}
	kind, _, _ := strings.Cut(http.DetectContentType(content), ";")
	if kind == "application/octet-stream" || kind == "text/plain" {
		return ""
	}
	return kind
}
