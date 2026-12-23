// Package config reads the settings of the instance from environment
// variables. Each one also works with _FILE appended, naming a file that
// holds the value.
package config

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/store"
)

// Local is the hostname of an instance that has none: it only receives
// mail sent to it directly, as when trying it on a laptop.
const Local = "localhost"

// Config is how the instance runs.
type Config struct {
	DataDir           string
	Hostname          string
	PublicURL         string
	HTTPAddr          string
	SMTPAddr          string
	TLS               bool
	Relay             *Relay
	Retention         time.Duration
	MaxMessageBytes   int64
	TrustedProxies    []netip.Prefix
	PrivateWebhooks   bool
	SetupCode         string
	SecretKey         string
	DefaultSendPolicy string
}

// Relay is the SMTP server that sends the mail of the instance.
type Relay struct {
	Addr     string
	Host     string
	Username string
	Password string
	Implicit bool
	Plain    bool

	// Roots are the authorities that may sign its certificate; nil is
	// those of the system.
	Roots *x509.CertPool
}

// TLS is the TLS configuration of a connection to the relay.
func (r Relay) TLS() *tls.Config {
	return &tls.Config{ServerName: r.Host, RootCAs: r.Roots, MinVersion: tls.VersionTLS12}
}

type variable struct {
	name  string
	parse func(c *Config, v string) error
}

func text(set func(c *Config, v string)) func(*Config, string) error {
	return func(c *Config, v string) error { set(c, v); return nil }
}

var variables = []variable{
	{"INBOX_HOSTNAME", hostname},
	{"INBOX_DATA_DIR", text(func(c *Config, v string) { c.DataDir = v })},
	{"INBOX_PUBLIC_URL", publicURL},
	{"INBOX_HTTP_ADDR", text(func(c *Config, v string) { c.HTTPAddr = v })},
	{"INBOX_SMTP_ADDR", text(func(c *Config, v string) { c.SMTPAddr = v })},
	{"INBOX_TLS", func(c *Config, v string) error {
		if v != "auto" && v != "off" {
			return errors.New("use auto or off")
		}
		c.TLS = v == "auto"
		return nil
	}},
	{"INBOX_RELAY_URL", relay},
	{"INBOX_RETENTION_DAYS", func(c *Config, v string) error {
		n, err := number(v, 0, 36500)
		c.Retention = time.Duration(n) * 24 * time.Hour
		return err
	}},
	{"INBOX_MAX_MESSAGE_MB", func(c *Config, v string) error {
		n, err := number(v, 1, 100)
		c.MaxMessageBytes = int64(n) << 20
		return err
	}},
	{"INBOX_TRUSTED_PROXIES", func(c *Config, v string) error {
		for p := range strings.SplitSeq(v, ",") {
			p = strings.TrimSpace(p)
			if a, err := netip.ParseAddr(p); err == nil {
				c.TrustedProxies = append(c.TrustedProxies, netip.PrefixFrom(a, a.BitLen()))
				continue
			}
			prefix, err := netip.ParsePrefix(p)
			if err != nil {
				return fmt.Errorf("%q is not an address or a network such as 10.0.0.0/8", p)
			}
			c.TrustedProxies = append(c.TrustedProxies, prefix)
		}
		return nil
	}},
	{"INBOX_WEBHOOK_PRIVATE_NETWORKS", func(c *Config, v string) (err error) {
		if c.PrivateWebhooks, err = strconv.ParseBool(v); err != nil {
			return errors.New("use true or false")
		}
		return nil
	}},
	{"INBOX_DEFAULT_SEND_POLICY", func(c *Config, v string) error {
		if v != store.SendApproval && v != store.SendReplies && v != store.SendAnyone {
			return errors.New("use approval, replies or anyone")
		}
		c.DefaultSendPolicy = v
		return nil
	}},
	{"INBOX_SETUP_CODE", func(c *Config, v string) error {
		if len(v) < 16 {
			return errors.New("use at least 16 characters")
		}
		c.SetupCode = v
		return nil
	}},
	{"INBOX_SECRET_KEY", func(c *Config, v string) error {
		if len(v) < 32 {
			return errors.New("use at least 32 characters, such as the output of: openssl rand -hex 32")
		}
		c.SecretKey = v
		return nil
	}},
}

