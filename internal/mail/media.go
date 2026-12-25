package mail

import (
	"slices"
	"strings"
)

// device is what a page is read on. Its sizes go from the smallest to the
// largest one it has.
type device struct {
	sizes map[string][2]float64
	facts map[string]string
	open  []string
}

var (
	computer = device{
		sizes: map[string][2]float64{"width": {pageWidth, pageWidth}, "device-width": {pageWidth, pageWidth}, "height": {pageHeight, pageHeight}, "device-height": {pageHeight, pageHeight}},
		facts: map[string]string{"orientation": "landscape", "hover": "hover", "any-hover": "hover", "pointer": "fine", "any-pointer": "fine"},
	}
	// computers are all the ones that people read mail on: from the width
	// of a message in the console to a wide screen, as each person set it up.
	computers = device{
		sizes: map[string][2]float64{"width": {760, 2560}, "device-width": {1024, 3840}, "height": {500, 1600}, "device-height": {720, 2160}},
		open:  strings.Fields("orientation hover any-hover pointer any-pointer update prefers-reduced-motion prefers-contrast forced-colors inverted-colors"),
	}
	telephone = device{
		sizes: map[string][2]float64{"width": {390, 390}, "device-width": {390, 390}, "height": {844, 844}, "device-height": {844, 844}},
		facts: map[string]string{"orientation": "portrait", "hover": "none", "any-hover": "none", "pointer": "coarse", "any-pointer": "coarse"},
	}
	common = map[string]string{
		"prefers-color-scheme": "light", "prefers-reduced-motion": "no-preference", "prefers-contrast": "no-preference", "forced-colors": "none",
		"inverted-colors": "none", "scripting": "none", "display-mode": "browser", "update": "fast", "color": "", "grid": "0", "monochrome": "0",
	}
	ratios = []string{"-webkit-device-pixel-ratio", "device-pixel-ratio", "resolution"}
	dots   = map[string]float64{"": 1, "x": 1, "dppx": 1, "dpi": 1.0 / 96, "dpcm": 2.54 / 96}
)

// simple has the words of a condition that every browser reads alike.
var simple = strings.Fields("only screen all and width device-width min-width max-width min-device-width max-device-width prefers-color-scheme light dark")

func media(tokens []token) reach {
	desk := computer.media(tokens)
	return reach{desk: desk, phone: telephone.media(tokens), varies: desk != computers.media(tokens), fancy: slices.ContainsFunc(tokens, func(t token) bool {
		return t.kind != tokBlank && t.kind != tokNumber && !t.is("(") && !t.is(")") && !t.is(":") && !t.is(",") && (t.kind != tokWord || !slices.Contains(simple, strings.ToLower(t.text)))
	})}
}

func (d *device) media(tokens []token) odds {
	if len(trim(tokens)) == 0 {
		return always
	}
	best := never
	for _, one := range divide(tokens, ",") {
		best = max(best, d.query(unspaced(one)))
	}
	return best
}

func (d *device) query(tokens []token) odds {
	against := false
	if len(tokens) > 1 && tokens[1].kind == tokWord {
		if against = tokens[0].says("not"); against || tokens[0].says("only") {
			tokens = tokens[1:]
		}
	}
	if len(tokens) == 0 {
		return never
	}
	out := always
	if tokens[0].kind == tokWord && !tokens[0].says("not") {
		if !tokens[0].says("all") && !tokens[0].says("screen") {
			out = never
		}
		if tokens = tokens[1:]; len(tokens) > 0 {
			for rest := tokens; len(rest) > 0; rest = rest[min(closing(rest, 0)+1, len(rest)):] {
				if rest[0].says("or") {
					return never
				}
			}
			holds, ok := combine(tokens[1:], 0, d.feature)
			if !ok || !tokens[0].says("and") {
				return never
			}
			out = min(out, holds)
		}
	} else {
		return condition(tokens, 0, d.feature)
	}
	if against {
		return always - out
	}
	return out
}

// condition answers whether the parts of a condition in brackets hold
// together, each as feature answers. One that mixes "and" with "or", or has
// "not" beside another part, is wrong as a whole, and holds never. What is
// wrong inside brackets is unknown to a browser, also after "not".
func condition(tokens []token, depth int, feature func([]token) odds) odds {
	out, ok := combine(tokens, depth, feature)
	if !ok {
		return never
	}
	return out
}

func combine(tokens []token, depth int, feature func([]token) odds) (odds, bool) {
	if depth == maxNested {
		return perhaps, true
	}
	if len(tokens) > 0 && tokens[0].says("not") {
		out, rest, ok := bracket(tokens[1:], depth, feature)
		if out == never && slices.ContainsFunc(tokens, func(t token) bool { return t.kind == tokWord && strange(strings.ToLower(t.text)) == never }) {
			out = perhaps
		}
		return always - out, ok && len(rest) == 0
	}
	out, rest, ok := bracket(tokens, depth, feature)
	for by := ""; ok && len(rest) > 0; {
		word := strings.ToLower(rest[0].text)
		if rest[0].kind != tokWord || word != "and" && word != "or" || by != "" && word != by {
			return never, false
		}
		by = word
		var one odds
		if one, rest, ok = bracket(rest[1:], depth, feature); by == "and" {
			out = min(out, one)
		} else {
			out = max(out, one)
		}
	}
	return out, ok
}

