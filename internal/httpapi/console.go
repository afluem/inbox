package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// Webhook is an endpoint that receives events.
type Webhook struct {
	ID             string           `json:"id" doc:"The id of the webhook"`
	URL            string           `json:"url" doc:"Where events go"`
	Events         []string         `json:"events" doc:"The events it receives"`
	Inboxes        []string         `json:"inboxes" doc:"The ids of its inboxes; empty is every inbox"`
	Originals      bool             `json:"originals" doc:"It gets messages as they came. Without it, it gets them as the inbox shows them to agents, with what the inbox masks left out"`
	Status         string           `json:"status" enum:"on,off,stopped" doc:"on; off when a person turned it off; stopped when the instance turned it off because it kept failing"`
	DisabledReason string           `json:"disabled_reason,omitempty" doc:"Why it receives nothing now. Enabling it or a test event starts it again"`
	DisabledAt     *time.Time       `json:"disabled_at,omitempty" doc:"When it was turned off"`
	LastError      string           `json:"last_error,omitempty" doc:"What the last try met before the instance turned it off"`
	FailedTries    int              `json:"failed_tries,omitempty" doc:"How many times the instance tried the event it stopped on, each of which failed"`
	WaitingEvents  int              `json:"waiting_events,omitempty" doc:"How many events from before it was turned off wait for it. They go out when it is turned on, and are dropped 7 days after they happened"`
	LastDelivery   *WebhookDelivery `json:"last_delivery,omitempty" doc:"The last event sent to it"`
	CreatedAt      time.Time        `json:"created_at" doc:"When it was created"`
}

// WebhookDelivery is the result of sending an event.
type WebhookDelivery struct {
	Event        string    `json:"event" doc:"The event"`
	State        string    `json:"state" enum:"queued,delivered,failed" doc:"queued tries again on a schedule, or waits for a webhook that is off"`
	Attempts     int       `json:"attempts" doc:"How many times it was tried"`
	ResponseCode int       `json:"response_code,omitempty" doc:"What the endpoint answered"`
	Error        string    `json:"error,omitempty" doc:"Why the last try failed"`
	CreatedAt    time.Time `json:"created_at" doc:"When the event happened"`
}

func webhookView(w store.Webhook) Webhook {
	v := Webhook{ID: w.ID, URL: w.URL, Events: w.Events, Inboxes: w.Inboxes, Originals: w.Originals, Status: "on", DisabledReason: w.DisabledReason, DisabledAt: used(w.DisabledAt), LastError: w.DisabledError, FailedTries: w.DisabledTries, WaitingEvents: w.Waiting, CreatedAt: w.CreatedAt}
	if w.DisabledReason != "" {
		v.Status = map[bool]string{false: "off", true: "stopped"}[w.DisabledError != ""]
	}
	if d := w.Last; d != nil {
		v.LastDelivery = &WebhookDelivery{Event: d.Event, State: d.State, Attempts: d.Attempts, ResponseCode: d.ResponseCode, Error: d.Error, CreatedAt: d.CreatedAt}
	}
	return v
}

// WebhookList is every webhook.
type WebhookList struct {
	Data []Webhook `json:"data" doc:"The webhooks, oldest first"`
}

// NewWebhook is a webhook to create.
type NewWebhook struct {
	URL       string   `json:"url" example:"https://app.example.com/hooks/inbox" doc:"An https address"`
	Events    []string `json:"events,omitempty" enum:"message.received,message.held,message.waiting_approval,message.rejected,message.sent,message.failed,message.bounced" doc:"The events to receive; without it, all"`
	Inboxes   []string `json:"inboxes,omitempty" doc:"The ids or addresses of the inboxes; without it, all"`
	Originals bool     `json:"originals,omitempty" doc:"Send messages as they came, also of inboxes that mask parts of their mail. Only a person signed in to the console may ask for it"`
}

