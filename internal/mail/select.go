package mail

import (
	"slices"
	"strconv"
	"strings"
)

const (
	maxAmong = 4
	maxAlike = 255
)

var (
	resting    = strings.Fields("hover active focus focus-visible focus-within visited target")
	unfollowed = strings.Fields("enabled disabled default indeterminate required optional valid invalid in-range out-of-range read-only read-write placeholder-shown defined empty only-child only-of-type")
	generated  = strings.Fields("before after marker placeholder selection backdrop cue file-selector-button")
	folding    = strings.Fields("accept accept-charset align alink axis bgcolor charset checked clear codetype color compact declare defer dir direction disabled enctype face frame hreflang http-equiv lang language link media method multiple nohref noresize noshade nowrap readonly rel rev rules scope scrolling selected shape target text type valign valuetype vlink")
)

// picker reads one selector. It is vague when the reader cannot tell
// whether an element fits, and shaky when it cannot tell either whether a
// browser takes the rule at all. It is fancy when it asks for more than
// names, classes and ids, and heavy when its rank comes from a list in it.
type picker struct {
	sheet  *sheet
	tokens []token
	depth  int
	vague  bool
	shaky  bool
	fancy  bool
	heavy  bool
	void   bool
	moot   bool
	late   bool
	having bool
	self   *test
	own    int64
}

// place is where among its brothers an element stands: a times n and b,
// for some n from 0, counted from the last one when back is set, and among
// those with its name when typed is.
type place struct {
	a, b        int
	typed, back bool
}

var places = map[string]place{
	"first-child": {b: 1}, "last-child": {b: 1, back: true}, "first-of-type": {b: 1, typed: true}, "last-of-type": {b: 1, typed: true, back: true},
}

// formulaOf answers the a and the b of the argument of :nth-child(), as
// CSS writes an+b: no blank after a sign that starts it, none inside the
// name, and only whole numbers.
func formulaOf(tokens []token) (a, b int, ok bool) {
	if tokens = trim(tokens); len(tokens) == 0 {
		return 0, 0, false
	}
	if len(tokens) > 1 && tokens[0].is("+") && tokens[1].kind == tokWord && strings.HasPrefix(strings.ToLower(tokens[1].text), "n") {
		tokens = tokens[1:]
	} else if len(tokens) == 1 && tokens[0].says("odd") {
		return 2, 1, true
	} else if len(tokens) == 1 && tokens[0].says("even") {
		return 2, 0, true
	}
	first, after := tokens[0], trim(tokens[1:])
	name := strings.ToLower(first.text)
	switch {
	case first.kind == tokNumber && first.whole && name == "":
		return 0, int(first.size), len(after) == 0
	case first.kind == tokNumber && first.whole:
		a = int(first.size)
	case first.kind == tokWord && strings.HasPrefix(name, "-"):
		a, name = -1, name[1:]
	case first.kind == tokWord:
		a = 1
	default:
		return 0, 0, false
	}
	name, ok = strings.CutPrefix(name, "n")
	plain := func(list []token, signed bool) bool {
		return len(list) == 1 && list[0].kind == tokNumber && list[0].whole && list[0].text == "" && list[0].signed == signed
	}
	switch {
	case !ok:
	case name == "" && len(after) == 0:
		return a, 0, true
	case name == "" && plain(after, true):
		return a, int(after[0].size), true
	case name == "" && (after[0].is("+") || after[0].is("-")) && plain(trim(after[1:]), false):
		b = int(trim(after[1:])[0].size)
		if after[0].is("-") {
			b = -b
		}
		return a, b, true
	case name == "-" && plain(after, false):
		return a, -int(after[0].size), true
	case len(name) > 1 && name[0] == '-' && strings.Trim(name[1:], "0123456789") == "" && len(after) == 0:
		n, err := strconv.Atoi(name[1:])
		return a, -n, err == nil
	}
	return 0, 0, false
}

