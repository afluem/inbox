package passkey_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/passkey"
	"github.com/afluem/inbox/internal/passkey/passkeytest"
)

const (
	origin   = "https://inbox.example.com"
	alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
)

var now = time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)

func TestNew(t *testing.T) {
	for address, host := range map[string]string{
		origin:                       "inbox.example.com",
		"https://inbox.example:8443": "inbox.example",
		"http://localhost:8080":      "localhost",
		"http://inbox.example.com":   "",
		"https://192.0.2.1":          "",
		"https://[2001:db8::1]":      "",
		"":                           "",
	} {
		s := passkey.New(address)
		if s == nil && host != "" || s != nil && (s.Host != host || s.Origin != address) {
			t.Errorf("%s: %v, want the host %q", address, s, host)
		}
	}
}

func TestAddAndProve(t *testing.T) {
	for _, algorithm := range passkey.Algorithms {
		s := passkey.New(origin)
		d := passkeytest.New(t, s.Host, s.Origin, algorithm)
		added := d.Add(s.Challenge("add", now))
		k, err := s.Add("add", now, added)
		if err != nil {
			t.Fatalf("%d: %v", algorithm, err)
		}
		if _, err := s.Add("add", now, added); !errors.Is(err, passkey.ErrEnded) {
			t.Errorf("%d: the same answer again: %v", algorithm, err)
		}
		proof := d.Prove(s.Challenge("login", now))
		if uses, err := s.Prove("login", now, k, proof); err != nil || uses != 0 {
			t.Errorf("%d: %d uses, %v", algorithm, uses, err)
		}
		if _, err := s.Prove("login", now, k, proof); !errors.Is(err, passkey.ErrEnded) {
			t.Errorf("%d: the same proof again: %v", algorithm, err)
		}
	}
}

func TestRefused(t *testing.T) {
	s := passkey.New(origin)
	d := passkeytest.New(t, s.Host, s.Origin, -7)
	k, err := s.Add("add", now, d.Add(s.Challenge("add", now)))
	if err != nil {
		t.Fatal(err)
	}
	with := func(change func(*passkeytest.Device)) passkeytest.Device {
		other := *d
		change(&other)
		return other
	}
	for name, c := range map[string]struct {
		d    passkeytest.Device
		want string
	}{
		"another page":        {with(func(d *passkeytest.Device) { d.Origin = "https://inbox.example.com.evil.test" }), "at another address"},
		"another host":        {with(func(d *passkeytest.Device) { d.Host = "evil.test" }), "not for inbox.example.com"},
		"nobody was checked":  {with(func(d *passkeytest.Device) { d.Flags = 1 }), "did not check who you are"},
		"nobody was there":    {with(func(d *passkeytest.Device) { d.Flags = 4 }), "did not check who you are"},
		"another passkey":     {*passkeytest.New(t, s.Host, s.Origin, -7), "not of this passkey"},
		"another kind of key": {*passkeytest.New(t, s.Host, s.Origin, -8), "not of this passkey"},
	} {
		if _, err := s.Prove("login", now, k, c.d.Prove(s.Challenge("login", now))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	for name, challenge := range map[string]string{
		"for something else":    s.Challenge("add", now),
		"too old":               s.Challenge("login", now.Add(-passkey.Lifetime-time.Second)),
		"of an earlier process": passkey.New(origin).Challenge("login", now),
		"none":                  "",
		"text":                  "AAAA",
	} {
		if _, err := s.Prove("login", now, k, d.Prove(challenge)); !errors.Is(err, passkey.ErrEnded) {
			t.Errorf("a challenge %s: %v", name, err)
		}
	}
	changed := d.Prove(s.Challenge("login", now))
	changed.Authenticator[36]++
	if _, err := s.Prove("login", now, k, changed); err == nil {
		t.Error("a changed answer was taken")
	}
	if _, err := s.Prove("login", now, k, d.Add(s.Challenge("login", now))); err == nil {
		t.Error("a new passkey was taken for a login")
	}
	if _, err := s.Prove("login", now, k, passkey.Answer{}); err == nil {
		t.Error("an empty answer was taken")
	}
}

func TestChallengeWrittenAnotherWay(t *testing.T) {
	s := passkey.New(origin)
	d := passkeytest.New(t, s.Host, s.Origin, -7)
	c := s.Challenge("add", now)
	last := strings.IndexByte(alphabet, c[len(c)-1])
	for _, other := range []string{c + "\n", c[:10] + "\r\n" + c[10:], c[:len(c)-1] + alphabet[last^1:][:1]} {
		if _, err := s.Add("add", now, d.Add(other)); !errors.Is(err, passkey.ErrEnded) {
			t.Errorf("%q for %q: %v", other, c, err)
		}
	}
	if _, err := s.Add("add", now, d.Add(c)); err != nil {
		t.Error(err)
	}
}

func TestAddRefused(t *testing.T) {
	s := passkey.New(origin)
	d := passkeytest.New(t, s.Host, s.Origin, -7)
	for name, change := range map[string]func(*passkey.Answer){
		"another id":      func(a *passkey.Answer) { a.ID = []byte("other") },
		"no key":          func(a *passkey.Answer) { a.Public = nil },
		"cut short":       func(a *passkey.Answer) { a.Authenticator = a.Authenticator[:50] },
		"without a key":   func(a *passkey.Answer) { a.Authenticator = a.Authenticator[:37] },
		"half a head":     func(a *passkey.Answer) { a.Authenticator = a.Authenticator[:20] },
		"a proof instead": func(a *passkey.Answer) { *a = d.Prove(s.Challenge("add", now)) },
	} {
		a := d.Add(s.Challenge("add", now))
		change(&a)
		if _, err := s.Add("add", now, a); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestCopiedPasskey(t *testing.T) {
	s := passkey.New(origin)
	d := passkeytest.New(t, s.Host, s.Origin, -7)
	d.Uses = 1
	k, err := s.Add("add", now, d.Add(s.Challenge("add", now)))
	if err != nil || k.Uses != 1 {
		t.Fatalf("%d uses, %v", k.Uses, err)
	}
	if _, err := s.Prove("login", now, k, d.Prove(s.Challenge("login", now))); err == nil || !strings.Contains(err.Error(), "may be a copy") {
		t.Errorf("the count did not grow: %v", err)
	}
	d.Uses = 5
	if uses, err := s.Prove("login", now, k, d.Prove(s.Challenge("login", now))); err != nil || uses != 5 {
		t.Errorf("%d uses, %v", uses, err)
	}
}

func FuzzAnswer(f *testing.F) {
	s := passkey.New(origin)
	d := passkeytest.New(f, s.Host, s.Origin, -7)
	a := d.Add(s.Challenge("add", now))
	f.Add(a.ID, a.Client, a.Authenticator, a.Public)
	f.Fuzz(func(_ *testing.T, id, client, authenticator, public []byte) {
		a := passkey.Answer{ID: id, Client: client, Authenticator: authenticator, Public: public, Signature: client}
		_, _ = s.Add("add", now, a)
		_, _ = s.Prove("add", now, passkey.Key{ID: id, Public: public}, a)
	})
}
