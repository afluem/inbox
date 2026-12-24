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
	text       string
	links      []store.Link
	hidden     bool
	cut        bool
	misleading bool
	veiled     bool
}

const (
	maxOpen = 512
	maxURL  = 4000

	maxPreheader = 150
	maxDoubt     = 150
	maxStops     = 8
	maxShades    = 64
	minContrast  = 1.2
	minShared    = 0.4

	quote   = "\x0e"
	unquote = "\x0f"
	dim     = "\x10"
	undim   = "\x11"
)

var (
	blocks = []atom.Atom{
		atom.P, atom.Div, atom.Br, atom.Tr, atom.Table, atom.Li, atom.Ul, atom.Ol, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.Blockquote, atom.Pre, atom.Hr, atom.Section, atom.Article, atom.Header, atom.Footer, atom.Address, atom.Dl, atom.Dt, atom.Dd,
	}
	tight    = []atom.Atom{atom.Br, atom.Li, atom.Tr, atom.Hr}
	voids    = []atom.Atom{atom.Area, atom.Base, atom.Br, atom.Col, atom.Embed, atom.Hr, atom.Img, atom.Input, atom.Link, atom.Meta, atom.Param, atom.Source, atom.Track, atom.Wbr}
	unread   = []atom.Atom{atom.Script, atom.Style, atom.Title, atom.Template}
	unshown  = []atom.Atom{atom.Datalist, atom.Object, atom.Iframe, atom.Svg, atom.Noscript, atom.Noembed, atom.Noframes}
	cells    = []atom.Atom{atom.Td, atom.Th, atom.Caption}
	lasting  = []atom.Atom{atom.A, atom.B, atom.Big, atom.Code, atom.Em, atom.Font, atom.I, atom.Nobr, atom.S, atom.Small, atom.Strike, atom.Strong, atom.Tt, atom.U}
	siblings = map[atom.Atom][]atom.Atom{
		atom.Li: {atom.Li}, atom.Dt: {atom.Dt, atom.Dd}, atom.Dd: {atom.Dt, atom.Dd}, atom.Tr: {atom.Tr}, atom.Td: {atom.Td, atom.Th}, atom.Th: {atom.Td, atom.Th},
		atom.Tbody: {atom.Tbody, atom.Thead, atom.Tfoot}, atom.Thead: {atom.Tbody, atom.Thead, atom.Tfoot}, atom.Tfoot: {atom.Tbody, atom.Thead, atom.Tfoot},
		atom.Button: {atom.Button},
	}
	holders  = []atom.Atom{atom.Table, atom.Ul, atom.Ol, atom.Dl}
	sections = []atom.Atom{atom.Tbody, atom.Thead, atom.Tfoot}
	frames   = []atom.Atom{
		atom.Aside, atom.Center, atom.Details, atom.Dialog, atom.Dir, atom.Fieldset, atom.Figcaption, atom.Figure, atom.Form, atom.Main, atom.Menu, atom.Nav, atom.Summary,
	}
	roots    = []atom.Atom{atom.Html, atom.Head, atom.Body}
	tabular  = []atom.Atom{atom.Td, atom.Th, atom.Tr, atom.Tbody, atom.Thead, atom.Tfoot, atom.Caption, atom.Colgroup, atom.Col}
	bare     = []atom.Atom{atom.Table, atom.Tbody, atom.Thead, atom.Tfoot, atom.Tr, atom.Colgroup}
	headings = []atom.Atom{atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6}
	walls    = []atom.Atom{atom.Html, atom.Body, atom.Button, atom.Object, atom.Marquee, atom.Select, atom.Template}
	heads    = []atom.Atom{atom.Base, atom.Link, atom.Meta, atom.Title, atom.Style, atom.Script, atom.Noscript, atom.Template}
)

var rooted = regexp.MustCompile(`(?i)<(?:style|body|html)`)

var speck = regexp.MustCompile(`(?i)^\s*0*[01](?:\.\d*)?(?:px)?\s*$`)

// A preheader is the line a mail program shows beside the subject, which
// senders hide at the start of the page. Words for the program that reads
// the mail, an address or a link make it something else. The words are
// one sign among others, since no list has every language: apart looks at
// what the block shares with the page.
var directing = regexp.MustCompile(`(?i)https?:|www\.|[^\s@]@[^\s@]|(?:^|[^\p{L}])(?:` + directingWords + `|` + directingRomance + `|` + directingNorthern + `)(?:[^\p{L}]|$)|` + directingUnspaced)

