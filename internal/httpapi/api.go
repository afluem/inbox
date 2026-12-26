package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/mailauth"
	"github.com/afluem/inbox/internal/store"
)

// What an operation asks of its caller: the access of an API key, the
// role of a person, or both with a colon between them where they are not
// the usual pair.
const (
	anyone   = "anyone"
	known    = "known"
	person   = "person"
	approver = person + ":" + store.RoleApprover
	admin    = person + ":" + store.RoleAdmin
	original = store.AccessManage + ":" + store.RoleReader
	discard  = store.AccessManage + ":" + store.RoleApprover

	sendLimit = 15 << 20
	smallBody = 1 << 20
)

type actorKey struct{}

func (s *server) api(mux *http.ServeMux) huma.API {
	cfg := huma.DefaultConfig("Inbox", s.version)
	cfg.Info.Description = "Email inboxes for agents. Send an API key as Authorization: Bearer ibx_..."
	cfg.Info.License = &huma.License{Name: "Apache-2.0", Identifier: "Apache-2.0"}
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath, cfg.CreateHooks = "", "", "", nil
	cfg.RejectUnknownQueryParameters = true
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"api_key": {Type: "http", Scheme: "bearer", Description: "An API key created in the console"},
		"session": {Type: "apiKey", In: "cookie", Name: "__Host-inbox", Description: "A person who logged in to the console; the cookie is called inbox without https"},
	}
	api := humago.New(mux, cfg)
	api.UseMiddleware(s.authenticate(api))
	s.inboxes(api)
	s.awaited(api)
	s.messages(api)
	s.webhooks(api)
	s.screening(api)
	s.reported(api)
	s.console(api)
	s.describe(api)
	mux.HandleFunc("/v1/", s.lost(mux))
	return api
}

func (s *server) secure() bool { return strings.HasPrefix(s.Config.PublicURL, "https:") }

func (s *server) cookieName() string {
	if s.secure() {
		return "__Host-inbox"
	}
	return "inbox"
}

func (s *server) actor(r *http.Request) (inbox.Actor, error) {
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, key, _ := strings.Cut(h, " ")
		if !strings.EqualFold(scheme, "bearer") {
			key = ""
		}
		if key = strings.TrimSpace(key); strings.HasPrefix(key, "ibx_at_") {
			return inbox.Actor{}, &inbox.Error{Status: http.StatusUnauthorized, Code: "unauthorized", Detail: "this is the token of a connected agent, which works at /mcp; the REST API takes an API key from the console"}
		}
		return s.ByKey(r.Context(), key)
	}
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return s.BySession(r.Context(), "")
	}
	return s.BySession(r.Context(), c.Value)
}

func (s *server) authenticate(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		asked, _ := ctx.Operation().Metadata["access"].(string)
		if asked == anyone {
			next(ctx)
			return
		}
		access, role, _ := strings.Cut(asked, ":")
		r, _ := humago.Unwrap(ctx)
		a, err := s.actor(r)
		if err == nil {
			switch {
			case role != "" && (access == person || a.Kind == inbox.Person):
				err = a.RequireRole(role)
			case access == person:
				err = a.RequirePerson()
			case access == known && a.Kind == inbox.Person:
				err = a.RequireRole(store.RoleReader)
			case access == known && a.Access == store.AccessMetrics:
				err = a.Require(store.AccessRead)
			case access == known:
			case (access == store.AccessIngest || access == store.AccessReturns) && a.Access == access:
			default:
				err = a.Require(access)
			}
		}
		if err != nil {
			_, w := humago.Unwrap(ctx)
			s.explain(ctx.Context(), err).write(w)
			return
		}
		next(huma.WithValue(ctx, actorKey{}, a))
	}
}

type route struct {
	method, path, id, access, tag, summary string
	status                                 int
	body                                   int64
	errors                                 []int
}