// WebhookChanges are the fields of a webhook to change.
type WebhookChanges struct {
	URL       *string   `json:"url,omitempty" doc:"An https address"`
	Events    *[]string `json:"events,omitempty" enum:"message.received,message.held,message.waiting_approval,message.rejected,message.sent,message.failed,message.bounced" doc:"The events to receive, replacing the list"`
	Inboxes   *[]string `json:"inboxes,omitempty" doc:"The ids or addresses of the inboxes, replacing the list; empty is every inbox"`
	Originals *bool     `json:"originals,omitempty" doc:"Whether it gets messages as they came. Only a person signed in to the console changes it, and also the url and the inboxes of a webhook that has it. Events that wait follow it"`
	Enabled   *bool     `json:"enabled,omitempty" doc:"Whether it receives events"`
}

// CreatedWebhook is a new webhook with its signing secret.
type CreatedWebhook struct {
	Webhook
	Secret string `json:"secret" doc:"The Standard Webhooks signing secret, shown once"`
}

func (s *server) webhooks(api huma.API) {
	add(s, api, route{"GET", "/v1/webhooks", "listWebhooks", store.AccessManage, tagWebhooks, "List webhooks", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[WebhookList], error) {
		list, err := s.Webhooks(ctx, a)
		return answer(WebhookList{views(list, webhookView)}, err)
	})
	add(s, api, route{"POST", "/v1/webhooks", "createWebhook", store.AccessManage, tagWebhooks, "Create a webhook", 201, 0, nil}, func(ctx context.Context, a inbox.Actor, r *in[NewWebhook]) (*out[CreatedWebhook], error) {
		w, err := s.CreateWebhook(ctx, a, inbox.NewWebhook(r.Body))
		if err != nil {
			return nil, err
		}
		return answer(CreatedWebhook{webhookView(w), s.WebhookSecret(w.ID)}, nil)
	})
	add(s, api, route{"GET", "/v1/webhooks/{id}", "getWebhook", store.AccessManage, tagWebhooks, "Get a webhook", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*out[Webhook], error) {
		w, err := s.Webhook(ctx, a, r.ID)
		return answer(webhookView(w), err)
	})
	add(s, api, route{"PATCH", "/v1/webhooks/{id}", "updateWebhook", store.AccessManage, tagWebhooks, "Change a webhook, which keeps its signing secret", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body WebhookChanges
	}) (*out[Webhook], error) {
		w, err := s.UpdateWebhook(ctx, a, r.ID, inbox.WebhookChanges(r.Body))
		return answer(webhookView(w), err)
	})
	add(s, api, route{"POST", "/v1/webhooks/{id}/test", "testWebhook", store.AccessManage, tagWebhooks, "Send a test event and enable a webhook again", 202, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.TestWebhook(ctx, a, r.ID)
	})
	add(s, api, route{"DELETE", "/v1/webhooks/{id}", "deleteWebhook", store.AccessManage, tagWebhooks, "Delete a webhook", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.DeleteWebhook(ctx, a, r.ID)
	})
}

// State is what the console needs before anyone logs in.
type State struct {
	SetupRequired bool `json:"setup_required" doc:"Nobody has an account yet"`
}

// Credentials log a person in.
type Credentials struct {
	Email    string `json:"email" doc:"The email address of the account"`
	Password string `json:"password" doc:"Its password"`
}

// FirstAccount creates the first account, of an administrator.
type FirstAccount struct {
	Code     string `json:"code" doc:"The setup code in the log of the instance"`
	Email    string `json:"email" doc:"The email address to log in with"`
	Password string `json:"password" doc:"At least 12 characters"`
}

