package mail

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type prop int

const (
	propDisplay prop = iota
	propOpacity
	propHeight
	propWidth
	propMaxHeight
	propMaxWidth
	propIndent
	propLeft
	propTop
	propMarginLeft
	propMarginTop
	propVisibility
	propFont
	propInk
	propGround
	propLayer
	propOutlook
	props
)

type effect int

const (
	inherits effect = iota
	shows
	hides
)

// setting is what a declaration does to one property. It is loose when
// the reader is not sure that a browser takes the value, and wary when it
// is not sure that the text can still be seen.
type setting struct {
	prop    prop
	effect  effect
	loud    bool
	loose   bool
	wary    bool
	size    float64
	em      float64
	color   color
	layer   layer
	stops   []color
	name    string
	pending []token
}

type custom struct {
	name  string
	loud  bool
	value []token
}

// block is the declarations of a rule. It is odd when one of them can hide
// an element in a way the reader does not weigh, and moves when one starts
// an animation. A swap puts a picture in the place of what the element
// has, and fills are colors that text takes over its own.
type block struct {
	settings         []setting
	customs          []custom
	fills            []color
	odd, moves, swap bool
}

func (b *block) idle() bool {
	return len(b.settings)+len(b.customs)+len(b.fills) == 0 && !b.odd && !b.moves && !b.swap
}

const (
	maxLayers = 64
	openLayer = maxLayers + 1
	ownLayer  = openLayer + 1
	loudLayer = ownLayer + 1

	idRank    = int64(1) << 50
	classRank = int64(1) << 40
	tagRank   = int64(1) << 30

	pageWidth  = 1280
	pageHeight = 800
	fontPixels = 16
	minFont    = 2
	minOpacity = 0.1
	farIndent  = -100
	farAway    = -1000

	// unsure stands for a length that the reader cannot work out, and that
	// is taken to show what it is on.
	unsure = 100
	// widest is how many pixels a hundredth of a page has at least.
	widest = 3
)

var (
	concerns = map[string][]prop{
		"display": {propDisplay}, "opacity": {propOpacity}, "height": {propHeight}, "width": {propWidth}, "max-height": {propMaxHeight}, "max-width": {propMaxWidth},
		"text-indent": {propIndent}, "left": {propLeft}, "top": {propTop}, "margin-left": {propMarginLeft}, "margin-top": {propMarginTop}, "margin": {propMarginTop, propMarginLeft},
		"visibility": {propVisibility}, "font-size": {propFont}, "font": {propFont}, "color": {propInk},
		"background-color": {propGround}, "background-image": {propLayer}, "background": {propGround, propLayer}, "mso-hide": {propOutlook},
	}
	units = map[string]float64{
		"": 1, "%": 1, "px": 1, "pt": 4.0 / 3, "pc": 16, "in": 96, "cm": 37.8, "mm": 3.78, "q": 0.945, "em": fontPixels, "rem": fontPixels, "ex": 8, "rex": 8,
		"ch": 8, "rch": 8, "cap": 12, "rcap": 12, "ic": 16, "ric": 16, "lh": 19, "rlh": 19, "vw": pageWidth / 100.0, "vi": pageWidth / 100.0, "vmax": pageWidth / 100.0,
		"vh": pageHeight / 100.0, "vb": pageHeight / 100.0, "vmin": pageHeight / 100.0, "svw": pageWidth / 100.0, "lvw": pageWidth / 100.0, "dvw": pageWidth / 100.0,
		"svh": pageHeight / 100.0, "lvh": pageHeight / 100.0, "dvh": pageHeight / 100.0, "cqw": 6, "cqh": 6, "cqi": 6, "cqb": 6, "cqmin": 6, "cqmax": 6,
	}
	sums      = strings.Fields("calc -webkit-calc min max clamp")
	defaults  = strings.Fields("inherit initial unset")
	unitless  = strings.Fields("color background-color font-size text-indent letter-spacing word-spacing vertical-align width height max-width max-height left top right bottom margin margin-left margin-top margin-right margin-bottom")
	displays  = strings.Fields("block inline inline-block table inline-table table-row table-cell table-row-group table-header-group table-footer-group table-caption list-item flex inline-flex grid inline-grid flow-root contents -webkit-box -webkit-inline-box -webkit-flex -webkit-inline-flex inherit initial unset")
	extents   = strings.Fields("min-content max-content fit-content -webkit-fill-available -moz-available stretch inherit initial unset")
	taken     = strings.Fields("env attr if inherit sibling-index sibling-count random random-item first-valid toggle")
	generic   = strings.Fields("serif sans-serif monospace cursive fantasy system-ui math emoji")
	wide      = strings.Fields("inherit initial unset revert revert-layer default")
	weights   = strings.Fields("bold bolder lighter")
	stretches = strings.Fields("ultra-condensed extra-condensed condensed semi-condensed semi-expanded expanded extra-expanded ultra-expanded")
	fontSizes = strings.Fields("xx-small x-small small medium large x-large xx-large xxx-large initial")
	fontNames = strings.Fields("caption icon menu message-box small-caption status-bar initial")
	pictures  = strings.Fields("url image-set -webkit-image-set image cross-fade -webkit-cross-fade element linear-gradient radial-gradient conic-gradient repeating-linear-gradient repeating-radial-gradient repeating-conic-gradient -webkit-linear-gradient -webkit-radial-gradient -webkit-repeating-linear-gradient -webkit-repeating-radial-gradient -webkit-gradient")
	repeats   = strings.Fields("repeat no-repeat repeat-x repeat-y space round")
	attached  = strings.Fields("scroll fixed local")
	placings  = strings.Fields("left right top bottom center")
	areas     = strings.Fields("border-box padding-box content-box text")
	boxes     = []atom.Atom{atom.Body, atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th}
)