func add[I, O any](s *server, api huma.API, r route, h func(context.Context, inbox.Actor, *I) (*O, error)) {
	op := huma.Operation{
		OperationID: r.id, Method: r.method, Path: r.path, Summary: r.summary, Tags: []string{r.tag}, DefaultStatus: r.status, MaxBodyBytes: r.body,
		Metadata: map[string]any{"access": r.access}, BodyReadTimeout: time.Minute, Errors: append([]int{http.StatusUnprocessableEntity}, r.errors...),
	}
	key, session := map[string][]string{"api_key": {}}, map[string][]string{"session": {}}
	access, role, _ := strings.Cut(r.access, ":")
	switch access {
	case anyone:
	case known:
		op.Description = "For any API key and any person."
		op.Security = []map[string][]string{key, session}
		op.Errors = append(op.Errors, http.StatusUnauthorized)
	case person:
		op.Description = "For " + inbox.RoleName(role) + " logged in to the console; an API key gets 403 person_required."
		op.Security = []map[string][]string{session}
		op.Errors = append(op.Errors, http.StatusUnauthorized, http.StatusForbidden)
	default:
		if role == "" {
			role = inbox.RoleWith(access)
		}
		op.Description = "Needs an API key with " + access + " access, or " + inbox.RoleName(role) + " logged in to the console."
		op.Security = []map[string][]string{key, session}
		op.Errors = append(op.Errors, http.StatusUnauthorized, http.StatusForbidden)
	}
	if strings.Contains(r.path, "{") {
		op.Errors = append(op.Errors, http.StatusNotFound)
	}
	if _, ok := reflect.TypeFor[I]().FieldByName("Body"); ok {
		op.Errors = append(op.Errors, http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType)
	}
	if r.body > smallBody {
		op.Middlewares = huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			r, _ := humago.Unwrap(ctx)
			done, err := s.room(r)
			if err != nil {
				return
			}
			defer done()
			next(ctx)
		}}
	}
	huma.Register(api, op, func(ctx context.Context, in *I) (*O, error) {
		a, _ := ctx.Value(actorKey{}).(inbox.Actor)
		out, err := h(ctx, a, in)
		if err != nil {
			p := s.explain(ctx, err)
			return nil, huma.ErrorWithHeaders(p, p.headers())
		}
		return out, nil
	})
}

