package inbox

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/afluem/inbox/internal/id"
	"github.com/afluem/inbox/internal/store"
)

// Events a webhook receives.
const (
	EventReceived = "message.received"
	EventHeld     = "message.held"
	EventWaiting  = "message.waiting_approval"
	EventRejected = "message.rejected"
	EventSent     = "message.sent"
	EventFailed   = "message.failed"
	EventBounced  = "message.bounced"
	eventTest     = "webhook.test"
)

// Events lists them in the order a message meets them.
var Events = []string{EventReceived, EventHeld, EventWaiting, EventRejected, EventSent, EventFailed, EventBounced}

// Event is what a webhook receives.
type Event struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Data      any       `json:"data"`
}

// Notice is all an event says of a held message: an agent may read the
// webhook, and a person decides whether it reads the message.
type Notice struct {
	ID        string    `json:"id" doc:"The id of the message"`
	ThreadID  string    `json:"thread_id" doc:"The conversation it belongs to"`
	InboxID   string    `json:"inbox_id" doc:"The id of the inbox"`
	Inbox     string    `json:"inbox" doc:"The address of the inbox"`
	Status    string    `json:"status" enum:"held" doc:"held"`
	CreatedAt time.Time `json:"created_at" doc:"When it was received"`
	URL       string    `json:"url" doc:"Where a person reads it in the console and releases it"`
}

