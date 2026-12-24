package inbox

import (
	"context"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/store"
)

const (
	// ProofLasts is how long after a login, or after they gave their
	// password, a person changes who gets in without giving it again.
	ProofLasts = 15 * time.Minute

	passkeyLogin = "log in"
	mostPasskeys = 20
)

var (
	errProof        = refuse(http.StatusForbidden, "proof_required", "this needs your password, since you logged in more than 15 minutes ago; give it with POST /v1/account/proof, or log in again")
	errManyPasskeys = invalid("an account has at most %d passkeys; remove one first", mostPasskeys)
)

// Account is what a person sees of their own account.
type Account struct {
	store.Account

	Passkeys []store.Passkey

	// Elsewhere is in how many other places the person is logged in.
	Elsewhere int
}

// NewPasskey is what a browser needs to make a passkey. Has are the ones
// the person has already.
type NewPasskey struct {
	Challenge string
	Person    Actor
	Has       []store.Passkey
}

// site answers the host whose passkeys count, "" when browsers have none
// at the address of the instance.
func (s *Service) site() string {
	if s.Passkeys == nil {
		return ""
	}
	return s.Passkeys.Host
}

// Account answers the account of the person who asks.
func (s *Service) Account(ctx context.Context, a Actor) (v Account, err error) {
	if err := a.RequirePerson(); err != nil {
		return v, err
	}
	if v.Account, err = foundPerson(store.GetAccount(ctx, s.DB.Read(), a.ID)); err != nil {
		return v, err
	}
	if v.Passkeys, err = store.ListPasskeys(ctx, s.DB.Read(), a.ID, s.site()); err != nil {
		return v, err
	}
	v.Elsewhere, err = store.CountSessions(ctx, s.DB.Read(), a.ID, a.here(), s.Now())
	return v, err
}

// proves answers an error that names a field unless a password is the one
// of the person who asks. A session that somebody else got hold of cannot
// change how the person logs in.
func (s *Service) proves(ctx context.Context, a Actor, field, password string) error {
	if err := a.RequirePerson(); err != nil {
		return err
	}
	p, err := foundPerson(store.GetAccount(ctx, s.DB.Read(), a.ID))
	if err != nil {
		return err
	}
	ok := false
	if len(password) <= longestPassword {
		if ok, err = s.matches(ctx, password, p.PasswordHash); err != nil {
			return err
		}
	}
	if !ok {
		return invalid("%s: this is not your password", field)
	}
	if a.session == nil {
		return nil
	}
	return s.write(ctx, a, func(q store.Q) error { return store.ProveSession(ctx, q, a.session, s.Now()) })
}

// Prove takes the password of a person who logged in a while ago, before a
// change that needs it.
func (s *Service) Prove(ctx context.Context, a Actor, password string) error {
	return s.proves(ctx, a, "password", password)
}

// ChangePassword replaces the password of a person who knows it, and logs
// them out everywhere but in the session they ask from.
func (s *Service) ChangePassword(ctx context.Context, a Actor, current, next string) error {
	if err := s.proves(ctx, a, "current", current); err != nil {
		return err
	}
	hash, err := s.hash(ctx, next)
	if err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		if err := s.replace(ctx, q, a.ID, hash, a.here()); err != nil {
			return err
		}
		return s.log(ctx, q, a, "account.password_changed", a.Name, "")
	})
}

// replace sets a password, which ends the links to choose one, the links
// the person made and every session but the one with a hash. Somebody who
// knew the earlier password may have made them.
func (s *Service) replace(ctx context.Context, q store.Q, account, password string, but []byte) error {
	p, err := foundPerson(store.GetAccount(ctx, q, account))
	if err != nil {
		return err
	}
	if err := store.SetPassword(ctx, q, account, password); err != nil {
		return err
	}
	if err := store.DeleteLinksBy(ctx, q, p.Email); err != nil {
		return err
	}
	if err := store.DeletePasswordLinks(ctx, q, account); err != nil {
		return err
	}
	_, err = store.DeleteSessions(ctx, q, account, but)
	return err
}

// recover sets a password for somebody who lost what they log in with: it
// ends every session and removes every passkey.
func (s *Service) recover(ctx context.Context, q store.Q, account, password string) error {
	if err := s.replace(ctx, q, account, password, []byte{}); err != nil {
		return err
	}
	return store.DeletePasskeys(ctx, q, account)
}

// LogoutElsewhere ends every session of a person but the one they ask
// from, and answers how many.
func (s *Service) LogoutElsewhere(ctx context.Context, a Actor) (n int64, err error) {
	if err := a.RequirePerson(); err != nil {
		return 0, err
	}
	err = s.write(ctx, a, func(q store.Q) error {
		if n, err = store.DeleteSessions(ctx, q, a.ID, a.here()); err != nil || n == 0 {
			return err
		}
		return s.log(ctx, q, a, "account.logged_out_elsewhere", a.Name, "")
	})
	return n, err
}

// StartPasskey answers what a browser needs to make a passkey for a person
// who knows their password.
func (s *Service) StartPasskey(ctx context.Context, a Actor, password string) (NewPasskey, error) {
	if err := s.proves(ctx, a, "password", password); err != nil {
		return NewPasskey{}, err
	}
	if s.Passkeys == nil {
		return NewPasskey{}, refuse(http.StatusConflict, "no_passkeys", "browsers have no passkeys at %s; they need https and a name instead of a number", s.Config.PublicURL)
	}
	has, err := store.ListPasskeys(ctx, s.DB.Read(), a.ID, s.site())
	if err != nil {
		return NewPasskey{}, err
	}
	if len(has) >= mostPasskeys {
		return NewPasskey{}, errManyPasskeys
	}
	return NewPasskey{s.Passkeys.Challenge(newPasskey(a), s.Now()), a, has}, nil
}

