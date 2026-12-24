package inbox

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/store"
)

const (
	// AccessLifetime is how long an access token works.
	AccessLifetime = time.Hour

	refreshLifetime  = 60 * 24 * time.Hour
	codeLifetime     = time.Minute
	maxUnusedClients = 1000
)

// Errors of connecting an agent.
var (
	ErrUnknownClient = errors.New("no client is registered with this client_id")
	ErrRedirect      = errors.New("the client did not register this redirect_uri")
	ErrInvalidGrant  = errors.New("the code or token is unknown, used or expired")
)

// Tokens are what a connected agent holds.
type Tokens struct{ Access, Refresh string }

// RegisterClient adds an OAuth client. It may do nothing until a person
// connects it. One that nobody connects is removed after a day, or
// earlier when a thousand newer ones wait, so nobody fills the table and
// nobody keeps others out.
func (s *Service) RegisterClient(ctx context.Context, name string, redirects []string) (store.Client, error) {
	c := store.Client{ID: id.New("cli"), Name: name, RedirectURIs: redirects}
	return c, s.DB.Write(ctx, func(q store.Q) error {
		if err := store.InsertClient(ctx, q, c, s.Now()); err != nil {
			return err
		}
		return store.DropUnusedClients(ctx, q, maxUnusedClients)
	})
}

// Client answers a client that registered the redirect URI. The port of a
// loopback one may differ (RFC 8252 section 7.3).
func (s *Service) Client(ctx context.Context, clientID, redirect string) (store.Client, error) {
	c, err := store.GetClient(ctx, s.DB.Read(), clientID)
	if errors.Is(err, store.ErrNotFound) {
		return c, ErrUnknownClient
	}
	if err != nil {
		return c, err
	}
	if !slices.ContainsFunc(c.RedirectURIs, func(r string) bool { return r == redirect || sameLoopback(r, redirect) }) {
		return c, ErrRedirect
	}
	return c, nil
}

func sameLoopback(registered, asked string) bool {
	r, rerr := url.Parse(registered)
	a, aerr := url.Parse(asked)
	if rerr != nil || aerr != nil || r.Scheme != "http" || !config.Loopback(r.Hostname()) || a.User != nil || a.Fragment != "" {
		return false
	}
	return a.Scheme == r.Scheme && a.Hostname() == r.Hostname() && a.Path == r.Path && a.RawQuery == r.RawQuery
}

// Allow stores what a person allowed a client, with the limits of what
// it writes, and answers its authorization code.
func (s *Service) Allow(ctx context.Context, a Actor, c store.Client, redirect, challenge, access string, inboxes []string, limits store.Limits) (string, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return "", err
	}
	if !slices.Contains([]string{store.AccessRead, store.AccessSend, store.AccessManage}, access) {
		return "", invalid("access is read, send or manage")
	}
	ids, err := s.inboxIDs(ctx, a, inboxes)
	if err != nil {
		return "", err
	}
	if limits, err = checkLimits(limits); err != nil {
		return "", err
	}
	code := id.Secret("")
	now := s.Now()
	return code, s.write(ctx, a, func(q store.Q) error {
		if err := store.InsertGrant(ctx, q, store.Grant{
			ID: id.New("agt"), ClientID: c.ID, Access: access, Inboxes: ids, Limits: limits, RedirectURI: redirect, Challenge: challenge, CodeExpiresAt: now.Add(codeLifetime), CreatedAt: now,
		}, id.Hash(code)); err != nil {
			return err
		}
		return s.log(ctx, q, a, "agent.connected", c.Name, access+" access")
	})
}

// Exchange trades an authorization code for tokens. A code used twice
// disconnects the agent, since someone else has it (RFC 6749 section
// 4.1.2).
func (s *Service) Exchange(ctx context.Context, code, clientID, redirect, verifier string) (Tokens, error) {
	var t Tokens
	refused := false
	err := s.DB.Write(ctx, func(q store.Q) error {
		g, err := store.GrantByCode(ctx, q, id.Hash(code))
		if errors.Is(err, store.ErrNotFound) {
			refused = true
			return nil
		}
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(verifier))
		proof := base64.RawURLEncoding.EncodeToString(sum[:])
		used := !g.AccessExpiresAt.IsZero()
		if used || g.ClientID != clientID || g.RedirectURI != redirect || subtle.ConstantTimeCompare([]byte(proof), []byte(g.Challenge)) != 1 || s.Now().After(g.CodeExpiresAt) {
			refused = true
			return s.disconnect(ctx, q, g, "its authorization code was used again or by another client")
		}
		t, err = s.issue(ctx, q, g)
		return err
	})
	if err == nil && refused {
		err = ErrInvalidGrant
	}
	return t, err
}

