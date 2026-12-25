package mail

import (
	"slices"
	"strings"
)

const (
	// mostLine is how thick a line around or under something may be,
	// mostShadow how far a shadow may go up, and mostBlur how far with its
	// blur, so that none covers what stands above.
	mostLine   = 4
	mostShadow = 8
	mostBlur   = 40
)

// Calm are the properties of CSS that leave each thing in the place the page
// gives it. The ones that calm asks for more of are not here.
var (
	calmNames = []string{
		"accent-color", "appearance", "aspect-ratio", "box-sizing", "break-after", "break-before", "break-inside", "caption-side", "caret-color", "clear", "color", "color-adjust", "color-scheme",
		"column-gap", "cursor", "direction", "display", "empty-cells", "fill", "float", "gap", "height", "hyphens", "letter-spacing", "line-break", "line-height", "max-height", "max-width", "min-height",
		"min-width", "mix-blend-mode", "object-fit", "object-position", "opacity", "order", "orphans", "page-break-after", "page-break-before", "page-break-inside", "pointer-events",
		"print-color-adjust", "row-gap", "src", "supported-color-schemes", "tab-size", "table-layout", "text-align", "text-align-last", "text-decoration-color", "text-decoration-line",
		"text-decoration-style", "text-indent", "text-overflow", "text-rendering", "text-size-adjust", "text-transform", "text-wrap", "touch-action", "unicode-range", "user-select", "vertical-align",
		"visibility", "white-space", "widows", "width", "word-break", "word-spacing", "word-wrap", "z-index",
		"-moz-box-sizing", "-moz-hyphens", "-moz-osx-font-smoothing", "-moz-text-size-adjust", "-moz-user-select", "-ms-content-zooming", "-ms-interpolation-mode", "-ms-text-size-adjust",
		"-ms-user-select", "-ms-word-break", "-webkit-appearance", "-webkit-border-radius", "-webkit-box-sizing", "-webkit-font-smoothing", "-webkit-hyphens", "-webkit-overflow-scrolling",
		"-webkit-print-color-adjust", "-webkit-tap-highlight-color", "-webkit-text-fill-color", "-webkit-text-size-adjust", "-webkit-user-select",
	}
	calmKinds = []string{"--", "align-", "background", "border", "flex", "font", "grid", "justify-", "list-style", "mso-", "overflow", "padding", "place-", "transition"}
	// restless are properties of those kinds that move or paint something
	// elsewhere.
	restless = []string{"border-image", "mso-element", "mso-position", "mso-text-raise", "mso-wrap", "overflow-clip-margin"}

	// labelTags are the elements of a label and of what holds it.
	labelTags = []string{"html", "body", "div", "span"}
	// quiet are the parts of an element that a page cannot fill.
	quiet = []string{"selection", "placeholder", "marker", "backdrop", "file-selector-button", "cue"}
)

// calmSheet reports whether the rules of a style sheet leave the label of a
// page in sight. Names are the classes and the ids of the page and its body.
func calmSheet(s *scanner, names []string, depth int) bool {
	for {
		t := s.next()
		switch {
		case t.kind == tokEOF || depth > 0 && t.is("}"):
			return true
		case t.kind == tokBlank || depth == 0 && (t.is("<!--") || t.is("-->")):
			continue
		case t.kind != tokAt:
			tokens, end := s.until(t, "{")
			if end == "" {
				return true
			}
			before, inside := drawsOn(tokens, names)
			if inside || !calmBlock(s, before) {
				return false
			}
			continue
		}
		_, end := s.until(token{kind: tokBlank}, "{;}")
		switch {
		case t.text == "charset" && end != "{":
		case (t.text == "media" || t.text == "supports") && end == "{" && depth < maxNested:
			if !calmSheet(s, names, depth+1) {
				return false
			}
		case t.text == "font-face" && end == "{":
			if !calmBlock(s, false) {
				return false
			}
		default:
			return false
		}
	}
}

// calmBlock reads the declarations of a rule or of an element up to their
// end. A rule inside them is none that it knows. A bare one is for what
// stands before or after the label, which is there only with a content.
func calmBlock(s *scanner, bare bool) bool {
	for {
		t := s.next()
		switch {
		case t.kind == tokEOF || t.is("}"):
			return true
		case t.kind == tokBlank || t.is(";"):
			continue
		}
		tokens, end := s.until(t, "{;}")
		if end == "{" {
			return false
		}
		if tokens[0].kind == tokWord {
			name, rest := strings.ToLower(tokens[0].text), trim(tokens[1:])
			if len(rest) > 0 && rest[0].is(":") && (!calm(name, rest[1:]) || bare && name == "content" && !says(rest[1:], "none", "normal")) {
				return false
			}
		}
		if end == "}" {
			return true
		}
	}
}

