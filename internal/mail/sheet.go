package mail

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxSelectors = 5_000
	maxListed    = 20_000
	maxStages    = 16
	maxTests     = 32
	maxSteps     = 5_000_000
)

type odds int

const (
	never odds = iota
	perhaps
	always
)

// reach says where a rule holds. It is fancy when a browser has to know
// more than names, classes, ids and widths to tell, so that the reader and
// a browser may differ, and adrift when the reader does not know the place
// of its layer among the others. It varies when it holds on one computer
// and not on another.
type reach struct {
	desk, phone           odds
	fancy, adrift, varies bool
}

func (r reach) within(o reach) reach {
	return reach{min(r.desk, o.desk), min(r.phone, o.phone), r.fancy || o.fancy, r.adrift || o.adrift, r.varies || o.varies}
}

type node struct {
	name    string
	id      string
	classes []string
	attrs   []html.Attribute
	parent  *node
	before  *node
	last    *node
	nth     int
	kin     int
}

type test struct {
	kind  string
	name  string
	value string
	fold  bool
	among [][]stage
	place place
}

type stage struct {
	link  byte
	tests []test
}

type selector struct {
	weight
	reach
	parts []stage
	block *block
	late  bool
	heavy bool
}

type ruling struct {
	selectors   []selector
	block       *block
	inline      bool
	self        *test
	rank        int64
	shaky, late bool
}

// learn notes once what & stands for in a rule: any of its selectors, with
// the rank of the highest one.
func (r *ruling) learn(s *sheet) {
	if r.self != nil {
		return
	}
	r.self = &test{kind: "is"}
	s.spend(len(r.selectors))
	for i := range r.selectors {
		c := &r.selectors[i]
		r.self.among, r.rank = append(r.self.among, c.parts), max(r.rank, c.rank)
		r.shaky, r.late = r.shaky || c.desk != always, r.late || c.late
	}
}

type sheet struct {
	ids, classes, tags map[string][]*selector
	rest               []*selector
	title              string
	layers             []string
	layer              int
	astray             bool
	size               int
	listed             int
	steps              int
	mixed              bool
	over               bool
	late               bool
	known              bool
	quirky             bool
	frames             bool
	touched            bool
	maybe              map[string]bool
	spelled            map[string]string
	styles             map[string]*block
	anchor             *node
}

func newSheet() *sheet {
	return &sheet{ids: map[string][]*selector{}, classes: map[string][]*selector{}, tags: map[string][]*selector{}, maybe: map[string]bool{}, spelled: map[string]string{}, styles: map[string]*block{}, steps: maxSteps}
}

func (s *sheet) spend(steps int) bool {
	if s.steps -= steps; s.steps < 0 {
		s.over, s.size = true, 0
	}
	return s.steps >= 0
}

// inline reads the style of an element. A browser opens some elements
// again and again, so each one is read once.
func (s *sheet) inline(style string) *block {
	if b, ok := s.styles[style]; ok {
		return b
	}
	r := ruling{block: &block{}, inline: true}
	p := scanner{rest: oneBreak.Replace(style)}
	s.read(&p, reach{desk: always, phone: always}, &r, 1)
	s.over = s.over || p.full
	s.styles[style] = r.block
	return r.block
}

func (s *sheet) learn(source string, where reach) {
	p := scanner{rest: oneBreak.Replace(source)}
	s.read(&p, where, nil, 0)
	s.over = s.over || p.full
}

