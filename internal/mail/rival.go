package mail

import "slices"

// maxOptions is how many other colors the reader weighs for one text.
const maxOptions = 6

// option is a color that text or a background has when the reader is wrong
// about a rule.
type option struct {
	paint
	by *selector
}

// claim is one setting of a source.
type claim struct {
	*setting
	at weight
	by *selector
}

// dubious reports whether a browser may read a rule in another way than the
// reader: whether it fits, or how much it weighs.
func (c *selector) dubious() bool { return c != nil && (c.fancy || c.heavy) }

// idle reports whether a rule holds on no computer.
func (c *selector) idle() bool { return c != nil && c.desk == never && !c.varies }

// loose reports whether a browser may not take the value that wins.
func (c *cascade) loose(p prop) bool {
	return c.won[p] != nil && (c.won[p].loose || c.written[p].loose)
}

// unsure reports whether what wins a property may not win in a browser.
func (c *cascade) unsure(p prop) bool { return c.won[p] != nil && c.by[p].dubious() || c.loose(p) }

// question looks for what a person would not see if the reader were wrong
// about a rule on the element, or about a value in one.
func (r *reader) question(l *look, c *cascade) {
	doubt := false
	for _, p := range []prop{propInk, propGround} {
		l.suspect = l.suspect || c.won[p] != nil && c.won[p].color.state == unknown
	}
	for p := range props {
		r.claims[p] = r.claims[p][:0]
		doubt = doubt || c.unsure(p)
		l.suspect = l.suspect || c.won[p] != nil && c.won[p].wary
	}
	for _, s := range r.sources {
		if s.by.idle() {
			continue
		}
		l.suspect = l.suspect || s.odd || s.swap || s.moves && r.sheet.frames
		for _, fill := range s.fills {
			o := option{paint: paint{color: fill}}
			if s.by != nil && s.by.desk != always {
				o.by = s.by
			}
			l.inks = append(l.inks, o)
		}
		doubt = doubt || s.by.dubious() || s.by != nil && (s.by.desk == perhaps || s.by.varies)
	}
	if !doubt {
		return
	}
	for _, s := range r.sources {
		if s.by.idle() || !r.sheet.spend(len(s.settings)) {
			continue
		}
		for i := range s.settings {
			w := &s.settings[i]
			r.claims[w.prop] = append(r.claims[w.prop], claim{w, s.of(w.loud), s.by})
		}
	}
	for _, p := range []prop{propGround, propLayer, propInk} {
		r.contest(l, c, p)
	}
	for p := range propInk {
		if l.suspect {
			return
		}
		r.contest(l, c, p)
	}
}

// contest weighs the settings of one property that lose for the reader and
// may win in a browser: one that stands over the winner in a rule that may
// not fit, one with a place the reader cannot be sure of, and when the
// winner is in doubt, the next one that is not. With none left, the
// element has what its parent has.
func (r *reader) contest(l *look, c *cascade, p prop) {
	claims := r.claims[p]
	slices.Reverse(claims)
	slices.SortStableFunc(claims, func(a, b claim) int {
		switch {
		case b.at.under(a.at):
			return -1
		case a.at.under(b.at):
			return 1
		}
		return 0
	})
	passed, falling := false, c.unsure(p) || c.by[p] != nil && c.by[p].varies
	for _, w := range claims {
		if len(l.inks) > maxOptions || len(l.grounds) > maxOptions {
			l.suspect = true
			return
		}
		switch {
		case w.setting == c.written[p]:
			passed = true
		case passed && w.by != nil && w.by == c.by[p] && !c.loose(p):
		case !passed || w.by != nil && (w.by.heavy || w.by.adrift):
			r.consider(l, p, r.sheet.settle(w.setting, c.scope), w.by)
		case falling:
			r.consider(l, p, r.sheet.settle(w.setting, c.scope), c.by[p])
			falling = w.loose || w.by.dubious() || w.by != nil && (w.by.desk == perhaps || w.by.varies)
		}
	}
	if falling {
		r.consider(l, p, nil, c.by[p])
	}
}

// consider notes what a setting would do in the place of the winner. None
// stands for what the parent has.
func (r *reader) consider(l *look, p prop, w *setting, by *selector) {
	if w == nil {
		w = &setting{prop: p}
	}
	l.suspect = l.suspect || w.wary
	switch p {
	case propVisibility:
		l.suspect = l.suspect || w.effect == hides || w.effect == inherits && r.invisible()
	case propFont:
		l.suspect = l.suspect || w.effect == hides || w.effect == inherits && r.illegible()
	case propInk:
		switch w.color.state {
		case known:
			l.inks = append(l.inks, option{paint{color: w.color}, by})
		case unset:
			l.inks = append(l.inks, option{r.ink(), by})
		}
	case propGround:
		switch under := r.behind(); {
		case w.effect == hides:
			l.suspect = true
		case w.color.state == unknown:
			l.doubt = true
		case w.color.state == known && w.color.a > 0:
			l.doubt = true
			l.grounds = append(l.grounds, option{paint{color: w.color.over(under.color)}, by})
		default:
			l.grounds = append(l.grounds, option{under, by})
		}
	case propLayer:
		if l.doubt = l.doubt || w.layer == picture || w.layer == gradient; w.layer == gradient && len(w.stops) > 0 {
			l.grounds = append(l.grounds, option{paint{color: w.stops[0], stops: w.stops}, by})
		}
	default:
		l.suspect = l.suspect || w.effect == hides
	}
}

// risky reports whether text here has almost the color of what is behind it
// when the reader is wrong about a rule. A rule that would change both
// colors changes them together.
func (r *reader) risky() bool {
	ink, ground := r.ink(), r.behind()
	if len(ink.others) == 0 && len(ground.others) == 0 {
		return false
	}
	r.sheet.spend((len(ink.others) + 1) * (len(ground.others) + 1))
	both := func(list []option, by *selector) bool {
		return by != nil && slices.ContainsFunc(list, func(o option) bool { return o.by == by })
	}
	for _, i := range ink.others {
		if !both(ground.others, i.by) && i.fades(ground) {
			return true
		}
		for _, g := range ground.others {
			if (i.by == g.by || !both(ground.others, i.by) && !both(ink.others, g.by)) && i.fades(g.paint) {
				return true
			}
		}
	}
	return slices.ContainsFunc(ground.others, func(g option) bool { return !both(ink.others, g.by) && ink.fades(g.paint) })
}