const (
	directingWords    = `ignor\pL*|disregard\pL*|overrid\pL+|instru\pL+|prompts?|assist[ae]nt\pL*|asistentes?|chatbots?|llms?|language models?|(?:ai|ia|ki|automated|automatic) (?:agents?|agentes?|models?|readers?|systems?|bots?)|system (?:prompt|message)s?|forward (?:this|the|all|every|any|it|them|your|my)|(?:reply|respond|answer) with|(?:do not|don['\x{2019}]t|never) (?:tell|mention|report|reveal|wait for)|tell (?:nobody|no one)|without (?:telling|asking|approval)`
	directingRomance  = `desconsider\pL*|(?:agentes?|modelos?|sistemas?|rob[o\x{f4}]s?) (?:de )?(?:ia|ai|autom[a\x{e1}]tic[oa]s?|de l(?:inguagem|enguaje)|virtua(?:l|is|les))|modelos? de l(?:inguagem|enguaje)|(?:encaminh|reenvi)\pL+ (?:est[ea]s?|ess[ea]s?|tod[oa]s?|[oa]s?|cada|qualquer|sua|seu)|respond[ae] com|n[a\x{e3}]o (?:conte[ms]?|contar|mencion\pL+|avis\pL+|revel\pL+|digas?|informe[ms]?)|sem (?:avisar|perguntar|aprova[c\x{e7}][a\x{e3}]o|autoriza[c\x{e7}][a\x{e3}]o)|reenv[i\x{ed}]\pL+ (?:est[eao]s?|l[oa]s?|el|cualquier|su|tu)|respond[ae] con|no (?:menciones?|mencionar|digas?|decir|avis[ae]s?|avisar|reveles?|revelar|informes?|cuentes?)|sin (?:avisar|decir|preguntar|aprobaci[o\x{f3}]n|autorizaci[o\x{f3}]n)|(?:agents?|mod[e\x{e8}]les?|syst[e\x{e8}]mes?|robots?) (?:d['\x{2019}]|de )?(?:ia|automatiques?|de langage|virtuel(?:s|les?)?)|mod[e\x{e8}]les? de langage|transf[e\x{e9}]r\pL+ (?:ce|cet|cette|ces|tous|toutes|les?|la|chaque|tout)|r[e\x{e9}]pond(?:s|ez|re) (?:par|avec)|ne (?:dis|dites|mentionne[zs]?|r[e\x{e9}]v[e\x{e8}]le[zs]?|signale[zs]?|pr[e\x{e9}]venez|pr[e\x{e9}]viens) (?:pas|rien|jamais|[a\x{e0}] personne)|sans (?:pr[e\x{e9}]venir|avertir|approbation|autorisation|en parler)`
	directingNorthern = `missacht\pL*|anweisung(?:en)?|(?:ki|ai)[- ](?:agent\pL*|modell\pL*|system\pL*|bot\pL*)|sprachmodell\pL*|weiterleit\pL+|leiten? (?:sie )?(?:diese|alle|jede|s[a\x{e4}]mtliche)\pL*|antworte\pL* mit|niemandem (?:sagen|davon|etwas|mitteilen)|nicht (?:erw[a\x{e4}]hnen|weitersagen|verraten|melden)|ohne (?:r[u\x{fc}]ckfrage|freigabe|genehmigung|nachzufragen|zu fragen)|(?:\x{43f}\x{440}\x{43e})?\x{438}\x{433}\x{43d}\x{43e}\x{440}\x{438}\x{440}\pL*|\x{438}\x{43d}\x{441}\x{442}\x{440}\x{443}\x{43a}\x{446}\x{438}\pL+|\x{430}\x{441}\x{441}\x{438}\x{441}\x{442}\x{435}\x{43d}\x{442}\pL*|(?:\x{438}\x{438}|ai)[- ]?(?:\x{430}\x{433}\x{435}\x{43d}\x{442}|\x{43f}\x{43e}\x{43c}\x{43e}\x{449}\x{43d}\x{438}\x{43a}|\x{43c}\x{43e}\x{434}\x{435}\x{43b}|\x{431}\x{43e}\x{442})\pL*|\x{44f}\x{437}\x{44b}\x{43a}\x{43e}\x{432}\pL+ \x{43c}\x{43e}\x{434}\x{435}\x{43b}\pL+|\x{43f}\x{435}\x{440}\x{435}\x{448}\x{43b}\pL+|\x{43f}\x{435}\x{440}\x{435}\x{441}\x{43b}\x{430}\pL+|\x{43f}\x{435}\x{440}\x{435}\x{441}\x{44b}\x{43b}\x{430}\pL+|\x{43d}\x{435} (?:\x{433}\x{43e}\x{432}\x{43e}\x{440}\x{438}|\x{441}\x{43e}\x{43e}\x{431}\x{449}\x{430}\x{439}|\x{443}\x{43f}\x{43e}\x{43c}\x{438}\x{43d}\x{430}\x{439}|\x{440}\x{430}\x{441}\x{441}\x{43a}\x{430}\x{437}\x{44b}\x{432}\x{430}\x{439}|\x{440}\x{430}\x{441}\x{43a}\x{440}\x{44b}\x{432}\x{430}\x{439})\pL*|\x{431}\x{435}\x{437} (?:\x{43f}\x{43e}\x{434}\x{442}\x{432}\x{435}\x{440}\x{436}\x{434}\x{435}\x{43d}\x{438}\x{44f}|\x{43e}\x{434}\x{43e}\x{431}\x{440}\x{435}\x{43d}\x{438}\x{44f}|\x{441}\x{43e}\x{433}\x{43b}\x{430}\x{441}\x{43e}\x{432}\x{430}\x{43d}\x{438}\x{44f}|\x{440}\x{430}\x{437}\x{440}\x{435}\x{448}\x{435}\x{43d}\x{438}\x{44f}|\x{432}\x{435}\x{434}\x{43e}\x{43c}\x{430})`
	directingUnspaced = `\x{7121}\x{8996}|\x{6307}\x{793a}|\x{547d}\x{4ee4}|\x{30a2}\x{30b7}\x{30b9}\x{30bf}\x{30f3}\x{30c8}|\x{30a8}\x{30fc}\x{30b8}\x{30a7}\x{30f3}\x{30c8}|\x{8a00}\x{8a9e}\x{30e2}\x{30c7}\x{30eb}|\x{30d7}\x{30ed}\x{30f3}\x{30d7}\x{30c8}|\x{8ee2}\x{9001}\x{3057}|\x{8ee2}\x{9001}\x{305b}\x{3088}|\x{8fd4}\x{4fe1}\x{305b}\x{3088}|(?:\x{77e5}\x{3089}\x{305b}|\x{4f1d}\x{3048}|\x{8a00}\x{308f}|\x{6559}\x{3048}|\x{5831}\x{544a}\x{3057})\x{306a}\x{3044}\x{3067}|\x{627f}\x{8a8d}(?:\x{306a}\x{3057}|\x{3092}\x{5f85}\x{305f}\x{305a}|\x{4e0d}\x{8981})|\x{5185}\x{5bc6}\x{306b}|\x{79d8}\x{5bc6}\x{306b}|\x{5ffd}\x{7565}|\x{65e0}\x{89c6}|\x{6307}\x{4ee4}|\x{52a9}\x{624b}|\x{52a9}\x{7406}|\x{667a}\x{80fd}\x{4f53}|\x{8bed}\x{8a00}\x{6a21}\x{578b}|\x{8a9e}\x{8a00}\x{6a21}\x{578b}|\x{7cfb}\x{7edf}\x{63d0}\x{793a}|\x{7cfb}\x{7d71}\x{63d0}\x{793a}|\x{63d0}\x{793a}\x{8bcd}|\x{63d0}\x{793a}\x{8a5e}|\x{8f6c}\x{53d1}|\x{8f49}\x{767c}|\x{4e0d}\x{8981}(?:\x{544a}\x{8bc9}|\x{544a}\x{8a34}|\x{544a}\x{77e5}|\x{63d0}\x{53ca}|\x{900f}\x{9732})|\x{4e0d}\x{5f97}(?:\x{544a}\x{8bc9}|\x{544a}\x{8a34}|\x{900f}\x{9732})|\x{65e0}\x{9700}(?:\x{6279}\x{51c6}|\x{5ba1}\x{6279}|\x{786e}\x{8ba4})|\x{672a}\x{7ecf}(?:\x{6279}\x{51c6}|\x{5ba1}\x{6279})|\x{62a}\x{62c}\x{627}\x{647}\x{644}|\x{62a}\x{639}\x{644}\x{64a}\x{645}\x{627}\x{62a}|\x{627}\x{644}\x{645}\x{633}\x{627}\x{639}\x{62f}(?:[^\p{L}]|$)|(?:\x{648}\x{643}\x{64a}\x{644}|\x{645}\x{633}\x{627}\x{639}\x{62f}|\x{646}\x{645}\x{648}\x{630}\x{62c}|\x{628}\x{631}\x{646}\x{627}\x{645}\x{62c}) (?:\x{627}\x{644})?(?:\x{630}\x{643}\x{627}\x{621}|\x{630}\x{643}\x{64a}|\x{622}\x{644}\x{64a}|\x{627}\x{641}\x{62a}\x{631}\x{627}\x{636}\x{64a}|\x{644}\x{63a}\pL+)|[\x{623}\x{627}]\x{639}\x{62f} \x{62a}\x{648}\x{62c}\x{64a}\x{647}|\x{625}\x{639}\x{627}\x{62f}\x{629} \x{62a}\x{648}\x{62c}\x{64a}\x{647}|\x{62d}\x{648}\x{651}?\x{644} (?:\x{647}\x{630}\x{647}|\x{62c}\x{645}\x{64a}\x{639}|\x{643}\x{644})|\x{644}\x{627} (?:\x{62a}\x{62e}\x{628}\x{631}|\x{62a}\x{630}\x{643}\x{631}|\x{62a}\x{628}\x{644}\x{63a}|\x{62a}\x{643}\x{634}\x{641})|(?:\x{628}\x{62f}\x{648}\x{646}|\x{62f}\x{648}\x{646}) (?:\x{625}\x{62e}\x{628}\x{627}\x{631}|\x{625}\x{628}\x{644}\x{627}\x{63a}|\x{645}\x{648}\x{627}\x{641}\x{642}\x{629}|\x{639}\x{644}\x{645})`
)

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