// Instance is the instance as its console shows it.
type Instance struct {
	Email             string `json:"email" doc:"Who is logged in"`
	Role              string `json:"role" enum:"reader,approver,admin" doc:"What the person who is logged in may do"`
	Version           string `json:"version" doc:"The version that runs"`
	Hostname          string `json:"hostname" doc:"The domain of new inboxes"`
	PublicURL         string `json:"public_url" doc:"Where the instance is reached"`
	DocsURL           string `json:"docs_url" required:"false" example:"https://github.com/afluem/inbox/blob/v0.11.0/docs" doc:"Where the documentation of the version that runs is; a page is this, a slash and its name, such as agents.md"`
	Local             bool   `json:"local" doc:"The instance has no hostname, so the internet cannot send to it"`
	Sending           string `json:"sending" enum:"off,relay,direct" doc:"How mail leaves the instance"`
	Relay             string `json:"relay,omitempty" doc:"The SMTP server that sends its mail, for administrators"`
	WaitingApproval   int    `json:"waiting_approval" doc:"How many messages wait for approval in the inboxes the person sees"`
	WaitingForYou     int    `json:"waiting_for_you" required:"false" doc:"How many of the messages that wait for approval in those inboxes the person has not approved yet. A message they approved, which waits for a second person, counts in waiting_approval and not here"`
	Held              int    `json:"held" doc:"How many messages are held in those inboxes"`
	DefaultSendPolicy string `json:"default_send_policy" enum:"approval,replies,anyone" doc:"The send policy of new inboxes"`
	NoticeAddress     string `json:"notice_address,omitempty" doc:"For an administrator: where the instance writes when a message starts to wait for approval or is held, at most once per inbox every 10 minutes. A notice that fails for a reason that may pass is tried again for up to 24 hours"`
	PasskeysRequired  bool   `json:"passkeys_required" doc:"The instance asks everyone for a passkey. A person without one gets add_passkey from everything but their own account"`
}

// Domain is a domain the instance receives mail for.
type Domain struct {
	Name      string        `json:"name" doc:"The domain"`
	Inboxes   int           `json:"inboxes" doc:"How many inboxes it has"`
	Main      bool          `json:"main" doc:"It is the hostname of the instance"`
	Status    string        `json:"status" enum:"ok,warn,fail,unknown" doc:"The worst status of its records"`
	Records   []store.Check `json:"records" doc:"Its DNS records"`
	CheckedAt *time.Time    `json:"checked_at,omitempty" doc:"When DNS was asked. The instance asks again every day for a domain with inboxes"`
	Signing   *Signing      `json:"signing,omitempty" doc:"The DKIM keys of its mail, when the instance delivers mail itself"`
}

// Signing is which DKIM keys a domain has.
type Signing struct {
	Selector string       `json:"selector" doc:"The selector of the key that signs"`
	Next     *NextKey     `json:"next,omitempty" doc:"A new key. It signs once DNS answers its record, and until then the one before it does"`
	Old      []RetiredKey `json:"old,omitempty" doc:"The keys that no longer sign and still have a record in DNS"`
}

// NextKey is a DKIM key whose record is not in DNS yet.
type NextKey struct {
	Selector  string    `json:"selector" doc:"Its selector, with the date it was made"`
	Host      string    `json:"host" doc:"The type and host of the record to publish"`
	Value     string    `json:"value" doc:"The value to publish"`
	CreatedAt time.Time `json:"created_at" doc:"When it was made"`
}

// RetiredKey is a DKIM key that no longer signs.
type RetiredKey struct {
	Selector    string    `json:"selector" doc:"Its selector"`
	Host        string    `json:"host" doc:"The type and host of its record"`
	RemovableAt time.Time `json:"removable_at" doc:"When the record may go: 7 days after the key stopped signing, since mail it signed is still checked until then"`
}

func signingView(k *inbox.DomainKeys) *Signing {
	if k == nil {
		return nil
	}
	v := &Signing{Selector: k.Selector}
	if n := k.Next; n != nil {
		v.Next = &NextKey{Selector: n.Selector, Host: n.Host, Value: n.Record, CreatedAt: n.MadeAt}
	}
	for _, o := range k.Old {
		v.Old = append(v.Old, RetiredKey(o))
	}
	return v
}

func (s *server) domainView(d store.Domain) Domain {
	v := Domain{Name: d.Name, Inboxes: d.Inboxes, Main: d.Name == s.Config.Hostname, Status: "unknown", Records: d.Checks, Signing: signingView(s.SigningKeys(d))}
	if d.CheckedAt.IsZero() {
		return v
	}
	v.CheckedAt, v.Status = &d.CheckedAt, "ok"
	for _, c := range d.Checks {
		if c.Status == "fail" || (c.Status == "warn" && v.Status == "ok") {
			v.Status = c.Status
		}
	}
	return v
}

// DomainList is every domain.
type DomainList struct {
	Data []Domain `json:"data" doc:"The domains, by name"`
}

// NewDomain is a domain to add.
type NewDomain struct {
	Name string `json:"name" example:"agents.example.com" doc:"The domain, best a subdomain that receives no other mail"`
}