func (b *block) declare(name string, value []token) {
	if value = trim(value); tangled(value) {
		b.odd = true
		return
	}
	loud := false
	if n := len(value); n > 1 && value[n-1].says("important") {
		if rest := trim(value[:n-1]); len(rest) > 0 && rest[len(rest)-1].is("!") {
			loud, value = true, trim(rest[:len(rest)-1])
		}
	}
	if slices.ContainsFunc(value, func(t token) bool { return t.kind == tokBad || t.is("!") }) {
		return
	}
	back := len(value) == 1 && value[0].kind == tokWord && strings.HasPrefix(strings.ToLower(value[0].text), "revert")
	if strings.HasPrefix(name, "--") {
		b.odd = b.odd || back
		b.customs = append(b.customs, custom{name, loud, slices.Clone(value)})
		return
	}
	name = strings.ToLower(name)
	if other, ok := aliases[name]; ok {
		name = other
	}
	concerned := concerns[name]
	if len(value) == 0 {
		return
	}
	wary := b.weigh(name, unspaced(value))
	if len(concerned) == 0 {
		return
	}
	if back || slices.ContainsFunc(value, func(t token) bool {
		return t.kind == tokCall && (slices.Contains(taken, t.text) || strings.HasPrefix(t.text, "--"))
	}) {
		b.odd = true
		return
	}
	if slices.ContainsFunc(value, func(t token) bool { return t.kind == tokCall && t.text == "var" }) {
		if !refers(value) {
			return
		}
		value = slices.Clone(value)
		for _, p := range concerned {
			b.settings = append(b.settings, setting{prop: p, loud: loud, name: name, pending: value})
		}
		return
	}
	for _, s := range settingsOf(name, concerned[0], unspaced(value)) {
		s.loud, s.wary = loud, wary
		b.settings = append(b.settings, s)
	}
}

