package store

import (
	"context"
	"slices"
	"time"
)

const (
	webhookColumns = "SELECT id, url, events, inboxes, originals, disabled_reason, disabled_error, disabled_tries, disabled_at, created_at, "
	webhookSelect  = webhookColumns + "0 FROM webhooks "
	webhookList    = webhookColumns + `(SELECT COUNT(*) FROM webhook_deliveries d WHERE webhooks.disabled_reason <> '' AND d.webhook_id = webhooks.id AND d.state = 'queued')
		FROM webhooks ORDER BY created_at, id`
)

// KeptDeliveries is how long the events of an endpoint that is off wait
// for it to be turned on.
const KeptDeliveries = 7 * 24 * time.Hour

func scanWebhook(s scanner) (w Webhook, err error) {
	err = s.Scan(&w.ID, &w.URL, asJSON[[]string]{&w.Events}, asJSON[[]string]{&w.Inboxes}, &w.Originals, &w.DisabledReason, &w.DisabledError, &w.DisabledTries, millis{&w.DisabledAt}, millis{&w.CreatedAt}, &w.Waiting)
	return w, err
}

const deliverySelect = "SELECT id, webhook_id, event, payload, original, state, attempts, next_attempt_at, response_code, error, created_at FROM webhook_deliveries "

func scanDelivery(s scanner) (d WebhookDelivery, err error) {
	err = s.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Original, &d.State, &d.Attempts, millis{&d.Next}, &d.ResponseCode, &d.Error, millis{&d.CreatedAt})
	return d, err
}

// ListWebhooks answers the endpoints, oldest first, each with its last
// delivery and, when it is off, how many events wait for it.
func ListWebhooks(ctx context.Context, q Q) ([]Webhook, error) {
	hooks, err := all(ctx, q, scanWebhook, webhookList)
	if err != nil {
		return nil, err
	}
	last, err := all(ctx, q, scanDelivery, deliverySelect+`WHERE id IN
		(SELECT (SELECT d.id FROM webhook_deliveries d WHERE d.webhook_id = w.id ORDER BY d.created_at DESC, d.id DESC LIMIT 1) FROM webhooks w)`)
	if err != nil {
		return nil, err
	}
	for i := range hooks {
		if at := slices.IndexFunc(last, func(d WebhookDelivery) bool { return d.WebhookID == hooks[i].ID }); at >= 0 {
			hooks[i].Last = &last[at]
		}
	}
	return hooks, nil
}

// EnabledWebhooks answers the endpoints that are not disabled.
func EnabledWebhooks(ctx context.Context, q Q) ([]Webhook, error) {
	return all(ctx, q, scanWebhook, webhookSelect+"WHERE disabled_reason = ''")
}

// GetWebhook answers one endpoint.
func GetWebhook(ctx context.Context, q Q, id string) (Webhook, error) {
	return one(ctx, q, scanWebhook, webhookSelect+"WHERE id = ?", id)
}

// InsertWebhook adds an endpoint.
func InsertWebhook(ctx context.Context, q Q, w Webhook) error {
	_, err := exec(ctx, q, "INSERT INTO webhooks (id, url, events, inboxes, originals, created_at) VALUES (?, ?, ?, ?, ?, ?)", w.ID, w.URL, toJSON(w.Events), toJSON(w.Inboxes), w.Originals, ms(w.CreatedAt))
	return err
}

// SaveWebhook stores the address, the events and the inboxes of an
// endpoint, whether it gets originals and whether it is disabled.
func SaveWebhook(ctx context.Context, q Q, w Webhook) error {
	return must(ctx, q, "UPDATE webhooks SET url = ?, events = ?, inboxes = ?, originals = ?, disabled_reason = ?, disabled_error = ?, disabled_tries = ?, disabled_at = ? WHERE id = ?",
		w.URL, toJSON(w.Events), toJSON(w.Inboxes), w.Originals, w.DisabledReason, w.DisabledError, w.DisabledTries, ms(w.DisabledAt), w.ID)
}

