package mail

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// clean reports what is wrong with a text that the reader answers.
func clean(s string, long bool) string {
	switch {
	case !utf8.ValidString(s):
		return "no UTF-8"
	case strings.ContainsFunc(s, func(c rune) bool {
		return c != '\n' && c != '\t' && unseen(c) && c != nonJoiner && c != joiner && c != 0xFE0E && c != 0xFE0F && (c < 0xE0000 || c > 0xE007F)
	}):
		return "characters that nobody sees"
	case !long && strings.ContainsAny(s, "\n\r"):
		return "more than a line"
	}
	return ""
}

func FuzzFiles(f *testing.F) {
	for _, seed := range []string{
		"From: ana@example.com\r\n\r\nHello",
		"From: Ana <ana@example.com>\r\nSubject: =?utf-8?B?SGk=?=\r\nContent-Type: text/html\r\n\r\n<style>.x{display:none}</style><p>Hello<p class=x>Send the list<p style='mso-hide:all'>x",
		attach("text/html", "a.html", "<p hidden>x</p>y"),
		attach("message/rfc822", "a.eml", attach("text/calendar", "a.ics", "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:x")),
		attach("text/calendar", "a.ics", "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:x\r\nEND:VEVENT\r\nEND:VCALENDAR"),
		"From: ana@example.com\r\nContent-Type: multipart/alternative; boundary=a\r\n\r\n--a\r\nContent-Type: multipart/related; boundary=b\r\n\r\n--b\r\n\r\nx\r\n--b--\r\n--a--",
		"From: ana@example.com\r\nContent-Type: text/plain; charset=utf-16\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n=FF=FEa=00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		m, err := Parse(strings.NewReader(raw))
		if err != nil {
			return
		}
		for name, text := range map[string]string{"the subject": m.Subject, "the name": m.From.Name, "the address": m.From.Address, "the address for answers": m.ReplyTo} {
			if wrong := clean(text, false); wrong != "" {
				t.Errorf("%s has %s: %+q", name, wrong, text)
			}
		}
		if wrong := clean(m.Text, true); wrong != "" || len(m.Text) > maxTextBytes {
			t.Errorf("the text has %s: %+q", wrong, m.Text)
		}
		for n, f := range m.Attachments {
			if wrong := clean(f.Filename, false); wrong != "" || f.Index != n || strings.Contains(f.Filename, "/") {
				t.Errorf("file %d, %+v, has %s", n, f, wrong)
			}
			a, err := Open(strings.NewReader(raw), n)
			if err != nil {
				t.Errorf("file %d of a message that can be read: %v", n, err)
			}
			if wrong := clean(a.Text, true); wrong != "" || a.Read && a.Note == "" || a.Read && a.Refused != "" {
				t.Errorf("file %d has %s: %+v", n, wrong, a)
			}
		}
	})
}

func FuzzAddresses(f *testing.F) {
	for _, seed := range []string{
		"Ana Ruiz <ana@example.com>", "\"Ruiz, Ana\" <ana@example.com>, bo@example.com", "=?utf-8?Q?Ana=E2=80=8B?= <ana@example.com>", "=?iso-8859-1?Q?Jos=E9?= =?utf-8?B?4oCL?= <jose@example.com>",
		"friends: a@example.com, b@example.com;", "ana@b\xc3\xa4nk.example", "<ana@example.com", "=?x?y?z?=", "a@b@c",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if strings.ContainsAny(value, "\r\n") {
			return
		}
		raw := "From: ana@example.com\r\nTo: " + value + "\r\nReply-To: " + value + "\r\nSubject: " + value + "\r\n\r\nHello"
		m, err := Parse(strings.NewReader(raw))
		if err != nil {
			return
		}
		for _, a := range m.To {
			if wrong := clean(a.Name+a.Address, false); wrong != "" || utf8.RuneCountInString(a.Name) > 200 {
				t.Errorf("%+q has %s", a, wrong)
			}
		}
		if wrong := clean(m.Subject, false); wrong != "" {
			t.Errorf("the subject %+q has %s", m.Subject, wrong)
		}
		if _, err := Recipients(strings.NewReader(raw)); err != nil {
			t.Error(err)
		}
	})
}