func (s *sheet) read(p *scanner, where reach, around *ruling, depth int) {
	stops := "{"
	if depth > 0 {
		stops = "{;}"
	}
	for {
		t := p.next()
		if t.kind == tokBlank || depth > 0 && t.is(";") || depth == 0 && (t.is("<!--") || t.is("-->")) {
			continue
		}
		if t.kind == tokEOF || t.is("}") && depth > 0 && !around.isInline() {
			return
		}
		if t.is("}") && around.isInline() {
			s.over = true
			continue
		}
		var end string
		if t.kind == tokAt {
			end = s.at(p, t.text, where, around, depth)
		} else {
			var tokens []token
			tokens, end = p.until(t, stops)
			switch {
			case end == "{" && around.isInline():
				p.skip()
			case end == "{":
				s.keep(around, where)
				r := &ruling{selectors: s.choose(tokens, around), block: &block{}}
				if len(r.selectors) == 0 {
					p.skip()
					s.astray = s.astray || p.layered
				} else {
					s.nest(p, where, r, depth)
				}
			case around != nil:
				around.block.add(tokens, s.quirky)
			}
		}
		if end == "}" && !around.isInline() {
			return
		}
	}
}

func (r *ruling) isInline() bool { return r != nil && r.inline }

func (b *block) add(tokens []token, quirky bool) {
	if tokens[0].kind != tokWord {
		return
	}
	if rest := trim(tokens[1:]); len(rest) > 0 && rest[0].is(":") {
		name, value := tokens[0].text, rest[1:]
		if quirky {
			value = straight(strings.ToLower(name), value)
		}
		b.declare(name, value)
	}
}

// straight answers a value of a page of the nineties as one of today: a
// length without a unit is in pixels, and a color may lack its "#".
func straight(name string, value []token) []token {
	if name == "font" || !slices.Contains(unitless, name) {
		return value
	}
	value = slices.Clone(value)
	depth := []byte{}
	for i, t := range value {
		if depth = nest(depth, t); len(depth) > 0 {
			continue
		}
		text := t.text
		if t.kind == tokNumber && t.whole && !t.signed {
			text = strings.Repeat("0", 6)[min(6, len(spell(value[i:i+1]))):] + spell(value[i:i+1])
		}
		switch {
		case strings.HasSuffix(name, "color"):
			if (t.kind == tokNumber && t.whole || t.kind == tokWord) && (len(text) == 3 || len(text) == 6) && strings.Trim(strings.ToLower(text), "0123456789abcdef") == "" {
				value[i] = token{kind: tokHash, text: text}
			}
		case t.kind == tokNumber && t.text == "":
			value[i].text = "px"
		}
	}
	return value
}

func (s *sheet) nest(p *scanner, where reach, r *ruling, depth int) {
	if depth == maxNested {
		s.over = true
		p.skip()
		return
	}
	s.read(p, where, r, depth+1)
	s.keep(r, where)
}

func (s *sheet) at(p *scanner, name string, where reach, around *ruling, depth int) string {
	stops := "{;"
	if depth > 0 {
		stops = "{;}"
	}
	prelude, end := p.until(token{kind: tokBlank}, stops)
	switch name {
	case "import":
		s.over = s.over || slices.ContainsFunc(prelude, func(t token) bool { return (t.kind == tokURL || t.kind == tokString) && inline(t.text) })
		s.astray = s.astray || slices.ContainsFunc(prelude, func(t token) bool { return t.says("layer") || t.kind == tokCall && t.text == "layer" })
	case "scope", "property", "namespace":
		s.over = true
	}
	if end != "{" {
		if name == "layer" {
			names := divide(prelude, ",")
			if !slices.ContainsFunc(names, func(one []token) bool { _, _, ok := layerOf(one); return !ok }) {
				for _, one := range names {
					s.layered(one, where)
				}
			}
		}
		return end
	}
	if around.isInline() {
		p.skip()
		return ""
	}
	s.keep(around, where)
	switch name {
	case "media":
		where = where.within(media(prelude))
	case "supports":
		where = where.within(supports(prelude))
	case "layer":
		outer := s.layer
		defer func() { s.layer = outer }()
		where.fancy = true
		if at := s.layered(prelude, where); at > 0 {
			s.layer = at
		} else {
			where = where.within(reach{desk: perhaps, phone: perhaps, adrift: true})
		}
	case "container", "scope":
		where = where.within(reach{desk: perhaps, phone: perhaps, fancy: true})
	case "keyframes", "-webkit-keyframes":
		s.move(p, depth)
		return ""
	default:
		p.skip()
		s.astray = s.astray || p.layered
		return ""
	}
	var r *ruling
	if around != nil {
		around.learn(s)
		inner := *around
		inner.block = &block{}
		r = &inner
	}
	s.nest(p, where, r, depth)
	return ""
}

