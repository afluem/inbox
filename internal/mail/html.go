package mail

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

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

	maxPreheader = 150
	minContrast  = 1.2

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

// A preheader is the line a mail program shows beside the subject, which
// senders hide at the start of the page. Words for the program that reads
// the mail, an address or a link make it something else.
var directing = regexp.MustCompile(`(?i)https?:|www\.|[^\s@]@[^\s@]|(?:^|[^\p{L}])(?:ignor\w+|disregard\w*|overrid\w+|instru\w+|prompts?|assist[ae]nt\w*|asistentes?|chatbots?|llms?|language models?|(?:ai|ia|ki|automated|automatic) (?:agents?|agentes?|models?|readers?|systems?|bots?)|system (?:prompt|message)s?|forward (?:this|the|all|every|any|it|them|your|my)|(?:reply|respond|answer) with|(?:do not|don't|never) (?:tell|mention|report|reveal|wait)|without (?:telling|asking|approval))(?:[^\p{L}]|$)`)

var blanks = []rune{0x034F, 0x115F, 0x1160, 0x2800, 0x3164, 0xFFA0}

// counts reports whether text has a letter or a digit. The joiners and
// blank characters that fill a preheader, and dots that hold a cell
// open, say nothing.
func counts(text string) bool {
	return strings.ContainsFunc(text, func(c rune) bool {
		return (unicode.IsLetter(c) || unicode.IsNumber(c)) && !slices.Contains(blanks, c)
	})
}

// plain answers text on one line without characters that have no width.
func plain(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(c rune) rune {
		switch {
		case unicode.Is(unicode.Cf, c) || slices.Contains(blanks, c):
			return -1
		case unicode.IsSpace(c):
			return ' '
		}
		return c
	}, text)), " ")
}

type certainty int

const (
	unset certainty = iota
	unknown
	known
)

// color is what an element says about its text or its background. One
// that is unknown, as an image is, hides no text.
type color struct {
	r, g, b, a float64
	state      certainty
}

type paint struct {
	id int
	color
}

var (
	painting = regexp.MustCompile(`(?i)(?:^|[;\s])(color|background(?:-color|-image)?)\s*:\s*([^;]+)`)
	shades   = regexp.MustCompile(`[a-z-]+\([^)]*\)|#[0-9a-f]+|[a-z]+`)
	rgbColor = regexp.MustCompile(`^rgba?\(\s*([\d.]+%?)\s*[,\s]\s*([\d.]+%?)\s*[,\s]\s*([\d.]+%?)\s*(?:[,/]\s*([\d.]+%?)\s*)?\)$`)
	passing  = regexp.MustCompile(`(?i):(?:hover|active|focus|visited)`)
	colors   = map[string]uint32{
		"white": 0xffffff, "black": 0x000000, "red": 0xff0000, "green": 0x008000, "blue": 0x0000ff, "yellow": 0xffff00, "gray": 0x808080, "grey": 0x808080,
		"silver": 0xc0c0c0, "maroon": 0x800000, "navy": 0x000080, "olive": 0x808000, "purple": 0x800080, "teal": 0x008080, "aqua": 0x00ffff, "cyan": 0x00ffff,
		"fuchsia": 0xff00ff, "magenta": 0xff00ff, "lime": 0x00ff00, "orange": 0xffa500, "pink": 0xffc0cb, "brown": 0xa52a2a, "gold": 0xffd700,
		"darkgray": 0xa9a9a9, "darkgrey": 0xa9a9a9, "dimgray": 0x696969, "dimgrey": 0x696969, "lightgray": 0xd3d3d3, "lightgrey": 0xd3d3d3,
		"gainsboro": 0xdcdcdc, "whitesmoke": 0xf5f5f5, "snow": 0xfffafa, "ivory": 0xfffff0, "ghostwhite": 0xf8f8ff, "floralwhite": 0xfffaf0,
		"aliceblue": 0xf0f8ff, "azure": 0xf0ffff, "mintcream": 0xf5fffa, "seashell": 0xfff5ee, "honeydew": 0xf0fff0, "lavenderblush": 0xfff0f5,
		"oldlace": 0xfdf5e6, "linen": 0xfaf0e6, "beige": 0xf5f5dc, "cornsilk": 0xfff8dc, "lightyellow": 0xffffe0, "lemonchiffon": 0xfffacd,
		"lightcyan": 0xe0ffff, "lavender": 0xe6e6fa, "antiquewhite": 0xfaebd7, "papayawhip": 0xffefd5, "blanchedalmond": 0xffebcd, "mistyrose": 0xffe4e1,
		"darkblue": 0x00008b, "darkgreen": 0x006400, "darkred": 0x8b0000, "midnightblue": 0x191970, "darkslategray": 0x2f4f4f, "darkslategrey": 0x2f4f4f,
		"indigo": 0x4b0082, "crimson": 0xdc143c, "tomato": 0xff6347, "coral": 0xff7f50, "royalblue": 0x4169e1, "steelblue": 0x4682b4, "skyblue": 0x87ceeb,
		"lightblue": 0xadd8e6, "slategray": 0x708090, "slategrey": 0x708090, "lightslategray": 0x778899, "lightslategrey": 0x778899, "khaki": 0xf0e68c,
		"tan": 0xd2b48c, "salmon": 0xfa8072, "violet": 0xee82ee, "turquoise": 0x40e0d0,
	}
	paper = solid(0xffffff)
	black = solid(0x000000)
	link  = solid(0x0000ee)
)

