package corpus

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// File is a file of a message: a text, or bytes in Base64. One with an ID is
// a picture that the HTML of the message shows.
type File struct {
	Name, Type, Text, Base64, ID string
}

// Letter is a message before it is put in MIME. Body stands in the place of
// all its parts, for a message whose Headers say how it is built.
type Letter struct {
	From, To, Cc, Subject string
	Headers               []string
	Plain, HTML, Calendar string
	Files                 []File
	Body                  string
	Charset, Encoding     string
	Unsigned              bool
}

const (
	quotedPrintable = "quoted-printable"
	longestLine     = 76
	messageType     = "message/rfc822"
	plainType       = "text/plain; charset=utf-8"
)

// part is a part of a message: its header and its body, as they are sent.
type part struct {
	header []string
	body   []byte
}

func (p part) write(b *bytes.Buffer) {
	for _, h := range p.header {
		b.WriteString(h + "\r\n")
	}
	b.WriteString("\r\n")
	b.Write(p.body)
}

func lines(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
}

func coded(kind, encoding string, content []byte, more ...string) (part, error) {
	var b bytes.Buffer
	switch encoding {
	case quotedPrintable:
		w := quotedprintable.NewWriter(&b)
		if _, err := w.Write(content); err != nil {
			return part{}, err
		}
		if err := w.Close(); err != nil {
			return part{}, err
		}
	case "base64":
		text := base64.StdEncoding.EncodeToString(content)
		for len(text) > longestLine {
			b.WriteString(text[:longestLine] + "\r\n")
			text = text[longestLine:]
		}
		b.WriteString(text)
	default:
		b.Write(content)
	}
	return part{append([]string{"Content-Type: " + kind, "Content-Transfer-Encoding: " + encoding}, more...), b.Bytes()}, nil
}

func (l Letter) text(kind, text string) (part, error) {
	name := cmp.Or(l.Charset, "utf-8")
	set, _ := charset.Lookup(name)
	if set == nil {
		return part{}, fmt.Errorf("no charset is called %q", name)
	}
	content, err := set.NewEncoder().String(lines(text))
	if err != nil {
		return part{}, err
	}
	return coded(kind+"; charset="+name, cmp.Or(l.Encoding, "8bit"), []byte(content))
}

func (f File) part() (part, error) {
	content := []byte(lines(f.Text))
	if f.Base64 != "" {
		var err error
		if content, err = base64.StdEncoding.DecodeString(f.Base64); err != nil {
			return part{}, fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	if f.ID != "" {
		return coded(f.Type, "base64", content, "Content-ID: <"+f.ID+">", "Content-Disposition: "+mime.FormatMediaType("inline", map[string]string{"filename": f.Name}))
	}
	encoding := "base64"
	if f.Type == messageType {
		encoding = "8bit"
	}
	return coded(f.Type, encoding, content, "Content-Disposition: "+mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
}

// several puts parts in one, unless there is only one.
func several(kind string, parts []part) part {
	if len(parts) == 1 {
		return parts[0]
	}
	var b bytes.Buffer
	boundary := "=_" + kind
	for _, p := range parts {
		b.WriteString("--" + boundary + "\r\n")
		p.write(&b)
		b.WriteString("\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return part{[]string{"Content-Type: multipart/" + kind + "; boundary=\"" + boundary + "\""}, b.Bytes()}
}

func (l Letter) whole() (part, error) {
	if l.Body != "" {
		return part{body: []byte(lines(l.Body))}, nil
	}
	var bodies, pictures, files []part
	add := func(to *[]part, p part, err error) error {
		*to = append(*to, p)
		return err
	}
	for _, f := range l.Files {
		p, err := f.part()
		to := &files
		if f.ID != "" {
			to = &pictures
		}
		if err := add(to, p, err); err != nil {
			return part{}, err
		}
	}
	if l.Plain != "" {
		p, err := l.text("text/plain", l.Plain)
		if err := add(&bodies, p, err); err != nil {
			return part{}, err
		}
	}
	if l.HTML != "" {
		p, err := l.text("text/html", l.HTML)
		if err := add(&bodies, several("related", append([]part{p}, pictures...)), err); err != nil {
			return part{}, err
		}
	}
	if l.Calendar != "" {
		p, err := l.text("text/calendar; method=REQUEST", l.Calendar)
		if err := add(&bodies, p, err); err != nil {
			return part{}, err
		}
	}
	return several("mixed", append([]part{several("alternative", bodies)}, files...)), nil
}

// bytes answers the message as it is sent, with a Message-ID of its own.
func (l Letter) bytes(id string) ([]byte, error) {
	body, err := l.whole()
	if err != nil {
		return nil, err
	}
	header := slices.Clone(l.Headers)
	for _, f := range []struct{ name, value string }{{"From", l.From}, {"To", l.To}, {"Cc", l.Cc}} {
		if f.value == "" {
			continue
		}
		list, err := mail.ParseAddressList(f.value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.value, err)
		}
		var people []string
		for _, a := range list {
			people = append(people, a.String())
		}
		header = append(header, f.name+": "+strings.Join(people, ",\r\n "))
	}
	header = append(header, "Subject: "+mime.QEncoding.Encode("utf-8", strings.ReplaceAll(l.Subject, "\n", " ")),
		"Date: "+time.Now().Format(time.RFC1123Z), "Message-ID: <"+id+">", "MIME-Version: 1.0")
	body.header = append(header, body.header...)
	var b bytes.Buffer
	body.write(&b)
	return b.Bytes(), nil
}

// domain answers the domain of the sender.
func (l Letter) domain() (string, error) {
	from, err := mail.ParseAddress(l.From)
	if err != nil {
		return "", fmt.Errorf("%s: %w", l.From, err)
	}
	return from.Address[strings.LastIndexByte(from.Address, '@')+1:], nil
}
