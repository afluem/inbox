package httpapi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

func TestPeopleOverREST(t *testing.T) {
	t.Parallel()
	i := start(t)
	mine, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "mine", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := i.s.SetNoticeAddress(t.Context(), inboxtest.Person, "team@example.com"); err != nil {
		t.Fatal(err)
	}
	admin := i.browser()
	var made CreatedInvitation
	r := i.ask(admin, "POST", "/v1/invitations", "", `{"email":"marina@example.com","role":"approver","inboxes":["mine@inbox.example"]}`)
	if r.into(t, &made); r.status != http.StatusCreated || made.Inboxes[0] != mine.ID || made.InvitedBy != inboxtest.Person.Name {
		t.Fatalf("invite: %d %s", r.status, r.body)
	}
	if r := i.ask(admin, "GET", "/v1/invitations", "", ""); !strings.Contains(r.body, "marina@example.com") || strings.Contains(r.body, "ibx_join_") {
		t.Errorf("the invitations: %d %s", r.status, r.body)
	}
	at, token, _ := strings.Cut(made.Link, "#")
	if at != i.url+"/join" {
		t.Errorf("the link goes to %s", at)
	}
	body := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	var purpose LinkPurpose
	r = i.ask(http.DefaultClient, "POST", "/v1/links/open", "", body(LinkToken{token}))
	if r.into(t, &purpose); r.status != http.StatusOK || purpose.Kind != "invitation" || purpose.Email != "marina@example.com" || purpose.Role != store.RoleApprover {
		t.Errorf("open the link: %d %s", r.status, r.body)
	}
	marina := i.browser()
	if r := i.ask(marina, "POST", "/v1/links/use", "", body(LinkUse{token, inboxtest.Password})); r.status != http.StatusNoContent {
		t.Fatalf("use the link: %d %s", r.status, r.body)
	}
	if r := i.ask(http.DefaultClient, "POST", "/v1/links/open", "", body(LinkToken{token})); r.status != http.StatusGone || r.code() != "link_ended" {
		t.Errorf("open a used link: %d %s", r.status, r.body)
	}
	var v Instance
	if i.ask(marina, "GET", "/v1/instance", "", "").into(t, &v); v.Email != "marina@example.com" || v.Role != store.RoleApprover || v.NoticeAddress != "" || v.Relay != "" || v.Sending != sendsByRelay {
		t.Errorf("an approver sees the instance %+v", v)
	}
	var me Me
	if i.ask(marina, "GET", "/v1/me", "", "").into(t, &me); me.Role != store.RoleApprover || len(me.Inboxes) != 1 {
		t.Errorf("an approver is %+v", me)
	}
	var people PersonList
	if i.ask(admin, "GET", "/v1/people", "", "").into(t, &people); len(people.Data) != 2 || !people.Data[0].You || people.Data[1].You || people.Data[1].LastSeenAt == nil {
		t.Fatalf("the people: %+v", people.Data)
	}
	who := "/v1/people/" + people.Data[1].ID
	var changed Person
	if r = i.ask(admin, "PATCH", who, "", `{"role":"reader","inboxes":[]}`); r.status != http.StatusOK {
		t.Fatalf("change a person: %d %s", r.status, r.body)
	}
	if r.into(t, &changed); changed.Role != store.RoleReader || len(changed.Inboxes) != 0 {
		t.Errorf("changed to %+v", changed)
	}
	var link PasswordLink
	if i.ask(admin, "POST", who+"/password-link", "", "").into(t, &link); !strings.HasPrefix(link.Link, i.url+"/password#") {
		t.Errorf("a password link: %+v", link)
	}
	_, token, _ = strings.Cut(link.Link, "#")
	if i.ask(http.DefaultClient, "POST", "/v1/links/open", "", body(LinkToken{token})).into(t, &purpose); purpose.Kind != "password" {
		t.Errorf("the link is for %+v", purpose)
	}
	if r := i.ask(admin, "DELETE", who, "", ""); r.status != http.StatusNoContent {
		t.Errorf("remove a person: %d %s", r.status, r.body)
	}
	if r := i.ask(marina, "GET", "/v1/instance", "", ""); r.status != http.StatusUnauthorized {
		t.Errorf("a removed person asks: %d %s", r.status, r.body)
	}
	if r := i.ask(admin, "DELETE", "/v1/people/"+people.Data[0].ID, "", ""); r.status != http.StatusConflict || r.code() != "last_admin" {
		t.Errorf("the only administrator leaves: %d %s", r.status, r.body)
	}
}

func TestReaderInTheConsole(t *testing.T) {
	t.Parallel()
	i := start(t)
	if _, err := i.s.CreateInbox(t.Context(), inboxtest.Person, "agent", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := i.s.UpdateInbox(t.Context(), inboxtest.Person, "agent@inbox.example", inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)}); err != nil {
		t.Fatal(err)
	}
	held := i.receive("agent@inbox.example", "ana@example.com", "Subject: Hello\r\nContent-Type: text/html\r\n\r\n<p>hi</p>\r\n")
	reader := i.join("reader@example.com", store.RoleReader)
	for _, path := range []string{"", "/raw", "/html", "/history"} {
		if r := i.ask(reader, "GET", "/v1/messages/"+held+path, "", ""); r.status != http.StatusOK {
			t.Errorf("a reader reads a held message%s: %d %s", path, r.status, r.body)
		}
	}
	for _, ask := range [][2]string{{"POST", "/v1/messages/" + held + "/release"}, {"DELETE", "/v1/messages/" + held}} {
		if r := i.ask(reader, ask[0], ask[1], "", ""); r.status != http.StatusForbidden || r.code() != "role_required" {
			t.Errorf("a reader asks %s %s: %d %s", ask[0], ask[1], r.status, r.body)
		}
	}
	if r := i.ask(i.join("approver@example.com", store.RoleApprover), "DELETE", "/v1/messages/"+held, "", ""); r.status != http.StatusNoContent {
		t.Errorf("an approver deletes a held message: %d %s", r.status, r.body)
	}
}

func TestARequestDoesNotOutliveItsRole(t *testing.T) {
	t.Parallel()
	i := start(t)
	_, session := inboxtest.Join(t, i.s, "marina@example.com", store.RoleAdmin)
	marina, err := i.s.BySession(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"role":"admin"}`
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(i.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "PATCH /v1/people/%s HTTP/1.1\r\nHost: %s\r\nCookie: inbox=%s\r\nOrigin: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n",
		marina.ID, strings.TrimPrefix(i.url, "http://"), session, i.url, len(body))
	time.Sleep(100 * time.Millisecond)
	if _, err := i.s.ChangePerson(t.Context(), inboxtest.Person, marina.ID, new(store.RoleReader), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, body); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if a, err := i.s.BySession(t.Context(), session); res.StatusCode != http.StatusForbidden || err != nil || a.Role != store.RoleReader {
		t.Errorf("answered %d, and they are %s, %v", res.StatusCode, a.Role, err)
	}
}
