package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/store"
)

type instance struct {
	t   *testing.T
	s   *inbox.Service
	url string
}

func start(t *testing.T) instance {
	t.Helper()
	return startWith(t, config.Config{Relay: &config.Relay{Addr: "127.0.0.1:1"}})
}

func startWith(t *testing.T, cfg config.Config) instance {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	at := "http://" + srv.Listener.Addr().String()
	cfg.PublicURL = at
	s := inboxtest.New(t, cfg, inboxtest.Zone{"example.com": "v=spf1 ip4:192.0.2.1 -all"})
	h, err := New(s, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.Start()
	t.Cleanup(srv.Close)
	return instance{t, s, at}
}

func (i instance) key(access string, inboxes ...string) string {
	i.t.Helper()
	_, secret, err := i.s.CreateKey(i.t.Context(), inboxtest.Person, "test", access, inboxes, store.Limits{})
	if err != nil {
		i.t.Fatal(err)
	}
	return secret
}

type reply struct {
	status int
	header http.Header
	body   string
}

func (r reply) into(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.body), v); err != nil {
		t.Fatalf("%v in %s", err, r.body)
	}
}

func (r reply) code() string {
	var p Problem
	_ = json.Unmarshal([]byte(r.body), &p)
	return p.Code
}

func (i instance) ask(c *http.Client, method, path, key, body string, headers ...string) reply {
	i.t.Helper()
	req, err := http.NewRequestWithContext(i.t.Context(), method, i.url+path, strings.NewReader(body))
	if err != nil {
		i.t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for n := 0; n < len(headers); n += 2 {
		req.Header.Set(headers[n], headers[n+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		i.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		i.t.Fatal(err)
	}
	if strings.HasPrefix(path, "/v1/") && bytes.Contains(b, []byte(":null")) {
		i.t.Errorf("%s %s answers a null, which its schema does not allow: %s", method, path, b)
	}
	return reply{resp.StatusCode, resp.Header, string(b)}
}

func (i instance) browser() *http.Client {
	i.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		i.t.Fatal(err)
	}
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := json.Marshal(Credentials{inboxtest.Person.Name, inboxtest.Password})
	if r := i.ask(c, "POST", "/v1/login", "", string(body)); r.status != http.StatusNoContent {
		i.t.Fatalf("log in: %d %s", r.status, r.body)
	}
	return c
}

// join logs in somebody who was invited.
func (i instance) join(email, role string, inboxes ...string) *http.Client {
	i.t.Helper()
	_, session := inboxtest.Join(i.t, i.s, email, role, inboxes...)
	jar, err := cookiejar.New(nil)
	if err != nil {
		i.t.Fatal(err)
	}
	at, err := url.Parse(i.url)
	if err != nil {
		i.t.Fatal(err)
	}
	jar.SetCookies(at, []*http.Cookie{{Name: "inbox", Value: session}})
	return &http.Client{Jar: jar}
}

func (i instance) receive(to, from, rest string) string {
	i.t.Helper()
	ids, err := i.s.Receive(i.t.Context(), inbox.Envelope{Envelope: mailauth.Envelope{IP: netip.MustParseAddr("192.0.2.1"), From: from}, To: []string{to}}, strings.NewReader("From: "+from+"\r\nTo: "+to+"\r\n"+rest))
	if err != nil || len(ids) != 1 {
		i.t.Fatalf("received %v, %v", ids, err)
	}
	return ids[0]
}

func TestDocumentIsCurrent(t *testing.T) {
	t.Parallel()
	got, err := Document("v1")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := json.Indent(&b, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(b.String()) != strings.TrimSpace(string(want)) {
		t.Error("openapi.json is old; run: just gen")
	}
}

func TestEveryOperationNeedsItsAccess(t *testing.T) {
	t.Parallel()
	i := start(t)
	doc := (&server{Service: i.s}).api(http.NewServeMux()).OpenAPI()
	keys := map[string]string{"read": i.key("read"), "send": i.key("send"), "manage": i.key("manage"), "ingest": i.key("ingest"), "returns": i.key("returns"), "": "", "wrong": "ibx_wrong"}
	people := map[string]*http.Client{"a reader": i.join("reader@example.com", store.RoleReader), "an approver": i.join("approver@example.com", store.RoleApprover), "an administrator": i.join("admin@example.com", store.RoleAdmin)}
	allowed := map[string][]string{
		known:     {"read", "send", "manage", "ingest", "returns", "a reader", "an approver", "an administrator"},
		"read":    {"read", "send", "manage", "a reader", "an approver", "an administrator"},
		"send":    {"send", "manage", "an approver", "an administrator"},
		"manage":  {"manage", "an administrator"},
		"ingest":  {"ingest", "an administrator"},
		"returns": {"returns", "an administrator"},
		original:  {"manage", "a reader", "an approver", "an administrator"},
		discard:   {"manage", "an approver", "an administrator"},
		person:    {"a reader", "an approver", "an administrator"},
		approver:  {"an approver", "an administrator"},
		admin:     {"an administrator"},
	}
	count := 0
	for path, item := range doc.Paths {
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			access := accessOf(item, method)
			if access == "" || access == anyone {
				continue
			}
			count++
			p := strings.NewReplacer("{index}", "0", "{inbox}", "none", "{id}", "none", "{name}", "none").Replace(path)
			check := func(name string, r reply) {
				denied := r.status == http.StatusUnauthorized || r.status == http.StatusForbidden
				if denied == slices.Contains(allowed[access], name) {
					t.Errorf("%s %s needs %s and answers %d to %q", method, path, access, r.status, name)
				}
			}
			for name, key := range keys {
				check(name, i.ask(http.DefaultClient, method, p, key, ""))
			}
			for name, c := range people {
				check(name, i.ask(c, method, p, "", ""))
			}
		}
	}
	if count < 30 {
		t.Errorf("checked %d operations, want them all", count)
	}
}

func TestWithoutAPasskeyThereIsOnlyTheAccount(t *testing.T) {
	t.Parallel()
	i := start(t)
	i.s.Passkeys = passkey.New("https://inbox.example")
	bare := i.join("admin@example.com", store.RoleAdmin)
	doc := (&server{Service: i.s}).api(http.NewServeMux()).OpenAPI()
	if err := i.s.DB.Write(t.Context(), func(q store.Q) error { return store.SetSetting(t.Context(), q, "passkeys_required", "everyone") }); err != nil {
		t.Fatal(err)
	}
	var open []string
	for path, item := range doc.Paths {
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			if access := accessOf(item, method); access == "" || access == anyone {
				continue
			}
			p := strings.NewReplacer("{index}", "0", "{inbox}", "none", "{id}", "none", "{name}", "none").Replace(path)
			if r := i.ask(bare, method, p, "", ""); r.code() != "add_passkey" {
				open = append(open, method+" "+path)
			}
		}
	}
	slices.Sort(open)
	want := []string{
		"DELETE /v1/account/passkeys/{id}", "GET /v1/account", "PATCH /v1/account", "POST /v1/account/logout-elsewhere", "POST /v1/account/passkeys",
		"POST /v1/account/passkeys/challenge", "POST /v1/account/password", "POST /v1/account/proof",
	}
	if !slices.Equal(open, want) {
		t.Errorf("open without a passkey:\n%s", strings.Join(open, "\n"))
	}
	if r := i.ask(bare, "PATCH", "/v1/account", "", `{"notices":true}`); r.status != http.StatusForbidden || r.code() != "add_passkey" {
		t.Errorf("notices without a passkey: %d %s", r.status, r.body)
	}
	if r := i.ask(bare, "POST", "/v1/logout", "", ""); r.status != http.StatusNoContent {
		t.Errorf("log out: %d %s", r.status, r.body)
	}
}

func TestSessionRequests(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	if r := i.ask(c, "GET", "/v1/instance", "", ""); r.status != 200 || !strings.Contains(r.body, inboxtest.Person.Name) {
		t.Errorf("instance: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/inboxes", "", `{"address":"a"}`, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); r.status != http.StatusForbidden || r.code() != "cross_origin" {
		t.Errorf("a request from another site: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/inboxes", "", `{"address":"a"}`, "Sec-Fetch-Site", "same-origin"); r.status != http.StatusCreated {
		t.Errorf("a request from the console: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/logout", "", ""); r.status != http.StatusNoContent {
		t.Errorf("log out: %d", r.status)
	}
	if r := i.ask(c, "GET", "/v1/instance", "", ""); r.status != http.StatusUnauthorized {
		t.Errorf("after logging out: %d", r.status)
	}
}

func TestSending(t *testing.T) {
	t.Parallel()
	const ingest = "0123456789abcdef0123456789abcdef"
	i := startWith(t, config.Config{IngestKey: ingest})
	relay, c := inboxtest.NewRelay(t), i.browser()
	var v Sending
	if i.ask(c, "GET", "/v1/sending", "", "").into(t, &v); v.Mode != "off" || v.Fixed {
		t.Errorf("at first: %+v", v)
	}
	body := func(password string) string {
		return fmt.Sprintf(`{"mode":"relay","service":"ses","host":"127.0.0.1","port":%d,"security":"none","username":%q,"password":%q}`, relay.Port, inboxtest.Login, password)
	}
	if r := i.ask(c, "PUT", "/v1/sending", "", body("wrong")); r.status != http.StatusUnprocessableEntity || r.code() != "relay_refused" {
		t.Errorf("a wrong password: %d %s", r.status, r.body)
	}
	r := i.ask(c, "PUT", "/v1/sending", "", body(inboxtest.Login))
	r.into(t, &v)
	if r.status != http.StatusOK || v.Mode != "relay" || v.Port != relay.Port || v.Service != "ses" || !v.HasPassword || strings.Contains(r.body, `"password"`) {
		t.Fatalf("a relay that answers: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/sending/test", "", `{}`); r.status != http.StatusOK || len(relay.Sent()) != 1 {
		t.Fatalf("the test: %d %s", r.status, r.body)
	}
	m := relay.Sent()[0]
	r = i.ask(http.DefaultClient, "POST", "/v1/ingest", ingest, m.Raw, "Content-Type", "message/rfc822", "Envelope-To", m.To[0])
	if r.status != http.StatusCreated || !strings.Contains(r.body, `"ids":[]`) {
		t.Errorf("the test comes back: %d %s", r.status, r.body)
	}
	if i.ask(c, "GET", "/v1/sending", "", "").into(t, &v); v.Test == nil || v.Test.ArrivedAt == nil || v.Test.Authentication == nil {
		t.Errorf("after the test came back: %+v", v.Test)
	}
	if r := i.ask(http.DefaultClient, "GET", "/v1/inboxes", ingest, ""); r.status != http.StatusForbidden {
		t.Errorf("INBOX_INGEST_KEY lists inboxes: %d", r.status)
	}
	if r := i.ask(c, "DELETE", "/v1/sending", "", ""); r.status != http.StatusNoContent {
		t.Errorf("turning it off: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/sending/test", "", `{}`); r.code() != "no_relay" {
		t.Errorf("a test without a relay: %d %s", r.status, r.body)
	}
}

func TestWaitsEndBeforeCloudflareCutsThem(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	if got := seconds(marked(ctx, http.Header{}), 300); got != 300*time.Second {
		t.Errorf("a direct request waits %s", got)
	}
	if got := seconds(marked(ctx, http.Header{"Cf-Ray": {"8a1b2c3d4e5f"}}), 300); got != longestProxied*time.Second {
		t.Errorf("a request through Cloudflare waits %s", got)
	}
}

func TestLoginIsLimited(t *testing.T) {
	t.Parallel()
	i := start(t)
	var last reply
	for range 8 {
		last = i.ask(http.DefaultClient, "POST", "/v1/login", "", `{"email":"a@example.com","password":"x"}`)
	}
	if last.status != http.StatusTooManyRequests || last.header.Get("Retry-After") != "12" {
		t.Errorf("the eighth attempt answers %d %v, want 429 and Retry-After", last.status, last.header)
	}
}

func TestClientAddress(t *testing.T) {
	t.Parallel()
	s := &server{Service: &inbox.Service{Config: config.Config{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}}}
	for _, tc := range []struct{ remote, forwarded, want string }{
		{"192.0.2.1:1", "198.51.100.1", "192.0.2.1"},
		{"10.0.0.1:1", "198.51.100.1", "198.51.100.1"},
		{"10.0.0.1:1", "203.0.113.9, 198.51.100.1, 10.0.0.2", "198.51.100.1"},
		{"10.0.0.1:1", "", "10.0.0.1"},
		{"10.0.0.1:1", "nonsense", "10.0.0.1"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
		r.RemoteAddr = tc.remote
		r.Header.Set("X-Forwarded-For", tc.forwarded)
		if got := s.client(r).String(); got != tc.want {
			t.Errorf("%s with %q: got %s, want %s", tc.remote, tc.forwarded, got, tc.want)
		}
	}
}

func TestRESTFlow(t *testing.T) {
	t.Parallel()
	i := start(t)
	key := i.key("manage")
	c := http.DefaultClient
	var box Inbox
	r := i.ask(c, "POST", "/v1/inboxes", key, `{"address":"signup","name":"Sign up"}`)
	if r.into(t, &box); r.status != http.StatusCreated || box.Address != "signup@inbox.example" || box.SendPolicy != "approval" {
		t.Fatalf("create: %d %s", r.status, r.body)
	}
	raw := "From: ana@example.com\r\nTo: Signup+tag@inbox.example\r\nSubject: Welcome\r\nMessage-ID: <1@x>\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/html\r\n\r\n<p>Your code is <b>482913</b></p><img src=https://t.example/p.gif>\r\n--b\r\nContent-Type: text/html\r\nContent-Disposition: attachment; filename=\"a.html\"\r\n\r\n<script>1</script>\r\n--b--\r\n"
	r = i.ask(c, "POST", "/v1/ingest", i.key("ingest"), raw, "Content-Type", "message/rfc822", "Client-IP", "192.0.2.1", "Envelope-From", "ana@example.com")
	var got Ingested
	if r.into(t, &got); r.status != http.StatusCreated || len(got.IDs) != 1 {
		t.Fatalf("ingest: %d %s", r.status, r.body)
	}
	var waited Waited
	r = i.ask(c, "GET", "/v1/inboxes/signup@inbox.example/wait?from=example.com&timeout=1", key, "")
	if r.into(t, &waited); waited.Message == nil || waited.Message.Codes[0] != "482913" || waited.Message.Authentication.Result != "pass" {
		t.Fatalf("wait: %d %s", r.status, r.body)
	}
	id := waited.Message.ID
	for _, after := range []string{id, waited.Cursor} {
		var next Waited
		r = i.ask(c, "GET", "/v1/inboxes/"+box.ID+"/wait?timeout=1&after="+after, key, "")
		if r.into(t, &next); !next.TimedOut || next.Cursor != waited.Cursor {
			t.Errorf("wait after the last message: %s", r.body)
		}
	}
	if r = i.ask(c, "GET", "/v1/messages/"+id+"/html", key, ""); !strings.Contains(r.body, "482913") || !strings.Contains(r.header.Get("Content-Security-Policy"), "sandbox; default-src 'none'") {
		t.Errorf("html: %v %s", r.header, r.body)
	}
	if r = i.ask(c, "GET", "/v1/messages/"+id+"/raw", key, ""); r.body != raw {
		t.Errorf("raw: %q", r.body)
	}
	if r = i.ask(c, "GET", "/v1/messages/"+id+"/attachments/0", key, ""); r.body != "<script>1</script>" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "attachment; filename=a.html") {
		t.Errorf("attachment: %v %q", r.header, r.body)
	}
	if r = i.ask(c, "GET", "/v1/messages/"+id+"/attachments/1", key, ""); r.status != http.StatusNotFound {
		t.Errorf("a missing attachment: %d", r.status)
	}
	answer := `{"in_reply_to":"` + id + `","text":"Thanks","attachments":[{"filename":"a.txt","content":"` + base64.StdEncoding.EncodeToString([]byte("hi")) + `"}]}`
	var sent, again inbox.Message
	r = i.ask(c, "POST", "/v1/messages", key, answer, "Idempotency-Key", "k")
	if r.into(t, &sent); r.status != http.StatusCreated || sent.Status != "waiting_approval" || sent.Subject != "Re: Welcome" || sent.To[0].Address != "ana@example.com" {
		t.Fatalf("answer: %d %s", r.status, r.body)
	}
	if r = i.ask(c, "POST", "/v1/messages", key, answer, "Idempotency-Key", "k"); r.status != http.StatusCreated {
		t.Fatalf("answer again: %d %s", r.status, r.body)
	}
	if r.into(t, &again); again.ID != sent.ID {
		t.Errorf("the repeated request made %s, want %s", again.ID, sent.ID)
	}
	var page MessageList
	r = i.ask(c, "GET", "/v1/messages?limit=1", key, "")
	if r.into(t, &page); len(page.Data) != 1 || page.Data[0].ID != sent.ID {
		t.Errorf("first page: %s", r.body)
	}
	var last MessageList
	r = i.ask(c, "GET", "/v1/messages?limit=1&cursor="+page.NextCursor, key, "")
	if r.into(t, &last); len(last.Data) != 1 || last.Data[0].ID != id || last.NextCursor != "" {
		t.Errorf("second page, the last one: %s", r.body)
	}
	var told MessageHistory
	r = i.ask(c, "GET", "/v1/messages/"+id+"/history", key, "")
	if r.into(t, &told); r.status != http.StatusOK || len(told.Data) != 1 || told.Data[0].Kind != "received" || told.Data[0].ActorKind != "system" || told.Data[0].Evidence.Via != "ingest" || told.Data[0].Evidence.Authentication.SPF != "pass" {
		t.Errorf("history of the received message: %d %s", r.status, r.body)
	}
	person := i.browser()
	if r = i.ask(person, "POST", "/v1/messages/"+sent.ID+"/approve", "", `{"note":"Checked the order"}`, "Origin", i.url); r.status != http.StatusOK {
		t.Fatalf("approve with a note: %d %s", r.status, r.body)
	}
	var approved inbox.Message
	if r.into(t, &approved); approved.DecidedAt == nil || approved.Note != "" || !approved.CreatedAt.Equal(sent.CreatedAt) {
		t.Errorf("approved: %s", r.body)
	}
	r = i.ask(c, "GET", "/v1/messages/"+sent.ID+"/history", key, "")
	if r.into(t, &told); len(told.Data) != 3 || told.Data[0].Kind != "written" || told.Data[0].ActorKind != "api_key" || told.Data[0].Actor != "test" || told.Data[1].Kind != "waiting_approval" || told.Data[1].Evidence.Reason == "" ||
		told.Data[2].Kind != "approved" || told.Data[2].Actor != inboxtest.Person.Name || told.Data[2].Evidence.Note != "Checked the order" {
		t.Errorf("history of the approved message: %s", r.body)
	}
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "other", ""); err != nil {
		t.Fatal(err)
	}
	if r = i.ask(c, "GET", "/v1/messages/"+id+"/history", i.key("read", "other@inbox.example"), ""); r.code() != "not_found" {
		t.Errorf("a key of another inbox reads the history: %d %s", r.status, r.body)
	}
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, "other@inbox.example", inbox.Rules{ReceivePolicy: new("trusted")}); err != nil {
		t.Fatal(err)
	}
	forged := i.receive("other@inbox.example", "eva@example.com", "Subject: Hi\r\n\r\nhi")
	if r = i.ask(c, "GET", "/v1/messages/"+forged+"/history", key, ""); r.code() != "held" {
		t.Errorf("a key reads the history of a held message: %d %s", r.status, r.body)
	}
	if r = i.ask(person, "POST", "/v1/messages/"+forged+"/release", "", "", "Origin", i.url); r.status != http.StatusOK {
		t.Errorf("release without a note: %d %s", r.status, r.body)
	}
	r = i.ask(person, "GET", "/v1/messages/"+forged+"/history", "", "")
	if r.into(t, &told); len(told.Data) != 3 || told.Data[2].Kind != "released" || told.Data[2].ActorKind != "person" || told.Data[2].Evidence.Reason == "" {
		t.Errorf("history of the released message: %s", r.body)
	}
	for _, tc := range []struct{ method, path, body, code string }{
		{"POST", "/v1/inboxes", `{"address":"signup"}`, "address_taken"},
		{"POST", "/v1/inboxes", `{"unknown":"x"}`, "invalid"},
		{"POST", "/v1/messages", `{"text":"x","to":["a@example.com"]}`, "invalid"},
		{"POST", "/v1/messages", `{"text":"x","from":"signup@inbox.example","to":["nobody@inbox.example"]}`, "unknown_recipient"},
		{"GET", "/v1/messages?statu=held", "", "invalid"},
		{"GET", "/v1/messages?cursor=!", "", "invalid"},
		{"PATCH", "/v1/inboxes/signup@inbox.example", `{"send_policy":"anyone"}`, "person_required"},
		{"GET", "/v1/messages/none", "", "not_found"},
		{"GET", "/v1/messages?status=held", "", "held"},
		{"GET", "/v1/nothing", "", "not_found"},
		{"PUT", "/v1/inboxes", "{}", "method_not_allowed"},
		{"POST", "/v1/messages", "{", "bad_request"},
	} {
		if r := i.ask(c, tc.method, tc.path, key, tc.body); r.code() != tc.code || r.header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s %s %s: %d %s, want %s", tc.method, tc.path, tc.body, r.status, r.body, tc.code)
		}
	}
	if r := i.ask(c, "PUT", "/v1/inboxes", key, "{}"); r.header.Get("Allow") != "GET, POST" {
		t.Errorf("a method the path does not have: %d %v", r.status, r.header)
	}
	if r := i.ask(c, "POST", "/v1/messages", key, "x", "Content-Type", "text/plain"); r.code() != "unsupported_media_type" {
		t.Errorf("a body of another type: %d %s", r.status, r.body)
	}
	for path, want := range map[string]string{"/healthz": "ok", "/llms.txt": i.url + "/mcp", "/openapi.json": "sendMessage"} {
		if r := i.ask(c, "GET", path, "", ""); r.status != 200 || !strings.Contains(r.body, want) {
			t.Errorf("%s: %d %.80s", path, r.status, r.body)
		}
	}
}

func (i instance) connect(c *http.Client, access string, inboxes ...string) map[string]any {
	i.t.Helper()
	const redirect = "http://127.0.0.1:9999/callback"
	r := i.ask(http.DefaultClient, "POST", "/oauth/register", "", `{"client_name":"Claude Code","redirect_uris":["http://127.0.0.1:1/callback"]}`)
	var client struct {
		ID string `json:"client_id"`
	}
	r.into(i.t, &client)
	q := url.Values{"response_type": {"code"}, "client_id": {client.ID}, "redirect_uri": {redirect}, "code_challenge": {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}, "code_challenge_method": {"S256"}, "scope": {"mcp"}, "state": {"s"}, "resource": {i.url + "/mcp"}}
	r = i.ask(c, "GET", "/oauth/authorize?"+q.Encode(), "", "")
	if !strings.HasPrefix(r.header.Get("Location"), "/authorize?") {
		i.t.Fatalf("authorize: %d %v", r.status, r.header)
	}
	var consent Consent
	r = i.ask(c, "GET", "/v1/consent?"+url.Values{"client_id": {client.ID}, "redirect_uri": {redirect}}.Encode(), "", "")
	if r.into(i.t, &consent); consent.Name != "Claude Code" || consent.Host != "this device" {
		i.t.Fatalf("consent: %s", r.body)
	}
	body, _ := json.Marshal(ConsentAnswer{Authorization{client.ID, redirect, q.Get("code_challenge"), "S256", "mcp", i.url + "/mcp", "s"}, true, access, inboxes, store.Limits{}})
	var result ConsentResult
	r = i.ask(c, "POST", "/v1/consent", "", string(body))
	r.into(i.t, &result)
	u, err := url.Parse(result.RedirectTo)
	if err != nil || u.Query().Get("state") != "s" || u.Query().Get("iss") != i.url {
		i.t.Fatalf("answer: %s", r.body)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {client.ID}, "redirect_uri": {redirect}, "code": {u.Query().Get("code")}, "code_verifier": {"dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"}}
	r = i.ask(http.DefaultClient, "POST", "/oauth/token", "", form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	var tokens map[string]any
	if r.into(i.t, &tokens); r.status != http.StatusOK {
		i.t.Fatalf("token: %d %s", r.status, r.body)
	}
	return tokens
}

func TestRenewWithoutMetadata(t *testing.T) {
	t.Parallel()
	i := start(t)
	refresh, _ := i.connect(i.browser(), "read")["refresh_token"].(string)
	agents, err := i.s.Agents(t.Context(), inboxtest.Person)
	if err != nil || len(agents) != 1 {
		t.Fatalf("agents: %v %v", agents, err)
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {agents[0].ClientID}, "refresh_token": {refresh}}
	r := i.ask(http.DefaultClient, "POST", "/token", "", form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	if r.status != http.StatusOK || !strings.Contains(r.body, "access_token") {
		t.Errorf("renew at /token: %d %s", r.status, r.body)
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func call(t *testing.T, c *mcp.ClientSession, name string, args any) (map[string]any, bool) {
	t.Helper()
	r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text, ok := r.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: %T", name, r.Content[0])
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(text.Text), &v); err != nil {
		t.Fatalf("%s: %v in %s", name, err, text.Text)
	}
	return v, r.IsError
}

func TestMCP(t *testing.T) {
	t.Parallel()
	i := start(t)
	r := i.ask(http.DefaultClient, "POST", "/mcp", i.key("manage"), "{}")
	if r.status != http.StatusUnauthorized || !strings.Contains(r.header.Get("WWW-Authenticate"), i.url+"/.well-known/oauth-protected-resource/mcp") {
		t.Errorf("an API key on /mcp: %d %v", r.status, r.header)
	}
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "private", ""); err != nil {
		t.Fatal(err)
	}
	tokens := i.connect(i.browser(), "send", mine.ID)
	access, _ := tokens["access_token"].(string)
	if r := i.ask(http.DefaultClient, "GET", "/v1/inboxes", access, ""); r.status != http.StatusUnauthorized {
		t.Errorf("an agent token on /v1: %d", r.status)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	c, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: i.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(access)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, icon := range c.InitializeResult().ServerInfo.Icons {
		if name, ours := strings.CutPrefix(icon.Source, i.url+"/"); !ours {
			t.Errorf("an icon outside the instance: %s", icon.Source)
		} else if _, err := os.Stat("../../console/public/" + name); err != nil {
			t.Errorf("an icon that the console does not have: %v", err)
		}
	}
	list, err := c.ListTools(t.Context(), nil)
	if err != nil || len(list.Tools) != 12 {
		t.Fatalf("%d tools, %v", len(list.Tools), err)
	}
	if v, _ := call(t, c, "list_inboxes", nil); len(v["inboxes"].([]any)) != 1 { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("inboxes: %v", v)
	}
	for name, args := range map[string]map[string]any{"create_inbox": {}, "delete_inbox": {"inbox": "agent@inbox.example"}} {
		if v, failed := call(t, c, name, args); !failed || v["code"] != "forbidden" {
			t.Errorf("%s with send access: %v", name, v)
		}
	}
	v, _ := call(t, c, "wait_for_message", map[string]any{"inbox": "agent@inbox.example", "timeout_seconds": 1})
	if v["timed_out"] != true || v["cursor"] == nil {
		t.Errorf("wait on an empty inbox: %v", v)
	}
	id := i.receive("agent@inbox.example", "ana@example.com", "Subject: Hi\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n\r\nYour code is 4821\r\n--b\r\nContent-Type: text/csv; name=a.csv\r\n\r\na,b\r\n--b--")
	v, _ = call(t, c, "wait_for_message", map[string]any{"inbox": "agent@inbox.example", "timeout_seconds": 5, "after": v["cursor"]})
	got, _ := v["message"].(map[string]any)
	if got["id"] != id || got["notice"] != untrusted || got["sender_verified"] != true || got["codes"].([]any)[0] != "4821" { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("wait: %v", v)
	}
	if v, _ := call(t, c, "get_attachment", map[string]any{"message_id": id, "index": 0}); said(v, "text") != "a,b" {
		t.Errorf("attachment: %v", v)
	}
	answer := map[string]any{"in_reply_to": id, "text": "Thanks", "idempotency_key": "k"}
	v, _ = call(t, c, "send_message", answer)
	if v["status"] != "waiting_approval" || v["reason"] == "" || fmt.Sprint(v["to"]) != "[ana@example.com]" || v["url"] != fmt.Sprintf("%s/threads/%v#%v", i.url, v["thread_id"], v["id"]) {
		t.Errorf("send: %v", v)
	}
	if again, _ := call(t, c, "send_message", answer); again["id"] != v["id"] {
		t.Errorf("sending again with the key: %v", again)
	}
	if r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_messages", Arguments: map[string]any{"status": "held"}}); err == nil && !r.IsError {
		t.Errorf("listing held messages: %+v", r)
	}
	decided := make(chan map[string]any, 1)
	go func() {
		r, _ := call(t, c, "get_message", map[string]any{"message_id": v["id"], "wait_seconds": 5})
		decided <- r
	}()
	time.Sleep(20 * time.Millisecond)
	if _, err := i.s.Reject(t.Context(), inboxtest.Person, fmt.Sprint(v["id"]), "Ask first"); err != nil {
		t.Fatal(err)
	}
	if r := <-decided; r["status"] != "rejected" || r["note"] != "Ask first" {
		t.Errorf("after the decision: %v", r)
	}
	if h, _ := call(t, c, "get_message_history", map[string]any{"message_id": v["id"]}); h["notice"] == nil || len(h["events"].([]any)) != 3 || h["events"].([]any)[2].(map[string]any)["kind"] != "rejected" { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("history: %v", h)
	}
	if v, _ := call(t, c, "get_thread", map[string]any{"thread_id": v["thread_id"]}); len(v["messages"].([]any)) != 2 { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("thread: %v", v)
	}
	if v, failed := call(t, c, "wait_for_message", map[string]any{"inbox": "private@inbox.example"}); !failed || v["code"] != "not_found" {
		t.Errorf("another inbox: %v", v)
	}
	agents, err := i.s.Agents(t.Context(), inboxtest.Person)
	if err != nil || len(agents) != 1 {
		t.Fatalf("%d agents, %v", len(agents), err)
	}
	if err := i.s.Disconnect(t.Context(), inboxtest.Person, agents[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CallTool(context.WithoutCancel(t.Context()), &mcp.CallToolParams{Name: "list_inboxes"}); err == nil {
		t.Error("a disconnected agent still has access")
	}
}

func TestAnswerEveryone(t *testing.T) {
	t.Parallel()
	i := start(t)
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	id := i.receive("agent@inbox.example", "ana@example.com", "Cc: bo@example.org, AGENT+x@inbox.example\r\nSubject: AW: Hi\r\n\r\nhello")
	key := i.key("send")
	var sent inbox.Message
	r := i.ask(http.DefaultClient, "POST", "/v1/messages", key, `{"in_reply_to":"`+id+`","text":"Thanks"}`)
	if r.into(t, &sent); r.status != http.StatusCreated || len(sent.To) != 1 || len(sent.Cc) != 0 || sent.Subject != "Re: Hi" {
		t.Fatalf("an answer: %d %s", r.status, r.body)
	}
	r = i.ask(http.DefaultClient, "POST", "/v1/messages", key, `{"in_reply_to":"`+id+`","reply_all":true,"text":"Thanks"}`)
	if r.into(t, &sent); r.status != http.StatusCreated || sent.To[0].Address != "ana@example.com" || len(sent.Cc) != 1 || sent.Cc[0].Address != "bo@example.org" {
		t.Fatalf("an answer to everyone: %d %s", r.status, r.body)
	}
	if r = i.ask(http.DefaultClient, "POST", "/v1/messages", key, `{"from":"agent@inbox.example","to":["ana@example.com"],"reply_all":true,"subject":"x","text":"x"}`); r.code() != "invalid" || !strings.Contains(r.body, "reply_all: ") {
		t.Errorf("everyone of no message: %d %s", r.status, r.body)
	}
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, mine.ID, inbox.Rules{SendPolicy: new(store.SendReplies)}); err != nil {
		t.Fatal(err)
	}
	access, _ := i.connect(i.browser(), "send", mine.ID)["access_token"].(string)
	c, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: i.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(access)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	list, _ := call(t, c, "send_message", map[string]any{"in_reply_to": id, "text": "We have:\n\n- **2** lamps\n- 1 cable"})
	if m, err := i.s.Get(t.Context(), inboxtest.Person, fmt.Sprint(list["id"])); err != nil || !m.Formatted || !strings.HasSuffix(m.Text, "\n\nWe have:\n\n- 2 lamps\n- 1 cable") {
		t.Errorf("a list: %+v, %v", m, err)
	}
	if v, _ := call(t, c, "send_message", map[string]any{"in_reply_to": id, "text": "Thanks"}); v["status"] != "queued" || fmt.Sprint(v["to"]) != "[ana@example.com]" || v["cc"] != nil {
		t.Errorf("an answer: %v", v)
	}
	v, _ := call(t, c, "send_message", map[string]any{"in_reply_to": id, "reply_all": true, "text": "Thanks"})
	if v["status"] != "waiting_approval" || fmt.Sprint(v["to"]) != "[ana@example.com]" || fmt.Sprint(v["cc"]) != "[bo@example.org]" || !strings.HasPrefix(fmt.Sprint(v["reason"]), "bo@example.org did not write") {
		t.Errorf("an answer to everyone: %v", v)
	}
}

func TestOAuthRefusals(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	for body, want := range map[string]string{
		`{}`: "invalid_redirect_uri",
		`{"redirect_uris":["http://example.com/cb"]}`:                                               "invalid_redirect_uri",
		`{"redirect_uris":["javascript:alert(1)"]}`:                                                 "invalid_redirect_uri",
		`{"redirect_uris":["https://example.com/cb#x"]}`:                                            "invalid_redirect_uri",
		`{"redirect_uris":["https://example.com/cb"],"token_endpoint_auth_method":"client_secret"}`: "invalid_client_metadata",
		`nonsense`: "invalid_client_metadata",
	} {
		if r := i.ask(http.DefaultClient, "POST", "/oauth/register", "", body); r.status != http.StatusBadRequest || !strings.Contains(r.body, want) {
			t.Errorf("register %s: %d %s", body, r.status, r.body)
		}
	}
	r := i.ask(c, "GET", "/oauth/authorize?response_type=code&client_id=none&redirect_uri=https://evil.example", "", "")
	if r.header.Get("Location") != "/authorize?error=invalid_client" {
		t.Errorf("an unknown client goes to %q", r.header.Get("Location"))
	}
	client, err := i.s.RegisterClient(t.Context(), "x", []string{"https://example.com/cb"})
	if err != nil {
		t.Fatal(err)
	}
	r = i.ask(c, "GET", "/oauth/authorize?response_type=code&client_id="+client.ID+"&redirect_uri=https://example.com/cb&state=s", "", "")
	if to := r.header.Get("Location"); to != "/authorize?error=invalid_request" {
		t.Errorf("a request without PKCE goes to %q", to)
	}
	r = i.ask(c, "GET", "/oauth/authorize?response_type=token&client_id="+client.ID+"&redirect_uri=https://example.com/cb&state=s", "", "")
	if to := r.header.Get("Location"); to != "/authorize?error=unsupported_response_type" {
		t.Errorf("a request for a token goes to %q", to)
	}
}

func TestIngestKeysKeepToTheirInboxes(t *testing.T) {
	t.Parallel()
	i := start(t)
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "mine", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "other", ""); err != nil {
		t.Fatal(err)
	}
	key := i.key("ingest", mine.ID)
	for name, tc := range map[string]struct {
		to, header string
		status     int
	}{
		"its inbox":                  {"mine@inbox.example", "", http.StatusCreated},
		"its inbox in the envelope":  {"x@example.org", "mine@inbox.example", http.StatusCreated},
		"another":                    {"other@inbox.example", "", http.StatusNotFound},
		"another in the envelope":    {"mine@inbox.example", "other@inbox.example", http.StatusNotFound},
		"another beside its own one": {"mine@inbox.example", "mine@inbox.example,other@inbox.example", http.StatusNotFound},
	} {
		headers := []string{"Content-Type", "message/rfc822"}
		if tc.header != "" {
			headers = append(headers, "Envelope-To", tc.header)
		}
		r := i.ask(http.DefaultClient, "POST", "/v1/ingest", key, "From: ana@example.com\r\nSubject: "+name+"\r\nTo: "+tc.to+"\r\n\r\nhi\r\n", headers...)
		if r.status != tc.status {
			t.Errorf("%s: %d %s, want %d", name, r.status, r.body, tc.status)
		}
	}
}

func TestPages(t *testing.T) {
	t.Parallel()
	i := start(t)
	c, key := http.DefaultClient, i.key("manage")
	for _, a := range []string{"a", "b", "c"} {
		if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, a, "Name "+a); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for path := "/v1/inboxes?limit=2"; path != ""; {
		var page InboxList
		i.ask(c, "GET", path, key, "").into(t, &page)
		for _, b := range page.Data {
			got = append(got, b.Address)
		}
		if path = ""; page.NextCursor != "" {
			path = "/v1/inboxes?limit=2&cursor=" + url.QueryEscape(page.NextCursor)
		}
	}
	if want := "a@inbox.example b@inbox.example c@inbox.example"; strings.Join(got, " ") != want {
		t.Errorf("inboxes: %v, want %s", got, want)
	}
	var found InboxList
	if i.ask(c, "GET", "/v1/inboxes?q=name+b", key, "").into(t, &found); len(found.Data) != 1 || found.Data[0].Address != "b@inbox.example" {
		t.Errorf("found %+v", found)
	}
	first := i.receive("a@inbox.example", "ana@example.com", "Message-ID: <1@x>\r\n\r\none")
	second := i.receive("a@inbox.example", "ana@example.com", "Message-ID: <2@x>\r\nReferences: <1@x>\r\n\r\ntwo")
	third := i.receive("a@inbox.example", "ana@example.com", "Message-ID: <3@x>\r\nReferences: <1@x> <2@x>\r\n\r\nthree")
	m, err := i.s.Get(t.Context(), inboxtest.Person, first)
	if err != nil {
		t.Fatal(err)
	}
	var end, begin WholeThread
	i.ask(c, "GET", "/v1/threads/"+m.ThreadID+"?limit=2", key, "").into(t, &end)
	if len(end.Data) != 2 || end.Data[0].ID != second || end.Data[1].ID != third || end.NextCursor == "" {
		t.Fatalf("the end of the thread: %+v", end)
	}
	i.ask(c, "GET", "/v1/threads/"+m.ThreadID+"?limit=2&cursor="+end.NextCursor, key, "").into(t, &begin)
	if len(begin.Data) != 1 || begin.Data[0].ID != first || begin.NextCursor != "" {
		t.Errorf("its start: %+v", begin)
	}
}

func TestMeAndWebhooks(t *testing.T) {
	t.Parallel()
	i := start(t)
	c, key := http.DefaultClient, i.key("manage")
	var me Me
	if i.ask(c, "GET", "/v1/me", key, "").into(t, &me); me.Kind != "api_key" || me.Name != "test" || me.Access != "manage" || len(me.Inboxes) != 0 {
		t.Errorf("the key is %+v", me)
	}
	if i.ask(i.browser(), "GET", "/v1/me", "", "").into(t, &me); me.Kind != "person" || me.Name != inboxtest.Person.Name {
		t.Errorf("the person is %+v", me)
	}
	var made CreatedWebhook
	if r := i.ask(c, "POST", "/v1/webhooks", key, `{"url":"https://example.com/a","events":["message.received"]}`); r.status != http.StatusCreated {
		t.Fatalf("create: %d %s", r.status, r.body)
	} else {
		r.into(t, &made)
	}
	var got Webhook
	r := i.ask(c, "PATCH", "/v1/webhooks/"+made.ID, key, `{"url":"https://example.com/b","enabled":false}`)
	if r.into(t, &got); got.URL != "https://example.com/b" || got.DisabledReason == "" || got.Status != "off" || got.DisabledAt == nil || got.LastError != "" || len(got.Events) != 1 {
		t.Errorf("change: %d %s", r.status, r.body)
	}
	r = i.ask(c, "PATCH", "/v1/webhooks/"+made.ID, key, `{"enabled":true}`)
	if r.into(t, &got); r.status != http.StatusOK {
		t.Fatalf("enable: %d %s", r.status, r.body)
	}
	var read Webhook
	if i.ask(c, "GET", "/v1/webhooks/"+made.ID, key, "").into(t, &read); read.URL != "https://example.com/b" || read.DisabledReason != "" || read.Status != "on" || read.DisabledAt != nil {
		t.Errorf("after enabling: %+v", read)
	}
	err := i.s.DB.Write(t.Context(), func(q store.Q) error {
		return i.s.StopWebhook(t.Context(), q, store.Webhook{ID: made.ID, URL: read.URL}, "An event failed for 34 hours", "the endpoint answered 503", 7)
	})
	if err != nil {
		t.Fatal(err)
	}
	if i.ask(c, "GET", "/v1/webhooks/"+made.ID, key, "").into(t, &read); read.Status != "stopped" || read.DisabledReason != "An event failed for 34 hours" || read.LastError != "the endpoint answered 503" || read.FailedTries != 7 || read.DisabledAt == nil {
		t.Errorf("stopped: %+v", read)
	}
	if r := i.ask(c, "POST", "/v1/webhooks/"+made.ID+"/test", key, ""); r.status != http.StatusAccepted {
		t.Fatalf("test: %d %s", r.status, r.body)
	}
	var again Webhook
	if i.ask(c, "GET", "/v1/webhooks/"+made.ID, key, "").into(t, &again); again.Status != "on" || again.DisabledReason != "" || again.LastError != "" || again.FailedTries != 0 || again.DisabledAt != nil {
		t.Errorf("after a test event: %+v", again)
	}
	if r := i.ask(c, "PATCH", "/v1/webhooks/"+made.ID, key, `{"url":"ftp://example.com"}`); r.code() != "invalid" {
		t.Errorf("a wrong address: %d %s", r.status, r.body)
	}
}

func TestDocumentNamesEveryCode(t *testing.T) {
	t.Parallel()
	inMCP := []string{"unreadable_file"}
	named := regexp.MustCompile(`(?:refuse|problem)\([A-Za-z.]+, "([a-z_]+)"|\bCode: +"([a-z_]+)"`)
	source := map[string]bool{"bad_request": true, "not_acceptable": true, "request_timeout": true, "too_large": true, "unsupported_media_type": true}
	for _, dir := range []string{".", "../inbox"} {
		files, err := filepath.Glob(dir + "/*.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			text, err := os.ReadFile(name) //nolint:gosec // G304: the files of this package
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range named.FindAllStringSubmatch(string(text), -1) {
				if code := m[1] + m[2]; !slices.Contains(inMCP, code) {
					source[code] = true
				}
			}
		}
	}
	document := map[string]bool{}
	for _, c := range codes {
		document[fmt.Sprint(c)] = true
	}
	if !maps.Equal(source, document) {
		t.Errorf("the document has %v,\nthe source has %v", slices.Sorted(maps.Keys(document)), slices.Sorted(maps.Keys(source)))
	}
}

func TestDocumentListsWebhooks(t *testing.T) {
	t.Parallel()
	i := start(t)
	doc := (&server{Service: i.s}).api(http.NewServeMux()).OpenAPI()
	for _, event := range inbox.Events {
		if doc.Webhooks[event] == nil {
			t.Errorf("the document lacks the event %s", event)
		}
	}
	if doc.Webhooks[inbox.EventScreening] == nil || len(doc.Webhooks) != len(inbox.Events)+1 {
		t.Errorf("the document has %d events, want %d and the question to the screening program", len(doc.Webhooks), len(inbox.Events))
	}
}

func TestConsoleFiles(t *testing.T) {
	t.Parallel()
	i := start(t)
	r := i.ask(http.DefaultClient, "GET", "/anything", "", "")
	if !strings.Contains(r.header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || r.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", r.header)
	}
}

func TestLargeBodiesTakeTurns(t *testing.T) {
	t.Parallel()
	s := &server{large: make(chan struct{}, 1)}
	request := func(ctx context.Context, size int) *http.Request {
		return httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(strings.Repeat("x", size)))
	}
	first := request(t.Context(), smallBody+1)
	done, err := s.room(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{0, 10, smallBody} {
		r := request(t.Context(), size)
		if _, err := s.room(r); err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(r.Body); err != nil || len(b) != size {
			t.Errorf("a small body has %d bytes of %d, %v", len(b), size, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.room(request(ctx, smallBody+1)); !errors.Is(err, context.Canceled) {
		t.Errorf("a second large body got a place: %v", err)
	}
	if b, err := io.ReadAll(first.Body); err != nil || len(b) != smallBody+1 {
		t.Errorf("a large body has %d bytes, %v", len(b), err)
	}
	done()
	if _, err := s.room(request(t.Context(), smallBody+1)); err != nil {
		t.Errorf("after the first ended: %v", err)
	}
}

func TestLargeMessage(t *testing.T) {
	t.Parallel()
	i := start(t)
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	send := func(size int) reply {
		file := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, size))
		return i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), `{"from":"agent@inbox.example","to":["ana@example.com"],"subject":"x","text":"x","attachments":[{"filename":"a.bin","content":"`+file+`"}]}`)
	}
	if r := send(3 << 20); r.status != http.StatusCreated {
		t.Errorf("3 MB: %d %s", r.status, r.body)
	}
	if r := send(12 << 20); r.status != http.StatusRequestEntityTooLarge || r.code() != "too_large" {
		t.Errorf("12 MB: %d %s", r.status, r.body)
	}
}
