package httpapi

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/store"
)

// Account is the account of the person who asks.
type Account struct {
	Email     string    `json:"email" doc:"The email address they log in with"`
	Role      string    `json:"role" enum:"reader,approver,admin" doc:"What they may do"`
	Passkeys  []Passkey `json:"passkeys" doc:"The passkeys they log in with. With one, the password alone does not log them in"`
	Elsewhere int       `json:"elsewhere" doc:"In how many other browsers they are logged in"`
	Notices   bool      `json:"notices" doc:"The instance writes to them when a message starts to wait for approval or is held in an inbox they see, at most once per inbox every 10 minutes"`

	FirstStepsHidden bool `json:"first_steps_hidden" required:"false" doc:"They hid the first steps of the console, which then stay hidden in every browser"`
}

// AccountChanges are what to change of the account of the person who asks.
type AccountChanges struct {
	Notices *bool `json:"notices,omitempty" doc:"Whether the instance writes to them when mail waits. A reader, who does not decide about mail, gets role_required"`

	FirstStepsHidden *bool `json:"first_steps_hidden,omitempty" doc:"Whether the console hides its first steps from them"`
}

// Passkey is a passkey of a person.
type Passkey struct {
	ID         string     `json:"id" doc:"The id of the passkey"`
	Name       string     `json:"name" doc:"What the person called it"`
	CreatedAt  time.Time  `json:"created_at" doc:"When it was added"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty" doc:"When it last logged them in"`
}

// PasswordChange replaces a password.
type PasswordChange struct {
	Current  string `json:"current" doc:"The password until now"`
	Password string `json:"password" doc:"The new one, at least 12 characters"`
}

// LoggedOut is how many sessions ended.
type LoggedOut struct {
	Sessions int64 `json:"sessions" doc:"In how many other browsers the person was logged out"`
}

// PersonProof shows that who asks is the person, and not somebody who
// found their browser logged in.
type PersonProof struct {
	Password string        `json:"password,omitempty" doc:"The password of the person who asks"`
	Passkey  *PasskeyLogin `json:"passkey,omitempty" doc:"Or the answer of a passkey of theirs to POST /v1/login/passkey/challenge"`
}

// PasskeyStart shows, before a new passkey, that who asks is the person.
type PasskeyStart struct {
	Password string `json:"password,omitempty" doc:"The password of the person who asks. Somebody who logged in with it less than 15 minutes ago, and got add_passkey, leaves it out"`
}

// PasskeyOptions are what a browser needs to make a passkey, for
// navigator.credentials.create.
type PasskeyOptions struct {
	Challenge  string   `json:"challenge" doc:"What the browser signs, in base64url. It ends after 5 minutes"`
	Host       string   `json:"host" doc:"The id of the relying party"`
	UserID     string   `json:"user_id" doc:"The id of the person, for the authenticator to keep, as text in UTF-8"`
	Algorithms []int    `json:"algorithms" doc:"The COSE algorithms, the preferred first"`
	Exclude    []string `json:"exclude" doc:"The credentials the person has already, in base64url"`
}

// NewPasskey is what the browser made. Every value but the name is in
// base64url.
type NewPasskey struct {
	Name              string `json:"name" doc:"What to call it, up to 100 characters"`
	Credential        string `json:"credential" maxLength:"1400" doc:"The rawId of the credential"`
	ClientData        string `json:"client_data" maxLength:"4000" doc:"The clientDataJSON of the response"`
	AuthenticatorData string `json:"authenticator_data" maxLength:"8000" doc:"What getAuthenticatorData() of the response answers"`
	PublicKey         string `json:"public_key" maxLength:"2000" doc:"What getPublicKey() of the response answers"`
}

// PasskeyChallenge is what a browser needs to log somebody in with a
// passkey, for navigator.credentials.get.
type PasskeyChallenge struct {
	Available bool   `json:"available" doc:"Somebody has a passkey here. While it is false there is no challenge"`
	Challenge string `json:"challenge,omitempty" doc:"What the browser signs, in base64url. It ends after 5 minutes"`
	Host      string `json:"host,omitempty" doc:"The id of the relying party"`
}

// PasskeyLogin is the answer of a passkey, in base64url.
type PasskeyLogin struct {
	Credential        string `json:"credential" maxLength:"1400" doc:"The rawId of the credential"`
	ClientData        string `json:"client_data" maxLength:"4000" doc:"The clientDataJSON of the response"`
	AuthenticatorData string `json:"authenticator_data" maxLength:"8000" doc:"The authenticatorData of the response"`
	Signature         string `json:"signature" maxLength:"1400" doc:"The signature of the response"`
	User              string `json:"user,omitempty" maxLength:"200" doc:"The userHandle of the response, if it has one"`
}

func passkeyView(p store.Passkey) Passkey {
	return Passkey{p.ID, p.Name, p.CreatedAt, used(p.LastUsedAt)}
}

// unpack reads the values of a passkey, which is refused as a whole when
// one is not base64url.
func unpack(values ...string) ([][]byte, error) {
	var all [][]byte
	for _, v := range values {
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(v, "="))
		if err != nil {
			return nil, &inbox.Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Detail: "the values of a passkey are in base64url"}
		}
		all = append(all, b)
	}
	return all, nil
}

// unpack answers the person that the browser keeps with a passkey, or "",
// and what the passkey answered.
func (l PasskeyLogin) unpack() (string, passkey.Answer, error) {
	b, err := unpack(l.Credential, l.ClientData, l.AuthenticatorData, l.Signature, l.User)
	if err != nil {
		return "", passkey.Answer{}, err
	}
	return string(b[4]), passkey.Answer{ID: b[0], Client: b[1], Authenticator: b[2], Signature: b[3]}, nil
}