// calm reports whether a declaration leaves what it styles in its place, and
// paints nothing elsewhere.
func calm(name string, value []token) bool {
	numbers := func(fits func(float64) bool) bool {
		return !slices.ContainsFunc(value, func(t token) bool {
			return t.kind == tokCall || t.kind == tokBad || t.kind == tokNumber && !fits(t.size)
		})
	}
	switch name {
	case "position":
		return says(value, "static", "relative", "initial", "inherit")
	case "content":
		return !slices.ContainsFunc(value, func(t token) bool {
			return t.kind == tokCall || t.kind == tokBad || t.kind == tokURL || t.kind == tokString && counts(t.text) || t.kind == tokWord && strings.HasSuffix(strings.ToLower(t.text), "quote")
		})
	case "margin", "margin-top", "margin-right", "margin-bottom", "margin-left":
		return numbers(func(size float64) bool { return size >= 0 })
	case "top", "right", "bottom", "left":
		return numbers(func(size float64) bool { return size == 0 })
	case "outline", "outline-width", "outline-offset", "outline-style", "outline-color", "text-decoration", "text-decoration-thickness":
		return numbers(func(size float64) bool { return size <= mostLine })
	case "box-shadow", "-webkit-box-shadow", "-moz-box-shadow", "text-shadow":
		return calmShadow(value)
	case "transform", "filter", "animation", "zoom":
		return says(value, "none", "normal") || name == "zoom" && numbers(func(size float64) bool { return size == 1 })
	}
	fits := func(kind string) bool { return strings.HasPrefix(name, kind) }
	return slices.Contains(calmNames, name) || slices.ContainsFunc(calmKinds, fits) && !slices.ContainsFunc(restless, fits)
}

// says reports whether a value has only words of some.
func says(value []token, some ...string) bool {
	return !slices.ContainsFunc(value, func(t token) bool {
		return t.kind != tokBlank && !t.is("!") && !t.says("important") && (t.kind != tokWord || !slices.Contains(some, strings.ToLower(t.text)))
	})
}

// calmShadow reports whether no shadow goes far above what throws it. Colors
// may be calls, such as rgba().
func calmShadow(value []token) bool {
	for _, one := range divide(value, ",") {
		var sizes []float64
		for i := 0; i < len(one); i++ {
			switch t := one[i]; {
			case t.kind == tokCall && (strings.HasPrefix(t.text, "rgb") || strings.HasPrefix(t.text, "hsl")):
				i = closing(one, i)
			case t.kind == tokCall || t.kind == tokBad:
				return false
			case t.kind == tokNumber:
				sizes = append(sizes, t.size)
			}
		}
		sizes = append(sizes, 0, 0, 0, 0)
		if up := sizes[3] - sizes[1]; up > mostShadow || up+sizes[2] > mostBlur {
			return false
		}
	}
	return true
}

// drawsOn reports whether a rule draws before or after the label or what
// holds it, as far as its selector says: it names no other kind of element
// and no class or id that only something else has. A rule for the first line
// or the first letter styles what is there, so nothing else has to say so.
func drawsOn(tokens []token, names []string) (before, inside bool) {
	for _, one := range divide(tokens, ",") {
		apart := false
		for i := 0; i < len(one); i++ {
			t := one[i]
			after := func(sign string) bool { return i > 0 && one[i-1].is(sign) }
			switch low := strings.ToLower(t.text); {
			case t.kind == tokCall || t.is("[") || t.is("("):
				i = closing(one, i)
			case t.kind == tokBlank || t.is(">") || t.is("+") || t.is("~"):
				apart = false
			case after(":") && t.kind == tokWord:
				if low == "before" || low == "after" || i > 1 && one[i-2].is(":") && !slices.Contains(quiet, low) && !strings.HasPrefix(low, "-") {
					before = before || !apart
				}
				if low == "first-line" || low == "first-letter" {
					inside = inside || !apart
				}
			case t.kind == tokHash || t.kind == tokWord && after("."):
				apart = apart || !slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, t.text) })
			case t.kind == tokWord:
				apart = apart || !slices.Contains(labelTags, low)
			}
		}
	}
	return before, inside
}