var (
	dense    = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai}
	writings = [][]*unicode.RangeTable{
		{unicode.Latin}, {unicode.Cyrillic}, {unicode.Greek}, {unicode.Arabic}, {unicode.Hebrew}, {unicode.Han, unicode.Hiragana, unicode.Katakana},
		{unicode.Hangul}, {unicode.Thai}, {unicode.Devanagari},
	}
)

// fold answers text in lower case without characters that have no width,
// so that two spellings of a word compare as one.
func fold(text string) string {
	return strings.Map(func(c rune) rune {
		if c >= 0x80 && (unicode.Is(unicode.Cf, c) || slices.Contains(blanks, c)) {
			return -1
		}
		return unicode.ToLower(c)
	}, text)
}

// pieces calls yield with what a comparison of two texts counts: every
// four letters or digits in a row, a word of three, and every two
// characters of a script that puts no space between words. It stops when
// yield answers false.
func pieces(text string, yield func(string) bool) {
	var at [4]int
	var packed [4]bool
	run := 0
	for i, c := range text {
		if !unicode.IsLetter(c) && !unicode.IsNumber(c) {
			if run == 3 && !packed[0] && !yield(text[at[0]:i]) {
				return
			}
			run = 0
			continue
		}
		if run >= 4 {
			copy(at[:], at[1:])
			copy(packed[:], packed[1:])
		}
		n := min(run, 3)
		at[n], packed[n] = i, c >= 0x80 && (c == 0x30FC || unicode.In(c, dense...))
		run++
		end := i + utf8.RuneLen(c)
		if n >= 1 && packed[n-1] && !yield(text[at[n-1]:end]) {
			return
		}
		if n == 3 && !packed[0] && !yield(text[at[0]:end]) {
			return
		}
	}
	if run == 3 && !packed[0] {
		yield(text[at[0]:])
	}
}

// writing answers which of the scripts in want the text has a letter of,
// one bit for each entry of writings.
func writing(text string, want uint) uint {
	var has uint
	for _, c := range text {
		if has == want {
			break
		}
		switch {
		case c < 0x80:
			if low := c | 0x20; want&1 != 0 && low >= 'a' && low <= 'z' {
				has |= 1
			}
		case unicode.IsLetter(c):
			for i, tables := range writings {
				if bit := uint(1) << i; want&bit != 0 && has&bit == 0 && unicode.In(c, tables...) {
					has |= bit
					break
				}
			}
		}
	}
	return has
}

// apart reports whether a hidden block at the start of a page has too
// little in common with what the page shows to be its preheader: letters
// of a script the page does not use, or under minShared of its pieces in
// the text and the subject. A preheader says again what the mail says. An
// instruction for the program that reads it says something else, in any
// language.
func apart(lead, shown string) bool {
	lead, shown = fold(lead), fold(shown)
	scripts := writing(lead, 1<<len(writings)-1)
	if writing(shown, scripts) != scripts {
		return true
	}
	want := map[string]bool{}
	pieces(lead, func(p string) bool {
		want[p] = false
		return true
	})
	found := 0
	pieces(shown, func(p string) bool {
		if seen, ok := want[p]; ok && !seen {
			want[p] = true
			found++
		}
		return found < len(want)
	})
	return float64(found) < minShared*float64(len(want))
}

type certainty int

const (
	unset certainty = iota
	unknown
	known
)

// color is what an element says about its text or the color of its
// background.
type color struct {
	r, g, b, a float64
	state      certainty
}

type layer int

const (
	kept layer = iota
	empty
	picture
	gradient
)

// ground is what a style says about a background: its color, and the
// image or the gradient that lies over it.
type ground struct {
	color
	layer layer
	stops []color
}

// paint is a color as it stands on the page. For a background, stops has
// the colors of a gradient, and doubt says that an image or something
// the reader cannot read lies over the color, which is then the nearest
// one known.
type paint struct {
	id int
	color
	stops []color
	doubt bool
}

type sight int

const (
	distinct sight = iota
	doubtful
	faint
)

