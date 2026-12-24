package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	c, err := Load([]string{"PATH=/bin"})
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":8080" || c.SMTPAddr != ":2525" || c.TLS || c.PublicURL != "http://localhost:8080" || c.Relay != nil {
		t.Errorf("without variables: %+v", c)
	}
	c, err = Load([]string{"INBOX_HOSTNAME=Inbox.Example.com."})
	if err != nil {
		t.Fatal(err)
	}
	if c.Hostname != "inbox.example.com" || c.SMTPAddr != ":25" || !c.TLS || c.PublicURL != "https://inbox.example.com" {
		t.Errorf("with a hostname: %+v", c)
	}
	c, err = Load([]string{"INBOX_TLS=off", "INBOX_SMTP_ADDR=:2526", "INBOX_HOSTNAME=inbox.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if c.TLS || c.SMTPAddr != ":2526" {
		t.Errorf("behind a proxy: %+v", c)
	}
}

func TestPublicURL(t *testing.T) {
	for given, want := range map[string]string{
		"https://Inbox.Example.com":         "https://inbox.example.com",
		"https://inbox.example.com:443/":    "https://inbox.example.com",
		"http://localhost:80":               "http://localhost",
		"https://inbox.example.com:8443":    "https://inbox.example.com:8443",
		"http://inbox.example.com:443":      "http://inbox.example.com:443",
		"https://inbox.example.com/somehow": "",
		"https://ana:x@inbox.example.com":   "",
		"inbox.example.com":                 "",
	} {
		c, err := Load([]string{"INBOX_PUBLIC_URL=" + given})
		if want == "" && err == nil || want != "" && (err != nil || c.PublicURL != want) {
			t.Errorf("%s is %q, %v; want %q", given, c.PublicURL, err, want)
		}
	}
}

func TestLoadRelay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "relay")
	if err := os.WriteFile(path, []byte("smtps://user:p%40ss@smtp.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load([]string{"INBOX_RELAY_URL_FILE=" + path})
	if err != nil {
		t.Fatal(err)
	}
	want := Relay{Addr: "smtp.example.com:465", Host: "smtp.example.com", Username: "user", Password: "p@ss", Implicit: true}
	if c.Relay == nil || *c.Relay != want {
		t.Errorf("got %+v, want %+v", c.Relay, want)
	}
}

func TestLoadDNS(t *testing.T) {
	for value, want := range map[string]string{"10.0.0.2": "10.0.0.2:53", "127.0.0.1:5353": "127.0.0.1:5353", "[::1]:5353": "[::1]:5353", "::1": "[::1]:53"} {
		if c, err := Load([]string{"INBOX_DNS_SERVER=" + value}); err != nil || c.DNS != want {
			t.Errorf("%s: got %q, %v", value, c.DNS, err)
		}
	}
}

func TestLoadDirect(t *testing.T) {
	c, err := Load([]string{"INBOX_RELAY_URL=direct"})
	if err != nil || c.Relay == nil || !c.Relay.Direct {
		t.Errorf("got %+v, %v", c.Relay, err)
	}
}

func TestLoadNamesTheProblem(t *testing.T) {
	for _, tc := range []struct{ env, want string }{
		{"INBOX_HOSTNAM=x.example.com", "INBOX_HOSTNAM: no such setting"},
		{"INBOX_HOSTNAME=192.0.2.1", "is not a hostname"},
		{"INBOX_TLS=yes", "use auto or off"},
		{"INBOX_RELAY_URL=mail.example.com:587", "use smtp://"},
		{"INBOX_RETENTION_DAYS=-1", "use a number from 0"},
		{"INBOX_TRUSTED_PROXIES=10.0.0.0/8,x", "\"x\" is not an address"},
		{"INBOX_PUBLIC_URL=inbox.example.com", "use the address people open"},
		{"INBOX_DEFAULT_SEND_POLICY=auto", "use approval, replies or anyone"},
		{"INBOX_SECRET_KEY=short", "at least 32 characters"},
		{"INBOX_INGEST_KEY=short", "at least 32 characters"},
		{"INBOX_METRICS_KEY=short", "at least 32 characters"},
		{"INBOX_DNS_SERVER=dns.example.com", "the address of a DNS server"},
		{"INBOX_RELAY_URL=smtp://user:secret@mail.example.com?tls=off", "a password needs an encrypted connection"},
		{"INBOX_RELAY_URL=smtp://user@mail.example.com", "go together"},
	} {
		if _, err := Load([]string{tc.env}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.env, err, tc.want)
		}
	}
}