// Refresh trades a refresh token for new tokens. One that was already
// traded disconnects the agent (RFC 9700 section 4.14).
func (s *Service) Refresh(ctx context.Context, refresh, clientID string) (Tokens, error) {
	var t Tokens
	refused := false
	err := s.DB.Write(ctx, func(q store.Q) error {
		g, err := store.GrantByRefresh(ctx, q, id.Hash(refresh))
		if errors.Is(err, store.ErrNotFound) {
			refused = true
			g, err = store.GrantBySpentRefresh(ctx, q, id.Hash(refresh))
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			return s.disconnect(ctx, q, g, "its refresh token was used twice")
		}
		if err != nil {
			return err
		}
		if g.ClientID != clientID || s.Now().After(g.RefreshExpiresAt) {
			refused = true
			return nil
		}
		t, err = s.issue(ctx, q, g)
		return err
	})
	if err == nil && refused {
		err = ErrInvalidGrant
	}
	return t, err
}

func (s *Service) issue(ctx context.Context, q store.Q, g store.Grant) (Tokens, error) {
	t := Tokens{Access: id.Secret("ibx_at_"), Refresh: id.Secret("ibx_rt_")}
	now := s.Now()
	return t, store.SaveTokens(ctx, q, g.ID, id.Hash(t.Access), id.Hash(t.Refresh), now.Add(AccessLifetime), now.Add(refreshLifetime), now)
}

func (s *Service) disconnect(ctx context.Context, q store.Q, g store.Grant, why string) error {
	if _, err := store.DeleteGrant(ctx, q, g.ID); err != nil {
		return err
	}
	return s.log(ctx, q, Actor{Kind: System, Name: "instance"}, "agent.disconnected", g.ClientName, why)
}

// ByAccessToken answers the agent of an access token and when the token
// ends.
func (s *Service) ByAccessToken(ctx context.Context, token string) (Actor, time.Time, error) {
	g, err := store.GrantByAccess(ctx, s.DB.Read(), id.Hash(token))
	now := s.Now()
	if errors.Is(err, store.ErrNotFound) || (err == nil && now.After(g.AccessExpiresAt)) {
		return Actor{}, time.Time{}, errUnauthorized
	}
	if err != nil {
		return Actor{}, time.Time{}, err
	}
	if now.Sub(g.LastUsedAt) > touchInterval {
		if err := s.DB.Write(ctx, func(q store.Q) error { return store.TouchGrant(ctx, q, g.ID, now) }); err != nil {
			return Actor{}, time.Time{}, err
		}
	}
	return grantActor(g), g.AccessExpiresAt, nil
}

// Revoke disconnects the agent that holds a token (RFC 7009). An unknown
// token is no error.
func (s *Service) Revoke(ctx context.Context, token, clientID string) error {
	return s.DB.Write(ctx, func(q store.Q) error {
		for _, by := range []func(context.Context, store.Q, []byte) (store.Grant, error){store.GrantByAccess, store.GrantByRefresh} {
			g, err := by(ctx, q, id.Hash(token))
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if g.ClientID != clientID {
				return ErrInvalidGrant
			}
			return s.disconnect(ctx, q, g, "it logged out")
		}
		return nil
	})
}

// Agents answers the connected agents.
func (s *Service) Agents(ctx context.Context, a Actor) ([]store.Grant, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListGrants(ctx, s.DB.Read())
}

// Disconnect ends the access of an agent.
func (s *Service) Disconnect(ctx context.Context, a Actor, ref string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		name, err := store.DeleteGrant(ctx, q, ref)
		if err != nil {
			_, err := found(0, err, "agent")
			return err
		}
		return s.log(ctx, q, a, "agent.disconnected", name, "")
	})
}
