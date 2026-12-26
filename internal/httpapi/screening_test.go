package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/webhook"
)

func TestScreening(t *testing.T) {
	t.Parallel()
	i := startWith(t, config.Config{PrivateWebhooks: true})
	i.s.Ask = webhook.Ask(webhook.Client(true), time.Now)
	var got string
	program := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		_, _ = io.WriteString(w, `{"action":"hold","note":"Looks like fraud"}`)
	}))
	defer program.Close()
	c := i.browser()
	i.ask(c, "POST", "/v1/inboxes", "", `{"address":"a"}`)
	var v ScreeningHook
	if i.ask(c, "GET", "/v1/screening", "", "").into(t, &v); v.URL != "" || v.Timeout != 5 || v.Unanswered != "let" || v.Shadow {
		t.Errorf("at first: %+v", v)
	}
	if r := i.ask(c, "PUT", "/v1/screening", "", `{"url":"ftp://a.example"}`); r.code() != "invalid" {
		t.Errorf("another kind of address: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "PUT", "/v1/screening", "", `{"url":"`+program.URL+`","timeout":11}`); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a timeout of 11 seconds: %d %s", r.status, r.body)
	}
	if i.ask(c, "PUT", "/v1/screening", "", `{"url":"`+program.URL+`","timeout":2}`).into(t, &v); v.Secret == "" || v.Timeout != 2 || v.CreatedAt == nil {
		t.Errorf("set: %+v", v)
	}
	if r := i.ask(c, "GET", "/v1/screening", "", ""); strings.Contains(r.body, "secret") {
		t.Errorf("the secret is shown again: %s", r.body)
	}
	id := i.receive("a@inbox.example", "ana@example.com", "Subject: An offer\r\n\r\nHello")
	if !strings.Contains(got, `"type":"message.screening"`) || !strings.Contains(got, `"subject":"An offer"`) || !strings.Contains(got, `"id":"`+id+`"`) {
		t.Errorf("it was asked %s", got)
	}
	if r := i.ask(c, "GET", "/v1/messages/"+id, "", ""); !strings.Contains(r.body, `"status":"held"`) || !strings.Contains(r.body, "Held by the screening program") || !strings.Contains(r.body, "Looks like fraud") {
		t.Errorf("a person reads %s", r.body)
	}
	i.ask(c, "POST", "/v1/messages/"+id+"/release", "", "")
	if r := i.ask(http.DefaultClient, "GET", "/v1/messages/"+id, i.key("manage"), ""); !strings.Contains(r.body, `"screened":true`) || strings.Contains(r.body, "Looks like fraud") {
		t.Errorf("a key reads %s", r.body)
	}
	var said ScreeningAnswer
	if i.ask(c, "POST", "/v1/screening/test", "", "").into(t, &said); said.Action != "hold" || said.Note != "Looks like fraud" {
		t.Errorf("the test: %+v", said)
	}
	if r := i.ask(c, "POST", "/v1/screening/secret", "", ""); !strings.Contains(r.body, "whsec_") || strings.Contains(r.body, v.Secret) {
		t.Errorf("a new secret: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "DELETE", "/v1/screening", "", ""); r.status != http.StatusNoContent {
		t.Errorf("stopping it: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/screening/test", "", ""); r.code() != "not_found" {
		t.Errorf("a test without a program: %d %s", r.status, r.body)
	}
}

func TestReturns(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	i.ask(c, "POST", "/v1/inboxes", "", `{"address":"a"}`)
	var sent struct{ ID string }
	i.ask(c, "POST", "/v1/messages", "", `{"from":"a@inbox.example","to":["ana@example.com"],"subject":"Hi","text":"Hello"}`).into(t, &sent)
	m, err := store.GetMessage(t.Context(), i.s.DB.Read(), sent.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.Status, m.Done = store.Sent, []string{"ana@example.com"}
	if err := i.s.DB.Write(t.Context(), func(q store.Q) error { return store.SaveMessage(t.Context(), q, m) }); err != nil {
		t.Fatal(err)
	}
	key := i.key("returns")
	event := `{"type":"bounce","address":"ana@example.com","message_id":"` + m.HeaderID + `","status":"5.1.1","detail":"no such user"}`
	stray := `{"type":"complaint","address":"eva@example.com","message_id":"` + m.HeaderID + `","status":"","detail":""}`
	if r := i.ask(http.DefaultClient, "POST", "/v1/returns", key, `{"events":[`+event+`,`+stray+`]}`); r.status != http.StatusOK || !strings.Contains(r.body, `"counted":1,"ignored":1`) {
		t.Errorf("the events: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "GET", "/v1/suppressions", "", ""); !strings.Contains(r.body, "ana@example.com") || strings.Contains(r.body, "eva@example.com") {
		t.Errorf("who gets no mail: %s", r.body)
	}
	for name, body := range map[string]string{"no events": `{"events":[]}`, "another type": `{"events":[{"type":"open","address":"a@b.example","message_id":"x"}]}`, "nothing": `{}`} {
		if r := i.ask(http.DefaultClient, "POST", "/v1/returns", key, body); r.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if r := i.ask(http.DefaultClient, "GET", "/v1/messages/"+m.ID, key, ""); r.status != http.StatusForbidden {
		t.Errorf("the key reads mail: %d", r.status)
	}
}