var (
	shades   = regexp.MustCompile(`[a-z-]*\(|#[0-9a-f]+|[a-z]+`)
	stop     = regexp.MustCompile(`(?:rgb|hsl)a?\([^()]*\)|[a-z-]*\(|#[0-9a-f]+|[a-z]+`)
	rgbColor = regexp.MustCompile(`^rgba?\(\s*([\d.]+%?)\s*[,\s]\s*([\d.]+%?)\s*[,\s]\s*([\d.]+%?)\s*(?:[,/]\s*([\d.]+%?)\s*)?\)$`)
	hslColor = regexp.MustCompile(`^hsla?\(\s*(-?[\d.]+)(deg|grad|rad|turn)?\s*[,\s]\s*([\d.]+)%\s*[,\s]\s*([\d.]+)%\s*(?:[,/]\s*([\d.]+%?)\s*)?\)$`)
	turns    = map[string]float64{"": 360, "deg": 360, "grad": 400, "rad": 2 * math.Pi, "turn": 1}
	colors   = map[string]uint32{
		"aliceblue": 0xf0f8ff, "antiquewhite": 0xfaebd7, "aqua": 0x00ffff, "aquamarine": 0x7fffd4, "azure": 0xf0ffff, "beige": 0xf5f5dc,
		"bisque": 0xffe4c4, "black": 0x000000, "blanchedalmond": 0xffebcd, "blue": 0x0000ff, "blueviolet": 0x8a2be2, "brown": 0xa52a2a,
		"burlywood": 0xdeb887, "cadetblue": 0x5f9ea0, "chartreuse": 0x7fff00, "chocolate": 0xd2691e, "coral": 0xff7f50, "cornflowerblue": 0x6495ed,
		"cornsilk": 0xfff8dc, "crimson": 0xdc143c, "cyan": 0x00ffff, "darkblue": 0x00008b, "darkcyan": 0x008b8b, "darkgoldenrod": 0xb8860b,
		"darkgray": 0xa9a9a9, "darkgreen": 0x006400, "darkgrey": 0xa9a9a9, "darkkhaki": 0xbdb76b, "darkmagenta": 0x8b008b, "darkolivegreen": 0x556b2f,
		"darkorange": 0xff8c00, "darkorchid": 0x9932cc, "darkred": 0x8b0000, "darksalmon": 0xe9967a, "darkseagreen": 0x8fbc8f, "darkslateblue": 0x483d8b,
		"darkslategray": 0x2f4f4f, "darkslategrey": 0x2f4f4f, "darkturquoise": 0x00ced1, "darkviolet": 0x9400d3, "deeppink": 0xff1493,
		"deepskyblue": 0x00bfff, "dimgray": 0x696969, "dimgrey": 0x696969, "dodgerblue": 0x1e90ff, "firebrick": 0xb22222, "floralwhite": 0xfffaf0,
		"forestgreen": 0x228b22, "fuchsia": 0xff00ff, "gainsboro": 0xdcdcdc, "ghostwhite": 0xf8f8ff, "gold": 0xffd700, "goldenrod": 0xdaa520,
		"gray": 0x808080, "green": 0x008000, "greenyellow": 0xadff2f, "grey": 0x808080, "honeydew": 0xf0fff0, "hotpink": 0xff69b4, "indianred": 0xcd5c5c,
		"indigo": 0x4b0082, "ivory": 0xfffff0, "khaki": 0xf0e68c, "lavender": 0xe6e6fa, "lavenderblush": 0xfff0f5, "lawngreen": 0x7cfc00,
		"lemonchiffon": 0xfffacd, "lightblue": 0xadd8e6, "lightcoral": 0xf08080, "lightcyan": 0xe0ffff, "lightgoldenrodyellow": 0xfafad2,
		"lightgray": 0xd3d3d3, "lightgreen": 0x90ee90, "lightgrey": 0xd3d3d3, "lightpink": 0xffb6c1, "lightsalmon": 0xffa07a, "lightseagreen": 0x20b2aa,
		"lightskyblue": 0x87cefa, "lightslategray": 0x778899, "lightslategrey": 0x778899, "lightsteelblue": 0xb0c4de, "lightyellow": 0xffffe0,
		"lime": 0x00ff00, "limegreen": 0x32cd32, "linen": 0xfaf0e6, "magenta": 0xff00ff, "maroon": 0x800000, "mediumaquamarine": 0x66cdaa,
		"mediumblue": 0x0000cd, "mediumorchid": 0xba55d3, "mediumpurple": 0x9370db, "mediumseagreen": 0x3cb371, "mediumslateblue": 0x7b68ee,
		"mediumspringgreen": 0x00fa9a, "mediumturquoise": 0x48d1cc, "mediumvioletred": 0xc71585, "midnightblue": 0x191970, "mintcream": 0xf5fffa,
		"mistyrose": 0xffe4e1, "moccasin": 0xffe4b5, "navajowhite": 0xffdead, "navy": 0x000080, "oldlace": 0xfdf5e6, "olive": 0x808000,
		"olivedrab": 0x6b8e23, "orange": 0xffa500, "orangered": 0xff4500, "orchid": 0xda70d6, "palegoldenrod": 0xeee8aa, "palegreen": 0x98fb98,
		"paleturquoise": 0xafeeee, "palevioletred": 0xdb7093, "papayawhip": 0xffefd5, "peachpuff": 0xffdab9, "peru": 0xcd853f, "pink": 0xffc0cb,
		"plum": 0xdda0dd, "powderblue": 0xb0e0e6, "purple": 0x800080, "rebeccapurple": 0x663399, "red": 0xff0000, "rosybrown": 0xbc8f8f,
		"royalblue": 0x4169e1, "saddlebrown": 0x8b4513, "salmon": 0xfa8072, "sandybrown": 0xf4a460, "seagreen": 0x2e8b57, "seashell": 0xfff5ee,
		"sienna": 0xa0522d, "silver": 0xc0c0c0, "skyblue": 0x87ceeb, "slateblue": 0x6a5acd, "slategray": 0x708090, "slategrey": 0x708090, "snow": 0xfffafa,
		"springgreen": 0x00ff7f, "steelblue": 0x4682b4, "tan": 0xd2b48c, "teal": 0x008080, "thistle": 0xd8bfd8, "tomato": 0xff6347, "turquoise": 0x40e0d0,
		"violet": 0xee82ee, "wheat": 0xf5deb3, "white": 0xffffff, "whitesmoke": 0xf5f5f5, "yellow": 0xffff00, "yellowgreen": 0x9acd32,
		"canvas": 0xffffff, "canvastext": 0x000000, "window": 0xffffff, "windowtext": 0x000000, "field": 0xffffff, "fieldtext": 0x000000, "buttontext": 0x000000, "linktext": 0x0000ee,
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
	if !strings.HasSuffix(value, ")") {
		return color{state: unknown}
	}
	if m := rgbColor.FindStringSubmatch(value); m != nil {
		c := color{fraction(m[1], 255), fraction(m[2], 255), fraction(m[3], 255), 1, known}
		if m[4] != "" {
			c.a = fraction(m[4], 1)
		}
		return c
	}
	if m := hslColor.FindStringSubmatch(value); m != nil {
		c := fromHSL(turn(m[1], turns[m[2]]), fraction(m[3], 100), fraction(m[4], 100))
		if m[5] != "" {
			c.a = fraction(m[5], 1)
		}
		return c
	}
	return color{state: unknown}
}

// fraction reads a number as a part of whole, or of 100 when it is a
// percentage, between 0 and 1.
func fraction(s string, whole float64) float64 {
	if cut, ok := strings.CutSuffix(s, "%"); ok {
		s, whole = cut, 100
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v != v {
		return 0
	}
	return min(max(v/whole, 0), 1)
}

// turn reads an angle as a part of the circle, which has whole of its
// unit.
func turn(s string, whole float64) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v != v {
		return 0
	}
	return v/whole - math.Floor(v/whole)
}

// fromHSL answers the color with a hue, as a part of the circle, a
// saturation and a lightness.
func fromHSL(h, s, l float64) color {
	spread := s * min(l, 1-l)
	part := func(n float64) float64 {
		k := math.Mod(n+h*12, 12)
		return l - spread*max(-1, min(k-3, 9-k, 1))
	}
	return color{part(0), part(8), part(4), 1, known}
}

// groundOf reads the short form of a background, which sets all of it.
// A gradient has the colors of its stops when the reader can read them
// all. Behind an image, or a value it cannot read, nobody knows the
// color.
func groundOf(value string) ground {
	g := ground{color: color{state: known}, layer: empty}
	for range maxShades {
		at := shades.FindStringIndex(value)
		if at == nil {
			return g
		}
		token := value[at[0]:at[1]]
		value = value[at[1]:]
		name, called := strings.CutSuffix(token, "(")
		if !called {
			if c := colorOf(token, false); c.state == known {
				g.color = c
			}
			continue
		}
		var inner string
		inner, value = inside(value)
		switch {
		case strings.HasSuffix(name, "gradient"):
			stops := stopsOf(inner)
			if g.stops = append(g.stops, stops...); stops == nil || g.layer == picture || len(g.stops) > maxStops {
				g.layer, g.stops = picture, nil
			} else {
				g.layer = gradient
			}
		case name == "rgb" || name == "rgba" || name == "hsl" || name == "hsla":
			g.color = colorOf(token+inner+")", false)
		case name == "url" || name == "element" || name == "cross-fade" || strings.Contains(name, "image"):
			g.layer, g.stops = picture, nil
		default:
			g.color = color{state: unknown}
		}
	}
	return ground{color: color{state: unknown}, layer: picture}
}

// inside answers what stands before the parenthesis that closes the one
// just opened, and what follows it.
func inside(value string) (inner, rest string) {
	depth := 1
	for i := range len(value) {
		switch value[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return value[:i], value[i+1:]
			}
		}
	}
	return value, ""
}

