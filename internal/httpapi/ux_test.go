package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

func (i instance) agent(access string) *mcp.ClientSession {
	i.t.Helper()
	token, _ := i.connect(i.browser(), access)["access_token"].(string)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	c, err := client.Connect(i.t.Context(), &mcp.StreamableClientTransport{Endpoint: i.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}}, nil)
	if err != nil {
		i.t.Fatal(err)
	}
	i.t.Cleanup(func() { _ = c.Close() })
	return c
}

func (r reply) read(t *testing.T, v any) bool {
	t.Helper()
	r.into(t, v)
	return true
}

func TestToolsRefuseArgumentsInWords(t *testing.T) {
	t.Parallel()
	i := start(t)
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	c := i.agent("manage")
	for name, test := range map[string]struct {
		tool string
		args map[string]any
		want string
	}{
		"a string for a list":   {"send_message", map[string]any{"from": "agent", "to": "ana@example.com", "text": "Hello"}, `to: use a list, such as ["ana@example.com"]`},
		"a field of the API":    {"send_message", map[string]any{"from": "agent", "html": "<p>Hello</p>", "text": "Hello"}, "html: send_message has no such field; it takes from, to, cc, subject, text, markdown, in_reply_to, reply_all, idempotency_key"},
		"a status nobody has":   {"list_messages", map[string]any{"status": "held"}, "status: use one of received waiting_approval queued sending sent failed rejected bounced practice"},
		"a time in words":       {"wait_for_message", map[string]any{"inbox": "agent", "since": "yesterday"}, "since: use a time such as 2026-12-25T10:00:00Z"},
		"nothing where needed":  {"get_message", map[string]any{}, "message_id: get_message needs it, the id of the message"},
		"a message of no text":  {"send_message", map[string]any{"from": "agent", "to": []string{"ana@example.com"}}, "text: send_message needs it, the message, in Markdown"},
		"words for a number":    {"get_message", map[string]any{"message_id": "msg_x", "wait_seconds": "long"}, "wait_seconds: use a whole number, such as 30"},
		"a number for a string": {"wait_for_message", map[string]any{"inbox": 7}, "inbox: use a string, in quotes"},
		"two names of a field":  {"send_message", map[string]any{"from": "agent", "to": []string{"ana@example.com"}, "text": "Hello", "markdown": "Good morning"}, "markdown: it is another name of text; send one of the two"},
		"a field for no fields": {"get_limits", map[string]any{"inbox": "agent"}, "inbox: get_limits has no such field; it takes none"},
	} {
		if v, failed := call(t, c, test.tool, test.args); !failed || v["code"] != "invalid" || v["detail"] != test.want {
			t.Errorf("%s: %v", name, v)
		}
	}
	if v, failed := call(t, c, "get_message", map[string]any{"message_id": "msg_nope"}); !failed || v["code"] != "not_found" || v["detail"] != `message "msg_nope" not found; list_messages has the ids` {
		t.Errorf("a message that is not there: %v", v)
	}
	if v, failed := call(t, c, "wait_for_message", map[string]any{"inbox": "audit", "timeout": 1}); !failed || v["detail"] != `inbox "audit" not found; list_inboxes has the addresses` {
		t.Errorf("an inbox that is not there: %v", v)
	}
	if v, failed := call(t, c, "get_thread", map[string]any{"thread_id": "thr_nope"}); !failed || v["detail"] != `thread "thr_nope" not found; list_messages has the thread_id of each message` {
		t.Errorf("a thread that is not there: %v", v)
	}
	if r := i.ask(http.DefaultClient, "GET", "/v1/inboxes/audit", i.key("read"), ""); r.status != http.StatusNotFound || !strings.Contains(r.body, `inbox \"audit\" not found; GET /v1/inboxes lists them`) {
		t.Errorf("the same from a key: %d %s", r.status, r.body)
	}
}