// choose reads the selectors of a rule, which may stand in another one.
func (s *sheet) choose(tokens []token, around *ruling) []selector {
	var out []selector
	start := picker{sheet: s}
	if around != nil {
		around.learn(s)
		start.self, start.own, start.late = around.self, around.rank, around.late
		start.shaky, start.fancy, start.heavy = around.shaky, true, true
	}
	shaky, fancy := start.shaky, start.fancy
	for _, one := range divide(tokens, ",") {
		if s.size+len(out) >= maxSelectors {
			s.over = true
			break
		}
		p := start
		p.tokens = trim(one)
		parts, rank := p.parse()
		if p.void {
			return nil
		}
		if shaky, fancy = shaky || p.shaky, fancy || p.fancy || p.moot; p.moot {
			continue
		}
		c := selector{parts: parts, weight: weight{rank: rank}, reach: reach{desk: always, phone: always}, late: p.late, heavy: p.heavy}
		if p.vague {
			c.desk, c.phone = perhaps, perhaps
		}
		out = append(out, c)
	}
	for i := range out {
		if out[i].fancy = fancy; shaky {
			out[i].desk, out[i].phone = perhaps, perhaps
		}
	}
	return out
}

// add answers the rank of two parts together. It gives up on one with
// more ids, classes or tags than a rank has room for.
func (p *picker) add(a, b int64) int64 {
	sum := a + b
	for _, unit := range []int64{idRank, classRank, tagRank} {
		if sum/unit%1024 > maxAlike {
			p.vague, p.sheet.over = true, true
			return a
		}
	}
	return sum
}

func (p *picker) peek() token {
	if len(p.tokens) == 0 {
		return token{}
	}
	return p.tokens[0]
}

func (p *picker) take() token {
	t := p.peek()
	p.tokens = p.tokens[min(1, len(p.tokens)):]
	return t
}

func (p *picker) parse() ([]stage, int64) {
	var parts []stage
	var rank int64
	link := byte(' ')
	if t := p.peek(); p.self != nil && p.depth == 0 {
		related := t.is(">") || t.is("+") || t.is("~")
		if related {
			link = p.link()
		}
		if related || !slices.ContainsFunc(p.tokens, func(t token) bool { return t.is("&") }) {
			parts, rank = []stage{{' ', []test{*p.self}}}, p.own
		}
	}
	for {
		tests, r := p.compound()
		if p.void = p.void || len(tests) == 0; p.void {
			return nil, 0
		}
		parts, rank = append(parts, stage{link, tests}), p.add(rank, r)
		if link = p.link(); link == 0 {
			break
		}
		p.void = p.void || p.moot
	}
	if extra := len(parts) - maxStages; extra > 0 {
		parts, p.vague, p.sheet.over = parts[extra:], true, true
	}
	for _, one := range parts[:len(parts)-1] {
		for i := range one.tests {
			if one.tests[i].kind == "empty" {
				one.tests[i].kind, p.vague = "any", true
			}
		}
	}
	return parts, rank
}

func (p *picker) link() byte {
	apart := p.peek().kind == tokBlank
	p.tokens = trim(p.tokens)
	t := p.peek()
	switch {
	case t.kind == tokEOF:
		return 0
	case t.is(">") || t.is("+") || t.is("~"):
		p.take()
		p.tokens = trim(p.tokens)
		p.fancy = p.fancy || !t.is(">")
		return t.text[0]
	case !apart:
		p.void = true
	}
	return ' '
}

