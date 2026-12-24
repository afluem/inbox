// Package passkeytest is an authenticator for tests.
package passkeytest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/afluem/inbox/internal/passkey"
)

// Device holds one passkey and signs with it. A test changes its fields
// to answer as another page or another device would.
type Device struct {
	ID     []byte
	Host   string
	Origin string
	Flags  byte
	Uses   uint32

	t   testing.TB
	key crypto.Signer
}

// New answers a device with a passkey for a site, of an algorithm of
// passkey.Algorithms.
func New(t testing.TB, host, origin string, algorithm int) *Device {
	t.Helper()
	d := &Device{ID: []byte(rand.Text()), Host: host, Origin: origin, Flags: 1 | 4, t: t}
	var err error
	switch algorithm {
	case -7:
		d.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case -8:
		_, d.key, err = ed25519.GenerateKey(rand.Reader)
	default:
		d.key, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Add answers a challenge for a new passkey.
func (d *Device) Add(challenge string) passkey.Answer {
	d.t.Helper()
	public, err := x509.MarshalPKIXPublicKey(d.key.Public())
	if err != nil {
		d.t.Fatal(err)
	}
	b := append(d.head(d.Flags|1<<6), make([]byte, 16)...)
	b = binary.BigEndian.AppendUint16(b, uint16(len(d.ID))) //nolint:gosec // G115: 26 bytes
	return passkey.Answer{ID: d.ID, Client: d.client("webauthn.create", challenge), Authenticator: append(b, d.ID...), Public: public}
}

// Prove answers a challenge for a login.
func (d *Device) Prove(challenge string) passkey.Answer {
	d.t.Helper()
	a := passkey.Answer{ID: d.ID, Client: d.client("webauthn.get", challenge), Authenticator: d.head(d.Flags)}
	client := sha256.Sum256(a.Client)
	message := append(append([]byte{}, a.Authenticator...), client[:]...)
	sum, hash := sha256.Sum256(message), crypto.SHA256
	digest := sum[:]
	if _, ok := d.key.(ed25519.PrivateKey); ok {
		digest, hash = message, 0
	}
	var err error
	if a.Signature, err = d.key.Sign(rand.Reader, digest, hash); err != nil {
		d.t.Fatal(err)
	}
	return a
}

func (d *Device) client(kind, challenge string) []byte {
	b, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": d.Origin, "crossOrigin": false})
	if err != nil {
		d.t.Fatal(err)
	}
	return b
}

func (d *Device) head(flags byte) []byte {
	host := sha256.Sum256([]byte(d.Host))
	return binary.BigEndian.AppendUint32(append(host[:], flags), d.Uses)
}