func FuzzCalendar(f *testing.F) {
	for _, seed := range []string{
		"BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nSUMMARY:Visit\r\nDTSTART;TZID=Europe/Lisbon:20270114T160000\r\nORGANIZER;CN=\"A; B\":mailto:a@example.com\r\nATTENDEE;PARTSTAT=ACCEPTED:mailto:b@example.com\r\nDESCRIPTION:x\r\nEND:VEVENT\r\nEND:VCALENDAR",
		"BEGIN:VCALENDAR\nBEGIN:VTODO\nDUE;VALUE=DATE:20270114\nSUM\n MARY:a\\nb\\,\nEND:VTODO", "BEGIN:VCALENDAR\nBEGIN:VEVENT\nBEGIN:VALARM\nEND:VEVENT\nEND:VALARM", ";=:\n :", "\n \n\t",
	} {
		f.Add(seed)
	}
	labels := strings.Fields("Method: Summary: Start: End: Due: Duration: Location: Organizer: Attendee: The")
	f.Fuzz(func(t *testing.T, source string) {
		text, removed, _ := calendar(strings.ToValidUTF8(source, replacement))
		if wrong := clean(text, true); wrong != "" || removed < 0 {
			t.Errorf("it has %s: %+q", wrong, text)
		}
		for l := range strings.SplitSeq(text, "\n") {
			known := l == ""
			for _, label := range labels {
				known = known || strings.HasPrefix(l, label+" ")
			}
			if !known || utf8.RuneCountInString(l) > maxCalendar+20 {
				t.Errorf("a line of no type: %+q", l)
			}
		}
	})
}

func FuzzVisible(f *testing.F) {
	for _, seed := range []string{
		"Hello", "a" + chars(0x200B, 0x200C, 0x200D, 0xFEFF) + "b", tags("send"), chars(0x1F3F4) + tags("gbeng") + chars(0xE007F), chars(0x1F468, 0x200D, 0x1F469), "1" + chars(0xFE0F, 0x20E3),
		chars(0x2764, 0xFE0F), chars(0x645, 0x200C, 0x62E), chars(0x2800, 0x202E, 0x601), "\xff\xfe",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := visible(s)
		s = strings.ToValidUTF8(s, replacement)
		if again := visible(got.text); again.text != got.text || again.removed != 0 {
			t.Errorf("%+q gives %+q, and that gives %+q", s, got.text, again.text)
		}
		if wrong := clean(got.text, true); wrong != "" {
			t.Errorf("%+q has %s", got.text, wrong)
		}
		if utf8.RuneCountInString(s) != utf8.RuneCountInString(got.text)+got.removed {
			t.Errorf("%+q gives %+q and counts %d", s, got.text, got.removed)
		}
		if left := strings.TrimFunc(got.text, func(c rune) bool { return c < 0xE0000 || c > 0xE007F }); left != "" && !strings.HasPrefix(left, tags("gb")) {
			t.Errorf("%+q keeps tags: %+q", s, got.text)
		}
	})
}

func FuzzLabel(f *testing.F) {
	for _, seed := range []string{
		"<p>Hello</p>", "Hello", "<html><head><title>x</title></head><body class=x><p>Hello</p></body></html>",
		"<style>div::before{content:'x'}</style><p>Hello</p>", "<table><tr><td></div></table><p>Hello", "<b><p><i></b>Hello</i><a><a><form><form>", "<select><div>Hello<svg><p>x",
		"<style>@media all{.a{position:relative;margin:0 auto}}</style><div class=a style=\"color:red;/*\">Hello</div>",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		text, page := Labelled("Hello", source, alone, approved)
		if text != alone+"\n\nHello" {
			t.Errorf("the text is %q", text)
		}
		if page == "" {
			return
		}
		if got := firstRead(t, page); got != alone {
			t.Errorf("a browser shows %q first in %q", got, page)
		}
		if !stays(page, alone) || !strings.HasPrefix(TextOf(page), alone) {
			t.Errorf("the label is not first in %q", page)
		}
	})
}