func settingsOf(name string, p prop, value []token) []setting {
	one := func(e effect) []setting { return []setting{{prop: p, effect: e, size: math.Inf(1)}} }
	keyword := ""
	if len(value) == 1 && value[0].kind == tokWord {
		keyword = strings.ToLower(value[0].text)
	}
	size, sized := extent(value)
	switch p {
	case propDisplay:
		if keyword == "none" || keyword == "table-column" || keyword == "table-column-group" {
			return one(hides)
		}
		if slices.Contains(displays, keyword) {
			return one(shows)
		}
	case propVisibility:
		switch keyword {
		case "hidden", "collapse":
			return one(hides)
		case "visible", "initial":
			return one(shows)
		case "inherit", "unset":
			return one(inherits)
		}
	case propOpacity:
		if value[0].kind == tokCall {
			amount, how := reckon(value)
			size, sized = amount.plain+amount.part/100, how != never && amount.px == 0
			if how == perhaps {
				size = 1
			}
		} else if len(value) == 1 && value[0].kind == tokNumber {
			size, sized = value[0].size, value[0].text == "" || value[0].text == "%"
			if value[0].text == "%" {
				size /= 100
			}
		}
		if sized && size < minOpacity {
			return one(hides)
		}
		if sized {
			return []setting{{prop: p, effect: shows, size: size}}
		}
		if slices.Contains(defaults, keyword) {
			return one(shows)
		}
	case propHeight, propWidth, propMaxHeight, propMaxWidth:
		if size < 0 && value[0].kind == tokCall {
			size = 0
		}
		free := "auto"
		if p == propMaxHeight || p == propMaxWidth {
			free = "none"
		}
		switch {
		case keyword == free || slices.Contains(extents, keyword):
			return one(shows)
		case !sized || size < 0:
		case size == 0:
			return []setting{{prop: p, effect: hides}}
		case value[0].text == "%":
			return one(shows)
		default:
			return []setting{{prop: p, effect: shows, size: size}}
		}
	case propIndent:
		if first, ok := extent(value[:1]); ok && first <= farIndent || sized && size <= farIndent {
			return one(hides)
		}
		if sized || slices.Contains(defaults, keyword) {
			return one(shows)
		}
	case propLeft, propTop, propMarginLeft, propMarginTop:
		if name == "margin" {
			return margins(value)
		}
		if sized && size <= farAway {
			return one(hides)
		}
		if sized || keyword == "auto" || slices.Contains(defaults, keyword) {
			return one(shows)
		}
	case propFont:
		loose := false
		if name == "font" {
			loose = slices.ContainsFunc(divide(value, ","), func(one []token) bool {
				return len(one) > 1 && slices.ContainsFunc(one, func(t token) bool { return t.kind == tokWord && slices.Contains(generic, strings.ToLower(t.text)) }) && !one[len(one)-2].says("/") && !slices.Contains(generic, strings.ToLower(one[len(one)-1].text))
			})
			value = fontSizeIn(value)
		}
		if e, size, em, ok := fontEffect(value); ok {
			return []setting{{prop: p, effect: e, size: size, em: em, loose: loose}}
		}
	case propInk:
		if c, ok := tint(value); ok {
			return []setting{{prop: p, color: c, loose: c.state == unknown}}
		}
	case propGround:
		if name == "background" && keyword != "currentcolor" {
			if layered(value) {
				g, loose := groundOf(spell(value)), !graded(value)
				return []setting{{prop: propGround, color: g.color, loose: loose}, {prop: propLayer, layer: g.layer, stops: g.stops, loose: loose}}
			}
			return nil
		}
		if keyword == "currentcolor" {
			return one(hides)
		}
		if slices.Contains(defaults, keyword) {
			return []setting{{prop: p, color: color{state: known}}}
		}
		if c, ok := tint(value); ok {
			return []setting{{prop: p, color: c}}
		}
	case propLayer:
		if pictured(value) {
			g := groundOf(spell(value))
			if g.state == unknown {
				g.layer, g.stops = picture, nil
			}
			return []setting{{prop: p, layer: g.layer, stops: g.stops, loose: !graded(value)}}
		}
	case propOutlook:
		if keyword == "all" || keyword == "screen" {
			return one(hides)
		}
		return one(shows)
	}
	return nil
}

// extent answers a length in pixels, or in percent.
func extent(value []token) (float64, bool) {
	if len(value) == 1 && value[0].kind == tokNumber {
		t := value[0]
		unit, ok := units[t.text]
		return t.size * unit, ok && (t.text != "" || t.size == 0)
	}
	v, how := reckon(value)
	if how == perhaps {
		return unsure, true
	}
	return v.px + v.part, how == always && v.length
}

