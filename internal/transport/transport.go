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
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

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
	// Reply is what a server said when it took the message.
	Reply string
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
		var reply *smtp.SMTPError
		if errors.As(err, &reply) {
			res.Refused, last = append(res.Refused, fmt.Sprintf("%s: %d %s", address, reply.Code, reply.Message)), err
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
