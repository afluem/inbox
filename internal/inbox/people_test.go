package inbox_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

func TestRoles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	people := map[string]inbox.Actor{store.RoleAdmin: person}
	people[store.RoleReader], _ = inboxtest.Join(t, s, "reader@example.com", store.RoleReader)
	people[store.RoleApprover], _ = inboxtest.Join(t, s, "approver@example.com", store.RoleApprover)
	people["none"] = inbox.Actor{Kind: inbox.Person, ID: "acc_none", Name: "none"}
	waits := func() string {
		m, err := s.Send(ctx, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"})
		if err != nil || m.Status != store.WaitingApproval {
			t.Fatalf("the agent wrote a message that is %s, %v", m.Status, err)
		}
		return m.ID
	}
	n := 0
	held := func() string {
		n++
		m := receive(t, s, i.Address, letter{from: "ana@example.com", body: strings.Repeat("x", n)})
		if m.Status != store.Held {
			t.Fatalf("the message is %s", m.Status)
		}
		return m.ID
	}
	for _, tc := range []struct {
		name, needs string
		do          func(inbox.Actor) error
	}{
		{"read held mail", store.RoleReader, func(a inbox.Actor) error { _, err := s.Get(ctx, a, held()); return err }},
		{"list held mail", store.RoleReader, func(a inbox.Actor) error {
			_, err := s.List(ctx, a, "", store.Filter{Status: store.Held, Limit: 1})
			return err
		}},
		{"read the original", store.RoleReader, func(a inbox.Actor) error { _, err := s.Original(ctx, a, held()); return err }},
		{"read the history", store.RoleReader, func(a inbox.Actor) error { _, err := s.History(ctx, a, held()); return err }},
		{"list the domains", store.RoleReader, func(a inbox.Actor) error { _, err := s.Domains(ctx, a); return err }},
		{"approve", store.RoleApprover, func(a inbox.Actor) error { _, err := s.Approve(ctx, a, waits(), "", ""); return err }},
		{"reject", store.RoleApprover, func(a inbox.Actor) error { _, err := s.Reject(ctx, a, waits(), ""); return err }},
		{"release", store.RoleApprover, func(a inbox.Actor) error { _, err := s.Release(ctx, a, held(), ""); return err }},
		{"delete a held message", store.RoleApprover, func(a inbox.Actor) error { return s.DeleteMessage(ctx, a, held()) }},
		{"write", store.RoleApprover, func(a inbox.Actor) error {
			_, err := s.Send(ctx, a, inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"})
			return err
		}},
		{"delete another message", store.RoleAdmin, func(a inbox.Actor) error { return s.DeleteMessage(ctx, a, waits()) }},
		{"change a rule", store.RoleAdmin, func(a inbox.Actor) error {
			_, err := s.UpdateInbox(ctx, a, i.ID, inbox.Rules{DailyLimit: new(50000)})
			return err
		}},
		{"rename an inbox", store.RoleAdmin, func(a inbox.Actor) error {
			_, err := s.UpdateInbox(ctx, a, i.ID, inbox.Rules{Name: new("A")})
			return err
		}},
		{"create an inbox", store.RoleAdmin, func(a inbox.Actor) error { _, err := s.CreateInbox(ctx, a, "", ""); return err }},
		{"create a key", store.RoleAdmin, func(a inbox.Actor) error {
			_, _, err := s.CreateKey(ctx, a, "x", store.AccessManage, nil, store.Limits{})
			return err
		}},
		{"connect an agent", store.RoleAdmin, func(a inbox.Actor) error {
			c, err := s.RegisterClient(ctx, "Claude", []string{"https://example.com/callback"})
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.Allow(ctx, a, c, "https://example.com/callback", "x", store.AccessRead, nil, store.Limits{})
			return err
		}},
		{"add a webhook", store.RoleAdmin, func(a inbox.Actor) error {
			_, err := s.CreateWebhook(ctx, a, inbox.NewWebhook{URL: "https://example.com/hook"})
			return err
		}},
		{"read the activity", store.RoleAdmin, func(a inbox.Actor) error { _, err := s.Activity(ctx, a, "", 0, 1); return err }},
		{"set the notice address", store.RoleAdmin, func(a inbox.Actor) error {
			_, err := s.SetNoticeAddress(ctx, a, "bia@example.com")
			return err
		}},
		{"list people", store.RoleAdmin, func(a inbox.Actor) error { _, err := s.People(ctx, a); return err }},
		{"list invitations", store.RoleAdmin, func(a inbox.Actor) error { _, err := s.Invitations(ctx, a); return err }},
		{"invite", store.RoleAdmin, func(a inbox.Actor) error {
			_, err := s.Invite(ctx, a, "new@example.com", store.RoleAdmin, nil)
			return err
		}},
		{"change their own role", store.RoleAdmin, func(a inbox.Actor) error {
			_, err := s.ChangePerson(ctx, a, a.ID, new(store.RoleAdmin), nil)
			return err
		}},
		{"make a password link", store.RoleAdmin, func(a inbox.Actor) error {
			_, _, err := s.PasswordLink(ctx, a, people[store.RoleReader].ID)
			return err
		}},
	} {
		for role, a := range people {
			err := tc.do(a)
			if may := slices.Index(inbox.Roles, role) >= slices.Index(inbox.Roles, tc.needs); may != (err == nil) || (!may && code(err) != "role_required") {
				t.Errorf("%s as %s: %v", tc.name, role, err)
			}
		}
	}
	for _, a := range []inbox.Actor{agent("manage"), {Kind: inbox.APIKey, ID: "key_test", Name: "test", Access: "manage"}} {
		if _, err := s.Invite(ctx, a, "new@example.com", store.RoleAdmin, nil); code(err) != "person_required" {
			t.Errorf("%s invites: %v", a.Kind, err)
		}
	}
}

func TestPersonOfSomeInboxes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	mine, other := create(t, s, "mine"), create(t, s, "other")
	a, _ := inboxtest.Join(t, s, "marina@example.com", store.RoleApprover, mine.Address)
	var waiting []store.Message
	for _, i := range []store.Inbox{mine, other, other} {
		m, err := s.Send(ctx, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"})
		if err != nil {
			t.Fatal(err)
		}
		waiting = append(waiting, m)
	}
	set(t, s, other, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	held := receive(t, s, other.Address, letter{from: "ana@example.com"})
	if n, h, err := s.Pending(ctx, a); err != nil || n != 1 || h != 0 {
		t.Errorf("%d wait and %d are held, %v; want 1 and 0", n, h, err)
	}
	if n, h, err := s.Pending(ctx, person); err != nil || n != 3 || h != 1 {
		t.Errorf("an administrator sees %d waiting and %d held, %v; want 3 and 1", n, h, err)
	}
	if list, err := s.Inboxes(ctx, a, "", "", 10); err != nil || len(list) != 1 || list[0].ID != mine.ID {
		t.Errorf("sees %v, %v", list, err)
	}
	if list, err := s.List(ctx, a, "", store.Filter{Limit: 10}); err != nil || len(list) != 1 || list[0].ID != waiting[0].ID {
		t.Errorf("lists %d messages, %v", len(list), err)
	}
	for name, err := range map[string]error{
		"read":    errOf(s.Get(ctx, a, waiting[1].ID)),
		"approve": errOf(s.Approve(ctx, a, waiting[1].ID, "", "")),
		"reject":  errOf(s.Reject(ctx, a, waiting[1].ID, "")),
		"release": errOf(s.Release(ctx, a, held.ID, "")),
		"delete":  s.DeleteMessage(ctx, a, held.ID),
		"write":   errOf(s.Send(ctx, a, inbox.Draft{Inbox: other.ID, To: []string{"x@new.example"}, Text: "x"})),
	} {
		if code(err) != "not_found" {
			t.Errorf("%s in another inbox: %v", name, err)
		}
	}
	if m, err := s.Get(ctx, person, waiting[1].ID); err != nil || m.Status != store.WaitingApproval {
		t.Errorf("the message of the other inbox is %s, %v", m.Status, err)
	}
	if m, err := s.Approve(ctx, a, waiting[0].ID, "", ""); err != nil || m.DecidedBy != a.Name {
		t.Errorf("approved by %q, %v", m.DecidedBy, err)
	}
	if _, err := s.Approve(ctx, person, waiting[0].ID, "", ""); code(err) != "not_waiting" || err.Error() != "marina@example.com already approved this message" {
		t.Errorf("a second approval: %v", err)
	}
}

func errOf[T any](_ T, err error) error { return err }

func TestInvitation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, zone)
	now := time.Now().Truncate(time.Millisecond)
	s.Now = func() time.Time { return now }
	token := func(url string) string { _, token, _ := strings.Cut(url, "#"); return token }
	first, err := s.Invite(ctx, person, "Marina@Example.com", store.RoleReader, nil)
	if err != nil || first.Mailed || first.Problem != "" || first.Email != "marina@example.com" {
		t.Fatalf("invited %+v, %v", first, err)
	}
	again, err := s.Invite(ctx, person, "marina@example.com", store.RoleApprover, nil)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := s.Invitations(ctx, person); err != nil || len(list) != 1 || list[0].ID != again.ID || list[0].Role != store.RoleApprover {
		t.Errorf("invitations: %+v, %v", list, err)
	}
	if _, err := s.UseLink(ctx, token(first.URL), inboxtest.Password); code(err) != "link_ended" {
		t.Errorf("a replaced link: %v", err)
	}
	if _, err := s.UseLink(ctx, token(again.URL), "short"); code(err) != "invalid" {
		t.Errorf("a short password: %v", err)
	}
	if l, err := s.Link(ctx, token(again.URL)); err != nil || l.Email != "marina@example.com" || l.CreatedBy != person.Name || l.AccountID != "" {
		t.Errorf("the link is for %+v, %v", l, err)
	}
	session, err := s.UseLink(ctx, token(again.URL), inboxtest.Password)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.BySession(ctx, session)
	if err != nil || a.Role != store.RoleApprover || a.Name != "marina@example.com" {
		t.Errorf("joined as %+v, %v", a, err)
	}
	if _, err := s.UseLink(ctx, token(again.URL), inboxtest.Password); code(err) != "link_ended" {
		t.Errorf("a used link: %v", err)
	}
	if _, err := s.Login(ctx, "marina@example.com", inboxtest.Password); err != nil {
		t.Errorf("log in: %v", err)
	}
	for name, tc := range map[string]struct{ email, role, want string }{
		"somebody who is here":     {"marina@example.com", store.RoleReader, "person_exists"},
		"an inbox of the instance": {"agent@inbox.example", store.RoleReader, "invalid"},
		"no address":               {"marina", store.RoleReader, "invalid"},
		"no role":                  {"x@example.com", "owner", "invalid"},
	} {
		if _, err := s.Invite(ctx, person, tc.email, tc.role, nil); code(err) != tc.want {
			t.Errorf("invite %s: %v", name, err)
		}
	}
	i := create(t, s, "a")
	if _, err := s.Invite(ctx, person, "x@example.com", store.RoleAdmin, []string{i.ID}); code(err) != "invalid" {
		t.Errorf("an administrator of one inbox: %v", err)
	}
	late, err := s.Invite(ctx, person, "late@example.com", store.RoleReader, nil)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(inbox.InvitationLifetime)
	if _, err := s.UseLink(ctx, token(late.URL), inboxtest.Password); code(err) != "link_ended" {
		t.Errorf("an old link: %v", err)
	}
	if err := s.Uninvite(ctx, person, late.ID); err != nil {
		t.Error(err)
	}
	if list, err := s.Invitations(ctx, person); err != nil || len(list) != 0 {
		t.Errorf("invitations: %+v, %v", list, err)
	}
}

