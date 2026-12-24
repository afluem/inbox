// Package transport hands messages to the next server: an SMTP relay, or
// the servers of the recipients.
package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/afluem/carrier"

	"github.com/afluem/inbox/internal/config"
)

const (
	dialTimeout  = 15 * time.Second
	checkTimeout = 30 * time.Second
	sendTimeout  = 5 * time.Minute
)

// ErrLogin is in the error of a relay that refuses the user name or the
// password.
var ErrLogin = errors.New("it refused the user name or the password")

// enhanced is the status code a reply may start with (RFC 3463).
var enhanced = regexp.MustCompile(`^[245]\.\d{1,3}\.\d{1,3} `)

// Result is what became of the recipients of a message so far. It holds
// also next to an error, which is then about the others.
type Result struct {
	// Done are the recipients that need no other attempt, taken or refused.
	Done []string
	// Refused is the answer about each refused recipient.
	Refused []string
	// Answers are the same answers in their parts.
	Answers []Answer
	// Reply is what a server said when it took the message.
	Reply string
}

// Answer is what a server said about a message, or about one recipient:
// the reply code, the enhanced status code (RFC 3463) when it gave one,
// and its text.
type Answer struct {
	Recipient string
	Code      int
	Enhanced  string
	Text      string
}

// String answers the codes and the text as the server sent them.
func (a Answer) String() string {
	if a.Code == 0 {
		return a.Text
	}
	return strings.Join(strings.Fields(fmt.Sprintf("%d %s %s", a.Code, a.Enhanced, a.Text)), " ")
}

// Answered answers what a server said in an error of Send, and false for
// an error that holds no reply, such as a connection that failed.
func Answered(err error) (Answer, bool) {
	var reply *smtp.SMTPError
	if errors.As(err, &reply) {
		a := Answer{Code: reply.Code, Text: reply.Message}
		if e := reply.EnhancedCode; e[0] > 0 {
			a.Enhanced = fmt.Sprintf("%d.%d.%d", e[0], e[1], e[2])
		}
		return a, true
	}
	var failure *carrier.Error
	if errors.As(err, &failure) && failure.Reply.Code != 0 {
		return Answer{Code: failure.Reply.Code, Enhanced: failure.Reply.Enhanced, Text: failure.Reply.Text}, true
	}
	return Answer{}, false
}

// Send hands a message to the relay. An error that holds an
// *smtp.SMTPError with a code from 500 is final.
func Send(ctx context.Context, r config.Relay, hello, from string, to []string, raw io.Reader) (res Result, err error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	c, end, err := login(ctx, r, hello)
	if err != nil {
		return res, err
	}
	defer end()
	if err := c.Mail(from, nil); err != nil {
		return res, err
	}
	var last error
	for _, address := range to {
		err := c.Rcpt(address, nil)
		if a, ok := Answered(err); ok {
			a.Recipient, last = address, err
			res.Refused, res.Answers = append(res.Refused, address+": "+a.String()), append(res.Answers, a)
			continue
		}
		if err != nil {
			return Result{}, err
		}
	}
	if len(res.Refused) == len(to) {
		return Result{}, last
	}
	d, err := c.Data()
	if err != nil {
		return Result{}, err
	}
	if _, err := io.Copy(d, raw); err != nil {
		return Result{}, err
	}
	answer, err := d.CloseWithResponse()
	if err != nil {
		return Result{}, err
	}
	res.Done, res.Reply = to, enhanced.ReplaceAllString(answer.StatusText, "")
	_ = c.Quit()
	return res, nil
}

// Check connects to the relay and logs in, and sends nothing.
func Check(ctx context.Context, r config.Relay, hello string) error {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	c, end, err := login(ctx, r, hello)
	if err != nil {
		return err
	}
	defer end()
	_ = c.Quit()
	return nil
}

func login(ctx context.Context, r config.Relay, hello string) (*smtp.Client, func(), error) {
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", r.Addr)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	fail := func(err error) (*smtp.Client, func(), error) {
		stop()
		_ = conn.Close()
		return nil, nil, err
	}
	c, err := open(ctx, conn, r)
	if err != nil {
		return fail(err)
	}
	if err := c.Hello(hello); err != nil {
		return fail(err)
	}
	if r.Username != "" {
		if err := c.Auth(credentials(c, r)); err != nil {
			var reply *smtp.SMTPError
			if errors.As(err, &reply) {
				return fail(fmt.Errorf("%w: %d %s", ErrLogin, reply.Code, reply.Message))
			}
			return fail(err)
		}
	}
	return c, func() { stop(); _ = c.Close() }, nil
}

// credentials answers the mechanism the relay offers: some know only
// LOGIN.
func credentials(c *smtp.Client, r config.Relay) sasl.Client {
	if !c.SupportsAuth(sasl.Plain) && c.SupportsAuth(sasl.Login) {
		return sasl.NewLoginClient(r.Username, r.Password)
	}
	return sasl.NewPlainClient("", r.Username, r.Password)
}

func open(ctx context.Context, conn net.Conn, r config.Relay) (*smtp.Client, error) {
	switch {
	case r.Implicit:
		t := tls.Client(conn, r.TLS())
		if err := t.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		return smtp.NewClient(t), nil
	case r.Plain:
		if r.Username != "" && !config.Loopback(r.Host) {
			return nil, errors.New("tls=off with a password is only for a relay on this machine")
		}
		return smtp.NewClient(conn), nil
	default:
		return smtp.NewClientStartTLS(conn, r.TLS())
	}
}
