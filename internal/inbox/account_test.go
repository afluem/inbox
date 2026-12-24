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
	list, err := s.Activity(t.Context(), person, 0, 100)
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

func TestAccountIsOfAPerson(t *testing.T) {
	ctx := t.Context()
	s := inboxtest.New(t, config.Config{PublicURL: "https://inbox.example"}, zone)
	a := agent(store.AccessManage)
	for name, err := range map[string]error{
		"read":        errOf(s.Account(ctx, a)),
		"password":    s.ChangePassword(ctx, a, inboxtest.Password, newPassword),
		"log out":     errOf(s.LogoutElsewhere(ctx, a)),
		"start":       errOf(s.StartPasskey(ctx, a, inboxtest.Password)),
		"add passkey": errOf(s.AddPasskey(ctx, a, "x", passkey.Answer{})),
		"remove":      s.RemovePasskey(ctx, a, "pky_x"),
	} {
		if code(err) != "person_required" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
