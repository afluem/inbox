package store

import (
	"context"
	"time"
)

// KeptLinks is how long a link that ended stays in the list of who was
// invited.
const KeptLinks = 30 * 24 * time.Hour

// PasswordLink lets a person choose a password once: an invitation, or for
// somebody who has an account a new password.
type PasswordLink struct {
	ID        string
	Email     string
	AccountID string
	Role      string
	Inboxes   []string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ListAccounts answers every person, by email address, and how many
// passkeys each has at a site.
func ListAccounts(ctx context.Context, q Q, site string) ([]Account, error) {
	return all(ctx, q, func(s scanner) (a Account, err error) {
		return a, s.Scan(append(a.fields(), &a.Passkeys)...)
	}, "SELECT "+accountColumns+`, (SELECT count(*) FROM passkeys p WHERE p.account_id = a.id AND p.site = ?)
		FROM accounts a ORDER BY a.email`, site)
}

// GetAccount answers the person with an id.
func GetAccount(ctx context.Context, q Q, id string) (Account, error) {
	return one(ctx, q, scanAccount, "SELECT "+accountColumns+" FROM accounts a WHERE a.id = ?", id)
}

// OtherAdmin reports whether an administrator remains without the person
// with an id.
func OtherAdmin(ctx context.Context, q Q, id string) (bool, error) {
	n, err := one(ctx, q, value[int], "SELECT count(*) FROM accounts WHERE role = 'admin' AND id <> ?", id)
	return n > 0, err
}

// SaveAccess stores the role and the inboxes of a person.
func SaveAccess(ctx context.Context, q Q, a Account) error {
	return must(ctx, q, "UPDATE accounts SET role = ?, inboxes = ? WHERE id = ?", a.Role, toJSON(a.Inboxes), a.ID)
}

// TouchAccount records when a person last asked for something.
func TouchAccount(ctx context.Context, q Q, id string, now time.Time) error {
	_, err := exec(ctx, q, "UPDATE accounts SET last_seen_at = ? WHERE id = ?", ms(now), id)
	return err
}

// DeleteAccount removes a person, and with the account its sessions and
// notices.
func DeleteAccount(ctx context.Context, q Q, id string) error {
	if err := forgetNotices(ctx, q, id); err != nil {
		return err
	}
	return must(ctx, q, "DELETE FROM accounts WHERE id = ?", id)
}

const linkSelect = "SELECT id, email, coalesce(account_id, ''), role, inboxes, created_by, created_at, expires_at FROM links "

func scanLink(s scanner) (l PasswordLink, err error) {
	err = s.Scan(&l.ID, &l.Email, &l.AccountID, &l.Role, asJSON[[]string]{&l.Inboxes}, &l.CreatedBy, millis{&l.CreatedAt}, millis{&l.ExpiresAt})
	return l, err
}

// SaveLink adds a link by the hash of its token, in place of the one its
// email address had.
func SaveLink(ctx context.Context, q Q, l PasswordLink, hash []byte) error {
	var account any
	if l.AccountID != "" {
		account = l.AccountID
	}
	_, err := exec(ctx, q, "INSERT OR REPLACE INTO links (id, token_hash, email, account_id, role, inboxes, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		l.ID, hash, l.Email, account, l.Role, toJSON(l.Inboxes), l.CreatedBy, ms(l.CreatedAt), ms(l.ExpiresAt))
	return err
}

// LinkByToken answers the link whose token has a hash, unless it ended.
func LinkByToken(ctx context.Context, q Q, hash []byte, now time.Time) (PasswordLink, error) {
	return one(ctx, q, scanLink, linkSelect+"WHERE token_hash = ? AND expires_at > ?", hash, ms(now))
}

// ListInvitations answers who was invited and did not join yet, by email
// address.
func ListInvitations(ctx context.Context, q Q) ([]PasswordLink, error) {
	return all(ctx, q, scanLink, linkSelect+"WHERE account_id IS NULL ORDER BY email")
}

// DeleteInvitation removes an invitation and answers its email address.
func DeleteInvitation(ctx context.Context, q Q, id string) (string, error) {
	return one(ctx, q, value[string], "DELETE FROM links WHERE id = ? AND account_id IS NULL RETURNING email", id)
}

// DeleteLinksBy removes the links a person made that nobody used.
func DeleteLinksBy(ctx context.Context, q Q, email string) error {
	_, err := exec(ctx, q, "DELETE FROM links WHERE created_by = ?", email)
	return err
}

// DeletePasswordLinks removes the links with which somebody would set the
// password of an account.
func DeletePasswordLinks(ctx context.Context, q Q, account string) error {
	_, err := exec(ctx, q, "DELETE FROM links WHERE account_id = ?", account)
	return err
}

// DeleteLink removes a link, which its use ends.
func DeleteLink(ctx context.Context, q Q, id string) error {
	return must(ctx, q, "DELETE FROM links WHERE id = ?", id)
}