type (
	nothing    struct{}
	out[T any] struct{ Body T }
	in[T any]  struct{ Body T }

	// ByID names a resource by its id.
	ByID struct {
		ID string `path:"id" doc:"The id"`
	}
	// InboxPath names an inbox.
	InboxPath struct {
		Inbox string `path:"inbox" example:"agent@inbox.example.com" doc:"The id or the address of the inbox"`
	}
	// Paging chooses a page of a list.
	Paging struct {
		Cursor string `query:"cursor" doc:"next_cursor of the previous page"`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"25" doc:"How many to return"`
	}
)

func answer[T any](v T, err error) (*out[T], error) {
	if err != nil {
		return nil, err
	}
	return &out[T]{v}, nil
}

func before(cursor string) (int64, error) {
	if cursor == "" {
		return 0, nil
	}
	return inbox.ParseCursor(cursor)
}

// cut answers the page of a list that was asked for one row more than
// limit, and the cursor of the next page, "" when this is the last.
func cut[T any](list []T, limit int, seq func(T) int64) ([]T, string) {
	if len(list) <= limit {
		return list, ""
	}
	return list[:limit], inbox.Cursor(seq(list[limit-1]))
}

func messageSeq(m store.Message) int64 { return m.Seq }

// Inbox is an address that receives and sends mail.
type Inbox struct {
	ID               string           `json:"id" example:"inb_06f0k3m8x1" doc:"The id of the inbox"`
	Address          string           `json:"address" example:"agent@inbox.example.com" doc:"Its email address. Mail to agent+anything@ arrives here too"`
	Domain           string           `json:"domain" doc:"The domain of the address"`
	Name             string           `json:"name" doc:"The name recipients see"`
	ReceivePolicy    string           `json:"receive_policy" enum:"anyone,trusted" doc:"Whose mail agents read at once; the rest is held for a person"`
	SendPolicy       string           `json:"send_policy" enum:"approval,replies,anyone" doc:"What goes out without a person: nothing, answers to verified senders and mail to trusted ones, or everything"`
	Approvals        int              `json:"approvals" enum:"1,2" doc:"How many different people approve a message that waits. With 2, also what a person writes waits where a message of an agent would, for somebody else"`
	Trusted          []string         `json:"trusted" doc:"The trusted addresses and domains. A domain covers its own addresses, and *.example.com those of every subdomain of example.com"`
	DailyLimit       int              `json:"daily_limit" doc:"The most messages it sends in 24 hours"`
	Practice         bool             `json:"practice" doc:"While true, what agents and API keys write is kept with status practice and never leaves"`
	Redactions       store.Redactions `json:"redactions" doc:"What is masked in the mail that agents, and API keys without manage access, read and search. To those callers patterns is always empty"`
	Outgoing         store.Outgoing   `json:"outgoing" doc:"What makes a message of an agent or an API key wait for a person whatever send_policy says. To callers that read masked mail words is always empty"`
	Incoming         store.Incoming   `json:"incoming" doc:"What received mail is held for a person whatever receive_policy says"`
	HoldWarnings     bool             `json:"hold_warnings" doc:"While true, received mail with something in warnings is held for a person, whoever sent it"`
	WaitingApproval  int              `json:"waiting_approval" doc:"How many of its messages wait for approval"`
	Held             int              `json:"held" doc:"How many messages are held for a person"`
	PracticeMessages int              `json:"practice_messages" doc:"How many messages were written in practice"`
	CreatedBy        string           `json:"created_by" doc:"Who created it"`
	CreatedAt        time.Time        `json:"created_at" doc:"When it was created"`
	LastMessageAt    *time.Time       `json:"last_message_at,omitempty" doc:"When its last message came or was written"`
}

func inboxView(i store.Inbox) Inbox {
	v := Inbox{
		ID: i.ID, Address: i.Address, Domain: i.Domain, Name: i.Name, ReceivePolicy: i.ReceivePolicy, SendPolicy: i.SendPolicy, Approvals: i.Approvals, Trusted: i.Trusted,
		DailyLimit: i.DailyLimit, WaitingApproval: i.Waiting, Held: i.Held, CreatedBy: i.CreatedBy, CreatedAt: i.CreatedAt,
		Practice: i.Practice, Redactions: redactionsView(i.Redactions), HoldWarnings: i.HoldWarnings, PracticeMessages: i.Practiced,
		Outgoing: outgoingView(i.Outgoing), Incoming: incomingView(i.Incoming),
	}
	if !i.LastAt.IsZero() {
		v.LastMessageAt = &i.LastAt
	}
	return v
}

func views[S, V any](list []S, view func(S) V) []V {
	out := make([]V, 0, len(list))
	for _, v := range list {
		out = append(out, view(v))
	}
	return out
}

// InboxList is a page of the inboxes the caller sees, by address.
type InboxList struct {
	Data       []Inbox `json:"data" doc:"The inboxes, by address"`
	NextCursor string  `json:"next_cursor,omitempty" doc:"The cursor of the next page, absent on the last"`
}

func (s *server) page(ctx context.Context, a inbox.Actor, text, after string, limit int) ([]store.Inbox, string, error) {
	list, err := s.Inboxes(ctx, a, text, after, limit+1)
	if err != nil || len(list) <= limit {
		return list, "", err
	}
	return list[:limit], list[limit-1].Address, nil
}

// NewInbox is an inbox to create.
type NewInbox struct {
	Address string `json:"address,omitempty" example:"support" doc:"The address, or only the part before @ for the domain of the instance. Without it, a random one"`
	Name    string `json:"name,omitempty" example:"Support" doc:"The name recipients see"`
}

// InboxChanges are the fields of an inbox to change. All but name are for
// a person signed in to the console.
type InboxChanges struct {
	Name          *string           `json:"name,omitempty" doc:"The name recipients see"`
	ReceivePolicy *string           `json:"receive_policy,omitempty" enum:"anyone,trusted" doc:"Whose mail agents read at once"`
	SendPolicy    *string           `json:"send_policy,omitempty" enum:"approval,replies,anyone" doc:"What goes out without a person"`
	Approvals     *int              `json:"approvals,omitempty" enum:"1,2" doc:"How many different people approve a message that waits. 2 takes two people who can approve in the inbox. What waits already follows the new number"`
	Trusted       *[]string         `json:"trusted,omitempty" doc:"The trusted addresses and domains, replacing the list. A domain covers its own addresses, and *.example.com those of every subdomain of example.com"`
	DailyLimit    *int              `json:"daily_limit,omitempty" doc:"The most messages it sends in 24 hours"`
	Practice      *bool             `json:"practice,omitempty" doc:"Whether what agents and API keys write is kept and never leaves. Turning it off sends nothing that was written while it was on"`
	Redactions    *store.Redactions `json:"redactions,omitempty" doc:"What to mask in the mail agents read, replacing both lists and unmasked_files"`
	HoldWarnings  *bool             `json:"hold_warnings,omitempty" doc:"Whether received mail with a warning is held for a person"`
	Outgoing      *store.Outgoing   `json:"outgoing,omitempty" doc:"What makes a message of an agent or an API key wait for a person whatever send_policy says, replacing all of it"`
	Incoming      *store.Incoming   `json:"incoming,omitempty" doc:"What received mail is held for a person whatever receive_policy says, replacing all of it"`
}

// Waited is the answer of a wait.
type Waited struct {
	Message  *inbox.Message `json:"message,omitempty" doc:"The message that came"`
	TimedOut bool           `json:"timed_out" doc:"No message matched in time; ask again with after"`
	Cursor   string         `json:"cursor" doc:"The after of the next wait, which then sees only what comes later"`
}

const tagInboxes, tagMessages, tagWebhooks, tagConsole = "Inboxes", "Messages", "Webhooks", "Console"

func (s *server) inboxes(api huma.API) {
	add(s, api, route{"GET", "/v1/inboxes", "listInboxes", store.AccessRead, tagInboxes, "List inboxes", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		Q      string `query:"q" doc:"Part of the address or the name"`
		Cursor string `query:"cursor" doc:"next_cursor of the previous page"`
		Limit  int    `query:"limit" minimum:"1" maximum:"500" default:"100" doc:"How many to return"`
	}) (*out[InboxList], error) {
		list, next, err := s.page(ctx, a, r.Q, r.Cursor, r.Limit)
		return answer(InboxList{views(list, inboxView), next}, err)
	})
	add(s, api, route{"POST", "/v1/inboxes", "createInbox", store.AccessManage, tagInboxes, "Create an inbox", 201, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *in[NewInbox]) (*out[Inbox], error) {
		i, err := s.CreateInbox(ctx, a, r.Body.Address, r.Body.Name)
		return answer(inboxView(i), err)
	})
	add(s, api, route{"GET", "/v1/inboxes/{inbox}", "getInbox", store.AccessRead, tagInboxes, "Get an inbox", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *InboxPath) (*out[Inbox], error) {
		i, err := s.Inbox(ctx, a, r.Inbox)
		return answer(inboxView(i), err)
	})
	add(s, api, route{"PATCH", "/v1/inboxes/{inbox}", "updateInbox", store.AccessManage, tagInboxes, "Change an inbox", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *struct {
		InboxPath
		Body InboxChanges
	}) (*out[Inbox], error) {
		i, err := s.UpdateInbox(ctx, a, r.Inbox, inbox.Rules(r.Body))
		return answer(inboxView(i), err)
	})
	add(s, api, route{"DELETE", "/v1/inboxes/{inbox}", "deleteInbox", store.AccessManage, tagInboxes, "Delete an inbox and its mail", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *InboxPath) (*nothing, error) {
		return nil, s.DeleteInbox(ctx, a, r.Inbox)
	})
	add(s, api, route{"POST", "/v1/inboxes/{inbox}/test-message", "sendTestMessage", store.AccessManage, tagInboxes, "Put a test message in an inbox", 201, 0, nil}, func(ctx context.Context, a inbox.Actor, r *InboxPath) (*out[inbox.Message], error) {
		m, err := s.SendTest(ctx, a, r.Inbox)
		return answer(s.View(m), err)
	})
	add(s, api, route{"GET", "/v1/inboxes/{inbox}/wait", "waitForMessage", store.AccessRead, tagInboxes, "Wait for a message", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		InboxPath
		From    string    `query:"from" doc:"Part of the sender address"`
		To      string    `query:"to" doc:"Part of a To address, such as +signup"`
		Subject string    `query:"subject" doc:"Part of the subject"`
		After   string    `query:"after" doc:"The cursor of the previous wait, or the id of the last message seen; only later ones count"`
		Since   time.Time `query:"since" doc:"Only messages received at or after this time. Without after or since, the last five minutes count too"`
		Timeout int       `query:"timeout" minimum:"1" maximum:"300" default:"60" doc:"Seconds to wait"`
	}) (*out[Waited], error) {
		m, cursor, err := s.Wait(ctx, a, inbox.Waited{Inbox: r.Inbox, From: r.From, To: r.To, Subject: r.Subject, After: r.After, Since: r.Since, Timeout: seconds(ctx, r.Timeout)})
		if m == nil {
			return answer(Waited{TimedOut: true, Cursor: cursor}, err)
		}
		return answer(Waited{Message: new(s.View(*m)), Cursor: cursor}, err)
	})
}

// MessageList is a page of messages, newest first.
type MessageList struct {
	Data       []inbox.Summary `json:"data" doc:"The messages"`
	NextCursor string          `json:"next_cursor,omitempty" doc:"The cursor of the next page, absent on the last"`
	Incomplete bool            `json:"incomplete,omitempty" doc:"Only with q, to a caller that reads masked text: what an inbox masks changed, its mail is still being indexed again, and older mail may be missing. Ask again in a moment"`
}

// ThreadList is a page of threads, the one with the latest message first.
type ThreadList struct {
	Data       []inbox.Thread `json:"data" doc:"The threads"`
	NextCursor string         `json:"next_cursor,omitempty" doc:"The cursor of the next page, absent on the last"`
	Incomplete bool           `json:"incomplete,omitempty" doc:"Only with q, to a caller that reads masked text: what an inbox masks changed, its mail is still being indexed again, and older mail may be missing. Ask again in a moment"`
}

// WholeThread is a conversation, or its last part.
type WholeThread struct {
	ID         string          `json:"id" doc:"The id of the thread"`
	Data       []inbox.Message `json:"data" doc:"Its messages, oldest first"`
	NextCursor string          `json:"next_cursor,omitempty" doc:"The cursor of the messages before these, absent at the start"`
}

// HistoryEvent is one thing that happened to a message.
type HistoryEvent struct {
	At        time.Time      `json:"at" doc:"When it happened"`
	Kind      string         `json:"kind" enum:"received,held,released,written,waiting_approval,approved,rejected,handed,delivered,deferred,failed,bounced,complained,practice,redacted" doc:"What happened: received, held and released for a message that came; written, waiting_approval, approved and rejected for one written here; practice for one written while its inbox was in practice, which never leaves; handed when the sending service took it, delivered when the server of the recipients or an inbox of the instance did, deferred when it is tried again, failed when it is not, and bounced when it came back; complained when a recipient reported it as spam; redacted when an agent first read it with parts masked"`
	ActorKind string         `json:"actor_kind" enum:"person,api_key,agent,system" doc:"What kind of actor did it"`
	Actor     string         `json:"actor" doc:"Who did it; the instance itself is instance"`
	Evidence  store.Evidence `json:"evidence" doc:"What the instance knew then"`
}

// MessageHistory is everything that happened to a message, oldest first.
type MessageHistory struct {
	Data []HistoryEvent `json:"data" doc:"The events, oldest first"`
}

func historyView(e store.Event) HistoryEvent {
	return HistoryEvent{e.At, e.Kind, e.ActorKind, e.ActorName, e.Evidence}
}

// NewAttachment is a file to send.
type NewAttachment struct {
	Filename    string `json:"filename" minLength:"1" maxLength:"200" example:"invoice.pdf" doc:"The name of the file"`
	ContentType string `json:"content_type,omitempty" example:"application/pdf" doc:"Its media type"`
	Content     []byte `json:"content" doc:"Its bytes in base64"`
}

// NewMessage is a message to send.
type NewMessage struct {
	From        string          `json:"from,omitempty" example:"agent@inbox.example.com" doc:"The address or the id of the inbox that sends. Not needed with in_reply_to"`
	To          []string        `json:"to,omitempty" example:"[\"ana@example.com\"]" doc:"Who receives it. With in_reply_to and without this, the reply_to of that message, or its sender"`
	ReplyAll    bool            `json:"reply_all,omitempty" doc:"With in_reply_to, also copies everyone else that message names in to and cc, except the inbox itself. Each of them counts for the send policy"`
	Cc          []string        `json:"cc,omitempty" doc:"Who receives a copy"`
	Bcc         []string        `json:"bcc,omitempty" doc:"Who receives a copy the others do not see"`
	Subject     string          `json:"subject,omitempty" doc:"The subject. With in_reply_to, Re: and the subject of that message, without the marks of earlier answers, unless you say otherwise"`
	Text        string          `json:"text,omitempty" doc:"The message as text"`
	HTML        string          `json:"html,omitempty" doc:"The message as HTML. Without text, its text is taken from here"`
	Markdown    string          `json:"markdown,omitempty" example:"Your order has:\n\n- 2 lamps\n- 1 cable" doc:"The message in Markdown, in the place of text and html: the instance writes both from it. Lists, bold, italics, headings, links, quotes, code and tables get a format. A picture becomes a link, and HTML stays text"`
	InReplyTo   string          `json:"in_reply_to,omitempty" example:"msg_06f0k3m8x1" doc:"The id of the message this one answers, which keeps the thread"`
	Attachments []NewAttachment `json:"attachments,omitempty" doc:"Files, 10 MB together"`
}

func (s *server) draft(ctx context.Context, a inbox.Actor, m NewMessage, key string) (inbox.Draft, error) {
	d := inbox.Draft{Inbox: m.From, To: m.To, Cc: m.Cc, Bcc: m.Bcc, Subject: m.Subject, Text: m.Text, HTML: m.HTML, Markdown: m.Markdown, ReplyTo: m.InReplyTo, ReplyAll: m.ReplyAll, Key: key}
	for _, f := range m.Attachments {
		if f.ContentType == "" {
			f.ContentType = "application/octet-stream"
		}
		d.Attachments = append(d.Attachments, mail.File(f))
	}
	if d.Inbox == "" && d.ReplyTo != "" {
		r, err := s.Get(ctx, a, d.ReplyTo)
		if err != nil {
			return d, err
		}
		d.Inbox = r.InboxID
	}
	if d.Inbox == "" {
		return d, &inbox.Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Detail: "from: name the inbox that sends"}
	}
	return d, nil
}

// Sent is the answer to a message to send.
type Sent struct {
	Replayed string `header:"Idempotent-Replayed" doc:"true when an earlier request with the same Idempotency-Key wrote the message, and this one wrote nothing; absent otherwise"`
	Body     inbox.Message
}

type listing struct {
	Paging
	Inbox  string `query:"inbox" doc:"The id or the address of an inbox"`
	Status string `query:"status" enum:"received,held,waiting_approval,queued,sending,sent,failed,rejected,bounced,practice" doc:"One status"`
	Q      string `query:"q" doc:"Words in the subject, the names, the addresses or the text. A caller that reads masked text finds only words that it reads"`
	Thread string `query:"thread" doc:"The id of a thread"`
}

func (l listing) filter() (store.Filter, error) {
	b, err := before(l.Cursor)
	f := store.Filter{Query: l.Q, Thread: l.Thread, Status: l.Status, Before: b, Limit: l.Limit + 1}
	return f, err
}

func (s *server) incomplete(ctx context.Context, a inbox.Actor, l listing) (bool, error) {
	if l.Q == "" {
		return false, nil
	}
	return s.Indexing(ctx, a, l.Inbox)
}

func (s *server) messages(api huma.API) {
	add(s, api, route{"GET", "/v1/messages", "listMessages", store.AccessRead, tagMessages, "List messages", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *listing) (*out[MessageList], error) {
		f, err := r.filter()
		if err != nil {
			return nil, err
		}
		incomplete, err := s.incomplete(ctx, a, *r)
		if err != nil {
			return nil, err
		}
		list, err := s.List(ctx, a, r.Inbox, f)
		list, next := cut(list, r.Limit, messageSeq)
		return answer(MessageList{views(list, inbox.Summarize), next, incomplete}, err)
	})
	add(s, api, route{"POST", "/v1/messages", "sendMessage", store.AccessSend, tagMessages, "Send or answer a message", 201, sendLimit, []int{404, 409, 429}}, func(ctx context.Context, a inbox.Actor, r *struct {
		Key  string `header:"Idempotency-Key" doc:"A value of yours, up to 255 characters. Repeating the request with it within a day sends nothing more"`
		Body NewMessage
	}) (*Sent, error) {
		d, err := s.draft(ctx, a, r.Body, r.Key)
		if err != nil {
			return nil, err
		}
		m, repeated, err := s.SendOnce(ctx, a, d)
		if err != nil {
			return nil, err
		}
		out := &Sent{Body: s.View(m)}
		if repeated {
			out.Replayed = "true"
		}
		return out, nil
	})
	add(s, api, route{"GET", "/v1/messages/{id}", "getMessage", store.AccessRead, tagMessages, "Get a message", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Wait int `query:"wait" minimum:"0" maximum:"300" doc:"Seconds to wait while the message is waiting_approval, queued or sending; it is returned as it is after that, with timed_out"`
	}) (*out[inbox.Message], error) {
		m, err := s.Settled(ctx, a, r.ID, seconds(ctx, r.Wait))
		v := s.View(m)
		v.TimedOut = err == nil && r.Wait > 0 && inbox.Moving(m.Status)
		return answer(v, err)
	})
	add(s, api, route{"DELETE", "/v1/messages/{id}", "deleteMessage", discard, tagMessages, "Delete a message", 204, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *ByID) (*nothing, error) {
		return nil, s.DeleteMessage(ctx, a, r.ID)
	})
	add(s, api, route{"GET", "/v1/messages/{id}/history", "getMessageHistory", store.AccessRead, tagMessages, "List what happened to a message and why", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*out[MessageHistory], error) {
		list, err := s.History(ctx, a, r.ID)
		return answer(MessageHistory{views(list, historyView)}, err)
	})
	add(s, api, route{"GET", "/v1/messages/{id}/raw", "getRawMessage", original, tagMessages, "Download a message as it came (RFC 5322)", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*huma.StreamResponse, error) {
		return s.stream(ctx, a, r.ID, func(hc huma.Context, raw io.Reader) error {
			download(hc, "message/rfc822", r.ID+".eml")
			_, err := io.Copy(hc.BodyWriter(), raw)
			return err
		})
	})
	add(s, api, route{"GET", "/v1/messages/{id}/html", "getMessageHTML", original, tagMessages, "Get the HTML version of a message, with scripts and remote content blocked", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *ByID) (*huma.StreamResponse, error) {
		return s.stream(ctx, a, r.ID, func(hc huma.Context, raw io.Reader) error {
			body, err := mail.HTML(raw)
			if err != nil {
				return err
			}
			hc.SetHeader("Content-Type", "text/html; charset=utf-8")
			hc.SetHeader("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; frame-ancestors 'self'")
			_, err = io.WriteString(hc.BodyWriter(), body)
			return err
		})
	})
	add(s, api, route{"GET", "/v1/messages/{id}/attachments/{index}", "getAttachment", store.AccessRead, tagMessages, "Download an attachment", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Index int `path:"index" minimum:"0" doc:"The index of the attachment"`
	}) (*huma.StreamResponse, error) {
		f, err := s.File(ctx, a, r.ID, r.Index)
		if err != nil {
			return nil, err
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer f.Close()
			download(hc, f.ContentType, f.Filename)
			if err := f.Copy(hc.BodyWriter()); err != nil && ctx.Err() == nil {
				s.log.ErrorContext(ctx, "download", "message", r.ID, "error", err)
			}
		}}, nil
	})
	add(s, api, route{"GET", "/v1/threads", "listThreads", store.AccessRead, tagMessages, "List threads", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *listing) (*out[ThreadList], error) {
		f, err := r.filter()
		if err != nil {
			return nil, err
		}
		incomplete, err := s.incomplete(ctx, a, *r)
		if err != nil {
			return nil, err
		}
		list, err := s.Threads(ctx, a, r.Inbox, f)
		list, next := cut(list, r.Limit, func(t store.Thread) int64 { return t.Last.Seq })
		return answer(ThreadList{views(list, func(t store.Thread) inbox.Thread {
			return inbox.Thread{ID: t.Last.ThreadID, Messages: t.Messages, From: t.From, Last: inbox.Summarize(t.Last), Returned: t.Returned, Waiting: t.Waiting}
		}), next, incomplete}, err)
	})
	add(s, api, route{"GET", "/v1/threads/{id}", "getThread", store.AccessRead, tagMessages, "Get a thread", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Cursor string `query:"cursor" doc:"next_cursor of the previous answer, for the messages before those"`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"50" doc:"How many to return, the last ones first"`
	}) (*out[WholeThread], error) {
		b, err := before(r.Cursor)
		if err != nil {
			return nil, err
		}
		list, err := s.Thread(ctx, a, r.ID, b, r.Limit+1)
		list, next := cut(list, r.Limit, messageSeq)
		slices.Reverse(list)
		return answer(WholeThread{r.ID, views(list, s.View), next}, err)
	})
	s.ingest(api)
}

