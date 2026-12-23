package mail

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/afluem/inbox/internal/store"
)

type page struct {
	text   string
	links  []store.Link
	hidden bool
	cut    bool
}

const (
	maxOpen = 512
	maxURL  = 4000

	quote   = "\x0e"
	unquote = "\x0f"
)

var (
	blocks = []atom.Atom{
		atom.P, atom.Div, atom.Br, atom.Tr, atom.Table, atom.Li, atom.Ul, atom.Ol, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.Blockquote, atom.Pre, atom.Hr, atom.Section, atom.Article, atom.Header, atom.Footer, atom.Address, atom.Dl, atom.Dt, atom.Dd,
	}
	tight    = []atom.Atom{atom.Br, atom.Li, atom.Tr, atom.Hr}
	voids    = []atom.Atom{atom.Area, atom.Base, atom.Br, atom.Col, atom.Embed, atom.Hr, atom.Img, atom.Input, atom.Link, atom.Meta, atom.Param, atom.Source, atom.Track, atom.Wbr}
	unread   = []atom.Atom{atom.Script, atom.Style, atom.Title, atom.Template}
	unshown  = []atom.Atom{atom.Object, atom.Iframe, atom.Svg, atom.Noscript, atom.Noembed, atom.Noframes}
	cells    = []atom.Atom{atom.Td, atom.Th, atom.Caption}
	lasting  = []atom.Atom{atom.A, atom.B, atom.Big, atom.Code, atom.Em, atom.Font, atom.I, atom.Nobr, atom.S, atom.Small, atom.Strike, atom.Strong, atom.Tt, atom.U}
	siblings = map[atom.Atom][]atom.Atom{
		atom.Li: {atom.Li}, atom.Dt: {atom.Dt, atom.Dd}, atom.Dd: {atom.Dt, atom.Dd}, atom.Tr: {atom.Tr}, atom.Td: {atom.Td, atom.Th}, atom.Th: {atom.Td, atom.Th},
	}
	holders = []atom.Atom{atom.Table, atom.Ul, atom.Ol, atom.Dl}
)

var hiding = regexp.MustCompile(`(?i)display\s*:\s*none|visibility\s*:\s*hidden|mso-hide\s*:\s*all|(?:^|[;\s])(?:(?:max-height|max-width|height|width)\s*:\s*0*(?:\.0+)?(?:px|pt|em|rem|%)?|opacity\s*:\s*0*(?:\.0\d*)?%?)\s*(?:!important\s*)?(?:;|$)|color\s*:\s*transparent|text-indent\s*:\s*-\d{3,}|(?:^|[;\s])(?:left|top|margin-left|margin-top)\s*:\s*-\d{4,}`)

var (
	fontSize = regexp.MustCompile(`(?i)(?:^|[;\s])(?:font-size\s*:\s*([^;!]+)|font\s*:(?:[^;]*?\s)??\s*((?:\d*\.)?\d+(?:px|pt|r?em|%)|0)(?:[/\s]))`)
	tiny     = regexp.MustCompile(`(?i)^(?:0*(?:\.0+)?(?:r?em|%)?|0*1?(?:\.\d+)?(?:px|pt))$`)
	relative = regexp.MustCompile(`(?i)(?:\dem|%|inherit|unset|smaller|larger)$`)
)

// A font size is inherited until an element sets its own, so a page may
// set none on a table and the real one on the text inside.
type font int

const (
	inherited font = iota
	illegible
	legible
)

func fontOf(style string) font {
	f := inherited
	for _, m := range fontSize.FindAllStringSubmatch(style, -1) {
		switch size := strings.TrimSpace(m[1] + m[2]); {
		case tiny.MatchString(size):
			f = illegible
		case !relative.MatchString(size):
			f = legible
		}
	}
	return f
}

var (
	rule     = regexp.MustCompile(`([^{}]*)\{([^{}]*)\}`)
	selector = regexp.MustCompile(`^(?:[a-zA-Z0-9]*([.#][a-zA-Z0-9_-]+)|([a-zA-Z0-9]+))$`)
	remarks  = regexp.MustCompile(`(?s)/\*.*?\*/|<!--|-->`)
)

// open is an element whose end has not come. In a stack of formatting
// elements, one without a name marks a table cell.
type open struct {
	name    atom.Atom
	hidden  bool
	ignored bool
	quoted  bool
	font    font
	id      int
}

// reader follows the tags of a page in one pass, without a tree, so the
// work and the memory grow with the length of the page and nothing else.
type reader struct {
	page
	out      strings.Builder
	elements []open
	styles   []open
	covers   map[string]bool
	sizes    map[string]font
	fonts    []open
	started  int
	covered  int
	ignored  int
	link     int
	from     int
	unseen   bool
}

