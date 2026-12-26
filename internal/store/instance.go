package store

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"
)

// Setting answers a value of the instance, "" when it is not set.
func Setting(ctx context.Context, q Q, key string) (string, error) {
	v, err := one(ctx, q, value[string], "SELECT value FROM settings WHERE key = ?", key)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return v, err
}

// SetSetting stores a value of the instance.
func SetSetting(ctx context.Context, q Q, key, v string) error {
	_, err := exec(ctx, q, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, v)
	return err
}

// Account is a person who signs in to the console. Inboxes are the ids of
// the only ones the person sees; empty is every one.
type Account struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string
	Inboxes      []string
	CreatedAt    time.Time
	LastSeenAt   time.Time

	// Notices says that the person asked for a mail when mail waits.
	Notices bool

	// FirstStepsHidden says that the person hid the first steps of the
	// console.
	FirstStepsHidden bool

	// Passkeys is how many the person has, in the list of people only.
	Passkeys int
}

const accountColumns = "a.id, a.email, a.password_hash, a.role, a.inboxes, a.created_at, a.last_seen_at, a.notices, a.first_steps_hidden"

func (a *Account) fields() []any {
	return []any{&a.ID, &a.Email, &a.PasswordHash, &a.Role, asJSON[[]string]{&a.Inboxes}, millis{&a.CreatedAt}, millis{&a.LastSeenAt}, &a.Notices, &a.FirstStepsHidden}
}

func scanAccount(s scanner) (a Account, err error) {
	return a, s.Scan(a.fields()...)
}

// CountAccounts answers how many people have an account.
func CountAccounts(ctx context.Context, q Q) (int, error) {
	return one(ctx, q, value[int], "SELECT count(*) FROM accounts")
}

