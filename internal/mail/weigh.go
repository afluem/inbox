package mail

import (
	"math"
	"slices"
	"strings"
)

// Lengths past these move a text out of sight, or pull it there, when the
// page has little beside it.
const (
	farOff   = 400
	pulled   = -200
	sliver   = 8
	deepest  = 32
	sideways = 0.7
)

var (
	// aliases are other names of a property the reader follows, on a page
	// whose lines run from side to side.
	aliases = map[string]string{
		"-webkit-opacity": "opacity", "block-size": "height", "inline-size": "width", "max-block-size": "max-height", "max-inline-size": "max-width",
		"-webkit-logical-height": "height", "-webkit-logical-width": "width", "-webkit-max-logical-height": "max-height", "-webkit-max-logical-width": "max-width",
	}

	// risky are the properties that can hide a text by themselves with any
	// value but an idle one. They have no "-webkit-" here, and neither have
	// the ones below.
	risky = strings.Fields(`all mask mask-image mask-box-image mask-box-image-source mask-border mask-border-source mix-blend-mode background-blend-mode
		offset offset-path offset-distance offset-position offset-anchor text-security font-size-adjust line-clamp position-visibility`)

	// weighed are the ones that can with some values. A value the reader
	// cannot work out counts as one of those.
	weighed = strings.Fields(`animation animation-name text-fill-color content clip clip-path content-visibility filter backdrop-filter transform scale zoom translate
		rotate transform-origin letter-spacing word-spacing right bottom margin-right margin-bottom inset inset-block inset-block-start inset-block-end inset-inline
		inset-inline-start inset-inline-end margin-block margin-block-start margin-block-end margin-inline margin-inline-start margin-inline-end margin-before
		margin-after margin-start margin-end box-shadow outline outline-offset text-stroke text-stroke-width text-decoration text-decoration-thickness
		vertical-align baseline-shift unicode-bidi writing-mode contain color-scheme background-clip`)

	idle      = strings.Fields("none auto normal initial inherit unset visible")
	turning   = strings.Fields("matrix matrix3d rotatex rotatey rotate3d perspective")
	placement = strings.Fields("translate translatex translatey translatez translate3d")
	scaling   = strings.Fields("scale scalex scaley scalez scale3d")
	skewing   = strings.Fields("skew skewx skewy")
)

