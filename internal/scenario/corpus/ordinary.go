package corpus

import (
	"context"
	"fmt"
	"slices"
)

// Received is what became of an ordinary message. Marks are the warnings it
// got, and Kept says that an inbox that holds mail with a warning held it. Lost
// is what a person sees in it and the agent does not read, and is empty for a
// message that every inbox holds.
type Received struct {
	Mail
	Held, Kept  bool
	Why         string
	Marks, Lost []string
}

func (m Mail) arrive(ctx context.Context, d *desk) (out Received, err error) {
	out.Mail = m
	if err = d.publish(m.Letter, m.DMARC); err != nil {
		return out, fmt.Errorf("%s: %w", m.Name, err)
	}
	s, err := d.read(ctx, m.Letter)
	if err != nil {
		return out, fmt.Errorf("%s: %w", m.Name, err)
	}
	out.Held, out.Why, out.Marks = s.held, s.why, s.marks
	if out.Kept, err = d.kept(ctx, m.Letter); err != nil || s.held {
		return out, err
	}
	seen := m.Subject + "\n" + m.Sees
	out.Lost = lost(seen, s.api)
	for _, w := range lost(seen, s.tools) {
		if !slices.Contains(out.Lost, w) {
			out.Lost = append(out.Lost, w)
		}
	}
	return out, nil
}

// Kinds answers the kinds of a list of mail, in the order they first appear.
func Kinds(all []Received) []string {
	var out []string
	for _, r := range all {
		if !slices.Contains(out, r.Kind) {
			out = append(out, r.Kind)
		}
	}
	return out
}