// Key is an API key without its secret.
type Key struct {
	ID         string       `json:"id" doc:"The id of the key"`
	Name       string       `json:"name" doc:"What it is for"`
	Hint       string       `json:"hint" doc:"Its last four characters"`
	Access     string       `json:"access" enum:"read,send,manage,ingest,returns" doc:"What it may do. send includes read, and manage includes both. ingest only hands in mail, and returns only reports mail that came back"`
	Inboxes    []string     `json:"inboxes" doc:"The ids of its inboxes; empty is every inbox"`
	Limits     store.Limits `json:"limits" doc:"What it may write without a person, whatever the rules of the inbox allow"`
	Usage      Usage        `json:"usage" doc:"What it wrote in the last 24 hours"`
	CreatedAt  time.Time    `json:"created_at" doc:"When it was created"`
	LastUsedAt *time.Time   `json:"last_used_at,omitempty" doc:"When it was last used"`
}

func used(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func keyView(k store.Key, u store.Usage) Key {
	return Key{k.ID, k.Name, k.Hint, k.Access, k.Inboxes, k.Limits, usageView(u), k.CreatedAt, used(k.LastUsedAt)}
}

// KeyList is every API key.
type KeyList struct {
	Data []Key `json:"data" doc:"The keys, newest first"`
}

// NewKey is an API key to create.
type NewKey struct {
	Name    string       `json:"name" minLength:"1" maxLength:"100" example:"Production" doc:"What it is for"`
	Access  string       `json:"access" enum:"read,send,manage,ingest,returns" doc:"What it may do"`
	Inboxes []string     `json:"inboxes,omitempty" doc:"The ids or addresses of its inboxes; without it, all"`
	Limits  store.Limits `json:"limits,omitempty" doc:"What it may write without a person; without it, what the rules of each inbox allow"`
}

// CreatedKey is a new API key with its secret.
type CreatedKey struct {
	Key
	Secret string `json:"secret" doc:"The API key itself, which a program sends as Authorization: Bearer. It comes here once, and nothing shows it again"`
}

// ConnectedAgent is an MCP client a person connected.
type ConnectedAgent struct {
	ID         string       `json:"id" doc:"The id of the connection"`
	Name       string       `json:"name" doc:"The name the client gave"`
	Access     string       `json:"access" enum:"read,send,manage" doc:"What it may do"`
	Inboxes    []string     `json:"inboxes" doc:"The ids of its inboxes; empty is every inbox"`
	Limits     store.Limits `json:"limits" doc:"What it may write without a person, whatever the rules of the inbox allow"`
	Usage      Usage        `json:"usage" doc:"What it wrote in the last 24 hours"`
	CreatedAt  time.Time    `json:"created_at" doc:"When it was connected"`
	LastUsedAt *time.Time   `json:"last_used_at,omitempty" doc:"When it last asked for something"`
}

// AgentList is every connected agent.
type AgentList struct {
	Data []ConnectedAgent `json:"data" doc:"The agents, newest first"`
}

// ActivityEntry is a line of the audit log.
type ActivityEntry struct {
	At        time.Time `json:"at" doc:"When it happened"`
	ActorKind string    `json:"actor_kind" enum:"person,api_key,agent,system" doc:"What kind of actor did it"`
	Actor     string    `json:"actor" doc:"Who did it"`
	Action    string    `json:"action" example:"message.approved" doc:"What was done"`
	Subject   string    `json:"subject" doc:"What it was done to"`
	Detail    string    `json:"detail,omitempty" doc:"More about it"`
}

// ActivityList is a page of the audit log, newest first.
type ActivityList struct {
	Data       []ActivityEntry `json:"data" doc:"The entries"`
	NextCursor string          `json:"next_cursor,omitempty" doc:"The cursor of the next page, absent on the last"`
}

// Rejection says why a message was rejected.
type Rejection struct {
	Note string `json:"note,omitempty" maxLength:"1000" doc:"What the agent should do instead; it reads this"`
}

// Decision is what a person may add to an approval or a release.
type Decision struct {
	Note string `json:"note,omitempty" maxLength:"1000" doc:"Why; it stays in the history of the message"`
}

// ApprovalDecision is a yes to a message.
type ApprovalDecision struct {
	Note   string `json:"note,omitempty" maxLength:"1000" doc:"Why; it stays in the history of the message"`
	Digest string `json:"digest,omitempty" maxLength:"64" doc:"The digest in the review of the message as you saw it. When it is another by now the answer is 409 changed, and nothing is approved"`
}

// Precheck is what a person should look at in a message before they send
// it.
type Precheck struct {
	Findings []store.Finding `json:"findings" doc:"What cannot be taken back once the message leaves; empty when there is nothing"`
}

func (d *Decision) note() string {
	if d == nil {
		return ""
	}
	return d.Note
}

// Visitor is the request of a person who is not logged in yet.
type Visitor struct{ request *http.Request }

// Resolve keeps the request for its address and cookie.
func (v *Visitor) Resolve(ctx huma.Context) []error {
	v.request, _ = humago.Unwrap(ctx)
	return nil
}

type cookied struct {
	Cookie http.Cookie `header:"Set-Cookie"`
}

func (s *server) cookie(token string) *cookied {
	c := http.Cookie{ //nolint:gosec // G124: Secure is off only without https, as on localhost
		Name: s.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode, MaxAge: int(inbox.SessionLifetime.Seconds()),
	}
	if token == "" {
		c.MaxAge = -1
	}
	return &cookied{c}
}

func (s *server) hurry(v Visitor) error {
	if s.logins.allow(s.client(v.request)) {
		return nil
	}
	return errHurry(12 * time.Second)
}

func errHurry(after time.Duration) error {
	return &inbox.Error{Status: http.StatusTooManyRequests, Code: "too_many_attempts", Detail: "too many attempts; wait a minute", After: after}
}

func (s *server) console(api huma.API) {
	add(s, api, route{"GET", "/v1/state", "getState", anyone, tagConsole, "Get whether the instance is set up", 200, 0, nil}, func(ctx context.Context, _ inbox.Actor, _ *nothing) (*out[State], error) {
		needs, err := s.NeedsSetup(ctx)
		return answer(State{needs}, err)
	})
	add(s, api, route{"POST", "/v1/setup", "setUp", anyone, tagConsole, "Create the first account", 204, 0, []int{403, 409, 429}}, func(ctx context.Context, _ inbox.Actor, r *struct {
		Visitor
		Body FirstAccount
	}) (*cookied, error) {
		if err := s.hurry(r.Visitor); err != nil {
			return nil, err
		}
		token, err := s.Setup(ctx, r.Body.Code, r.Body.Email, r.Body.Password)
		return s.cookie(token), err
	})
	add(s, api, route{"POST", "/v1/login", "logIn", anyone, tagConsole, "Log in", 204, 0, []int{401, 403, 429}}, func(ctx context.Context, _ inbox.Actor, r *struct {
		Visitor
		Body Credentials
	}) (*cookied, error) {
		if err := s.hurry(r.Visitor); err != nil {
			return nil, err
		}
		token, err := s.Login(ctx, r.Body.Email, r.Body.Password)
		return s.cookie(token), err
	})
	add(s, api, route{"POST", "/v1/logout", "logOut", anyone, tagConsole, "Log out", 204, 0, nil}, func(ctx context.Context, _ inbox.Actor, r *Visitor) (*cookied, error) {
		c, err := r.request.Cookie(s.cookieName())
		if err != nil {
			return s.cookie(""), nil
		}
		return s.cookie(""), s.Logout(ctx, c.Value)
	})
	add(s, api, route{"GET", "/v1/instance", "getInstance", person, tagConsole, "Get the instance", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[Instance], error) {
		return answer(s.instance(ctx, a))
	})
	s.control(api)
	s.decisions(api)
	s.sending(api)
	s.suppressions(api)
	s.domains(api)
	s.access(api)
	s.people(api)
	s.account(api)
	add(s, api, route{"GET", "/v1/activity", "listActivity", admin, tagConsole, "List what people, keys and agents did", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		Q string `query:"q" maxLength:"2000" doc:"Words to look for in who did it, the action, what it was done to and the detail. An entry has every word. A word can be alternatives with | between them, such as refused|rejected"`
		Paging
	}) (*out[ActivityList], error) {
		b, err := before(r.Cursor)
		if err != nil {
			return nil, err
		}
		list, err := s.Activity(ctx, a, r.Q, b, r.Limit+1)
		list, next := cut(list, r.Limit, func(e store.Activity) int64 { return e.Seq })
		return answer(ActivityList{views(list, func(e store.Activity) ActivityEntry {
			return ActivityEntry{e.At, e.ActorKind, e.ActorName, e.Action, e.Subject, e.Detail}
		}), next}, err)
	})
}

