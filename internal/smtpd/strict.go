package smtpd

import (
	"errors"
	"io"

	"github.com/emersion/go-smtp"
)

// errBare refuses a line that ends in a CR or an LF alone. Some servers take
// one for the end of a line and others do not, so that a message with one
// can hide a second message from the server that passes it on.
var errBare = &smtp.SMTPError{Code: 554, EnhancedCode: smtp.EnhancedCode{5, 5, 2}, Message: "A line of the message ends in a bare CR or LF. End each one in CR LF"}

type strict struct {
	r    io.Reader
	last byte
}

func (s *strict) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	for _, c := range p[:n] {
		if (c == '\n') != (s.last == '\r') {
			return 0, errBare
		}
		s.last = c
	}
	if errors.Is(err, io.EOF) && s.last == '\r' {
		return 0, errBare
	}
	return n, err
}
