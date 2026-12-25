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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/clamd"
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
	IngestKey         string
	MetricsKey        string
	DefaultSendPolicy string
	DNS               string

	// BlockLists are the DNS zones asked about the servers that connect to
	// the SMTP port, and Clamd is where a virus scanner listens: the path
	// of a socket, or a host and a port. Without them nobody is asked.
	BlockLists []string
	Clamd      string

	// DailyFirstContacts is how many addresses that the instance had no
	// mail with agents write to in a day without a person, and
	// ApprovalLasts how long a message waits for one, 0 for as long as it
	// takes.
	DailyFirstContacts int
	ApprovalLasts      time.Duration
}

// DailyFirstContacts is the DailyFirstContacts of an instance that sets
// none.
const DailyFirstContacts = 100

// How a connection to a relay is encrypted.
const (
	StartTLS = "starttls"
	TLS      = "tls"
	NoTLS    = "none"
)

// Relay is how mail leaves the instance: the SMTP server that sends it, or
// with Direct the servers of the recipients.
type Relay struct {
	Addr     string
	Host     string
	Username string
	Password string
	Implicit bool
	Plain    bool
	Direct   bool

	// Roots are the authorities that may sign its certificate; nil is
	// those of the system.
	Roots *x509.CertPool
}

// TLS is the TLS configuration of a connection to the relay.
func (r Relay) TLS() *tls.Config {
	return &tls.Config{ServerName: r.Host, RootCAs: r.Roots, MinVersion: tls.VersionTLS12}
}

// Security is how the connection is encrypted: StartTLS, TLS or NoTLS.
func (r Relay) Security() string {
	switch {
	case r.Implicit:
		return TLS
	case r.Plain:
		return NoTLS
	}
	return StartTLS
}

// NewRelay answers a relay, or what is wrong with it. A password goes only
// to an encrypted connection or to this machine.
func NewRelay(host string, port int, security, username, password string) (Relay, error) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	r := Relay{Host: host, Addr: net.JoinHostPort(host, strconv.Itoa(port)), Username: username, Password: password, Implicit: security == TLS, Plain: security == NoTLS}
	_, notIP := netip.ParseAddr(host)
	switch {
	case notIP != nil && !label.MatchString(host):
		return r, fmt.Errorf("%q is not the name of a server such as smtp.example.com", host)
	case port < 1 || port > 65535:
		return r, errors.New("the port is a number from 1 to 65535")
	case security != StartTLS && security != TLS && security != NoTLS:
		return r, errors.New("security is starttls, tls or none")
	case (username == "") != (password == ""):
		return r, errors.New("a user name and a password go together")
	case r.Plain && username != "" && !Loopback(host):
		return r, errors.New("a password needs an encrypted connection, except to a server on this machine")
	}
	return r, nil
}

var label = regexp.MustCompile(`^[a-z0-9_](?:[a-z0-9_-]*[a-z0-9])?(?:\.[a-z0-9_](?:[a-z0-9_-]*[a-z0-9])?)*$`)

// Loopback reports whether host is this machine.
func Loopback(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == Local || (err == nil && ip.IsLoopback())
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
	{"INBOX_DAILY_FIRST_CONTACTS", func(c *Config, v string) (err error) {
		c.DailyFirstContacts, err = number(v, 1, 100000)
		return err
	}},
	{"INBOX_APPROVAL_DAYS", func(c *Config, v string) error {
		n, err := number(v, 0, 3650)
		c.ApprovalLasts = time.Duration(n) * 24 * time.Hour
		return err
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
	{"INBOX_DNS_SERVER", func(c *Config, v string) error {
		host, port, err := net.SplitHostPort(v)
		if err != nil {
			host, port = v, "53"
		}
		ip, err := netip.ParseAddr(host)
		if n, perr := strconv.Atoi(port); err != nil || perr != nil || n < 1 || n > 65535 {
			return errors.New("use the address of a DNS server, such as 10.0.0.2 or 10.0.0.2:5353")
		}
		c.DNS = net.JoinHostPort(ip.String(), port)
		return nil
	}},
	{"INBOX_INGEST_KEY", func(c *Config, v string) error {
		if len(v) < 32 {
			return errors.New("use at least 32 characters, such as the output of: openssl rand -hex 32")
		}
		c.IngestKey = v
		return nil
	}},
	{"INBOX_DNSBL", blockLists},
	{"INBOX_CLAMD", clamdAddr},
	{"INBOX_METRICS_KEY", func(c *Config, v string) error {
		if len(v) < 32 {
			return errors.New("use at least 32 characters, such as the output of: openssl rand -hex 32")
		}
		c.MetricsKey = v
		return nil
	}},
}

// Load reads the environment, as os.Environ lists it. A variable that
// starts with INBOX_ and has no meaning is an error, so a typo shows.
func Load(environ []string) (Config, error) {
	c := Config{DataDir: "data", Hostname: Local, MaxMessageBytes: 25 << 20, DefaultSendPolicy: store.SendApproval, DailyFirstContacts: DailyFirstContacts, ApprovalLasts: 14 * 24 * time.Hour}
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
	usual := map[string]string{"https": ":443", "http": ":80"}[u.Scheme]
	c.PublicURL = u.Scheme + "://" + strings.TrimSuffix(strings.ToLower(u.Host), usual)
	return nil
}

func relay(c *Config, v string) error {
	if v == "direct" {
		c.Relay = &Relay{Direct: true}
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" {
		return errors.New("use smtp://user:password@host:587 or smtps://user:password@host:465, with special characters of the password percent-encoded, or direct")
	}
	security, port := StartTLS, 587
	if u.Scheme == "smtps" {
		security, port = TLS, 465
	}
	switch u.Query().Get("tls") {
	case "":
	case "off":
		if security == StartTLS {
			security = NoTLS
		}
	default:
		return errors.New("tls has one value, off")
	}
	if u.Port() != "" {
		if port, err = strconv.Atoi(u.Port()); err != nil {
			return errors.New("the port is a number from 1 to 65535")
		}
	}
	password, _ := u.User.Password()
	r, err := NewRelay(u.Hostname(), port, security, u.User.Username(), password)
	if err != nil {
		return err
	}
	c.Relay = &r
	return nil
}

const maxBlockLists = 5

func blockLists(c *Config, v string) error {
	for zone := range strings.SplitSeq(v, ",") {
		zone = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone), "."))
		if !ValidDomain(zone) {
			return fmt.Errorf("%q is not the zone of a block list such as list.example.com", zone)
		}
		if !slices.Contains(c.BlockLists, zone) {
			c.BlockLists = append(c.BlockLists, zone)
		}
	}
	if len(c.BlockLists) > maxBlockLists {
		return fmt.Errorf("name at most %d block lists", maxBlockLists)
	}
	return nil
}

func clamdAddr(c *Config, v string) error {
	if path := strings.TrimPrefix(v, "unix:"); strings.HasPrefix(path, "/") {
		c.Clamd = path
		return nil
	}
	host, port, err := net.SplitHostPort(v)
	if n, perr := strconv.Atoi(port); err != nil || perr != nil || host == "" || n < 1 || n > 65535 {
		return errors.New("use the socket of clamd, such as /run/clamav/clamd.sock or 127.0.0.1:3310")
	}
	if ip, err := netip.ParseAddr(host); err == nil && !clamd.Private(ip) {
		return fmt.Errorf("%s is not a private address; mail goes to the scanner without encryption", ip)
	}
	c.Clamd = v
	return nil
}

func number(v string, low, high int) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("use a number from %d to %d", low, high)
	}
	return n, nil
}
