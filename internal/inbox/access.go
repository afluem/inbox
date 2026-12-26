package inbox

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	netmail "net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	// SessionLifetime is how long a person stays logged in.
	SessionLifetime = 14 * 24 * time.Hour

	keyPrefix     = "ibx_"
	argonTime     = 2
	argonMemory   = 19 << 10
	argonThreads  = 1
	touchInterval = time.Minute

	longestPassword = 1000
)

// Start prepares the instance: its own domain exists, messages a stopped
// process was sending go out again, and while there is no account it
// answers the code that creates the first one.
func (s *Service) Start(ctx context.Context) (setupCode string, err error) {
	if err := s.Blobs.Sweep(); err != nil {
		return "", err
	}
	err = s.DB.Write(ctx, func(q store.Q) error {
		if err := store.AddDomain(ctx, q, s.Config.Hostname, s.Now()); err != nil {
			return err
		}
		if _, err := store.RequeueSending(ctx, q); err != nil {
			return err
		}
		n, err := store.CountAccounts(ctx, q)
		if err != nil || n > 0 {
			return err
		}
		if setupCode = s.Config.SetupCode; setupCode == "" {
			setupCode = id.Secret("")[:20]
		}
		s.setup = setupCode
		return nil
	})
	if err != nil {
		return "", err
	}
	required, err := s.PasskeysRequired(ctx)
	if err != nil {
		return "", err
	}
	if required && s.Passkeys == nil {
		s.Log.WarnContext(ctx, "this instance asks everyone for a passkey, and browsers have none at its address, so nobody gets in; set INBOX_PUBLIC_URL to an https address with a name, or to one on localhost", "url", s.Config.PublicURL)
	}
	return setupCode, s.startSending(ctx)
}

// NeedsSetup reports whether nobody has an account yet.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := store.CountAccounts(ctx, s.DB.Read())
	return n == 0, err
}

// Setup creates the first account with the code from the log, and logs it
// in.
func (s *Service) Setup(ctx context.Context, code, email, password string) (token string, err error) {
	if s.setup == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(code)), []byte(s.setup)) != 1 {
		return "", refuse(http.StatusForbidden, "wrong_code", "this is not the setup code in the log of the instance")
	}
	p, err := netmail.ParseAddress(email)
	if err != nil {
		return "", invalid("email: %q is not an email address", email)
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return "", err
	}
	account := store.Account{ID: id.New("acc"), Email: strings.ToLower(p.Address), PasswordHash: hash, Role: store.RoleAdmin, Inboxes: []string{}, CreatedAt: s.Now()}
	err = s.DB.Write(ctx, func(q store.Q) error {
		n, err := store.CountAccounts(ctx, q)
		if err != nil {
			return err
		}
		if n > 0 {
			return refuse(http.StatusConflict, "already_set_up", "this instance has an account; log in")
		}
		if err := store.InsertAccount(ctx, q, account); err != nil {
			return err
		}
		if token, err = s.session(ctx, q, account); err != nil {
			return err
		}
		return s.log(ctx, q, person(account), "account.created", account.Email, "")
	})
	return token, err
}

func person(a store.Account) Actor {
	return Actor{Kind: Person, ID: a.ID, Name: a.Email, Role: a.Role, Inboxes: only(a.Inboxes)}
}

func (s *Service) session(ctx context.Context, q store.Q, a store.Account) (string, error) {
	token := id.Secret("")
	return token, store.InsertSession(ctx, q, id.Hash(token), a.ID, s.Now(), s.Now().Add(SessionLifetime))
}

func (s *Service) derive(ctx context.Context, password string, salt []byte) ([]byte, error) {
	done, err := take(ctx, s.hashing)
	if err != nil {
		return nil, err
	}
	defer done()
	return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, 32), nil
}

func (s *Service) hash(ctx context.Context, password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < 12 || n > 200 {
		return "", invalid("password: use 12 to 200 characters")
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key, err := s.derive(ctx, password, salt)
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads, b64(salt), b64(key)), err
}