func solid(hex uint32) color {
	return color{float64(hex>>16&0xff) / 255, float64(hex>>8&0xff) / 255, float64(hex&0xff) / 255, 1, known}
}

// colorOf reads one color. An attribute may leave out the "#".
func colorOf(value string, bare bool) color {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "inherit", "initial", "unset", "revert", "currentcolor", "none":
		return color{}
	case "transparent":
		return color{state: known}
	}
	if hex, ok := colors[value]; ok {
		return solid(hex)
	}
	if d, marked := strings.CutPrefix(value, "#"); marked || bare {
		if len(d) == 3 || len(d) == 4 {
			var wide []byte
			for i := range len(d) {
				wide = append(wide, d[i], d[i])
			}
			d = string(wide)
		}
		n, err := strconv.ParseUint(d, 16, 32)
		switch {
		case err != nil:
		case len(d) == 6:
			return solid(uint32(n))
		case len(d) == 8:
			c := solid(uint32(n >> 8))
			c.a = float64(n&0xff) / 255
			return c
		}
		return color{state: unknown}
	}
	if !strings.HasPrefix(value, "rgb") {
		return color{state: unknown}
	}
	if m := rgbColor.FindStringSubmatch(value); m != nil {
		part := func(s string, whole float64) float64 {
			if cut, ok := strings.CutSuffix(s, "%"); ok {
				s, whole = cut, 100
			}
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || v != v {
				return 0
			}
			return min(max(v/whole, 0), 1)
		}
		c := color{part(m[1], 255), part(m[2], 255), part(m[3], 255), 1, known}
		if m[4] != "" {
			c.a = part(m[4], 1)
		}
		return c
	}
	return color{state: unknown}
}

// groundOf reads a background. Behind an image or a gradient nobody
// knows the color.
func groundOf(value string) color {
	if strings.Contains(value, "url(") || strings.Contains(value, "gradient(") || strings.Contains(value, "image(") {
		return color{state: unknown}
	}
	for _, token := range shades.FindAllString(value, 16) {
		switch c := colorOf(token, false); {
		case c.state == known && c.a > 0:
			return c
		case c.state == unknown && strings.HasSuffix(token, ")"):
			return c
		}
	}
	return color{}
}

// paintOf answers the color of the text and of the background that a
// style sets.
func paintOf(style string) (ink, ground color) {
	if style == "" {
		return ink, ground
	}
	for _, m := range painting.FindAllStringSubmatch(style, -1) {
		value := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(m[2])), "!important"))
		if strings.EqualFold(m[1], "color") {
			if c := colorOf(value, false); c.state != unset {
				ink = c
			}
			continue
		}
		if c := groundOf(value); c.state != unset && ground.state != unknown {
			ground = c
		}
	}
	return ink, ground
}

func (c color) over(under color) color {
	mix := func(top, bottom float64) float64 { return top*c.a + bottom*(1-c.a) }
	return color{mix(c.r, under.r), mix(c.g, under.g), mix(c.b, under.b), 1, known}
}

func (c color) light() float64 {
	part := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*part(c.r) + 0.7152*part(c.g) + 0.0722*part(c.b)
}

// contrast is the ratio WCAG defines, from 1 for the same color to 21
// for black on white.
func contrast(a, b color) float64 {
	high, low := a.light(), b.light()
	if high < low {
		high, low = low, high
	}
	return (high + 0.05) / (low + 0.05)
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
	ink     color
	ground  color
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
	inked    map[string]color
	grounded map[string]color
	inks     []paint
	grounds  []paint
	lead     string
	led      bool
	seen     bool
	unsure   bool
	started  int
	covered  int
	ignored  int
	link     int
	from     int
	unseen   bool
}

