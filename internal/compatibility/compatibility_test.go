// Package compatibility checks that this version is an upgrade of the last
// release: its data, its keys and its requests work here.
package compatibility

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/afluem/inbox/internal/scenario/instance"
	"github.com/afluem/inbox/internal/webhook"
)

const (
	outside = "marina@partner.test"
	waits   = 20 * time.Second
)

// moves are the fields that change by themselves.
var moves = []string{"version", "docs_url", "last_used_at", "last_seen_at", "checked_at"}

type object = map[string]any

func TestUpgrade(t *testing.T) {
	released, server := os.Getenv("RELEASED_SERVER"), os.Getenv("SCENARIO_SERVER")
	if released == "" || server == "" {
		t.Skip("just compatibility builds both versions and runs this")
	}
	i, err := instance.Start(t.Context(), released)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(i.Stop)
	from, u := i.Version, &user{T: t, i: i}
	u.connect()
	u.work("before")
	u.receive("before", "Seen by the old version")
	u.hears("Seen by the old version")
	paths, tools := u.paths(), u.tools()
	was := map[string]any{}
	for _, path := range paths {
		was[path] = u.get(path)
	}

	if err := i.Replace(t.Context(), server); err != nil {
		t.Fatalf("this version does not start with the data of %s: %v", from, err)
	}
	for _, path := range paths {
		for _, loss := range losses(was[path], u.get(path), "") {
			t.Errorf("GET %s, against %s: %s", path, from, loss)
		}
	}
	now := u.tools()
	for _, name := range slices.Sorted(maps.Keys(tools)) {
		for _, loss := range narrower(tools[name], now[name]) {
			t.Errorf("tool %s, against %s: %s", name, from, loss)
		}
	}
	u.receive("before", "Seen by the new version")
	u.hears("Seen by the new version")
	u.work("after")
	t.Logf("from %s: %d answers, %d tools", from, len(paths), len(tools))
}

// user is a person, a program and an agent that used the last release.
type user struct {
	*testing.T
	i      *instance.Instance
	key    string
	agent  string
	secret string
	events chan event
}

type event struct {
	header http.Header
	body   []byte
}

func (u *user) connect() {
	u.events = make(chan event, 100)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err == nil {
			u.events <- event{r.Header, body}
		}
	}))
	u.Cleanup(hook.Close)
	u.inbox("before")
	u.key = u.make("/v1/keys", object{"name": "Production", "access": "manage", "limits": object{"daily_messages": 50, "daily_new_recipients": 20, "recipient_domains": []string{"partner.test"}}})["secret"].(string)
	u.secret = u.make("/v1/webhooks", object{"url": hook.URL, "events": []string{"message.received"}})["secret"].(string)
	token, err := u.i.Connect(u.Context(), at("before"), nil)
	if err != nil {
		u.Fatal(err)
	}
	u.agent = token
}

func at(name string) string { return name + "@agents.test" }

func (u *user) inbox(name string) {
	u.make("/v1/inboxes", object{"address": name, "name": "Support"})
	u.do(http.MethodPatch, "/v1/inboxes/"+at(name), object{
		"receive_policy": "anyone", "send_policy": "approval", "trusted": []string{"partner.test", "*.partner.test"}, "daily_limit": 40, "hold_warnings": true, "practice": false,
		"redactions": object{"kinds": []string{"card"}, "patterns": []string{"INV-*"}},
	}, nil)
}

// work does what a person does in a week, with requests the last release
// takes.
func (u *user) work(name string) {
	if name != "before" {
		u.inbox(name)
	}
	asked := u.receive(name, "A question")
	answer := u.make("/v1/messages", object{
		"in_reply_to": asked, "text": "Here it is.", "html": "<p>Here it is.</p>", "cc": []string{"tiago@partner.test"},
		"attachments": []object{{"filename": "terms.txt", "content_type": "text/plain", "content": []byte("30 days")}},
	})
	if answer["status"] == "waiting_approval" {
		u.do(http.MethodPost, "/v1/messages/"+answer["id"].(string)+"/approve", object{"note": "Fine."}, nil)
	}
	written := u.program(http.MethodPost, "/v1/messages", object{"from": at(name), "to": []string{outside}, "subject": "An offer", "text": "Would you like one more?"})
	u.do(http.MethodPost, "/v1/messages/"+written["id"].(string)+"/reject", object{"note": "Not now."}, nil)

	closed := name + "-closed"
	u.inbox(closed)
	u.do(http.MethodPatch, "/v1/inboxes/"+at(closed), object{"receive_policy": "trusted", "trusted": []string{}}, nil)
	u.receive(closed, "One that stays held")
	u.do(http.MethodPost, "/v1/messages/"+u.receive(closed, "One a person releases")+"/release", object{}, nil)

	if err := u.i.AddDomain(u.Context(), name+".test"); err != nil {
		u.Fatal(err)
	}
	u.make("/v1/invitations", object{"email": name + "@partner.test", "role": "approver", "inboxes": []string{at(name)}})
	u.do(http.MethodPatch, "/v1/instance", object{"notice_address": outside}, nil)
	u.settle()
}