// InsertAccount adds an account.
func InsertAccount(ctx context.Context, q Q, a Account) error {
	_, err := exec(ctx, q, "INSERT INTO accounts (id, email, password_hash, role, inboxes, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		a.ID, a.Email, a.PasswordHash, a.Role, toJSON(a.Inboxes), ms(a.CreatedAt))
	return err
}

// AccountByEmail answers the account of an email address.
func AccountByEmail(ctx context.Context, q Q, email string) (Account, error) {
	return one(ctx, q, scanAccount, "SELECT "+accountColumns+" FROM accounts a WHERE a.email = ?", email)
}

// SetPassword replaces the password of an account.
func SetPassword(ctx context.Context, q Q, account, hash string) error {
	return must(ctx, q, "UPDATE accounts SET password_hash = ? WHERE id = ?", hash, account)
}

// CountSessions answers in how many places an account is signed in, but
// for the session with a hash.
func CountSessions(ctx context.Context, q Q, account string, but []byte, now time.Time) (int, error) {
	return one(ctx, q, value[int], "SELECT count(*) FROM sessions WHERE account_id = ? AND token_hash <> ? AND expires_at > ?", account, but, ms(now))
}

// DeleteSessions signs an account out everywhere, but for the session
// with a hash, and answers of how many places.
func DeleteSessions(ctx context.Context, q Q, account string, but []byte) (int64, error) {
	return exec(ctx, q, "DELETE FROM sessions WHERE account_id = ? AND token_hash <> ?", account, but)
}

// InsertSession signs an account in, which proves now who it is.
func InsertSession(ctx context.Context, q Q, hash []byte, account string, now, expires time.Time) error {
	_, err := exec(ctx, q, "INSERT INTO sessions (token_hash, account_id, expires_at, proved_at) VALUES (?, ?, ?, ?)", hash, account, ms(expires), ms(now))
	return err
}

// ProveSession stores when the person of a session last proved who they
// are.
func ProveSession(ctx context.Context, q Q, hash []byte, now time.Time) error {
	return must(ctx, q, "UPDATE sessions SET proved_at = ? WHERE token_hash = ?", ms(now), hash)
}

// SessionProved answers when the person of a session last proved who they
// are.
func SessionProved(ctx context.Context, q Q, hash []byte) (time.Time, error) {
	return one(ctx, q, func(s scanner) (at time.Time, err error) { return at, s.Scan(millis{&at}) }, "SELECT proved_at FROM sessions WHERE token_hash = ?", hash)
}

// SessionAccount answers the account of a session that has not expired.
func SessionAccount(ctx context.Context, q Q, hash []byte, now time.Time) (Account, error) {
	return one(ctx, q, scanAccount, "SELECT "+accountColumns+` FROM sessions s JOIN accounts a ON a.id = s.account_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, hash, ms(now))
}

// DeleteSession signs a session out.
func DeleteSession(ctx context.Context, q Q, hash []byte) error {
	_, err := exec(ctx, q, "DELETE FROM sessions WHERE token_hash = ?", hash)
	return err
}

func scanDomain(s scanner) (d Domain, err error) {
	err = s.Scan(&d.Name, asJSON[[]Check]{&d.Checks}, millis{&d.CheckedAt}, millis{&d.CreatedAt}, asJSON[Signing]{&d.Signing}, &d.Inboxes)
	return d, err
}

const domainSelect = `SELECT d.name, d.checks, d.checked_at, d.created_at, d.signing, (SELECT count(*) FROM inboxes i WHERE i.domain = d.name) FROM domains d `

// DomainNames answers the name of every domain.
func DomainNames(ctx context.Context, q Q) ([]string, error) {
	return all(ctx, q, value[string], "SELECT name FROM domains")
}

// ListDomains answers every domain by name.
func ListDomains(ctx context.Context, q Q) ([]Domain, error) {
	return all(ctx, q, scanDomain, domainSelect+"ORDER BY d.name")
}

// GetDomain answers one domain.
func GetDomain(ctx context.Context, q Q, name string) (Domain, error) {
	return one(ctx, q, scanDomain, domainSelect+"WHERE d.name = ?", name)
}

// AddDomain adds a domain; adding it again changes nothing.
func AddDomain(ctx context.Context, q Q, name string, now time.Time) error {
	_, err := exec(ctx, q, "INSERT INTO domains (name, created_at) VALUES (?, ?) ON CONFLICT DO NOTHING", name, ms(now))
	return err
}

// SaveChecks stores what DNS answered for a domain.
func SaveChecks(ctx context.Context, q Q, name string, checks []Check, now time.Time) error {
	return must(ctx, q, "UPDATE domains SET checks = ?, checked_at = ? WHERE name = ?", toJSON(checks), ms(now), name)
}

// DeleteDomain removes a domain that has no inbox.
func DeleteDomain(ctx context.Context, q Q, name string) error {
	return must(ctx, q, "DELETE FROM domains WHERE name = ?", name)
}

func scanInbox(s scanner) (i Inbox, err error) {
	err = s.Scan(&i.ID, &i.Address, &i.Domain, &i.Name, &i.ReceivePolicy, &i.SendPolicy, &i.Approvals, asJSON[[]string]{&i.Trusted}, &i.DailyLimit, &i.Practice, asJSON[Redactions]{&i.Redactions}, &i.HoldWarnings, asJSON[Outgoing]{&i.Outgoing}, asJSON[Incoming]{&i.Incoming}, &i.Revision, &i.CreatedBy, millis{&i.CreatedAt}, &i.Waiting, &i.Held, &i.Practiced, millis{&i.LastAt})
	i.Outgoing.Label.When = cmp.Or(i.Outgoing.Label.When, LabelOff)
	return i, err
}

const inboxSelect = `SELECT i.id, i.address, i.domain, i.name, i.receive_policy, i.send_policy, i.approvals, i.trusted, i.daily_limit, i.practice, i.redactions, i.hold_warnings, i.outgoing, i.incoming, i.revision, i.created_by, i.created_at,
	(SELECT count(*) FROM messages m WHERE m.inbox_id = i.id AND m.status = 'waiting_approval'),
	(SELECT count(*) FROM messages m WHERE m.inbox_id = i.id AND m.status = 'held'),
	(SELECT count(*) FROM messages m WHERE m.inbox_id = i.id AND m.status = 'practice'),
	coalesce((SELECT m.created_at FROM messages m WHERE m.inbox_id = i.id ORDER BY m.seq DESC LIMIT 1), 0)
	FROM inboxes i `

// ListInboxes answers the inboxes, by address, from the first after an
// address; ids nil is every one, and text chooses those with it in the
// address or the name.
func ListInboxes(ctx context.Context, q Q, ids []string, text, after string, limit int) ([]Inbox, error) {
	where, args := "i.address > ?", []any{after}
	if ids != nil {
		where += " AND " + in("i.id", ids, &args)
	}
	if text != "" {
		where += ` AND (i.address LIKE ? ESCAPE '\' OR i.name LIKE ? ESCAPE '\')`
		args = append(args, like(text), like(text))
	}
	return all(ctx, q, scanInbox, inboxSelect+"WHERE "+where+" ORDER BY i.address LIMIT ?", append(args, limit)...)
}

// FindInboxes answers which of the addresses are inboxes, each with its
// id.
func FindInboxes(ctx context.Context, q Q, addresses []string) (map[string]string, error) {
	out := map[string]string{}
	if len(addresses) == 0 {
		return out, nil
	}
	var args []any
	_, err := all(ctx, q, func(s scanner) (_ struct{}, err error) {
		var id, address string
		err = s.Scan(&id, &address)
		out[address] = id
		return struct{}{}, err
	}, "SELECT id, address FROM inboxes WHERE "+in("address", addresses, &args), args...)
	return out, err
}

// GetInbox answers the inbox with an id or an address.
func GetInbox(ctx context.Context, q Q, ref string) (Inbox, error) {
	return one(ctx, q, scanInbox, inboxSelect+"WHERE i.id = ? OR i.address = lower(?)", ref, ref)
}

// WasInbox reports whether an address was an inbox that is deleted now.
func WasInbox(ctx context.Context, q Q, address string) (bool, error) {
	n, err := one(ctx, q, value[int], "SELECT count(*) FROM past_rules p WHERE p.address = ? AND NOT EXISTS (SELECT 1 FROM inboxes i WHERE i.address = p.address)", address)
	return n > 0, err
}

// InsertInbox adds an inbox.
func InsertInbox(ctx context.Context, q Q, i Inbox) error {
	_, err := exec(ctx, q, `INSERT INTO inboxes (id, address, domain, name, receive_policy, send_policy, approvals, trusted, daily_limit, practice, redactions, hold_warnings, outgoing, incoming, masked, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		i.ID, i.Address, i.Domain, i.Name, i.ReceivePolicy, i.SendPolicy, max(i.Approvals, 1), toJSON(i.Trusted), i.DailyLimit, i.Practice, toJSON(i.Redactions), i.HoldWarnings, toJSON(i.Outgoing), toJSON(i.Incoming), !i.Redactions.Empty(), i.CreatedBy, ms(i.CreatedAt))
	return err
}

// SaveInbox stores the name and the rules of an inbox. After a change of
// what it masks, RenewMasks has to follow.
func SaveInbox(ctx context.Context, q Q, i Inbox) error {
	return must(ctx, q, "UPDATE inboxes SET name = ?, receive_policy = ?, send_policy = ?, approvals = ?, trusted = ?, daily_limit = ?, practice = ?, redactions = ?, hold_warnings = ?, outgoing = ?, incoming = ?, revision = ? WHERE id = ?",
		i.Name, i.ReceivePolicy, i.SendPolicy, i.Approvals, toJSON(i.Trusted), i.DailyLimit, i.Practice, toJSON(i.Redactions), i.HoldWarnings, toJSON(i.Outgoing), toJSON(i.Incoming), i.Revision, i.ID)
}

// DeleteInbox removes an inbox that has no messages. Its rules stay under
// its address, so an agent cannot delete them with it.
func DeleteInbox(ctx context.Context, q Q, id string) error {
	if _, err := exec(ctx, q, `INSERT OR REPLACE INTO past_rules (address, receive_policy, send_policy, approvals, trusted, daily_limit, practice, redactions, hold_warnings, outgoing, incoming)
		SELECT address, receive_policy, send_policy, approvals, trusted, daily_limit, practice, redactions, hold_warnings, outgoing, incoming FROM inboxes WHERE id = ?`, id); err != nil {
		return err
	}
	return must(ctx, q, "DELETE FROM inboxes WHERE id = ?", id)
}

// PastRules gives an inbox the rules a deleted one had under the same
// address, and reports whether there were some.
func PastRules(ctx context.Context, q Q, i *Inbox) (bool, error) {
	_, err := one(ctx, q, func(s scanner) (_ struct{}, err error) {
		i.Outgoing = Outgoing{}
		err = s.Scan(&i.ReceivePolicy, &i.SendPolicy, &i.Approvals, asJSON[[]string]{&i.Trusted}, &i.DailyLimit, &i.Practice, asJSON[Redactions]{&i.Redactions}, &i.HoldWarnings, asJSON[Outgoing]{&i.Outgoing}, asJSON[Incoming]{&i.Incoming})
		i.Outgoing.Label.When = cmp.Or(i.Outgoing.Label.When, LabelOff)
		return struct{}{}, err
	}, "SELECT receive_policy, send_policy, approvals, trusted, daily_limit, practice, redactions, hold_warnings, outgoing, incoming FROM past_rules WHERE address = ?", i.Address)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func scanKey(s scanner) (k Key, err error) {
	err = s.Scan(&k.ID, &k.Name, &k.Hint, &k.Access, asJSON[[]string]{&k.Inboxes}, asJSON[Limits]{&k.Limits}, millis{&k.CreatedAt}, millis{&k.LastUsedAt})
	return k, err
}

const keySelect = "SELECT id, name, hint, access, inboxes, limits, created_at, last_used_at FROM api_keys "

// ListKeys answers the API keys, newest first.
func ListKeys(ctx context.Context, q Q) ([]Key, error) {
	return all(ctx, q, scanKey, keySelect+"ORDER BY created_at DESC, id DESC")
}

// InsertKey adds an API key by its hash.
func InsertKey(ctx context.Context, q Q, k Key, hash []byte) error {
	_, err := exec(ctx, q, "INSERT INTO api_keys (id, name, token_hash, hint, access, inboxes, limits, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		k.ID, k.Name, hash, k.Hint, k.Access, toJSON(k.Inboxes), toJSON(k.Limits), ms(k.CreatedAt))
	return err
}

// KeyByHash answers the API key with a hash.
func KeyByHash(ctx context.Context, q Q, hash []byte) (Key, error) {
	return one(ctx, q, scanKey, keySelect+"WHERE token_hash = ?", hash)
}

// GetKey answers the API key with an id.
func GetKey(ctx context.Context, q Q, id string) (Key, error) {
	return one(ctx, q, scanKey, keySelect+"WHERE id = ?", id)
}

// TouchKey records when a key was used.
func TouchKey(ctx context.Context, q Q, id string, now time.Time) error {
	_, err := exec(ctx, q, "UPDATE api_keys SET last_used_at = ? WHERE id = ?", ms(now), id)
	return err
}

// DeleteKey revokes an API key and answers its name.
func DeleteKey(ctx context.Context, q Q, id string) (string, error) {
	return one(ctx, q, value[string], "DELETE FROM api_keys WHERE id = ? RETURNING name", id)
}

// LogActivity adds a line to the audit log.
func LogActivity(ctx context.Context, q Q, a Activity) error {
	_, err := exec(ctx, q, "INSERT INTO activity (at, actor_kind, actor_name, action, subject, detail) VALUES (?, ?, ?, ?, ?, ?)",
		ms(a.At), a.ActorKind, a.ActorName, a.Action, a.Subject, a.Detail)
	return err
}

// ListActivity answers the audit log, newest first, from before seq (0 is
// the newest). With search, only the entries that have every word of it in
// who did it, the action, what it was done to or the detail, in any case of
// letters. A word with | in it is alternatives, and one of them is enough.
// It reads the first 16 words and the first 64 alternatives of each.
func ListActivity(ctx context.Context, q Q, search string, before int64, limit int) ([]Activity, error) {
	where, args := "(? = 0 OR seq < ?)", []any{before, before}
	for _, word := range first(strings.Fields(search), 16) {
		var either []string
		for _, one := range first(strings.Split(word, "|"), 64) {
			if one != "" {
				either = append(either, `(actor_kind || ' ' || actor_name || ' ' || action || ' ' || subject || ' ' || detail) LIKE ? ESCAPE '\'`)
				args = append(args, like(one))
			}
		}
		if len(either) > 0 {
			where += " AND (" + strings.Join(either, " OR ") + ")"
		}
	}
	return all(ctx, q, func(s scanner) (a Activity, err error) {
		err = s.Scan(&a.Seq, millis{&a.At}, &a.ActorKind, &a.ActorName, &a.Action, &a.Subject, &a.Detail)
		return a, err
	}, "SELECT seq, at, actor_kind, actor_name, action, subject, detail FROM activity WHERE "+where+" ORDER BY seq DESC LIMIT ?", append(args, limit)...)
}

