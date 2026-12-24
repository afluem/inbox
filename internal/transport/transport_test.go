package transport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/afluem/carrier"
	"github.com/afluem/carrier/carriertest"

	"github.com/afluem/inbox/internal/config"
)

type server struct{ body string }

func (*server) Reset()                               {}
func (*server) Logout() error                        { return nil }
func (*server) Mail(string, *smtp.MailOptions) error { return nil }
func (*server) Rcpt(string, *smtp.RcptOptions) error { return nil }
func (*server) AuthMechanisms() []string             { return []string{sasl.Login} }

func (s *server) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	s.body = string(b)
	return err
}

func (*server) Auth(string) (sasl.Server, error) {
	return &loginServer{check: func(user, password string) error {
		if user != "user" || password != "right" {
			return smtp.ErrAuthFailed
		}
		return nil
	}}, nil
}

type loginServer struct {
	check func(user, password string) error
	user  string
	step  int
}

func (l *loginServer) Next(response []byte) (challenge []byte, done bool, err error) {
	if response == nil {
		return []byte("Username:"), false, nil
	}
	if l.step++; l.step == 1 {
		l.user = string(response)
		return []byte("Password:"), false, nil
	}
	return nil, true, l.check(l.user, string(response))
}

func send(ctx context.Context, r config.Relay, raw string) error {
	_, err := Send(ctx, r, "inbox.example", "a@inbox.example", []string{"b@example.com"}, strings.NewReader(raw))
	return err
}

func TestSendEncrypted(t *testing.T) {
	web := httptest.NewUnstartedServer(nil)
	web.StartTLS()
	defer web.Close()
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())
	for _, implicit := range []bool{false, true} {
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		s := &server{}
		srv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return s, nil }))
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: web.TLS.Certificates}
		addr := l.Addr().String()
		if implicit {
			l = tls.NewListener(l, srv.TLSConfig)
		}
		done := make(chan error, 1)
		go func() { done <- srv.Serve(l) }()
		r := config.Relay{Addr: addr, Host: "example.com", Username: "user", Password: "right", Implicit: implicit, Roots: roots}
		if err := Check(t.Context(), r, "inbox.example"); err != nil || s.body != "" {
			t.Errorf("implicit=%v: the check: %v, body %q", implicit, err, s.body)
		}
		if err := send(t.Context(), r, "Subject: x\r\n\r\nhi\r\n"); err != nil || !strings.Contains(s.body, "hi") {
			t.Errorf("implicit=%v: %v, body %q", implicit, err, s.body)
		}
		r.Password = "wrong"
		if err := Check(t.Context(), r, "inbox.example"); !errors.Is(err, ErrLogin) {
			t.Errorf("implicit=%v with a wrong password: %v", implicit, err)
		}
		r.Roots = nil
		if err := send(t.Context(), r, ""); err == nil {
			t.Errorf("implicit=%v: took a certificate nobody trusts", implicit)
		}
		_ = srv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func TestPasswordNeedsTLS(t *testing.T) {
	mx := carriertest.NewMX(t)
	at := netip.AddrPortFrom(mx.Addr(), uint16(mx.Port())).String()
	r := config.Relay{Addr: at, Host: "relay.example.com", Username: "user", Password: "right", Plain: true}
	if err := send(t.Context(), r, ""); err == nil || !strings.Contains(err.Error(), "tls=off") {
		t.Errorf("tls=off with a password: %v", err)
	}
	r.Plain = false
	if err := send(t.Context(), r, ""); err == nil {
		t.Error("a relay without STARTTLS took the message")
	}
	if mx.Count("AUTH") != 0 {
		t.Error("the password went out in the clear")
	}
}

func direct(mx *carriertest.MX, domains ...string) Direct {
	r := carriertest.Resolver{MX: map[string][]*net.MX{}, IP: map[string][]netip.Addr{"mx.example": {netip.MustParseAddr("192.0.2.1")}}}
	for _, d := range domains {
		r.MX[d] = []*net.MX{{Host: "mx.example.", Pref: 10}}
	}
	return Direct{Resolver: r, Dialer: carrier.Dialer{HELO: "inbox.example", DialContext: mx.Dial}, Allowed: carriertest.AnyDestination}
}

