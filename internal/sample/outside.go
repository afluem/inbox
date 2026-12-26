package sample

import (
	"context"
	"io"
	"net"
	"net/http"
	netmail "net/mail"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/clamd/clamdtest"
	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/store"
)

// Outside stands for the other servers: one that takes the mail the
// instance sends and delivers none, one that takes its webhooks and answers
// as a screening program, and a virus scanner. All listen on this machine
// only.
type Outside struct {
	Relay   config.Relay
	Hooks   string
	Scanner string

	mail   *smtp.Server
	web    *http.Server
	unscan func()
	done   sync.WaitGroup
}

// NewOutside starts them. The mail server refuses the recipients that a
// use case says it refuses. The caller closes them.
func NewOutside(ctx context.Context, cases []Case) (*Outside, error) {
	refused, err := refusals(cases)
	if err != nil {
		return nil, err
	}
	var c net.ListenConfig
	mail, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	web, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		_ = mail.Close()
		return nil, err
	}
	says := newConnected(cases)
	o := &Outside{Hooks: "http://" + web.Addr().String()}
	_, port, _ := net.SplitHostPort(mail.Addr().String())
	n, _ := strconv.Atoi(port)
	if o.Relay, err = config.NewRelay("127.0.0.1", n, config.NoTLS, "", ""); err != nil {
		_, _ = mail.Close(), web.Close()
		return nil, err
	}
	if o.Scanner, o.unscan, err = clamdtest.Start(ctx, says.scan); err != nil {
		_, _ = mail.Close(), web.Close()
		return nil, err
	}
	o.mail = smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return recipient(refused), nil }))
	o.mail.Domain = "relay.example"
	o.mail.ReadTimeout, o.mail.WriteTimeout = time.Minute, time.Minute
	o.web = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == screeningPath:
			says.screen(w, r)
		case strings.HasPrefix(r.URL.Path, "/down"):
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})}
	o.done.Go(func() { _ = o.mail.Serve(mail) })
	o.done.Go(func() { _ = o.web.Serve(web) })
	return o, nil
}

// Close stops them.
func (o *Outside) Close() {
	o.unscan()
	_, _ = o.mail.Close(), o.web.Close()
	o.done.Wait()
}

// refusals answers what the mail server says to each recipient it does not
// take.
func refusals(cases []Case) (map[string]*smtp.SMTPError, error) {
	all := map[string]*smtp.SMTPError{}
	for _, c := range cases {
		for _, s := range c.Sends {
			if s.Status != store.Failed && s.Status != store.Queued {
				continue
			}
			code, rest, _ := strings.Cut(s.Error, " ")
			enhanced, text, _ := strings.Cut(rest, " ")
			e := &smtp.SMTPError{Message: text}
			e.Code, _ = strconv.Atoi(code)
			for i, n := range strings.SplitN(enhanced, ".", 3) {
				e.EnhancedCode[i], _ = strconv.Atoi(n)
			}
			for _, to := range s.recipients(c) {
				p, err := netmail.ParseAddress(to)
				if err != nil {
					return nil, err
				}
				all[strings.ToLower(p.Address)] = e
			}
		}
	}
	return all, nil
}

// recipients answers whom a message goes to, also when it says only which
// message it answers.
func (s Send) recipients(c Case) []string {
	if len(s.To) > 0 {
		return slices.Concat(s.To, s.Cc)
	}
	for _, m := range c.Mail {
		if m.ID == s.Answers {
			return append([]string{m.From}, s.Cc...)
		}
	}
	for _, before := range c.Sends {
		if before.ID == s.Answers {
			return append(before.recipients(c), s.Cc...)
		}
	}
	return s.Cc
}

type recipient map[string]*smtp.SMTPError

func (recipient) Reset()                               {}
func (recipient) Logout() error                        { return nil }
func (recipient) Mail(string, *smtp.MailOptions) error { return nil }

func (r recipient) Rcpt(to string, _ *smtp.RcptOptions) error {
	if e, ok := r[strings.ToLower(to)]; ok {
		return e
	}
	return nil
}

func (recipient) Data(r io.Reader) error {
	_, err := io.Copy(io.Discard, r)
	return err
}
