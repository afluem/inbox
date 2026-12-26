package inbox

import (
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
)

const (
	sendingSetting = "sending"
	dkimSetting    = "dkim_key"

	// Selector is where a domain publishes the key it starts with, when the
	// instance delivers mail itself. A later key has a date after it.
	Selector = "inbox"

	testLifetime = 15 * time.Minute
)

// Sending is how mail leaves the instance.
type Sending struct {
	// Relay is nil while mail stays in the instance.
	Relay *config.Relay
	// Service is what runs the relay, as the person who set it chose.
	Service string
	// Fixed means INBOX_RELAY_URL sets it, and nobody changes it here.
	Fixed bool
	// Problem is why a stored relay is not in use.
	Problem string
	// Test is the last test since the process started.
	Test *SendingTest
}

// SendingTest is a message the instance sent to see whether mail leaves
// it. One that Returns goes to the instance itself, by way of the internet.
type SendingTest struct {
	To             string
	Returns        bool
	Reply          string
	SentAt         time.Time
	ArrivedAt      time.Time
	Authentication store.Authentication
	// Warning is what receivers miss in a message that came back.
	Warning string
}

type storedSending struct {
	Service  string `json:"service,omitempty"`
	Direct   bool   `json:"direct,omitempty"`
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Security string `json:"security,omitempty"`
	Username string `json:"username,omitempty"`
	// Token means the password is also the user name, as at Postmark.
	Token  bool   `json:"token,omitempty"`
	Sealed string `json:"sealed,omitempty"`
}

// Relay answers how mail leaves the instance, nil while it does not.
func (s *Service) Relay() *config.Relay {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sending.Relay
}

// Sending answers how mail leaves the instance and the last test of it.
func (s *Service) Sending(_ context.Context, a Actor) (Sending, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return Sending{}, err
	}
	return s.currentSending(), nil
}

func (s *Service) currentSending() Sending {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.sending
	if v.Test != nil {
		v.Test = new(*v.Test)
	}
	return v
}

func (s *Service) useSending(v Sending) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sending = v
}

// startSending reads how mail leaves the instance: the setting of the
// process, or what a person stored.
func (s *Service) startSending(ctx context.Context) error {
	v := Sending{Relay: s.Config.Relay, Fixed: s.Config.Relay != nil}
	if v.Relay == nil {
		text, err := store.Setting(ctx, s.DB.Read(), sendingSetting)
		if err != nil {
			return err
		}
		if text != "" {
			var kept storedSending
			if err := json.Unmarshal([]byte(text), &kept); err != nil {
				return fmt.Errorf("inbox: the stored relay: %w", err)
			}
			v.Service = kept.Service
			if v.Relay, err = s.unpack(kept); err != nil {
				s.Log.ErrorContext(ctx, "sending is off", "error", err)
				v.Problem = err.Error()
			}
		}
	}
	s.useSending(v)
	if v.Relay != nil && v.Relay.Direct {
		_, err := s.signer(ctx)
		return err
	}
	return nil
}

func (s *Service) unpack(kept storedSending) (*config.Relay, error) {
	if kept.Direct {
		return &config.Relay{Direct: true}, nil
	}
	password, err := s.unseal(kept.Sealed)
	if err != nil {
		return nil, errors.New("the stored password was written with another INBOX_SECRET_KEY; enter it again")
	}
	if kept.Token {
		kept.Username = password
	}
	r, err := config.NewRelay(kept.Host, kept.Port, kept.Security, kept.Username, password)
	return &r, err
}

// NewSending is a way to send that a person chose. A nil Password keeps
// the stored one, for the same server and user name only.
type NewSending struct {
	Service  string
	Direct   bool
	Host     string
	Port     int
	Security string
	Username string
	Password *string
}

