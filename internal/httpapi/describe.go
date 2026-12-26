package httpapi

import (
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
)

// codes are the values of the code of a problem.
var codes = []any{
	"add_passkey", "address_taken", "already_approved", "already_set_up", "already_suppressed", "bad_request", "being_sent", "changed", "cross_origin", "daily_limit", "domain_exists", "domain_in_use", "file_withheld", "forbidden", "held", "idempotency_key_reused",
	"internal", "invalid", "invalid_client", "key_pending", "last_admin", "last_passkey", "link_ended", "message_deleted", "method_not_allowed", "no_hostname", "no_passkeys", "no_relay", "not_acceptable", "not_direct", "not_found", "not_held",
	"not_waiting", "own_account", "passkey_refused", "passkey_required", "person_exists", "person_required", "proof_required", "reads_facts", "reads_less", "redacted", "relay_refused", "request_timeout", "role_required", "set_by_environment", "suppressed", "too_few_people", "too_large", "too_many_attempts",
	"too_many_waiting", "unauthorized", "unknown_recipient", "unsupported_media_type",
	"wrong_code", "wrong_credentials",
}

type (
	// MessageEvent is what a webhook receives about a message.
	MessageEvent struct {
		Type      string        `json:"type" doc:"The event"`
		Timestamp time.Time     `json:"timestamp" doc:"When it happened"`
		Data      inbox.Message `json:"data" doc:"The message as it was then, with what its inbox masks for agents left out and the kinds in redacted, unless a person set the webhook to get originals"`
	}
	// HeldEvent is what a webhook receives about a message held for a person.
	HeldEvent struct {
		Type      string       `json:"type" enum:"message.held" doc:"The event"`
		Timestamp time.Time    `json:"timestamp" doc:"When it happened"`
		Data      inbox.Notice `json:"data" doc:"Which message, without what its sender wrote"`
	}
)

var happenings = map[string]string{
	inbox.EventReceived: "A message arrived, or a person released it",
	inbox.EventHeld:     "A message is held until a person releases it",
	inbox.EventWaiting:  "A message to send waits for a person",
	inbox.EventRejected: "A person rejected a message to send",
	inbox.EventSent:     "The relay took a message, or an inbox of the instance did",
	inbox.EventFailed:   "A message could not be sent",
	inbox.EventBounced:  "A sent message came back",
}

// describe adds to the document what the types of the handlers do not say.
func (s *server) describe(api huma.API) {
	doc := api.OpenAPI()
	doc.Components.Schemas.Map()["Problem"].Properties["code"].Enum = codes
	binary := &huma.Schema{Type: huma.TypeString, Format: "binary"}
	for path, kind := range map[string]string{"/v1/messages/{id}/raw": "message/rfc822", "/v1/messages/{id}/html": "text/html", "/v1/messages/{id}/attachments/{index}": "*/*"} {
		doc.Paths[path].Get.Responses["200"] = &huma.Response{Description: "The bytes", Content: map[string]*huma.MediaType{kind: {Schema: binary}}}
	}
	for _, item := range doc.Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op != nil && op.Responses["429"] != nil {
				op.Responses["429"].Headers = map[string]*huma.Param{"Retry-After": {Description: "Seconds to wait", Schema: &huma.Schema{Type: huma.TypeInteger}}}
			}
		}
	}
	text := &huma.Schema{Type: huma.TypeString}
	signed := []*huma.Param{
		{Name: "webhook-id", In: "header", Required: true, Description: "The id of the event, the same on every try", Schema: text},
		{Name: "webhook-timestamp", In: "header", Required: true, Description: "When it was sent, in Unix seconds", Schema: text},
		{Name: "webhook-signature", In: "header", Required: true, Description: "v1, and the HMAC-SHA256 of id.timestamp.body in base64", Schema: text},
	}
	doc.Webhooks = map[string]*huma.PathItem{}
	for event, summary := range happenings {
		body := reflect.TypeFor[MessageEvent]()
		if event == inbox.EventHeld {
			body = reflect.TypeFor[HeldEvent]()
		}
		doc.Webhooks[event] = &huma.PathItem{Post: &huma.Operation{
			OperationID: event, Tags: []string{tagWebhooks}, Summary: summary,
			Description: "Signed under the Standard Webhooks scheme. Answer a 2xx status within 15 seconds; 410 disables the webhook, and anything else is tried again.",
			Parameters:  signed,
			RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: doc.Components.Schemas.Schema(body, true, "")}}},
			Responses:   map[string]*huma.Response{"2XX": {Description: "Taken"}, "410": {Description: "The endpoint is gone, which disables the webhook"}},
		}}
	}
	doc.Webhooks[inbox.EventScreening] = &huma.PathItem{Post: &huma.Operation{
		OperationID: inbox.EventScreening, Tags: []string{tagWebhooks}, Summary: "A message arrives, and the screening program may ask to hold it",
		Description: "Signed as the other events are. It is asked once, before the message is stored, and has the seconds that a person chose. Only hold and none count, and no answer lets a held message pass.",
		Parameters:  signed,
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: doc.Components.Schemas.Schema(reflect.TypeFor[ScreeningEvent](), true, "")}}},
		Responses:   map[string]*huma.Response{"200": {Description: "What it asks for", Content: map[string]*huma.MediaType{"application/json": {Schema: doc.Components.Schemas.Schema(reflect.TypeFor[ScreeningReply](), true, "")}}}},
	}}
}

// lost answers a path or a method the API does not have.
func (s *server) lost(v1 *http.ServeMux) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		allowed := ""
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			probe := r.Clone(r.Context())
			probe.Method = method
			if _, pattern := v1.Handler(probe); pattern != "/v1/" {
				allowed += ", " + method
			}
		}
		if allowed == "" {
			problem(http.StatusNotFound, "not_found", "there is no such path; "+s.Config.PublicURL+"/openapi.json lists them").write(w)
			return
		}
		w.Header().Set("Allow", allowed[2:])
		problem(http.StatusMethodNotAllowed, "method_not_allowed", "this path answers "+allowed[2:]).write(w)
	}
}