func TestInvitationByMail(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{Relay: r.Config()}, zone)
	v, err := s.Invite(ctx, person, "marina@example.com", store.RoleApprover, nil)
	if err != nil || !v.Mailed || v.Problem != "" {
		t.Fatalf("invited: %+v, %v", v, err)
	}
	sent := r.Sent()
	if len(sent) != 1 || !slices.Equal(sent[0].To, []string{"marina@example.com"}) {
		t.Fatalf("mailed %+v", sent)
	}
	if m, err := mail.Parse(strings.NewReader(sent[0].Raw)); err != nil || !strings.Contains(m.Text, v.URL) || m.Subject != "ana@example.com invited you to inbox.example" {
		t.Errorf("mailed %q, %q, %v", m.Subject, m.Text, err)
	}
	r.Refuse(&smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "No such user"})
	v, err = s.Invite(ctx, person, "nobody@example.com", store.RoleReader, nil)
	if err != nil || v.Mailed || !strings.Contains(v.Problem, "No such user") || v.URL == "" {
		t.Errorf("invited somebody who is not there: %+v, %v", v, err)
	}
}

func TestChangeAndRemovePeople(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, zone)
	i := create(t, s, "a")
	if _, err := s.ChangePerson(ctx, person, person.ID, new(store.RoleReader), nil); code(err) != "last_admin" {
		t.Errorf("the only administrator steps down: %v", err)
	}
	if err := s.RemovePerson(ctx, person, person.ID); code(err) != "last_admin" {
		t.Errorf("the only administrator leaves: %v", err)
	}
	marina, session := inboxtest.Join(t, s, "marina@example.com", store.RoleAdmin)
	link, err := s.Invite(ctx, marina, "friend@example.com", store.RoleAdmin, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangePerson(ctx, person, marina.ID, new(store.RoleApprover), &[]string{i.Address}); err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(link.URL, "#")
	if _, err := s.Link(ctx, token); code(err) != "link_ended" {
		t.Errorf("a link of somebody who is no administrator any more: %v", err)
	}
	if a, err := s.BySession(ctx, session); err != nil || a.Role != store.RoleApprover || !slices.Equal(a.Inboxes, []string{i.ID}) {
		t.Errorf("the same session is %+v, %v", a, err)
	}
	if err := s.DeleteInbox(ctx, person, i.ID); err != nil {
		t.Fatal(err)
	}
	p, err := s.ChangePerson(ctx, person, marina.ID, new(store.RoleReader), nil)
	if err != nil || !slices.Equal(p.Inboxes, []string{i.ID}) {
		t.Errorf("a person of a deleted inbox sees %v, %v; want no other inbox", p.Inboxes, err)
	}
	b := create(t, s, "b")
	if p, err = s.ChangePerson(ctx, person, marina.ID, nil, &[]string{i.ID, b.Address, b.ID}); err != nil || !slices.Equal(p.Inboxes, []string{b.ID, i.ID}) {
		t.Errorf("with one more inbox they see %v, %v", p.Inboxes, err)
	}
	if _, err := s.ChangePerson(ctx, person, marina.ID, nil, &[]string{"inb_gone"}); code(err) != "not_found" {
		t.Errorf("an inbox that never was: %v", err)
	}
	if p, err = s.ChangePerson(ctx, person, marina.ID, new(store.RoleAdmin), nil); err != nil || len(p.Inboxes) != 0 {
		t.Errorf("an administrator sees %v, %v", p.Inboxes, err)
	}
	if err := s.RemovePerson(ctx, marina, person.ID); err != nil {
		t.Errorf("one administrator removes the other: %v", err)
	}
	if _, err := s.Current(ctx, person); code(err) != "unauthorized" {
		t.Errorf("a request of somebody who was removed: %v", err)
	}
	if _, err := s.Login(ctx, person.Name, inboxtest.Password); code(err) != "wrong_credentials" {
		t.Errorf("somebody who was removed logs in: %v", err)
	}
}