// move reads the steps of an animation, and notes when one of them hides
// what moves.
func (s *sheet) move(p *scanner, depth int) {
	for {
		_, end := p.until(p.next(), "{}")
		if end != "{" {
			return
		}
		r := &ruling{block: &block{}}
		s.read(p, reach{}, r, depth+1)
		s.frames = s.frames || r.block.odd || len(r.block.customs) > 0 || slices.ContainsFunc(r.block.settings, func(w setting) bool {
			return w.effect == hides || w.prop >= propInk || w.pending != nil || w.wary
		})
	}
}

// inline reports whether an address carries what it leads to.
func inline(address string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(address)), "data:")
}

// layerOf reads the name of a layer: the outermost one it names, and
// whether it names one inside that.
func layerOf(name []token) (outer string, inside, ok bool) {
	name = trim(name)
	for i, t := range name {
		if i%2 == 0 && (t.kind != tokWord || slices.Contains(defaults, strings.ToLower(t.text)) || strings.HasPrefix(strings.ToLower(t.text), "revert")) || i%2 == 1 && !t.is(".") {
			return "", false, false
		}
	}
	if len(name)%2 == 0 {
		return "", false, false
	}
	return name[0].text, len(name) > 1, true
}

// layered answers the place of a layer among the others, from 1 for the
// first one the page names, or 0 when the instance does not know it: one
// inside another, one past maxLayers, and each new one after a new one
// under a condition that may not hold.
func (s *sheet) layered(name []token, where reach) int {
	outer, inside, ok := layerOf(name)
	if len(trim(name)) > 0 && !ok || where.desk == never && where.phone == never || s.layer > 0 {
		return 0
	}
	at := slices.Index(s.layers, outer) + 1
	if at == 0 || outer == "" {
		if s.astray = s.astray || where.desk != always || where.phone != always || len(s.layers) == maxLayers; s.astray {
			return 0
		}
		s.layers = append(s.layers, outer)
		at = len(s.layers)
	}
	if inside {
		return 0
	}
	return at
}

// keep takes the declarations a rule has so far. Those after a rule inside
// it come later than the ones of that rule.
func (s *sheet) keep(r *ruling, where reach) {
	if r == nil || r.inline || r.block.idle() || len(r.selectors) == 0 {
		return
	}
	defer func() { r.block = &block{} }()
	if !s.spend(len(r.selectors)) {
		return
	}
	hiding := slices.ContainsFunc(r.block.settings, func(w setting) bool { return w.effect == hides })
	for _, c := range r.selectors {
		c.reach, c.block = c.within(where), r.block
		if c.idle() && c.phone == never {
			continue
		}
		if s.size == maxSelectors {
			s.over = true
			return
		}
		s.size++
		c.rank += int64(s.size)
		if c.layer = openLayer; s.layer > 0 {
			c.layer = s.layer
		}
		c.heavy = c.heavy || s.layer > 0
		s.late = s.late || c.late
		s.mixed = s.mixed || c.desk != c.phone
		if c.desk != always || c.fancy || c.heavy || c.varies {
			for _, v := range r.block.customs {
				s.maybe[v.name] = true
			}
		}
		if hiding {
			s.spell(c.parts)
		}
		s.index(&c)
	}
}