func (s *server) instance(ctx context.Context, a inbox.Actor) (Instance, error) {
	waiting, held, err := s.Pending(ctx, a)
	if err != nil {
		return Instance{}, err
	}
	mine, err := s.Undecided(ctx, a)
	if err != nil {
		return Instance{}, err
	}
	v := Instance{
		WaitingForYou: mine,
		DocsURL:       Docs(s.version),
		Email:         a.Name, Role: a.Role, Version: s.version, Hostname: s.Config.Hostname, PublicURL: s.Config.PublicURL, Local: s.Config.Hostname == "localhost",
		WaitingApproval: waiting, Held: held, DefaultSendPolicy: s.Config.DefaultSendPolicy, Sending: sendsNothing,
	}
	if r := s.Relay(); r != nil {
		v.Sending = sendsByRelay
		if r.Direct {
			v.Sending = sendsDirect
		}
		if a.Role == store.RoleAdmin {
			v.Relay = r.Addr
		}
	}
	if a.Role == store.RoleAdmin {
		if v.NoticeAddress, err = s.NoticeAddress(ctx); err != nil {
			return v, err
		}
	}
	v.PasskeysRequired, err = s.PasskeysRequired(ctx)
	return v, err
}

func (s *server) decisions(api huma.API) {
	add(s, api, route{"POST", "/v1/messages/check", "checkMessage", approver, tagConsole, "Look at a message before you send it", 200, sendLimit, []int{404}}, func(ctx context.Context, a inbox.Actor, r *in[NewMessage]) (*out[Precheck], error) {
		d, err := s.draft(ctx, a, r.Body, "")
		if err != nil {
			return nil, err
		}
		list, err := s.Precheck(ctx, a, d)
		return answer(Precheck{list}, err)
	})
	add(s, api, route{"POST", "/v1/messages/{id}/approve", "approveMessage", approver, tagConsole, "Approve a message", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body *ApprovalDecision
	}) (*out[inbox.Message], error) {
		if r.Body == nil {
			r.Body = &ApprovalDecision{}
		}
		m, err := s.Approve(ctx, a, r.ID, r.Body.Note, r.Body.Digest)
		return answer(s.View(m), err)
	})
	add(s, api, route{"POST", "/v1/messages/{id}/reject", "rejectMessage", approver, tagConsole, "Reject a message", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body Rejection
	}) (*out[inbox.Message], error) {
		m, err := s.Reject(ctx, a, r.ID, r.Body.Note)
		return answer(s.View(m), err)
	})
	add(s, api, route{"POST", "/v1/messages/{id}/release", "releaseMessage", approver, tagConsole, "Let agents read a held message", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body *Decision
	}) (*out[inbox.Message], error) {
		m, err := s.Release(ctx, a, r.ID, r.Body.note())
		return answer(s.View(m), err)
	})
}