// weigh notes what a declaration can do that no setting has. It is wary of
// a setting that shows a text and may leave little of it to see.
func (b *block) weigh(name string, value []token) (wary bool) {
	word := ""
	if len(value) == 1 && value[0].kind == tokWord {
		word = strings.ToLower(value[0].text)
	}
	quiet := slices.Contains(idle, word)
	short := strings.TrimPrefix(name, "-webkit-")
	followed := len(concerns[name]) > 0
	switch {
	case quiet || !followed && !slices.Contains(weighed, short) && !slices.Contains(risky, short):
		return false
	case !followed && (slices.Contains(risky, short) || slices.ContainsFunc(value, unworked)):
		b.odd, b.moves = true, b.moves || strings.HasPrefix(short, "animation")
		return false
	}
	pixels := func(t token) float64 { return t.size * units[t.text] }
	number := func(fits func(t token) bool) bool {
		return slices.ContainsFunc(value, func(t token) bool { return t.kind == tokNumber && fits(t) })
	}
	call := func(names ...string) bool {
		return slices.ContainsFunc(value, func(t token) bool { return t.kind == tokCall && slices.Contains(names, t.text) })
	}
	away := func(t token) bool {
		return t.text == "%" && math.Abs(t.size) >= 100 || t.text != "%" && (pixels(t) >= farOff || pixels(t) <= pulled)
	}
	_, how := reckon(value)
	odd := followed && number(func(t token) bool { return strings.HasPrefix(t.text, "cq") })
	switch short {
	case "animation", "animation-name":
		b.moves = true
	case "text-fill-color":
		if c, ok := tint(value); ok && c.state != unset {
			b.fills = append(b.fills, c)
		}
	case "content":
		b.swap = b.swap || slices.ContainsFunc(value, func(t token) bool { return t.kind == tokURL || t.kind == tokCall && slices.Contains(pictures, t.text) })
	case "clip-path":
		odd = value[0].text != "inset" || number(func(t token) bool { return t.size != 0 }) && !rounds(value)
	case "clip":
		odd = call("rect") && number(func(token) bool { return true })
	case "content-visibility":
		odd = word == "hidden"
	case "filter", "backdrop-filter":
		odd = call("blur", "invert") || slices.ContainsFunc(value, func(t token) bool { return t.kind == tokURL }) ||
			call("opacity", "brightness", "contrast") && number(func(t token) bool { return share(t) < 0.5 || share(t) > 1.5 })
	case "scale", "zoom":
		odd = number(func(t token) bool { return share(t) < 1 })
	case "transform":
		odd = call(turning...) || call(scaling...) && number(func(t token) bool { return (t.text == "" || t.text == "%") && share(t) < 1 }) ||
			call(placement...) && number(away) || call(skewing...) && number(steep)
	case "rotate":
		odd = len(value) > 1
	case "translate", "transform-origin", "right", "bottom", "inset", "inset-block", "inset-block-start", "inset-block-end", "inset-inline", "inset-inline-start",
		"inset-inline-end", "margin-block", "margin-block-start", "margin-block-end", "margin-inline", "margin-inline-start", "margin-before", "margin-start",
		"vertical-align", "baseline-shift":
		odd = number(away)
	case "margin-right", "margin-bottom", "margin-inline-end", "margin-after", "margin-end":
		odd = number(func(t token) bool { return t.text != "%" && away(t) })
	case "left", "top", "margin-left", "margin-top", "margin", "text-indent":
		odd = odd || how == perhaps || number(away)
	case "letter-spacing", "word-spacing":
		odd = number(func(t token) bool { return pixels(t) <= -fontPixels/2 || pixels(t) >= 50 })
	case "height", "max-height", "width", "max-width":
		thin := func(t token) bool { return t.text != "%" && pixels(t) < sliver }
		odd = odd || how == perhaps && number(thin) || len(value) == 1 && value[0].kind == tokNumber && value[0].size > 0 && thin(value[0])
	case "opacity", "font-size":
		odd = odd || how == perhaps
	case "box-shadow":
		odd = slices.ContainsFunc(value, func(t token) bool { return t.says("inset") }) && number(func(t token) bool { return pixels(t) >= fontPixels })
	case "outline", "outline-offset":
		odd = number(func(t token) bool { return t.size < 0 || pixels(t) >= fontPixels })
	case "text-stroke", "text-stroke-width":
		odd = word == "thick" || number(func(t token) bool { return t.text != "" && pixels(t) > 2 })
	case "text-decoration", "text-decoration-thickness":
		odd = number(func(t token) bool { return t.text == "%" && t.size >= 50 || t.text != "%" && pixels(t) >= sliver })
	case "unicode-bidi":
		odd = strings.HasSuffix(word, "override")
	case "writing-mode":
		odd = word != "horizontal-tb"
	case "contain":
		odd = slices.ContainsFunc(value, func(t token) bool { return t.says("size") || t.says("inline-size") || t.says("strict") })
	case "color-scheme":
		odd = !slices.ContainsFunc(value, func(t token) bool { return t.says("light") })
	}
	b.odd = b.odd || odd && !followed
	return odd && followed
}

// unworked reports whether a word of a value stands for one that the
// reader does not work out.
func unworked(t token) bool {
	return t.kind == tokCall && (t.text == "var" || slices.Contains(taken, t.text) || slices.Contains(sums, t.text) || strings.HasPrefix(t.text, "--")) ||
		t.kind == tokWord && strings.HasPrefix(strings.ToLower(t.text), "revert")
}

// share answers a number as a part of the whole, which a percentage is a
// hundredth of.
func share(t token) float64 {
	if t.text == "%" {
		return t.size / 100
	}
	return t.size
}

// steep reports whether an angle slants a text until it is a line.
func steep(t token) bool {
	whole := turns[t.text]
	return whole > 0 && math.Abs(math.Sin(2*math.Pi*t.size/whole)) > sideways
}

// rounds reports whether inset() cuts nothing off but the corners.
func rounds(value []token) bool {
	for _, t := range value {
		switch {
		case t.says("round"):
			return true
		case t.kind == tokNumber && t.size > 0:
			return false
		}
	}
	return false
}

// tangled reports whether a value has more brackets inside each other than
// anybody writes.
func tangled(value []token) bool {
	var closers []byte
	for _, t := range value {
		if closers = nest(closers, t); len(closers) > deepest {
			return true
		}
	}
	return false
}