// emit queues an event about a stored message for every endpoint that
// asked for it. The event has the message as the inbox shows it to an
// agent. One for an endpoint that gets originals has both, and which of
// them leaves is decided at each try, by what the endpoint is then.
func (s *Service) emit(ctx context.Context, q store.Q, event string, m store.Message) error {
	hooks, err := store.EnabledWebhooks(ctx, q)
	if err != nil {
		return err
	}
	hooks = slices.DeleteFunc(hooks, func(h store.Webhook) bool {
		return !slices.Contains(h.Events, event) || (len(h.Inboxes) > 0 && !slices.Contains(h.Inboxes, m.InboxID))
	})
	if len(hooks) == 0 {
		return nil
	}
	if m, err = store.GetMessage(ctx, q, m.ID); err != nil {
		return err
	}
	Actor{}.apart(&m.Outside)
	safe := covered(withhold(m, ""))
	safe.Review = nil
	var shown, original any = s.View(safe), nil
	switch {
	case m.Status == store.Held:
		shown = Notice{m.ID, m.ThreadID, m.InboxID, m.Inbox, m.Status, m.CreatedAt, s.page(m)}
	case !m.Masks.Empty() || slices.ContainsFunc(safe.Links, func(l store.Link) bool { return l.Withheld }):
		original = s.View(m)
	}
	for _, h := range hooks {
		if !h.Originals {
			err = s.queue(ctx, q, h.ID, event, shown, nil)
		} else {
			err = s.queue(ctx, q, h.ID, event, shown, original)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) queue(ctx context.Context, q store.Q, webhook, event string, data, original any) error {
	now := s.Now().UTC()
	d := store.WebhookDelivery{ID: id.New("evt"), WebhookID: webhook, Event: event, Next: now, CreatedAt: now}
	b, err := json.Marshal(Event{event, now, data})
	if err != nil {
		return err
	}
	d.Payload = string(b)
	if original != nil {
		if b, err = json.Marshal(Event{event, now, original}); err != nil {
			return err
		}
		d.Original = string(b)
	}
	return store.InsertDelivery(ctx, q, d)
}

// WebhookSecret answers the signing secret of a webhook, derived from the
// key of the instance.
func (s *Service) WebhookSecret(webhook string) string {
	key, err := hkdf.Key(sha256.New, s.Key, nil, "webhook "+webhook, 32)
	if err != nil {
		panic("inbox: " + err.Error())
	}
	return "whsec_" + base64.StdEncoding.EncodeToString(key)
}

// Webhooks answers the endpoints that receive events.
func (s *Service) Webhooks(ctx context.Context, a Actor) ([]store.Webhook, error) {
	if err := a.everything(); err != nil {
		return nil, err
	}
	return store.ListWebhooks(ctx, s.DB.Read())
}

// NewWebhook is an endpoint to add. Without Events it receives all of
// them, and without Inboxes those of every inbox. With Originals it gets
// messages as they came, also of an inbox that masks parts of its mail.
type NewWebhook struct {
	URL       string
	Events    []string
	Inboxes   []string
	Originals bool
}

// readsAll answers an error for who may not say where the mail of the
// instance goes: a webhook gets the words of each message, which a key that
// reads less would have from it.
func (a Actor) readsAll() error {
	if err := a.everything(); err != nil {
		return err
	}
	if notShown[a.reads] != nil {
		return refuse(http.StatusForbidden, "reads_less", "%s reads only a part of each message, and a webhook gets all of it, so a person sets it up in the console", a.Name)
	}
	return nil
}

// CreateWebhook adds an endpoint. Only a person lets one have originals.
func (s *Service) CreateWebhook(ctx context.Context, a Actor, n NewWebhook) (store.Webhook, error) {
	w := store.Webhook{ID: id.New("whk"), URL: strings.TrimSpace(n.URL), Events: n.Events, Originals: n.Originals, CreatedAt: s.Now()}
	if err := a.readsAll(); err != nil {
		return w, err
	}
	if n.Originals {
		if err := a.RequireRole(store.RoleAdmin); err != nil {
			return w, err
		}
	}
	if len(n.Events) == 0 {
		w.Events = Events
	}
	if err := s.checkWebhook(w); err != nil {
		return w, err
	}
	var err error
	if w.Inboxes, err = s.inboxIDs(ctx, a, n.Inboxes); err != nil {
		return w, err
	}
	err = s.open(ctx, a, func(q store.Q) error {
		if err := store.InsertWebhook(ctx, q, w); err != nil {
			return err
		}
		return s.log(ctx, q, a, "webhook.created", w.URL, describeWebhook(w))
	})
	return w, err
}

func describeWebhook(w store.Webhook) string {
	events := strings.Join(w.Events, ", ")
	if w.Originals {
		return events + "; gets originals"
	}
	return events
}

// Webhook answers one endpoint.
func (s *Service) Webhook(ctx context.Context, a Actor, ref string) (store.Webhook, error) {
	list, err := s.Webhooks(ctx, a)
	if err != nil {
		return store.Webhook{}, err
	}
	i := slices.IndexFunc(list, func(w store.Webhook) bool { return w.ID == ref })
	if i < 0 {
		return store.Webhook{}, missing("webhook")
	}
	return list[i], nil
}

// WebhookChanges are the changes to an endpoint; a nil field keeps its
// value.
type WebhookChanges struct {
	URL       *string
	Events    *[]string
	Inboxes   *[]string
	Originals *bool
	Enabled   *bool
}

// UpdateWebhook changes an endpoint, which keeps its signing secret. Only
// a person says whether it gets originals, and where the originals of
// which inboxes go.
func (s *Service) UpdateWebhook(ctx context.Context, a Actor, ref string, c WebhookChanges) (store.Webhook, error) {
	if err := a.readsAll(); err != nil {
		return store.Webhook{}, err
	}
	w, err := s.Webhook(ctx, a, ref)
	if err != nil {
		return w, err
	}
	if (c.Originals != nil && *c.Originals != w.Originals) || (w.Originals && (c.URL != nil || c.Inboxes != nil)) {
		if err := a.RequireRole(store.RoleAdmin); err != nil {
			return w, err
		}
	}
	before := w
	if c.Originals != nil {
		w.Originals = *c.Originals
	}
	if c.URL != nil {
		w.URL = strings.TrimSpace(*c.URL)
	}
	if c.Events != nil {
		w.Events = *c.Events
	}
	if err := s.checkWebhook(w); err != nil {
		return w, err
	}
	if c.Inboxes != nil {
		if w.Inboxes, err = s.inboxIDs(ctx, a, *c.Inboxes); err != nil {
			return w, err
		}
	}
	off := w.DisabledReason != ""
	if c.Enabled != nil && *c.Enabled == off {
		w.DisabledReason, w.DisabledError, w.DisabledTries, w.DisabledAt, w.Waiting = "", "", 0, time.Time{}, 0
		if !off {
			w.DisabledReason, w.DisabledAt = "Turned off", s.Now()
		}
	}
	write := s.write
	if w.URL != before.URL || !slices.Equal(w.Inboxes, before.Inboxes) || (w.Originals && !before.Originals) {
		write = s.open
	}
	err = write(ctx, a, func(q store.Q) error {
		if err := store.SaveWebhook(ctx, q, w); err != nil {
			_, err := found(0, err, "webhook")
			return err
		}
		if off && w.DisabledReason == "" {
			if err := store.EnableWebhook(ctx, q, w.ID, s.Now()); err != nil {
				return err
			}
		}
		return s.log(ctx, q, a, "webhook.changed", w.URL, describeWebhook(w))
	})
	wake(s.Hooks)
	return w, err
}

func (s *Service) checkWebhook(w store.Webhook) error {
	if err := s.checkURL(w.URL); err != nil {
		return err
	}
	if len(w.Events) == 0 {
		return invalid("events: name at least one")
	}
	for _, e := range w.Events {
		if !slices.Contains(Events, e) {
			return invalid("events: %q is not one of %s", e, strings.Join(Events, ", "))
		}
	}
	return nil
}

func (s *Service) checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(raw) > 2000 {
		return invalid("url: use an address such as https://app.example.com/hooks/inbox")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !s.Config.PrivateWebhooks) {
		return invalid("url: use https")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !Reachable(ip, s.Config.PrivateWebhooks) {
		return invalid("url: %s is a private address; INBOX_WEBHOOK_PRIVATE_NETWORKS=true allows those", ip)
	}
	return nil
}

func prefixes(list ...string) (out []netip.Prefix) {
	for _, p := range list {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

func within(ip netip.Addr, list []netip.Prefix) bool {
	return slices.ContainsFunc(list, func(p netip.Prefix) bool { return p.Contains(ip) })
}

var (
	never   = prefixes("0.0.0.0/8", "240.0.0.0/4", "fd00:ec2::254/128", "::/96", "2001::/32")
	inside  = prefixes("100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "64:ff9b:1::/48", "fec0::/10")
	wrapped = map[netip.Prefix]int{netip.MustParsePrefix("64:ff9b::/96"): 12, netip.MustParsePrefix("2002::/16"): 2}
)

// Reachable reports whether a webhook may go to an address. Link-local
// addresses, where clouds serve credentials, never qualify. An IPv6
// address that carries an IPv4 one (NAT64, 6to4) counts as that one.
func Reachable(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap().WithZone("")
	for p, at := range wrapped {
		if p.Contains(ip) {
			b := ip.As16()
			ip = netip.AddrFrom4([4]byte(b[at : at+4]))
		}
	}
	if !ip.IsValid() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || within(ip, inside) {
		return allowPrivate && ip != netip.MustParseAddr("fd00:ec2::254")
	}
	return !within(ip, never)
}

func (s *Service) inboxIDs(ctx context.Context, a Actor, refs []string) ([]string, error) {
	ids := []string{}
	for _, ref := range refs {
		i, err := s.Inbox(ctx, a, ref)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, i.ID) {
			ids = append(ids, i.ID)
		}
	}
	return ids, nil
}

// StopWebhook turns off an endpoint that keeps failing, in the write that
// stores its last try, and logs it. tries is how many times the event it
// stops on was tried. The events it has not received wait
// for a person to turn it on, for store.KeptDeliveries.
func (s *Service) StopWebhook(ctx context.Context, q store.Q, w store.Webhook, reason, lastError string, tries int) error {
	err := store.DisableWebhook(ctx, q, w.ID, reason, lastError, tries, s.Now())
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.log(ctx, q, Actor{Kind: System, Name: "instance"}, "webhook.stopped", w.URL, reason+": "+lastError)
}

// TestWebhook queues a test event and enables the endpoint again, which
// sends the events that waited for it.
func (s *Service) TestWebhook(ctx context.Context, a Actor, ref string) error {
	if err := a.readsAll(); err != nil {
		return err
	}
	err := s.write(ctx, a, func(q store.Q) error {
		w, err := store.GetWebhook(ctx, q, ref)
		if err != nil {
			_, err := found(0, err, "webhook")
			return err
		}
		if w.DisabledReason != "" {
			if err := store.EnableWebhook(ctx, q, ref, s.Now()); err != nil {
				return err
			}
		}
		return s.queue(ctx, q, ref, eventTest, map[string]string{"webhook_id": ref}, nil)
	})
	wake(s.Hooks)
	return err
}

// DeleteWebhook removes an endpoint.
func (s *Service) DeleteWebhook(ctx context.Context, a Actor, ref string) error {
	if err := a.everything(); err != nil {
		return err
	}
	return s.write(ctx, a, func(q store.Q) error {
		w, err := store.GetWebhook(ctx, q, ref)
		if err != nil {
			_, err := found(0, err, "webhook")
			return err
		}
		if err := store.DeleteWebhook(ctx, q, ref); err != nil {
			return err
		}
		return s.log(ctx, q, a, "webhook.deleted", w.URL, "")
	})
}

// Activity answers the audit log, and with search only the entries that
// store.ListActivity finds for it.
func (s *Service) Activity(ctx context.Context, a Actor, search string, before int64, limit int) ([]store.Activity, error) {
	if err := a.RequireRole(store.RoleAdmin); err != nil {
		return nil, err
	}
	return store.ListActivity(ctx, s.DB.Read(), search, before, limit)
}

var errUnauthorized = &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Detail: "send a valid API key as Authorization: Bearer, or log in"}