func (u *user) receive(name, subject string) string {
	u.Helper()
	raw := strings.ReplaceAll(`From: Marina <`+outside+`>
To: `+at(name)+`
Subject: `+subject+`
Message-ID: <`+strings.ReplaceAll(name+" "+subject, " ", "-")+`@partner.test>
Date: `+time.Now().Format(time.RFC1123Z)+`
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=part

--part
Content-Type: text/plain

Your code is 482913. See https://partner.test/orders?id=7
--part
Content-Type: text/plain; name=order.txt
Content-Disposition: attachment; filename=order.txt

Two boxes
--part--
`, "\n", "\r\n")
	id, err := u.i.Receive(u.Context(), outside, at(name), []byte(raw))
	if err != nil {
		u.Fatal(err)
	}
	return id
}

// settle waits until nothing is on its way.
func (u *user) settle() {
	for end := time.Now().Add(waits); ; time.Sleep(20 * time.Millisecond) {
		queued, _ := u.get("/v1/messages?status=queued").(object)["data"].([]any)
		sending, _ := u.get("/v1/messages?status=sending").(object)["data"].([]any)
		if len(queued)+len(sending) == 0 {
			return
		}
		if time.Now().After(end) {
			u.Fatalf("still on their way: %v %v", queued, sending)
		}
	}
}

func (u *user) hears(subject string) {
	u.Helper()
	for end := time.After(waits); ; {
		select {
		case e := <-u.events:
			at, _ := strconv.ParseInt(e.header.Get("webhook-timestamp"), 10, 64)
			signed, err := webhook.Sign(u.secret, e.header.Get("webhook-id"), at, e.body)
			if err != nil || signed != e.header.Get("webhook-signature") {
				u.Fatalf("the signature of an event is not one of the secret (%v)", err)
			}
			if strings.Contains(string(e.body), subject) {
				return
			}
		case <-end:
			u.Fatalf("no event about %q", subject)
		}
	}
}

func (u *user) do(method, path string, in, out any) {
	u.Helper()
	if err := u.i.Ask(u.Context(), method, path, in, out); err != nil {
		u.Fatal(err)
	}
}

func (u *user) make(path string, in object) (out object) {
	u.Helper()
	u.do(http.MethodPost, path, in, &out)
	return out
}

func (u *user) get(path string) (out any) {
	u.Helper()
	if strings.HasSuffix(path, "/raw") {
		var raw []byte
		u.do(http.MethodGet, path, nil, &raw)
		return string(raw)
	}
	u.do(http.MethodGet, path, nil, &out)
	return out
}

func (u *user) program(method, path string, in object) (out object) {
	u.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		u.Fatal(err)
	}
	if err := json.Unmarshal(u.send(method, path, body), &out); err != nil {
		u.Fatal(err)
	}
	return out
}

func (u *user) send(method, path string, body []byte) []byte {
	u.Helper()
	r, err := http.NewRequestWithContext(u.Context(), method, u.i.URL+path, strings.NewReader(string(body)))
	if err != nil {
		u.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+u.key)
	r.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		u.Fatal(err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode >= 300 {
		u.Fatalf("%s %s with the key: %s %s %v", method, path, res.Status, out, err)
	}
	return out
}

type parameter struct {
	In       string
	Required bool
}

// paths are the addresses of everything the instance answers, from its
// own document and its lists.
func (u *user) paths() []string {
	var api struct {
		Paths map[string]struct {
			Get *struct{ Parameters []parameter }
		}
	}
	u.do(http.MethodGet, "/openapi.json", nil, &api)
	var out []string
	for path, p := range api.Paths {
		if p.Get == nil || strings.HasSuffix(path, "/wait") || strings.HasSuffix(path, "/html") {
			continue
		}
		if slices.ContainsFunc(p.Get.Parameters, func(p parameter) bool { return p.In == "query" && p.Required }) {
			continue
		}
		list, rest, one := strings.Cut(path, "/{")
		name, rest, _ := strings.Cut(rest, "}")
		if !one {
			out = append(out, path)
		} else if !strings.Contains(rest, "{") {
			for _, item := range u.get(list).(object)["data"].([]any) {
				key, ok := item.(object)[name].(string)
				if !ok {
					key = item.(object)["id"].(string)
				}
				out = append(out, list+"/"+url.PathEscape(key)+rest)
			}
		}
	}
	slices.Sort(out)
	return out
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// tools are the tools of the agent, by name.
func (u *user) tools() map[string]*mcp.Tool {
	u.Helper()
	ctx, cancel := context.WithTimeout(u.Context(), waits)
	defer cancel()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "compatibility", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: u.i.URL + "/mcp", DisableStandaloneSSE: true, HTTPClient: &http.Client{Transport: bearer(u.agent)}}, nil)
	if err != nil {
		u.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) == 0 {
		u.Fatalf("no tools: %v", err)
	}
	out := map[string]*mcp.Tool{}
	for _, tool := range list.Tools {
		out[tool.Name] = tool
	}
	return out
}