func (p *picker) compound() ([]test, int64) {
	var out []test
	var rank int64
	typed := true
	for {
		t := p.peek()
		p.void = p.void || p.moot && t.kind != tokEOF && t.kind != tokBlank && !t.is(":")
		switch {
		case typed && (t.kind == tokWord || t.is("*")):
			p.take()
			if p.peek().is("|") {
				p.take()
				p.shaky = p.shaky || t.kind == tokWord
				continue
			}
			if t.kind == tokWord {
				out, rank = append(out, test{kind: "tag", name: strings.ToLower(t.text)}), p.add(rank, tagRank)
			} else {
				out = append(out, test{kind: "any"})
			}
		case typed && t.is("|"):
			p.take()
			p.shaky = true
			continue
		case t.is("&"):
			p.take()
			p.fancy, p.heavy = true, true
			if p.self == nil {
				p.shaky = true
				out = append(out, test{kind: "any"})
			} else {
				out, rank = append(out, *p.self), p.add(rank, p.own)
			}
		case t.kind == tokHash:
			p.take()
			p.void = p.void || !t.named
			out, rank = append(out, test{kind: "#", name: t.text}), p.add(rank, idRank)
		case t.is("."):
			p.take()
			name := p.take()
			p.void = p.void || name.kind != tokWord
			out, rank = append(out, test{kind: ".", name: name.text}), p.add(rank, classRank)
		case t.is("["):
			out, rank = append(out, p.attribute()), p.add(rank, classRank)
		case t.is(":"):
			p.take()
			p.shaky = p.shaky || p.moot
			one, r := p.pseudo()
			p.fancy = p.fancy || one.kind != "root" && one.kind != "link" && one.kind != "never"
			out, rank = append(out, one), p.add(rank, r)
		default:
			if len(out) > maxTests {
				out, p.vague, p.sheet.over = out[:maxTests], true, true
			}
			return out, rank
		}
		typed = false
	}
}

func (p *picker) attribute() test {
	end := closing(p.tokens, 0)
	inner := trim(p.tokens[1:min(end, len(p.tokens))])
	p.tokens = p.tokens[min(end+1, len(p.tokens)):]
	if i := slices.IndexFunc(inner, func(t token) bool { return t.is("|") }); i >= 0 && i <= 1 && i+1 < len(inner) && inner[i+1].kind == tokWord {
		p.shaky = true
		inner = inner[i+1:]
	}
	if len(inner) == 0 || inner[0].kind != tokWord {
		p.void = true
		return test{}
	}
	t := test{kind: "[", name: strings.ToLower(inner[0].text)}
	t.fold = slices.Contains(folding, t.name)
	if inner = trim(inner[1:]); len(inner) == 0 {
		return t
	}
	p.fancy = p.fancy || t.fold || !inner[0].is("=") || len(trim(inner[1:])) != 1
	if t.kind = inner[0].text; t.kind != "=" {
		inner = inner[1:]
	}
	if len(inner) == 0 || !inner[0].is("=") || !slices.Contains([]string{"=", "~", "|", "^", "$", "*"}, t.kind) {
		p.void = true
		return t
	}
	if inner = trim(inner[1:]); len(inner) == 0 || inner[0].kind != tokWord && inner[0].kind != tokString {
		p.void = true
		return t
	}
	t.value = inner[0].text
	if inner = trim(inner[1:]); len(inner) > 0 {
		p.void = p.void || len(inner) > 1 || !inner[0].says("i") && !inner[0].says("s")
		t.fold = inner[0].says("i")
	}
	return t
}

