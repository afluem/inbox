package store

import (
	"context"
	"time"
)

// Signing is how mail of a domain is signed with DKIM.
type Signing struct {
	// Key signs what the instance delivers itself. Without one the key that
	// every domain starts with does.
	Key *SigningKey `json:"key,omitempty"`
	// Next signs once DNS answers its record.
	Next *SigningKey `json:"next,omitempty"`
	// Old have a record that DNS still answers.
	Old []OldKey `json:"old,omitempty"`
	// Relayed is what a relay signs with.
	Relayed *RelayedKey `json:"relayed,omitempty"`
}

// SigningKey is a key of one domain, sealed with the key of the instance.
type SigningKey struct {
	Selector string    `json:"selector"`
	Sealed   string    `json:"sealed"`
	Record   string    `json:"record"`
	MadeAt   time.Time `json:"made_at"`
}

// OldKey is a key that no longer signs.
type OldKey struct {
	Selector   string    `json:"selector"`
	ReplacedAt time.Time `json:"replaced_at"`
}

// RelayedKey is the signature of a test message that came back by way of a
// relay. Signer is empty when none verified.
type RelayedKey struct {
	Through string `json:"through"`
	Signer  string `json:"signer,omitempty"`
	Aligned bool   `json:"aligned,omitempty"`
}

// GetSigning answers how mail of a domain is signed.
func GetSigning(ctx context.Context, q Q, name string) (Signing, error) {
	return one(ctx, q, func(s scanner) (v Signing, err error) {
		err = s.Scan(asJSON[Signing]{&v})
		return v, err
	}, "SELECT signing FROM domains WHERE name = ?", name)
}

// SaveSigning stores how mail of a domain is signed.
func SaveSigning(ctx context.Context, q Q, name string, v Signing) error {
	return must(ctx, q, "UPDATE domains SET signing = ? WHERE name = ?", toJSON(v), name)
}

// TLSPolicy is the MTA-STS policy (RFC 8461) of a domain mail goes to, as
// its server gave it.
type TLSPolicy struct {
	Domain    string
	ID        string
	Body      string
	FetchedAt time.Time
	ExpiresAt time.Time
}

// GetTLSPolicy answers the policy kept for a domain, also an expired one.
func GetTLSPolicy(ctx context.Context, q Q, domain string) (TLSPolicy, error) {
	return one(ctx, q, func(s scanner) (p TLSPolicy, err error) {
		err = s.Scan(&p.Domain, &p.ID, &p.Body, millis{&p.FetchedAt}, millis{&p.ExpiresAt})
		return p, err
	}, "SELECT domain, id, body, fetched_at, expires_at FROM tls_policies WHERE domain = ?", domain)
}

// SaveTLSPolicy keeps the policy of a domain in place of an older one.
func SaveTLSPolicy(ctx context.Context, q Q, p TLSPolicy) error {
	_, err := exec(ctx, q, `INSERT INTO tls_policies (domain, id, body, fetched_at, expires_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (domain) DO UPDATE SET id = excluded.id, body = excluded.body, fetched_at = excluded.fetched_at, expires_at = excluded.expires_at`,
		p.Domain, p.ID, p.Body, ms(p.FetchedAt), ms(p.ExpiresAt))
	return err
}