// spell notes how the classes and the ids of a selector that hides are
// written. A page without a doctype takes them in any case.
func (s *sheet) spell(parts []stage) {
	for _, part := range parts {
		for _, t := range part.tests {
			if low := strings.ToLower(t.name); t.kind == "." || t.kind == "#" {
				if had, ok := s.spelled[low]; ok && had != t.name {
					s.spelled[low] = ""
				} else {
					s.spelled[low] = t.name
				}
			}
		}
	}
}

// misspelled reports whether an element has a class or an id of a selector
// that hides, but for the case of its letters.
func (s *sheet) misspelled(n *node) bool {
	differs := func(name string) bool {
		written, ok := s.spelled[strings.ToLower(name)]
		return ok && written != name
	}
	return len(s.spelled) > 0 && (n.id != "" && differs(n.id) || slices.ContainsFunc(n.classes, differs))
}

func (s *sheet) index(c *selector) {
	tests := c.parts[len(c.parts)-1].tests
	for _, by := range []struct {
		kind string
		list map[string][]*selector
	}{{"#", s.ids}, {".", s.classes}, {"tag", s.tags}} {
		if i := slices.IndexFunc(tests, func(t test) bool { return t.kind == by.kind }); i >= 0 {
			by.list[tests[i].name] = append(by.list[tests[i].name], c)
			return
		}
	}
	s.rest = append(s.rest, c)
}

func (s *sheet) hits(n *node, out []*selector) []*selector {
	try := func(list []*selector) {
		for _, c := range list {
			if s.meets(n, c.parts) == matches {
				out = append(out, c)
			}
		}
	}
	if n.id != "" {
		try(s.ids[n.id])
	}
	for _, c := range n.classes {
		try(s.classes[c])
	}
	try(s.tags[n.name])
	try(s.rest)
	return out
}

type verdict int

const (
	matches verdict = iota
	missesHere
	missesBeside
	missesAll
)

func (s *sheet) meets(n *node, parts []stage) verdict {
	last := len(parts) - 1
	if !s.fits(n, parts[last].tests) {
		return missesHere
	}
	if last == 0 {
		return matches
	}
	switch parts[last].link {
	case '>':
		if n.parent == nil {
			return missesAll
		}
		return s.meets(n.parent, parts[:last])
	case '+':
		if n.before == nil {
			return missesBeside
		}
		return s.meets(n.before, parts[:last])
	case '~':
		for b := n.before; b != nil && s.steps >= 0; b = b.before {
			if v := s.meets(b, parts[:last]); v != missesHere {
				return v
			}
		}
		return missesBeside
	}
	for up := n.parent; up != nil && s.steps >= 0; up = up.parent {
		if v := s.meets(up, parts[:last]); v == matches || v == missesAll {
			return v
		}
	}
	return missesAll
}

func (s *sheet) fits(n *node, tests []test) bool {
	for i := range tests {
		if !s.spend(1) || !s.holds(n, &tests[i]) {
			return false
		}
	}
	return true
}

func (s *sheet) holds(n *node, t *test) bool {
	switch t.kind {
	case "any":
		return true
	case "never":
		return false
	case "empty":
		return slices.Contains(voids, atom.Lookup([]byte(n.name)))
	case "link":
		return (n.name == "a" || n.name == "area") && n.has("href")
	case "checked":
		return n.name == "input" && n.has("checked")
	case "tag":
		return n.name == t.name
	case "#":
		return n.id == t.name
	case ".":
		_, ok := slices.BinarySearch(n.classes, t.name)
		return ok
	case "root":
		return n.parent == nil
	case "self":
		return n == s.anchor
	case "place":
		return s.stands(n, t.place)
	case "only":
		return s.count(n, t.place.typed, false) == 1 && s.count(n, t.place.typed, true) == 1
	case "is", "not":
		return slices.ContainsFunc(t.among, func(parts []stage) bool { return s.meets(n, parts) == matches }) == (t.kind == "is")
	case "has":
		return slices.ContainsFunc(t.among, func(parts []stage) bool { return s.holdsBeside(n, parts) })
	}
	s.spend(len(n.attrs) / 8)
	i := slices.IndexFunc(n.attrs, func(a html.Attribute) bool { return a.Key == t.name })
	if i < 0 || t.kind == "[" {
		return i >= 0
	}
	have, want := n.attrs[i].Val, t.value
	s.spend(len(have) / 16)
	if t.fold {
		have, want = strings.ToLower(have), strings.ToLower(want)
	}
	switch t.kind {
	case "=":
		return have == want
	case "|":
		return have == want || strings.HasPrefix(have, want+"-")
	case "~":
		return want != "" && slices.Contains(strings.FieldsFunc(have, blankRune), want)
	case "^":
		return want != "" && strings.HasPrefix(have, want)
	case "$":
		return want != "" && strings.HasSuffix(have, want)
	}
	return want != "" && strings.Contains(have, want)
}

