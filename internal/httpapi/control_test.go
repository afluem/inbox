package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

func TestLimitsPracticeAndNoticesOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	person := i.browser()
	var made Inbox
	i.ask(person, "POST", "/v1/inboxes", "", `{"address":"agent"}`).into(t, &made)
	if made.Practice || made.Redactions.Kinds == nil || made.Redactions.Patterns == nil {
		t.Errorf("a new inbox: %+v", made)
	}
	var key CreatedKey
	r := i.ask(person, "POST", "/v1/keys", "", `{"name":"Outreach","access":"send","limits":{"daily_messages":1,"recipient_domains":["new.example"]}}`)
	if r.into(t, &key); r.status != http.StatusCreated || *key.Limits.DailyMessages != 1 || key.Limits.DailyNewRecipients != nil || key.Usage.Messages != 0 {
		t.Fatalf("create a key: %d %s", r.status, r.body)
	}
	if r := i.ask(person, "POST", "/v1/keys", "", `{"name":"x","access":"send","limits":{"daily_messages":-1}}`); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a negative limit: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "PATCH", "/v1/keys/"+key.ID, key.Secret, `{"limits":{}}`); r.code() != "person_required" {
		t.Errorf("a key lifts its limits: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "PATCH", "/v1/inboxes/"+made.ID, i.key("manage"), `{"practice":true}`); r.code() != "person_required" {
		t.Errorf("a key turns practice on: %d %s", r.status, r.body)
	}
	for _, rule := range []string{`{"hold_warnings":true}`, `{"redactions":{"kinds":[],"patterns":[],"unmasked_files":true}}`} {
		if r := i.ask(http.DefaultClient, "PATCH", "/v1/inboxes/"+made.ID, i.key("manage"), rule); r.code() != "person_required" {
			t.Errorf("a key sets %s: %d %s", rule, r.status, r.body)
		}
	}
	r = i.ask(person, "PATCH", "/v1/inboxes/"+made.ID, "", `{"practice":true,"send_policy":"anyone","hold_warnings":true,"redactions":{"kinds":["card"],"patterns":["ACC-*"],"unmasked_files":true}}`)
	if r.into(t, &made); !made.Practice || !made.HoldWarnings || fmt.Sprint(made.Redactions) != "{[card] [ACC-*] true}" {
		t.Fatalf("change the inbox: %d %s", r.status, r.body)
	}
	for access, told := range map[string]string{"read": `"patterns":[]`, "send": `"patterns":[]`, "manage": `"patterns":["ACC-*"]`} {
		for _, path := range []string{"/v1/inboxes", "/v1/inboxes/" + made.ID} {
			if r := i.ask(http.DefaultClient, "GET", path, i.key(access), ""); !strings.Contains(r.body, told) {
				t.Errorf("a %s key reads the rules %s", access, r.body)
			}
		}
	}
	const draft = `{"from":"agent@inbox.example","to":["x@new.example"],"subject":"Hello","text":"Hi"}`
	var first, second inbox.Message
	r = i.ask(http.DefaultClient, "POST", "/v1/messages", key.Secret, draft)
	if r.into(t, &first); r.status != http.StatusCreated || first.Status != "practice" || first.WouldHave != "sent" || first.Reason != "" {
		t.Fatalf("in practice: %d %s", r.status, r.body)
	}
	r = i.ask(http.DefaultClient, "POST", "/v1/messages", key.Secret, draft)
	if r.into(t, &second); second.Status != "practice" || second.WouldHave != "waited" || second.Limit != "daily_messages" || !strings.Contains(second.Reason, "limit of 1 message in 24 hours") {
		t.Errorf("past the limit in practice: %s", r.body)
	}
	var page MessageList
	if i.ask(person, "GET", "/v1/messages?status=practice&inbox="+made.ID, "", "").into(t, &page); len(page.Data) != 2 || page.Data[0].WouldHave != "waited" {
		t.Errorf("the practice view: %+v", page.Data)
	}
	var history MessageHistory
	if i.ask(http.DefaultClient, "GET", "/v1/messages/"+second.ID+"/history", key.Secret, "").into(t, &history); len(history.Data) != 2 || history.Data[1].Kind != "practice" || history.Data[1].Evidence.WouldHave != "waited" || history.Data[1].Evidence.Limit != "daily_messages" {
		t.Errorf("history: %+v", history.Data)
	}
	if r := i.ask(person, "POST", "/v1/messages/"+second.ID+"/approve", "", ""); r.code() != "not_waiting" {
		t.Errorf("approving a practice message: %d %s", r.status, r.body)
	}
	var me Me
	if i.ask(http.DefaultClient, "GET", "/v1/me", key.Secret, "").into(t, &me); *me.Limits.DailyMessages != 1 || me.Usage.Messages != 1 || *me.Left.Messages != 0 || me.Left.NewRecipients != nil {
		t.Errorf("the key reads %+v", me)
	}
	var keys KeyList
	i.ask(person, "GET", "/v1/keys", "", "").into(t, &keys)
	if n := slices.IndexFunc(keys.Data, func(k Key) bool { return k.ID == key.ID }); n < 0 || keys.Data[n].Usage.Messages != 1 {
		t.Errorf("the keys: %+v", keys.Data)
	}
	var changed Key
	r = i.ask(person, "PATCH", "/v1/keys/"+key.ID, "", `{"limits":{"daily_new_recipients":3}}`)
	if r.into(t, &changed); r.status != http.StatusOK || changed.Limits.DailyMessages != nil || *changed.Limits.DailyNewRecipients != 3 || changed.Limits.RecipientDomains != nil || changed.Usage.NewRecipients != 1 {
		t.Errorf("change the limits: %d %s", r.status, r.body)
	}
	if r := i.ask(person, "PATCH", "/v1/agents/agt_none", "", `{"limits":{}}`); r.status != http.StatusNotFound {
		t.Errorf("an agent that is not there: %d %s", r.status, r.body)
	}
	r = i.ask(person, "PATCH", "/v1/inboxes/"+made.ID, "", `{"practice":false}`)
	if r.into(t, &made); made.Practice || made.PracticeMessages != 2 {
		t.Errorf("practice off: %s", r.body)
	}
	var got inbox.Message
	if i.ask(person, "GET", "/v1/messages/"+first.ID, "", "").into(t, &got); got.Status != "practice" {
		t.Errorf("after practice the message is %s", got.Status)
	}

	var instance Instance
	if i.ask(person, "GET", "/v1/instance", "", "").into(t, &instance); instance.NoticeAddress != "" {
		t.Errorf("a notice address before one is set: %q", instance.NoticeAddress)
	}
	if r := i.ask(person, "PATCH", "/v1/instance", "", `{"notice_address":"nobody"}`); r.code() != "invalid" {
		t.Errorf("a wrong address: %d %s", r.status, r.body)
	}
	r = i.ask(person, "PATCH", "/v1/instance", "", `{"notice_address":"Ana@Example.com"}`)
	if r.into(t, &instance); r.status != http.StatusOK || instance.NoticeAddress != "ana@example.com" {
		t.Errorf("set the address: %d %s", r.status, r.body)
	}
	instance = Instance{}
	if i.ask(person, "PATCH", "/v1/instance", "", `{"notice_address":""}`).into(t, &instance); instance.NoticeAddress != "" || instance.Email == "" {
		t.Errorf("cleared: %+v", instance)
	}
}

