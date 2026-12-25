package inbox

import (
	"cmp"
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

	passkeyLogin    = "log in"
	mostPasskeys    = 20
	passkeysSetting = "passkeys_required"
)

var (
	errProof        = refuse(http.StatusForbidden, "proof_required", "this needs your password, since you logged in more than 15 minutes ago; give it with POST /v1/account/proof, or log in again")
	errAddPasskey   = refuse(http.StatusForbidden, "add_passkey", "this instance asks everyone for a passkey, and you have none here; log in to the console to add one")
	errLastPasskey  = refuse(http.StatusConflict, "last_passkey", "this instance asks everyone for a passkey, and this is your only one here; add another first")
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

func passkeysRequired(ctx context.Context, q store.Q) (bool, error) {
	v, err := store.Setting(ctx, q, passkeysSetting)
	return v != "", err
}

// PasskeysRequired reports whether the instance asks everyone for a
// passkey.
func (s *Service) PasskeysRequired(ctx context.Context) (bool, error) {
	return passkeysRequired(ctx, s.DB.Read())
}

// bare reports whether the instance asks everyone for a passkey and a
// person has none where it is reached now. That holds also at an address
// where browsers have no passkeys, so a change of address does not turn
// the rule off.
func (s *Service) bare(ctx context.Context, q store.Q, account string) (bool, error) {
	required, err := passkeysRequired(ctx, q)
	if err != nil || !required {
		return false, err
	}
	n, err := store.CountPasskeys(ctx, q, account, s.site())
	return n == 0, err
}

func (s *Service) noPasskeys() error {
	return refuse(http.StatusConflict, "no_passkeys", "browsers have no passkeys at %s; they need https and a name instead of a number", s.Config.PublicURL)
}

// RequirePasskeys sets whether the instance asks everyone for a passkey.
// From then on a person without one, logged in or not, can do nothing but
// add it. The administrator who asks for it has one already, so somebody
// gets in.
func (s *Service) RequirePasskeys(ctx context.Context, a Actor, on bool) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	if on && s.Passkeys == nil {
		return s.noPasskeys()
	}
	return s.open(ctx, a, func(q store.Q) error {
		if was, err := passkeysRequired(ctx, q); err != nil || was == on {
			return err
		}
		value, action := "", "passkeys.optional"
		if on {
			n, err := store.CountPasskeys(ctx, q, a.ID, s.site())
			if err != nil {
				return err
			}
			if n == 0 {
				return refuse(http.StatusConflict, "add_passkey", "add a passkey to your own account first, so that you are not the first one it stops")
			}
			value, action = "everyone", "passkeys.required"
		}
		if err := store.SetSetting(ctx, q, passkeysSetting, value); err != nil {
			return err
		}
		return s.log(ctx, q, a, action, s.site(), "")
	})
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

// ProveWithPasskey does the same with a passkey of theirs, which answered a
// challenge of PasskeyChallenge.
func (s *Service) ProveWithPasskey(ctx context.Context, a Actor, answer passkey.Answer) error {
	if err := a.RequirePerson(); err != nil {
		return err
	}
	_, use, err := s.signed(ctx, a.ID, answer)
	if err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		if err := use(q); err != nil || a.session == nil {
			return err
		}
		return store.ProveSession(ctx, q, a.session, s.Now())
	})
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
// ends every session, removes every passkey, and takes their approval back
// from what still waits.
func (s *Service) recover(ctx context.Context, q store.Q, account, password string) error {
	if err := s.replace(ctx, q, account, password, []byte{}); err != nil {
		return err
	}
	if err := store.Withdraw(ctx, q, account); err != nil {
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
// who knows their password. A person who just gave it to log in, and can do
// nothing before they add a passkey, does not give it twice.
func (s *Service) StartPasskey(ctx context.Context, a Actor, password string) (NewPasskey, error) {
	var err error
	if a.bare && password == "" {
		err = s.proved(ctx, s.DB.Read(), a)
	} else {
		err = s.proves(ctx, a, "password", password)
	}
	if err != nil {
		return NewPasskey{}, err
	}
	if s.Passkeys == nil {
		return NewPasskey{}, s.noPasskeys()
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
// left, the password logs them in again, so the last one stays while the
// instance asks everyone for a passkey.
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
		if bare, err := s.bare(ctx, q, a.ID); err != nil || bare {
			return cmp.Or(err, errLastPasskey)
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

// signed answers the passkey that answered a challenge of PasskeyChallenge,
// and what stores that it was used, which works once for each answer.
func (s *Service) signed(ctx context.Context, account string, answer passkey.Answer) (store.Passkey, func(store.Q) error, error) {
	unknown := refusedPasskey("this passkey is not known here; use your password")
	if s.Passkeys == nil {
		return store.Passkey{}, nil, unknown
	}
	p, err := store.PasskeyByCredential(ctx, s.DB.Read(), s.Passkeys.Host, answer.ID)
	if errors.Is(err, store.ErrNotFound) || err == nil && account != "" && account != p.AccountID {
		return p, nil, unknown
	}
	if err != nil {
		return p, nil, err
	}
	now := s.Now()
	uses, err := s.Passkeys.Prove(passkeyLogin, now, passkey.Key{ID: p.CredentialID, Public: p.PublicKey, Uses: p.Uses}, answer)
	if err != nil {
		return p, nil, refusedPasskey(err.Error())
	}
	return p, func(q store.Q) error {
		if err := store.UsePasskey(ctx, q, p.ID, uses, now); errors.Is(err, store.ErrNotFound) {
			return unknown
		} else if err != nil {
			return err
		}
		return nil
	}, nil
}

// LoginWithPasskey answers a session token for the passkey that answered
// a challenge of PasskeyChallenge. Account is the id the browser keeps
// with the passkey, or "".
func (s *Service) LoginWithPasskey(ctx context.Context, account string, answer passkey.Answer) (token string, err error) {
	p, use, err := s.signed(ctx, account, answer)
	if err != nil {
		return "", err
	}
	err = s.DB.Write(ctx, func(q store.Q) error {
		if err := use(q); err != nil {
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