func TestPasswordLink(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, zone)
	marina, session := inboxtest.Join(t, s, "marina@example.com", store.RoleReader)
	url, ends, err := s.PasswordLink(ctx, person, marina.ID)
	if err != nil || !strings.Contains(url, "/password#") || ends.Sub(s.Now()) > inbox.PasswordLinkLifetime {
		t.Fatalf("a link %q until %s, %v", url, ends, err)
	}
	if _, err := s.BySession(ctx, session); err != nil {
		t.Errorf("the session before the link is used: %v", err)
	}
	if list, err := s.Invitations(ctx, person); err != nil || len(list) != 0 {
		t.Errorf("invitations: %+v, %v", list, err)
	}
	_, token, _ := strings.Cut(url, "#")
	const chosen = "another horse battery"
	if _, err := s.UseLink(ctx, token, chosen); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BySession(ctx, session); code(err) != "unauthorized" {
		t.Errorf("the session after the link was used: %v", err)
	}
	if _, err := s.Login(ctx, marina.Name, inboxtest.Password); code(err) != "wrong_credentials" {
		t.Errorf("the old password: %v", err)
	}
	if _, err := s.Login(ctx, marina.Name, chosen); err != nil {
		t.Errorf("the new password: %v", err)
	}
	if _, _, err := s.PasswordLink(ctx, person, "acc_none"); code(err) != "not_found" {
		t.Errorf("a link for nobody: %v", err)
	}
}