func download(hc huma.Context, contentType, filename string) {
	hc.SetHeader("Content-Type", contentType)
	hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	hc.SetHeader("Content-Security-Policy", "sandbox; default-src 'none'")
}

func (s *server) stream(ctx context.Context, a inbox.Actor, ref string, write func(huma.Context, io.Reader) error) (*huma.StreamResponse, error) {
	m, err := s.Original(ctx, a, ref)
	if err != nil {
		return nil, err
	}
	raw, err := s.Blobs.Get(m.ID)
	if err != nil {
		return nil, err
	}
	return &huma.StreamResponse{Body: func(hc huma.Context) {
		defer raw.Close()
		if err := write(hc, raw); err != nil && ctx.Err() == nil {
			s.log.ErrorContext(ctx, "download", "message", m.ID, "error", err)
		}
	}}, nil
}

// Ingested is the answer to a message handed in.
type Ingested struct {
	IDs []string `json:"ids" doc:"The ids of the new messages, empty when the same message was handed in before"`
}

type ingestion struct {
	To       string `header:"Envelope-To" doc:"The recipients, separated by commas. Without it, the To, Cc and Delivered-To fields of the message that name an inbox"`
	From     string `header:"Envelope-From" doc:"The envelope sender, for SPF"`
	ClientIP string `header:"Client-IP" doc:"The address of the server that sent the message, for SPF"`
	Helo     string `header:"Client-Helo" doc:"The name that server gave, for SPF"`
	body     io.Reader
}