// amount is what a calculation comes to: a number, or a length that is some
// pixels and some percent of what is around.
type amount struct {
	plain, px, part float64
	length          bool
}

func (a amount) plus(b amount, by float64) amount {
	return amount{a.plain + by*b.plain, a.px + by*b.px, a.part + by*b.part, a.length}
}

// reckoner works out calc() and its like. It is wrong where no browser
// takes the value, and lost where the reader cannot tell what it comes to.
type reckoner struct {
	rest        []token
	depth       int
	wrong, lost bool
}

// reckon answers what a calculation comes to, and how sure that is: never
// for a value that no browser takes.
func reckon(value []token) (amount, odds) {
	if len(value) < 3 || value[0].kind != tokCall || !slices.Contains(sums, value[0].text) || closing(value, 0) != len(value)-1 {
		return amount{}, never
	}
	r := reckoner{rest: value}
	v := r.factor()
	switch {
	case r.wrong:
		return amount{}, never
	case r.lost || v.px*v.part < 0 && (v.part < 0 || v.px < -widest*v.part):
		return amount{}, perhaps
	}
	return v, always
}

func (r *reckoner) sum() amount {
	v := r.product()
	for len(r.rest) > 0 && (r.rest[0].is("+") || r.rest[0].is("-")) {
		by := 1.0
		if r.rest[0].is("-") {
			by = -1
		}
		r.rest = r.rest[1:]
		next := r.product()
		r.wrong = r.wrong || v.length != next.length && !r.lost
		v = v.plus(next, by)
	}
	r.wrong = r.wrong || len(r.rest) > 0
	return v
}

func (r *reckoner) product() amount {
	v := r.factor()
	for len(r.rest) > 0 && (r.rest[0].is("*") || r.rest[0].is("/")) {
		over := r.rest[0].is("/")
		r.rest = r.rest[1:]
		next := r.factor()
		if v.plain != 0 && next.length && !over {
			v, next = next, v
		}
		r.wrong = r.wrong || next.length && !r.lost && (over || v.length)
		by := next.plain
		if over {
			r.lost = r.lost || by == 0
			by = 1 / max(by, 1e-9)
		}
		v = amount{v.plain * by, v.px * by, v.part * by, v.length || next.length}
	}
	return v
}

func (r *reckoner) factor() amount {
	if len(r.rest) == 0 {
		r.wrong = true
		return amount{}
	}
	t := r.rest[0]
	if t.kind == tokNumber {
		r.rest = r.rest[1:]
		unit, ok := units[t.text]
		r.wrong = r.wrong || !ok
		switch t.text {
		case "":
			return amount{plain: t.size}
		case "%":
			return amount{part: t.size, length: true}
		}
		return amount{px: t.size * unit, length: true}
	}
	end := closing(r.rest, 0)
	if t.kind != tokCall && !t.is("(") || end >= len(r.rest) {
		r.wrong, r.lost = r.wrong || t.kind != tokWord, true
		r.rest = r.rest[1:]
		return amount{}
	}
	inner := r.rest[1:end]
	r.rest = r.rest[end+1:]
	if t.kind == tokCall && !slices.Contains(sums, t.text) || r.depth == maxNested {
		r.lost = true
		return amount{}
	}
	var args []amount
	for _, one := range divide(inner, ",") {
		in := reckoner{rest: one, depth: r.depth + 1}
		args = append(args, in.sum())
		r.wrong, r.lost = r.wrong || in.wrong, r.lost || in.lost
	}
	first := args[0]
	if len(args) == 1 {
		return first
	}
	lengths, parts := 0.0, 0.0
	for _, a := range args {
		r.wrong = r.wrong || a.length != first.length && !r.lost
		lengths, parts = lengths+math.Abs(a.px), parts+math.Abs(a.part)
	}
	r.lost = r.lost || lengths > 0 && parts > 0
	size := func(a, b amount) int { return cmp.Compare(a.plain+a.px+a.part, b.plain+b.px+b.part) }
	switch {
	case t.text == "min":
		return slices.MinFunc(args, size)
	case t.text == "max":
		return slices.MaxFunc(args, size)
	case t.text == "clamp" && len(args) == 3:
		return slices.MaxFunc([]amount{first, slices.MinFunc(args[1:], size)}, size)
	}
	r.wrong = true
	return amount{}
}

