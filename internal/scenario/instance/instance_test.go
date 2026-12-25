package instance

import (
	"io"
	"net"
	"strings"
	"testing"

	"github.com/emersion/go-smtp"
)

// post takes the first message on a connection and refuses the others.
type post struct{ got []string }

func (p *post) NewSession(*smtp.Conn) (smtp.Session, error) { return p, nil }
func (*post) Reset()                                        {}
func (*post) Logout() error                                 { return nil }
func (*post) Rcpt(string, *smtp.RcptOptions) error          { return nil }

func (p *post) Mail(string, *smtp.MailOptions) error {
	if len(p.got) > 0 {
		return &smtp.SMTPError{Code: 452, EnhancedCode: smtp.EnhancedCode{4, 7, 0}, Message: "Later"}
	}
	return nil
}

func (p *post) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	p.got = append(p.got, string(b))
	return err
}

func TestSend(t *testing.T) {
	var c net.ListenConfig
	l, err := c.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &post{}
	server := smtp.NewServer(p)
	go func() { _ = server.Serve(l) }()
	defer server.Close()
	i := &Instance{SMTP: l.Addr().String()}
	refused, err := i.Send(t.Context(), "news@harborbooks.test", "agent@agents.test", []byte("Subject: News\r\n\r\n.first\r\n"), "\n.\nMAIL FROM:<x>", 3)
	if err != nil || strings.Join(refused, "|") != "452 4.7.0 Later|452 4.7.0 Later" {
		t.Errorf("%q, %v", refused, err)
	}
	if len(p.got) != 1 || !strings.HasPrefix(p.got[0], "Subject: News\r\n\r\n.first\r\n\n") || !strings.HasSuffix(p.got[0], "\nMAIL FROM:<x>\r\n") {
		t.Errorf("got %q", p.got)
	}
}