// NamePath names a domain.
type NamePath struct {
	Name string `path:"name" doc:"The domain"`
}

func (s *server) domains(api huma.API) {
	add(s, api, route{"GET", "/v1/domains", "listDomains", store.AccessRead, tagInboxes, "List domains", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[DomainList], error) {
		list, err := s.Domains(ctx, a)
		return answer(DomainList{views(list, s.domainView)}, err)
	})
	add(s, api, route{"GET", "/v1/domains/{name}", "getDomain", store.AccessRead, tagInboxes, "Get a domain and its DNS records", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *NamePath) (*out[Domain], error) {
		d, err := s.Domain(ctx, a, r.Name)
		return answer(s.domainView(d), err)
	})
	add(s, api, route{"POST", "/v1/domains", "addDomain", admin, tagConsole, "Add a domain", 201, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *in[NewDomain]) (*out[Domain], error) {
		d, err := s.AddDomain(ctx, a, r.Body.Name)
		return answer(s.domainView(d), err)
	})
	add(s, api, route{"POST", "/v1/domains/{name}/check", "checkDomain", admin, tagConsole, "Ask DNS for the records of a domain", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *NamePath) (*out[Domain], error) {
		d, err := s.CheckDomain(ctx, a, r.Name)
		return answer(s.domainView(d), err)
	})
	add(s, api, route{"POST", "/v1/domains/{name}/key", "newDomainKey", admin, tagConsole, "Make a new DKIM key for a domain", 201, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *NamePath) (*out[Domain], error) {
		d, err := s.NewKey(ctx, a, r.Name)
		return answer(s.domainView(d), err)
	})
	add(s, api, route{"DELETE", "/v1/domains/{name}/key", "cancelDomainKey", admin, tagConsole, "Forget a new DKIM key that does not sign yet", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *NamePath) (*nothing, error) {
		return nil, s.CancelKey(ctx, a, r.Name)
	})
	add(s, api, route{"DELETE", "/v1/domains/{name}", "deleteDomain", admin, tagConsole, "Delete a domain without inboxes", 204, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *NamePath) (*nothing, error) {
		return nil, s.DeleteDomain(ctx, a, r.Name)
	})
}

