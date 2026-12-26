// Package inbox is what the instance does: it receives mail into inboxes,
// decides what an agent may send, and tells who is waiting.
package inbox

import (
	"context"
	"crypto"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/afluem/inbox/internal/blob"
	"github.com/afluem/inbox/internal/blocklist"
	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/internal/transport"
)

// Service holds the instance.
type Service struct {
	DB     *store.DB
	Blobs  blob.Dir
	Config config.Config
	Mail   mailauth.Checker
	Log    *slog.Logger
	Key    []byte
	Now    func() time.Time

	// Outbox and Hooks each get a value when there is something to send.
	Outbox chan struct{}
	Hooks  chan struct{}

	// Notices gets a value when a notice to a person is due, and Masks
	// when what an inbox masks changed.
	Notices chan struct{}
	Masks   chan struct{}

	// Passkeys is where people log in with passkeys, nil when browsers
	// have none at the address of the instance.
	Passkeys *passkey.Site

	// Direct delivers mail without a relay, for an instance set to do so.
	Direct transport.Direct

	// Lists are the block lists asked about servers that send mail, nil for
	// none, and Ask posts a signed question to the screening program and
	// answers what it said.
	Lists *blocklist.Lists
	Ask   func(ctx context.Context, url, secret, id string, body []byte) ([]byte, error)

	// Addresses answers the addresses of this machine, which the record of
	// the server names when DNS has none yet; nil is none.
	Addresses func() []net.IP

	// Counts are what the metrics count.
	Counts Counts

	setup string

	signing sync.Mutex
	signs   crypto.Signer

	mu       sync.Mutex
	sending  Sending
	changed  map[string]chan struct{}
	asked    *Asked
	silence  silence
	hashing  chan struct{}
	parsing  chan struct{}
	scanning chan struct{}
	asking   chan struct{}
	ending   chan struct{}
	end      sync.Once
}

// New answers a service over an open database.
func New(db *store.DB, blobs blob.Dir, cfg config.Config, mail mailauth.Checker, key []byte, log *slog.Logger) *Service {
	return &Service{
		DB: db, Blobs: blobs, Config: cfg, Mail: mail, Key: key, Log: log, Now: func() time.Time { return time.Now().UTC().Truncate(time.Millisecond) },
		Outbox: make(chan struct{}, 1), Hooks: make(chan struct{}, 1), Notices: make(chan struct{}, 1), Masks: make(chan struct{}, 1), changed: map[string]chan struct{}{}, hashing: make(chan struct{}, 2), parsing: make(chan struct{}, 4),
		scanning: make(chan struct{}, scans), asking: make(chan struct{}, asks),
		ending: make(chan struct{}), Passkeys: passkey.New(cfg.PublicURL), Counts: newCounts(),
	}
}

// Error is a refusal a caller can act on, after a time when After is set.
type Error struct {
	Status int
	Code   string
	Detail string
	After  time.Duration
}

func (e *Error) Error() string { return e.Detail }

func refuse(status int, code, format string, args ...any) error {
	return &Error{Status: status, Code: code, Detail: fmt.Sprintf(format, args...)}
}

func invalid(format string, args ...any) error {
	return refuse(http.StatusUnprocessableEntity, "invalid", format, args...)
}

func missing(what string) error {
	return refuse(http.StatusNotFound, "not_found", "%s not found", what)
}

func found[T any](v T, err error, what string) (T, error) {
	if errors.Is(err, store.ErrNotFound) {
		return v, missing(what)
	}
	return v, err
}

// lists are where a caller finds what it may name: the tool of an agent,
// and the route of anybody else.
var lists = map[string][2]string{
	"inbox":   {"list_inboxes has the addresses", "GET /v1/inboxes lists them"},
	"message": {"list_messages has the ids", "GET /v1/messages lists them"},
	"thread":  {"list_messages has the thread_id of each message", "GET /v1/threads lists them"},
}

// unknown answers that the actor sees no such inbox, message or thread,
// with what it asked for and where the ones it may ask for are.
func (a Actor) unknown(what, ref string) error {
	if len(ref) > 100 {
		ref = ref[:100]
	}
	where := lists[what][1]
	if a.Kind == Agent {
		where = lists[what][0]
	}
	return refuse(http.StatusNotFound, "not_found", "%s %q not found; %s", what, strings.ToValidUTF8(ref, ""), where)
}

