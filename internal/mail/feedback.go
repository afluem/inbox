package mail

import (
	"bufio"
	"io"
	"net/textproto"
	"strings"

	"github.com/emersion/go-message/mail"
)

const maxReport = 64 << 10

// Feedback is a report that somebody complained about a message (RFC
// 5965): what kind it is, who sent it on, the recipients it names and the
// Message-ID of the message it is about.
type Feedback struct {
	Type       string
	Reporter   string
	Recipients []string
	MessageID  string
}

// ParseFeedback answers the complaint in a received message, or nil when
// it is no such report or a part that a report needs is missing.
func ParseFeedback(r io.Reader) *Feedback {
	e, err := read(r)
	if err != nil {
		return nil
	}
	if kind, _, _ := e.Header.ContentType(); !strings.EqualFold(kind, "multipart/report") {
		return nil
	}
	parts := e.MultipartReader()
	if parts == nil {
		return nil
	}
	var f Feedback
	for range maxDepth {
		p, err := parts.NextPart()
		if err != nil && !readable(err) || p == nil {
			break
		}
		kind, _, _ := p.Header.ContentType()
		switch strings.ToLower(kind) {
		case "message/feedback-report":
			fields, _ := textproto.NewReader(bufio.NewReader(io.LimitReader(p.Body, maxReport))).ReadMIMEHeader()
			f.Type, f.Reporter = strings.ToLower(strings.TrimSpace(fields.Get("Feedback-Type"))), fields.Get("User-Agent")
			for _, to := range fields.Values("Original-Rcpt-To") {
				f.Recipients = append(f.Recipients, strings.Trim(to, "<> \t"))
			}
		case "message/rfc822", "message/rfc822-headers", "text/rfc822-headers":
			if about, err := read(p.Body); err == nil {
				h := mail.Header{Header: about.Header}
				f.MessageID, _ = h.MessageID()
			}
		}
	}
	if f.Type == "" || f.MessageID == "" {
		return nil
	}
	return &f
}
