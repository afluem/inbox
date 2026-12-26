package mail

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"html"
	"iter"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	markup "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"golang.org/x/text/unicode/bidi"
)

// What a message that gets a format has at most: bytes in it, in one of its
// paragraphs and in its HTML, and lists and quotes in each other. The time to
// read a paragraph grows with the square of its length.
const (
	mostFormatted = 100 << 10
	mostParagraph = 16 << 10
	mostPage      = 512 << 10
	mostNested    = 8
)

// bullet is a line that starts an item, and so ends the paragraph before
// it, wherever it stands. One with a number does not always.
var bullet = regexp.MustCompile(`^ {0,3}[-*+][ \t]+\S`)

// nests is what starts one more list or quote on a line.
var nests = regexp.MustCompile(`^[ \t]*(?:>|[-*+][ \t]|\d{1,9}[.)][ \t])`)

// The styles are in each element, since many mail programs drop a sheet. No
// color of a text or of the page is among them, so that a program with a
// dark theme can choose both.
const (
	pageStyle  = "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:1.5"
	blockStyle = "margin:0 0 14px"
	closeStyle = "margin:0 0 6px"
	listStyle  = "margin:0 0 14px;padding:0;padding-%s:24px"
	innerStyle = "margin:4px 0 0;padding:0;padding-%s:24px"
	itemStyle  = "margin:0 0 4px"
	quoteStyle = "margin:0 0 14px;padding:0;padding-%[1]s:12px;border-%[1]s:3px solid #c8c8c8"
	codeStyle  = "font-family:Menlo,Consolas,monospace;font-size:13px"
	ruleStyle  = "margin:20px 0;border:0;border-top:1px solid #c8c8c8"
	tableStyle = "margin:0 0 14px;border-collapse:collapse;font-size:14px;line-height:1.5"
	cellStyle  = "padding:6px 0;border-bottom:1px solid #c8c8c8;vertical-align:top;text-align:"
)

var headStyles = []string{"margin:22px 0 8px;font-size:20px;line-height:1.3", "margin:20px 0 8px;font-size:17px;line-height:1.3", "margin:18px 0 6px;font-size:15px;line-height:1.3"}

// markdown reads what people write in mail, which leaves out some of
// Markdown: HTML stays text, a line under another one or spaces before it
// mean nothing, and no line goes away as the address of a link.
var markdown = goldmark.New(
	goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(
			util.Prioritized(parser.NewThematicBreakParser(), 200), util.Prioritized(parser.NewListParser(), 300), util.Prioritized(parser.NewListItemParser(), 400),
			util.Prioritized(parser.NewATXHeadingParser(), 600), util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
			util.Prioritized(parser.NewBlockquoteParser(), 800), util.Prioritized(parser.NewParagraphParser(), 1000),
		),
		parser.WithInlineParsers(
			util.Prioritized(parser.NewCodeSpanParser(), 100), util.Prioritized(parser.NewLinkParser(), 200),
			util.Prioritized(parser.NewAutoLinkParser(), 300), util.Prioritized(parser.NewEmphasisParser(), 500),
		),
	)),
	goldmark.WithExtensions(extension.Table, extension.NewLinkify(extension.WithLinkifyAllowedProtocols([]string{"http:", "https:"}))),
)

// formats reports whether a source is within what gets a format.
func formats(source string) bool {
	if len(source) > mostFormatted {
		return false
	}
	paragraph := 0
	for line := range strings.Lines(source) {
		switch {
		case strings.TrimSpace(line) == "":
			paragraph = 0
		case bullet.MatchString(line):
			paragraph = len(line)
		default:
			paragraph += len(line)
		}
		nested := 0
		for rest := line; nested <= mostNested; nested++ {
			mark := nests.FindString(rest)
			if mark == "" {
				break
			}
			rest = rest[len(mark):]
		}
		if paragraph > mostParagraph || nested > mostNested {
			return false
		}
	}
	return true
}

// Formatted answers the text and the HTML of a message written in Markdown.
// Both say the same words: the text of a link stands before its address, and
// a picture is a link, so nothing loads by itself. The HTML is "" when
// nothing in the source asks for a format, or it is too much for one, and
// the text is then the source.
func Formatted(source string) (plain, page string) {
	if !formats(source) {
		return source, ""
	}
	f := format{source: []byte(source), start: "left", end: "right"}
	dir := "ltr"
	if fromRight(source) {
		f.start, f.end, dir = f.end, f.start, "rtl"
	}
	out := f.blocks(markdown.Parser().Parse(text.NewReader(f.source)), 0, "\n\n")
	if !f.used || f.deep || len(out.page) > mostPage {
		return source, ""
	}
	return strings.TrimSpace(out.text), "<!doctype html>\n<html><head><meta name=\"viewport\" content=\"width=device-width\"></head><body><div dir=\"" + dir + "\" style=\"" + pageStyle + "\">\n" + out.page + "</div></body></html>\n"
}

// written is a part of a message as text and as HTML.
type written struct{ text, page string }