func margins(value []token) []setting {
	var sides []effect
	for len(value) > 0 {
		end := closing(value, 0) + 1
		size, sized := extent(value[:end])
		switch {
		case sized && size <= farAway:
			sides = append(sides, hides)
		case sized || value[0].says("auto") || len(value) == 1 && slices.Contains(defaults, strings.ToLower(value[0].text)):
			sides = append(sides, shows)
		default:
			return nil
		}
		value = value[end:]
	}
	if len(sides) == 0 || len(sides) > 4 {
		return nil
	}
	return []setting{{prop: propMarginTop, effect: sides[0]}, {prop: propMarginLeft, effect: sides[[]int{0, 1, 1, 3}[len(sides)-1]]}}
}

// fontSizeIn answers the size in the short form of a font, or nil when no
// browser takes the value: what comes before the size, and after it the
// names of the font, have an order.
func fontSizeIn(value []token) []token {
	if len(value) == 1 && value[0].kind == tokWord {
		if slices.Contains(fontNames, strings.ToLower(value[0].text)) {
			return []token{{kind: tokWord, text: "medium"}}
		}
		return value
	}
	var before [4]int
	for normal := 0; ; {
		if len(value) == 0 {
			return nil
		}
		t := value[0]
		switch word := strings.ToLower(t.text); {
		case t.says("normal"):
			normal++
		case t.says("italic") || t.says("oblique"):
			if before[0]++; word == "oblique" && len(value) > 1 && value[1].kind == tokNumber && turns[value[1].text] != 0 && value[1].text != "" {
				value = value[1:]
			}
		case t.says("small-caps"):
			before[1]++
		case t.kind == tokWord && slices.Contains(weights, word) || t.kind == tokNumber && word == "" && t.size >= 1 && t.size <= 1000:
			before[2]++
		case t.kind == tokWord && slices.Contains(stretches, word):
			before[3]++
		default:
			normal = -1
		}
		if normal < 0 {
			break
		}
		if slices.Max(before[:]) > 1 || normal+before[0]+before[1]+before[2]+before[3] > len(before) {
			return nil
		}
		value = value[1:]
	}
	end := min(closing(value, 0)+1, len(value))
	size, rest := value[:end], value[end:]
	if _, sized := extent(size); !sized && !slices.Contains(fontSizes, strings.ToLower(size[0].text)) && !size[0].says("smaller") && !size[0].says("larger") {
		return nil
	}
	if len(rest) > 1 && rest[0].is("/") {
		end = min(closing(rest, 1)+1, len(rest))
		if _, sized := extent(rest[1:end]); !sized && !rest[1].says("normal") && (rest[1].kind != tokNumber || rest[1].text != "") {
			return nil
		}
		rest = rest[end:]
	}
	for _, name := range divide(rest, ",") {
		if len(name) == 1 && name[0].kind == tokWord && slices.Contains(wide, strings.ToLower(name[0].text)) || len(name) == 0 || len(name) > 1 && slices.ContainsFunc(name, func(t token) bool { return t.kind != tokWord }) || name[0].kind != tokWord && name[0].kind != tokString {
			return nil
		}
	}
	return size
}