// fromHTML answers the text a person would see, its links, and whether
// the page has text styled so that a person would not see it. That text
// is left out.
func fromHTML(source string) page {
	r := reader{link: -1, covers: map[string]bool{}, sizes: map[string]font{}}
	z := html.NewTokenizer(strings.NewReader(source))
	for !r.cut {
		switch z.Next() {
		case html.ErrorToken:
			r.endLink()
			r.links = mergeLinks(r.links)
			r.text = tidy(r.out.String())
			return r.page
		case html.TextToken:
			r.write(string(z.Text()))
		case html.StartTagToken, html.SelfClosingTagToken:
			r.start(z.Token())
		case html.EndTagToken:
			name, _ := z.TagName()
			r.end(atom.Lookup(name))
		}
	}
	r.hidden = true
	r.links = mergeLinks(r.links)
	r.text = tidy(r.out.String())
	return r.page
}

func (r *reader) count(o open, by int) {
	if o.hidden {
		r.covered += by
	}
	if o.ignored {
		r.ignored += by
	}
	switch {
	case o.font == inherited:
	case by > 0:
		r.fonts = append(r.fonts, o)
	default:
		for i := len(r.fonts) - 1; i >= 0; i-- {
			if r.fonts[i].id == o.id {
				r.fonts = slices.Delete(r.fonts, i, i+1)
				break
			}
		}
	}
}

func (r *reader) illegible() bool {
	n := len(r.fonts)
	return n > 0 && r.fonts[n-1].font == illegible
}

func (r *reader) write(text string) {
	switch {
	case r.ignored > 0:
		if n := len(r.elements); r.elements[n-1].name == atom.Style {
			r.learn(text)
		}
	case r.covered > 0 || r.illegible():
		if strings.TrimSpace(text) != "" {
			r.hidden, r.unseen = true, true
		}
	default:
		r.out.WriteString(collapse(text))
	}
}

// learn keeps the tags, classes and ids that a style sheet hides on
// every screen; what an at-rule holds is for some of them only.
func (r *reader) learn(sheet string) {
	sheet = remarks.ReplaceAllString(sheet, "")
	depth, last := 0, 0
	var top strings.Builder
	for i, c := range []byte(sheet) {
		switch c {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				if part := sheet[last : i+1]; strings.Count(part, "{") == 1 {
					top.WriteString(part)
				}
				last = i + 1
			}
			depth = max(depth, 0)
		}
	}
	for _, m := range rule.FindAllStringSubmatch(top.String(), 5000) {
		covers, size := hiding.MatchString(m[2]), fontOf(m[2])
		if !covers && size == inherited {
			continue
		}
		for s := range strings.SplitSeq(m[1], ",") {
			if name := selector.FindStringSubmatch(strings.TrimSpace(s)); name != nil {
				key := name[1] + strings.ToLower(name[2])
				r.covers[key] = r.covers[key] || covers
				if r.sizes[key] != illegible && size != inherited {
					r.sizes[key] = size
				}
			}
		}
	}
}

func (r *reader) start(t html.Token) {
	name := t.DataAtom
	if s := siblings[name]; s != nil {
		r.closeSibling(s)
	}
	if name != atom.Table && slices.Contains(blocks, name) && name != atom.Br {
		r.closeSibling([]atom.Atom{atom.P})
	}
	if name == atom.A {
		r.closeStyle(atom.A)
	}
	r.started++
	o := open{name: name, hidden: r.conceals(t) || slices.Contains(unshown, name), ignored: slices.Contains(unread, name), font: r.fontOf(t), id: r.started}
	if r.covered == 0 && r.ignored == 0 && !o.hidden && !o.ignored {
		r.show(t)
		o.quoted = name == atom.Blockquote
	}
	switch {
	case slices.Contains(voids, name):
		return
	case slices.Contains(lasting, name):
		r.styles = append(r.styles, o)
	default:
		r.elements = append(r.elements, o)
		if slices.Contains(cells, name) {
			r.styles = append(r.styles, open{})
		}
	}
	r.count(o, 1)
	r.cut = len(r.elements)+len(r.styles) > maxOpen
}

func (r *reader) show(t html.Token) {
	if slices.Contains(blocks, t.DataAtom) {
		r.out.WriteString("\n")
	}
	switch t.DataAtom {
	case atom.Blockquote:
		r.out.WriteString(quote + "\n")
	case atom.Li:
		r.out.WriteString("- ")
	case atom.Td, atom.Th:
		r.out.WriteString(" ")
	case atom.Img:
		r.out.WriteString(collapse(attribute(t, "alt")))
	case atom.A:
		r.links = append(r.links, store.Link{URL: attribute(t, "href")})
		r.link, r.from, r.unseen = len(r.links)-1, r.out.Len(), false
	}
}

func (r *reader) end(name atom.Atom) {
	if slices.Contains(lasting, name) {
		r.closeStyle(name)
		return
	}
	for i := len(r.elements) - 1; i >= 0; i-- {
		at := r.elements[i].name
		if at == name {
			r.cutTo(i)
			return
		}
		if slices.Contains(cells, at) && !slices.Contains([]atom.Atom{atom.Table, atom.Tr, atom.Tbody, atom.Thead, atom.Tfoot}, name) {
			return
		}
	}
}