// format writes the nodes of one message. Used tells whether any of them is
// more than a paragraph, and deep whether they stand in too many others.
// Start is the side where its lines start.
type format struct {
	source     []byte
	start, end string
	used, deep bool
}

// fromRight reports whether the first letter of a text belongs to a script
// that is read from the right, such as Arabic and Hebrew.
func fromRight(source string) bool {
	for _, r := range source {
		p, _ := bidi.LookupRune(r)
		if class := p.Class(); class == bidi.L || class == bidi.R || class == bidi.AL {
			return class != bidi.L
		}
	}
	return false
}

func children(n ast.Node) iter.Seq[ast.Node] {
	return func(yield func(ast.Node) bool) {
		for c := n.FirstChild(); c != nil && yield(c); c = c.NextSibling() {
		}
	}
}

// blocks writes the blocks in a node, with a gap between their texts.
func (f *format) blocks(n ast.Node, depth int, gap string) written {
	if f.deep = f.deep || depth > mostNested; f.deep {
		return written{}
	}
	var texts []string
	var page strings.Builder
	for c := range children(n) {
		w := f.block(c, depth, gap)
		page.WriteString(w.page)
		texts = append(texts, w.text)
	}
	return written{strings.Join(texts, gap), page.String()}
}

func (f *format) block(n ast.Node, depth int, gap string) written {
	switch n := n.(type) {
	case *ast.TextBlock:
		return f.inlines(n)
	case *ast.Heading:
		f.used = true
		w, level := f.inlines(n), min(n.Level, len(headStyles))
		return element(fmt.Sprintf("h%d", level), headStyles[level-1], w)
	case *ast.ThematicBreak:
		return written{"---", "<hr style=\"" + ruleStyle + "\">\n"}
	case *ast.List:
		return f.list(n, depth)
	case *ast.Blockquote:
		f.used = true
		w := element("blockquote", fmt.Sprintf(quoteStyle, f.start), f.blocks(n, depth+1, "\n\n"))
		w.text = indented(w.text, "> ", "> ")
		return w
	case *ast.FencedCodeBlock:
		f.used = true
		code := strings.TrimRight(string(n.Lines().Value(f.source)), "\n")
		return written{code, "<pre style=\"" + blockStyle + ";white-space:pre-wrap;" + codeStyle + "\">" + html.EscapeString(code) + "</pre>\n"}
	case *extast.Table:
		f.used = true
		return f.table(n)
	}
	if depth > 0 {
		return element("p", closeStyle, f.inlines(n))
	}
	return element("p", blockStyle, f.inlines(n))
}

// indented answers a text with one mark before its first line and another
// before each one after it.
func indented(text, first, rest string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		mark := rest
		if i == 0 {
			mark = first
		}
		lines[i] = strings.TrimRight(mark+line, " ")
	}
	return strings.Join(lines, "\n")
}

func element(tag, style string, w written) written {
	return written{w.text, "<" + tag + " style=\"" + style + "\">" + w.page + "</" + tag + ">\n"}
}

// list writes a list. One line alone that starts like an item is no list,
// such as a name after a dash or a sentence that starts with a year.
func (f *format) list(n *ast.List, depth int) written {
	mark := func(i int) string {
		if n.IsOrdered() {
			return fmt.Sprintf("%d%c ", n.Start+i, n.Marker)
		}
		return "- "
	}
	if first := n.FirstChild(); depth == 0 && n.ChildCount() == 1 && first.ChildCount() == 1 && first.FirstChild().FirstChild() != nil && first.FirstChild().FirstChild().Type() == ast.TypeInline {
		w := f.inlines(first.FirstChild())
		return element("p", blockStyle, written{mark(0) + w.text, mark(0) + w.page})
	}
	f.used = true
	gap, tag, style := "\n", "ul", listStyle
	if !n.IsTight {
		gap = "\n\n"
	}
	if depth > 0 {
		style = innerStyle
	}
	if n.IsOrdered() {
		tag = "ol"
	}
	var texts []string
	var page strings.Builder
	for item := range children(n) {
		w, before := f.blocks(item, depth+1, gap), mark(len(texts))
		texts = append(texts, indented(w.text, before, strings.Repeat(" ", len(before))))
		page.WriteString(element("li", itemStyle, w).page)
	}
	w := element(tag, fmt.Sprintf(style, f.start), written{strings.Join(texts, gap), "\n" + page.String()})
	if n.IsOrdered() && n.Start != 1 {
		w.page = strings.Replace(w.page, "<ol", fmt.Sprintf("<ol start=\"%d\"", n.Start), 1)
	}
	return w
}