func TestToolsSayMoreInTheirSchema(t *testing.T) {
	t.Parallel()
	i := start(t)
	list, err := i.agent("read").ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Title == "" {
			t.Errorf("%s has no title", tool.Name)
		}
		b, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Required   []string
			Properties map[string]struct {
				Format   string
				Minimum  *float64
				Maximum  *float64
				Default  any
				Examples []string
			}
		}
		if err := json.Unmarshal(b, &schema); err != nil {
			t.Fatal(err)
		}
		if tool.Name == "send_message" && len(schema.Required) != 0 {
			t.Errorf("send_message takes text under the name markdown too, and its schema requires %v", schema.Required)
		}
		if tool.Name == "get_message" && !slices.Contains(schema.Required, "message_id") {
			t.Errorf("get_message requires %v", schema.Required)
		}
		for name, p := range schema.Properties {
			bounded := p.Minimum != nil && p.Maximum != nil
			switch {
			case (name == "timeout_seconds" || name == "wait_seconds" || name == "limit") && (!bounded || p.Default == nil):
				t.Errorf("%s of %s has no bounds or no default: %+v", name, tool.Name, p)
			case name == "since" && p.Format != "date-time", name == "inbox" && len(p.Examples) == 0:
				t.Errorf("%s of %s: %+v", name, tool.Name, p)
			}
		}
	}
}

func TestToolsTakeTheNamesOfTheAPI(t *testing.T) {
	t.Parallel()
	i := start(t)
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	c := i.agent("manage")
	sent, failed := call(t, c, "send_message", map[string]any{"from": "agent", "to": []string{"ana@example.com"}, "subject": "Hello", "markdown": "Good **morning**"})
	if failed || sent["status"] != "waiting_approval" || !strings.HasSuffix(fmt.Sprint(sent["notice"]), personDecides) {
		t.Fatalf("a message in markdown, to an inbox by the part before the @: %v", sent)
	}
	if v, _ := call(t, c, "wait_for_message", map[string]any{"inbox": "agent", "timeout": 1}); v["timed_out"] != true {
		t.Errorf("a wait with timeout: %v", v)
	}
	if v, _ := call(t, c, "wait_for_code", map[string]any{"inbox": "agent", "from": "example.com", "timeout": "1"}); v["timed_out"] != true {
		t.Errorf("a wait for a code with timeout as a string: %v", v)
	}
	v, _ := call(t, c, "get_message", map[string]any{"message_id": sent["id"], "wait": 1})
	if v["timed_out"] != true || v["status"] != "waiting_approval" || !strings.HasSuffix(fmt.Sprint(v["notice"]), "Nobody decided yet; call again to keep waiting.") {
		t.Errorf("a wait for a decision that nobody made: %v", v)
	}
	if v, _ := call(t, c, "get_message", map[string]any{"message_id": sent["id"]}); v["timed_out"] != nil {
		t.Errorf("a read without a wait: %v", v)
	}
	var m inbox.Message
	r := i.ask(http.DefaultClient, "GET", fmt.Sprintf("/v1/messages/%v?wait=1", sent["id"]), i.key("read"), "")
	if r.into(t, &m); !m.TimedOut || m.Status != store.WaitingApproval {
		t.Errorf("the same wait in the API: %s", r.body)
	}
	listed, _ := call(t, c, "list_messages", map[string]any{"inbox": "agent"})
	first, _ := listed["messages"].([]any)[0].(map[string]any)                                                                                               //nolint:errcheck,forcetypeassert // a panic fails the test
	if first["sender"] != "agent@inbox.example" || first["reason"] != sent["reason"] || first["from"].(map[string]any)["address"] != "agent@inbox.example" { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("the message in a list: %v", first)
	}
	if _, err := i.s.Reject(t.Context(), inboxtest.Person, fmt.Sprint(sent["id"]), "Ask for the order number first."); err != nil {
		t.Fatal(err)
	}
	if v, _ := call(t, c, "get_message", map[string]any{"message_id": sent["id"]}); v["notice"] != personRejected || v["note"] != "Ask for the order number first." {
		t.Errorf("a rejected message: %v", v)
	}
	for n := range 2 {
		if v, failed := call(t, c, "delete_inbox", map[string]any{"inbox": "agent"}); failed || v["deleted"] != "agent" {
			t.Errorf("deleting the inbox, time %d: %v", n+1, v)
		}
	}
	if v, failed := call(t, c, "delete_inbox", map[string]any{"inbox": "never"}); !failed || v["code"] != "not_found" {
		t.Errorf("deleting an inbox that never was: %v", v)
	}
}

