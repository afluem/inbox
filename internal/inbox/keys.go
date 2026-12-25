package inbox

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/store"
)

// KeptOldKeys is how long the record of a DKIM key stays in DNS after the
// key stopped signing: mail it signed is still on the way, or read later.
const KeptOldKeys = 7 * 24 * time.Hour

// DomainKeys are the DKIM keys of a domain whose mail the instance delivers
// itself.
type DomainKeys struct {
	// Selector is of the key that signs.
	Selector string
	// Next signs once DNS answers its record.
	Next *PendingKey
	// Old no longer sign, and have a record that DNS still answers.
	Old []RetiredKey
}

// PendingKey is a key that does not sign yet, and the record to publish.
type PendingKey struct {
	Selector string
	Host     string
	Record   string
	MadeAt   time.Time
}

// RetiredKey is a key whose record may go at a time.
type RetiredKey struct {
	Selector    string
	Host        string
	RemovableAt time.Time
}

// SigningKeys answers the keys of a domain, or nil when the instance signs
// nothing.
func (s *Service) SigningKeys(d store.Domain) *DomainKeys {
	if !s.delivers() || d.Name == config.Local {
		return nil
	}
	k := &DomainKeys{Selector: selectorOf(d.Signing)}
	if n := d.Signing.Next; n != nil {
		k.Next = &PendingKey{Selector: n.Selector, Host: "TXT " + keyHost(n.Selector, d.Name), Record: n.Record, MadeAt: n.MadeAt}
	}
	for _, o := range d.Signing.Old {
		k.Old = append(k.Old, RetiredKey{Selector: o.Selector, Host: "TXT " + keyHost(o.Selector, d.Name), RemovableAt: o.ReplacedAt.Add(KeptOldKeys)})
	}
	return k
}

func selectorOf(keys store.Signing) string {
	if keys.Key != nil {
		return keys.Key.Selector
	}
	return Selector
}

func keyHost(selector, domain string) string { return selector + "._domainkey." + domain }

// NewKey makes another DKIM key for a domain. It signs nothing until DNS
// answers its record; until then the one before it goes on.
func (s *Service) NewKey(ctx context.Context, a Actor, name string) (store.Domain, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return store.Domain{}, err
	}
	if !s.delivers() {
		return store.Domain{}, refuse(http.StatusConflict, "not_direct", "your sending service signs this mail with its own keys; change them there")
	}
	if err := s.proved(ctx, s.DB.Read(), a); err != nil {
		return store.Domain{}, err
	}
	if _, err := foundDomain(store.GetDomain(ctx, s.DB.Read(), name)); err != nil {
		return store.Domain{}, err
	}
	key, sealed, err := s.makeKey()
	if err != nil {
		return store.Domain{}, err
	}
	record, err := recordOf(key)
	if err != nil {
		return store.Domain{}, err
	}
	err = s.open(ctx, a, func(q store.Q) error {
		d, err := foundDomain(store.GetDomain(ctx, q, name))
		if err != nil {
			return err
		}
		if n := d.Signing.Next; n != nil {
			return refuse(http.StatusConflict, "key_pending", "the key %s waits for its record in DNS; publish it, or cancel that key first", n.Selector)
		}
		d.Signing.Next = &store.SigningKey{Selector: dated(d.Signing, s.Now()), Sealed: sealed, Record: record, MadeAt: s.Now()}
		if err := store.SaveSigning(ctx, q, name, d.Signing); err != nil {
			return err
		}
		return s.log(ctx, q, a, "domain.key_made", name, d.Signing.Next.Selector)
	})
	if err != nil {
		return store.Domain{}, err
	}
	return store.GetDomain(ctx, s.DB.Read(), name)
}

