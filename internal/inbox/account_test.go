package inbox_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/passkey/passkeytest"
	"github.com/afluem/inbox/internal/store"
)

const newPassword = "another horse battery"

func actions(t *testing.T, s *inbox.Service) []string {
	t.Helper()
	list, err := s.Activity(t.Context(), person, "", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, a := range list {
		all = append(all, a.Action+" "+a.Subject)
	}
	return all
}

func login(t *testing.T, s *inbox.Service, email, password string) string {
	t.Helper()
	session, err := s.Login(t.Context(), email, password)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

// addPasskey gives a person a passkey on a new device.
func addPasskey(t *testing.T, s *inbox.Service, a inbox.Actor, name string) (*passkeytest.Device, store.Passkey) {
	t.Helper()
	n, err := s.StartPasskey(t.Context(), a, inboxtest.Password)
	if err != nil {
		t.Fatal(err)
	}
	d := passkeytest.New(t, s.Passkeys.Host, s.Passkeys.Origin, -7)
	p, err := s.AddPasskey(t.Context(), a, name, d.Add(n.Challenge))
	if err != nil {
		t.Fatal(err)
	}
	return d, p
}

func challenge(t *testing.T, s *inbox.Service) string {
	t.Helper()
	c, err := s.PasskeyChallenge(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestChangePassword(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, zone)
	marina, here := inboxtest.Join(t, s, "marina@example.com", store.RoleReader)
	elsewhere := login(t, s, marina.Name, inboxtest.Password)
	if v, err := s.Account(ctx, marina); err != nil || v.Elsewhere != 1 || v.Email != marina.Name || v.Role != store.RoleReader || v.Passkeys == nil {
		t.Errorf("the account is %+v, %v", v, err)
	}
	url, _, err := s.PasswordLink(ctx, person, marina.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", newPassword, strings.Repeat("x", 5000)} {
		if err := s.ChangePassword(ctx, marina, wrong, newPassword); code(err) != "invalid" || !strings.HasPrefix(err.Error(), "current: ") {
			t.Errorf("without the password: %v", err)
		}
	}
	if err := s.ChangePassword(ctx, marina, inboxtest.Password, "short"); code(err) != "invalid" || !strings.HasPrefix(err.Error(), "password: ") {
		t.Errorf("a short password: %v", err)
	}
	if err := s.ChangePassword(ctx, marina, inboxtest.Password, newPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BySession(ctx, here); err != nil {
		t.Errorf("the session that changed it: %v", err)
	}
	if _, err := s.BySession(ctx, elsewhere); code(err) != "unauthorized" {
		t.Errorf("another session: %v", err)
	}
	if _, err := s.Login(ctx, marina.Name, inboxtest.Password); code(err) != "wrong_credentials" {
		t.Errorf("the old password: %v", err)
	}
	_, token, _ := strings.Cut(url, "#")
	if _, err := s.Link(ctx, token); code(err) != "link_ended" {
		t.Errorf("a password link from before: %v", err)
	}
	login(t, s, marina.Name, newPassword)
	login(t, s, person.Name, inboxtest.Password)
	if n, err := s.LogoutElsewhere(ctx, marina); err != nil || n != 1 {
		t.Errorf("logged out in %d, %v; want 1", n, err)
	}
	if n, err := s.LogoutElsewhere(ctx, marina); err != nil || n != 0 {
		t.Errorf("logged out again in %d, %v", n, err)
	}
	if _, err := s.BySession(ctx, here); err != nil {
		t.Errorf("the session that logged the others out: %v", err)
	}
	want := []string{"account.logged_out_elsewhere marina@example.com", "account.password_changed marina@example.com"}
	if got := actions(t, s); !slices.Contains(got, want[0]) || !slices.Contains(got, want[1]) {
		t.Errorf("activity has %v", got)
	}
}

func TestPasskeys(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	marina, here := inboxtest.Join(t, s, "marina@example.com", store.RoleApprover)
	if c := challenge(t, s); c != "" {
		t.Error("a challenge while nobody has a passkey")
	}
	if _, err := s.StartPasskey(ctx, marina, newPassword); code(err) != "invalid" || !strings.HasPrefix(err.Error(), "password: ") {
		t.Errorf("a passkey without the password: %v", err)
	}
	phone, p := addPasskey(t, s, marina, " Phone\n")
	if p.Name != "Phone" {
		t.Errorf("called %q", p.Name)
	}
	if _, err := s.BySession(ctx, here); err != nil {
		t.Errorf("the session that added it: %v", err)
	}
	if _, err := s.Login(ctx, marina.Name, inboxtest.Password); code(err) != "passkey_required" {
		t.Errorf("the password alone: %v", err)
	}
	if _, err := s.Login(ctx, marina.Name, newPassword); code(err) != "wrong_credentials" {
		t.Errorf("a wrong password tells there is a passkey: %v", err)
	}
	login(t, s, person.Name, inboxtest.Password)
	session, err := s.LoginWithPasskey(ctx, marina.ID, phone.Prove(challenge(t, s)))
	if err != nil {
		t.Fatal(err)
	}
	if a, err := s.BySession(ctx, session); err != nil || a.ID != marina.ID || a.Role != store.RoleApprover {
		t.Errorf("logged in as %+v, %v", a, err)
	}
	if v, err := s.Account(ctx, marina); err != nil || len(v.Passkeys) != 1 || v.Passkeys[0].LastUsedAt.IsZero() {
		t.Errorf("the account is %+v, %v", v, err)
	}
	if list, err := s.People(ctx, person); err != nil || list[0].Passkeys != 0 || list[1].Passkeys != 1 {
		t.Errorf("the people are %+v, %v", list, err)
	}
	if err := s.RemovePasskey(ctx, person, p.ID); code(err) != "not_found" {
		t.Errorf("a passkey of somebody else: %v", err)
	}
	if err := s.RemovePasskey(ctx, marina, p.ID); err != nil {
		t.Fatal(err)
	}
	login(t, s, marina.Name, inboxtest.Password)
}

func TestPasskeyRefused(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	marina, _ := inboxtest.Join(t, s, "marina@example.com", store.RoleReader)
	phone, p := addPasskey(t, s, marina, "Phone")
	stranger := passkeytest.New(t, s.Passkeys.Host, s.Passkeys.Origin, -7)
	n, err := s.StartPasskey(ctx, marina, inboxtest.Password)
	if err != nil || len(n.Has) != 1 {
		t.Fatalf("has %v, %v", n.Has, err)
	}
	proof := phone.Prove(challenge(t, s))
	if _, err := s.LoginWithPasskey(ctx, "", proof); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"a proof used twice":            errOf(s.LoginWithPasskey(ctx, marina.ID, proof)),
		"a passkey nobody has":          errOf(s.LoginWithPasskey(ctx, "", stranger.Prove(challenge(t, s)))),
		"the id of somebody else":       errOf(s.LoginWithPasskey(ctx, person.ID, phone.Prove(challenge(t, s)))),
		"a challenge to add":            errOf(s.LoginWithPasskey(ctx, "", phone.Prove(n.Challenge))),
		"no challenge":                  errOf(s.LoginWithPasskey(ctx, "", phone.Prove(""))),
		"the challenge of somebody":     errOf(s.AddPasskey(ctx, person, "Mine", stranger.Add(n.Challenge))),
		"a challenge to log in":         errOf(s.AddPasskey(ctx, marina, "Other", stranger.Add(challenge(t, s)))),
		"the same passkey a second one": errOf(s.AddPasskey(ctx, marina, "Again", phone.Add(n.Challenge))),
	} {
		if code(err) != "passkey_refused" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.AddPasskey(ctx, marina, " ", stranger.Add(n.Challenge)); code(err) != "invalid" {
		t.Errorf("a passkey without a name: %v", err)
	}
	now := s.Now()
	c := challenge(t, s)
	s.Now = func() time.Time { return now.Add(passkey.Lifetime + time.Minute) }
	if _, err := s.LoginWithPasskey(ctx, "", phone.Prove(c)); code(err) != "passkey_refused" {
		t.Errorf("an old challenge: %v", err)
	}
	c = challenge(t, s)
	if err := s.RemovePasskey(ctx, marina, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoginWithPasskey(ctx, "", phone.Prove(c)); code(err) != "passkey_refused" {
		t.Errorf("a passkey that was removed: %v", err)
	}
}

func TestLostPasskey(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	marina, _ := inboxtest.Join(t, s, "marina@example.com", store.RoleReader)
	for name, recover := range map[string]func() error{
		"a password link": func() error {
			url, _, err := s.PasswordLink(ctx, person, marina.ID)
			if err != nil {
				return err
			}
			_, token, _ := strings.Cut(url, "#")
			_, err = s.UseLink(ctx, token, inboxtest.Password)
			return err
		},
		"the command line": func() error { return s.ResetPassword(ctx, marina.Name, inboxtest.Password) },
	} {
		here := login(t, s, marina.Name, inboxtest.Password)
		a, err := s.BySession(ctx, here)
		if err != nil {
			t.Fatal(err)
		}
		phone, _ := addPasskey(t, s, a, "Phone")
		c := challenge(t, s)
		if err := recover(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.LoginWithPasskey(ctx, "", phone.Prove(c)); code(err) != "passkey_refused" {
			t.Errorf("the lost passkey after %s: %v", name, err)
		}
		if _, err := s.BySession(ctx, here); code(err) != "unauthorized" {
			t.Errorf("a session after %s: %v", name, err)
		}
		login(t, s, marina.Name, inboxtest.Password)
	}
}

func TestPasskeysOfAnotherAddress(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	addPasskey(t, s, person, "Phone")
	s.Passkeys = passkey.New("https://mail.example")
	login(t, s, person.Name, inboxtest.Password)
	if c := challenge(t, s); c != "" {
		t.Error("a challenge where nobody has a passkey")
	}
	s.Passkeys = nil
	login(t, s, person.Name, inboxtest.Password)
	if _, err := s.StartPasskey(ctx, person, inboxtest.Password); code(err) != "no_passkeys" {
		t.Errorf("a passkey where browsers have none: %v", err)
	}
	if v, err := s.Account(ctx, person); err != nil || len(v.Passkeys) != 0 {
		t.Errorf("the account is %+v, %v", v, err)
	}
}

func TestAccessNeedsProof(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := inboxtest.NewRelay(t)
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	now := time.Now().Truncate(time.Millisecond)
	s.Now = func() time.Time { return now }
	i, pays := create(t, s, "a"), create(t, s, "pays")
	ana, _ := inboxtest.Join(t, s, "ana.admin@example.com", store.RoleAdmin)
	set(t, s, pays, inbox.Rules{Approvals: new(2)})
	reader, _ := inboxtest.Join(t, s, "reader@example.com", store.RoleReader, i.ID)
	approver, _ := inboxtest.Join(t, s, "approver@example.com", store.RoleApprover)
	_, p := addPasskey(t, s, ana, "Phone")
	client, err := s.RegisterClient(ctx, "Claude", []string{"https://example.com/callback"})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.CreateWebhook(ctx, ana, inbox.NewWebhook{URL: "https://example.com/hook", Inboxes: []string{i.ID}})
	if err != nil {
		t.Fatal(err)
	}
	hook := func(c inbox.WebhookChanges) error { return errOf(s.UpdateWebhook(ctx, ana, w.ID, c)) }
	access := func(role string, inboxes []string) error {
		return errOf(s.ChangePerson(ctx, ana, reader.ID, &role, &inboxes))
	}
	needs := []struct {
		name string
		do   func() error
	}{
		{"invite", func() error { return errOf(s.Invite(ctx, ana, "new@example.com", store.RoleReader, nil)) }},
		{"a password link", func() error { _, _, err := s.PasswordLink(ctx, ana, reader.ID); return err }},
		{"another role", func() error { return access(store.RoleApprover, []string{i.ID}) }},
		{"every inbox", func() error { return access(store.RoleApprover, []string{}) }},
		{"a key", func() error {
			_, _, err := s.CreateKey(ctx, ana, "x", store.AccessRead, nil, store.Limits{})
			return err
		}},
		{"an agent", func() error {
			return errOf(s.Allow(ctx, ana, client, "https://example.com/callback", "x", store.AccessRead, nil, store.Limits{}))
		}},
		{"a webhook", func() error {
			return errOf(s.CreateWebhook(ctx, ana, inbox.NewWebhook{URL: "https://example.com/other"}))
		}},
		{"another address of a webhook", func() error { return hook(inbox.WebhookChanges{URL: new("https://example.com/moved")}) }},
		{"more inboxes of a webhook", func() error { return hook(inbox.WebhookChanges{Inboxes: &[]string{}}) }},
		{"the originals", func() error { return hook(inbox.WebhookChanges{Originals: new(true)}) }},
		{"one approval instead of two", func() error { return errOf(s.UpdateInbox(ctx, ana, pays.ID, inbox.Rules{Approvals: new(1)})) }},
		{"no approval instead of two", func() error {
			return errOf(s.UpdateInbox(ctx, ana, pays.ID, inbox.Rules{SendPolicy: new(store.SendAnyone)}))
		}},
		{"sending", func() error { return errOf(s.SetSending(ctx, ana, chosen(r, new(inboxtest.Login)))) }},
		{"no passkey", func() error { return s.RemovePasskey(ctx, ana, p.ID) }},
	}
	now = now.Add(inbox.ProofLasts + time.Second)
	for _, tc := range needs {
		if err := tc.do(); code(err) != "proof_required" {
			t.Errorf("%s a while after the login: %v", tc.name, err)
		}
	}
	for name, err := range map[string]error{
		"less access":            errOf(s.ChangePerson(ctx, ana, approver.ID, new(store.RoleReader), &[]string{i.ID})),
		"events of a webhook":    hook(inbox.WebhookChanges{Events: &[]string{"message.received"}}),
		"turn a webhook off":     hook(inbox.WebhookChanges{Enabled: new(false)}),
		"a rule":                 errOf(s.UpdateInbox(ctx, ana, i.ID, inbox.Rules{DailyLimit: new(50)})),
		"the name of an inbox":   errOf(s.UpdateInbox(ctx, ana, pays.ID, inbox.Rules{Name: new("Payments")})),
		"an inbox":               errOf(s.CreateInbox(ctx, ana, "b", "")),
		"a webhook of an agent":  errOf(s.CreateWebhook(ctx, agent(store.AccessManage), inbox.NewWebhook{URL: "https://example.com/agent"})),
		"somebody without proof": errOf(s.People(ctx, ana)),
	} {
		if err != nil {
			t.Errorf("%s needs no proof: %v", name, err)
		}
	}
	if err := s.Prove(ctx, ana, newPassword); code(err) != "invalid" || !strings.HasPrefix(err.Error(), "password: ") {
		t.Errorf("another password proves it: %v", err)
	}
	if err := needs[0].do(); code(err) != "proof_required" {
		t.Errorf("after a wrong password: %v", err)
	}
	if err := s.Prove(ctx, ana, inboxtest.Password); err != nil {
		t.Fatal(err)
	}
	now = now.Add(inbox.ProofLasts)
	for _, tc := range needs {
		if err := tc.do(); err != nil {
			t.Errorf("%s with proof: %v", tc.name, err)
		}
	}
	if _, _, err := s.PasswordLink(ctx, ana, ana.ID); code(err) != "own_account" {
		t.Errorf("a password link for oneself: %v", err)
	}
}

func TestNewPasswordEndsWhatTheOldOneMade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{}, zone)
	ana, _ := inboxtest.Join(t, s, "ana.admin@example.com", store.RoleAdmin)
	reader, _ := inboxtest.Join(t, s, "reader@example.com", store.RoleReader)
	invited, err := s.Invite(ctx, ana, "thief@example.net", store.RoleAdmin, nil)
	if err != nil {
		t.Fatal(err)
	}
	link, _, err := s.PasswordLink(ctx, ana, reader.ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Invite(ctx, person, "bia@example.net", store.RoleReader, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangePassword(ctx, ana, inboxtest.Password, newPassword); err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]string{invited.URL: "link_ended", link: "link_ended", other.URL: ""} {
		_, token, _ := strings.Cut(url, "#")
		if _, err := s.Link(ctx, token); code(err) != want {
			t.Errorf("a link after the new password: %v, want %q", err, want)
		}
	}
}

func TestFirstPasskeyEndsPasswordSessions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	marina, here := inboxtest.Join(t, s, "marina@example.com", store.RoleReader)
	elsewhere := login(t, s, marina.Name, inboxtest.Password)
	phone, _ := addPasskey(t, s, marina, "Phone")
	if _, err := s.BySession(ctx, here); err != nil {
		t.Errorf("the session that added it: %v", err)
	}
	if _, err := s.BySession(ctx, elsewhere); code(err) != "unauthorized" {
		t.Errorf("a session of the password alone: %v", err)
	}
	session, err := s.LoginWithPasskey(ctx, "", phone.Prove(challenge(t, s)))
	if err != nil {
		t.Fatal(err)
	}
	addPasskey(t, s, marina, "Laptop")
	if _, err := s.BySession(ctx, session); err != nil {
		t.Errorf("a session of the first passkey after the second one: %v", err)
	}
}

func TestMostPasskeys(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	var asked []string
	for range 21 {
		n, err := s.StartPasskey(ctx, person, inboxtest.Password)
		if err != nil {
			t.Fatal(err)
		}
		asked = append(asked, n.Challenge)
	}
	for n, c := range asked {
		_, err := s.AddPasskey(ctx, person, "x", passkeytest.New(t, s.Passkeys.Host, s.Passkeys.Origin, -7).Add(c))
		if (n < 20) != (err == nil) || (n == 20 && code(err) != "invalid") {
			t.Errorf("passkey %d: %v", n+1, err)
		}
	}
	if _, err := s.StartPasskey(ctx, person, inboxtest.Password); code(err) != "invalid" {
		t.Errorf("a passkey more: %v", err)
	}
}

func TestAccountIsOfAPerson(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	a := agent(store.AccessManage)
	for name, err := range map[string]error{
		"read":        errOf(s.Account(ctx, a)),
		"password":    s.ChangePassword(ctx, a, inboxtest.Password, newPassword),
		"log out":     errOf(s.LogoutElsewhere(ctx, a)),
		"prove":       s.Prove(ctx, a, inboxtest.Password),
		"start":       errOf(s.StartPasskey(ctx, a, inboxtest.Password)),
		"add passkey": errOf(s.AddPasskey(ctx, a, "x", passkey.Answer{})),
		"remove":      s.RemovePasskey(ctx, a, "pky_x"),
	} {
		if code(err) != "person_required" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPasskeysRequired(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	now := time.Now().Truncate(time.Millisecond)
	s.Now = func() time.Time { return now }
	ana, anas := inboxtest.Join(t, s, "ana.admin@example.com", store.RoleAdmin)
	marina, marinas := inboxtest.Join(t, s, "marina@example.com", store.RoleApprover)
	who := func(session string) inbox.Actor {
		t.Helper()
		a, err := s.BySession(ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if err := s.RequirePasskeys(ctx, marina, true); code(err) != "role_required" {
		t.Errorf("an approver asks everyone for a passkey: %v", err)
	}
	if err := s.RequirePasskeys(ctx, ana, true); code(err) != "add_passkey" {
		t.Errorf("an administrator without a passkey asks everyone for one: %v", err)
	}
	_, p := addPasskey(t, s, ana, "Phone")
	now = now.Add(inbox.ProofLasts + time.Second)
	if err := s.RequirePasskeys(ctx, ana, true); code(err) != "proof_required" {
		t.Errorf("a while after the login: %v", err)
	}
	if err := s.Prove(ctx, ana, inboxtest.Password); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.RequirePasskeys(ctx, ana, true); err != nil {
			t.Fatal(err)
		}
	}
	if on, err := s.PasskeysRequired(ctx); err != nil || !on {
		t.Errorf("the instance asks for passkeys: %t %v", on, err)
	}
	if _, err := s.Inboxes(ctx, who(anas), "", "", 10); err != nil {
		t.Errorf("somebody with a passkey: %v", err)
	}
	if err := s.RemovePasskey(ctx, ana, p.ID); code(err) != "last_passkey" {
		t.Errorf("without the last passkey: %v", err)
	}
	if v, err := s.Account(ctx, ana); err != nil || len(v.Passkeys) != 1 {
		t.Errorf("the last passkey is gone: %+v %v", v.Passkeys, err)
	}
	if err := s.SetNotices(ctx, marina, true); code(err) != "forbidden" {
		t.Errorf("a request from before the rule: %v", err)
	}
	bare := who(marinas)
	for name, err := range map[string]error{
		"read":    errOf(s.Inboxes(ctx, bare, "", "", 10)),
		"count":   func() error { _, _, err := s.Pending(ctx, bare); return err }(),
		"approve": errOf(s.Approve(ctx, bare, "msg_x", "", "")),
		"notices": s.SetNotices(ctx, bare, true),
	} {
		if code(err) != "add_passkey" {
			t.Errorf("%s without a passkey: %v", name, err)
		}
	}
	if _, err := s.StartPasskey(ctx, bare, ""); code(err) != "proof_required" {
		t.Errorf("a passkey without the password, a while after the login: %v", err)
	}
	if _, err := s.StartPasskey(ctx, bare, newPassword); code(err) != "invalid" {
		t.Errorf("a passkey with another password: %v", err)
	}
	again := login(t, s, marina.Name, inboxtest.Password)
	fresh := who(again)
	n, err := s.StartPasskey(ctx, fresh, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPasskey(ctx, fresh, "Laptop", passkeytest.New(t, s.Passkeys.Host, s.Passkeys.Origin, -7).Add(n.Challenge)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNotices(ctx, who(again), true); err != nil {
		t.Errorf("after the passkey: %v", err)
	}
	if _, err := s.StartPasskey(ctx, who(again), ""); code(err) != "invalid" {
		t.Errorf("a second passkey without the password: %v", err)
	}
	if _, err := s.BySession(ctx, marinas); code(err) != "unauthorized" {
		t.Errorf("the session that had no passkey: %v", err)
	}
	other, others := inboxtest.Join(t, s, "bia@example.com", store.RoleReader)
	if _, err := s.Inboxes(ctx, other, "", "", 10); code(err) != "add_passkey" {
		t.Errorf("somebody who just joined: %v", err)
	}
	here := s.Passkeys
	for name, there := range map[string]*passkey.Site{"another name": passkey.New("https://mail.example"), "a number": nil} {
		s.Passkeys = there
		if _, err := s.Inboxes(ctx, who(anas), "", "", 10); code(err) != "add_passkey" {
			t.Errorf("at %s: %v", name, err)
		}
	}
	s.Passkeys = here
	if err := s.RequirePasskeys(ctx, ana, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Inboxes(ctx, who(others), "", "", 10); err != nil {
		t.Errorf("without the rule: %v", err)
	}
	if err := s.RemovePasskey(ctx, ana, p.ID); err != nil {
		t.Errorf("the last passkey without the rule: %v", err)
	}
	s.Passkeys = nil
	if err := s.RequirePasskeys(ctx, person, true); code(err) != "no_passkeys" {
		t.Errorf("where browsers have none: %v", err)
	}
	log := actions(t, s)
	if n := slices.Index(log, "passkeys.required inbox.example"); n < 0 || slices.Contains(log[n+1:], "passkeys.required inbox.example") || !slices.Contains(log, "passkeys.optional inbox.example") {
		t.Errorf("the log says %q", log)
	}
}