// cutTo ends the elements from i on.
func (r *reader) cutTo(i int) {
	for _, o := range slices.Backward(r.elements[i:]) {
		r.elements = r.elements[:len(r.elements)-1]
		if slices.Contains(cells, o.name) {
			for n := len(r.styles) - 1; n >= 0; n-- {
				style := r.styles[n]
				r.styles = r.styles[:n]
				if r.count(style, -1); style.name == 0 {
					break
				}
			}
		}
		if r.covered == 0 && r.ignored == 0 && slices.Contains(blocks, o.name) && !slices.Contains(tight, o.name) {
			r.out.WriteString("\n")
		}
		if o.quoted {
			r.out.WriteString("\n" + unquote + "\n")
		}
		r.count(o, -1)
	}
}

// closeSibling ends an open element that the start of the next one ends,
// as a new paragraph ends the one before.
func (r *reader) closeSibling(names []atom.Atom) {
	for i := len(r.elements) - 1; i >= 0; i-- {
		at := r.elements[i].name
		if slices.Contains(names, at) {
			r.cutTo(i)
			return
		}
		if slices.Contains(holders, at) || slices.Contains(cells, at) {
			return
		}
	}
}

// closeStyle ends a formatting element. One that is open when its block
// ends goes on in the next block, as in a browser, until its own end tag;
// one opened before a table cell does not end inside it.
func (r *reader) closeStyle(name atom.Atom) {
	for i := len(r.styles) - 1; i >= 0 && r.styles[i].name != 0; i-- {
		if r.styles[i].name == name {
			r.count(r.styles[i], -1)
			r.styles = slices.Delete(r.styles, i, i+1)
			break
		}
	}
	if name == atom.A {
		r.endLink()
	}
}

func (r *reader) endLink() {
	if r.link >= 0 {
		r.links[r.link].Text = clip(Line(r.out.String()[r.from:]), 200)
		if r.links[r.link].Text == "" && r.unseen {
			r.links = r.links[:r.link]
		}
		r.link = -1
	}
}

func attribute(t html.Token, key string) string {
	for _, a := range t.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func (r *reader) conceals(t html.Token) bool {
	if r.covers[t.Data] {
		return true
	}
	for _, a := range t.Attr {
		switch a.Key {
		case "hidden":
			return true
		case "style":
			if hiding.MatchString(a.Val) {
				return true
			}
		case "id":
			if r.covers["#"+a.Val] {
				return true
			}
		case "class":
			for c := range strings.FieldsSeq(a.Val) {
				if r.covers["."+c] {
					return true
				}
			}
		}
	}
	return false
}

// fontOf answers the size an element sets itself. Of what a style sheet
// says about it, the smallest counts.
func (r *reader) fontOf(t html.Token) font {
	if f := fontOf(attribute(t, "style")); f != inherited {
		return f
	}
	f := r.sizes[t.Data]
	named := func(key string) {
		if s := r.sizes[key]; s != inherited && f != illegible {
			f = s
		}
	}
	named("#" + attribute(t, "id"))
	for c := range strings.FieldsSeq(attribute(t, "class")) {
		named("." + c)
	}
	return f
}

// collapse makes one space of each run of spaces, line breaks and control
// characters.
func collapse(s string) string {
	const nbsp = 0xA0
	var out strings.Builder
	out.Grow(len(s))
	gap := false
	for _, c := range s {
		if c <= ' ' || c == nbsp {
			gap = true
			continue
		}
		if gap {
			out.WriteByte(' ')
			gap = false
		}
		out.WriteRune(c)
	}
	if gap {
		out.WriteByte(' ')
	}
	return out.String()
}

// tidy drops the empty lines a page is full of and marks the quoted ones
// as plain text does, with ">".
func tidy(s string) string {
	var out []string
	blank, depth := 0, 0
	for line := range strings.SplitSeq(s, "\n") {
		switch line {
		case quote:
			depth++
			continue
		case unquote:
			depth--
			continue
		}
		line = strings.TrimSpace(collapse(line))
		if line == "" || line == "-" {
			if blank++; blank > 1 {
				continue
			}
			line = ""
		} else {
			blank = 0
			line = strings.Repeat("> ", min(depth, 3)) + line
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

var inText = regexp.MustCompile(`https?://[^\s<>"'\x60{}|\\^]+`)

func textLinks(text string) []store.Link {
	var out []store.Link
	for _, u := range inText.FindAllString(text, maxLinks) {
		if len(u) > maxURL {
			continue
		}
		u = strings.TrimRight(u, ".,;:!?*_")
		for extra := strings.Count(u, ")") - strings.Count(u, "("); extra > 0 && strings.HasSuffix(u, ")"); extra-- {
			u = u[:len(u)-1]
		}
		out = append(out, store.Link{URL: strings.TrimRight(u, "]")})
	}
	return out
}

func mergeLinks(lists ...[]store.Link) []store.Link {
	seen := map[string]bool{}
	var out []store.Link
	for _, list := range lists {
		for _, l := range list {
			l.URL = strings.TrimSpace(l.URL)
			if len(out) == maxLinks {
				return out
			}
			if len(l.URL) > maxURL || seen[l.URL] {
				continue
			}
			u, err := url.Parse(l.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				continue
			}
			seen[l.URL] = true
			out = append(out, l)
		}
	}
	return out
}