// table writes a table, whose columns stand under each other in the text.
func (f *format) table(n *extast.Table) written {
	var rows [][]string
	var widths []int
	var page strings.Builder
	for row := range children(n) {
		tag, line := "td", []string{}
		if row.Kind() == extast.KindTableHeader {
			tag = "th"
		}
		page.WriteString("<tr>")
		for cell := range children(row) {
			w, side := f.inlines(cell), f.start
			if c, ok := cell.(*extast.TableCell); ok && c.Alignment != extast.AlignNone {
				side = c.Alignment.String()
			}
			style := cellStyle + side
			if cell.NextSibling() != nil {
				style += ";padding-" + f.end + ":16px"
			}
			page.WriteString(strings.TrimSuffix(element(tag, style, w).page, "\n"))
			if len(widths) == len(line) {
				widths = append(widths, 0)
			}
			widths[len(line)] = max(widths[len(line)], utf8.RuneCountInString(w.text))
			line = append(line, w.text)
		}
		page.WriteString("</tr>\n")
		rows = append(rows, line)
	}
	var lines []string
	for _, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			line.WriteString(cell + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell)+2))
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return element("table", tableStyle, written{strings.Join(lines, "\n"), "\n" + page.String()})
}

func (f *format) inlines(n ast.Node) written {
	var plain, page strings.Builder
	for c := range children(n) {
		w := f.inline(c, plain.String())
		plain.WriteString(w.text)
		page.WriteString(w.page)
	}
	return written{plain.String(), page.String()}
}

// counts reports whether the stars of an emphasis belong to what is written
// before or after it, as in 2*3*4.
func (f *format) counts(n *ast.Emphasis, before string) bool {
	var after []byte
	if next, ok := n.NextSibling().(*ast.Text); ok {
		after = next.Segment.Value(f.source)
	}
	last, _ := utf8.DecodeLastRuneInString(before)
	first, _ := utf8.DecodeRune(after)
	return slices.ContainsFunc([]rune{last, first}, func(r rune) bool {
		return unicode.IsNumber(r) || n.Level == 1 && r != utf8.RuneError && unicode.IsLetter(r)
	})
}

// inline writes a node in a line, after the text there is before it.
func (f *format) inline(n ast.Node, before string) written {
	switch n := n.(type) {
	case *ast.Text:
		w := f.words(n.Segment.Value(f.source))
		if n.SoftLineBreak() || n.HardLineBreak() {
			w = written{strings.TrimRight(w.text, " ") + "\n", strings.TrimRight(w.page, " ") + "<br>\n"}
		}
		return w
	case *ast.CodeSpan:
		f.used = true
		var code strings.Builder
		for c := range children(n) {
			if t, ok := c.(*ast.Text); ok {
				code.Write(bytes.ReplaceAll(t.Segment.Value(f.source), []byte("\n"), []byte(" ")))
			}
		}
		return written{code.String(), "<code style=\"" + codeStyle + "\">" + html.EscapeString(code.String()) + "</code>"}
	case *ast.Emphasis:
		if f.counts(n, before) {
			w, stars := f.inlines(n), strings.Repeat("*", n.Level)
			return written{stars + w.text + stars, stars + w.page + stars}
		}
		f.used = true
		w, tag := f.inlines(n), "em"
		if n.Level > 1 {
			tag = "strong"
		}
		return written{w.text, "<" + tag + ">" + w.page + "</" + tag + ">"}
	case *ast.Link:
		return f.link(f.inlines(n), n.Destination)
	case *ast.Image:
		return f.link(f.inlines(n), n.Destination)
	case *ast.AutoLink:
		label, address := string(n.Label(f.source)), string(n.URL(f.source))
		if n.AutoLinkType == ast.AutoLinkEmail {
			address = "mailto:" + strings.TrimPrefix(address, "mailto:")
		} else if scheme(address) == "" {
			label = "<" + label + ">"
			return written{label, html.EscapeString(label)}
		}
		return written{label, "<a href=\"" + html.EscapeString(address) + "\">" + html.EscapeString(label) + "</a>"}
	}
	return f.inlines(n)
}

// words writes words of the source, whose references and escaped signs
// become what they stand for.
func (f *format) words(source []byte) written {
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	markup.DefaultWriter.Write(w, source)
	_ = w.Flush()
	return written{html.UnescapeString(b.String()), b.String()}
}

// scheme answers how an address starts that opens a page, a message or a
// call, and "" for any other.
func scheme(address string) string {
	for _, s := range []string{"https://", "http://", "mailto:", "tel:"} {
		if len(address) > len(s) && strings.EqualFold(address[:len(s)], s) {
			return s
		}
	}
	return ""
}

// link writes a link with its address in the text, unless its words are the
// address. One that opens no page, no message and no call is only words.
func (f *format) link(w written, destination []byte) written {
	f.used = true
	address := string(util.URLEscape(destination, true))
	if w.text == "" {
		w = written{address, html.EscapeString(address)}
	}
	opens := scheme(address)
	out, bare := w, address[len(opens):]
	if words := strings.TrimSuffix(w.text, "/"); words != strings.TrimSuffix(address, "/") && words != strings.TrimSuffix(bare, "/") {
		said := address
		if opens != "" && !strings.HasSuffix(opens, "//") {
			said = bare
		}
		out.text += " (" + said + ")"
		if opens == "" {
			out.page += " (" + html.EscapeString(cmp.Or(said, "#")) + ")"
		}
	}
	if opens != "" {
		out.page = "<a href=\"" + html.EscapeString(address) + "\">" + w.page + "</a>"
	}
	return out
}