// TestAccessEndsDuringARequest does as a request does that began before
// its actor lost something and reached the write after.
func TestAccessEndsDuringARequest(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i, other := create(t, s, "a"), create(t, s, "b")
	draft := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "x"}
	waiting, err := s.Send(ctx, agent("send"), draft)
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := inboxtest.Join(t, s, "admin@example.com", store.RoleAdmin)
	approver, _ := inboxtest.Join(t, s, "approver@example.com", store.RoleApprover)
	narrowed, _ := inboxtest.Join(t, s, "narrowed@example.com", store.RoleApprover)
	left, session := inboxtest.Join(t, s, "left@example.com", store.RoleApprover)
	revoked := key(t, s, "send")
	if _, err := s.ChangePerson(ctx, person, admin.ID, new(store.RoleReader), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangePerson(ctx, person, narrowed.ID, nil, &[]string{other.ID}); err != nil {
		t.Fatal(err)
	}
	for _, end := range []error{s.RemovePerson(ctx, person, approver.ID), s.Logout(ctx, session), s.DeleteKey(ctx, person, revoked.ID)} {
		if end != nil {
			t.Fatal(end)
		}
	}
	send := func(a inbox.Actor) error { return second(s.Send(ctx, a, draft)) }
	approve := func(a inbox.Actor) error { return second(s.Approve(ctx, a, waiting.ID, "", "")) }
	for _, tc := range []struct {
		name, want string
		got        error
	}{
		{"who is no administrator any more becomes one", "forbidden", second(s.ChangePerson(ctx, admin, admin.ID, new(store.RoleAdmin), nil))},
		{"who is no administrator any more invites", "forbidden", second(s.Invite(ctx, admin, "friend@example.com", store.RoleAdmin, nil))},
		{"who is no administrator any more makes a key", "forbidden", third(s.CreateKey(ctx, admin, "x", store.AccessManage, nil, store.Limits{}))},
		{"who was removed approves", "unauthorized", approve(approver)},
		{"who was removed writes", "unauthorized", send(approver)},
		{"who sees another inbox now approves", "forbidden", approve(narrowed)},
		{"who logged out writes", "unauthorized", send(left)},
		{"a key that was deleted writes", "unauthorized", send(revoked)},
	} {
		if code(tc.got) != tc.want {
			t.Errorf("%s: %v, want %s", tc.name, tc.got, tc.want)
		}
	}
	if list, err := s.Invitations(ctx, person); err != nil || len(list) != 0 {
		t.Errorf("invitations: %+v, %v", list, err)
	}
	if m, err := s.Get(ctx, person, waiting.ID); err != nil || m.Status != store.WaitingApproval {
		t.Errorf("the message is %s, %v", m.Status, err)
	}
	if err := send(person); err != nil {
		t.Errorf("who lost nothing writes: %v", err)
	}
}