func TestDirect(t *testing.T) {
	mx := carriertest.NewMX(t, func(m *carriertest.MX) {
		m.Reply = func(line string) string {
			switch {
			case strings.Contains(line, "unknown@"):
				return "550 5.1.1 no such user"
			case strings.Contains(line, "busy@"):
				return "451 4.2.1 later"
			}
			return ""
		}
	})
	d := direct(mx, "example.com", "other.example")
	to := []string{"ana@example.com", "unknown@example.com", "busy@example.com", "bia@other.example", "x@nowhere.example"}
	res, err := d.Send(t.Context(), "a@inbox.example", to, []byte("Subject: x\r\n\r\nhi\r\n"))
	if err == nil || !strings.Contains(err.Error(), "example.com") || !strings.Contains(err.Error(), "later") {
		t.Errorf("the busy one: %v", err)
	}
	slices.Sort(res.Done)
	if want := []string{"ana@example.com", "bia@other.example", "unknown@example.com", "x@nowhere.example"}; !slices.Equal(res.Done, want) {
		t.Errorf("done %v, want %v", res.Done, want)
	}
	if len(res.Refused) != 2 || res.Refused[0] != "unknown@example.com: 550 5.1.1 no such user" || !strings.HasPrefix(res.Refused[1], "x@nowhere.example: ") {
		t.Errorf("refused %q", res.Refused)
	}
	if got := len(mx.Messages()); got != 2 {
		t.Errorf("the servers took %d messages, want one for each domain", got)
	}
}

func TestDirectRefusesPrivateAddresses(t *testing.T) {
	mx := carriertest.NewMX(t)
	d := direct(mx, "example.com")
	d.Allowed = nil
	d.Resolver = carriertest.Resolver{MX: map[string][]*net.MX{"example.com": {{Host: "mx.example.", Pref: 10}}}, IP: map[string][]netip.Addr{"mx.example": {netip.MustParseAddr("169.254.169.254")}}}
	res, err := d.Send(t.Context(), "a@inbox.example", []string{"ana@example.com"}, nil)
	if err == nil || len(res.Done) != 0 || mx.Connections() != 0 {
		t.Errorf("a private address: %+v, %v, %d connections", res, err, mx.Connections())
	}
}

func TestDirectCheck(t *testing.T) {
	mx := carriertest.NewMX(t)
	d := direct(mx, probed)
	if err := d.Check(t.Context()); err != nil || len(mx.Messages()) != 0 {
		t.Errorf("an open port: %v", err)
	}
	d.Dialer.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("i/o timeout") }
	if err := d.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "port 25") {
		t.Errorf("a blocked port: %v", err)
	}
}

func TestSign(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw := "From: a@inbox.example\r\nTo: b@example.com\r\nSubject: x\r\n\r\nhi\r\n"
	signed, err := Sign(strings.NewReader(raw), "inbox.example", "inbox", key)
	if err != nil {
		t.Fatal(err)
	}
	public, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	verify := func(raw []byte) error {
		got, err := dkim.VerifyWithOptions(bytes.NewReader(raw), &dkim.VerifyOptions{LookupTXT: func(name string) ([]string, error) {
			if name != "inbox._domainkey.inbox.example" {
				return nil, carriertest.NotFound(name)
			}
			return []string{"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(public)}, nil
		}})
		if err != nil || len(got) != 1 {
			t.Fatalf("%d signatures, %v", len(got), err)
		}
		return got[0].Err
	}
	if err := verify(signed); err != nil {
		t.Errorf("the signature: %v", err)
	}
	if err := verify(append([]byte("Reply-To: thief@example.com\r\n"), signed...)); err == nil {
		t.Error("a Reply-To added on the way goes unnoticed")
	}
}
