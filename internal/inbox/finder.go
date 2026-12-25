package inbox

import (
	"cmp"
	"slices"
	"strings"
)

// finder looks for many values in a text at once, as Aho and Corasick
// showed in 1975. The time it takes grows with the length of the text, and
// not with how many values there are or with what they or the text say.
type finder struct {
	values []string
	root   [256]int
	next   map[hop]int
	states []state
}

type hop struct {
	from int
	by   byte
}

// state is the start of one or more values. Back is the state of its
// longest ending that starts a value too, value the one that is complete
// here, or -1, and shorter the next state on the way back where one is, or 0.
type state struct{ back, value, shorter int }

// wholeSize is the length from which a value counts also within a word.
const wholeSize = 8

func newFinder(values []string) *finder {
	f := &finder{values: values, next: map[hop]int{}, states: []state{{value: -1}}}
	type made struct{ depth, from, to int }
	var order []made
	for i, value := range values {
		at := 0
		for depth := range len(value) {
			to, ok := f.next[hop{at, value[depth]}]
			if !ok {
				to = len(f.states)
				f.states = append(f.states, state{value: -1})
				f.next[hop{at, value[depth]}] = to
				order = append(order, made{depth, at, to})
				if at == 0 {
					f.root[value[depth]] = to
				}
			}
			at = to
		}
		if at > 0 && f.states[at].value < 0 {
			f.states[at].value = i
		}
	}
	by := make([]byte, len(f.states))
	for h, to := range f.next {
		by[to] = h.by
	}
	slices.SortStableFunc(order, func(a, b made) int { return cmp.Compare(a.depth, b.depth) })
	for _, one := range order {
		if one.from == 0 {
			continue
		}
		back := f.step(f.states[one.from].back, by[one.to])
		s := &f.states[one.to]
		if s.back, s.shorter = back, back; f.states[back].value < 0 {
			s.shorter = f.states[back].shorter
		}
	}
	return f
}

func (f *finder) step(at int, by byte) int {
	for at != 0 {
		if to, ok := f.next[hop{at, by}]; ok {
			return to
		}
		at = f.states[at].back
	}
	return f.root[by]
}

// find answers which value a text has, or -1. A value of digits counts
// where no digit touches it, since it may be a part of a longer number.
// One of less than wholeSize characters counts where neither a digit nor a
// letter from A to Z touches it, and every other one wherever it stands.
func (f *finder) find(text string) int {
	touches := func(at int, letters bool) bool {
		return at >= 0 && at < len(text) && (digit(text[at]) || letters && (text[at]|0x20 >= 'a' && text[at]|0x20 <= 'z'))
	}
	at := 0
	for i := range len(text) {
		at = f.step(at, text[i])
		for s := at; s != 0; s = f.states[s].shorter {
			v := f.states[s].value
			if v < 0 {
				continue
			}
			value := f.values[v]
			from, number, short := i+1-len(value), digits(value), len(value) < wholeSize
			if !number && !short || !touches(from-1, short) && !touches(i+1, short) {
				return v
			}
			if number {
				break
			}
		}
	}
	return -1
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

func digits(s string) bool { return strings.Trim(s, "0123456789") == "" }
