package httpapi

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

const inPractice = "This inbox is in practice: the message was kept and did not leave, and it never will. would_have says what the rules would have done with it."

const partsRemoved = "The inbox masks parts of its mail before you read it. Words in brackets such as [card number removed] stand where they were, and redacted names the kinds. A person reads the original in the console."

const filesWithheld = "The inbox cannot mask the files that say withheld, so only a person can open them, at the url."

const searchIncomplete = " What an inbox masks changed and its mail is being indexed again, so older mail may be missing from this search for a moment."

// Usage is what an agent or an API key wrote in the last 24 hours.
type Usage struct {
	Messages      int `json:"messages" doc:"The messages it wrote, without those a person rejected"`
	NewRecipients int `json:"new_recipients" doc:"The addresses it wrote to that never wrote to the inbox"`
}

// Remaining is what the limits leave an agent or an API key for now.
type Remaining struct {
	Messages      *int `json:"messages,omitempty" doc:"How many more messages go out without waiting for its daily_messages limit; absent without that limit"`
	NewRecipients *int `json:"new_recipients,omitempty" doc:"How many more new recipients it may write to; absent without that limit"`
}

// LimitChanges replace the limits of an API key or a connected agent.
type LimitChanges struct {
	Limits store.Limits `json:"limits" doc:"All its limits; one that is absent is lifted"`
}

// InstanceChanges are the settings of the instance to change.
type InstanceChanges struct {
	NoticeAddress    *string `json:"notice_address,omitempty" maxLength:"320" doc:"Where the instance writes when a message starts to wait for approval or is held; empty stops the notices"`
	PasskeysRequired *bool   `json:"passkeys_required,omitempty" doc:"Whether the instance asks everyone for a passkey. Turning it on takes a passkey of your own, and stops at once everybody who has none until they add one"`
}

func usageView(u store.Usage) Usage { return Usage{u.Messages, u.NewRecipients} }

func remaining(l store.Limits, u store.Usage) Remaining {
	var r Remaining
	if l.DailyMessages != nil {
		r.Messages = new(max(*l.DailyMessages-u.Messages, 0))
	}
	if l.DailyNewRecipients != nil {
		r.NewRecipients = new(max(*l.DailyNewRecipients-u.NewRecipients, 0))
	}
	return r
}

func redactionsView(r store.Redactions) store.Redactions {
	return store.Redactions{Kinds: append([]string{}, r.Kinds...), Patterns: append([]string{}, r.Patterns...), UnmaskedFiles: r.UnmaskedFiles}
}

func outgoingView(o store.Outgoing) store.Outgoing {
	o.Links, o.Kinds, o.Words = append([]string{}, o.Links...), append([]string{}, o.Kinds...), append([]string{}, o.Words...)
	return o
}

func agentView(g store.Grant, u store.Usage) ConnectedAgent {
	return ConnectedAgent{g.ID, g.ClientName, g.Access, g.Inboxes, g.Limits, usageView(u), g.CreatedAt, used(g.LastUsedAt)}
}

func (s *server) control(api huma.API) {
	add(s, api, route{"PATCH", "/v1/instance", "updateInstance", admin, tagConsole, "Change the settings of the instance", 200, 0, []int{409}}, func(ctx context.Context, a inbox.Actor, r *in[InstanceChanges]) (*out[Instance], error) {
		if r.Body.NoticeAddress != nil {
			if _, err := s.SetNoticeAddress(ctx, a, *r.Body.NoticeAddress); err != nil {
				return nil, err
			}
		}
		if r.Body.PasskeysRequired != nil {
			if err := s.RequirePasskeys(ctx, a, *r.Body.PasskeysRequired); err != nil {
				return nil, err
			}
		}
		return answer(s.instance(ctx, a))
	})
	add(s, api, route{"PATCH", "/v1/keys/{id}", "updateKey", admin, tagConsole, "Change the limits of an API key", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body LimitChanges
	}) (*out[Key], error) {
		k, err := s.SetKeyLimits(ctx, a, r.ID, r.Body.Limits)
		if err != nil {
			return nil, err
		}
		usage, err := s.Usage(ctx, a)
		return answer(keyView(k, usage[k.ID]), err)
	})
	add(s, api, route{"PATCH", "/v1/agents/{id}", "updateAgent", admin, tagConsole, "Change the limits of a connected agent", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		ByID
		Body LimitChanges
	}) (*out[ConnectedAgent], error) {
		g, err := s.SetAgentLimits(ctx, a, r.ID, r.Body.Limits)
		if err != nil {
			return nil, err
		}
		usage, err := s.Usage(ctx, a)
		return answer(agentView(g, usage[g.ID]), err)
	})
}
