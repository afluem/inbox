package mail

import (
	"slices"
	"strings"
)

const maxAmong = 4

var (
	resting    = strings.Fields("hover active focus focus-visible focus-within visited target")
	unfollowed = strings.Fields("first-of-type last-child last-of-type nth-child nth-last-child nth-of-type nth-last-of-type only-child only-of-type enabled disabled default indeterminate required optional valid invalid in-range out-of-range read-only read-write placeholder-shown lang dir defined")
	generated  = strings.Fields("before after marker placeholder selection backdrop cue file-selector-button")
	folding    = strings.Fields("accept accept-charset align alink axis bgcolor charset checked clear codetype color compact declare defer dir direction disabled enctype face frame hreflang http-equiv lang language link media method multiple nohref noresize noshade nowrap readonly rel rev rules scope scrolling selected shape target text type valign valuetype vlink")
)

type picker struct {
	sheet  *sheet
	tokens []token
	depth  int
	vague  bool
	shaky  bool
	void   bool
	moot   bool
}

func (s *sheet) choose(tokens []token, nested bool) []selector {
	var out []selector
	shaky := nested
	for _, one := range divide(tokens, ",") {
		if s.size+len(out) >= maxSelectors {
			s.over = true
			break
		}
		p := picker{sheet: s, tokens: trim(one)}
		parts, rank := p.parse(nested)
		if p.void {
			return nil
		}
		if shaky = shaky || p.shaky; p.moot {
			continue
		}
		c := selector{parts: parts, rank: rank, reach: reach{always, always}}
		if p.vague {
			c.reach = reach{perhaps, perhaps}
		}
		out = append(out, c)
	}
	if shaky {
		for i := range out {
			out[i].reach = reach{perhaps, perhaps}
		}
	}
	return out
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

func (p *picker) parse(nested bool) ([]stage, int64) {
	var parts []stage
	var rank int64
	link := byte(' ')
	if t := p.peek(); nested && (t.is(">") || t.is("+") || t.is("~")) {
		p.take()
		p.tokens = trim(p.tokens)
	}
	if nested {
		rank = (idRank << 10) - idRank
	}
	for {
		tests, r := p.compound()
		if p.void = p.void || len(tests) == 0; p.void {
			return nil, 0
		}
		parts, rank = append(parts, stage{link, tests}), rank+r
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
				out, rank = append(out, test{kind: "tag", name: strings.ToLower(t.text)}), rank+tagRank
			} else {
				out = append(out, test{kind: "any"})
			}
		case typed && t.is("|"):
			p.take()
			p.shaky = true
			continue
		case t.is("&"):
			p.take()
			p.shaky = true
			out = append(out, test{kind: "any"})
		case t.kind == tokHash:
			p.take()
			p.void = p.void || !t.named
			out, rank = append(out, test{kind: "#", name: t.text}), rank+idRank
		case t.is("."):
			p.take()
			name := p.take()
			p.void = p.void || name.kind != tokWord
			out, rank = append(out, test{kind: ".", name: name.text}), rank+classRank
		case t.is("["):
			out, rank = append(out, p.attribute()), rank+classRank
		case t.is(":"):
			p.take()
			one, r := p.pseudo()
			out, rank = append(out, one), rank+r
		default:
			if len(out) > maxTests {
				out, p.vague, p.sheet.over = out[:maxTests], true, true
			}
			return out, min(rank, 32*idRank)
		}
		typed = false
	}
}

func (p *picker) attribute() test {
	end := closing(p.tokens, 0)
	inner := unspaced(p.tokens[1:min(end, len(p.tokens))])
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
	inner = inner[1:]
	if len(inner) == 0 {
		return t
	}
	if t.kind = inner[0].text; t.kind != "=" && len(inner) > 1 {
		inner = inner[1:]
	}
	if len(inner) < 2 || !inner[0].is("=") || !slices.Contains([]string{"=", "~", "|", "^", "$", "*"}, t.kind) || inner[1].kind != tokWord && inner[1].kind != tokString {
		p.void = true
		return t
	}
	t.value = inner[1].text
	if inner = inner[2:]; len(inner) > 0 {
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
		} else {
			p.vague = true
			p.shaky = p.shaky || name != "first-line" && name != "first-letter"
		}
		return whole, tagRank
	case t.kind == tokCall && (name == "is" || name == "where" || name == "not"):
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
	case t.kind == tokCall:
	case name == "root":
		return test{kind: "root"}, classRank
	case name == "first-child":
		return test{kind: "first"}, classRank
	case name == "link" || name == "any-link":
		return test{kind: "[", name: "href"}, classRank
	case name == "checked":
		return test{kind: "[", name: "checked"}, classRank
	case name == "empty" && p.depth == 0:
		return test{kind: "empty"}, classRank
	case slices.Contains(resting, name):
		return test{kind: "never"}, classRank
	}
	p.vague = true
	p.shaky = p.shaky || !slices.Contains(unfollowed, name) && name != "empty"
	return whole, classRank
}

func (p *picker) among(tokens []token) ([][]test, int64, bool) {
	if p.depth == maxAmong {
		p.sheet.over = true
		return nil, 0, false
	}
	var out [][]test
	var top int64
	good := true
	for _, one := range divide(tokens, ",") {
		inner := picker{sheet: p.sheet, tokens: trim(one), depth: p.depth + 1}
		tests, rank := inner.compound()
		p.shaky = p.shaky || inner.shaky || inner.void || len(tests) == 0
		good = good && !inner.vague && !inner.shaky && !inner.void && !inner.moot && len(tests) > 0 && len(inner.tokens) == 0
		out, top = append(out, tests), max(top, rank)
	}
	return out, top, good
}
