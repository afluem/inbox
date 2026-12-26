// Package inboxtest starts a service on temporary files for tests.
package inboxtest

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/blob"
	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/store"
)

// Zone answers DNS from a map: TXT records by name, and others under "MX
// name", "A name" and "PTR address". Silent is a name whose server does not
// answer.
type Zone map[string]string

// Silent is the value of a name that DNS does not answer for.
const Silent = "servfail"

func (z Zone) lookup(name string) (string, error) {
	v, ok := z[strings.TrimSuffix(name, ".")]
	if !ok {
		return "", &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	if v == Silent {
		return "", &net.DNSError{Err: "server misbehaving", Name: name, IsTemporary: true}
	}
	return v, nil
}

// LookupTXT answers the record under name.
func (z Zone) LookupTXT(_ context.Context, name string) ([]string, error) {
	v, err := z.lookup(name)
	if err != nil {
		return nil, err
	}
	return []string{v}, nil
}

// LookupMX answers the record under "MX name".
func (z Zone) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	v, err := z.lookup("MX " + name)
	if err != nil {
		return nil, err
	}
	return []*net.MX{{Host: v, Pref: 10}}, nil
}

// LookupIPAddr answers the record under "A name".
func (z Zone) LookupIPAddr(_ context.Context, name string) ([]net.IPAddr, error) {
	v, err := z.lookup("A " + name)
	if err != nil {
		return nil, err
	}
	return []net.IPAddr{{IP: net.ParseIP(v)}}, nil
}

// LookupNetIP answers the record under "A name".
func (z Zone) LookupNetIP(_ context.Context, _, name string) ([]netip.Addr, error) {
	v, err := z.lookup("A " + name)
	if err != nil {
		return nil, err
	}
	ip, err := netip.ParseAddr(v)
	return []netip.Addr{ip}, err
}

// LookupAddr answers the record under "PTR address".
func (z Zone) LookupAddr(_ context.Context, address string) ([]string, error) {
	v, err := z.lookup("PTR " + address)
	if err != nil {
		return nil, err
	}
	return []string{v}, nil
}

// Password is the password of the account New creates.
const Password = "correct horse battery"

// Person is the account New creates, of an administrator.
var Person = inbox.Actor{Kind: inbox.Person, ID: "acc_test", Name: "ana@example.com", Role: store.RoleAdmin}

// Agent is the id of the agent New connects, with access to everything. A
// test takes what it needs of that.
const Agent = "agt_test"

var migrated = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "inboxtest")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "inbox.db")
	db, err := store.Open(context.Background(), path)
	if err != nil {
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path) //nolint:gosec // G304: the file this function made
})

// New answers a started service with an account and a connected agent. Its
// database is a copy of one that went through the migrations once.
func New(t testing.TB, cfg config.Config, zone Zone) *inbox.Service {
	t.Helper()
	dir := t.TempDir()
	empty, err := migrated()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inbox.db"), empty, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), filepath.Join(dir, "inbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	blobs, err := blob.Open(filepath.Join(dir, "messages"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Hostname == "" {
		cfg.Hostname = "inbox.example"
	}
	if cfg.PublicURL == "" {
		cfg.PublicURL = "http://localhost:8080"
	}
	if cfg.DefaultSendPolicy == "" {
		cfg.DefaultSendPolicy = store.SendApproval
	}
	if cfg.MaxMessageBytes == 0 {
		cfg.MaxMessageBytes = 1 << 20
	}
	s := inbox.New(db, blobs, cfg, mailauth.Checker{DNS: zone, Timeout: time.Second}, []byte(strings.Repeat("k", 32)), slog.New(slog.DiscardHandler))
	code, err := s.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(t.Context(), code, Person.Name, Password); err != nil {
		t.Fatal(err)
	}
	err = db.Write(t.Context(), func(q store.Q) error {
		if _, err := q.ExecContext(t.Context(), "DELETE FROM sessions"); err != nil {
			return err
		}
		if _, err := q.ExecContext(t.Context(), "UPDATE accounts SET id = ?", Person.ID); err != nil {
			return err
		}
		c := store.Client{ID: "cli_test", Name: "Claude", RedirectURIs: []string{"http://127.0.0.1/cb"}}
		if err := store.InsertClient(t.Context(), q, c, s.Now()); err != nil {
			return err
		}
		return store.InsertGrant(t.Context(), q, store.Grant{ID: Agent, ClientID: c.ID, Access: store.AccessManage, Inboxes: []string{}, CreatedAt: s.Now()}, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Join invites somebody, who chooses Password, and answers them and their
// session.
func Join(t testing.TB, s *inbox.Service, email, role string, inboxes ...string) (a inbox.Actor, session string) {
	t.Helper()
	v, err := s.Invite(t.Context(), Person, email, role, inboxes)
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(v.URL, "#")
	if session, err = s.UseLink(t.Context(), token, Password); err != nil {
		t.Fatal(err)
	}
	if a, err = s.BySession(t.Context(), session); err != nil {
		t.Fatal(err)
	}
	return a, session
}
