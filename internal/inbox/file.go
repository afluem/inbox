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
	foldedTypes = []string{"text/calendar", "text/vcard", "text/x-vcard"}
	unfold      = strings.NewReplacer("\r\n ", "", "\r\n\t", "", "\n ", "", "\n\t", "")
)

// maskable reports whether the instance can mask a file: one of plain
// text, by its type or, without one, by its name. HTML and messages are
// none, since their text is written in other ways too.
func maskable(f store.Attachment) bool {
	kind := strings.ToLower(f.ContentType)
	if f.Size > maxMasked {
		return false
	}
	return slices.Contains(plainTypes, kind) || (kind == "application/octet-stream" && slices.Contains(plainEnds, strings.ToLower(path.Ext(f.Filename))))
}

// File is an attachment as who asked for it may have it. Its reader has
// to close it.
type File struct {
	store.Attachment

	index int
	raw   io.ReadCloser
	text  *string
}

// Close ends the reading of the file.
func (f File) Close() error { return f.raw.Close() }

// Copy writes the bytes of the file to w.
func (f File) Copy(w io.Writer) error {
	if f.text != nil {
		_, err := io.WriteString(w, *f.text)
		return err
	}
	return mail.Attachment(f.raw, f.index, w, func(store.Attachment) {})
}

// File answers an attachment of a message. Who reads the message masked
// gets a file of plain text masked, and any other file only when a person
// lets agents have those of the inbox as they came.
func (s *Service) File(ctx context.Context, a Actor, ref string, index int) (File, error) {
	m, err := s.get(ctx, s.DB.Read(), a, ref)
	if err != nil {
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
