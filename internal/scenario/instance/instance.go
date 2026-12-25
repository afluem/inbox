// Package instance starts an inbox server for one scenario, on loopback
// ports and a temporary directory, and uses it as the person who owns it.
package instance

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	netmail "net/mail"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/emersion/go-msgauth/dkim"
)

const (
	hostname = "agents.test"
	started  = 15 * time.Second
	stopped  = 5 * time.Second
	callback = "http://127.0.0.1/callback"
)

// Instance is a running server with an account, and the DNS it asks.
type Instance struct {
	URL     string
	SMTP    string
	Version string
	DNS     *Zone

	cmd    *exec.Cmd
	env    []string
	exited chan struct{}
	log    *Tail
	dir    string
	relay  *taker
	person *http.Client
	ingest string
	signed int
}

// Message is a message as a person reads it.
type Message struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"thread_id"`
	Direction string    `json:"direction"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	Note      string    `json:"note,omitempty"`
	From      Address   `json:"from"`
	To        []Address `json:"to"`
	Cc        []Address `json:"cc,omitempty"`
	Bcc       []string  `json:"bcc,omitempty"`
	Subject   string    `json:"subject"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	Left      *Leaving  `json:"-"`
}

// Leaving is a message as the relay got it: the fields of its head, its
// text and its HTML.
type Leaving struct {
	Head       netmail.Header
	Text, HTML string
}

// Summary is a message in a list.
type Summary struct {
	ID        string `json:"id"`
	ThreadID  string `json:"thread_id"`
	Direction string `json:"direction"`
	Status    string `json:"status"`
}

// Address is an email address with its name.
type Address struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

// Problem is a refusal of the server.
type Problem struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func (p *Problem) Error() string { return fmt.Sprintf("%s (%d): %s", p.Code, p.Status, p.Detail) }

// Start runs the binary with the block lists and creates its account. The
// caller stops it.
func Start(ctx context.Context, binary string, lists ...List) (*Instance, error) {
	var last error
	for range 3 {
		i, err := start(ctx, binary, lists)
		if err == nil {
			return i, nil
		}
		last = err
		if ctx.Err() != nil || errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	return nil, fmt.Errorf("start %s: %w", binary, last)
}

func start(ctx context.Context, binary string, lists []List) (_ *Instance, err error) {
	i := &Instance{log: &Tail{Max: 4 << 10}}
	defer func() {
		if err != nil {
			i.Stop()
		}
	}()
	if i.dir, err = os.MkdirTemp("", "inbox-scenario-"); err != nil {
		return nil, err
	}
	if i.relay, err = relay(ctx); err != nil {
		return nil, err
	}
	if i.DNS, err = zone(ctx); err != nil {
		return nil, err
	}
	i.DNS.TXT("_dmarc."+hostname, "v=DMARC1; p=none")
	web, smtp, err := ports(ctx)
	if err != nil {
		return nil, err
	}
	i.URL, i.SMTP = "http://"+web, smtp
	code := rand.Text()
	i.env = append(clean(os.Environ()),
		"INBOX_DATA_DIR="+i.dir, "INBOX_HTTP_ADDR="+web, "INBOX_SMTP_ADDR="+smtp, "INBOX_HOSTNAME="+hostname, "INBOX_TLS=off",
		"INBOX_PUBLIC_URL="+i.URL, "INBOX_SETUP_CODE="+code, "INBOX_RELAY_URL=smtp://"+i.relay.Addr().String()+"?tls=off", "INBOX_DNS_SERVER="+i.DNS.Addr, "INBOX_WEBHOOK_PRIVATE_NETWORKS=true")
	var zones []string
	for _, l := range lists {
		i.DNS.Under(l.Zone, l.Answer)
		zones = append(zones, l.Zone)
	}
	if zones != nil {
		i.env = append(i.env, "INBOX_DNSBL="+strings.Join(zones, ","))
	}
	if err := i.launch(ctx, binary); err != nil {
		return nil, err
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	i.person = &http.Client{Jar: jar, Timeout: 30 * time.Second}
	return i, i.setUp(ctx, code)
}

func (i *Instance) launch(ctx context.Context, binary string) error {
	cmd, exited := exec.Command(binary), make(chan struct{}) //nolint:gosec,noctx // the person names the binary; Stop ends it, after the last question
	cmd.Env, cmd.Stdout, cmd.Stderr = i.env, i.log, i.log
	if err := cmd.Start(); err != nil {
		return err
	}
	i.cmd, i.exited = cmd, exited
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	return i.healthy(ctx)
}

// Replace ends the server and runs another binary with its data and its
// settings, as an upgrade does.
func (i *Instance) Replace(ctx context.Context, binary string) error {
	i.end()
	return i.launch(ctx, binary)
}

func ports(ctx context.Context) (web, smtp string, err error) {
	var found []string
	for range 2 {
		var c net.ListenConfig
		l, err := c.Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			return "", "", err
		}
		defer l.Close()
		found = append(found, l.Addr().String())
	}
	return found[0], found[1], nil
}

func clean(env []string) []string {
	var out []string
	for _, e := range env {
		if !strings.HasPrefix(e, "INBOX_") {
			out = append(out, e)
		}
	}
	return out
}

func (i *Instance) healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, started)
	defer cancel()
	for {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, i.URL+"/healthz", nil)
		if err != nil {
			return err
		}
		if res, err := http.DefaultClient.Do(r); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-i.exited:
			return fmt.Errorf("it stopped: %s", i.log)
		case <-ctx.Done():
			return fmt.Errorf("it does not answer: %s", i.log)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (i *Instance) setUp(ctx context.Context, code string) error {
	if err := i.Ask(ctx, "POST", "/v1/setup", map[string]string{"code": code, "email": "person@agents.test", "password": rand.Text()}, nil); err != nil {
		return err
	}
	var about struct{ Version string }
	if err := i.Ask(ctx, "GET", "/v1/instance", nil, &about); err != nil {
		return err
	}
	i.Version = about.Version
	var key struct{ Secret string }
	err := i.Ask(ctx, "POST", "/v1/keys", map[string]string{"name": "Mail from outside", "access": "ingest"}, &key)
	i.ingest = key.Secret
	return err
}

// Logged answers the first line of the log that has all of the words, once
// there is one.
func (i *Instance) Logged(ctx context.Context, words ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, started)
	defer cancel()
	for {
		for line := range strings.Lines(i.log.String()) {
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(line, w) }) {
				return strings.TrimSpace(line), nil
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("the log does not say %s", strings.Join(words, " and "))
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (i *Instance) end() {
	if i.cmd == nil {
		return
	}
	_ = i.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-i.exited:
	case <-time.After(stopped):
		_ = i.cmd.Process.Kill()
		<-i.exited
	}
}

// Stop ends the server and removes its data.
func (i *Instance) Stop() {
	i.end()
	if i.relay != nil {
		_ = i.relay.Close()
	}
	if i.DNS != nil {
		i.DNS.close()
	}
	if i.dir != "" {
		_ = os.RemoveAll(i.dir)
	}
}

// Ask sends a request as the person and reads the answer into out: as it
// came into a *[]byte, and as JSON into anything else.
func (i *Instance) Ask(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, i.URL+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	return i.do(r, out)
}

func (i *Instance) do(r *http.Request, out any) error {
	res, err := i.person.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		p := &Problem{Status: res.StatusCode}
		if json.Unmarshal(b, p) != nil || p.Code == "" {
			p.Code, p.Detail = "unexpected", string(b)
		}
		return fmt.Errorf("%s %s: %w", r.Method, r.URL.Path, p)
	}
	switch out := out.(type) {
	case nil:
		return nil
	case *[]byte:
		*out = b
		return nil
	}
	return json.Unmarshal(b, out)
}

// Receive hands in a message as if another server had sent it, and answers
// its id.
func (i *Instance) Receive(ctx context.Context, from, to string, raw []byte) (string, error) {
	ids, err := i.Deliver(ctx, from, []string{to}, raw)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// Deliver hands in a message for several inboxes, and answers its id in each.
func (i *Instance) Deliver(ctx context.Context, from string, to []string, raw []byte) ([]string, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, i.URL+"/v1/ingest", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "message/rfc822")
	r.Header.Set("Authorization", "Bearer "+i.ingest)
	r.Header.Set("Envelope-From", from)
	r.Header.Set("Envelope-To", strings.Join(to, ","))
	var got struct{ IDs []string }
	if err := i.do(r, &got); err != nil {
		return nil, err
	}
	if len(got.IDs) != len(to) {
		return nil, fmt.Errorf("the message from %s was not stored once for %s: %v", from, strings.Join(to, " and "), got.IDs)
	}
	return got.IDs, nil
}

// Sign adds a DKIM signature of a domain to a message, and its key to the
// DNS, so the server finds that the domain sent it.
func (i *Instance) Sign(raw []byte, domain string) ([]byte, error) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	i.signed++
	selector := fmt.Sprintf("run%d", i.signed)
	i.DNS.TXT(selector+"._domainkey."+domain, "v=DKIM1; k=ed25519; p="+base64.StdEncoding.EncodeToString(public))
	var out bytes.Buffer
	err = dkim.Sign(&out, bytes.NewReader(raw), &dkim.SignOptions{Domain: domain, Selector: selector, Signer: key})
	return out.Bytes(), err
}

// Send hands copies of a message to the SMTP port, one after the other on
// one connection, and answers the replies that refused one. The bytes of
// tail follow each copy before the end of the data, as they are, so a
// server that takes them for the end reads more commands after it.
func (i *Instance) Send(ctx context.Context, from, to string, raw []byte, tail string, copies int) ([]string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", i.SMTP)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(started)); err != nil {
		return nil, err
	}
	c := textproto.NewConn(conn)
	if _, _, err := c.ReadResponse(220); err != nil {
		return nil, err
	}
	ask := func(want int, line string) error {
		if err := c.PrintfLine("%s", line); err != nil {
			return err
		}
		_, _, err := c.ReadResponse(want)
		return err
	}
	data := strings.ReplaceAll(string(raw), "\r\n.", "\r\n..") + tail
	_, domain, _ := strings.Cut(from, "@")
	if err := ask(250, "EHLO mail."+domain); err != nil {
		return nil, err
	}
	var refusals []string
	for range copies {
		err := ask(250, "MAIL FROM:<"+from+">")
		for _, step := range []struct {
			want int
			line string
		}{{250, "RCPT TO:<" + to + ">"}, {354, "DATA"}, {250, data + "\r\n."}} {
			if err == nil {
				err = ask(step.want, step.line)
			}
		}
		if refused := new(textproto.Error); errors.As(err, &refused) {
			refusals = append(refusals, fmt.Sprintf("%d %s", refused.Code, refused.Msg))
			err = ask(250, "RSET")
		}
		if err != nil {
			return nil, err
		}
	}
	if err := c.PrintfLine("QUIT"); err != nil {
		return nil, err
	}
	_, err = io.Copy(io.Discard, conn)
	return refusals, err
}

// Message reads a message whole, with what the relay got of it when it left
// the instance.
func (i *Instance) Message(ctx context.Context, id string) (m Message, err error) {
	if err = i.Ask(ctx, "GET", "/v1/messages/"+id, nil, &m); err == nil && m.Status == "sent" {
		m.Left, err = i.relay.message(id + "@" + hostname)
	}
	return m, err
}

// Messages lists the messages of an inbox, oldest first.
func (i *Instance) Messages(ctx context.Context, address string) ([]Summary, error) {
	var all []Summary
	for cursor := ""; ; {
		var page struct {
			Data       []Summary
			NextCursor string `json:"next_cursor"`
		}
		q := url.Values{"inbox": {address}, "limit": {"100"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if err := i.Ask(ctx, "GET", "/v1/messages?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if cursor = page.NextCursor; cursor == "" {
			slices.Reverse(all)
			return all, nil
		}
	}
}

// AddDomain makes the server receive the mail of a domain. The server
// stores the domain and then asks DNS for its records, and this does not
// wait for that.
func (i *Instance) AddDomain(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, started)
	defer cancel()
	refused := make(chan error, 1)
	go func() { refused <- i.Ask(ctx, "POST", "/v1/domains", map[string]string{"name": name}, nil) }()
	for {
		var known struct{ Data []struct{ Name string } }
		if err := i.Ask(ctx, "GET", "/v1/domains", nil, &known); err != nil {
			return err
		}
		if slices.ContainsFunc(known.Data, func(d struct{ Name string }) bool { return d.Name == name }) {
			return nil
		}
		select {
		case err := <-refused:
			if err != nil {
				return err
			}
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Connect signs an agent in with OAuth, as a person allows it in the
// console, and answers its token. The agent may read and write in one
// inbox, within limits when a value that is not nil gives them.
func (i *Instance) Connect(ctx context.Context, inbox string, limits any) (string, error) {
	var client struct {
		ID string `json:"client_id"`
	}
	if err := i.Ask(ctx, "POST", "/oauth/register", map[string]any{"client_name": "Agent under test", "redirect_uris": []string{callback}}, &client); err != nil {
		return "", err
	}
	verifier := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	var allowed struct {
		RedirectTo string `json:"redirect_to"`
	}
	consent := map[string]any{
		"client_id": client.ID, "redirect_uri": callback, "code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]), "code_challenge_method": "S256",
		"allow": true, "access": "send", "inboxes": []string{inbox},
	}
	if limits != nil {
		consent["limits"] = limits
	}
	if err := i.Ask(ctx, "POST", "/v1/consent", consent, &allowed); err != nil {
		return "", err
	}
	back, err := url.Parse(allowed.RedirectTo)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "client_id": {client.ID}, "redirect_uri": {callback}, "code_verifier": {verifier}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, i.URL+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Access string `json:"access_token"`
	}
	if err := i.do(r, &token); err != nil {
		return "", err
	}
	return token.Access, nil
}

// Tail keeps the last Max bytes written to it.
type Tail struct {
	Max int

	mu sync.Mutex
	b  []byte
}

func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if extra := len(t.b) - t.Max; extra > 0 {
		t.b = append([]byte(nil), t.b[extra:]...)
	}
	return len(p), nil
}

func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