// fontEffect answers what the size of a font does to a text, and the size:
// in pixels, or as a part of the size around it.
func fontEffect(value []token) (e effect, size, em float64, ok bool) {
	if len(value) != 1 || value[0].kind != tokNumber {
		size, sized := extent(value)
		switch {
		case sized && size < minFont:
			return hides, 0, 0, true
		case sized:
			return shows, size, 0, true
		case len(value) != 1 || value[0].kind != tokWord:
			return 0, 0, 0, false
		}
		switch name := strings.ToLower(value[0].text); name {
		case "inherit", "unset":
			return inherits, 0, 1, true
		case "smaller":
			return inherits, 0, 1 / 1.2, true
		case "larger":
			return inherits, 0, 1.2, true
		default:
			return shows, fontPixels, 0, slices.Contains(fontSizes, name)
		}
	}
	size, ok = extent(value)
	unit := value[0].text
	if unit == "%" {
		size *= fontPixels / 100.0
	}
	switch {
	case !ok || size < 0:
		return 0, 0, 0, false
	case size < minFont:
		return hides, 0, 0, true
	case unit == "%" || unit == "em":
		return inherits, 0, size / fontPixels, true
	}
	return shows, size, 0, true
}

func tint(value []token) (color, bool) {
	switch {
	case len(value) == 0:
	case len(value) == 1 && value[0].kind == tokHash:
		c := colorOf("#" + value[0].text)
		return c, c.state == known
	case len(value) == 1 && value[0].kind == tokWord:
		switch name := strings.ToLower(value[0].text); name {
		case "inherit", "unset", "currentcolor":
			return color{}, true
		case "initial":
			return black, true
		default:
			c := colorOf(name)
			return c, c.state == known
		}
	case value[0].kind == tokCall && closing(value, 0) == len(value)-1:
		name, inner := value[0].text, value[1:len(value)-1]
		switch both := divide(inner, ","); {
		case name == "light-dark":
			light, ok := tint(both[0])
			if len(both) == 2 && ok {
				_, ok = tint(both[1])
			}
			return light, ok && len(both) == 2
		case ordered(name, inner):
			return colorOf(spell(value)), true
		}
		return color{state: unknown}, !strings.HasPrefix(name, "rgb") && !strings.HasPrefix(name, "hsl") ||
			slices.ContainsFunc(inner, func(t token) bool { return t.kind == tokCall || t.says("from") })
	}
	return color{}, false
}

// refers reports whether each var() in a value names a variable, and
// whether the value has no bracket that closes nothing. A browser takes no
// other value.
func refers(value []token) bool {
	var closers []byte
	for i, t := range value {
		if len(closers) == 0 && (t.is(")") || t.is("]") || t.is("}")) || len(closers) > 0 && (t.is(")") || t.is("]") || t.is("}")) && t.text[0] != closers[len(closers)-1] {
			return false
		}
		closers = nest(closers, t)
		if t.kind == tokCall && t.text == "var" {
			name := trim(divide(value[i+1:min(closing(value, i), len(value))], ",")[0])
			if len(name) != 1 || name[0].kind != tokWord || !strings.HasPrefix(name[0].text, "--") {
				return false
			}
		}
	}
	return true
}

// ordered reports whether rgb(), hsl() and the same with an "a" have what a
// browser asks for: three numbers with commas between them or none.
func ordered(name string, inner []token) bool {
	if name = strings.TrimSuffix(name, "a"); name != "rgb" && name != "hsl" {
		return false
	}
	parts := divide(inner, ",")
	number := func(t token) bool { return t.kind == tokNumber || t.says("none") }
	if len(parts) == 1 {
		return len(inner) == 3 && !slices.ContainsFunc(inner, func(t token) bool { return !number(t) }) ||
			len(inner) == 5 && inner[3].is("/") && number(inner[0]) && number(inner[1]) && number(inner[2]) && number(inner[4])
	}
	if len(parts) != 3 && len(parts) != 4 || slices.ContainsFunc(parts, func(part []token) bool { return len(part) != 1 || part[0].kind != tokNumber }) {
		return false
	}
	return parts[1][0].text == parts[2][0].text && (name == "hsl" || parts[0][0].text == parts[1][0].text)
}

// pictured reports whether a value is a list of images.
func pictured(value []token) bool {
	return len(value) == 1 && slices.Contains(defaults, strings.ToLower(value[0].text)) || !slices.ContainsFunc(divide(value, ","), func(one []token) bool {
		return len(one) == 0 || !one[0].says("none") && one[0].kind != tokURL && (one[0].kind != tokCall || !slices.Contains(pictures, one[0].text)) || closing(one, 0) != len(one)-1
	})
}