// bracket reads one part of a condition, and answers what follows it.
func bracket(tokens []token, depth int, feature func([]token) odds) (out odds, rest []token, ok bool) {
	end := closing(tokens, 0)
	if end >= len(tokens) || end == 0 {
		return never, nil, false
	}
	inner, rest := tokens[1:end], tokens[end+1:]
	if !tokens[0].is("(") || len(inner) == 0 {
		return perhaps, rest, true
	}
	if inner[0].is("(") || inner[0].says("not") || inner[0].kind == tokCall {
		if out, ok = combine(inner, depth+1, feature); !ok {
			out = perhaps
		}
		return out, rest, true
	}
	return feature(inner), rest, true
}

// supports answers whether a browser takes the condition of @supports. It
// is sure of a way to display and of a variable, which every browser that
// reads @supports knows.
func supports(tokens []token) reach {
	holds := condition(unspaced(tokens), 0, func(one []token) odds {
		if len(one) < 3 || one[0].kind != tokWord || !one[1].is(":") {
			return perhaps
		}
		if strings.HasPrefix(one[0].text, "--") || one[0].says("display") && len(one) == 3 && slices.Contains(displays, strings.ToLower(one[2].text)) {
			return always
		}
		return perhaps
	})
	return reach{desk: holds, phone: holds, fancy: true}
}

func (d *device) feature(tokens []token) odds {
	at := slices.IndexFunc(tokens, func(t token) bool { return t.kind == tokWord })
	if at < 0 {
		return never
	}
	name := strings.ToLower(tokens[at].text)
	if at > 0 || len(tokens) > 1 && !tokens[1].is(":") {
		out := always
		if at > 0 {
			out = d.compare(name, turned(tokens[1:at]), tokens[:1])
		}
		if after := tokens[at+1:]; len(after) > 0 {
			out = min(out, d.compare(name, signs(after[:len(after)-1]), after[len(after)-1:]))
		}
		return out
	}
	name = strings.Replace(strings.Replace(name, "-webkit-min-", "min--webkit-", 1), "-webkit-max-", "max--webkit-", 1)
	if len(tokens) > 1 {
		for prefix, by := range map[string]string{"min-": ">=", "max-": "<="} {
			if plain, ok := strings.CutPrefix(name, prefix); ok {
				return d.compare(plain, by, tokens[2:])
			}
		}
		return d.compare(name, "=", tokens[2:])
	}
	if _, ok := d.sizes[name]; ok || slices.Contains(ratios, name) {
		return always
	}
	fact, ok := d.fact(name)
	switch {
	case slices.Contains(d.open, name):
		return perhaps
	case !ok:
		return strange(name)
	case fact == "none" || fact == "no-preference" || fact == "0":
		return never
	}
	return always
}

func (d *device) fact(name string) (string, bool) {
	if fact, ok := d.facts[name]; ok {
		return fact, true
	}
	fact, ok := common[name]
	return fact, ok
}

func strange(name string) odds {
	if strings.HasPrefix(name, "-ms-") || strings.HasPrefix(name, "-moz-") {
		return never
	}
	return perhaps
}

func signs(tokens []token) string {
	var out strings.Builder
	for _, t := range tokens {
		out.WriteString(t.text)
	}
	return out.String()
}

func turned(tokens []token) string {
	return strings.NewReplacer("<", ">", ">", "<").Replace(signs(tokens))
}

func (d *device) compare(name, by string, value []token) odds {
	if len(value) != 1 || slices.Contains(d.open, name) {
		return perhaps
	}
	if fact, ok := d.fact(name); ok && by == "=" {
		if value[0].kind == tokWord && fact == strings.ToLower(value[0].text) || value[0].kind == tokNumber && fact == "0" && value[0].size == 0 {
			return always
		}
		return never
	}
	want, ok := extent(value)
	have, sized := d.sizes[name]
	if slices.Contains(ratios, name) {
		dot, known := dots[value[0].text]
		want, ok = value[0].size*dot, value[0].kind == tokNumber && known
		if sized = true; have[0] == 0 {
			have = [2]float64{1, 1}
		}
		if want > 1 && want <= 3 {
			return perhaps
		}
	}
	if !sized {
		return strange(name)
	}
	if !ok {
		return never
	}
	holds := func(size float64) bool {
		switch by {
		case ">=":
			return size >= want
		case "<=":
			return size <= want
		case ">":
			return size > want
		case "<":
			return size < want
		}
		return by == "=" && size == want
	}
	switch low, high := holds(have[0]), holds(have[1]); {
	case low && high:
		return always
	case low || high || by == "=" && have[0] < want && want < have[1]:
		return perhaps
	}
	return never
}
