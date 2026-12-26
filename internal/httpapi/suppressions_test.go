package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/passkey/passkeytest"
	"github.com/afluem/inbox/internal/store"
)

func TestSuppressionsOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	var v Suppression
	if r := i.ask(c, "POST", "/v1/suppressions", "", `{"address":"Ana@Example.com","note":"Asked for no more"}`); r.status != http.StatusCreated {
		t.Fatalf("suppress: %d %s", r.status, r.body)
	} else if r.into(t, &v); v.Address != "ana@example.com" || v.Reason != "manual" || v.Detail != "Asked for no more" || v.CreatedBy != inboxtest.Person.Name {
		t.Errorf("suppressed %+v", v)
	}
	if r := i.ask(c, "POST", "/v1/suppressions", "", `{"address":"ana@example.com"}`); r.status != http.StatusConflict || r.code() != "already_suppressed" {
		t.Errorf("twice: %d %s", r.status, r.body)
	}
	for n := range 3 {
		if r := i.ask(c, "POST", "/v1/suppressions", "", fmt.Sprintf(`{"address":"b%d@example.com"}`, n)); r.status != http.StatusCreated {
			t.Fatalf("suppress: %d %s", r.status, r.body)
		}
	}
	var page SuppressionList
	i.ask(c, "GET", "/v1/suppressions?limit=2", "", "").into(t, &page)
	if len(page.Data) != 2 || page.Data[0].Address != "ana@example.com" || page.NextCursor != "b0@example.com" {
		t.Errorf("the first page is %+v", page)
	}
	i.ask(c, "GET", "/v1/suppressions?limit=2&cursor="+page.NextCursor, "", "").into(t, &page)
	if len(page.Data) != 2 || page.Data[1].Address != "b2@example.com" {
		t.Errorf("the second page is %+v", page)
	}
	page = SuppressionList{}
	if i.ask(c, "GET", "/v1/suppressions?q=ana", "", "").into(t, &page); len(page.Data) != 1 || page.NextCursor != "" {
		t.Errorf("the search found %+v", page)
	}
	box, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"from":"` + box.Address + `","to":["ana@example.com"],"subject":"Hi","text":"Hi"}`
	if r := i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), body); r.status != http.StatusUnprocessableEntity || r.code() != "suppressed" || strings.Contains(r.body, "Asked for") {
		t.Errorf("a key writes to it: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "DELETE", "/v1/suppressions/ana@example.com", "", ""); r.status != http.StatusNoContent {
		t.Errorf("allow: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "DELETE", "/v1/suppressions/ana@example.com", "", ""); r.status != http.StatusNotFound {
		t.Errorf("allow twice: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), body); r.status != http.StatusCreated {
		t.Errorf("a key writes to it again: %d %s", r.status, r.body)
	}
}

func TestPausesOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	var h Health
	if i.ask(c, "GET", "/v1/sending/health", "", "").into(t, &h); len(h.Pauses) != 0 || h.Returns != (Returns{}) {
		t.Errorf("at first %+v", h)
	}
	err := i.s.DB.Write(t.Context(), func(q store.Q) error {
		_, err := store.PauseSending(t.Context(), q, store.Pause{Kind: "domain", Subject: "example.com", Name: "example.com", Reason: "Ten messages came back", At: i.s.Now()})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if i.ask(c, "GET", "/v1/sending/health", "", "").into(t, &h); len(h.Pauses) != 1 || h.Pauses[0].Subject != "example.com" {
		t.Fatalf("paused %+v", h)
	}
	if r := i.ask(c, "DELETE", "/v1/sending/pauses/domain/example.com", "", ""); r.status != http.StatusNoContent {
		t.Errorf("resume: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "DELETE", "/v1/sending/pauses/domain/example.com", "", ""); r.status != http.StatusNotFound {
		t.Errorf("resume twice: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "DELETE", "/v1/sending/pauses/inbox/example.com", "", ""); r.status != http.StatusUnprocessableEntity {
		t.Errorf("another kind: %d %s", r.status, r.body)
	}
}

func TestLabelOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	box, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "a", "Shop")
	if err != nil {
		t.Fatal(err)
	}
	rules := func(outgoing string) (int, Inbox) {
		var v Inbox
		r := i.ask(c, "PATCH", "/v1/inboxes/"+box.ID, "", `{"send_policy":"anyone","outgoing":{"links":[],"answers_carry":false,"after_reading":"off","kinds":[],"words":[]`+outgoing+"}}")
		if r.status == http.StatusOK {
			r.into(t, &v)
		}
		return r.status, v
	}
	for outgoing, want := range map[string]int{`,"label":{"when":"sometimes"}`: http.StatusUnprocessableEntity, `,"label":{"when":"always","text":"See example.com"}`: http.StatusUnprocessableEntity} {
		if status, _ := rules(outgoing); status != want {
			t.Errorf("%s: %d", outgoing, status)
		}
	}
	for _, step := range []struct {
		outgoing string
		want     store.Label
	}{
		{"", store.Label{When: store.LabelUnattended}},
		{`,"label":{"when":"always","text":"An assistant wrote this."}`, store.Label{When: store.LabelAlways, Text: "An assistant wrote this."}},
		{"", store.Label{When: store.LabelAlways, Text: "An assistant wrote this."}},
	} {
		if status, v := rules(step.outgoing); status != http.StatusOK || v.Outgoing.Label != step.want {
			t.Errorf("%s: %d, %+v", step.outgoing, status, v.Outgoing.Label)
		}
	}
	var m inbox.Message
	i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), `{"from":"`+box.Address+`","to":["ana@gmail.com"],"subject":"Hi","text":"Hello","html":"<p style='position:fixed;top:0'>Hello</p>"}`).into(t, &m)
	if m.Status != store.Queued || m.Label != "An assistant wrote this." || !m.HTMLLeftOut || !strings.HasPrefix(m.Text, m.Label+"\n\nHello") {
		t.Errorf("a key wrote %+v", m)
	}
	if err := i.s.DB.Write(t.Context(), func(q store.Q) error {
		sent, err := store.GetMessage(t.Context(), q, m.ID)
		sent.Status = store.Sent
		return errors.Join(err, store.SaveMessage(t.Context(), q, sent))
	}); err != nil {
		t.Fatal(err)
	}
	var h Health
	if i.ask(c, "GET", "/v1/sending/health", "", "").into(t, &h); !slices.Equal(h.Gmail, []Gmail{{Domain: "inbox.example", Messages: 1, Limit: 5000}}) {
		t.Errorf("mail to Gmail: %+v", h.Gmail)
	}
}

func TestReviewOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	c := i.browser()
	i.s.Passkeys = passkey.New("https://inbox.example")
	box, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	var rules Inbox
	if r := i.ask(c, "PATCH", "/v1/inboxes/"+box.ID, "", `{"send_policy":"anyone","outgoing":{"links":["Docs.Example.com"],"answers_carry":false,"after_reading":"unverified","kinds":["card"],"words":["Heron"]}}`); r.status != http.StatusOK {
		t.Fatalf("rules: %d %s", r.status, r.body)
	} else if r.into(t, &rules); len(rules.Outgoing.Links) != 1 || rules.Outgoing.Links[0] != "docs.example.com" || len(rules.Outgoing.Words) != 1 {
		t.Errorf("the rules are %+v", rules.Outgoing)
	}
	if r := i.ask(c, "PATCH", "/v1/inboxes/"+box.ID, "", `{"outgoing":{"links":["not a site"],"answers_carry":false,"after_reading":"off","kinds":[],"words":[]}}`); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a site that is none: %d %s", r.status, r.body)
	}
	draft := func(text string) string {
		b, _ := json.Marshal(NewMessage{From: box.Address, To: []string{"x@elsewhere.example"}, Subject: "Hi", Text: text})
		return string(b)
	}
	const card = "Charge 4111 1111 1111 1111"
	var m inbox.Message
	if i.ask(http.DefaultClient, "POST", "/v1/messages", i.key("send"), draft(card)).into(t, &m); m.Status != store.WaitingApproval || m.Review != nil {
		t.Fatalf("a key wrote %+v", m)
	}
	if i.ask(c, "GET", "/v1/messages/"+m.ID, "", "").into(t, &m); m.Review == nil || !m.Review.Sensitive || !slices.Equal(m.Review.Checks(), []string{"personal_data"}) || m.Review.Digest == "" {
		t.Fatalf("a person reads %+v", m.Review)
	}
	approve := "/v1/messages/" + m.ID + "/approve"
	if r := i.ask(c, "POST", approve, "", `{"digest":"00"}`); r.status != http.StatusConflict || r.code() != "changed" {
		t.Errorf("another digest: %d %s", r.status, r.body)
	}

	pack := base64.RawURLEncoding.EncodeToString
	var o PasskeyOptions
	i.ask(c, "POST", "/v1/account/passkeys/challenge", "", `{"password":"`+inboxtest.Password+`"}`).into(t, &o)
	d := passkeytest.New(t, i.s.Passkeys.Host, i.s.Passkeys.Origin, -7)
	a := d.Add(o.Challenge)
	made, _ := json.Marshal(NewPasskey{"Laptop", pack(a.ID), pack(a.Client), pack(a.Authenticator), pack(a.Public)})
	if r := i.ask(c, "POST", "/v1/account/passkeys", "", string(made)); r.status != http.StatusCreated {
		t.Fatalf("add a passkey: %d %s", r.status, r.body)
	}
	later := i.s.Now().Add(inbox.ProofLasts + time.Second)
	i.s.Now = func() time.Time { return later }
	yes := `{"digest":"` + m.Review.Digest + `"}`
	if r := i.ask(c, "POST", approve, "", yes); r.status != http.StatusForbidden || r.code() != "proof_required" {
		t.Fatalf("a while after the login: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/account/proof", "", "{}"); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a proof of nothing: %d %s", r.status, r.body)
	}
	var challenge PasskeyChallenge
	i.ask(http.DefaultClient, "POST", "/v1/login/passkey/challenge", "", "").into(t, &challenge)
	a = d.Prove(challenge.Challenge)
	proof, _ := json.Marshal(PersonProof{Passkey: &PasskeyLogin{pack(a.ID), pack(a.Client), pack(a.Authenticator), pack(a.Signature), pack([]byte(o.UserID))}})
	if r := i.ask(c, "POST", "/v1/account/proof", "", string(proof)); r.status != http.StatusNoContent {
		t.Fatalf("prove with a passkey: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", "/v1/account/proof", "", string(proof)); r.status != http.StatusForbidden {
		t.Errorf("the same answer of the passkey twice: %d %s", r.status, r.body)
	}
	if r := i.ask(c, "POST", approve, "", yes); r.status != http.StatusOK {
		t.Errorf("approve: %d %s", r.status, r.body)
	}

	var p Precheck
	if i.ask(c, "POST", "/v1/messages/check", "", draft(card)).into(t, &p); len(p.Findings) != 1 || p.Findings[0] != (store.Finding{Check: "personal_data", Detail: "This message has a card number"}) {
		t.Errorf("a person is told %+v", p)
	}
	if i.ask(c, "POST", "/v1/messages/check", "", draft("See https://new.example/page")).into(t, &p); len(p.Findings) != 0 {
		t.Errorf("a person is told %+v", p)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/messages/check", i.key("manage"), draft(card)); r.status != http.StatusForbidden {
		t.Errorf("a key asks: %d %s", r.status, r.body)
	}
}