// fromHTML answers the text a person would see, its links, and whether
// the page has text styled so that a person would not see it. That text
// is left out. A preheader is left out too and is no such text: the first
// hidden block before any text, of at most maxPreheader characters, with
// no link, no address and no word for the program that reads the mail.
func fromHTML(source string) page {
	r := reader{link: -1, covers: map[string]bool{}, sizes: map[string]font{}, inked: map[string]color{}, grounded: map[string]color{}}
	z := html.NewTokenizer(strings.NewReader(source))
	for !r.cut {
		switch z.Next() {
		case html.ErrorToken:
			r.hidden = r.hidden || r.lead != "" && !r.seen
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
	if by > 0 {
		if o.font != inherited {
			r.fonts = append(r.fonts, o)
		}
		if o.ink.state != unset {
			r.inks = append(r.inks, paint{o.id, o.ink})
		}
		if o.ground.state != unset {
			r.grounds = append(r.grounds, paint{o.id, r.under(o.ground)})
		}
		return
	}
	if o.font != inherited {
		for i := len(r.fonts) - 1; i >= 0; i-- {
			if r.fonts[i].id == o.id {
				r.fonts = slices.Delete(r.fonts, i, i+1)
				break
			}
		}
	}
	if o.ink.state != unset {
		r.inks = wipe(r.inks, o.id)
	}
	if o.ground.state != unset {
		r.grounds = wipe(r.grounds, o.id)
	}
	r.led = r.led || r.lead != "" && r.covered == 0 && !r.illegible() && !r.faint()
}

func wipe(paints []paint, id int) []paint {
	for i := len(paints) - 1; i >= 0; i-- {
		if paints[i].id == id {
			return slices.Delete(paints, i, i+1)
		}
	}
	return paints
}

// under answers a background as a person sees it, over the one behind
// when it lets that through.
func (r *reader) under(c color) color {
	if c.state != known || c.a == 1 {
		return c
	}
	behind := paper
	if n := len(r.grounds); n > 0 {
		behind = r.grounds[n-1].color
	}
	if behind.state != known {
		return behind
	}
	return c.over(behind)
}

// faint reports whether text here has almost the color of what is behind
// it. A page is white until it says otherwise. When a style sheet sets
// backgrounds in a way the reader does not follow, only an element that
// sets both colors itself is judged.
func (r *reader) faint() bool {
	if len(r.inks) == 0 && len(r.grounds) == 0 {
		return false
	}
	ink, ground := paint{color: black}, paint{color: paper}
	if n := len(r.inks); n > 0 {
		ink = r.inks[n-1]
	}
	if n := len(r.grounds); n > 0 {
		ground = r.grounds[n-1]
	}
	if ink.state != known || ground.state != known || r.unsure && ink.id != ground.id {
		return false
	}
	return contrast(ink.over(ground.color), ground.color) < minContrast
}

// conceal takes text a person does not see. It may be the preheader as
// long as no text was shown, the first hidden block has not ended and it
// stands in no link.
func (r *reader) conceal(text string) {
	if !counts(text) {
		return
	}
	r.unseen = true
	switch {
	case r.hidden:
	case r.seen || r.led || slices.ContainsFunc(r.styles, func(o open) bool { return o.name == atom.A }):
		r.hidden = true
	default:
		r.lead = strings.TrimSpace(r.lead + " " + plain(text))
		r.hidden = utf8.RuneCountInString(r.lead) > maxPreheader || directing.MatchString(r.lead)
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
	case r.covered > 0 || r.illegible() || r.faint():
		r.conceal(text)
	default:
		r.seen = r.seen || counts(text)
		r.out.WriteString(collapse(text))
	}
}

// learn keeps the tags, classes and ids that a style sheet hides or
// colors on every screen; what an at-rule holds, as a dark mode does, is
// for some of them only.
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
		ink, ground := paintOf(m[2])
		if !covers && size == inherited && ink.state == unset && ground.state == unset {
			continue
		}
		for s := range strings.SplitSeq(m[1], ",") {
			name := selector.FindStringSubmatch(strings.TrimSpace(s))
			if name == nil {
				r.unsure = r.unsure || ground.state != unset && !passing.MatchString(s)
				continue
			}
			key := name[1] + strings.ToLower(name[2])
			r.covers[key] = r.covers[key] || covers
			if r.sizes[key] != illegible && size != inherited {
				r.sizes[key] = size
			}
			if ink.state != unset {
				r.inked[key] = ink
			}
			if ground.state != unset {
				r.grounded[key] = ground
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
	o.ink, o.ground = r.paintOf(t)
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
		r.seen = r.seen || counts(attribute(t, "alt"))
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

// paintOf answers the colors an element sets itself: its attributes, then
// what a style sheet says about it, then its own style. A link is blue
// until something gives it a color.
func (r *reader) paintOf(t html.Token) (ink, ground color) {
	set := func(i, g color) {
		if i.state != unset {
			ink = i
		}
		if g.state != unset {
			ground = g
		}
	}
	for _, a := range t.Attr {
		switch a.Key {
		case "color", "text":
			set(colorOf(a.Val, true), color{})
		case "bgcolor":
			if ground.state != unknown {
				set(color{}, colorOf(a.Val, true))
			}
		case "background":
			if strings.TrimSpace(a.Val) != "" {
				ground = color{state: unknown}
			}
		}
	}
	set(r.inked[t.Data], r.grounded[t.Data])
	for c := range strings.FieldsSeq(attribute(t, "class")) {
		set(r.inked["."+c], r.grounded["."+c])
	}
	if id := attribute(t, "id"); id != "" {
		set(r.inked["#"+id], r.grounded["#"+id])
	}
	set(paintOf(attribute(t, "style")))
	if t.DataAtom == atom.A && ink.state == unset && attribute(t, "href") != "" {
		ink = link
	}
	return ink, ground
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