func TestANewMessageWithoutASubjectSaysSo(t *testing.T) {
	t.Parallel()
	i := start(t)
	box, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	c := i.agent("send")
	sent, _ := call(t, c, "send_message", map[string]any{"from": "agent", "to": []string{"ana@example.com"}, "text": "Hello"})
	if sent["status"] != "waiting_approval" || !strings.HasSuffix(fmt.Sprint(sent["reason"]), "This message has no subject") || !strings.HasSuffix(fmt.Sprint(sent["notice"]), noSubject) {
		t.Fatalf("a new message without a subject: %v", sent)
	}
	var m inbox.Message
	r := i.ask(i.browser(), "GET", fmt.Sprintf("/v1/messages/%v", sent["id"]), "", "")
	if r.into(t, &m); m.Review == nil || len(m.Review.Findings) != 2 || m.Review.Findings[1].Check != "no_subject" || strings.Join(m.Review.Checks(), " ") != "send_policy" {
		t.Errorf("what the person who approves reads: %s", r.body)
	}
	id := i.receive(box.Address, "ana@example.com", "Subject: Hi\r\n\r\nHello")
	if answer, _ := call(t, c, "send_message", map[string]any{"in_reply_to": id, "text": "Thanks"}); strings.Contains(fmt.Sprint(answer["reason"], answer["notice"]), "no subject") {
		t.Errorf("an answer without a subject of its own: %v", answer)
	}
	test, err := i.s.SendTest(t.Context(), inboxtest.Person, box.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v, failed := call(t, c, "send_message", map[string]any{"in_reply_to": test.ID, "text": "Thanks"}); !failed || v["code"] != "unknown_recipient" || !strings.HasPrefix(fmt.Sprint(v["detail"]), "this is the test message of the instance") {
		t.Errorf("an answer to the test message: %v", v)
	}
	if v, failed := call(t, c, "create_inbox", map[string]any{}); !failed || !strings.HasSuffix(fmt.Sprint(v["detail"]), "; a person changes that on the Agents page of the console") {
		t.Errorf("more than its access: %v", v)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/inboxes", i.key("read"), "{}"); r.status != http.StatusForbidden || !strings.Contains(r.body, "; a person changes that on the API keys page of the console") {
		t.Errorf("the same from a key: %d %s", r.status, r.body)
	}
}

func TestListsSayWhyAMessageWaits(t *testing.T) {
	t.Parallel()
	i := start(t)
	box, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	trusted := store.ReceiveTrusted
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, box.ID, inbox.Rules{ReceivePolicy: &trusted}); err != nil {
		t.Fatal(err)
	}
	key, person := i.key("send"), i.browser()
	i.receive(box.Address, "ana@example.com", "Subject: Hi\r\n\r\nHello")
	var sent inbox.Message
	r := i.ask(http.DefaultClient, "POST", "/v1/messages", key, `{"from":"agent","to":["ana@example.com"],"subject":"Hello","text":"See https://example.org/?id=1"}`)
	if r.into(t, &sent); sent.Status != store.WaitingApproval || sent.Reason == "" {
		t.Fatalf("a message that waits: %d %s", r.status, r.body)
	}
	if !strings.Contains(sent.Reason, "link") {
		t.Errorf("the reason does not name the link: %s", sent.Reason)
	}
	for status, want := range map[string]string{"waiting_approval": "This inbox sends only after a person approves. This starts a conversation with ana@example.com", "held": "trusted"} {
		var list MessageList
		r := i.ask(person, "GET", "/v1/messages?status="+status, "", "")
		if r.into(t, &list); len(list.Data) != 1 || !strings.Contains(list.Data[0].Reason, want) || strings.Contains(list.Data[0].Reason, "link") {
			t.Errorf("the list of %s: %s", status, r.body)
		}
	}
	var threads ThreadList
	if r := i.ask(person, "GET", "/v1/threads?status=held", "", ""); r.read(t, &threads) && (len(threads.Data) != 1 || threads.Data[0].Last.Reason == "") {
		t.Errorf("the threads that are held: %s", r.body)
	}
	var all MessageList
	if r := i.ask(http.DefaultClient, "GET", "/v1/messages", key, ""); r.read(t, &all) && (len(all.Data) != 1 || all.Data[0].Reason != sent.Reason) {
		t.Errorf("what a key lists: %s", r.body)
	}
}