func (a Actor) message(ctx context.Context, q store.Q, ref string) (store.Message, error) {
	m, err := store.GetMessage(ctx, q, ref)
	if errors.Is(err, store.ErrNotFound) || err == nil && !a.sees(m.InboxID) {
		return store.Message{}, a.unknown("message", ref)
	}
	return m, err
}

func foundInbox(i store.Inbox, err error) (store.Inbox, error) { return found(i, err, "inbox") }

func foundDomain(d store.Domain, err error) (store.Domain, error) { return found(d, err, "domain") }

func foundPerson(p store.Account, err error) (store.Account, error) { return found(p, err, "person") }

// Kinds of actor.
const (
	Person = "person"
	APIKey = "api_key"
	Agent  = "agent"
	System = "system"
)

// Actor is who asks for something: a person in the console, who has a
// Role, or an API key or a connected agent, which has an Access. Inboxes
// are the only ones it sees; nil is every one. A bare person has to add a
// passkey before anything else.
type Actor struct {
	Kind    string
	ID      string
	Name    string
	Role    string
	Access  string
	Inboxes []string

	session []byte
	bare    bool
	reads   string
}

var (
	levels = []string{store.AccessRead, store.AccessSend, store.AccessManage}

	// Roles are the roles of a person, each with what the ones before it
	// may do. A role has the access of the same place in levels.
	Roles = []string{store.RoleReader, store.RoleApprover, store.RoleAdmin}

	roleNames = map[string]string{store.RoleReader: "a reader", store.RoleApprover: "an approver", store.RoleAdmin: "an administrator"}
)

func (a Actor) sees(inboxID string) bool {
	return a.Inboxes == nil || slices.Contains(a.Inboxes, inboxID)
}

// here answers the hash of the session a person asks from, which no
// session has for one who asks from none.
func (a Actor) here() []byte { return append([]byte{}, a.session...) }

// covers reports whether an actor may do all that another one may.
func (a Actor) covers(b Actor) bool {
	if (a.bare && !b.bare) || slices.Index(Roles, a.Role) < slices.Index(Roles, b.Role) || slices.Index(levels, a.Access) < slices.Index(levels, b.Access) {
		return false
	}
	return a.Inboxes == nil || (b.Inboxes != nil && !slices.ContainsFunc(b.Inboxes, func(id string) bool { return !a.sees(id) }))
}

// RoleWith answers the first role with an access.
func RoleWith(access string) string {
	if n := slices.Index(levels, access); n >= 0 {
		return Roles[n]
	}
	return store.RoleAdmin
}

// RoleName answers who has a role, as a person reads it; "" is anybody
// with an account.
func RoleName(role string) string {
	if role == "" {
		return "a person"
	}
	return roleNames[role]
}

// Require answers an error unless the actor has the access. Readers have
// read access, approvers send, and administrators all of them.
func (a Actor) Require(access string) error {
	if a.Kind == Person {
		return a.RequireRole(RoleWith(access))
	}
	needs := slices.Index(levels, access)
	if needs < 0 || slices.Index(levels, a.Access) < needs {
		page := "API keys"
		if a.Kind == Agent {
			page = "Agents"
		}
		return refuse(http.StatusForbidden, "forbidden", "this needs %s access and %s has %s access; a person changes that on the %s page of the console", access, a.Name, a.Access, page)
	}
	return nil
}

// RequirePerson answers an error unless a person asks from the console.
func (a Actor) RequirePerson() error {
	if a.Kind != Person {
		return refuse(http.StatusForbidden, "person_required", "only a person signed in to the console can do this")
	}
	return nil
}

// RequireRole answers an error unless a person asks who has the role, or
// one that may do more. A person who has yet to add the passkey the
// instance asks for has none until then.
func (a Actor) RequireRole(role string) error {
	if err := a.RequirePerson(); err != nil {
		return err
	}
	if a.bare {
		return errAddPasskey
	}
	if slices.Index(Roles, a.Role) < slices.Index(Roles, role) {
		return refuse(http.StatusForbidden, "role_required", "this needs %s, and you are %s; an administrator can change that", roleNames[role], roleNames[a.Role])
	}
	return nil
}

func (a Actor) everything() error {
	if err := a.Require(store.AccessManage); err != nil {
		return err
	}
	if a.Inboxes != nil {
		return refuse(http.StatusForbidden, "forbidden", "this needs access to every inbox")
	}
	return nil
}