// SetSending checks a relay and starts to send through it. One that does
// not answer or refuses the login changes nothing.
func (s *Service) SetSending(ctx context.Context, a Actor, n NewSending) (Sending, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return Sending{}, err
	}
	now := s.currentSending()
	if now.Fixed {
		return now, errFixed
	}
	if err := s.proved(ctx, s.DB.Read(), a); err != nil {
		return now, err
	}
	kept := storedSending{Service: mail.Line(n.Service), Direct: n.Direct}
	r := config.Relay{Direct: n.Direct}
	if n.Direct {
		if s.Config.Hostname == config.Local {
			return now, refuse(http.StatusConflict, "no_hostname", "this computer cannot deliver mail itself, since nobody can answer localhost; choose a relay")
		}
		if err := s.Direct.Check(ctx); err != nil {
			return now, refuse(http.StatusUnprocessableEntity, "relay_refused", "%s", err.Error())
		}
		if _, err := s.signer(ctx); err != nil {
			return now, err
		}
	} else {
		n.Username = strings.TrimSpace(n.Username)
		password := ""
		switch {
		case n.Password != nil:
			password = strings.TrimSpace(*n.Password)
		case now.Relay != nil && n.Username != "" && strings.EqualFold(strings.TrimSpace(n.Host), now.Relay.Host) && n.Username == now.Relay.Username:
			password = now.Relay.Password
		}
		var err error
		if r, err = config.NewRelay(n.Host, n.Port, n.Security, n.Username, password); err != nil {
			return now, invalid("%s", err.Error())
		}
		if err := transport.Check(ctx, r, s.Config.Hostname); err != nil {
			return now, refuse(http.StatusUnprocessableEntity, "relay_refused", "%s", trouble(r, err))
		}
		kept.Host, kept.Port, kept.Security, kept.Username = r.Host, n.Port, r.Security(), r.Username
		if password != "" && r.Username == password {
			kept.Username, kept.Token = "", true
		}
		if kept.Sealed, err = s.seal(password); err != nil {
			return now, err
		}
	}
	text, err := json.Marshal(kept)
	if err != nil {
		return now, err
	}
	err = s.open(ctx, a, func(q store.Q) error {
		if err := store.SetSetting(ctx, q, sendingSetting, string(text)); err != nil {
			return err
		}
		return s.log(ctx, q, a, "sending.changed", through(r), "")
	})
	if err != nil {
		return now, err
	}
	s.useSending(Sending{Relay: &r, Service: kept.Service})
	wake(s.Outbox)
	return s.currentSending(), nil
}

// StopSending keeps mail in the instance and forgets the relay.
func (s *Service) StopSending(ctx context.Context, a Actor) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	now := s.currentSending()
	if now.Fixed {
		return errFixed
	}
	err := s.write(ctx, a, func(q store.Q) error {
		if err := store.SetSetting(ctx, q, sendingSetting, ""); err != nil {
			return err
		}
		return s.log(ctx, q, a, "sending.stopped", "", "")
	})
	if err != nil {
		return err
	}
	s.useSending(Sending{})
	return nil
}

var (
	errFixed   = refuse(http.StatusConflict, "set_by_environment", "INBOX_RELAY_URL sets this; change it there, or remove it to choose here")
	errNoRelay = refuse(http.StatusConflict, "no_relay", "this instance sends only to its own inboxes; a person turns on sending to other addresses on the Sending page of the console")
)

func through(r config.Relay) string {
	if r.Direct {
		return "the servers of the recipients"
	}
	return r.Addr
}

// trouble says what to do about a relay that did not take a login.
func trouble(r config.Relay, err error) string {
	var (
		dns     *net.DNSError
		timeout net.Error
		record  tls.RecordHeaderError
		cert    *tls.CertificateVerificationError
		reply   *smtp.SMTPError
	)
	_, port, _ := net.SplitHostPort(r.Addr)
	switch {
	case errors.Is(err, transport.ErrLogin):
		return r.Host + ": " + err.Error()
	case errors.As(err, &dns) && dns.IsNotFound:
		return r.Host + " does not exist in DNS"
	case errors.As(err, &record):
		return "port " + port + " of " + r.Host + " does not start with TLS; choose STARTTLS"
	case errors.As(err, &cert):
		return "the certificate of " + r.Host + " is not valid: " + cert.Err.Error()
	case errors.As(err, &reply):
		return fmt.Sprintf("%s answered %d: %s", r.Host, reply.Code, reply.Message)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return r.Addr + " did not answer; the port may be blocked from this server, or need TLS from the start"
	}
	return r.Addr + ": " + err.Error()
}

// Submit hands a message to the relay, or signs it and delivers it to the
// servers of its recipients.
func (s *Service) Submit(ctx context.Context, from string, to []string, raw io.Reader) (transport.Result, error) {
	r := s.Relay()
	if r == nil {
		return transport.Result{}, &smtp.SMTPError{Code: 550, Message: "this instance sends nothing to other servers"}
	}
	if !r.Direct {
		return transport.Send(ctx, *r, s.Config.Hostname, from, to, raw)
	}
	_, domain, _ := strings.Cut(from, "@")
	selector, key, err := s.signerOf(ctx, domain)
	if err != nil {
		return transport.Result{}, err
	}
	signed, err := transport.Sign(raw, domain, selector, key)
	if err != nil {
		return transport.Result{}, err
	}
	return s.Direct.Send(ctx, from, to, signed)
}

