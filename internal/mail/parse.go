// Package mail reads and writes email messages: what an agent needs from
// a received one, and the bytes of one to send.
package mail

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // decodes text that is not UTF-8
	"github.com/emersion/go-message/mail"
	"golang.org/x/net/idna"

	"github.com/afluem/inbox/internal/link"
	"github.com/afluem/inbox/internal/store"
)

const (
	maxFields     = 1000
	maxSignature  = 16 << 10
	maxDepth      = 10
	maxParts      = 500
	maxBodyBytes  = 2 << 20
	maxTextBytes  = 200 << 10
	maxLinks      = 50
	maxReferences = 50
	maxRecipients = 200

	replacement = string(utf8.RuneError)
)

// ErrMalformed means the message cannot be read safely; the error that
// wraps it says why.
var ErrMalformed = errors.New("malformed message")

// Message is what the instance reads from a received message.
type Message struct {
	From        store.Address
	To, Cc      []store.Address
	ReplyTo     string
	Subject     string
	MessageID   string
	InReplyTo   string
	References  []string
	Text        string
	HTML        bool
	Links       []store.Link
	Codes       []string
	Attachments []store.Attachment
	HiddenText  bool
	Truncated   bool

	// Removed is how many characters that a person does not see went from
	// what the message shows: its text, its subject and the names in it.
	Removed int

	// HiddenPossible says that a style sheet hides text in a way the
	// reader does not follow, and MisleadingLink that a link shows the
	// address of one site and goes to another.
	HiddenPossible bool
	MisleadingLink bool
	Automatic      bool

	// Bulk says that it went to a list or to many, Notice that it reads
	// like one of a mail system, and Account what it lets who opens it do
	// with an account, or "".
	Bulk    bool
	Notice  bool
	Account string

	// Named has the sites that the misleading links name, also those of
	// links that Links has no room for.
	Named []string

	// Files has the SHA-256 of each attachment that is not empty, in hex.
	Files []string
}

// Parse reads a message. It refuses one without exactly one author, which
// DMARC cannot check.
func Parse(r io.Reader) (Message, error) {
	e, err := read(r)
	if err != nil {
		return Message{}, err
	}
	return parse(e)
}

func parse(e *message.Entity) (Message, error) {
	var m Message
	h := mail.Header{Header: e.Header}
	if n := h.FieldsByKey("From").Len(); n != 1 {
		return m, fmt.Errorf("%w: %d From fields", ErrMalformed, n)
	}
	from, err := h.AddressList("From")
	if err != nil || len(from) != 1 || !strings.Contains(from[0].Address, "@") {
		return m, fmt.Errorf("%w: From does not name one address", ErrMalformed)
	}
	m.From = m.address(from[0])
	m.To, m.Cc = m.addresses(h, "To"), m.addresses(h, "Cc")
	if to := m.addresses(h, "Reply-To"); len(to) > 0 {
		m.ReplyTo = to[0].Address
	}
	subject, _ := h.Subject()
	m.Subject = m.sweep(line(subject))
	m.MessageID, _ = h.MessageID()
	if ids, _ := h.MsgIDList("In-Reply-To"); len(ids) > 0 {
		m.InReplyTo = ids[0]
	}
	m.References, _ = h.MsgIDList("References")
	if n := len(m.References); n > maxReferences {
		m.References = m.References[n-maxReferences:]
	}
	m.Automatic, m.Bulk = automatic(h), bulk(h)
	if err := m.body(e); err != nil {
		return m, err
	}
	m.Notice, m.Account = notice(m), account(m)
	return m, nil
}

// Recipients answers the addresses a message names in Delivered-To, To
// and Cc.
func Recipients(r io.Reader) ([]string, error) {
	e, err := read(r)
	if err != nil {
		return nil, err
	}
	h := mail.Header{Header: e.Header}
	var m Message
	var out []string
	for _, key := range []string{"Delivered-To", "To", "Cc"} {
		for _, a := range m.addresses(h, key) {
			out = append(out, a.Address)
		}
	}
	return out, nil
}