// graded reports whether the gradients in a value have two stops or more,
// each with one color, as every browser asks for.
func graded(value []token) bool {
	for i, t := range value {
		if t.kind != tokCall || !strings.HasSuffix(t.text, "gradient") || t.text == "-webkit-gradient" {
			continue
		}
		stops := divide(value[i+1:min(closing(value, i), len(value))], ",")
		for n, stop := range stops {
			tints := 0
			for len(stop) > 0 {
				end := min(closing(stop, 0)+1, len(stop))
				if _, ok := tint(stop[:end]); ok {
					tints++
				}
				stop = stop[end:]
			}
			if tints > 1 || tints == 0 && (n > 0 || len(stops) < 3) {
				return false
			}
		}
		if len(stops) < 2 {
			return false
		}
	}
	return true
}

// placed reports whether the words and lengths of a place on a background
// go together: one for each side of the page.
func placed(place []token) bool {
	across := func(t token) bool { return t.says("left") || t.says("right") }
	down := func(t token) bool { return t.says("top") || t.says("bottom") }
	switch len(place) {
	case 0, 1:
		return true
	case 2:
		if across(place[0]) && across(place[1]) || down(place[0]) && down(place[1]) {
			return false
		}
		return (place[1].kind == tokWord || !down(place[0])) && (place[0].kind == tokWord || !across(place[1]))
	}
	var sides [2]int
	for i, t := range place {
		switch {
		case across(t):
			sides[0]++
		case down(t):
			sides[1]++
		case t.kind != tokWord && (i == 0 || !across(place[i-1]) && !down(place[i-1])):
			return false
		}
	}
	return sides[0] < 2 && sides[1] < 2
}

// layered reports whether a browser takes the short form of a background:
// layers with commas between them, each with at most one image, one
// place, which may have a size after "/", and one color in the last one.
func layered(value []token) bool {
	if len(value) == 1 && slices.Contains(defaults, strings.ToLower(value[0].text)) {
		return true
	}
	layers := divide(value, ",")
	for n, one := range layers {
		var images, tints, repeat, moves, kinds, sizes int
		var places []token
		after := ""
		for len(one) > 0 {
			end := min(closing(one, 0)+1, len(one))
			part, word := one[:end], strings.ToLower(one[0].text)
			one = one[end:]
			_, sized := extent(part)
			_, tinted := tint(part)
			before := after
			after = ""
			switch {
			case part[0].kind == tokURL || part[0].says("none") || part[0].kind == tokCall && slices.Contains(pictures, word):
				images++
			case part[0].is("/") && before == "place":
				after = "size"
			case before == "size" && (sized || slices.Contains([]string{"auto", "cover", "contain"}, word)):
				if sizes++; sizes < 2 {
					after = "size"
				}
			case sized || part[0].kind == tokWord && slices.Contains(placings, word):
				if places = append(places, part[0]); len(places) > 1 && before != "place" {
					return false
				}
				after = "place"
			case part[0].kind == tokWord && slices.Contains(repeats, word):
				if repeat++; word == "repeat-x" || word == "repeat-y" {
					repeat++
				}
			case part[0].kind == tokWord && slices.Contains(attached, word):
				moves++
			case part[0].kind == tokWord && slices.Contains(areas, word):
				kinds++
			case tinted && !slices.Contains(defaults, word):
				tints++
			default:
				return false
			}
		}
		if images > 1 || tints > 1 || tints > 0 && n < len(layers)-1 || repeat > 2 || moves > 1 || kinds > 2 || len(places) > 4 || !placed(places) || after == "size" && sizes == 0 || images+tints+repeat+moves+kinds+len(places) == 0 {
			return false
		}
	}
	return true
}