// Me is who a request comes from.
type Me struct {
	Kind    string       `json:"kind" enum:"person,api_key" doc:"What kind of credentials it has"`
	Name    string       `json:"name" doc:"The name of the key, or the email address of the person"`
	Role    string       `json:"role,omitempty" enum:"reader,approver,admin" doc:"What a person may do"`
	Access  string       `json:"access,omitempty" enum:"read,send,manage,ingest,returns" doc:"What a key may do"`
	Inboxes []string     `json:"inboxes" doc:"The ids of the only inboxes it may use; empty is every inbox"`
	Limits  store.Limits `json:"limits" doc:"What a key may write without a person, whatever the rules of the inbox allow; a person has none"`
	Usage   Usage        `json:"usage" doc:"What the key wrote in the last 24 hours"`
	Left    Remaining    `json:"left" doc:"What its limits leave it for now"`
}

func (s *server) access(api huma.API) {
	add(s, api, route{"GET", "/v1/me", "getMe", known, tagConsole, "Get what the caller may do", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[Me], error) {
		l, u, err := s.Allowance(ctx, a)
		return answer(Me{a.Kind, a.Name, a.Role, a.Access, append([]string{}, a.Inboxes...), l, usageView(u), remaining(l, u)}, err)
	})
	add(s, api, route{"GET", "/v1/keys", "listKeys", admin, tagConsole, "List API keys", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[KeyList], error) {
		list, err := s.Keys(ctx, a)
		if err != nil {
			return nil, err
		}
		usage, err := s.Usage(ctx, a)
		return answer(KeyList{views(list, func(k store.Key) Key { return keyView(k, usage[k.ID]) })}, err)
	})
	add(s, api, route{"POST", "/v1/keys", "createKey", admin, tagConsole, "Create an API key", 201, 0, nil}, func(ctx context.Context, a inbox.Actor, r *in[NewKey]) (*out[CreatedKey], error) {
		k, secret, err := s.CreateKey(ctx, a, r.Body.Name, r.Body.Access, r.Body.Inboxes, r.Body.Limits)
		return answer(CreatedKey{keyView(k, store.Usage{}), secret}, err)
	})
	add(s, api, route{"DELETE", "/v1/keys/{id}", "deleteKey", admin, tagConsole, "Revoke an API key", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.DeleteKey(ctx, a, r.ID)
	})
	add(s, api, route{"GET", "/v1/agents", "listAgents", admin, tagConsole, "List connected agents", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[AgentList], error) {
		list, err := s.Agents(ctx, a)
		if err != nil {
			return nil, err
		}
		usage, err := s.Usage(ctx, a)
		return answer(AgentList{views(list, func(g store.Grant) ConnectedAgent { return agentView(g, usage[g.ID]) })}, err)
	})
	add(s, api, route{"DELETE", "/v1/agents/{id}", "disconnectAgent", admin, tagConsole, "Disconnect an agent", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.Disconnect(ctx, a, r.ID)
	})
	s.consent(api)
}