// write is how an actor changes what the instance has. A request may take
// long to arrive, so the write itself looks again at who asks: nothing
// happens when their session or access ended since, or they may do less.
func (s *Service) write(ctx context.Context, a Actor, change func(store.Q) error) error {
	return s.DB.Write(ctx, func(q store.Q) error {
		now, err := s.current(ctx, q, a)
		if err != nil {
			return err
		}
		if !now.covers(a) {
			return refuse(http.StatusForbidden, "forbidden", "what you may do here changed while this ran; try again")
		}
		return change(q)
	})
}

// open is write for a change that lets somebody in, or sends mail to
// another place, for longer than the session of who makes it. Somebody
// who finds a browser logged in cannot make one: a person proves who they
// are first, with a login or their password.
func (s *Service) open(ctx context.Context, a Actor, change func(store.Q) error) error {
	return s.write(ctx, a, func(q store.Q) error {
		if err := s.proved(ctx, q, a); err != nil {
			return err
		}
		return change(q)
	})
}

// proved answers an error when the person of a session proved who they are
// more than ProofLasts ago.
func (s *Service) proved(ctx context.Context, q store.Q, a Actor) error {
	if a.Kind != Person || a.session == nil {
		return nil
	}
	at, err := store.SessionProved(ctx, q, a.session)
	if errors.Is(err, store.ErrNotFound) {
		return errUnauthorized
	}
	if err == nil && s.Now().Sub(at) > ProofLasts {
		return errProof
	}
	return err
}

func (s *Service) log(ctx context.Context, q store.Q, a Actor, action, subject, detail string) error {
	return store.LogActivity(ctx, q, store.Activity{At: s.Now(), ActorKind: a.Kind, ActorName: a.Name, Action: action, Subject: subject, Detail: detail})
}

func wake(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// announce wakes who watches one of the ids: of an inbox, for its next
// message, or of a message, for its next status.
func (s *Service) announce(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if c := s.changed[id]; c != nil {
			close(c)
			delete(s.changed, id)
		}
	}
}

// watch answers a channel that closes at the next change of an id.
func (s *Service) watch(id string) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changed[id] == nil {
		s.changed[id] = make(chan struct{})
	}
	return s.changed[id]
}

// Drain ends every Wait and Settled, now and later, as if its time were
// up, so that who waits does not hold up the end of the process.
func (s *Service) Drain() { s.end.Do(func() { close(s.ending) }) }

// take holds one of the places of c until the answer is called.
func take(ctx context.Context, c chan struct{}) (func(), error) {
	select {
	case c <- struct{}{}:
		return func() { <-c }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Clean deletes what is past its use, and messages older than the
// retention, and lets go of what waited for a person too long.
func (s *Service) Clean(ctx context.Context) error {
	now := s.Now()
	if err := s.DB.Write(ctx, func(q store.Q) error { return store.Expire(ctx, q, now) }); err != nil {
		return err
	}
	if err := s.letGo(ctx); err != nil {
		return err
	}
	if s.Config.Retention == 0 {
		return nil
	}
	keep, err := store.OldestSince(ctx, s.DB.Read(), now.Add(-s.Config.Retention))
	if err != nil {
		return err
	}
	return s.purge(ctx, func(q store.Q) ([]store.Message, error) {
		return store.SettledMessages(ctx, q, keep, purged)
	}, func(store.Q) error { return nil })
}

// purged is how many messages purge deletes at a time.
const purged = 500

// purge deletes what next answers until that is fewer than purged, and
// runs last with those. Other writes come in between.
func (s *Service) purge(ctx context.Context, next func(store.Q) ([]store.Message, error), last func(store.Q) error) error {
	for {
		var old []store.Message
		err := s.DB.Write(ctx, func(q store.Q) (err error) {
			if old, err = next(q); err != nil {
				return err
			}
			for _, m := range old {
				if err := store.DeleteMessage(ctx, q, m); err != nil {
					return err
				}
			}
			if len(old) < purged {
				return last(q)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, m := range old {
			if err := s.Blobs.Remove(m.ID); err != nil {
				return err
			}
		}
		if len(old) < purged {
			return nil
		}
	}
}

// Health answers whether the database answers.
func (s *Service) Health(ctx context.Context) error {
	_, err := store.CountAccounts(ctx, s.DB.Read())
	return err
}
