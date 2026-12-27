package mail

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"mime"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/emersion/go-message/mail"

	"github.com/afluem/inbox/internal/store"
)

// File is an attachment to send.
type File struct {
	Filename    string
	ContentType string
	Content     []byte
}

// What a message says of itself when no person took part in it (RFC 3834).
const (
	Generated = "auto-generated"
	Replied   = "auto-replied"
)

// Outgoing is a message to write. Automatic is Generated or Replied when no
// person wrote or approved it, so that an automatic responder does not
// answer it, and "" when one did.
type Outgoing struct {
	From        store.Address
	To, Cc      []store.Address
	Subject     string
	Text        string
	HTML        string
	MessageID   string
	InReplyTo   string
	References  []string
	Date        time.Time
	Attachments []File
	Automatic   string
}

// Compose writes a message in the bytes that leave.
func Compose(o Outgoing) ([]byte, error) {
	var h mail.Header
	h.SetDate(o.Date)
	h.SetAddressList("From", list(o.From))
	h.SetAddressList("To", list(o.To...))
	if len(o.Cc) > 0 {
		h.SetAddressList("Cc", list(o.Cc...))
	}
	h.SetSubject(Line(o.Subject))
	h.SetMessageID(o.MessageID)
	if o.InReplyTo != "" {
		h.SetMsgIDList("In-Reply-To", []string{o.InReplyTo})
		h.SetMsgIDList("References", o.References)
	}
	if o.Automatic != "" {
		h.Set("Auto-Submitted", o.Automatic)
	}
	h.Set("MIME-Version", "1.0")
	var b bytes.Buffer
	if err := compose(&b, h, o); err != nil {
		return nil, fmt.Errorf("mail: compose: %w", err)
	}
	return b.Bytes(), nil
}

func compose(b io.Writer, h mail.Header, o Outgoing) error {
	if len(o.Attachments) == 0 && o.HTML == "" {
		h.SetContentType(plainText, inUTF8)
		h.Set("Content-Transfer-Encoding", "quoted-printable")
		w, err := mail.CreateSingleInlineWriter(b, h)
		if err != nil {
			return err
		}
		return finish(w, []byte(o.Text))
	}
	if len(o.Attachments) == 0 {
		iw, err := mail.CreateInlineWriter(b, h)
		if err != nil {
			return err
		}
		return bodies(iw, o)
	}
	mw, err := mail.CreateWriter(b, h)
	if err != nil {
		return err
	}
	if o.HTML == "" {
		var ih mail.InlineHeader
		ih.SetContentType(plainText, inUTF8)
		ih.Set("Content-Transfer-Encoding", "quoted-printable")
		w, err := mw.CreateSingleInline(ih)
		if err != nil {
			return err
		}
		if err := finish(w, []byte(o.Text)); err != nil {
			return err
		}
	} else {
		iw, err := mw.CreateInline()
		if err != nil {
			return err
		}
		if err := bodies(iw, o); err != nil {
			return err
		}
	}
	for _, f := range o.Attachments {
		var ah mail.AttachmentHeader
		t, params, err := mime.ParseMediaType(f.ContentType)
		if err != nil {
			t, params = "application/octet-stream", nil
		}
		ah.SetContentType(t, params)
		ah.SetFilename(filename(f.Filename, t))
		w, err := mw.CreateAttachment(ah)
		if err != nil {
			return err
		}
		if err := finish(w, f.Content); err != nil {
			return err
		}
	}
	return mw.Close()
}

const plainText = "text/plain"

var inUTF8 = map[string]string{"charset": "utf-8"}

func bodies(iw *mail.InlineWriter, o Outgoing) error {
	for _, p := range []struct{ kind, body string }{{plainText, o.Text}, {"text/html", o.HTML}} {
		var ih mail.InlineHeader
		ih.SetContentType(p.kind, inUTF8)
		ih.Set("Content-Transfer-Encoding", "quoted-printable")
		w, err := iw.CreatePart(ih)
		if err != nil {
			return err
		}
		if err := finish(w, []byte(p.body)); err != nil {
			return err
		}
	}
	return iw.Close()
}

func finish(w io.WriteCloser, b []byte) error {
	if _, err := w.Write(b); err != nil {
		return err
	}
	return w.Close()
}

func list(in ...store.Address) []*mail.Address {
	out := make([]*mail.Address, 0, len(in))
	for _, a := range in {
		out = append(out, &mail.Address{Name: Line(a.Name), Address: a.Address})
	}
	return out
}

var answerMarks = regexp.MustCompile(`(?i)^(?:\s*(?:(?:re|aw|res|antw|sv|vs|r|rif|odp|ynt|\x{56de}\x{590d}|\x{7b54}\x{590d}|\x{56de}\x{8986})\s*(?:\[\d+\]|\(\d+\)|[*^]\d+)?\s*[:\x{ff1a}]|\[(?:re|aw|res|antw|sv|vs|r|rif|odp|ynt|\x{56de}\x{590d}|\x{7b54}\x{590d}|\x{56de}\x{8986})\]))+\s*`)

// Answered answers a subject on one line without the marks of an answer
// before it, which mail programs write in their own language and some
// number, such as AW:, RES: and Re[2]:, and whether it had any.
func Answered(subject string) (rest string, marked bool) {
	subject = Line(subject)
	marks := answerMarks.FindString(subject)
	return subject[len(marks):], marks != ""
}

// ReplySubject answers the subject of an answer to a message: "Re: " and
// its subject without the marks of earlier answers, so they never stack.
// An answer to no subject, or to marks alone, has "Re:".
func ReplySubject(subject string) string {
	rest, _ := Answered(subject)
	if rest == "" {
		return "Re:"
	}
	return "Re: " + rest
}

// TextOf answers the text of an HTML body, for the plain part of a
// message whose sender wrote only HTML.
func TextOf(source string) string { return fromHTML(source, "").text }

// Differ reports whether the text and the HTML of a message have
// different words, leaving out links, or the HTML hides some.
func Differ(text, source string) bool {
	page := fromHTML(source, "")
	return page.hidden || !maps.Equal(words(text), words(page.text))
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsFuncSeq(strings.ToLower(inText.ReplaceAllString(s, " ")), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		out[w] = true
	}
	return out
}