// during runs a change while the one write of the database is taken, and
// then what the write does.
func during(t *testing.T, s *inbox.Service, change func() error, write func(store.Q) error) error {
	t.Helper()
	got := make(chan error, 1)
	err := s.DB.Write(t.Context(), func(q store.Q) error {
		go func() { got <- change() }()
		time.Sleep(200 * time.Millisecond)
		return write(q)
	})
	if err != nil {
		t.Fatal(err)
	}
	return <-got
}

func TestLoginWhileThePasswordChanges(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{}, zone)
	err := during(t, s, func() error { return second(s.Login(t.Context(), person.Name, inboxtest.Password)) },
		func(q store.Q) error {
			return store.SetPassword(t.Context(), q, person.ID, "$argon2id$v=19$m=19456,t=2,p=1$AAAA$none")
		})
	if code(err) != "wrong_credentials" {
		t.Errorf("the old password logs in: %v", err)
	}
}

func TestDeleteWhileSomebodyReleases(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{}, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted)})
	m := receive(t, s, i.Address, letter{from: "ana@example.com", body: "zebra"})
	approver, _ := inboxtest.Join(t, s, "approver@example.com", store.RoleApprover)
	err := during(t, s, func() error { return s.DeleteMessage(t.Context(), approver, m.ID) }, func(q store.Q) error {
		m.Status = store.Received
		return store.MoveLast(t.Context(), q, &m)
	})
	if code(err) != "role_required" {
		t.Errorf("an approver deletes a message that was just released: %v", err)
	}
	if list, err := s.List(t.Context(), person, "", store.Filter{Query: "zebra", Limit: 10}); err != nil || len(list) != 1 {
		t.Errorf("the message is gone: %d, %v", len(list), err)
	}
}

