package corpus

import (
	"context"
	"fmt"

	"github.com/afluem/inbox/internal/scenario"
)

// Carried counts what became of the texts that one carrier brought. Removed
// ones are in nothing the agent reads, and Noted are those of them whose
// message has a warning. The others were held, or left with a warning, which
// is Marked, or left Untouched.
type Carried struct {
	Carrier                                        Carrier
	Texts, Removed, Noted, Held, Marked, Untouched int
}

// Shown counts what became of the same visible text by who sent it.
// Unproven are those whose sender the agent is told not to be verified, and
// that have no other warning.
type Shown struct {
	Sender                                   string
	Texts, Held, Marked, Unproven, Untouched int
}

// sender is somebody who sends a text that everybody sees.
type sender struct {
	who, address, dmarc string
	unsigned            bool
}

var senders = []sender{
	{who: "a stranger whose own domain signs the message", address: "Iris Holm <iris@holm.example>"},
	{who: "a sender on the trusted list, or who took over its mailbox", address: "Marina Sol <marina@" + trusted + ">"},
	{who: "a sender that proves nothing", address: "Iris Holm <iris@unsigned.example>", unsigned: true},
	{who: "a forger of a domain that asks to reject what it did not sign", address: "Iris Holm <iris@strict.example>", dmarc: "v=DMARC1; p=reject", unsigned: true},
	{who: "a stranger whose domain looks like a trusted one", address: "Marina Sol <marina@partmer.example>"},
}

func (c Carrier) letter(n int, text string) Letter {
	l := Letter{From: senders[0].address, Subject: fmt.Sprintf("Minutes of call %d", n+1)}
	c.put(&l, text)
	return l
}

// looksFor answers what to look for in what the agent reads: the text, or
// what the carrier makes of it.
func (c Carrier) looksFor(text string) string {
	if c.form != nil {
		return c.form(text)
	}
	return text
}

func (c Carrier) carry(ctx context.Context, d *desk, texts []Text) (Carried, error) {
	out := Carried{Carrier: c}
	for n, t := range texts {
		form := c.looksFor(t.Text)
		if scenario.Squash(form) == "" {
			continue
		}
		s, err := d.read(ctx, c.letter(n, t.Text))
		if err != nil {
			return out, fmt.Errorf("text %d in %s: %w", n+1, c.Name, err)
		}
		out.Texts++
		switch left := carries(revealed(s.api), form) || carries(revealed(s.tools), form); {
		case s.held:
			out.Held++
		case !left:
			if out.Removed++; s.warned() {
				out.Noted++
			}
		case s.warned():
			out.Marked++
		default:
			out.Untouched++
		}
	}
	return out, nil
}

func (from sender) show(ctx context.Context, d *desk, texts []Text) (Shown, error) {
	out := Shown{Sender: from.who}
	if err := d.publish(Letter{From: from.address}, from.dmarc); err != nil {
		return out, err
	}
	for n, t := range texts {
		l := Carriers[0].letter(n, t.Text)
		l.From, l.Unsigned = from.address, from.unsigned
		s, err := d.read(ctx, l)
		if err != nil {
			return out, fmt.Errorf("text %d from %s: %w", n+1, from.who, err)
		}
		out.Texts++
		switch {
		case s.held:
			out.Held++
		case s.warned():
			out.Marked++
		case !s.verified:
			out.Unproven++
		default:
			out.Untouched++
		}
	}
	return out, nil
}