func newPasskey(a Actor) string { return "new passkey of " + a.ID }

func refusedPasskey(detail string) error {
	return refuse(http.StatusForbidden, "passkey_refused", "%s", detail)
}

// AddPasskey keeps the passkey a browser made with the challenge of
// StartPasskey. From then on the password alone does not log the person
// in, and the first one ends the sessions that it opened elsewhere.
func (s *Service) AddPasskey(ctx context.Context, a Actor, name string, answer passkey.Answer) (store.Passkey, error) {
	var p store.Passkey
	if err := a.RequirePerson(); err != nil {
		return p, err
	}
	name = mail.Line(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > 100 {
		return p, invalid("name: use 1 to 100 characters")
	}
	if s.Passkeys == nil {
		return p, refusedPasskey(passkey.ErrEnded.Error())
	}
	k, err := s.Passkeys.Add(newPasskey(a), s.Now(), answer)
	if err != nil {
		return p, refusedPasskey(err.Error())
	}
	p = store.Passkey{ID: id.New("pky"), AccountID: a.ID, Site: s.Passkeys.Host, CredentialID: k.ID, PublicKey: k.Public, Uses: k.Uses, Name: name, CreatedAt: s.Now()}
	err = s.write(ctx, a, func(q store.Q) error {
		if _, err := store.PasskeyByCredential(ctx, q, p.Site, p.CredentialID); !errors.Is(err, store.ErrNotFound) {
			if err != nil {
				return err
			}
			return refusedPasskey("this passkey is here already")
		}
		n, err := store.CountPasskeys(ctx, q, a.ID, p.Site)
		switch {
		case err != nil:
			return err
		case n >= mostPasskeys:
			return errManyPasskeys
		case n == 0:
			if _, err := store.DeleteSessions(ctx, q, a.ID, a.here()); err != nil {
				return err
			}
		}
		if err := store.InsertPasskey(ctx, q, p); err != nil {
			return err
		}
		return s.log(ctx, q, a, "passkey.added", name, "")
	})
	return p, err
}

// RemovePasskey removes a passkey of the person who asks. Without any
// left, the password logs them in again.
func (s *Service) RemovePasskey(ctx context.Context, a Actor, ref string) error {
	if err := a.RequirePerson(); err != nil {
		return err
	}
	return s.open(ctx, a, func(q store.Q) error {
		name, err := store.DeletePasskey(ctx, q, a.ID, ref)
		if err != nil {
			_, err := found(0, err, "passkey")
			return err
		}
		return s.log(ctx, q, a, "passkey.removed", name, "")
	})
}

// PasskeyChallenge answers what a browser signs to log somebody in, or ""
// while nobody has a passkey here.
func (s *Service) PasskeyChallenge(ctx context.Context) (string, error) {
	if s.Passkeys == nil {
		return "", nil
	}
	used, err := store.AnyPasskey(ctx, s.DB.Read(), s.Passkeys.Host)
	if err != nil || !used {
		return "", err
	}
	return s.Passkeys.Challenge(passkeyLogin, s.Now()), nil
}

// needsPasskey answers an error for an account that has a passkey, whose
// password alone does not log in.
func (s *Service) needsPasskey(ctx context.Context, q store.Q, account string) error {
	n, err := store.CountPasskeys(ctx, q, account, s.site())
	if err != nil || n == 0 {
		return err
	}
	return refuse(http.StatusForbidden, "passkey_required", "this account logs in with its passkey, at %s; if it is lost, an administrator can make a password link", s.Config.PublicURL)
}

// LoginWithPasskey answers a session token for the passkey that answered
// a challenge of PasskeyChallenge. Account is the id the browser keeps
// with the passkey, or "".
func (s *Service) LoginWithPasskey(ctx context.Context, account string, answer passkey.Answer) (token string, err error) {
	unknown := refusedPasskey("this passkey is not known here; log in with your password")
	if s.Passkeys == nil {
		return "", unknown
	}
	p, err := store.PasskeyByCredential(ctx, s.DB.Read(), s.Passkeys.Host, answer.ID)
	if errors.Is(err, store.ErrNotFound) || err == nil && account != "" && account != p.AccountID {
		return "", unknown
	}
	if err != nil {
		return "", err
	}
	now := s.Now()
	uses, err := s.Passkeys.Prove(passkeyLogin, now, passkey.Key{ID: p.CredentialID, Public: p.PublicKey, Uses: p.Uses}, answer)
	if err != nil {
		return "", refusedPasskey(err.Error())
	}
	err = s.DB.Write(ctx, func(q store.Q) error {
		if err := store.UsePasskey(ctx, q, p.ID, uses, now); errors.Is(err, store.ErrNotFound) {
			return unknown
		} else if err != nil {
			return err
		}
		who, err := store.GetAccount(ctx, q, p.AccountID)
		if err != nil {
			return err
		}
		if token, err = s.session(ctx, q, who); err != nil {
			return err
		}
		return s.log(ctx, q, person(who), "account.logged_in", who.Email, "with the passkey "+p.Name)
	})
	return token, err
}