// Resolve keeps the body unread, so a large message goes to disk and not
// to memory.
func (i *ingestion) Resolve(ctx huma.Context) []error {
	i.body = ctx.BodyReader()
	return nil
}

func (s *server) ingest(api huma.API) {
	op := route{"POST", "/v1/ingest", "ingestMessage", store.AccessIngest, tagMessages, "Hand in a message received elsewhere (RFC 5322)", 201, 0, []int{404, 413}}
	add(s, api, op, func(ctx context.Context, a inbox.Actor, r *ingestion) (*out[Ingested], error) {
		invalid := func(detail string) error {
			return &inbox.Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Detail: detail}
		}
		limit := s.Config.MaxMessageBytes
		spool, err := s.Blobs.Spool(io.LimitReader(r.body, limit+1))
		if err != nil {
			return nil, err
		}
		defer spool.Close()
		if st, err := spool.Stat(); err != nil || st.Size() > limit {
			return nil, errors.Join(err, &inbox.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Detail: fmt.Sprintf("a message has at most %d MB", limit>>20)})
		}
		if a, err = s.Current(ctx, a); err != nil {
			return nil, err
		}
		env := inbox.Envelope{Envelope: mailauth.Envelope{From: r.From, Helo: r.Helo}, Handed: true}
		if r.ClientIP != "" {
			if env.IP, err = netip.ParseAddr(r.ClientIP); err != nil {
				return nil, invalid("Client-IP: use an IP address")
			}
		}
		if env.To, err = s.recipients(ctx, a, r.To, spool); err != nil {
			return nil, err
		}
		if len(env.To) == 0 {
			return nil, &inbox.Error{Status: http.StatusNotFound, Code: "not_found", Detail: "the message names no inbox of this instance; send Envelope-To"}
		}
		ids, err := s.Receive(ctx, env, spool)
		if errors.Is(err, mail.ErrMalformed) {
			return nil, invalid(err.Error())
		}
		if ids == nil {
			ids = []string{}
		}
		return answer(Ingested{ids}, err)
	})
	item := api.OpenAPI().Paths["/v1/ingest"].Post
	item.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"message/rfc822": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}}}}
}

func (s *server) recipients(ctx context.Context, a inbox.Actor, header string, raw io.ReadSeeker) ([]string, error) {
	if header != "" {
		var to []string
		for address := range strings.SplitSeq(header, ",") {
			if _, err := s.Takes(ctx, a, address); err != nil && !s.Expects(address) {
				return nil, err
			}
			to = append(to, address)
		}
		return to, nil
	}
	candidates, err := mail.Recipients(raw)
	if err != nil {
		return nil, &inbox.Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Detail: err.Error()}
	}
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var to []string
	for _, address := range candidates {
		if _, err := s.Takes(ctx, a, address); err == nil || s.Expects(address) {
			to = append(to, address)
		}
	}
	return to, nil
}