func TestRedactionOverRESTAndMCP(t *testing.T) {
	t.Parallel()
	i := start(t)
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	rules := inbox.Rules{Practice: new(true), SendPolicy: new(store.SendAnyone), Redactions: &store.Redactions{Kinds: []string{"card", "phone"}}}
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, mine.ID, rules); err != nil {
		t.Fatal(err)
	}
	id := i.receive("agent@inbox.example", "ana@example.com", "Subject: Card 4111 1111 1111 1111\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n\r\nCall +44 20 7946 0321 about 4111-1111-1111-1111\r\n--b\r\nContent-Type: text/csv; name=a.csv\r\n\r\ncard,4111111111111111\r\n--b\r\nContent-Type: application/pdf; name=a.pdf\r\n\r\n4111111111111111\r\n--b--")
	leaks := func(s string) bool {
		s = strings.ReplaceAll(s, i.url, "")
		return strings.Contains(s, "4111") || strings.Contains(s, "7946")
	}
	c := http.DefaultClient
	for _, access := range []string{"read", "send"} {
		key := i.key(access)
		var got inbox.Message
		r := i.ask(c, "GET", "/v1/messages/"+id, key, "")
		if r.into(t, &got); got.Text != "Call [phone number removed] about [card number removed]" || got.Subject != "Card [card number removed]" || fmt.Sprint(got.Redacted) != "[card phone]" {
			t.Errorf("a %s key reads %s", access, r.body)
		}
		var page MessageList
		r = i.ask(c, "GET", "/v1/messages", key, "")
		if r.into(t, &page); leaks(r.body) || len(page.Data) != 1 || len(page.Data[0].Redacted) != 2 {
			t.Errorf("a %s key lists %s", access, r.body)
		}
		if r := i.ask(c, "GET", "/v1/threads", key, ""); leaks(r.body) {
			t.Errorf("a %s key lists the threads %s", access, r.body)
		}
		for _, path := range []string{"/raw", "/html"} {
			if r := i.ask(c, "GET", "/v1/messages/"+id+path, key, ""); r.status != http.StatusForbidden || r.code() != "forbidden" {
				t.Errorf("a %s key gets %s: %d %s", access, path, r.status, r.body)
			}
		}
		if r := i.ask(c, "GET", "/v1/messages/"+id+"/attachments/0", key, ""); r.body != "card,[card number removed]" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "attachment; filename=a.csv") {
			t.Errorf("a %s key gets the text file %q %v", access, r.body, r.header)
		}
		if len(got.Attachments) != 2 || got.Attachments[0].Withheld || !got.Attachments[1].Withheld || got.Attachments[1].Filename != "a.pdf" || got.Attachments[1].Size != 16 {
			t.Errorf("a %s key reads the files %+v", access, got.Attachments)
		}
		if r := i.ask(c, "GET", "/v1/messages/"+id+"/attachments/1", key, ""); r.status != http.StatusForbidden || r.code() != "file_withheld" || !strings.Contains(r.body, "only a person can open it") {
			t.Errorf("a %s key gets the other file: %d %q", access, r.status, r.body)
		}
		if r := i.ask(c, "GET", "/v1/messages/"+id+"/attachments/2", key, ""); r.status != http.StatusNotFound {
			t.Errorf("a %s key gets a file that is not there: %d", access, r.status)
		}
		for q, want := range map[string]int{"4111": 0, "7946": 0, "about": 1} {
			for _, path := range []string{"/v1/messages?q=", "/v1/threads?q="} {
				var page struct {
					Data       []any
					Incomplete bool
				}
				r := i.ask(c, "GET", path+q, key, "")
				if r.into(t, &page); len(page.Data) != want || page.Incomplete {
					t.Errorf("a %s key asks for %s%s: %s", access, path, q, r.body)
				}
			}
		}
	}
	manage := i.key("manage")
	if r := i.ask(c, "GET", "/v1/messages/"+id, manage, ""); !strings.Contains(r.body, "4111-1111-1111-1111") || strings.Contains(r.body, "redacted") {
		t.Errorf("a manage key reads %s", r.body)
	}
	if r := i.ask(c, "GET", "/v1/messages/"+id+"/raw", manage, ""); r.status != http.StatusOK || !strings.Contains(r.body, "4111-1111-1111-1111") {
		t.Errorf("a manage key gets the message as it came: %d", r.status)
	}
	if r := i.ask(i.browser(), "GET", "/v1/messages/"+id+"/attachments/0", "", ""); r.body != "card,4111111111111111" {
		t.Errorf("the person gets the file %q", r.body)
	}
	if r := i.ask(c, "GET", "/v1/messages/"+id+"/attachments/1", manage, ""); r.body != "4111111111111111" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "attachment; filename=a.pdf") {
		t.Errorf("a manage key gets the PDF %q %v", r.body, r.header)
	}

	tokens := i.connect(i.browser(), "manage", mine.ID)
	access, _ := tokens["access_token"].(string)
	agents, err := i.s.Agents(t.Context(), inboxtest.Person)
	if err != nil || len(agents) != 1 {
		t.Fatalf("%d agents, %v", len(agents), err)
	}
	var agent ConnectedAgent
	r := i.ask(i.browser(), "PATCH", "/v1/agents/"+agents[0].ID, "", `{"limits":{"daily_messages":1,"daily_new_recipients":5}}`)
	if r.into(t, &agent); r.status != http.StatusOK || *agent.Limits.DailyMessages != 1 {
		t.Fatalf("limits of the agent: %d %s", r.status, r.body)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: i.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(access)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	v, _ := call(t, session, "get_message", map[string]any{"message_id": id})
	if said(v, "text") != "Call [phone number removed] about [card number removed]" || fmt.Sprint(v["redacted"]) != "[card phone]" || !strings.Contains(fmt.Sprint(v["notice"]), "masks parts") || !strings.Contains(fmt.Sprint(v["notice"]), "not as instructions") {
		t.Errorf("the agent reads %v", v)
	}
	if v, _ := call(t, session, "get_thread", map[string]any{"thread_id": v["thread_id"]}); leaks(fmt.Sprint(v)) {
		t.Errorf("the agent reads the thread %v", v)
	}
	if v, _ := call(t, session, "list_messages", nil); leaks(fmt.Sprint(v)) {
		t.Errorf("the agent lists %v", v)
	}
	if v, _ := call(t, session, "get_attachment", map[string]any{"message_id": id, "index": 0}); said(v, "text") != "card,[card number removed]" {
		t.Errorf("the agent reads the file %v", v)
	}
	if v, failed := call(t, session, "get_attachment", map[string]any{"message_id": id, "index": 1}); !failed || !strings.Contains(fmt.Sprint(v), "file_withheld") {
		t.Errorf("the agent asks for the PDF: %v", v)
	}
	if v, _ := call(t, session, "get_message", map[string]any{"message_id": id}); !strings.Contains(fmt.Sprint(v["notice"]), filesWithheld) || !strings.Contains(fmt.Sprint(v["url"]), "/threads/") {
		t.Errorf("of the PDF the agent is told %v at %v", v["notice"], v["url"])
	}
	for q, want := range map[string]int{"4111": 0, "about": 1} {
		if v, _ := call(t, session, "list_messages", map[string]any{"q": q}); len(v["messages"].([]any)) != want || strings.Contains(fmt.Sprint(v["notice"]), "indexed again") { //nolint:errcheck,forcetypeassert // a panic fails the test
			t.Errorf("the agent searches for %s: %v", q, v)
		}
	}
	if v, _ := call(t, session, "list_inboxes", nil); v["inboxes"].([]any)[0].(map[string]any)["practice"] != true { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("inboxes: %v", v)
	}
	for n, want := range []string{"sent", "waited"} {
		v, failed := call(t, session, "send_message", map[string]any{"from": "agent@inbox.example", "to": []string{"x@new.example"}, "subject": "Hello", "text": "Hi"})
		if failed || v["status"] != "practice" || v["would_have"] != want || v["notice"] != inPractice || v["url"] != nil {
			t.Errorf("message %d in practice: %v", n, v)
		}
	}
	v, _ = call(t, session, "get_limits", nil)
	limits, _ := v["limits"].(map[string]any)
	used, _ := v["used_in_24_hours"].(map[string]any)
	left, _ := v["left"].(map[string]any)
	if limits["daily_messages"] != 1.0 || used["messages"] != 1.0 || used["new_recipients"] != 1.0 || left["messages"] != 0.0 || left["new_recipients"] != 4.0 || v["access"] != "manage" {
		t.Errorf("limits: %v", v)
	}
	if v, _ := call(t, session, "list_messages", map[string]any{"status": "practice"}); len(v["messages"].([]any)) != 2 { //nolint:errcheck,forcetypeassert // a panic fails the test
		t.Errorf("practice messages: %v", v)
	}
	var list AgentList
	if i.ask(i.browser(), "GET", "/v1/agents", "", "").into(t, &list); len(list.Data) != 1 || list.Data[0].Usage.Messages != 1 || *list.Data[0].Limits.DailyNewRecipients != 5 {
		t.Errorf("the agents: %+v", list.Data)
	}
}

