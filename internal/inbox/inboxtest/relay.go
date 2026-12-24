package inboxtest

import (
	"io"
	"net"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
)

// Login is the user name and the password a Relay takes.
const Login = "relay-login"

// Relay is an SMTP server on this machine that keeps what it takes.
type Relay struct {
	// Reply is what it says when it takes a message.
	Reply string
	Port  int

	mu      sync.Mutex
	sent    []Sent
	refusal error
}

// Sent is a message a Relay took.
type Sent struct {
	From string
	To   []string
	Raw  string
}

// NewRelay answers a relay that runs until the test ends.
func NewRelay(t testing.TB) *Relay {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &Relay{Reply: "queued"}
	if at, ok := l.Addr().(*net.TCPAddr); ok {
		r.Port = at.Port
	}
	srv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return &relaySession{relay: r}, nil }))
	srv.AllowInsecureAuth = true
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	t.Cleanup(func() {
		_ = srv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return r
}

// Config is the setting that sends through the relay.
func (r *Relay) Config() *config.Relay {
	return &config.Relay{Addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Port)), Host: "127.0.0.1", Username: Login, Password: Login, Plain: true}
}

// Refuse makes the relay answer each message with err, and take it again
// for nil.
func (r *Relay) Refuse(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refusal = err
}

// Sent answers the messages it took.
func (r *Relay) Sent() []Sent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sent)
}

type relaySession struct {
	relay *Relay
	in    bool
	now   Sent
}

func (s *relaySession) Reset()                 { s.now = Sent{} }
func (*relaySession) Logout() error            { return nil }
func (*relaySession) AuthMechanisms() []string { return []string{sasl.Plain} }
func (s *relaySession) Rcpt(to string, _ *smtp.RcptOptions) error {
	s.now.To = append(s.now.To, to)
	return nil
}

func (s *relaySession) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, password string) error {
		if user != Login || password != Login {
			return smtp.ErrAuthFailed
		}
		s.in = true
		return nil
	}), nil
}

func (s *relaySession) Mail(from string, _ *smtp.MailOptions) error {
	if !s.in {
		return smtp.ErrAuthRequired
	}
	s.now.From = from
	return nil
}

func (s *relaySession) Data(r io.Reader) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.now.Raw = string(raw)
	s.relay.mu.Lock()
	defer s.relay.mu.Unlock()
	if s.relay.refusal != nil {
		return s.relay.refusal
	}
	s.relay.sent = append(s.relay.sent, s.now)
	return &smtp.SMTPError{Code: 250, EnhancedCode: smtp.EnhancedCode{2, 0, 0}, Message: s.relay.Reply}
}
