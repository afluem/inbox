// Package passkey checks what a browser answers when a person adds a
// passkey, and when they log in with it (Web Authentication, level 2). It
// asks for no attestation: a passkey proves that the authenticator which
// made it answers again, after it checked who holds it.
package passkey

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"time"
)

// Lifetime is how long a challenge can be answered.
const Lifetime = 5 * time.Minute

// Algorithms are the COSE numbers of the signatures a Site checks, the
// preferred first: ES256, Ed25519 and RS256.
var Algorithms = []int{-7, -8, -257}

// ErrEnded means that the challenge was answered before, or too late.
var ErrEnded = errors.New("this took too long or was used before; try again")

const (
	present  = 1 << 0
	verified = 1 << 2
	attested = 1 << 6

	digest = sha256.Size
	head   = digest + 1 + 4
	stamp  = 8
	unique = 16
)

// Site is where passkeys are used: the host browsers bind them to, and
// the only address whose answers count. It remembers which challenges
// were answered, and those of an earlier process are worth nothing.
type Site struct {
	Host   string
	Origin string

	key  [digest]byte
	mu   sync.Mutex
	used map[string]time.Time
}

// Key is a passkey as the instance keeps it. Uses is how often its
// authenticator says it signed, 0 when it does not count.
type Key struct {
	ID     []byte
	Public []byte
	Uses   uint32
}

// Answer is what a browser answers. Public comes with a new passkey and
// Signature with a login.
type Answer struct {
	ID            []byte
	Client        []byte
	Authenticator []byte
	Public        []byte
	Signature     []byte
}

// New answers the site at an address, or nil where browsers have no
// passkeys: a host that is a number, or no https outside localhost.
func New(address string) *Site {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || net.ParseIP(u.Hostname()) != nil || u.Scheme != "https" && u.Hostname() != "localhost" {
		return nil
	}
	s := &Site{Host: u.Hostname(), Origin: u.Scheme + "://" + u.Host, used: map[string]time.Time{}}
	_, _ = rand.Read(s.key[:])
	return s
}

// Challenge answers what a browser has to sign for a purpose, once and
// within Lifetime. Nothing is stored until somebody does.
func (s *Site) Challenge(purpose string, now time.Time) string {
	b := make([]byte, stamp+unique, stamp+unique+digest)
	binary.BigEndian.PutUint64(b, uint64(now.Add(Lifetime).UnixMilli())) //nolint:gosec // G115: a time after 1970
	_, _ = rand.Read(b[stamp:])
	return base64.RawURLEncoding.EncodeToString(append(b, s.sign(purpose, b)...))
}

func (s *Site) sign(purpose string, b []byte) []byte {
	m := hmac.New(sha256.New, s.key[:])
	m.Write(b)
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

func (s *Site) made(challenge, purpose string, now time.Time) error {
	b, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || base64.RawURLEncoding.EncodeToString(b) != challenge || len(b) != stamp+unique+digest || !hmac.Equal(b[stamp+unique:], s.sign(purpose, b[:stamp+unique])) || now.UnixMilli() > ends(b) {
		return ErrEnded
	}
	return nil
}

func ends(challenge []byte) int64 {
	return int64(binary.BigEndian.Uint64(challenge)) //nolint:gosec // G115: a time that Challenge wrote
}

// spend marks a challenge as answered, and forgets the ones that ended.
func (s *Site) spend(challenge string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c, end := range s.used {
		if now.After(end) {
			delete(s.used, c)
		}
	}
	if _, ok := s.used[challenge]; ok {
		return ErrEnded
	}
	s.used[challenge] = now.Add(Lifetime)
	return nil
}

// Add checks the answer to a challenge for a new passkey, and answers the
// passkey.
func (s *Site) Add(purpose string, now time.Time, a Answer) (Key, error) {
	challenge, uses, err := s.read("webauthn.create", purpose, now, a)
	if err != nil {
		return Key{}, err
	}
	rest := a.Authenticator[head:]
	if a.Authenticator[digest]&attested == 0 || len(rest) < 18 {
		return Key{}, errors.New("the browser sent no passkey")
	}
	size := int(binary.BigEndian.Uint16(rest[16:18]))
	if size == 0 || len(rest) < 18+size || !bytes.Equal(rest[18:18+size], a.ID) {
		return Key{}, errors.New("the browser sent another passkey than it named")
	}
	if _, err := public(a.Public); err != nil {
		return Key{}, err
	}
	return Key{ID: a.ID, Public: a.Public, Uses: uses}, s.spend(challenge, now)
}

// Prove checks the answer to a challenge for a login with a passkey, and
// answers its new count of uses.
func (s *Site) Prove(purpose string, now time.Time, k Key, a Answer) (uint32, error) {
	challenge, uses, err := s.read("webauthn.get", purpose, now, a)
	if err != nil {
		return 0, err
	}
	key, err := public(k.Public)
	if err != nil {
		return 0, err
	}
	client := sha256.Sum256(a.Client)
	if !signed(key, append(bytes.Clone(a.Authenticator), client[:]...), a.Signature) {
		return 0, errors.New("the signature is not of this passkey")
	}
	if (uses > 0 || k.Uses > 0) && uses <= k.Uses {
		return 0, errors.New("this passkey counts fewer uses than before, so it may be a copy; remove it and add a new one")
	}
	return uses, s.spend(challenge, now)
}

// read checks what both answers have: the challenge, the address of the
// page, the host, and that the authenticator checked who holds it.
func (s *Site) read(kind, purpose string, now time.Time, a Answer) (challenge string, uses uint32, err error) {
	var c struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if err := json.Unmarshal(a.Client, &c); err != nil || c.Type != kind {
		return "", 0, errors.New("this is not the answer of a browser")
	}
	if c.Origin != s.Origin || c.CrossOrigin {
		return "", 0, fmt.Errorf("passkeys work at %s, and this page is at another address", s.Origin)
	}
	if err := s.made(c.Challenge, purpose, now); err != nil {
		return "", 0, err
	}
	host := sha256.Sum256([]byte(s.Host))
	if len(a.Authenticator) < head || !bytes.Equal(a.Authenticator[:digest], host[:]) {
		return "", 0, fmt.Errorf("this passkey is not for %s", s.Host)
	}
	if flags := a.Authenticator[digest]; flags&present == 0 || flags&verified == 0 {
		return "", 0, errors.New("the device did not check who you are; use one with a PIN, a fingerprint or a face")
	}
	return c.Challenge, binary.BigEndian.Uint32(a.Authenticator[digest+1:]), nil
}

// public reads a key of one of the Algorithms.
func public(der []byte) (crypto.PublicKey, error) {
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, errors.New("the browser sent a key that cannot be read")
	}
	switch k := key.(type) {
	case *ecdsa.PublicKey:
		if k.Curve == elliptic.P256() {
			return k, nil
		}
	case ed25519.PublicKey:
		return k, nil
	case *rsa.PublicKey:
		if n := k.N.BitLen(); n >= 2048 && n <= 4096 {
			return k, nil
		}
	}
	return nil, errors.New("the passkey has a kind of key that is not supported")
}

func signed(key crypto.PublicKey, message, signature []byte) bool {
	sum := sha256.Sum256(message)
	switch k := key.(type) {
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(k, sum[:], signature)
	case ed25519.PublicKey:
		return ed25519.Verify(k, message, signature)
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], signature) == nil
	}
	return false
}