// Load reads the environment, as os.Environ lists it. A variable that
// starts with INBOX_ and has no meaning is an error, so a typo shows.
func Load(environ []string) (Config, error) {
	c := Config{DataDir: "data", Hostname: Local, MaxMessageBytes: 25 << 20, DefaultSendPolicy: store.SendApproval}
	values := map[string]string{}
	for _, e := range environ {
		if k, v, _ := strings.Cut(e, "="); strings.HasPrefix(k, "INBOX_") && v != "" {
			values[k] = v
		}
	}
	var problems []error
	problem := func(name string, err error) { problems = append(problems, fmt.Errorf("%s: %w", name, err)) }
	for _, v := range variables {
		value, ok := values[v.name]
		if path, named := values[v.name+"_FILE"]; named {
			if ok {
				problem(v.name, errors.New("set it or "+v.name+"_FILE, not both"))
				continue
			}
			b, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the file
			if err != nil {
				problem(v.name+"_FILE", err)
				continue
			}
			value, ok = strings.TrimSpace(string(b)), true
		}
		delete(values, v.name)
		delete(values, v.name+"_FILE")
		if !ok {
			if v.name == "INBOX_HOSTNAME" {
				c.defaults()
			}
			continue
		}
		if err := v.parse(&c, strings.TrimSpace(value)); err != nil {
			problem(v.name, err)
		}
	}
	for name := range values {
		problem(name, errors.New("no such setting"))
	}
	if c.PublicURL == "" {
		c.PublicURL = c.defaultURL()
	}
	return c, errors.Join(problems...)
}

func (c *Config) defaults() {
	c.HTTPAddr, c.SMTPAddr, c.TLS = ":8080", ":2525", false
	if c.Hostname != Local {
		c.SMTPAddr, c.TLS = ":25", true
	}
}

func (c *Config) defaultURL() string {
	if c.Hostname != Local {
		return "https://" + c.Hostname
	}
	_, port, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil {
		port = "8080"
	}
	return "http://localhost:" + port
}

func hostname(c *Config, v string) error {
	v = strings.ToLower(strings.TrimSuffix(v, "."))
	if v != Local && !ValidDomain(v) {
		return fmt.Errorf("%q is not a hostname such as inbox.example.com", v)
	}
	c.Hostname = v
	c.defaults()
	return nil
}

// ValidDomain reports whether s is a DNS name with at least two labels.
func ValidDomain(s string) bool {
	labels := strings.Split(s, ".")
	if len(s) > 253 || len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, r := range l {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	_, err := netip.ParseAddr(s)
	return err != nil
}

func publicURL(c *Config, v string) error {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
		return errors.New("use the address people open, such as https://inbox.example.com")
	}
	c.PublicURL = u.Scheme + "://" + u.Host
	return nil
}

func relay(c *Config, v string) error {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" {
		return errors.New("use smtp://user:password@host:587 or smtps://user:password@host:465, with special characters of the password percent-encoded")
	}
	r := Relay{Host: u.Hostname(), Implicit: u.Scheme == "smtps", Username: u.User.Username()}
	r.Password, _ = u.User.Password()
	port := u.Port()
	if port == "" {
		port = "587"
		if r.Implicit {
			port = "465"
		}
	}
	r.Addr = net.JoinHostPort(r.Host, port)
	switch u.Query().Get("tls") {
	case "":
	case "off":
		r.Plain = !r.Implicit
	default:
		return errors.New("tls has one value, off")
	}
	c.Relay = &r
	return nil
}

func number(v string, low, high int) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("use a number from %d to %d", low, high)
	}
	return n, nil
}