func TestWhatWaitsForThePersonWhoAsks(t *testing.T) {
	t.Parallel()
	i := start(t)
	box, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	first, second := i.browser(), i.join("ravi@example.com", store.RoleApprover)
	two := 2
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, box.ID, inbox.Rules{Approvals: &two}); err != nil {
		t.Fatal(err)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), `{"from":"agent","to":["ana@example.com"],"subject":"Hello","text":"Hello"}`); r.status != http.StatusCreated {
		t.Fatalf("a message of a key: %d %s", r.status, r.body)
	}
	if r := i.ask(first, "POST", "/v1/messages", "", `{"from":"agent","to":["ana@example.com"],"subject":"Hello","text":"Good morning"}`); r.status != http.StatusCreated {
		t.Fatalf("a message of a person: %d %s", r.status, r.body)
	}
	for who, want := range map[*http.Client]int{first: 1, second: 2} {
		var v Instance
		r := i.ask(who, "GET", "/v1/instance", "", "")
		if r.into(t, &v); v.WaitingForYou != want || v.DocsURL != "https://github.com/afluem/inbox/blob/main/docs" {
			t.Errorf("%d wait for this person, and it is %d: %s", want, v.WaitingForYou, r.body)
		}
	}
}

func TestFirstStepsStayHidden(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	var a Account
	if r := i.ask(c, "GET", "/v1/account", "", ""); r.read(t, &a) && a.FirstStepsHidden {
		t.Errorf("a new account: %s", r.body)
	}
	if r := i.ask(c, "PATCH", "/v1/account", "", `{"first_steps_hidden":true}`); r.read(t, &a) && (r.status != http.StatusOK || !a.FirstStepsHidden) {
		t.Errorf("hiding them: %d %s", r.status, r.body)
	}
	if r := i.ask(i.browser(), "GET", "/v1/account", "", ""); r.read(t, &a) && !a.FirstStepsHidden {
		t.Errorf("in another browser: %s", r.body)
	}
	if r := i.ask(c, "PATCH", "/v1/account", "", `{"first_steps_hidden":false}`); r.read(t, &a) && a.FirstStepsHidden {
		t.Errorf("showing them again: %s", r.body)
	}
}