// cut leaves the addresses of misleading links that Links has no room for
// out of a text and of what else the message shows, since nothing else
// would say where they go.
func (m *Message) cut(text string, extra []string) string {
	clean := func(s string) string { return link.Cut(s, link.With("[link left out]"), extra...) }
	m.Subject, m.From.Name = clean(m.Subject), clean(m.From.Name)
	for _, list := range [][]store.Address{m.To, m.Cc} {
		for i := range list {
			list[i].Name = clean(list[i].Name)
		}
	}
	return clean(text)
}

func automatic(h mail.Header) bool {
	if v := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted"))); v != "" && v != "no" {
		return true
	}
	return bulk(h) || strings.TrimSpace(h.Get("Return-Path")) == "<>"
}

func (m *Message) body(e *message.Entity) error {
	var plain, rich strings.Builder
	start := bufio.NewReaderSize(nil, maxSniffed)
	err := walk(e, func(p part) error {
		switch {
		case p.attachment:
			start.Reset(p.body)
			first, _ := start.Peek(maxSniffed)
			f := store.Attachment{Index: p.index, Filename: p.filename, ContentType: p.contentType, DetectedType: detected(p.contentType, first)}
			hash := sha256.New()
			n, err := io.Copy(hash, start)
			if err != nil {
				return err
			}
			if n > 0 {
				m.Files = append(m.Files, hex.EncodeToString(hash.Sum(nil)))
			}
			f.Size = int(n)
			m.Attachments = append(m.Attachments, f)
			m.sweep(p.name)
			return nil
		case p.contentType == "text/html":
			m.HTML = true
			return m.read(&rich, p.body)
		default:
			return m.read(&plain, p.body)
		}
	})
	if err != nil {
		return err
	}
	text := strings.TrimSpace(plain.String())
	var extra []string
	if m.HTML {
		page := fromHTML(rich.String(), m.Subject)
		m.Links, m.HiddenText, m.Truncated = page.links, m.HiddenText || page.hidden, m.Truncated || page.cut
		m.HiddenPossible, m.MisleadingLink, m.Named = page.veiled, len(page.named) > 0, page.named
		if extra = page.extra; page.text != "" {
			text = page.text
		}
	}
	text = m.sweep(visible(text))
	if len(extra) > 0 {
		text = m.cut(text, extra)
	}
	m.Links, _ = mergeLinks(m.Links, slices.DeleteFunc(textLinks(text), func(written store.Link) bool {
		return slices.ContainsFunc(m.Links, func(l store.Link) bool { return l.Names != "" && strings.Contains(l.Text, written.URL) })
	}))
	m.Codes = Codes(m.Subject, text)
	if len(text) > maxTextBytes {
		text, m.Truncated = strings.ToValidUTF8(text[:maxTextBytes], ""), true
	}
	m.Text = text
	return nil
}

// sweep takes a text that the message shows, and notes what went from it.
func (m *Message) sweep(w swept) string {
	m.Removed += w.removed
	m.HiddenText = m.HiddenText || w.smuggled
	return w.text
}

func (m *Message) read(b *strings.Builder, r io.Reader) error {
	left := max(maxBodyBytes-b.Len(), 0)
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	raw, err := io.ReadAll(io.LimitReader(r, int64(left)+1))
	if err != nil {
		return err
	}
	if len(raw) > left {
		raw, m.Truncated = raw[:left], true
	}
	b.WriteString(strings.ReplaceAll(strings.ToValidUTF8(string(raw), replacement), "\r\n", "\n"))
	return nil
}