// losses are the values that were in an answer and are not in the next.
func losses(was, is any, where string) (out []string) {
	switch was := was.(type) {
	case object:
		if is, ok := is.(object); ok {
			for _, name := range slices.Sorted(maps.Keys(was)) {
				if !slices.Contains(moves, name) {
					out = append(out, losses(was[name], is[name], where+"."+name)...)
				}
			}
			return out
		}
	case []any:
		if is, ok := is.([]any); ok && len(is) == len(was) {
			for n := range was {
				out = append(out, losses(was[n], is[n], fmt.Sprintf("%s[%d]", where, n))...)
			}
			return out
		}
	}
	if reflect.DeepEqual(was, is) {
		return nil
	}
	return []string{fmt.Sprintf("%s was %v and is %v", where, was, is)}
}

// narrower says what a call of a tool may no longer hold, or must hold now.
func narrower(was, is *mcp.Tool) (out []string) {
	if is == nil {
		return []string{"it is gone"}
	}
	old, _ := was.InputSchema.(object)
	next, _ := is.InputSchema.(object)
	required, _ := old["required"].([]any)
	asks, _ := next["required"].([]any)
	for _, name := range asks {
		if !slices.Contains(required, name) {
			out = append(out, fmt.Sprintf("%v is required now", name))
		}
	}
	takes, _ := old["properties"].(object)
	now, _ := next["properties"].(object)
	for _, name := range slices.Sorted(maps.Keys(takes)) {
		before, _ := takes[name].(object)
		after, ok := now[name].(object)
		if !ok {
			out = append(out, name+" is gone")
			continue
		}
		if !reflect.DeepEqual(before["type"], after["type"]) {
			out = append(out, fmt.Sprintf("%s was %v and is %v", name, before["type"], after["type"]))
		}
		values, _ := before["enum"].([]any)
		left, limited := after["enum"].([]any)
		for _, value := range values {
			if limited && !slices.Contains(left, value) {
				out = append(out, fmt.Sprintf("%s no longer takes %v", name, value))
			}
		}
		if limited && len(values) == 0 {
			out = append(out, fmt.Sprintf("%s takes only %v now", name, left))
		}
	}
	return out
}

func TestLosses(t *testing.T) {
	was := object{"id": "1", "tags": []any{"a", object{"b": 1.0}}, "version": "1"}
	for _, tc := range []struct {
		is   any
		want int
	}{
		{object{"id": "1", "tags": []any{"a", object{"b": 1.0, "c": 2.0}}, "version": "2", "new": true}, 0},
		{object{"id": "2", "tags": []any{"a", object{"b": 1.0}}}, 1},
		{object{"id": "1", "tags": []any{"a"}}, 1},
		{object{"tags": []any{"a", object{}}}, 2},
		{nil, 1},
	} {
		if got := losses(was, tc.is, ""); len(got) != tc.want {
			t.Errorf("%v: %q, want %d", tc.is, got, tc.want)
		}
	}
}

func TestNarrower(t *testing.T) {
	tool := func(required []any, properties object) *mcp.Tool {
		return &mcp.Tool{InputSchema: object{"required": required, "properties": properties}}
	}
	text := object{"type": "string"}
	was := tool([]any{"to"}, object{"to": text, "status": object{"type": "string", "enum": []any{"held", "sent"}}})
	for _, tc := range []struct {
		is   *mcp.Tool
		want int
	}{
		{tool(nil, object{"to": text, "cc": text, "status": object{"type": "string", "enum": []any{"held", "sent", "failed"}}}), 0},
		{tool([]any{"to"}, object{"to": text, "status": text}), 0},
		{tool([]any{"to", "cc"}, object{"to": text, "cc": text, "status": text}), 1},
		{tool([]any{"to"}, object{"to": object{"type": "array"}, "status": object{"type": "string", "enum": []any{"sent"}}}), 2},
		{tool(nil, object{"to": object{"type": "string", "enum": []any{"a"}}}), 2},
		{nil, 1},
	} {
		if got := narrower(was, tc.is); len(got) != tc.want {
			t.Errorf("%v: %q, want %d", tc.is, got, tc.want)
		}
	}
}