func TestARefusedMessageIsInTheActivity(t *testing.T) {
	t.Parallel()
	i := startWith(t, config.Config{})
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	r := i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), `{"from":"agent","to":["ana@example.com"],"subject":"Hello","text":"Hello"}`)
	if r.status != http.StatusConflict || r.code() != "no_relay" {
		t.Fatalf("a message while sending is off: %d %s", r.status, r.body)
	}
	c := i.browser()
	var log ActivityList
	if r := i.ask(c, "GET", "/v1/activity", "", ""); r.read(t, &log) && !strings.Contains(r.body, `"action":"message.refused","subject":"","detail":"to ana@example.com from agent@inbox.example, sending is off"`) {
		t.Errorf("the activity: %s", r.body)
	}
	r = i.ask(c, "POST", "/v1/messages/check", "", `{"from":"agent","to":["tiago@example.com"],"subject":"Hello","text":"Hello"}`)
	if r.status != http.StatusConflict || r.code() != "no_relay" {
		t.Fatalf("a look at a message of a person while sending is off: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "GET", "/v1/activity?limit=1", "", ""); r.read(t, &log) && (len(log.Data) != 1 || log.Data[0].ActorKind != inbox.Person || log.Data[0].Action != "message.refused" || log.Data[0].Detail != "to tiago@example.com from agent@inbox.example, sending is off") {
		t.Errorf("the activity after the console was refused: %s", r.body)
	}
}

func TestTheActivityIsSearched(t *testing.T) {
	i := start(t)
	c := i.browser()
	for _, name := range []string{"halfxoff", "orders", "billing", "half_off"} {
		if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, name, ""); err != nil {
			t.Fatal(err)
		}
	}
	found := func(query string) (subjects []string, next string) {
		t.Helper()
		var log ActivityList
		r := i.ask(c, "GET", "/v1/activity?"+query, "", "")
		if r.into(t, &log); r.status != http.StatusOK {
			t.Fatalf("%s: %d %s", query, r.status, r.body)
		}
		for _, e := range log.Data {
			subjects = append(subjects, e.Subject)
		}
		return subjects, log.NextCursor
	}
	for query, want := range map[string][]string{
		"q=ORDERS":                       {"orders@inbox.example"},
		"q=inbox.created+billing":        {"billing@inbox.example"},
		"q=person+inbox.created&limit=5": {"half_off@inbox.example", "billing@inbox.example", "orders@inbox.example", "halfxoff@inbox.example"},
		"q=nothing|orders|billing":       {"billing@inbox.example", "orders@inbox.example"},
		"q=created+nothing|orders":       {"orders@inbox.example"},
		"q=half_":                        {"half_off@inbox.example"},
		"q=%25":                          nil,
		"q=nothing+orders":               nil,
		"q=|":                            nil,
	} {
		got, _ := found(query)
		if query == "q=|" {
			if all, _ := found("limit=100"); len(got) == 0 || len(got) != min(len(all), 25) {
				t.Errorf("%s finds %d entries of %d", query, len(got), len(all))
			}
			continue
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s finds %v; want %v", query, got, want)
		}
	}
	first, next := found("q=inbox.created+o&limit=2")
	rest, last := found("q=inbox.created+o&limit=2&cursor=" + next)
	if !slices.Equal(append(first, rest...), []string{"half_off@inbox.example", "billing@inbox.example", "orders@inbox.example", "halfxoff@inbox.example"}) || next == "" || last != "" {
		t.Errorf("a search in pages: %v then %v, cursors %q %q", first, rest, next, last)
	}
	if r := i.ask(c, "GET", "/v1/activity?q="+strings.Repeat("a", 2001), "", ""); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a search of 2001 letters: %d %s", r.status, r.body)
	}
}