func (s *Service) matches(ctx context.Context, password, hash string) (bool, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return false, errors.New("inbox: unreadable password hash")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	key, err := s.derive(ctx, password, salt)
	return subtle.ConstantTimeCompare([]byte(base64.RawStdEncoding.EncodeToString(key)), []byte(parts[5])) == 1, err
}

// Login answers a session token for an email address and its password,
// unless the account has a passkey.
func (s *Service) Login(ctx context.Context, email, password string) (token string, err error) {
	wrong := refuse(http.StatusUnauthorized, "wrong_credentials", "the email address or the password is wrong")
	if len(password) > longestPassword {
		return "", wrong
	}
	a, err := store.AccountByEmail(ctx, s.DB.Read(), strings.ToLower(strings.TrimSpace(email)))
	unknown := errors.Is(err, store.ErrNotFound)
	if err != nil && !unknown {
		return "", err
	}
	if unknown {
		a.PasswordHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$none"
	}
	ok, err := s.matches(ctx, password, a.PasswordHash)
	if err != nil {
		return "", err
	}
	if !ok || unknown {
		return "", wrong
	}
	err = s.DB.Write(ctx, func(q store.Q) error {
		now, err := store.GetAccount(ctx, q, a.ID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && now.PasswordHash != a.PasswordHash) {
			return wrong
		}
		if err != nil {
			return err
		}
		if err := s.needsPasskey(ctx, q, now.ID); err != nil {
			return err
		}
		if token, err = s.session(ctx, q, now); err != nil {
			return err
		}
		return s.log(ctx, q, person(now), "account.logged_in", now.Email, "")
	})
	return token, err
}

// ResetPassword sets a new password, removes the passkeys of the account
// and logs it out everywhere.
func (s *Service) ResetPassword(ctx context.Context, email, password string) error {
	hash, err := s.hash(ctx, password)
	if err != nil {
		return err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	return s.DB.Write(ctx, func(q store.Q) error {
		a, err := foundPerson(store.AccountByEmail(ctx, q, email))
		if err != nil {
			return err
		}
		if err := s.recover(ctx, q, a.ID, hash); err != nil {
			return err
		}
		return s.log(ctx, q, Actor{Kind: System, Name: "command line"}, "account.password_reset", email, "")
	})
}

// Logout ends a session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.DB.Write(ctx, func(q store.Q) error { return store.DeleteSession(ctx, q, id.Hash(token)) })
}

// BySession answers the person of a session token.
func (s *Service) BySession(ctx context.Context, token string) (Actor, error) {
	hash := id.Hash(token)
	a, err := store.SessionAccount(ctx, s.DB.Read(), hash, s.Now())
	if errors.Is(err, store.ErrNotFound) {
		return Actor{}, errUnauthorized
	}
	if err != nil {
		return Actor{}, err
	}
	if now := s.Now(); now.Sub(a.LastSeenAt) > touchInterval {
		if err := s.DB.Write(ctx, func(q store.Q) error { return store.TouchAccount(ctx, q, a.ID, now) }); err != nil {
			return Actor{}, err
		}
	}
	p := person(a)
	p.session = hash
	p.bare, err = s.bare(ctx, s.DB.Read(), a.ID)
	return p, err
}

func only(inboxes []string) []string {
	if len(inboxes) == 0 {
		return nil
	}
	return inboxes
}

// ByKey answers the actor of an API key.
func (s *Service) ByKey(ctx context.Context, key string) (Actor, error) {
	if want := s.Config.IngestKey; want != "" && subtle.ConstantTimeCompare([]byte(key), []byte(want)) == 1 {
		return Actor{Kind: APIKey, Name: "INBOX_INGEST_KEY", Access: store.AccessIngest}, nil
	}
	if want := s.Config.MetricsKey; want != "" && subtle.ConstantTimeCompare([]byte(key), []byte(want)) == 1 {
		return Actor{Kind: APIKey, Name: "INBOX_METRICS_KEY", Access: store.AccessMetrics}, nil
	}
	k, err := store.KeyByHash(ctx, s.DB.Read(), id.Hash(key))
	if errors.Is(err, store.ErrNotFound) {
		return Actor{}, errUnauthorized
	}
	if err != nil {
		return Actor{}, err
	}
	if now := s.Now(); now.Sub(k.LastUsedAt) > touchInterval {
		if err := s.DB.Write(ctx, func(q store.Q) error { return store.TouchKey(ctx, q, k.ID, now) }); err != nil {
			return Actor{}, err
		}
	}
	return keyActor(k), nil
}