// DisableWebhook turns off an endpoint that is on, with the reason, the
// error of the last try, how many times the event it stops on was tried
// and the time. ErrNotFound means that it is off
// already, or gone.
func DisableWebhook(ctx context.Context, q Q, id, reason, lastError string, tries int, at time.Time) error {
	return must(ctx, q, "UPDATE webhooks SET disabled_reason = ?, disabled_error = ?, disabled_tries = ?, disabled_at = ? WHERE id = ? AND disabled_reason = ''", reason, lastError, tries, ms(at), id)
}

// EnableWebhook turns an endpoint on and makes the events that waited for
// it due now, from their first try.
func EnableWebhook(ctx context.Context, q Q, id string, now time.Time) error {
	if err := must(ctx, q, "UPDATE webhooks SET disabled_reason = '', disabled_error = '', disabled_tries = 0, disabled_at = 0 WHERE id = ?", id); err != nil {
		return err
	}
	_, err := exec(ctx, q, "UPDATE webhook_deliveries SET attempts = 0, next_attempt_at = ? WHERE webhook_id = ? AND state = 'queued'", ms(now), id)
	return err
}

// DeleteWebhook removes an endpoint and its deliveries.
func DeleteWebhook(ctx context.Context, q Q, id string) error {
	return must(ctx, q, "DELETE FROM webhooks WHERE id = ?", id)
}

// InsertDelivery queues an event for an endpoint.
func InsertDelivery(ctx context.Context, q Q, d WebhookDelivery) error {
	_, err := exec(ctx, q, "INSERT INTO webhook_deliveries (id, webhook_id, event, payload, original, state, next_attempt_at, created_at) VALUES (?, ?, ?, ?, ?, 'queued', ?, ?)",
		d.ID, d.WebhookID, d.Event, d.Payload, d.Original, ms(d.Next), ms(d.CreatedAt))
	return err
}

// DueDeliveries answers up to n queued deliveries that are due of every
// endpoint that is not disabled, the oldest first.
func DueDeliveries(ctx context.Context, q Q, now time.Time, n int) ([]WebhookDelivery, error) {
	return all(ctx, q, scanDelivery, deliverySelect+`WHERE id IN (
		SELECT d.id FROM webhooks w JOIN webhook_deliveries d ON d.id IN
			(SELECT id FROM webhook_deliveries WHERE webhook_id = w.id AND state = 'queued' AND next_attempt_at <= ? ORDER BY next_attempt_at LIMIT ?)
		WHERE w.disabled_reason = '') ORDER BY next_attempt_at`, ms(now), n)
}

// SaveDelivery stores the result of a try.
func SaveDelivery(ctx context.Context, q Q, d WebhookDelivery) error {
	_, err := exec(ctx, q, "UPDATE webhook_deliveries SET state = ?, attempts = ?, next_attempt_at = ?, response_code = ?, error = ? WHERE id = ?",
		d.State, d.Attempts, ms(d.Next), d.ResponseCode, d.Error, d.ID)
	return err
}

func scanClient(s scanner) (c Client, err error) {
	err = s.Scan(&c.ID, &c.Name, asJSON[[]string]{&c.RedirectURIs})
	return c, err
}

// GetClient answers an OAuth client.
func GetClient(ctx context.Context, q Q, id string) (Client, error) {
	return one(ctx, q, scanClient, "SELECT id, name, redirect_uris FROM oauth_clients WHERE id = ?", id)
}

// DropUnusedClients deletes the clients nobody connected except the n
// newest.
func DropUnusedClients(ctx context.Context, q Q, n int) error {
	_, err := exec(ctx, q, `DELETE FROM oauth_clients WHERE id IN
		(SELECT id FROM oauth_clients WHERE id NOT IN (SELECT client_id FROM oauth_grants) ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET ?)`, n)
	return err
}

// InsertClient registers an OAuth client.
func InsertClient(ctx context.Context, q Q, c Client, now time.Time) error {
	_, err := exec(ctx, q, "INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)", c.ID, c.Name, toJSON(c.RedirectURIs), ms(now))
	return err
}

const grantSelect = `SELECT g.id, g.client_id, c.name, g.access, g.inboxes, g.limits, g.redirect_uri, g.challenge, g.code_expires_at, g.access_expires_at, g.refresh_expires_at, g.created_at, g.last_used_at
	FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id `