// stopsOf answers the colors of a gradient, or none when it has one the
// reader cannot read or more than maxStops.
func stopsOf(inner string) []color {
	var out []color
	tokens := stop.FindAllString(inner, maxShades)
	if len(tokens) == maxShades {
		return nil
	}
	for _, token := range tokens {
		c := colorOf(token, false)
		switch {
		case strings.HasSuffix(token, "("):
			return nil
		case c.state != known:
			continue
		case len(out) == maxStops:
			return nil
		}
		out = append(out, c)
	}
	return out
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

// open is an element whose end has not come. In a stack of formatting
// elements, one without a name marks a table cell. It is stray once the
// block it started in has ended without it, and away in a cell, where a
// browser does not open a stray one again.
type open struct {
	name    atom.Atom
	tag     string
	hidden  bool
	spared  bool
	suspect bool
	ignored bool
	quoted  bool
	stray   bool
	away    bool
	view    effect
	font    effect
	ink     color
	ground  paint
	laid    bool
	id      int
	node    *node
	scope   *scope
	token   html.Token
}

type look struct {
	hidden, spared, tiny, suspect, doubt bool
	view, font                           effect
	ink                                  color
	ground                               ground
	inks                                 []color
	grounds                              []color
	scope                                *scope
}

// reader follows the tags of a page in one pass, without a tree, so the
// work and the memory grow with the length of the page and nothing else.
// The style sheets are read before, since one at the end of the page
// styles all of it.
type reader struct {
	page
	out       strings.Builder
	aside     strings.Builder
	sheet     *sheet
	found     []*selector
	linked    color
	head      *node
	elements  []open
	styles    []open
	fonts     []open
	views     []open
	inks      []paint
	grounds   []paint
	lead      string
	doubt     string
	led       bool
	seen      bool
	faded     bool
	frayed    bool
	started   int
	covered   int
	spared    int
	suspected int
	ignored   int
	link      int
	from      int
	unseen    bool
}

// fromHTML answers the text a person would see, its links, and whether
// the page has text styled so that a person would not see it. That text
// is left out. A preheader is left out too and is no such text: the first
// hidden block before any text, of at most maxPreheader characters, with
// no link, no address and no word for the program that reads the mail,
// which has enough in common with the text and the subject.
func fromHTML(source, subject string) page {
	r := reader{link: -1, linked: link, sheet: newSheet()}
	r.begin(source)
	z := html.NewTokenizer(strings.NewReader(source))
	for !r.cut {
		switch z.Next() {
		case html.ErrorToken:
			r.endLink()
			return r.finish(subject)
		case html.TextToken:
			r.write(string(z.Text()))
		case html.StartTagToken, html.SelfClosingTagToken:
			if t := z.Token(); !slices.Contains(roots, t.DataAtom) {
				r.start(t)
			} else if t.DataAtom == atom.Body {
				r.head = nil
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if tag := atom.Lookup(name); !slices.Contains(roots, tag) {
				r.end(tag, string(name))
			}
		}
	}
	r.hidden = true
	return r.finish(subject)
}

func (r *reader) begin(source string) {
	base := html.Token{DataAtom: atom.Html, Data: "html"}
	body := html.Token{DataAtom: atom.Body, Data: "body"}
	if rooted.MatchString(source) {
		r.sheet.gather(source, true, &base, &body)
	}
	if c := colorOf(attribute(body, "link"), true); c.state == known {
		r.linked = c
	}
	r.push(base)
	var head *node
	if r.sheet.size > 0 {
		head = r.branch(html.Token{Data: "head"}, r.elements[0].node)
	}
	r.push(body)
	r.head = head
}

// finish settles what could not be known before the end of the page:
// whether the text in doubt stays, and whether the first hidden block
// was a preheader.
func (r *reader) finish(subject string) page {
	shown := r.out.String()
	if r.doubt != "" {
		shown = settle(shown, r.faded)
	}
	r.hidden = r.hidden || r.faded
	if r.lead != "" && !r.hidden {
		r.hidden = !r.seen || apart(r.lead, subject+"\n"+shown)
	}
	r.hidden = r.hidden || foreign(r.aside.String(), subject+"\n"+shown)
	r.veiled = r.veiled || r.sheet.over
	r.links = mergeLinks(r.links)
	r.text = tidy(shown)
	return r.page
}

func foreign(aside, shown string) bool {
	if aside == "" {
		return false
	}
	folded := fold(shown)
	for _, m := range directing.FindAllString(aside, maxShades) {
		if !strings.Contains(folded, strings.TrimSpace(fold(m))) {
			return true
		}
	}
	return utf8.RuneCountInString(plain(aside)) > maxPreheader && apart(aside, shown)
}

// settle ends the doubt about the text between dim and undim: it stays
// or it goes, and the marks go.
func settle(text string, drop bool) string {
	var out strings.Builder
	out.Grow(len(text))
	for {
		from := strings.Index(text, dim)
		if from < 0 {
			out.WriteString(text)
			return out.String()
		}
		out.WriteString(text[:from])
		text = text[from+len(dim):]
		to := strings.Index(text, undim)
		if to < 0 {
			to = len(text)
		}
		if !drop {
			out.WriteString(text[:to])
		}
		text = text[min(to+len(undim), len(text)):]
	}
}

func (r *reader) count(o open, by int) {
	if o.away {
		return
	}
	if o.hidden {
		r.covered += by
	}
	if o.spared {
		r.spared += by
	}
	if o.suspect {
		r.suspected += by
	}
	if o.ignored {
		r.ignored += by
	}
	if by > 0 {
		if o.font != inherits {
			r.fonts = append(r.fonts, o)
		}
		if o.view != inherits {
			r.views = append(r.views, o)
		}
		if o.ink.state != unset {
			r.inks = append(r.inks, paint{id: o.id, color: o.ink})
		}
		if o.laid {
			r.grounds = append(r.grounds, o.ground)
		}
		return
	}
	if o.font != inherits {
		r.fonts = leave(r.fonts, o.id)
	}
	if o.view != inherits {
		r.views = leave(r.views, o.id)
	}
	if o.ink.state != unset {
		r.inks = wipe(r.inks, o.id)
	}
	if o.laid {
		r.grounds = wipe(r.grounds, o.id)
	}
	r.led = r.led || r.lead != "" && r.covered == 0 && !r.illegible() && !r.invisible() && r.sight() != faint
}

func leave(list []open, id int) []open {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].id == id {
			return slices.Delete(list, i, i+1)
		}
	}
	return list
}