func first(list []string, n int) []string {
	return list[:min(n, len(list))]
}

// Expire deletes what is past its use: sessions, links nobody used some
// time after their end, authorization codes that were never exchanged, spent
// refresh tokens after 60 days, idempotency keys, what counts for the daily
// limit and what an agent read after a day, mail that came back after a
// month, webhook deliveries after a week, also the ones that still wait for
// an endpoint that is off, and clients nobody allowed within a day.
func Expire(ctx context.Context, q Q, now time.Time) error {
	day := now.Add(-24 * time.Hour)
	for _, s := range []struct {
		query string
		at    time.Time
	}{
		{"DELETE FROM sessions WHERE expires_at < ?", now},
		{"DELETE FROM links WHERE expires_at < ?", now.Add(-KeptLinks)},
		{"DELETE FROM oauth_grants WHERE access_hash IS NULL AND code_expires_at < ?", now},
		{"DELETE FROM oauth_grants WHERE refresh_expires_at > 0 AND refresh_expires_at < ?", now},
		{"DELETE FROM oauth_clients WHERE created_at < ? AND id NOT IN (SELECT client_id FROM oauth_grants)", day},
		{"DELETE FROM oauth_spent WHERE at < ?", now.Add(-60 * 24 * time.Hour)},
		{"DELETE FROM idempotency WHERE created_at < ?", day},
		{"DELETE FROM sends WHERE at < ?", day},
		{"DELETE FROM tls_policies WHERE expires_at < ?", now},
		{"DELETE FROM actor_sends WHERE at < ?", day},
		{"DELETE FROM addressed WHERE gone = 1 AND at < ?", day},
		{"DELETE FROM exposures WHERE at < ?", day},
		{"DELETE FROM expectations WHERE until < ?", now},
		{"DELETE FROM returns WHERE at < ?", now.Add(-KeptReturns)},
		{"DELETE FROM webhook_deliveries WHERE state <> 'queued' AND created_at < ?", now.Add(-7 * 24 * time.Hour)},
		{"DELETE FROM webhook_deliveries WHERE state = 'queued' AND created_at < ? AND webhook_id IN (SELECT id FROM webhooks WHERE disabled_reason <> '')", now.Add(-KeptDeliveries)},
	} {
		if _, err := exec(ctx, q, s.query, ms(s.at)); err != nil {
			return err
		}
	}
	return nil
}
