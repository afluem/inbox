package mail

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The styles of a label, and of what it stands in and over. Those of an
// element that are important win over every rule of a style sheet, so each
// one says all that could hide the label. The text in the label has its own,
// since a rule for the first line of the box would style what is in it.
const (
	labelBox = "all:initial!important;display:block!important;visibility:visible!important;opacity:1!important;position:relative!important;z-index:2147483647!important;" +
		"top:auto!important;right:auto!important;bottom:auto!important;left:auto!important;order:-2147483647!important;float:none!important;clear:both!important;transform:none!important;" +
		"filter:none!important;clip:auto!important;clip-path:none!important;width:auto!important;height:auto!important;max-width:none!important;max-height:none!important;overflow:visible!important;" +
		"margin:0 0 16px 0!important;padding:8px 12px!important;border:0!important;text-indent:0!important;text-align:left!important;white-space:normal!important;" + labelInk
	labelInk = "color:#1f1f1f!important;background:#f2f2f2!important;font-family:sans-serif!important;font-size:13px!important;line-height:20px!important;letter-spacing:normal!important"
	labelTop = "all:initial!important;display:inline!important;visibility:visible!important;opacity:1!important;" + labelInk

	// labelUnder are the styles of the box with what the writer wrote. All
	// in it is under the label, however high it says to stand.
	labelUnder = "all:unset!important;display:block!important;visibility:visible!important;opacity:1!important;position:relative!important;z-index:0!important;top:auto!important;right:auto!important;" +
		"bottom:auto!important;left:auto!important;float:none!important;clear:both!important;transform:none!important;filter:none!important;clip-path:none!important;width:auto!important;height:auto!important;" +
		"max-width:none!important;max-height:none!important;overflow:visible!important;margin:0!important;padding:0!important;border:0!important;background:none!important;color:inherit!important;" +
		"font-size:inherit!important;line-height:inherit!important;letter-spacing:inherit!important;text-indent:inherit!important;white-space:inherit!important"

	// labelRoom are the styles of the page and its body, so that neither puts
	// anything before the label, cuts it off nor makes it small.
	labelRoom = "display:block!important;visibility:visible!important;opacity:1!important;position:static!important;float:none!important;height:auto!important;min-height:0!important;max-height:none!important;overflow:visible!important;" +
		"columns:auto!important;writing-mode:horizontal-tb!important;zoom:1!important;scale:none!important;clip-path:none!important;-webkit-mask:none!important;mask:none!important;filter:none!important;" +
		"mix-blend-mode:normal!important;transition:none!important;animation:none!important;margin-top:0!important;padding-top:0!important;border-top:0!important;background-image:none!important"

	// labelHead is the style of the head of a page, since a rule could show
	// the title over the label.
	labelHead = "display:none!important"
)

// closed is a style attribute after which another declaration can stand: it
// leaves no string, bracket or comment open.
var closed = regexp.MustCompile(`^(?:[^"'(){}\[\]\\*]|"[^"\\\n]*"|'[^'\\\n]*'|\((?:[^"'()\\*]|"[^"\\\n]*"|'[^'\\\n]*')*\))*$`)

// mostLabels is how many labels at the top of a page the instance takes
// away one after the other.
const mostLabels = 3

// Labelled answers the text and the HTML of a message with a label at the
// top. Known are the sentences that the instance uses as one: what the
// writer put there of them goes, so that a label never stands twice. The
// HTML is "" when a person who reads it might not see the label first.
func Labelled(text, source, label string, known ...string) (string, string) {
	known = append(known, label)
	if text = strings.TrimLeftFunc(unlabelled(text, known), unicode.IsSpace); text != "" {
		text = "\n\n" + text
	}
	if source != "" {
		source = under(source, label, known)
	}
	return label + text, source
}