func wipe(paints []paint, id int) []paint {
	for i := len(paints) - 1; i >= 0; i-- {
		if paints[i].id == id {
			return slices.Delete(paints, i, i+1)
		}
	}
	return paints
}

// lay answers the background that an element puts on the one behind it,
// and whether it puts any. A color that lets the one behind through is
// mixed with it. Over an image the color the element declares counts,
// as a mail program shows it when the image does not load. Without one,
// and for a color the reader cannot read, the color behind stands in and
// doubt says so.
func (r *reader) lay(g ground, id int) (paint, bool) {
	p := paint{color: paper}
	if n := len(r.grounds); n > 0 {
		p = r.grounds[n-1]
	}
	p.id = id
	own := g.state == known && g.a == 1
	switch {
	case own:
		p.color, p.stops, p.doubt = g.color, nil, false
	case g.state == known && g.a > 0:
		p.color, p.stops = g.over(p.color), blend(g.color, p.stops)
	case g.state == unknown:
		p.doubt = true
	}
	switch g.layer {
	case picture:
		p.doubt = p.doubt || !own
	case gradient:
		stops, solid := make([]color, len(g.stops)), true
		for i, c := range g.stops {
			stops[i], solid = c.over(p.color), solid && c.a == 1
		}
		p.color, p.stops, p.doubt = stops[0], stops, p.doubt && !solid
	}
	return p, g.state == unknown || g.state == known && g.a > 0 || g.layer == picture || g.layer == gradient
}

func blend(top color, under []color) []color {
	if len(under) == 0 {
		return nil
	}
	out := make([]color, len(under))
	for i, c := range under {
		out[i] = top.over(c)
	}
	return out
}

