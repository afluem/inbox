package mail

import (
	"bytes"
	"cmp"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/afluem/inbox/internal/store"
)

const (
	typeHTML     = "text/html"
	typeSVG      = "image/svg+xml"
	typeMessage  = "message/rfc822"
	typeCalendar = "text/calendar"

	// maxSniffed is how much of a file tells what it is.
	maxSniffed = 16 << 10
)

var (
	// spellings are other names of a type that a file may have.
	spellings = map[string]string{
		"application/xhtml+xml": typeHTML, "text/x-html": typeHTML, "image/svg": typeSVG, "image/svg-xml": typeSVG, "message/global": typeMessage,
		"application/ics": typeCalendar, "text/x-vcalendar": typeCalendar, "application/x-pdf": "application/pdf",
		"image/jpg": "image/jpeg", "image/pjpeg": "image/jpeg", "image/x-png": "image/png", "image/x-ms-bmp": "image/bmp",
		"application/x-gzip": "application/gzip", "application/x-zip-compressed": "application/zip",
	}
	endings = map[string]string{
		".html": typeHTML, ".htm": typeHTML, ".xhtml": typeHTML, ".xht": typeHTML, ".shtml": typeHTML, ".hta": typeHTML, ".svg": typeSVG, ".svgz": typeSVG,
		".eml": typeMessage, ".mht": typeMessage, ".mhtml": typeMessage, ".ics": typeCalendar, ".ical": typeCalendar, ".ifb": typeCalendar, ".vcs": typeCalendar,
	}
	// starters are the elements that a page without <html> starts with.
	starters = strings.Fields("html head body title meta style script iframe div span p a b br h1 font table center")
	archives = []string{"application/zip", "application/gzip", "application/x-rar-compressed"}
)

func spelled(kind string) string {
	kind = strings.ToLower(kind)
	if other, ok := spellings[kind]; ok {
		return other
	}
	return kind
}

// sniff answers the type that the first bytes of a file have a sign of, or
// "" for a file without one, such as plain text.
func sniff(start []byte) string {
	kind, _, _ := strings.Cut(http.DetectContentType(start), ";")
	kind = spelled(kind)
	if strings.HasPrefix(kind, "image/") && (kind != "image/bmp" || bytes.IndexByte(start, 0) >= 0) || kind == "application/pdf" || slices.Contains(archives, kind) {
		return kind
	}
	text := strings.TrimLeftFunc(decode(start), func(c rune) bool { return blankRune(c) || unseen(c) })
	const calendar = "BEGIN:VCALENDAR"
	switch {
	case len(text) >= len(calendar) && strings.EqualFold(text[:len(calendar)], calendar):
		return typeCalendar
	case strings.HasPrefix(text, "<"):
		return root(text)
	}
	return ""
}

// root answers the type of a file in tags by its first element. In XML only
// the element of a whole page makes it HTML.
func root(text string) string {
	xml := strings.HasPrefix(text, "<?xml")
	z := html.NewTokenizer(strings.NewReader(text))
	for {
		switch z.Next() {
		case html.CommentToken:
			continue
		case html.TextToken:
			if strings.TrimLeftFunc(string(z.Raw()), blankRune) == "" {
				continue
			}
		case html.DoctypeToken:
			switch name := strings.ToLower(string(z.Text())); {
			case strings.HasPrefix(name, "svg"):
				return typeSVG
			case strings.HasPrefix(name, "html"):
				return typeHTML
			}
			continue
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, _ := z.TagName()
			name := string(tag[bytes.LastIndexByte(tag, ':')+1:])
			switch {
			case name == "svg":
				return typeSVG
			case name == "html" || !xml && slices.Contains(starters, name):
				return typeHTML
			}
		}
		return ""
	}
}

// detected answers the type of a file by its first bytes when it is another
// one than the sender gave. An archive says so only under the name of
// something else, since many kinds of document are one.
func detected(declared string, start []byte) string {
	found, declared := sniff(start), spelled(declared)
	if found == declared || slices.Contains(archives, found) && !strings.HasPrefix(declared, "text/") && !strings.HasPrefix(declared, "image/") && declared != "application/pdf" {
		return ""
	}
	return found
}

// kindOf answers what a file is for the reader: what its first bytes say,
// or else its type or its name when either says that it is a page, a
// message, a calendar or a drawing.
func kindOf(f store.Attachment, found string) string {
	declared, ending := spelled(f.ContentType), endings[strings.ToLower(path.Ext(f.Filename))]
	for _, kind := range []string{typeSVG, typeHTML, typeMessage, typeCalendar} {
		signed := found != "" && found != typeHTML && found != typeCalendar && kind != typeSVG
		if found == kind || !signed && (declared == kind || ending == kind) {
			return kind
		}
	}
	return cmp.Or(found, declared)
}

// Converts reports whether the reader turns a file into text for who does
// not get it as it came: a page, a message or a calendar.
func Converts(f store.Attachment) bool {
	return slices.Contains([]string{typeHTML, typeMessage, typeCalendar}, kindOf(f, spelled(f.DetectedType)))
}

// decode answers bytes as UTF-8. Without a type that names the characters,
// it looks for the sign or the tag that says which they are, as a browser
// does.
func decode(raw []byte) string {
	if e, name, _ := charset.DetermineEncoding(raw, ""); !utf8.Valid(raw) || name == "iso-2022-jp" {
		if out, err := e.NewDecoder().Bytes(raw); err == nil {
			raw = out
		}
	}
	return strings.ToValidUTF8(string(raw), replacement)
}

// whole reads a file as text, and answers false for one longer than what
// the reader takes.
func whole(p part) (string, bool, error) {
	raw, err := io.ReadAll(io.LimitReader(p.body, maxBodyBytes+1))
	if err != nil || len(raw) > maxBodyBytes {
		return "", false, err
	}
	text := strings.ToValidUTF8(string(raw), replacement)
	if !p.decoded {
		text = decode(raw)
	}
	return strings.TrimPrefix(text, string(rune(0xFEFF))), true, nil
}