func (p *picker) pseudo() (test, int64) {
	element := p.peek().is(":")
	if element {
		p.take()
	}
	t := p.peek()
	name := strings.ToLower(t.text)
	var inner []token
	switch t.kind {
	case tokWord:
		p.take()
	case tokCall:
		end := closing(p.tokens, 0)
		inner = p.tokens[1:min(end, len(p.tokens))]
		p.tokens = p.tokens[min(end+1, len(p.tokens)):]
	default:
		p.void = true
		return test{}, 0
	}
	whole := test{kind: "any"}
	switch {
	case element || t.kind == tokWord && (name == "before" || name == "after"):
		if slices.Contains(generated, name) || strings.HasPrefix(name, "-webkit-") {
			p.moot = true
			p.shaky = p.shaky || t.kind == tokCall && name != "cue"
		} else {
			p.vague = true
			p.shaky = p.shaky || name != "first-line" && name != "first-letter"
		}
		return whole, tagRank
	case t.kind == tokCall && (name == "is" || name == "where" || name == "not"):
		p.heavy = true
		among, rank, ok := p.among(inner)
		if name == "where" {
			rank = 0
		}
		if !ok {
			p.vague = true
			return whole, rank
		}
		if name == "where" {
			name = "is"
		}
		return test{kind: name, among: among}, rank
	case t.kind == tokCall && name == "has":
		p.heavy = true
		among, rank, ok := p.relatives(inner)
		if p.late = true; ok && p.sheet.known {
			return test{kind: "has", among: among}, rank
		}
		p.vague = true
		return whole, rank
	case t.kind == tokCall && strings.HasPrefix(name, "nth-"):
		at, known := places[strings.NewReplacer("nth-last-", "last-", "nth-", "first-").Replace(name)]
		var ok bool
		if at.a, at.b, ok = formulaOf(inner); known && ok && p.follows(at.back) {
			return test{kind: "place", place: at}, classRank
		}
		p.shaky = p.shaky || !known || !ok
	case t.kind == tokCall:
		p.shaky = p.shaky || name != "lang" && name != "dir"
	case name == "only-child" || name == "only-of-type":
		if p.follows(true) {
			return test{kind: "only", place: place{typed: name == "only-of-type"}}, classRank
		}
	case places[name].b == 1:
		if at := places[name]; p.follows(at.back) {
			return test{kind: "place", place: at}, classRank
		}
	case name == "root":
		return test{kind: "root"}, classRank
	case name == "link" || name == "any-link":
		return test{kind: "link"}, classRank
	case name == "checked":
		return test{kind: "checked"}, classRank
	case name == "empty" && p.depth == 0:
		return test{kind: "empty"}, classRank
	case slices.Contains(resting, name):
		return test{kind: "never"}, classRank
	default:
		p.shaky = p.shaky || !slices.Contains(unfollowed, name)
	}
	p.vague = true
	return whole, classRank
}

// follows reports whether the reader can tell where among its brothers an
// element stands. What stands after it is known on the second reading only.
func (p *picker) follows(back bool) bool {
	p.late = p.late || back
	return !back || p.sheet.known
}

// relatives reads the list of :has(). Each selector of it starts at the
// element that has it.
func (p *picker) relatives(tokens []token) ([][]stage, int64, bool) {
	if p.having {
		p.shaky = true
		return nil, 0, false
	}
	if p.sheet.listed > maxListed {
		return nil, 0, false
	}
	links := []byte{}
	var rest []token
	for i, one := range divide(tokens, ",") {
		if one = trim(one); i > 0 {
			rest = append(rest, token{kind: tokSign, text: ","})
		}
		link := byte(' ')
		if len(one) > 0 && (one[0].is(">") || one[0].is("+") || one[0].is("~")) {
			link, one = one[0].text[0], one[1:]
		}
		links, rest = append(links, link), append(rest, one...)
	}
	p.having = true
	among, rank, ok := p.among(rest)
	if p.having = false; !ok || len(among) != len(links) {
		return nil, rank, false
	}
	for i, parts := range among {
		parts[0].link = links[i]
		among[i] = append([]stage{{' ', []test{{kind: "self"}}}}, parts...)
	}
	return among, rank, true
}

func (p *picker) among(tokens []token) ([][]stage, int64, bool) {
	list := divide(tokens, ",")
	if p.sheet.listed += len(list); p.depth == maxAmong || p.sheet.listed > maxListed {
		p.sheet.over = true
		return nil, 0, false
	}
	var out [][]stage
	var top int64
	good := true
	for _, one := range list {
		inner := picker{sheet: p.sheet, tokens: trim(one), depth: p.depth + 1, having: p.having, self: p.self, own: p.own}
		parts, rank := inner.parse()
		p.late = p.late || inner.late
		p.shaky = p.shaky || inner.shaky || inner.void
		good = good && !inner.vague && !inner.shaky && !inner.void && !inner.moot
		out, top = append(out, parts), max(top, rank)
	}
	return out, top, good
}
