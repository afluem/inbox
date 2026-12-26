package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/passkey/passkeytest"
	"github.com/afluem/inbox/internal/store"
)

func TestAccountOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	here, there := i.browser(), i.browser()
	var v Account
	if i.ask(here, "GET", "/v1/account", "", "").into(t, &v); v.Email != inboxtest.Person.Name || v.Role != "admin" || v.Elsewhere != 1 || len(v.Passkeys) != 0 {
		t.Errorf("the account is %+v", v)
	}
	if r := i.ask(here, "POST", "/v1/account/password", "", `{"current":"not my password","password":"another horse battery"}`); r.status != http.StatusUnprocessableEntity || r.code() != "invalid" {
		t.Errorf("a wrong password: %d %s", r.status, r.body)
	}
	if r := i.ask(here, "POST", "/v1/account/password", "", `{"current":"`+inboxtest.Password+`","password":"another horse battery"}`); r.status != http.StatusNoContent {
		t.Fatalf("change the password: %d %s", r.status, r.body)
	}
	if r := i.ask(there, "GET", "/v1/account", "", ""); r.status != http.StatusUnauthorized {
		t.Errorf("the other browser: %d %s", r.status, r.body)
	}
	var out LoggedOut
	if r := i.ask(here, "POST", "/v1/account/logout-elsewhere", "", ""); r.status != http.StatusOK {
		t.Errorf("log out elsewhere: %d %s", r.status, r.body)
	} else if r.into(t, &out); out.Sessions != 0 {
		t.Errorf("logged out in %d", out.Sessions)
	}
	if r := i.ask(here, "POST", "/v1/account/passkeys/challenge", "", `{"password":"another horse battery"}`); r.status != http.StatusConflict || r.code() != "no_passkeys" {
		t.Errorf("a passkey at a number: %d %s", r.status, r.body)
	}
}

func TestPasskeyOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	i.s.Passkeys = passkey.New("https://inbox.example")
	pack := base64.RawURLEncoding.EncodeToString
	body := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	mine := i.browser()
	var c PasskeyChallenge
	if i.ask(http.DefaultClient, "POST", "/v1/login/passkey/challenge", "", "").into(t, &c); c.Available || c.Challenge != "" {
		t.Errorf("nobody has a passkey, and the answer is %+v", c)
	}
	var o PasskeyOptions
	if i.ask(mine, "POST", "/v1/account/passkeys/challenge", "", body(PersonProof{Password: inboxtest.Password})).into(t, &o); o.Host != "inbox.example" || o.UserID != inboxtest.Person.ID || len(o.Algorithms) != 3 {
		t.Fatalf("the options are %+v", o)
	}
	d := passkeytest.New(t, i.s.Passkeys.Host, i.s.Passkeys.Origin, -7)
	a := d.Add(o.Challenge)
	n := NewPasskey{"Laptop", pack(a.ID), pack(a.Client), pack(a.Authenticator), pack(a.Public)}
	broken := n
	broken.PublicKey = "not base64url!"
	if r := i.ask(mine, "POST", "/v1/account/passkeys", "", body(broken)); r.status != http.StatusUnprocessableEntity || r.code() != "invalid" {
		t.Errorf("a broken value: %d %s", r.status, r.body)
	}
	var p Passkey
	if r := i.ask(mine, "POST", "/v1/account/passkeys", "", body(n)); r.status != http.StatusCreated {
		t.Fatalf("add a passkey: %d %s", r.status, r.body)
	} else if r.into(t, &p); p.Name != "Laptop" || p.LastUsedAt != nil {
		t.Errorf("added %+v", p)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/login", "", body(Credentials{inboxtest.Person.Name, inboxtest.Password})); r.status != http.StatusForbidden || r.code() != "passkey_required" || !strings.Contains(r.body, i.url) {
		t.Errorf("the password alone: %d %s", r.status, r.body)
	}
	if i.ask(http.DefaultClient, "POST", "/v1/login/passkey/challenge", "", "").into(t, &c); !c.Available || c.Host != "inbox.example" {
		t.Errorf("the challenge is %+v", c)
	}
	a = d.Prove(c.Challenge)
	proof := body(PasskeyLogin{pack(a.ID), pack(a.Client), pack(a.Authenticator), pack(a.Signature), pack([]byte(o.UserID))})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Client{Jar: jar}
	if r := i.ask(other, "POST", "/v1/login/passkey", "", proof); r.status != http.StatusNoContent {
		t.Fatalf("log in: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/login/passkey", "", proof); r.status != http.StatusForbidden || r.code() != "passkey_refused" || r.header.Get("Set-Cookie") != "" && !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("the same proof: %d %s, %s", r.status, r.body, r.header.Get("Set-Cookie"))
	}
	var people PersonList
	if i.ask(other, "GET", "/v1/people", "", "").into(t, &people); people.Data[0].Passkeys != 1 {
		t.Errorf("the people are %+v", people.Data)
	}
	if r := i.ask(other, "DELETE", "/v1/account/passkeys/"+p.ID, "", ""); r.status != http.StatusNoContent {
		t.Errorf("remove it: %d %s", r.status, r.body)
	}
}

func TestOwnNotices(t *testing.T) {
	t.Parallel()
	i := start(t)
	approver, reader := i.join("tove@example.com", store.RoleApprover), i.join("ravi@example.com", store.RoleReader)
	for _, on := range []bool{true, false} {
		var v Account
		if i.ask(approver, "PATCH", "/v1/account", "", fmt.Sprintf(`{"notices":%v}`, on)).into(t, &v); v.Notices != on || v.Email != "tove@example.com" {
			t.Errorf("notices set to %v: %+v", on, v)
		}
		if i.ask(approver, "GET", "/v1/account", "", "").into(t, &v); v.Notices != on {
			t.Errorf("then they are %v", v.Notices)
		}
	}
	if r := i.ask(reader, "PATCH", "/v1/account", "", `{"notices":true}`); r.status != http.StatusForbidden || r.code() != "role_required" {
		t.Errorf("a reader: %d %s", r.status, r.body)
	}
}