func accountView(v inbox.Account) Account {
	return Account{v.Email, v.Role, views(v.Passkeys, passkeyView), v.Elsewhere, v.Notices && v.Role != store.RoleReader, v.FirstStepsHidden}
}

func (s *server) account(api huma.API) {
	add(s, api, route{"GET", "/v1/account", "getAccount", person, tagConsole, "Get your own account", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[Account], error) {
		v, err := s.Account(ctx, a)
		return answer(accountView(v), err)
	})
	add(s, api, route{"PATCH", "/v1/account", "updateAccount", person, tagConsole, "Change your own notices and what the console shows you", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *in[AccountChanges]) (*out[Account], error) {
		if r.Body.Notices != nil {
			if err := s.SetNotices(ctx, a, *r.Body.Notices); err != nil {
				return nil, err
			}
		}
		if r.Body.FirstStepsHidden != nil {
			if err := s.HideFirstSteps(ctx, a, *r.Body.FirstStepsHidden); err != nil {
				return nil, err
			}
		}
		v, err := s.Account(ctx, a)
		return answer(accountView(v), err)
	})
	add(s, api, route{"POST", "/v1/account/password", "changePassword", person, tagConsole, "Change your password and log out elsewhere", 204, 0, []int{429}}, func(ctx context.Context, a inbox.Actor, r *struct {
		Visitor
		Body PasswordChange
	}) (*nothing, error) {
		if err := s.hurry(r.Visitor); err != nil {
			return nil, err
		}
		return nil, s.ChangePassword(ctx, a, r.Body.Current, r.Body.Password)
	})
	add(s, api, route{"POST", "/v1/account/proof", "proveIdentity", person, tagConsole, "Show who you are before a change that lets somebody in or cannot be taken back", 204, 0, []int{429}}, func(ctx context.Context, a inbox.Actor, r *struct {
		Visitor
		Body PersonProof
	}) (*nothing, error) {
		if err := s.hurry(r.Visitor); err != nil {
			return nil, err
		}
		if r.Body.Passkey == nil {
			return nil, s.Prove(ctx, a, r.Body.Password)
		}
		_, answer, err := r.Body.Passkey.unpack()
		if err != nil {
			return nil, err
		}
		return nil, s.ProveWithPasskey(ctx, a, answer)
	})
	add(s, api, route{"POST", "/v1/account/logout-elsewhere", "logOutElsewhere", person, tagConsole, "Log out in every other browser", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[LoggedOut], error) {
		n, err := s.LogoutElsewhere(ctx, a)
		return answer(LoggedOut{n}, err)
	})
	add(s, api, route{"POST", "/v1/account/passkeys/challenge", "startPasskey", person, tagConsole, "Get what a browser needs to make a passkey", 200, 0, []int{409, 429}}, func(ctx context.Context, a inbox.Actor, r *struct {
		Visitor
		Body PasskeyStart
	}) (*out[PasskeyOptions], error) {
		if err := s.hurry(r.Visitor); err != nil {
			return nil, err
		}
		n, err := s.StartPasskey(ctx, a, r.Body.Password)
		if err != nil {
			return nil, err
		}
		has := views(n.Has, func(p store.Passkey) string { return base64.RawURLEncoding.EncodeToString(p.CredentialID) })
		return answer(PasskeyOptions{n.Challenge, s.Passkeys.Host, a.ID, passkey.Algorithms, has}, nil)
	})
	add(s, api, route{"POST", "/v1/account/passkeys", "addPasskey", person, tagConsole, "Add a passkey, which you need to log in from then on", 201, 0, nil}, func(ctx context.Context, a inbox.Actor, r *in[NewPasskey]) (*out[Passkey], error) {
		b, err := unpack(r.Body.Credential, r.Body.ClientData, r.Body.AuthenticatorData, r.Body.PublicKey)
		if err != nil {
			return nil, err
		}
		p, err := s.AddPasskey(ctx, a, r.Body.Name, passkey.Answer{ID: b[0], Client: b[1], Authenticator: b[2], Public: b[3]})
		return answer(passkeyView(p), err)
	})
	add(s, api, route{"DELETE", "/v1/account/passkeys/{id}", "removePasskey", person, tagConsole, "Remove a passkey of yours", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.RemovePasskey(ctx, a, r.ID)
	})
	add(s, api, route{"POST", "/v1/login/passkey/challenge", "startPasskeyLogin", anyone, tagConsole, "Get what a browser needs to log in with a passkey", 200, 0, []int{429}}, func(ctx context.Context, _ inbox.Actor, r *Visitor) (*out[PasskeyChallenge], error) {
		if !s.tokens.allow(s.client(r.request)) {
			return nil, errHurry(time.Second)
		}
		c, err := s.PasskeyChallenge(ctx)
		if err != nil || c == "" {
			return answer(PasskeyChallenge{}, err)
		}
		return answer(PasskeyChallenge{true, c, s.Passkeys.Host}, nil)
	})
	add(s, api, route{"POST", "/v1/login/passkey", "logInWithPasskey", anyone, tagConsole, "Log in with a passkey", 204, 0, []int{403, 429}}, func(ctx context.Context, _ inbox.Actor, r *struct {
		Visitor
		Body PasskeyLogin
	}) (*cookied, error) {
		if !s.tokens.allow(s.client(r.request)) {
			return nil, errHurry(time.Second)
		}
		who, given, err := r.Body.unpack()
		if err != nil {
			return nil, err
		}
		token, err := s.LoginWithPasskey(ctx, who, given)
		return s.cookie(token), err
	})
}