// TestSending sends a message by way of the relay: to an address, or
// without one to the instance itself, which then knows whether it arrived
// and whether its receivers can trust the domain.
func (s *Service) TestSending(ctx context.Context, a Actor, domain, to string) (SendingTest, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return SendingTest{}, err
	}
	r := s.Relay()
	if r == nil {
		return SendingTest{}, errNoRelay
	}
	if domain == "" {
		domain = s.Config.Hostname
	}
	if _, err := foundDomain(store.GetDomain(ctx, s.DB.Read(), domain)); err != nil {
		return SendingTest{}, err
	}
	t := SendingTest{To: to, SentAt: s.Now()}
	if to == "" {
		if domain == config.Local {
			return t, invalid("to: name an address, since nobody can answer localhost")
		}
		t.To, t.Returns = "test+"+id.Secret("")[:20]+"@"+domain, true
	} else if p, err := netmail.ParseAddress(to); err != nil || !deliverable(p.Address) {
		return t, invalid("to: %q is not an email address", to)
	}
	raw, err := mail.Compose(mail.Outgoing{
		From: store.Address{Name: "Inbox", Address: "test@" + domain}, To: []store.Address{{Address: t.To}}, Subject: "Inbox can send mail",
		MessageID: id.New("test") + "@" + domain, Date: t.SentAt, Automatic: mail.Generated, Text: "The Inbox instance at " + s.Config.PublicURL + " sent this message to test how its mail leaves.\n",
	})
	if err != nil {
		return t, err
	}
	s.mu.Lock()
	s.sending.Test = new(t)
	s.mu.Unlock()
	res, err := s.Submit(ctx, "test@"+domain, []string{t.To}, strings.NewReader(string(raw)))
	if err == nil && len(res.Refused) > 0 {
		err = errors.New(strings.Join(res.Refused, "; "))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sending.Test == nil || s.sending.Test.To != t.To {
		return t, err
	}
	if err != nil {
		s.sending.Test = nil
		if r.Direct {
			return t, refuse(http.StatusUnprocessableEntity, "relay_refused", "%s", strings.ReplaceAll(err.Error(), "\n", "; "))
		}
		return t, refuse(http.StatusUnprocessableEntity, "relay_refused", "%s", trouble(*r, err))
	}
	s.sending.Test.Reply = clean(res.Reply)
	return *s.sending.Test, nil
}

// Expects reports whether an address is the one a test message comes back
// to.
func (s *Service) Expects(address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expects(address)
}

func (s *Service) expects(address string) bool {
	t := s.sending.Test
	return t != nil && t.Returns && strings.EqualFold(strings.TrimSpace(address), t.To) && s.Now().Sub(t.SentAt) < testLifetime
}

// returned records that a test message came back, and reports whether
// address is the one of a test.
func (s *Service) returned(ctx context.Context, address string, auth store.Authentication) bool {
	_, domain, _ := strings.Cut(strings.ToLower(strings.TrimSpace(address)), "@")
	auth.SignerAligned = auth.SignerAligned && auth.Domain == domain
	expected, first := s.testArrived(address, domain, auth)
	if first {
		if err := s.signedBy(ctx, domain, auth); err != nil {
			s.Log.ErrorContext(ctx, "the signature of the test", "error", err)
		}
	}
	return expected
}

func (s *Service) testArrived(address, domain string, auth store.Authentication) (expected, first bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.expects(address) {
		return false, false
	}
	t := s.sending.Test
	if !t.ArrivedAt.IsZero() {
		return true, false
	}
	t.ArrivedAt, t.Authentication = s.Now(), auth
	if !auth.SignerAligned {
		t.Warning = unaligned(auth.Signer, domain)
	}
	return true, true
}

// signer answers the key that signs mail the instance delivers itself,
// made the first time.
func (s *Service) signer(ctx context.Context) (crypto.Signer, error) {
	s.signing.Lock()
	defer s.signing.Unlock()
	if s.signs != nil {
		return s.signs, nil
	}
	text, err := store.Setting(ctx, s.DB.Read(), dkimSetting)
	if err != nil {
		return nil, err
	}
	if text != "" {
		key, err := s.unsealKey(text)
		if err == nil {
			s.signs = key
		}
		return key, err
	}
	key, sealed, err := s.makeKey()
	if err != nil {
		return nil, err
	}
	if err := s.DB.Write(ctx, func(q store.Q) error { return store.SetSetting(ctx, q, dkimSetting, sealed) }); err != nil {
		return nil, err
	}
	s.signs = key
	return key, nil
}

func (s *Service) vault() (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, s.Key, nil, "settings", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// seal encrypts a secret with the key of the instance.
func (s *Service) seal(secret string) (string, error) {
	if secret == "" {
		return "", nil
	}
	v, err := s.vault()
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(v.Seal(nil, nil, []byte(secret), nil)), nil //nolint:gosec // G407: this cipher makes a random nonce itself
}

func (s *Service) unseal(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	v, err := s.vault()
	if err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	secret, err := v.Open(nil, nil, b, nil)
	return string(secret), err
}