func keyActor(k store.Key) Actor {
	return Actor{Kind: APIKey, ID: k.ID, Name: k.Name, Access: k.Access, Inboxes: only(k.Inboxes), reads: k.Limits.Reads}
}

func grantActor(g store.Grant) Actor {
	return Actor{Kind: Agent, ID: g.ID, Name: g.ClientName, Access: g.Access, Inboxes: only(g.Inboxes), reads: g.Limits.Reads}
}

// Current answers an actor as it is now, for a request that took a while:
// its key may be revoked since, the person removed or their session ended.
func (s *Service) Current(ctx context.Context, a Actor) (Actor, error) {
	return s.current(ctx, s.DB.Read(), a)
}

func (s *Service) current(ctx context.Context, q store.Q, a Actor) (Actor, error) {
	if a.ID == "" {
		return a, nil
	}
	var err error
	switch a.Kind {
	case Person:
		var p store.Account
		if session := a.session; session != nil {
			p, err = store.SessionAccount(ctx, q, session, s.Now())
			a = person(p)
			a.session = session
			if err == nil {
				a.bare, err = s.bare(ctx, q, p.ID)
			}
		} else {
			p, err = store.GetAccount(ctx, q, a.ID)
			a = person(p)
		}
	case APIKey:
		var k store.Key
		k, err = store.GetKey(ctx, q, a.ID)
		a = keyActor(k)
	case Agent:
		var g store.Grant
		g, err = store.GetGrant(ctx, q, a.ID)
		a = grantActor(g)
	}
	if errors.Is(err, store.ErrNotFound) {
		return Actor{}, errUnauthorized
	}
	return a, err
}

// Keys answers the API keys, without their secrets.
func (s *Service) Keys(ctx context.Context, a Actor) ([]store.Key, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListKeys(ctx, s.DB.Read())
}

// CreateKey adds an API key and answers its secret, which is not stored.
// The limits hold for the messages the key writes.
func (s *Service) CreateKey(ctx context.Context, a Actor, name, access string, inboxes []string, limits store.Limits) (store.Key, string, error) {
	k := store.Key{ID: id.New("key"), Name: mail.Line(name), Access: access, CreatedAt: s.Now()}
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return k, "", err
	}
	if n := utf8.RuneCountInString(k.Name); n == 0 || n > 100 {
		return k, "", invalid("name: use 1 to 100 characters")
	}
	if !slices.Contains([]string{store.AccessRead, store.AccessSend, store.AccessManage, store.AccessIngest, store.AccessReturns}, access) {
		return k, "", invalid("access is read, send, manage, ingest or returns")
	}
	var err error
	if k.Inboxes, err = s.inboxIDs(ctx, a, inboxes); err != nil {
		return k, "", err
	}
	if k.Limits, err = checkLimits(limits); err != nil {
		return k, "", err
	}
	secret := id.Secret(keyPrefix)
	k.Hint = secret[len(secret)-4:]
	err = s.open(ctx, a, func(q store.Q) error {
		if err := store.InsertKey(ctx, q, k, id.Hash(secret)); err != nil {
			return err
		}
		return s.log(ctx, q, a, "key.created", k.Name, access+" access")
	})
	return k, secret, err
}

// DeleteKey revokes an API key.
func (s *Service) DeleteKey(ctx context.Context, a Actor, ref string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		name, err := store.DeleteKey(ctx, q, ref)
		if err != nil {
			_, err := found(0, err, "API key")
			return err
		}
		return s.log(ctx, q, a, "key.revoked", name, "")
	})
}