// under answers a page with a label as the first thing in its body and all
// else in a box after it, or "" when the label might not be what a person
// sees first.
func under(source, label string, known []string) string {
	page, err := treeOf(source)
	if err != nil {
		return ""
	}
	root, head, body := partsOf(page)
	if body == nil {
		return ""
	}
	thin(page)
	for range mostLabels {
		clearLabel(body, known)
	}
	pin(root, labelRoom)
	pin(body, labelRoom)
	head.Attr = []html.Attribute{{Key: "style", Val: labelHead}}
	box := styled(atom.Div, labelUnder)
	for c := body.FirstChild; c != nil; c = body.FirstChild {
		body.RemoveChild(c)
		box.AppendChild(c)
	}
	for _, blank := range slices.Collect(root.ChildNodes()) {
		if blank != head && blank != body {
			root.RemoveChild(blank)
		}
	}
	top, says := styled(atom.Div, labelBox), styled(atom.Span, labelTop)
	says.AppendChild(&html.Node{Type: html.TextNode, Data: label})
	top.AppendChild(says)
	body.AppendChild(top)
	body.AppendChild(box)
	var out strings.Builder
	if err := html.Render(&out, page); err != nil || !stays(out.String(), label) || !leads(out.String(), label, known) {
		return ""
	}
	return out.String()
}

// leads reports whether a label is what a person reads first in a page,
// and only once, and whether anything follows it.
func leads(source, label string, known []string) bool {
	page := fromHTML(source, "")
	rest, ok := past(page.text, label)
	return ok && !page.veiled && unlabelled(rest, known) == rest && (strings.TrimSpace(rest) != "" || strings.Contains(source, "<img"))
}

// unlabelled answers a text without the labels at its start.
func unlabelled(text string, known []string) string {
	for {
		at := slices.IndexFunc(known, func(label string) bool { _, ok := past(text, label); return ok })
		if at < 0 {
			return text
		}
		text, _ = past(text, known[at])
	}
}

// past answers what follows a label at the start of a text, in any case and
// with any spaces between its words.
func past(text, label string) (rest string, ok bool) {
	words := strings.Fields(label)
	rest = text
	for i, word := range words {
		trimmed := strings.TrimLeftFunc(rest, unicode.IsSpace)
		if i > 0 && len(trimmed) == len(rest) {
			return text, false
		}
		end := 0
		for range utf8.RuneCountInString(word) {
			_, size := utf8.DecodeRuneInString(trimmed[end:])
			end += size
		}
		if !strings.EqualFold(trimmed[:end], word) {
			return text, false
		}
		rest = trimmed[end:]
	}
	return rest, len(words) > 0
}

// treeOf reads a page as a mail program does, which runs no scripts.
func treeOf(source string) (*html.Node, error) {
	return html.ParseWithOptions(strings.NewReader(source), html.ParseOptionEnableScripting(false))
}

// partsOf answers the page, its head and its body. The body is nil when the
// page has something else in its place.
func partsOf(page *html.Node) (root, head, body *html.Node) {
	for root = page.FirstChild; root != nil && root.DataAtom != atom.Html; {
		root = root.NextSibling
	}
	if root == nil {
		return nil, nil, nil
	}
	for n := range root.ChildNodes() {
		switch {
		case n.DataAtom == atom.Head:
			head = n
		case n.DataAtom == atom.Body && head != nil:
			body = n
		}
	}
	return root, head, body
}

func styled(tag atom.Atom, style string) *html.Node {
	return &html.Node{Type: html.ElementNode, DataAtom: tag, Data: tag.String(), Attr: []html.Attribute{{Key: "style", Val: style}}}
}

// styleOf answers the style of an element as it is written.
func styleOf(n *html.Node) string {
	if i := slices.IndexFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "style" }); i >= 0 {
		return n.Attr[i].Val
	}
	return ""
}

// pin puts styles after those that an element has.
func pin(n *html.Node, styles string) {
	style := styleOf(n)
	if !closed.MatchString(style) {
		style = ""
	}
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "style" })
	n.Attr = append(n.Attr, html.Attribute{Key: "style", Val: strings.TrimPrefix(style+";"+styles, ";")})
}

