package mail

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/emersion/go-message/mail"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/store"
)

// Attached is a file of a message for who must not have it as it came, since
// its bytes can hold text that a person does not see. Type is what the file
// is: by its first bytes, or as the sender says. A page, a message and a
// calendar are Read: Text is what the reader takes from them, with a Note
// that says what it is and what went, and Codes what looks like one-time
// codes in it. Refused says why nobody but a person may have the file.
type Attached struct {
	Type       string
	Read       bool
	Text       string
	Note       string
	Codes      []string
	HiddenText bool
	Removed    int
	Refused    string
}

// Open reads the attachment with an index, when it is of a kind that can
// hide text.
func Open(r io.Reader, index int) (Attached, error) {
	var a Attached
	err := pick(r, index, func(p part) error {
		start := bufio.NewReaderSize(p.body, maxSniffed)
		p.body = start
		first, err := start.Peek(maxSniffed)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		a.Type = cmp.Or(detected(p.contentType, first), p.contentType)
		switch kindOf(store.Attachment{Filename: p.filename, ContentType: p.contentType}, sniff(first)) {
		case typeSVG:
			a.Refused = "is an SVG image, which can hold scripts and text that nobody sees"
		case typeHTML:
			return a.page(p)
		case typeMessage:
			return a.message(p)
		case typeCalendar:
			return a.calendar(p)
		}
		return nil
	})
	return a, err
}

func (a *Attached) page(p part) error {
	source, ok, err := whole(p)
	if err != nil || !ok {
		a.Refused = "is a page of more than 2 MB"
		return err
	}
	page := fromHTML(source, "")
	a.take(visible(page.text), page.links, page.extra)
	a.HiddenText = a.HiddenText || page.hidden
	a.finish("This is the text of an HTML file.", page.veiled, len(page.named) > 0, page.cut)
	return nil
}

// message reads an attached message. Those attached to it are only named.
func (a *Attached) message(p part) error {
	e, err := read(p.body)
	var m Message
	if err == nil {
		m, err = parse(e)
	}
	if errors.Is(err, ErrMalformed) {
		a.Refused = "is a message that the instance cannot read"
		return nil
	}
	if err != nil {
		return err
	}
	var out strings.Builder
	field := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&out, "%s: %s\n", name, value)
		}
	}
	field("From", people(m.From))
	field("To", people(m.To...))
	field("Cc", people(m.Cc...))
	if at, err := (&mail.Header{Header: e.Header}).Date(); err == nil && !at.IsZero() {
		field("Date", at.UTC().Format("2006-01-02 15:04")+" UTC")
	}
	field("Subject", m.Subject)
	out.WriteString("\n" + m.Text + "\n")
	for _, f := range m.Attachments {
		field("\nAttached to it, not shown", f.Filename+", "+Line(f.ContentType))
	}
	a.take(swept{text: strings.TrimSpace(out.String()), removed: m.Removed}, m.Links, nil)
	a.HiddenText, a.Codes = m.HiddenText, m.Codes
	a.finish("This is an attached message. Nothing about its sender was verified: anyone can write these lines.", m.HiddenPossible, m.MisleadingLink, m.Truncated)
	return nil
}

func (a *Attached) calendar(p part) error {
	source, ok, err := whole(p)
	if err != nil || !ok {
		a.Refused = "is a calendar of more than 2 MB"
		return err
	}
	text, removed, smuggled := calendar(source)
	if text == "" {
		a.Refused = "is a calendar that the instance cannot read"
		return nil
	}
	a.Read, a.Text, a.Removed, a.HiddenText = true, text, removed, smuggled
	a.Note = "This is a calendar file, by its method, summary, times, place and people. Its description and its other fields were left out, and a person can read them."
	if removed > 0 {
		a.Note += " " + gone(removed)
	}
	return nil
}

// take keeps a text without the addresses that its misleading links go to.
func (a *Attached) take(w swept, links []store.Link, extra []string) {
	for _, l := range links {
		if l.Names != "" {
			extra = append(extra, l.URL)
		}
	}
	a.Read, a.Text, a.Removed, a.HiddenText = true, w.text, w.removed, w.smuggled
	if len(extra) > 0 {
		a.Text = link.Cut(a.Text, link.With("[link left out]"), extra...)
	}
}

func (a *Attached) finish(what string, possible, misleading, cut bool) {
	notes := []string{what}
	say := func(when bool, words string) {
		if when {
			notes = append(notes, words)
		}
	}
	if len(a.Text) > maxTextBytes {
		a.Text, cut = strings.ToValidUTF8(a.Text[:maxTextBytes], ""), true
	}
	say(a.HiddenText, "Text that a person would not see was left out.")
	say(!a.HiddenText, "No hidden text was found in it.")
	say(possible, "A style sheet may still hide parts of this text from a person.")
	say(a.Removed > 0, gone(a.Removed))
	say(misleading, "A link in it shows the address of one site and goes to another.")
	say(cut, "The end of it was left out.")
	a.Note = strings.Join(notes, " ")
}

func gone(n int) string {
	if n == 1 {
		return "1 character that a person does not see was removed."
	}
	return fmt.Sprintf("%d characters that a person does not see were removed.", n)
}

func people(list ...store.Address) string {
	var out []string
	for _, a := range list {
		if a.Name != "" {
			a.Address = a.Name + " <" + a.Address + ">"
		}
		if a.Address != "" && !slices.Contains(out, a.Address) {
			out = append(out, a.Address)
		}
	}
	return strings.Join(out, ", ")
}
