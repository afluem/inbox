package mail

import (
	"slices"
	"strings"
)

type device struct {
	sizes map[string]float64
	facts map[string]string
}

var (
	computer = device{
		map[string]float64{"width": pageWidth, "device-width": pageWidth, "height": pageHeight, "device-height": pageHeight},
		map[string]string{"orientation": "landscape", "hover": "hover", "any-hover": "hover", "pointer": "fine", "any-pointer": "fine"},
	}
	telephone = device{
		map[string]float64{"width": 390, "device-width": 390, "height": 844, "device-height": 844},
		map[string]string{"orientation": "portrait", "hover": "none", "any-hover": "none", "pointer": "coarse", "any-pointer": "coarse"},
	}
	common = map[string]string{
		"prefers-color-scheme": "light", "prefers-reduced-motion": "no-preference", "prefers-contrast": "no-preference", "forced-colors": "none",
		"inverted-colors": "none", "scripting": "none", "display-mode": "browser", "update": "fast", "color": "", "grid": "0", "monochrome": "0",
	}
	ratios = []string{"-webkit-device-pixel-ratio", "device-pixel-ratio", "resolution"}
	dots   = map[string]float64{"": 1, "x": 1, "dppx": 1, "dpi": 1.0 / 96, "dpcm": 2.54 / 96}
)

func media(tokens []token) reach {
	return reach{computer.media(tokens), telephone.media(tokens)}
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
			if !tokens[0].says("and") {
				return never
			}
			out = min(out, d.condition(tokens[1:], 0))
		}
	} else {
		out = d.condition(tokens, 0)
	}
	if against {
		return always - out
	}
	return out
}

func (d *device) condition(tokens []token, depth int) odds {
	if len(tokens) == 0 {
		return never
	}
	if depth == maxNested {
		return perhaps
	}
	if tokens[0].says("not") {
		return always - d.condition(tokens[1:], depth+1)
	}
	out := always
	for i := 0; ; i++ {
		end := closing(tokens, 0)
		if end >= len(tokens) || end == 0 {
			return never
		}
		one := perhaps
		if inner := tokens[1:end]; tokens[0].is("(") && len(inner) > 0 {
			if inner[0].is("(") || inner[0].says("not") || inner[0].kind == tokCall {
				one = d.condition(inner, depth+1)
			} else {
				one = d.feature(inner)
			}
		}
		if i == 0 {
			out = one
		}
		if tokens = tokens[end+1:]; len(tokens) == 0 {
			return min(out, one)
		}
		switch {
		case tokens[0].says("and"):
			out = min(out, one)
		case tokens[0].says("or"):
			return max(one, d.condition(tokens[1:], depth+1))
		default:
			return never
		}
		tokens = tokens[1:]
		if len(tokens) == 0 {
			return never
		}
	}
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
	if len(value) != 1 {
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
		if sized = true; have == 0 {
			have = 1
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
	good := false
	switch by {
	case ">=":
		good = have >= want
	case "<=":
		good = have <= want
	case ">":
		good = have > want
	case "<":
		good = have < want
	case "=":
		good = have == want
	default:
		return never
	}
	if good {
		return always
	}
	return never
}