// CancelKey forgets the key of a domain that waits for its record.
func (s *Service) CancelKey(ctx context.Context, a Actor, name string) error {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		d, err := foundDomain(store.GetDomain(ctx, q, name))
		if err != nil {
			return err
		}
		n := d.Signing.Next
		if n == nil {
			return missing("new key")
		}
		d.Signing.Next = nil
		if err := store.SaveSigning(ctx, q, name, d.Signing); err != nil {
			return err
		}
		return s.log(ctx, q, a, "domain.key_canceled", name, n.Selector)
	})
}

// dated answers a selector with the date that the domain does not have.
func dated(keys store.Signing, now time.Time) string {
	used := []string{selectorOf(keys)}
	for _, k := range keys.Old {
		used = append(used, k.Selector)
	}
	first := Selector + "-" + now.Format("20060102")
	name := first
	for n := 2; slices.Contains(used, name); n++ {
		name = fmt.Sprintf("%s-%d", first, n)
	}
	return name
}

// keysInDNS reports whether DNS answers the record of the key that waits,
// and which old selectors it no longer has.
func (s *Service) keysInDNS(ctx context.Context, d store.Domain) (published bool, gone []string) {
	ctx, cancel := context.WithTimeout(ctx, s.Mail.Timeout)
	defer cancel()
	if n := d.Signing.Next; n != nil {
		got, _ := s.text(ctx, keyHost(n.Selector, d.Name), "v=dkim1")
		published = sameKey(got, n.Record)
	}
	for _, k := range d.Signing.Old {
		if got, err := s.text(ctx, keyHost(k.Selector, d.Name), "v=dkim1"); err == nil && got == "" {
			gone = append(gone, k.Selector)
		}
	}
	return published, gone
}

// turned answers the keys of a domain after DNS answered: the one that
// waits signs once it is published.
func turned(keys store.Signing, published bool, gone []string, now time.Time) store.Signing {
	keys.Old = slices.DeleteFunc(slices.Clone(keys.Old), func(k store.OldKey) bool { return slices.Contains(gone, k.Selector) })
	if published && keys.Next != nil {
		keys.Old = append(keys.Old, store.OldKey{Selector: selectorOf(keys), ReplacedAt: now})
		keys.Key, keys.Next = keys.Next, nil
	}
	return keys
}

// sameKey compares the public keys of two records and nothing else of them.
func sameKey(a, b string) bool {
	key := func(record string) string {
		for pair := range strings.SplitSeq(record, ";") {
			if k, v, _ := strings.Cut(pair, "="); strings.TrimSpace(k) == "p" {
				return strings.Join(strings.Fields(v), "")
			}
		}
		return ""
	}
	return key(a) != "" && key(a) == key(b)
}

// signerOf answers the selector and the key that sign mail of a domain
// which the instance delivers itself.
func (s *Service) signerOf(ctx context.Context, domain string) (string, crypto.Signer, error) {
	keys, err := store.GetSigning(ctx, s.DB.Read(), domain)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", nil, err
	}
	if keys.Key == nil {
		key, err := s.signer(ctx)
		return Selector, key, err
	}
	key, err := s.unsealKey(keys.Key.Sealed)
	return keys.Key.Selector, key, err
}

func (s *Service) keyRecord(ctx context.Context, keys store.Signing) (string, error) {
	if keys.Key != nil {
		return keys.Key.Record, nil
	}
	key, err := s.signer(ctx)
	if err != nil {
		return "", err
	}
	return recordOf(key)
}

func recordOf(key crypto.Signer) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(key.Public())
	return "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der), err
}

func (s *Service) makeKey() (key crypto.Signer, sealed string, err error) {
	made, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, "", err
	}
	sealed, err = s.seal(string(x509.MarshalPKCS1PrivateKey(made)))
	return made, sealed, err
}

func (s *Service) unsealKey(sealed string) (crypto.Signer, error) {
	der, err := s.unseal(sealed)
	if err != nil {
		return nil, errors.New("inbox: the key that signs mail was written with another INBOX_SECRET_KEY")
	}
	key, err := x509.ParsePKCS1PrivateKey([]byte(der))
	if err != nil {
		return nil, err
	}
	return key, nil
}