func read(r io.Reader) (*message.Entity, error) {
	e, err := message.ReadWithOptions(r, &message.ReadOptions{MaxHeaderBytes: 256 << 10})
	if err != nil && !readable(err) {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if e.Header.Len() > maxFields {
		return nil, fmt.Errorf("%w: more than %d header fields", ErrMalformed, maxFields)
	}
	for f := e.Header.FieldsByKey("DKIM-Signature"); f.Next(); {
		if len(f.Value()) > maxSignature {
			return nil, fmt.Errorf("%w: a DKIM signature of more than %d KB", ErrMalformed, maxSignature>>10)
		}
	}
	return e, nil
}

func readable(err error) bool {
	return message.IsUnknownCharset(err) || message.IsUnknownEncoding(err)
}

type part struct {
	index       int
	attachment  bool
	contentType string
	filename    string
	name        swept
	decoded     bool
	body        io.Reader
}

// walk visits the parts that hold content, in order, numbering the
// attachments from 0.
func walk(e *message.Entity, visit func(part) error) error {
	parts, attachments := 0, 0
	var step func(e *message.Entity, depth int) error
	step = func(e *message.Entity, depth int) error {
		if mr := e.MultipartReader(); mr != nil {
			if depth == maxDepth {
				return fmt.Errorf("%w: parts nested deeper than %d", ErrMalformed, maxDepth)
			}
			for {
				p, err := mr.NextPart()
				if errors.Is(err, io.EOF) {
					return nil
				}
				if err != nil && !readable(err) {
					return fmt.Errorf("%w: %w", ErrMalformed, err)
				}
				if err := step(p, depth+1); err != nil {
					return err
				}
			}
		}
		if parts++; parts > maxParts {
			return fmt.Errorf("%w: more than %d parts", ErrMalformed, maxParts)
		}
		p := describe(e)
		if p.attachment {
			p.index = attachments
			attachments++
		}
		if err := visit(p); err != nil {
			return fmt.Errorf("%w: %w", ErrMalformed, err)
		}
		return nil
	}
	return step(e, 0)
}

func describe(e *message.Entity) part {
	t, params, err := e.Header.ContentType()
	if err != nil || t == "" {
		t = "text/plain"
	}
	disposition, _, _ := e.Header.ContentDisposition()
	name, _ := (&mail.AttachmentHeader{Header: e.Header}).Filename()
	if name == "" {
		name = params["name"]
	}
	p := part{contentType: t, name: line(name), body: e.Body, decoded: strings.HasPrefix(t, "text/") && params["charset"] != ""}
	p.attachment = disposition == "attachment" || name != "" || (t != "text/plain" && t != "text/html")
	if p.attachment {
		p.filename = filename(p.name.text, t)
	}
	return p
}

func filename(name, contentType string) string {
	name = path.Base(strings.ReplaceAll(Line(name), "\\", "/"))
	if name != "." && name != "/" && name != ".." {
		return clip(name, 200)
	}
	if contentType == "message/rfc822" {
		return "message.eml"
	}
	if ext, _ := mime.ExtensionsByType(contentType); len(ext) > 0 {
		return "attachment" + ext[0]
	}
	return "attachment"
}

var errFound = errors.New("found")

// Attachment writes the attachment with an index to w, after calling
// start with what the message says about it.
func Attachment(r io.Reader, index int, w io.Writer, start func(store.Attachment)) error {
	return pick(r, index, func(p part) error {
		start(store.Attachment{Index: p.index, Filename: p.filename, ContentType: p.contentType})
		_, err := io.Copy(w, p.body)
		return err
	})
}

// pick visits the attachment with an index.
func pick(r io.Reader, index int, visit func(part) error) error {
	e, err := read(r)
	if err != nil {
		return err
	}
	err = walk(e, func(p part) error {
		if !p.attachment || p.index != index {
			return nil
		}
		if err := visit(p); err != nil {
			return err
		}
		return errFound
	})
	if errors.Is(err, errFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return store.ErrNotFound
}

// HTML answers the HTML part of a message, up to 2 MiB, as the sender
// wrote it.
func HTML(r io.Reader) (string, error) {
	e, err := read(r)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = walk(e, func(p part) error {
		if p.attachment || p.contentType != "text/html" {
			return nil
		}
		return new(Message).read(&b, p.body)
	})
	return b.String(), err
}

// address answers a with its domain as DNS knows it, so one that only
// looks like another reads differently.
func (m *Message) address(a *mail.Address) store.Address {
	out := strings.ToLower(m.sweep(line(a.Address)))
	if at := strings.LastIndexByte(out, '@'); at >= 0 {
		if domain, err := idna.Lookup.ToASCII(out[at+1:]); err == nil {
			out = out[:at+1] + domain
		}
	}
	return store.Address{Name: clip(m.sweep(line(a.Name)), 200), Address: out}
}

func (m *Message) addresses(h mail.Header, key string) []store.Address {
	list, _ := h.AddressList(key)
	out := []store.Address{}
	for _, a := range list {
		if len(out) == maxRecipients {
			break
		}
		out = append(out, m.address(a))
	}
	return out
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