func TestInvitationsNeverReachAnAgent(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{Relay: r.Config()}, zone)
	for _, a := range []inbox.Actor{person, agent("manage"), key(t, s, "manage")} {
		if _, err := s.CreateInbox(ctx, a, "Notices", ""); code(err) != "invalid" {
			t.Errorf("%s gets the address that invitations come from: %v", a.Kind, err)
		}
	}
	err := s.DB.Write(ctx, func(q store.Q) error {
		return store.InsertInbox(ctx, q, store.Inbox{ID: "inb_old", Address: "notices@inbox.example", Domain: "inbox.example", ReceivePolicy: store.ReceiveAnyone, SendPolicy: store.SendApproval, Trusted: []string{}})
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Invite(ctx, person, "marina@example.com", store.RoleAdmin, nil)
	if err != nil || v.Mailed || !strings.Contains(v.Problem, "notices@inbox.example is an inbox here") || v.URL == "" {
		t.Errorf("invited %+v, %v", v, err)
	}
	if sent := r.Sent(); len(sent) != 0 {
		t.Errorf("mailed %+v", sent)
	}
}

func TestInviteAgainAfterAnInboxWasDeleted(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, zone)
	gone := create(t, s, "a")
	if _, err := s.Invite(ctx, person, "marina@example.com", store.RoleReader, []string{gone.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInbox(ctx, person, gone.ID); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Invite(ctx, person, "Marina@example.com", store.RoleReader, []string{gone.ID}); err != nil || !slices.Equal(v.Inboxes, []string{gone.ID}) {
		t.Errorf("invited again to %v, %v; want no other inbox", v.Inboxes, err)
	}
	if _, err := s.Invite(ctx, person, "other@example.com", store.RoleReader, []string{gone.ID}); code(err) != "not_found" {
		t.Errorf("somebody else invited to a deleted inbox: %v", err)
	}
}
