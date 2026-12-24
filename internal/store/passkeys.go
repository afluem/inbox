package store

import (
	"context"
	"time"
)

// Passkey is a key a person logs in with, at the host that Site names:
// browsers do not offer it at another.
type Passkey struct {
	ID           string
	AccountID    string
	Site         string
	CredentialID []byte
	PublicKey    []byte
	Uses         uint32
	Name         string
	CreatedAt    time.Time
	LastUsedAt   time.Time
}

const siteKeySelect = "SELECT id, account_id, site, credential_id, public_key, uses, name, created_at, last_used_at FROM passkeys "

func scanPasskey(s scanner) (p Passkey, err error) {
	err = s.Scan(&p.ID, &p.AccountID, &p.Site, &p.CredentialID, &p.PublicKey, &p.Uses, &p.Name, millis{&p.CreatedAt}, millis{&p.LastUsedAt})
	return p, err
}

// ListPasskeys answers the passkeys of a person at a site, oldest first.
func ListPasskeys(ctx context.Context, q Q, account, site string) ([]Passkey, error) {
	return all(ctx, q, scanPasskey, siteKeySelect+"WHERE account_id = ? AND site = ? ORDER BY created_at", account, site)
}

// CountPasskeys answers how many passkeys a person has at a site.
func CountPasskeys(ctx context.Context, q Q, account, site string) (int, error) {
	return one(ctx, q, value[int], "SELECT count(*) FROM passkeys WHERE account_id = ? AND site = ?", account, site)
}

// AnyPasskey reports whether somebody has a passkey at a site.
func AnyPasskey(ctx context.Context, q Q, site string) (bool, error) {
	return one(ctx, q, value[bool], "SELECT EXISTS (SELECT 1 FROM passkeys WHERE site = ?)", site)
}

// PasskeyByCredential answers the passkey a browser names.
func PasskeyByCredential(ctx context.Context, q Q, site string, credential []byte) (Passkey, error) {
	return one(ctx, q, scanPasskey, siteKeySelect+"WHERE site = ? AND credential_id = ?", site, credential)
}

// InsertPasskey adds a passkey.
func InsertPasskey(ctx context.Context, q Q, p Passkey) error {
	_, err := exec(ctx, q, "INSERT INTO passkeys (id, account_id, site, credential_id, public_key, uses, name, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		p.ID, p.AccountID, p.Site, p.CredentialID, p.PublicKey, p.Uses, p.Name, ms(p.CreatedAt))
	return err
}

// UsePasskey records a login with a passkey and the count of uses it
// reported, which grows unless the passkey does not count.
func UsePasskey(ctx context.Context, q Q, id string, uses uint32, now time.Time) error {
	return must(ctx, q, "UPDATE passkeys SET uses = ?1, last_used_at = ?2 WHERE id = ?3 AND (uses < ?1 OR uses = 0 AND ?1 = 0)", uses, ms(now), id)
}

// DeletePasskey removes a passkey of a person and answers its name.
func DeletePasskey(ctx context.Context, q Q, account, id string) (string, error) {
	return one(ctx, q, value[string], "DELETE FROM passkeys WHERE id = ? AND account_id = ? RETURNING name", id, account)
}

// DeletePasskeys removes every passkey of a person.
func DeletePasskeys(ctx context.Context, q Q, account string) error {
	_, err := exec(ctx, q, "DELETE FROM passkeys WHERE account_id = ?", account)
	return err
}