func TestOneDomain(t *testing.T) {
	t.Parallel()
	i := start(t)
	var d Domain
	r := i.ask(http.DefaultClient, "GET", "/v1/domains/inbox.example", i.key("read"), "")
	if r.into(t, &d); r.status != http.StatusOK || d.Name != "inbox.example" || !d.Main {
		t.Errorf("the domain of the instance: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "GET", "/v1/domains/other.example", i.key("read"), ""); r.status != http.StatusNotFound || r.code() != "not_found" {
		t.Errorf("a domain that is not here: %d %s", r.status, r.body)
	}
}

func TestRequestsThatGoWrongSayWhatToSend(t *testing.T) {
	t.Parallel()
	i := start(t)
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	key := i.key("send")
	for name, test := range map[string]struct {
		method, path, body, want string
		status                   int
		headers                  []string
	}{
		"a string for a list": {"POST", "/v1/messages", `{"from":"agent","to":"ana@example.com","text":"Hello"}`, `to: use a list, such as [\"ana@example.com\"]`, 422, nil},
		"too long a wait":     {"GET", "/v1/inboxes/agent/wait?timeout=900", "", "timeout: use a number from 1 to 300", 422, nil},
		"too short a wait":    {"GET", "/v1/inboxes/agent/wait?timeout=0", "", "timeout: use a number from 1 to 300", 422, nil},
		"too long a page":     {"GET", "/v1/messages?limit=101", "", "limit: use a number from 1 to 100", 422, nil},
		"an index below 0":    {"GET", "/v1/messages/msg_x/attachments/-1", "", "index: use at least 0", 422, nil},
		"a form":              {"POST", "/v1/messages", `{"from":"agent"}`, "; send Content-Type: application/json", 415, []string{"Content-Type", "application/x-www-form-urlencoded"}},
	} {
		if r := i.ask(http.DefaultClient, test.method, test.path, key, test.body, test.headers...); r.status != test.status || !strings.Contains(r.body, test.want) {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	token, _ := i.connect(i.browser(), "read")["access_token"].(string)
	if r := i.ask(http.DefaultClient, "GET", "/v1/inboxes", token, ""); r.status != http.StatusUnauthorized || !strings.Contains(r.body, "this is the token of a connected agent, which works at /mcp; the REST API takes an API key from the console") {
		t.Errorf("the token of an agent in the API: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "OPTIONS", "/mcp", "", ""); r.header.Get("Access-Control-Allow-Methods") != "POST, OPTIONS" {
		t.Errorf("what /mcp says it takes: %v", r.header)
	}
	const message = `{"from":"agent","to":["ana@example.com"],"subject":"Hello","text":"Hello"}`
	first := i.ask(http.DefaultClient, "POST", "/v1/messages", key, message, "Idempotency-Key", "k")
	again := i.ask(http.DefaultClient, "POST", "/v1/messages", key, message, "Idempotency-Key", "k")
	if first.status != http.StatusCreated || first.header.Get("Idempotent-Replayed") != "" || again.status != http.StatusCreated || again.header.Get("Idempotent-Replayed") != "true" || first.body != again.body {
		t.Errorf("the same request twice: %v, then %v", first.header, again.header)
	}
}

func TestTheInstanceSaysWhereItIs(t *testing.T) {
	t.Parallel()
	i := start(t)
	var doc struct {
		Info struct {
			License struct{ Name string }
			Version string `json:"x-inbox-version"`
		}
		Servers []struct{ URL string }
	}
	r := i.ask(http.DefaultClient, "GET", "/openapi.json", "", "")
	if r.into(t, &doc); doc.Info.License.Name != "Apache-2.0" || doc.Info.Version != "test" || len(doc.Servers) != 1 || doc.Servers[0].URL != i.url {
		t.Errorf("the document: %+v", doc)
	}
	if r := i.ask(http.DefaultClient, "GET", "/llms.txt", "", ""); !strings.Contains(r.body, "(https://github.com/afluem/inbox/blob/main/docs/agents.md)") || !strings.Contains(r.body, "makes this request safe to repeat") {
		t.Errorf("the guide: %s", r.body)
	}
	if got := Docs("v0.11.0"); got != "https://github.com/afluem/inbox/blob/v0.11.0/docs" {
		t.Errorf("the docs of a release are at %s", got)
	}
	if got := Docs("v0.11.0-5-g5aec846-dirty"); got != "https://github.com/afluem/inbox/blob/main/docs" {
		t.Errorf("the docs of a build are at %s", got)
	}
}
