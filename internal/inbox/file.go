package inbox

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/redact"
	"github.com/afluem/inbox/internal/store"
)

// maxMasked is the longest file the instance masks.
const maxMasked = 5 << 20

var (
	plainTypes = []string{
		"text/plain", "text/csv", "text/tab-separated-values", "text/markdown", "text/x-markdown", "text/x-log", "text/xml", "text/yaml", "text/x-yaml", "text/json", "text/calendar", "text/vcard", "text/x-vcard",
		"application/json", "application/xml", "application/yaml", "application/x-yaml", "application/x-ndjson", "application/csv",
	}
	plainEnds   = []string{".txt", ".csv", ".tsv", ".md", ".log", ".json", ".xml", ".yaml", ".yml", ".ics", ".vcf"}
	foldedTypes = []string{"text/vcard", "text/x-vcard"}
	unfold      = strings.NewReplacer("\r\n ", "", "\r\n\t", "", "\n ", "", "\n\t", "")
)

// maskable reports whether the instance can mask a file: one it turns into
// text, or one of plain text, by its type or, without one, by its name.
func maskable(f store.Attachment) bool {
	kind := strings.ToLower(f.ContentType)
	switch {
	case f.Size > maxMasked:
		return false
	case mail.Converts(f):
		return true
	case f.DetectedType != "":
		return false
	}
	return slices.Contains(plainTypes, kind) || (kind == "application/octet-stream" && slices.Contains(plainEnds, strings.ToLower(path.Ext(f.Filename))))
}

// File is an attachment as who asked for it may have it. Its reader has
// to close it. HiddenText and Removed say what went from a file that the
// instance turned into text: text that a person would not see, and how many
// characters that show nothing.
type File struct {
	store.Attachment

	HiddenText bool
	Removed    int

	index int
	raw   io.ReadCloser
	text  *string
}

// Close ends the reading of the file.
func (f File) Close() error {
	if f.raw == nil {
		return nil
	}
	return f.raw.Close()
}

// Copy writes the bytes of the file to w.
func (f File) Copy(w io.Writer) error {
	if f.text != nil {
		_, err := io.WriteString(w, *f.text)
		return err
	}
	return mail.Attachment(f.raw, f.index, w, func(store.Attachment) {})
}

// File answers an attachment of a message. A person and an API key with
// manage access get it as it came. For any other caller a page, an attached
// message and a calendar become text, and a drawing with code is withheld.
// In an inbox that masks its mail they get text masked, and any other file
// only when a person lets agents have those of the inbox as they came.
func (s *Service) File(ctx context.Context, a Actor, ref string, index int) (File, error) {
	m, err := s.get(ctx, s.DB.Read(), a, ref)
	if err != nil {
		return File{}, err
	}
	if err := s.expose(ctx, a, &m); err != nil {
		return File{}, err
	}
	shown := m
	if err := s.mask(ctx, a, true, &shown); err != nil {
		return File{}, err
	}
	if index < 0 || index >= len(m.Attachments) {
		return File{}, missing("attachment")
	}
	f := File{Attachment: shown.Attachments[index], index: index}
	if f.Withheld {
		return File{}, s.withheld(a, shown, f.Filename)
	}
	if a.masked() {
		o, err := s.attached(ctx, m, index)
		switch {
		case err != nil:
			return File{}, err
		case o.Refused != "":
			return File{}, refuse(http.StatusForbidden, "file_withheld", "%s %s, so only a person can open it, at %s", f.Filename, o.Refused, s.page(m))
		case o.Read:
			return f.as(coverOf(m), o, s.page(m)), nil
		}
		f.ContentType = o.Type
	}
	if f.raw, err = s.Blobs.Get(m.ID); err != nil {
		return File{}, err
	}
	if !a.masked() || m.Masks.Empty() || !maskable(m.Attachments[index]) {
		return f, nil
	}
	text, ok, err := s.maskedFile(ctx, m, f)
	switch {
	case err != nil:
	case ok:
		f.text = &text
		return f, nil
	case m.Masks.UnmaskedFiles:
		if err = f.raw.Close(); err == nil {
			f.raw, err = s.Blobs.Get(m.ID)
		}
		if err == nil {
			return f, nil
		}
	default:
		err = s.withheld(a, shown, f.Filename)
	}
	_ = f.raw.Close()
	return File{}, err
}

// as answers the file as the text the instance read from it, masked. The
// codes in it are masked like those of a sender nobody verified.
func (f File) as(c *cover, o mail.Attached, page string) File {
	if c.masker.Has(redact.Code) {
		c.codes = append(slices.Clone(c.codes), o.Codes...)
	}
	text := "[" + o.Note + " A person can open the file as it came at " + page + "]\n\n" + c.text(o.Text)
	f.text, f.ContentType, f.Size, f.HiddenText, f.Removed = &text, "text/plain; charset=utf-8", len(text), o.HiddenText, o.Removed
	return f
}

// attached reads an attachment of a kind that can hide text, a few at a time.
func (s *Service) attached(ctx context.Context, m store.Message, index int) (mail.Attached, error) {
	done, err := take(ctx, s.parsing)
	if err != nil {
		return mail.Attached{}, err
	}
	defer done()
	raw, err := s.Blobs.Get(m.ID)
	if err != nil {
		return mail.Attached{}, err
	}
	defer raw.Close()
	return mail.Open(raw, index)
}

func (s *Service) withheld(a Actor, m store.Message, name string) error {
	return refuse(http.StatusForbidden, "file_withheld", "this inbox masks parts of its mail for %s and cannot mask %s, so only a person can open it, at %s", a.Name, name, s.page(m))
}

// maskedFile answers the text of a file, masked, and false for one that
// is no text after all. It reads a few at a time, since each is in memory
// whole.
func (s *Service) maskedFile(ctx context.Context, m store.Message, f File) (string, bool, error) {
	done, err := take(ctx, s.parsing)
	if err != nil {
		return "", false, err
	}
	defer done()
	var b bytes.Buffer
	if err := f.Copy(&b); err != nil {
		return "", false, err
	}
	if b.Len() > maxMasked || !utf8.Valid(b.Bytes()) || bytes.IndexByte(b.Bytes(), 0) >= 0 {
		return "", false, nil
	}
	text := b.String()
	if slices.Contains(foldedTypes, strings.ToLower(f.ContentType)) {
		text = unfold.Replace(text)
	}
	return coverOf(m).text(text), true, nil
}