func (n *node) has(key string) bool {
	return slices.ContainsFunc(n.attrs, func(a html.Attribute) bool { return a.Key == key })
}

// stands reports whether an element has a place among its brothers.
func (s *sheet) stands(n *node, at place) bool {
	past := s.count(n, at.typed, at.back) - at.b
	if at.a == 0 {
		return past == 0
	}
	return past%at.a == 0 && past/at.a >= 0
}

// count answers which of its brothers an element is, from 1, or which
// from the last one. With typed, only those with its name count.
func (s *sheet) count(n *node, typed, back bool) int {
	at := func(n *node) *int { return &n.nth }
	if typed {
		at = func(n *node) *int { return &n.kin }
	}
	from := func(n *node) int {
		steps := 1
		for b := n.before; b != nil && s.spend(1); b = b.before {
			if typed && b.name != n.name {
				continue
			}
			if known := *at(b); known > 0 {
				steps += known
				break
			}
			steps++
		}
		*at(n) = steps
		return steps
	}
	if *at(n) == 0 {
		from(n)
	}
	if !back || n.parent == nil {
		return *at(n)
	}
	last := n.parent.last
	for typed && last != nil && last.name != n.name && s.spend(1) {
		last = last.before
	}
	if last == nil {
		return 1
	}
	if *at(last) == 0 {
		from(last)
	}
	return *at(last) - *at(n) + 1
}

// holdsBeside reports whether an element has what a selector of :has()
// asks for, below it or among the brothers after it.
func (s *sheet) holdsBeside(n *node, parts []stage) bool {
	outer := s.anchor
	s.anchor = n
	defer func() { s.anchor = outer }()
	near, link := len(parts) == 2, parts[1].link
	if link == ' ' || link == '>' {
		return s.holdsUnder(n, parts, near && link == '>')
	}
	if n.parent == nil {
		return false
	}
	for b := n.parent.last; b != nil && b != n && s.steps >= 0; b = b.before {
		if s.meets(b, parts) == matches || !near && s.holdsUnder(b, parts, false) {
			return true
		}
	}
	return false
}

func (s *sheet) holdsUnder(n *node, parts []stage, near bool) bool {
	for k := n.last; k != nil && s.steps >= 0; k = k.before {
		if s.meets(k, parts) == matches || !near && s.holdsUnder(k, parts, false) {
			return true
		}
	}
	return false
}

func blankRune(c rune) bool { return strings.ContainsRune(" \t\n\r\f", c) }

func (s *sheet) settle(w *setting, in *scope) *setting {
	if w == nil || w.pending == nil {
		return w
	}
	if value, ok := s.fill(w.pending, in, 0); ok {
		var b block
		b.declare(w.name, value)
		s.touched = s.touched || b.odd || s.quirky && slices.ContainsFunc(value, func(t token) bool { return t.kind == tokNumber && t.text == "" && t.size != 0 })
		for i := range b.settings {
			if b.settings[i].prop == w.prop {
				return &b.settings[i]
			}
		}
	}
	return &setting{prop: w.prop, color: clearIf(w.prop == propGround), size: 1e9}
}