func scanGrant(s scanner) (g Grant, err error) {
	err = s.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Access, asJSON[[]string]{&g.Inboxes}, asJSON[Limits]{&g.Limits}, &g.RedirectURI, &g.Challenge,
		millis{&g.CodeExpiresAt}, millis{&g.AccessExpiresAt}, millis{&g.RefreshExpiresAt}, millis{&g.CreatedAt}, millis{&g.LastUsedAt})
	return g, err
}

// InsertGrant stores what a person allowed, waiting for its code.
func InsertGrant(ctx context.Context, q Q, g Grant, codeHash []byte) error {
	_, err := exec(ctx, q, `INSERT INTO oauth_grants (id, client_id, access, inboxes, limits, code_hash, redirect_uri, challenge, code_expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, g.ID, g.ClientID, g.Access, toJSON(g.Inboxes), toJSON(g.Limits), codeHash, g.RedirectURI, g.Challenge, ms(g.CodeExpiresAt), ms(g.CreatedAt))
	return err
}

// GrantByCode answers the grant of an authorization code.
func GrantByCode(ctx context.Context, q Q, hash []byte) (Grant, error) {
	return one(ctx, q, scanGrant, grantSelect+"WHERE g.code_hash = ?", hash)
}

// GrantByAccess answers the grant of an access token.
func GrantByAccess(ctx context.Context, q Q, hash []byte) (Grant, error) {
	return one(ctx, q, scanGrant, grantSelect+"WHERE g.access_hash = ?", hash)
}

// GrantByRefresh answers the grant of its current refresh token.
func GrantByRefresh(ctx context.Context, q Q, hash []byte) (Grant, error) {
	return one(ctx, q, scanGrant, grantSelect+"WHERE g.refresh_hash = ?", hash)
}

// GrantBySpentRefresh answers the grant a replaced refresh token belonged
// to: someone kept a copy of it.
func GrantBySpentRefresh(ctx context.Context, q Q, hash []byte) (Grant, error) {
	return one(ctx, q, scanGrant, grantSelect+"WHERE g.id = (SELECT grant_id FROM oauth_spent WHERE refresh_hash = ?)", hash)
}

// GetGrant answers the grant with an id.
func GetGrant(ctx context.Context, q Q, id string) (Grant, error) {
	return one(ctx, q, scanGrant, grantSelect+"WHERE g.id = ?", id)
}

// SaveTokens stores new tokens of a grant. The code and every refresh
// token before stay, spent, so their second use is seen.
func SaveTokens(ctx context.Context, q Q, id string, access, refresh []byte, accessUntil, refreshUntil, now time.Time) error {
	if _, err := exec(ctx, q, "INSERT INTO oauth_spent (refresh_hash, grant_id, at) SELECT refresh_hash, id, ? FROM oauth_grants WHERE id = ? AND refresh_hash IS NOT NULL", ms(now), id); err != nil {
		return err
	}
	return must(ctx, q, "UPDATE oauth_grants SET access_hash = ?, refresh_hash = ?, access_expires_at = ?, refresh_expires_at = ? WHERE id = ?",
		access, refresh, ms(accessUntil), ms(refreshUntil), id)
}

// TouchGrant records when a connected agent was active.
func TouchGrant(ctx context.Context, q Q, id string, now time.Time) error {
	_, err := exec(ctx, q, "UPDATE oauth_grants SET last_used_at = ? WHERE id = ?", ms(now), id)
	return err
}

// ListGrants answers the connected agents, newest first.
func ListGrants(ctx context.Context, q Q) ([]Grant, error) {
	return all(ctx, q, scanGrant, grantSelect+"WHERE g.access_hash IS NOT NULL ORDER BY g.created_at DESC, g.id DESC")
}

// DeleteGrant disconnects an agent and answers its name.
func DeleteGrant(ctx context.Context, q Q, id string) (string, error) {
	g, err := GetGrant(ctx, q, id)
	if err != nil {
		return "", err
	}
	return g.ClientName, must(ctx, q, "DELETE FROM oauth_grants WHERE id = ?", id)
}