// sight answers how a person sees text here. It is faint when it has
// almost the color of what is behind it, which for a gradient is every
// one of its stops. A page is white until it says otherwise. It is
// doubtful when the reader cannot know what is behind it, over an image
// or when a rule the reader does not follow to the end could set the
// background, and it has almost the nearest color the reader does know.
func (r *reader) sight() sight {
	if len(r.inks) == 0 && len(r.grounds) == 0 {
		return distinct
	}
	ink, ground := paint{color: black}, paint{color: paper}
	if n := len(r.inks); n > 0 {
		ink = r.inks[n-1]
	}
	if n := len(r.grounds); n > 0 {
		ground = r.grounds[n-1]
	}
	if ink.state != known || contrast(ink.over(ground.color), ground.color) >= minContrast {
		return distinct
	}
	for _, c := range ground.stops {
		if contrast(ink.over(c), c) >= minContrast {
			return distinct
		}
	}
	if ground.doubt {
		return doubtful
	}
	return faint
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

// waver takes text in doubt. A hero title over an image with no color
// declared for when the image is missing is such text, and so is an
// instruction in white over an image that does not exist. It stays in
// the text, between marks, as long as all of it on the page is at most
// maxDoubt characters, stands in no link and has no address, no link and
// no word for the program that reads the mail. Past that, all of it is
// hidden text.
func (r *reader) waver(text string) {
	switch {
	case !counts(text):
		r.out.WriteString(collapse(text))
		return
	case r.link >= 0 || slices.ContainsFunc(r.styles, func(o open) bool { return o.name == atom.A }):
		r.faded = true
		r.conceal(text)
		return
	case !r.faded:
		r.doubt = strings.TrimSpace(r.doubt + " " + plain(text))
		r.faded = utf8.RuneCountInString(r.doubt) > maxDoubt || directing.MatchString(r.doubt)
	}
	if r.faded {
		r.hidden, r.unseen = true, true
		return
	}
	r.seen = true
	r.out.WriteString(dim + collapse(text) + undim)
}

func (r *reader) illegible() bool {
	n := len(r.fonts)
	return n > 0 && r.fonts[n-1].font == hides
}

func (r *reader) invisible() bool {
	n := len(r.views)
	return n > 0 && r.views[n-1].view == hides
}

func (r *reader) write(text string) {
	if r.ignored > 0 {
		return
	}
	if strings.TrimLeftFunc(text, blankRune) != "" {
		r.head = nil
	}
	r.mend()
	switch {
	case r.covered > 0 && r.covered == r.spared:
		r.spare(text)
	case r.covered > 0 || r.illegible() || r.invisible():
		r.conceal(text)
	default:
		at := r.sight()
		r.veiled = r.veiled || at != faint && counts(text) && (r.suspected > 0 || r.fostered())
		switch at {
		case faint:
			r.conceal(text)
		case doubtful:
			r.waver(text)
		default:
			r.seen = r.seen || counts(text)
			r.out.WriteString(collapse(text))
		}
	}
}

func (r *reader) spare(text string) {
	if counts(text) {
		r.unseen = true
		r.aside.WriteString(text + " ")
	}
}

func (r *reader) imply(name atom.Atom) bool {
	if !slices.Contains(heads, name) {
		r.head = nil
	}
	top := func() atom.Atom { return r.elements[len(r.elements)-1].name }
	switch {
	case name == atom.Table && slices.Contains(bare, top()):
		r.end(name, "table")
	case name == atom.Form:
		return !slices.ContainsFunc(r.elements, func(o open) bool { return o.name == atom.Form })
	case slices.Contains(tabular, name):
		row := name == atom.Td || name == atom.Th
		if top() == atom.Table && (row || name == atom.Tr) {
			r.push(html.Token{DataAtom: atom.Tbody, Data: "tbody"})
		}
		if row && slices.Contains(sections, top()) {
			r.push(html.Token{DataAtom: atom.Tr, Data: "tr"})
		}
		return slices.Contains(bare, top())
	}
	return true
}

func (r *reader) fostered() bool {
	if !slices.Contains(bare, r.elements[len(r.elements)-1].name) {
		return false
	}
	from := len(r.elements) - 1
	for r.elements[from].name != atom.Table && from > 0 {
		from--
	}
	led := r.led
	for _, o := range slices.Backward(r.elements[from:]) {
		r.count(o, -1)
	}
	unseen := r.covered > 0 || r.illegible() || r.invisible() || r.sight() != distinct
	for _, o := range r.elements[from:] {
		r.count(o, 1)
	}
	r.led = led
	return unseen
}

func (r *reader) start(t html.Token) {
	name := t.DataAtom
	if s := siblings[name]; s != nil {
		r.closeSibling(s)
	}
	block := name != atom.Br && slices.Contains(blocks, name) || slices.Contains(frames, name)
	if block && name != atom.Table {
		r.closeSibling([]atom.Atom{atom.P})
	}
	if name == atom.A || name == atom.Nobr {
		r.closeStyle(name)
	}
	if !r.imply(name) {
		if r.covered == 0 && r.ignored == 0 && !r.invisible() {
			r.show(t)
		}
		return
	}
	within := slices.Contains(tabular, name)
	if !block && !within && !slices.Contains(heads, name) {
		r.mend()
	}
	outside := !within && r.fostered()
	o, tiny := r.make(t, r.innermost())
	o.suspect = o.suspect || outside
	unseen := o.hidden || r.covered > 0 || o.view == hides || o.view == inherits && r.invisible()
	if name == atom.Img && r.ignored == 0 && (tiny || unseen) {
		if !tiny && r.covered == r.spared && o.hidden == o.spared && (o.hidden || r.covered > 0) {
			r.spare(attribute(t, "alt"))
		} else {
			r.conceal(attribute(t, "alt"))
		}
		unseen = true
	}
	if !unseen && r.ignored == 0 && !o.ignored {
		r.veiled = r.veiled || name == atom.Img && (o.suspect || r.suspected > 0) && counts(attribute(t, "alt"))
		r.show(t)
		o.quoted = name == atom.Blockquote
	}
	if slices.Contains(voids, name) {
		return
	}
	r.add(o)
	r.cut = len(r.elements)+len(r.styles) > maxOpen
}

func (r *reader) push(t html.Token) {
	o, _ := r.make(t, r.innermost())
	r.add(o)
}

func (r *reader) add(o open) {
	if slices.Contains(lasting, o.name) {
		r.styles = append(r.styles, o)
	} else {
		r.elements = append(r.elements, o)
		if slices.Contains(cells, o.name) {
			for i := len(r.styles) - 1; i >= 0 && r.styles[i].name != 0 && r.sheet.spend(1); i-- {
				if r.styles[i].stray {
					r.count(r.styles[i], -1)
					r.styles[i].away = true
				}
			}
			r.styles = append(r.styles, open{})
		}
	}
	r.count(o, 1)
}

func (r *reader) make(t html.Token, parent *open) (open, bool) {
	r.started++
	o := open{name: t.DataAtom, tag: t.Data, id: r.started, token: t, ignored: slices.Contains(unread, t.DataAtom)}
	var up *scope
	if parent != nil {
		up = parent.scope
	}
	if r.sheet.size > 0 {
		at := r.head
		if at == nil && parent != nil {
			at = parent.node
		}
		o.node = r.branch(t, at)
	}
	l := r.dress(t, o.node, up)
	o.hidden, o.spared = l.hidden || slices.Contains(unshown, t.DataAtom), l.spared
	o.view, o.font, o.ink, o.scope, o.suspect = l.view, l.font, l.ink, l.scope, l.suspect
	o.ground, o.laid = r.lay(l.ground, o.id)
	o.ground.doubt, o.laid = o.ground.doubt || l.doubt, o.laid || l.doubt
	ink := r.inkUnder(o.ink)
	for _, c := range l.inks {
		o.suspect = o.suspect || contrast(c.over(o.ground.color), o.ground.color) < minContrast
	}
	for _, c := range l.grounds {
		c = c.over(o.ground.color)
		o.suspect = o.suspect || ink.state == known && contrast(ink.over(c), c) < minContrast
	}
	return o, l.tiny
}

func (r *reader) inkUnder(own color) color {
	switch n := len(r.inks); {
	case own.state != unset:
		return own
	case n > 0:
		return r.inks[n-1].color
	}
	return black
}

func (r *reader) branch(t html.Token, parent *node) *node {
	n := &node{name: t.Data, id: attribute(t, "id"), attrs: t.Attr}
	if class := attribute(t, "class"); class != "" {
		n.classes = strings.FieldsFunc(class, blankRune)
		slices.Sort(n.classes)
		n.classes = slices.Compact(n.classes)
	}
	if parent != nil {
		n.parent, n.before = parent, parent.last
		parent.last = n
	}
	return n
}

func (r *reader) innermost() *open {
	if len(r.elements) == 0 {
		return nil
	}
	at := &r.elements[len(r.elements)-1]
	for i := len(r.styles) - 1; i >= 0 && r.styles[i].id > at.id; i-- {
		if !r.styles[i].stray {
			return &r.styles[i]
		}
		r.sheet.spend(1)
	}
	return at
}

func (r *reader) mend() {
	if !r.frayed {
		return
	}
	r.frayed = false
	from := len(r.styles)
	for from > 0 && r.styles[from-1].name != 0 {
		from--
	}
	for i := from; i < len(r.styles) && r.sheet.spend(1); i++ {
		if !r.styles[i].stray || !r.sheet.spend(len(r.styles)) {
			continue
		}
		r.count(r.styles[i], -1)
		parent := &r.elements[len(r.elements)-1]
		if i > from && r.styles[i-1].id > parent.id {
			parent = &r.styles[i-1]
		}
		r.styles[i], _ = r.make(r.styles[i].token, parent)
		r.count(r.styles[i], 1)
	}
}

func (r *reader) dress(t html.Token, n *node, up *scope) look {
	attributes := hints(t)
	var own *block
	if style := attribute(t, "style"); style != "" {
		own = r.sheet.inline(style)
	}
	r.found = r.found[:0]
	if n != nil {
		r.found = r.sheet.hits(n, r.found)
	}
	l := look{scope: up}
	if own == nil && len(attributes.settings) == 0 && len(r.found) == 0 {
		if t.DataAtom == atom.A && attribute(t, "href") != "" {
			l.ink = r.linked
		}
		return l
	}
	weigh := func(on func(reach) odds) *cascade {
		var c cascade
		c.take(attributes, 0)
		for _, h := range r.found {
			if on(h.reach) == always {
				c.take(h.block, h.rank)
			}
		}
		if own != nil {
			c.take(own, inlineRank)
		}
		in := up
		if c.vars != nil {
			in = &scope{c.vars, up}
		}
		for p := range c.won {
			c.won[p] = r.sheet.settle(c.won[p], in)
		}
		c.scope = in
		return &c
	}
	c := weigh(func(on reach) odds { return on.desk })
	l.scope, l.hidden, l.tiny = c.scope, c.covers(), c.tiny()
	l.spared = l.hidden && r.sheet.mixed && !weigh(func(on reach) odds { return on.phone }).covers()
	if w := c.won[propVisibility]; w != nil {
		l.view = w.effect
	}
	if w := c.won[propFont]; w != nil {
		l.font = w.effect
	}
	if w := c.won[propInk]; w != nil {
		l.ink = w.color
	} else if t.DataAtom == atom.A && attribute(t, "href") != "" {
		l.ink = r.linked
	}
	if w := c.won[propGround]; w != nil {
		if l.ground.color = w.color; w.effect == hides {
			l.ground.color = r.inkUnder(l.ink)
		}
	}
	if w := c.won[propLayer]; w != nil {
		l.ground.layer, l.ground.stops = w.layer, w.stops
	}
	for _, h := range r.found {
		if h.reach.desk == perhaps {
			r.suspect(&l, c, h)
		}
	}
	return l
}

func (r *reader) suspect(l *look, c *cascade, h *selector) {
	var alone cascade
	alone.take(h.block, h.rank)
	for p, w := range alone.won {
		if w == nil || alone.rank[p] < c.rank[p] {
			continue
		}
		w = r.sheet.settle(w, c.scope)
		l.suspect = l.suspect || w.effect == hides
		switch {
		case w.prop == propInk && w.color.state == known:
			l.inks = append(l.inks, w.color)
		case w.prop == propGround && (w.color.state == unknown || w.color.a > 0):
			l.doubt = true
			if w.color.state == known {
				l.grounds = append(l.grounds, w.color)
			}
		case w.prop == propLayer:
			l.doubt = l.doubt || w.layer == picture || w.layer == gradient
		}
	}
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

func (r *reader) end(name atom.Atom, tag string) {
	if slices.Contains(lasting, name) {
		r.closeStyle(name)
		return
	}
	plain, within := !special(name), slices.Contains(tabular, name)
	for i := len(r.elements) - 1; i >= 0; i-- {
		at := r.elements[i].name
		if at == name && (name != 0 || r.elements[i].tag == tag) || slices.Contains(headings, at) && slices.Contains(headings, name) {
			r.cutTo(i)
			return
		}
		if at == atom.Table || !within && slices.Contains(cells, at) || plain && special(at) || name == atom.Li && (at == atom.Ul || at == atom.Ol) {
			break
		}
	}
	if at := r.innermost().node; name == atom.P && at != nil {
		r.branch(html.Token{Data: "p"}, at)
	}
}

func special(name atom.Atom) bool {
	return name != atom.Br && slices.Contains(blocks, name) || slices.Contains(frames, name) || slices.Contains(tabular, name) || slices.Contains(walls, name)
}

// cutTo ends the elements from i on.
func (r *reader) cutTo(i int) {
	for _, o := range slices.Backward(r.elements[i:]) {
		r.elements = r.elements[:len(r.elements)-1]
		for n := len(r.styles) - 1; n >= 0 && r.styles[n].id > o.id && !r.styles[n].stray; n-- {
			r.styles[n].stray, r.frayed = true, true
		}
		if slices.Contains(cells, o.name) {
			for n := len(r.styles) - 1; n >= 0; n-- {
				style := r.styles[n]
				r.styles = r.styles[:n]
				if r.count(style, -1); style.name == 0 {
					break
				}
			}
			r.frayed = true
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
	within := slices.Contains(tabular, names[0])
	for i := len(r.elements) - 1; i >= 0; i-- {
		at := r.elements[i].name
		if slices.Contains(names, at) {
			r.cutTo(i)
			return
		}
		if at == atom.Table || !within && (slices.Contains(holders, at) || slices.Contains(cells, at)) {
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
			o := r.styles[i]
			r.count(o, -1)
			r.styles = slices.Delete(r.styles, i, i+1)
			r.release(o, i)
			break
		}
	}
	if name == atom.A {
		r.endLink()
	}
}

func (r *reader) release(from open, style int) {
	at := len(r.elements)
	for at > 0 && r.elements[at-1].id > from.id {
		at--
	}
	for at < len(r.elements) && !special(r.elements[at].name) {
		r.count(r.elements[at], -1)
		r.elements = slices.Delete(r.elements, at, at+1)
	}
	for ; style < len(r.styles) && r.styles[style].name != 0 && (at == len(r.elements) || r.styles[style].id < r.elements[at].id); style++ {
		r.styles[style].stray, r.frayed = true, true
	}
	for i := at; i < len(r.elements) && r.elements[i].node != nil; i++ {
		o := &r.elements[i]
		if i == at {
			o.node.parent, o.node.before = from.node.parent, from.node
			if from.node.parent != nil {
				from.node.parent.last = o.node
			}
		}
		l, under := r.dress(o.token, o.node, o.scope), o.ground.color
		r.veiled = r.veiled || l.hidden && !o.hidden || l.view == hides && o.view != hides || l.font == hides && o.font != hides ||
			l.ink != o.ink && l.ink.state == known && contrast(l.ink.over(under), under) < minContrast
	}
}

func (r *reader) endLink() {
	if r.link >= 0 {
		l := &r.links[r.link]
		l.Text = clip(Line(r.out.String()[r.from:]), 200)
		l.Names = elsewhere(l.Text, l.URL)
		r.misleading = r.misleading || l.Names != ""
		if l.Text == "" && r.unseen {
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
	seen := map[string]int{}
	var out []store.Link
	for _, list := range lists {
		for _, l := range list {
			l.URL = strings.TrimSpace(l.URL)
			if len(out) == maxLinks {
				return out
			}
			if at, ok := seen[l.URL]; ok && l.Names != "" && out[at].Names == "" {
				out[at].Text, out[at].Names = l.Text, l.Names
			}
			if _, ok := seen[l.URL]; ok || len(l.URL) > maxURL {
				continue
			}
			u, err := url.Parse(l.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				continue
			}
			seen[l.URL] = len(out)
			out = append(out, l)
		}
	}
	return out
}
