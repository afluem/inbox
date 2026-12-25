package httpapi

import (
	"context"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// Suppression is an address that gets no mail from the instance.
type Suppression struct {
	Address   string    `json:"address" example:"ana@example.com" doc:"The address"`
	Reason    string    `json:"reason" enum:"bounce,complaint,manual" doc:"bounce: a message came back because the address does not exist. complaint: its owner reported a message as spam. manual: an administrator added it"`
	Detail    string    `json:"detail,omitempty" doc:"What the other server answered, or the note of who added it"`
	MessageID string    `json:"message_id,omitempty" doc:"The message that came back"`
	CreatedBy string    `json:"created_by" doc:"Who added it; the instance itself is instance"`
	CreatedAt time.Time `json:"created_at" doc:"Since when it gets none"`
}

// SuppressionList is a page of the addresses that get no mail.
type SuppressionList struct {
	Data       []Suppression `json:"data" doc:"The addresses, in order"`
	NextCursor string        `json:"next_cursor,omitempty" doc:"The cursor of the next page, absent on the last"`
}

// NewSuppression is an address to send no mail to.
type NewSuppression struct {
	Address string `json:"address" maxLength:"254" example:"ana@example.com" doc:"The address"`
	Note    string `json:"note,omitempty" maxLength:"1000" doc:"Why"`
}

// AddressPath names an address.
type AddressPath struct {
	Address string `path:"address" example:"ana@example.com" doc:"The address"`
}

// Pause is an agent, an API key or a domain that sends nothing without a
// person.
type Pause struct {
	Kind    string    `json:"kind" enum:"actor,domain" doc:"actor: a connected agent or an API key. domain: every agent and API key that writes from an inbox of the domain"`
	Subject string    `json:"subject" doc:"The id of the agent or the API key, or the name of the domain"`
	Name    string    `json:"name" doc:"Its name"`
	Reason  string    `json:"reason" doc:"Why"`
	At      time.Time `json:"at" doc:"Since when"`
}

// Returns count the mail that came back in the last 24 hours.
type Returns struct {
	Hard       int `json:"hard" doc:"Messages to addresses that do not exist, which get no more"`
	Disabled   int `json:"disabled" doc:"Messages to mailboxes that are off; after the second the address gets no more"`
	Complaints int `json:"complaints" doc:"Messages reported as spam"`
	Refusals   int `json:"refusals" doc:"Messages refused for the sender or for what they say, such as a domain without DKIM. They say nothing against the address, and something about the domain that sends"`
}

// Health is how the mail that leaves is received.
type Health struct {
	Returns Returns `json:"returns" doc:"What came back in the last 24 hours"`
	Pauses  []Pause `json:"pauses" doc:"What sends nothing without a person since too much of its mail came back"`
	Gmail   []Gmail `json:"gmail,omitempty" doc:"How much mail left for gmail.com and googlemail.com in the last 24 hours, by domain, the one with most first"`
}

// Gmail counts the mail of a domain to personal accounts of Gmail.
type Gmail struct {
	Domain   string `json:"domain" example:"example.com" doc:"The name somebody registered. The domains under it count together, as Google counts them"`
	Messages int    `json:"messages" doc:"How many messages written in the last 24 hours left, one for each recipient"`
	Limit    int    `json:"limit" example:"5000" doc:"Past about this many in 24 hours Google treats the domain as a bulk sender, for good"`
	Near     bool   `json:"near" doc:"It sent 4,000 or more, so look at what Google asks of a bulk sender before it passes the limit"`
}

func gmailView(g inbox.ToGmail) Gmail { return Gmail(g) }

func suppressionView(v store.Suppression) Suppression {
	return Suppression{v.Address, v.Reason, v.Detail, v.MessageID, v.By, v.CreatedAt}
}

func pauseView(p store.Pause) Pause { return Pause(p) }

func (s *server) suppressions(api huma.API) {
	add(s, api, route{"GET", "/v1/suppressions", "listSuppressions", admin, tagConsole, "List the addresses that get no mail", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		Q      string `query:"q" doc:"Part of the address"`
		Cursor string `query:"cursor" doc:"next_cursor of the previous page"`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"25" doc:"How many to return"`
	}) (*out[SuppressionList], error) {
		list, err := s.Suppressions(ctx, a, r.Q, r.Cursor, r.Limit+1)
		v := SuppressionList{Data: views(list[:min(len(list), r.Limit)], suppressionView)}
		if len(list) > r.Limit {
			v.NextCursor = list[r.Limit-1].Address
		}
		return answer(v, err)
	})
	add(s, api, route{"POST", "/v1/suppressions", "suppressAddress", admin, tagConsole, "Send no more mail to an address", 201, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *in[NewSuppression]) (*out[Suppression], error) {
		v, err := s.Suppress(ctx, a, r.Body.Address, r.Body.Note)
		return answer(suppressionView(v), err)
	})
	add(s, api, route{"DELETE", "/v1/suppressions/{address}", "allowAddress", admin, tagConsole, "Let an address get mail again", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *AddressPath) (*nothing, error) {
		return nil, s.Unsuppress(ctx, a, r.Address)
	})
	add(s, api, route{"GET", "/v1/sending/health", "getSendingHealth", admin, tagConsole, "Get what came back and what is paused", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[Health], error) {
		back, err := s.Returned(ctx, a)
		if err != nil {
			return nil, err
		}
		pauses, err := s.Pauses(ctx, a)
		if err != nil {
			return nil, err
		}
		gmail, err := s.Bulk(ctx, a)
		return answer(Health{Returns{back[store.ReturnHard], back[store.ReturnDisabled], back[store.ReturnComplaint], back[store.ReturnRefusal]}, views(pauses, pauseView), views(gmail, gmailView)}, err)
	})
	add(s, api, route{"DELETE", "/v1/sending/pauses/{kind}/{subject}", "resumeSending", admin, tagConsole, "Let an agent, an API key or a domain send again", 204, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		Kind    string `path:"kind" enum:"actor,domain" doc:"The kind of the pause"`
		Subject string `path:"subject" doc:"The subject of the pause"`
	}) (*nothing, error) {
		return nil, s.Resume(ctx, a, r.Kind, r.Subject)
	})
}