func lookup(t html.Token, key string) (string, bool) {
	for _, a := range t.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func hints(t html.Token) *block {
	var b block
	set := func(key string, s setting) {
		if _, ok := lookup(t, key); ok {
			b.settings = append(b.settings, s)
		}
	}
	set("hidden", setting{prop: propDisplay, effect: hides})
	set("popover", setting{prop: propDisplay, effect: hides})
	switch {
	case t.DataAtom == atom.Button:
		b.settings = append(b.settings, setting{prop: propInk, color: black}, setting{prop: propGround, color: solid(0xefefef)}, setting{prop: propFont, effect: shows})
	case t.DataAtom == atom.Dialog:
		if _, open := lookup(t, "open"); !open {
			b.settings = append(b.settings, setting{prop: propDisplay, effect: hides})
		}
	case t.DataAtom == atom.Font:
		set("color", setting{prop: propInk, color: attributeColor(attribute(t, "color"))})
	case t.DataAtom == atom.Img:
		for key, p := range map[string]prop{"width": propWidth, "height": propHeight} {
			size := math.Inf(1)
			if speck.MatchString(attribute(t, key)) {
				size = 0
			}
			set(key, setting{prop: p, effect: shows, size: size})
		}
	case slices.Contains(boxes, t.DataAtom):
		if t.DataAtom == atom.Body {
			set("text", setting{prop: propInk, color: attributeColor(attribute(t, "text"))})
		}
		set("bgcolor", setting{prop: propGround, color: attributeColor(attribute(t, "bgcolor"))})
		if strings.TrimSpace(attribute(t, "background")) != "" {
			set("background", setting{prop: propLayer, layer: picture})
		}
	}
	return &b
}

type variable struct {
	rank  weight
	value []token
}

// weight is what a rule has against another one: its layer, where a rule
// outside every layer has openLayer, and then its rank.
type weight struct {
	layer int
	rank  int64
}

// loud answers the weight with !important, which turns the layers around.
func (w weight) loud() weight {
	if w.layer != ownLayer {
		w.layer = openLayer - w.layer
	}
	w.layer += loudLayer
	return w
}

func (w weight) of(loud bool) weight {
	if loud {
		return w.loud()
	}
	return w
}

func (w weight) under(o weight) bool {
	return w.layer < o.layer || w.layer == o.layer && w.rank < o.rank
}

// source is a block that styles an element, and the rule it comes from,
// which an attribute has none of.
type source struct {
	*block
	weight
	by *selector
}

// cascade is what wins on an element: for each property the setting, the
// one it was written as, and the rule that brought it.
type cascade struct {
	won     [props]*setting
	written [props]*setting
	by      [props]*selector
	rank    [props]weight
	vars    map[string]variable
	scope   *scope
}

func (c *cascade) take(from source) {
	for i := range from.settings {
		s := &from.settings[i]
		if at := from.of(s.loud); !at.under(c.rank[s.prop]) {
			c.won[s.prop], c.written[s.prop], c.by[s.prop], c.rank[s.prop] = s, s, from.by, at
		}
	}
	for _, v := range from.customs {
		at := from.of(v.loud)
		if !at.under(c.vars[v.name].rank) {
			if c.vars == nil {
				c.vars = map[string]variable{}
			}
			c.vars[v.name] = variable{at, v.value}
		}
	}
}

func (c *cascade) covers() bool {
	for p := propDisplay; p < propVisibility; p++ {
		if s := c.won[p]; s != nil && s.effect == hides {
			return true
		}
	}
	return false
}

func (c *cascade) tiny() bool {
	for _, p := range []prop{propHeight, propWidth, propMaxHeight, propMaxWidth} {
		if s := c.won[p]; s != nil && s.size <= 1 {
			return true
		}
	}
	return false
}

type scope struct {
	vars map[string]variable
	up   *scope
}

func (s *scope) find(name string) ([]token, *scope, bool) {
	for ; s != nil; s = s.up {
		if v, ok := s.vars[name]; ok && (len(v.value) != 1 || !v.value[0].says("inherit") && !v.value[0].says("unset")) {
			return v.value, s, len(v.value) != 1 || !v.value[0].says("initial")
		}
	}
	return nil, nil, false
}