func clearIf(ground bool) color {
	if ground {
		return color{state: known}
	}
	return color{}
}

func (s *sheet) fill(value []token, in *scope, depth int) ([]token, bool) {
	if depth == maxVars {
		s.over = true
		return nil, false
	}
	var out []token
	for i := 0; i < len(value); i++ {
		if !s.spend(1) {
			return nil, false
		}
		if value[i].kind != tokCall || value[i].text != "var" {
			out = append(out, value[i])
			continue
		}
		end := closing(value, i)
		args := divide(value[i+1:min(end, len(value))], ",")
		i = end
		name := trim(args[0])
		if len(name) != 1 || name[0].kind != tokWord || !strings.HasPrefix(name[0].text, "--") {
			return nil, false
		}
		var part []token
		s.touched = s.touched || s.maybe[name[0].text]
		found, at, ok := in.find(name[0].text)
		if ok {
			part, ok = s.fill(found, at, depth+1)
		}
		if !ok && len(args) > 1 {
			part, ok = s.fill(slices.Concat(args[1:]...), in, depth+1)
		}
		if !ok {
			return nil, false
		}
		if len(out)+len(part) > maxFilled {
			s.over = true
			return nil, false
		}
		out = append(out, part...)
	}
	return out, true
}

func (s *sheet) gather(source string, sure bool, base, body *html.Token) {
	z := html.NewTokenizer(strings.NewReader(source))
	templates, drawings := 0, 0
	var within atom.Atom
	var attrs []html.Attribute
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return
		}
		if kind == html.TextToken {
			switch {
			case templates > 0:
			case within == atom.Style:
				s.take(html.Token{Attr: attrs}, string(z.Text()), sure)
			case within == atom.Noscript && sure:
				s.gather(string(z.Text()), false, &html.Token{}, &html.Token{})
			}
		}
		within = 0
		if kind == html.TextToken || kind == html.CommentToken || kind == html.DoctypeToken {
			continue
		}
		raw, more := z.TagName()
		name := atom.Lookup(raw)
		switch {
		case name == atom.Template && kind == html.EndTagToken:
			templates = max(templates-1, 0)
		case name == atom.Template:
			templates++
		case name == atom.Svg || name == atom.Math:
			switch kind {
			case html.StartTagToken:
				drawings++
			case html.EndTagToken:
				drawings = max(drawings-1, 0)
			}
		case kind == html.EndTagToken || templates > 0 || name != atom.Html && name != atom.Body && name != atom.Style && name != atom.Noscript && name != atom.Link:
		default:
			within, attrs = name, nil
			for more {
				var key, value []byte
				key, value, more = z.TagAttr()
				attrs = append(attrs, html.Attribute{Key: string(key), Val: string(value)})
			}
			switch name {
			case atom.Html:
				base.Attr = append(base.Attr, attrs...)
			case atom.Body:
				body.Attr = append(body.Attr, attrs...)
			case atom.Style:
				s.over = s.over || drawings > 0
			case atom.Link:
				s.over = s.over || inline(attribute(html.Token{Attr: attrs}, "href"))
			}
		}
	}
}

func (s *sheet) take(t html.Token, source string, sure bool) {
	if kind := attribute(t, "type"); kind != "" && !strings.EqualFold(kind, "text/css") {
		return
	}
	if title := attribute(t, "title"); title != "" && s.title != "" && title != s.title {
		return
	} else if title != "" {
		s.title = title
	}
	where := reach{desk: always, phone: always}
	if !sure {
		where = reach{desk: perhaps, phone: perhaps}
	}
	if on := attribute(t, "media"); on != "" {
		p := scanner{rest: on}
		tokens, _ := p.until(p.next(), "")
		where = where.within(media(tokens))
	}
	s.learn(source, where)
}
