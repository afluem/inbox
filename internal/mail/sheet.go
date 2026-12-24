package mail

import (
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxSelectors = 5_000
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

type reach struct{ desk, phone odds }

func (r reach) within(o reach) reach { return reach{min(r.desk, o.desk), min(r.phone, o.phone)} }

type node struct {
	name    string
	id      string
	classes []string
	attrs   []html.Attribute
	parent  *node
	before  *node
	last    *node
}

type test struct {
	kind  string
	name  string
	value string
	fold  bool
	among [][]test
}

type stage struct {
	link  byte
	tests []test
}

type selector struct {
	parts []stage
	rank  int64
	reach reach
	block *block
}

type ruling struct {
	selectors []selector
	block     *block
	inline    bool
}

type sheet struct {
	ids, classes, tags map[string][]*selector
	rest               []*selector
	title              string
	size               int
	steps              int
	mixed              bool
	over               bool
}

func newSheet() *sheet {
	return &sheet{ids: map[string][]*selector{}, classes: map[string][]*selector{}, tags: map[string][]*selector{}, steps: maxSteps}
}

func (s *sheet) spend(steps int) bool {
	if s.steps -= steps; s.steps < 0 {
		s.over, s.size = true, 0
	}
	return s.steps >= 0
}

func (s *sheet) inline(style string) *block {
	r := ruling{block: &block{}, inline: true}
	p := scanner{rest: style}
	s.read(&p, reach{always, always}, &r, 1)
	s.over = s.over || p.full
	return r.block
}

func (s *sheet) learn(source string, where reach) {
	p := scanner{rest: source}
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
			case end == "{":
				r := &ruling{selectors: s.choose(tokens, around != nil), block: &block{}}
				if len(r.selectors) == 0 {
					p.skip()
				} else {
					s.nest(p, where, r, depth)
				}
			case around != nil:
				around.block.add(tokens)
			}
		}
		if end == "}" && !around.isInline() {
			return
		}
	}
}

func (r *ruling) isInline() bool { return r != nil && r.inline }

func (b *block) add(tokens []token) {
	if tokens[0].kind != tokWord {
		return
	}
	if rest := trim(tokens[1:]); len(rest) > 0 && rest[0].is(":") {
		b.declare(tokens[0].text, rest[1:])
	}
}

func (s *sheet) nest(p *scanner, where reach, r *ruling, depth int) {
	if depth == maxNested {
		s.over = true
		p.skip()
		return
	}
	s.read(p, where, r, depth+1)
	if r != nil {
		s.keep(r, where)
	}
}

func (s *sheet) at(p *scanner, name string, where reach, around *ruling, depth int) string {
	stops := "{;"
	if depth > 0 {
		stops = "{;}"
	}
	prelude, end := p.until(token{kind: tokBlank}, stops)
	if name == "import" {
		s.over = s.over || slices.ContainsFunc(prelude, func(t token) bool {
			return (t.kind == tokURL || t.kind == tokString) && strings.HasPrefix(strings.ToLower(strings.TrimSpace(t.text)), "data:")
		})
	}
	if end != "{" {
		return end
	}
	switch name {
	case "media":
		where = where.within(media(prelude))
	case "supports", "layer", "container", "scope":
		where = where.within(reach{perhaps, perhaps})
	default:
		p.skip()
		return ""
	}
	var r *ruling
	if around != nil {
		r = &ruling{block: &block{}}
		for _, c := range around.selectors {
			c.reach = reach{perhaps, perhaps}
			r.selectors = append(r.selectors, c)
		}
	}
	s.nest(p, where, r, depth)
	return ""
}

func (s *sheet) keep(r *ruling, where reach) {
	if len(r.block.settings)+len(r.block.customs) == 0 {
		return
	}
	for _, c := range r.selectors {
		c.reach, c.block = c.reach.within(where), r.block
		if c.reach.desk == never && c.reach.phone == never {
			continue
		}
		if s.size == maxSelectors {
			s.over = true
			return
		}
		s.size++
		c.rank += int64(s.size)
		s.mixed = s.mixed || c.reach.desk != c.reach.phone
		s.index(&c)
	}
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
	case "never", "empty":
		return false
	case "tag":
		return n.name == t.name
	case "#":
		return n.id == t.name
	case ".":
		_, ok := slices.BinarySearch(n.classes, t.name)
		return ok
	case "root":
		return n.parent == nil
	case "first":
		return n.before == nil
	case "is", "not":
		return slices.ContainsFunc(t.among, func(tests []test) bool { return s.fits(n, tests) }) == (t.kind == "is")
	}
	i := slices.IndexFunc(n.attrs, func(a html.Attribute) bool { return a.Key == t.name })
	if i < 0 || t.kind == "[" {
		return i >= 0
	}
	have, want := n.attrs[i].Val, t.value
	s.spend((len(n.attrs) + len(have)) / 16)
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

func blankRune(c rune) bool { return strings.ContainsRune(" \t\n\r\f", c) }

func (s *sheet) settle(w *setting, in *scope) *setting {
	if w == nil || w.pending == nil {
		return w
	}
	if value, ok := s.fill(w.pending, in, 0); ok {
		var b block
		b.declare(w.name, value)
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
	templates := 0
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
		case kind == html.EndTagToken || templates > 0 || name != atom.Html && name != atom.Body && name != atom.Style && name != atom.Noscript:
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
	where := reach{always, always}
	if !sure {
		where = reach{perhaps, perhaps}
	}
	if on := attribute(t, "media"); on != "" {
		p := scanner{rest: on}
		tokens, _ := p.until(p.next(), "")
		where = where.within(media(tokens))
	}
	s.learn(source, where)
}