// thin takes out of a page what only some programs show or what comes from
// elsewhere: comments, which Outlook reads as a part of the page, scripts,
// style sheets of another place, and orders to the program in the head.
func thin(page *html.Node) {
	var out []*html.Node
	for n := range page.Descendants() {
		switch {
		case n.Type == html.CommentNode, n.DataAtom == atom.Script, n.DataAtom == atom.Link:
			out = append(out, n)
		case n.DataAtom == atom.Meta && slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "http-equiv" }):
			out = append(out, n)
		case n.Type == html.TextNode && n.Parent.DataAtom == atom.Style:
			n.Data = unimported(oneBreak.Replace(n.Data))
		}
	}
	for _, n := range out {
		n.Parent.RemoveChild(n)
	}
}

// unimported answers a style sheet without the ones it imports.
func unimported(sheet string) string {
	s := scanner{rest: sheet}
	var out strings.Builder
	for from := 0; ; {
		at := len(sheet) - len(s.rest)
		t := s.next()
		switch {
		case t.kind == tokEOF:
			return out.String() + sheet[from:]
		case t.kind == tokBlank || t.is("<!--") || t.is("-->"):
			continue
		case t.kind == tokAt:
			if _, end := s.until(token{kind: tokBlank}, "{;"); end == "{" {
				s.skip()
			} else if t.text == "import" {
				out.WriteString(sheet[from:at])
				from = len(sheet) - len(s.rest)
			}
		default:
			if _, end := s.until(t, "{"); end == "{" {
				s.skip()
			}
		}
	}
}

// clearLabel takes away the label that the first text of a page starts with.
func clearLabel(body *html.Node, known []string) {
	for n := range body.Descendants() {
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" && !slices.Contains(unread, n.Parent.DataAtom) {
			n.Data = unlabelled(n.Data, known)
			return
		}
	}
}

// lifting are the elements that can stand over the page, that take the place
// of its body, or that programs read in different ways.
var lifting = []atom.Atom{
	atom.Dialog, atom.Frameset, atom.Frame, atom.Iframe, atom.Object, atom.Embed, atom.Applet, atom.Noscript, atom.Noembed, atom.Noframes, atom.Plaintext, atom.Xmp, atom.Template, atom.Marquee,
	atom.Script, atom.Link,
}

// stays reports whether a page has its label first and all else in the box
// after it, and styles only of those that leave both in their places. It
// reads the bytes that leave, so that what one program takes for text is not
// something else for another.
func stays(source, label string) bool {
	page, err := treeOf(source)
	if err != nil {
		return false
	}
	root, head, body := partsOf(page)
	if body == nil || root.LastChild != body || head.NextSibling != body || styleOf(head) != labelHead {
		return false
	}
	top := body.FirstChild
	if top == nil || styleOf(top) != labelBox || top.NextSibling == nil || top.NextSibling != body.LastChild || styleOf(body.LastChild) != labelUnder {
		return false
	}
	says := top.FirstChild
	if says == nil || says != top.LastChild || styleOf(says) != labelTop || says.FirstChild == nil || says.FirstChild != says.LastChild || says.FirstChild.Data != label {
		return false
	}
	var names []string
	for _, n := range []*html.Node{root, body} {
		for _, a := range n.Attr {
			if a.Key == "class" || a.Key == "id" {
				names = append(names, strings.Fields(a.Val)...)
			}
		}
	}
	for n := range page.Descendants() {
		style := styleOf(n)
		switch {
		case n == head || n == top || n == says || n == body.LastChild || n.Type == html.DoctypeNode:
			continue
		case n == root || n == body:
			if !strings.HasSuffix(style, labelRoom) {
				return false
			}
			style = strings.TrimSuffix(style, labelRoom)
		case n.Type == html.CommentNode, n.Namespace != "", slices.Contains(lifting, n.DataAtom), slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "popover" }):
			return false
		case n.Type == html.TextNode && n.Parent.DataAtom == atom.Style:
			if s := (scanner{rest: oneBreak.Replace(n.Data)}); !calmSheet(&s, names, 0) || s.full {
				return false
			}
		}
		if s := (scanner{rest: oneBreak.Replace(style)}); style != "" && (!calmBlock(&s, false) || s.full) {
			return false
		}
	}
	return true
}
