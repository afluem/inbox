// Package smtpd receives mail over SMTP for the inboxes of the instance.
package smtpd

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/mailauth"
)

const (
	maxConns      = 200
	maxPerNetwork = 10
	maxMessages   = 100
	maxUnknown    = 10
	handleTimeout = time.Minute
)

// New answers an SMTP server that takes mail for the inboxes of the
// service and nothing else.
func New(s *inbox.Service, tlsConfig *tls.Config, log *slog.Logger) *smtp.Server {
	b := &backend{service: s, log: log, limits: newLimits()}
	srv := smtp.NewServer(b)
	srv.Domain = s.Config.Hostname
	srv.TLSConfig = tlsConfig
	srv.MaxMessageBytes = s.Config.MaxMessageBytes
	srv.MaxRecipients = 100
	srv.MaxLineLength = 4096
	srv.ReadTimeout = 2 * time.Minute
	srv.WriteTimeout = time.Minute
	srv.EnableSMTPUTF8 = true
	srv.ErrorLog = quiet{log}
	return srv
}

type quiet struct{ log *slog.Logger }

func (q quiet) Printf(format string, v ...any) { q.log.Debug("smtp: " + fmt.Sprintf(format, v...)) }
func (q quiet) Println(v ...any)               { q.log.Debug("smtp: " + fmt.Sprint(v...)) }

type backend struct {
	service *inbox.Service
	log     *slog.Logger
	limits  limits
}

func (b *backend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	s := &session{backend: b, conn: c}
	if at, err := netip.ParseAddrPort(c.Conn().RemoteAddr().String()); err == nil {
		s.ip = at.Addr().Unmap()
	}
	return s, nil
}

type session struct {
	*backend
	conn     *smtp.Conn
	ip       netip.Addr
	from     string
	to       []string
	inboxes  []string
	messages int
	unknown  int
}

func (s *session) Reset()        { s.from, s.to, s.inboxes = "", nil, nil }
func (s *session) Logout() error { return nil }

// refuse answers a refusal, and counts it.
func (s *session) refuse(reply *smtp.SMTPError) error {
	s.service.Counts.Refused.Add(strconv.Itoa(reply.Code))
	return reply
}

func (s *session) Mail(from string, _ *smtp.MailOptions) error {
	if s.messages++; s.messages > maxMessages {
		return s.refuse(&smtp.SMTPError{Code: 421, EnhancedCode: smtp.EnhancedCode{4, 7, 0}, Message: "Too many messages on this connection"})
	}
	if s.counts() && !s.limits.sends(networkOf(s.ip), s.service.Now()) {
		return s.refuse(&smtp.SMTPError{Code: 452, EnhancedCode: smtp.EnhancedCode{4, 7, 0}, Message: "Too many messages from your network. Try again later"})
	}
	s.from = from
	return nil
}

// counts reports whether the limits of a network hold for who sends. A
// private address is one of a proxy, which stands for many senders, and on
// localhost everybody is the person who tries the instance.
func (s *session) counts() bool {
	return s.ip.IsValid() && !s.ip.IsPrivate() && (!s.ip.IsLoopback() || s.service.Config.Hostname != config.Local)
}

func (s *session) Rcpt(to string, _ *smtp.RcptOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), handleTimeout)
	defer cancel()
	if s.service.Expects(to) {
		s.to = append(s.to, to)
		return nil
	}
	i, err := s.service.Resolve(ctx, to)
	var refusal *inbox.Error
	if errors.As(err, &refusal) {
		if s.unknown++; s.unknown > maxUnknown {
			return s.refuse(&smtp.SMTPError{Code: 421, EnhancedCode: smtp.EnhancedCode{4, 7, 0}, Message: "Too many unknown recipients"})
		}
		return s.refuse(&smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "No such inbox here"})
	}
	if err != nil {
		return s.later(ctx, err)
	}
	if s.limits.inboxes.full(i.ID, s.service.Now()) {
		return s.refuse(&smtp.SMTPError{Code: 452, EnhancedCode: smtp.EnhancedCode{4, 2, 1}, Message: "This inbox received too many messages. Try again later"})
	}
	s.to = append(s.to, to)
	if !slices.Contains(s.inboxes, i.ID) {
		s.inboxes = append(s.inboxes, i.ID)
	}
	return nil
}

func (s *session) Data(r io.Reader) error {
	spool, err := s.service.Blobs.Spool(&strict{r: r})
	if err != nil {
		var reply *smtp.SMTPError
		if errors.As(err, &reply) {
			return s.refuse(reply)
		}
		return s.later(context.Background(), err)
	}
	defer spool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), handleTimeout)
	defer cancel()
	env := inbox.Envelope{Envelope: mailauth.Envelope{IP: s.ip, Helo: s.conn.Hostname(), From: s.from}, To: s.to}
	ids, err := s.service.Receive(ctx, env, spool)
	if len(ids) > 0 {
		for _, i := range s.inboxes {
			s.limits.inboxes.add(i, s.service.Now())
		}
	}
	if errors.Is(err, mail.ErrMalformed) {
		return s.refuse(&smtp.SMTPError{Code: 554, EnhancedCode: smtp.EnhancedCode{5, 6, 0}, Message: mail.Line(err.Error())})
	}
	if err != nil {
		return s.later(ctx, err)
	}
	return nil
}

func (s *session) later(ctx context.Context, err error) error {
	s.log.ErrorContext(ctx, "receiving mail", "error", err)
	return s.refuse(&smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 3, 0}, Message: "Try again later"})
}

// Limit answers a listener that holds at most 200 connections, and 10 of
// one address (one /64 network for IPv6), and closes the others.
func Limit(l net.Listener) net.Listener {
	return &limited{Listener: l, open: map[netip.Prefix]int{}}
}

type limited struct {
	net.Listener
	mu    sync.Mutex
	open  map[netip.Prefix]int
	total int
}

func network(a net.Addr) netip.Prefix {
	at, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Prefix{}
	}
	return networkOf(at.Addr().Unmap())
}

func networkOf(ip netip.Addr) netip.Prefix {
	bits := 32
	if ip.Is6() {
		bits = 64
	}
	p, _ := ip.Prefix(bits)
	return p
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		from := network(c.RemoteAddr())
		if l.take(from) {
			return &counted{Conn: c, release: sync.OnceFunc(func() { l.give(from) })}, nil
		}
		_ = c.Close()
	}
}

func (l *limited) take(from netip.Prefix) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= maxConns || l.open[from] >= maxPerNetwork {
		return false
	}
	l.total++
	l.open[from]++
	return true
}

func (l *limited) give(from netip.Prefix) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.open[from]--; l.open[from] == 0 {
		delete(l.open, from)
	}
}

type counted struct {
	net.Conn
	release func()
}

func (c *counted) Close() error {
	c.release()
	return c.Conn.Close()
}