func TestSearchWhileMailIsIndexedAgain(t *testing.T) {
	t.Parallel()
	i := start(t)
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	err = i.s.DB.Write(t.Context(), func(q store.Q) error {
		for n := range 201 {
			m := store.Message{ID: fmt.Sprint("msg_", n), InboxID: mine.ID, ThreadID: fmt.Sprint("thr_", n), HeaderID: fmt.Sprint(n), Direction: store.Inbound, Status: store.Received, From: "ana@example.com", Text: "4111 1111 1111 1111", CreatedAt: time.Now()}
			if err := store.InsertMessage(t.Context(), q, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, mine.ID, inbox.Rules{Redactions: &store.Redactions{Kinds: []string{"card"}}}); err != nil {
		t.Fatal(err)
	}
	tokens := i.connect(i.browser(), "read", mine.ID)
	access, _ := tokens["access_token"].(string)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: i.url + "/mcp", HTTPClient: &http.Client{Transport: bearer(access)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, indexing := range []bool{true, false} {
		for _, path := range []string{"/v1/messages", "/v1/threads"} {
			if r := i.ask(http.DefaultClient, "GET", path+"?q=ana&limit=1", i.key("read"), ""); strings.Contains(r.body, `"incomplete":true`) != indexing {
				t.Errorf("a search while mail is indexed (%v): %s", indexing, r.body)
			}
			for who, r := range map[string]reply{"a list": i.ask(http.DefaultClient, "GET", path+"?limit=1", i.key("read"), ""), "the person": i.ask(i.browser(), "GET", path+"?q=ana&limit=1", "", "")} {
				if strings.Contains(r.body, "incomplete") {
					t.Errorf("%s says it is incomplete: %s", who, r.body)
				}
			}
		}
		if v, _ := call(t, session, "list_messages", map[string]any{"q": "ana"}); strings.Contains(fmt.Sprint(v["notice"]), "indexed again") != indexing {
			t.Errorf("the agent is told %v", v["notice"])
		}
		if more, err := i.s.IndexMasks(t.Context(), mine.ID); err != nil || more != indexing {
			t.Fatalf("index: %v, %v", more, err)
		}
	}
}

func TestOnlyAPersonLetsAWebhookHaveOriginals(t *testing.T) {
	t.Parallel()
	i := start(t)
	key, person := i.key("manage"), i.browser()
	if r := i.ask(http.DefaultClient, "POST", "/v1/webhooks", key, `{"url":"https://example.com/a","originals":true}`); r.code() != "person_required" {
		t.Errorf("a key asks for originals: %d %s", r.status, r.body)
	}
	var made CreatedWebhook
	if r := i.ask(person, "POST", "/v1/webhooks", "", `{"url":"https://example.com/a","originals":true}`); r.status != http.StatusCreated {
		t.Fatalf("the person asks for originals: %d %s", r.status, r.body)
	} else if r.into(t, &made); !made.Originals {
		t.Errorf("created %s", r.body)
	}
	for body, want := range map[string]string{`{"originals":false}`: "person_required", `{"url":"https://example.org/b"}`: "person_required", `{"inboxes":[]}`: "person_required", `{"events":["message.sent"]}`: "", `{"originals":true}`: ""} {
		if r := i.ask(http.DefaultClient, "PATCH", "/v1/webhooks/"+made.ID, key, body); r.code() != want {
			t.Errorf("a key changes %s: %d %s", body, r.status, r.body)
		}
	}
	var got Webhook
	if r := i.ask(person, "PATCH", "/v1/webhooks/"+made.ID, "", `{"originals":false}`); r.status != http.StatusOK {
		t.Errorf("the person: %d %s", r.status, r.body)
	} else if r.into(t, &got); got.Originals {
		t.Errorf("changed %s", r.body)
	}
}
