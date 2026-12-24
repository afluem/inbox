package mail

import (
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
	props
)

type effect int

const (
	inherits effect = iota
	shows
	hides
)

type setting struct {
	prop    prop
	effect  effect
	loud    bool
	size    float64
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

type block struct {
	settings []setting
	customs  []custom
}

const (
	loudRank   = int64(1) << 62
	inlineRank = int64(1) << 61
	idRank     = int64(1) << 50
	classRank  = int64(1) << 40
	tagRank    = int64(1) << 30

	pageWidth  = 1280
	pageHeight = 800
	fontPixels = 16
	minFont    = 2
	minOpacity = 0.1
	farIndent  = -100
	farAway    = -1000
)

var (
	concerns = map[string][]prop{
		"display": {propDisplay}, "opacity": {propOpacity}, "height": {propHeight}, "width": {propWidth}, "max-height": {propMaxHeight}, "max-width": {propMaxWidth},
		"text-indent": {propIndent}, "left": {propLeft}, "top": {propTop}, "margin-left": {propMarginLeft}, "margin-top": {propMarginTop}, "margin": {propMarginTop, propMarginLeft},
		"visibility": {propVisibility}, "font-size": {propFont}, "font": {propFont}, "color": {propInk},
		"background-color": {propGround}, "background-image": {propLayer}, "background": {propGround, propLayer},
	}
	units = map[string]float64{
		"": 1, "%": 1, "px": 1, "pt": 4.0 / 3, "pc": 16, "in": 96, "cm": 37.8, "mm": 3.78, "q": 0.945, "em": fontPixels, "rem": fontPixels, "ex": 8, "rex": 8,
		"ch": 8, "rch": 8, "cap": 12, "rcap": 12, "ic": 16, "ric": 16, "lh": 19, "rlh": 19, "vw": pageWidth / 100.0, "vi": pageWidth / 100.0, "vmax": pageWidth / 100.0,
		"vh": pageHeight / 100.0, "vb": pageHeight / 100.0, "vmin": pageHeight / 100.0, "svw": pageWidth / 100.0, "lvw": pageWidth / 100.0, "dvw": pageWidth / 100.0,
		"svh": pageHeight / 100.0, "lvh": pageHeight / 100.0, "dvh": pageHeight / 100.0, "cqw": 6, "cqh": 6, "cqi": 6, "cqb": 6, "cqmin": 6, "cqmax": 6,
	}
	sums       = strings.Fields("calc -webkit-calc min max clamp")
	defaults   = strings.Fields("inherit initial unset")
	displays   = strings.Fields("block inline inline-block table inline-table table-row table-cell table-row-group table-header-group table-footer-group table-column table-column-group table-caption list-item flex inline-flex grid inline-grid flow-root contents -webkit-box -webkit-inline-box -webkit-flex -webkit-inline-flex inherit initial unset")
	extents    = strings.Fields("auto none min-content max-content fit-content inherit initial unset")
	fontSizes  = strings.Fields("xx-small x-small small medium large x-large xx-large xxx-large initial")
	fontNames  = strings.Fields("caption icon menu message-box small-caption status-bar initial")
	colorCalls = strings.Fields("rgb rgba hsl hsla hwb lab lch oklab oklch color color-mix light-dark")
	pictures   = strings.Fields("url image-set -webkit-image-set image cross-fade -webkit-cross-fade element linear-gradient radial-gradient conic-gradient repeating-linear-gradient repeating-radial-gradient repeating-conic-gradient -webkit-linear-gradient -webkit-radial-gradient -webkit-repeating-linear-gradient -webkit-repeating-radial-gradient -webkit-gradient")
	placings   = strings.Fields("none repeat no-repeat repeat-x repeat-y space round scroll fixed local left right top bottom center cover contain auto border-box padding-box content-box text inherit initial unset")
	boxes      = []atom.Atom{atom.Body, atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th}
)

func (b *block) declare(name string, value []token) {
	value = trim(value)
	loud := false
	if n := len(value); n > 1 && value[n-1].says("important") {
		if rest := trim(value[:n-1]); len(rest) > 0 && rest[len(rest)-1].is("!") {
			loud, value = true, trim(rest[:len(rest)-1])
		}
	}
	if slices.ContainsFunc(value, func(t token) bool { return t.kind == tokBad || t.is("!") }) {
		return
	}
	if strings.HasPrefix(name, "--") {
		if len(value) != 1 || !value[0].says("inherit") && !value[0].says("unset") {
			b.customs = append(b.customs, custom{name, loud, slices.Clone(value)})
		}
		return
	}
	name = strings.ToLower(name)
	concerned := concerns[name]
	if len(concerned) == 0 || len(value) == 0 {
		return
	}
	if slices.ContainsFunc(value, func(t token) bool { return t.kind == tokCall && t.text == "var" }) {
		value = slices.Clone(value)
		for _, p := range concerned {
			b.settings = append(b.settings, setting{prop: p, loud: loud, name: name, pending: value})
		}
		return
	}
	for _, s := range settingsOf(name, concerned[0], unspaced(value)) {
		s.loud = loud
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
		if keyword == "none" {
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
		if len(value) == 1 && value[0].kind == tokNumber {
			size, sized = value[0].size, value[0].text == "" || value[0].text == "%"
			if value[0].text == "%" {
				size /= 100
			}
		}
		if sized && size < minOpacity {
			return one(hides)
		}
		if sized || slices.Contains(defaults, keyword) {
			return one(shows)
		}
	case propHeight, propWidth, propMaxHeight, propMaxWidth:
		switch {
		case slices.Contains(extents, keyword):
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
		if sized || slices.Contains(extents, keyword) {
			return one(shows)
		}
	case propFont:
		if name == "font" {
			value = fontSizeIn(value)
		}
		if e, ok := fontEffect(value); ok {
			return one(e)
		}
	case propInk:
		if c, ok := tint(value); ok {
			return []setting{{prop: p, color: c}}
		}
	case propGround:
		if name == "background" && keyword != "currentcolor" {
			if plausible(value) {
				g := groundOf(spell(value))
				return []setting{{prop: propGround, color: g.color}, {prop: propLayer, layer: g.layer, stops: g.stops}}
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
		if plausible(value) {
			g := groundOf(spell(value))
			if g.state == unknown {
				g.layer, g.stops = picture, nil
			}
			return []setting{{prop: p, layer: g.layer, stops: g.stops}}
		}
	}
	return nil
}

func extent(value []token) (float64, bool) {
	switch {
	case len(value) == 1 && value[0].kind == tokNumber:
		t := value[0]
		unit, ok := units[t.text]
		return t.size * unit, ok && (t.text != "" || t.size == 0)
	case len(value) > 2 && value[0].kind == tokCall && slices.Contains(sums, value[0].text) && closing(value, 0) == len(value)-1:
		peak := 0.0
		for _, t := range value {
			if size := t.size * units[t.text]; t.kind == tokNumber && math.Abs(size) > math.Abs(peak) {
				peak = size
			}
		}
		return peak, true
	}
	return 0, false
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

func fontSizeIn(value []token) []token {
	if len(value) == 1 && value[0].kind == tokWord {
		if slices.Contains(fontNames, strings.ToLower(value[0].text)) {
			return []token{{kind: tokWord, text: "medium"}}
		}
		return value
	}
	for i := 0; i < len(value); i++ {
		end := closing(value, i) + 1
		_, sized := extent(value[i:min(end, len(value))])
		if !sized && (value[i].kind != tokWord || !slices.Contains(fontSizes, strings.ToLower(value[i].text)) && !value[i].says("smaller") && !value[i].says("larger")) {
			continue
		}
		rest := value[min(end, len(value)):]
		if len(rest) > 1 && rest[0].is("/") {
			rest = rest[min(closing(rest, 1)+1, len(rest)):]
		}
		if len(rest) > 0 && (rest[0].kind == tokWord || rest[0].kind == tokString) {
			return value[i:end]
		}
		return nil
	}
	return nil
}

func fontEffect(value []token) (effect, bool) {
	if len(value) != 1 || value[0].kind != tokNumber {
		size, sized := extent(value)
		switch {
		case sized && math.Abs(size) < minFont:
			return hides, true
		case sized:
			return shows, true
		case len(value) != 1 || value[0].kind != tokWord:
			return 0, false
		}
		name := strings.ToLower(value[0].text)
		if name == "inherit" || name == "unset" || name == "smaller" || name == "larger" {
			return inherits, true
		}
		return shows, slices.Contains(fontSizes, name)
	}
	size, ok := extent(value)
	switch unit := value[0].text; {
	case !ok || size < 0:
		return 0, false
	case unit == "%" && size*fontPixels/100 < minFont, unit != "%" && size < minFont:
		return hides, true
	case unit == "%" || unit == "em":
		return inherits, true
	}
	return shows, true
}

func tint(value []token) (color, bool) {
	switch {
	case len(value) == 0:
	case len(value) == 1 && value[0].kind == tokHash:
		c := colorOf("#"+value[0].text, false)
		return c, c.state == known
	case len(value) == 1 && value[0].kind == tokWord:
		switch name := strings.ToLower(value[0].text); name {
		case "inherit", "unset", "currentcolor":
			return color{}, true
		case "initial":
			return black, true
		default:
			c := colorOf(name, false)
			return c, c.state == known
		}
	case value[0].kind == tokCall && closing(value, 0) == len(value)-1:
		if value[0].text == "light-dark" {
			return tint(divide(value[1:len(value)-1], ",")[0])
		}
		return colorOf(spell(value), false), slices.Contains(colorCalls, value[0].text)
	}
	return color{}, false
}

func plausible(value []token) bool {
	for i := 0; i < len(value); i++ {
		switch t := value[i]; t.kind {
		case tokNumber, tokURL:
		case tokHash:
			if _, ok := tint(value[i : i+1]); !ok {
				return false
			}
		case tokWord:
			if _, ok := tint(value[i : i+1]); !ok && !slices.Contains(placings, strings.ToLower(t.text)) {
				return false
			}
		case tokCall:
			if !slices.Contains(colorCalls, t.text) && !slices.Contains(pictures, t.text) && !slices.Contains(sums, t.text) {
				return false
			}
			i = closing(value, i)
		default:
			if !t.is(",") && !t.is("/") {
				return false
			}
		}
	}
	return len(value) > 0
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
	switch {
	case t.DataAtom == atom.Button:
		b.settings = append(b.settings, setting{prop: propInk, color: black}, setting{prop: propGround, color: solid(0xefefef)}, setting{prop: propFont, effect: shows})
	case t.DataAtom == atom.Dialog:
		if _, open := lookup(t, "open"); !open {
			b.settings = append(b.settings, setting{prop: propDisplay, effect: hides})
		}
	case t.DataAtom == atom.Font:
		set("color", setting{prop: propInk, color: colorOf(attribute(t, "color"), true)})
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
			set("text", setting{prop: propInk, color: colorOf(attribute(t, "text"), true)})
		}
		set("bgcolor", setting{prop: propGround, color: colorOf(attribute(t, "bgcolor"), true)})
		if strings.TrimSpace(attribute(t, "background")) != "" {
			set("background", setting{prop: propLayer, layer: picture})
		}
	}
	return &b
}

type variable struct {
	rank  int64
	value []token
}

type cascade struct {
	won   [props]*setting
	rank  [props]int64
	vars  map[string]variable
	scope *scope
}

func (c *cascade) take(b *block, rank int64) {
	for i := range b.settings {
		s, at := &b.settings[i], rank
		if s.loud {
			at |= loudRank
		}
		if at >= c.rank[s.prop] {
			c.won[s.prop], c.rank[s.prop] = s, at
		}
	}
	for _, v := range b.customs {
		at := rank
		if v.loud {
			at |= loudRank
		}
		if at >= c.vars[v.name].rank {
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
		if v, ok := s.vars[name]; ok {
			return v.value, s, len(v.value) != 1 || !v.value[0].says("initial")
		}
	}
	return nil, nil, false
}
