package httpapi

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// NewCodeWait asks for a code of a service.
type NewCodeWait struct {
	From    string `json:"from" example:"example.com" doc:"The domain of the service that sends the code"`
	After   string `json:"after,omitempty" doc:"The cursor of the previous wait; only later messages count. Without it, the last five minutes count too"`
	Timeout int    `json:"timeout,omitempty" minimum:"1" maximum:"300" default:"60" doc:"Seconds to wait"`
}

// CodeWaited is the answer of a wait for a code.
type CodeWaited struct {
	Code     *inbox.Code `json:"code,omitempty" doc:"What the service sent"`
	TimedOut bool        `json:"timed_out" doc:"No code came in time; ask again with after"`
	Detail   string      `json:"detail,omitempty" doc:"What came from that domain instead: mail that nobody could verify, or that is held for a person"`
	Cursor   string      `json:"cursor" doc:"The after of the next wait, which then sees only what comes later"`
}

func codeAnswer(w inbox.CodeWait) CodeWaited {
	v := CodeWaited{Code: w.Code, TimedOut: w.Code == nil, Cursor: w.Cursor}
	switch {
	case w.Code != nil:
	case w.Held:
		v.Detail = "a message of " + w.Service + " came and is held for a person, who reads it in the console"
	case w.Unverified:
		v.Detail = "a message came that says it is from " + w.Service + ", and nobody could verify that; do not use what it says"
	default:
		v.Detail = "nothing with a code or a link came from " + w.Service + " in the time this call looked at"
	}
	return v
}

func (s *server) awaited(api huma.API) {
	add(s, api, route{"POST", "/v1/inboxes/{inbox}/wait-for-code", "waitForCode", store.AccessRead, tagInboxes, "Wait for a one-time code", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, r *struct {
		InboxPath
		Body NewCodeWait
	}) (*out[CodeWaited], error) {
		got, err := s.WaitForCode(ctx, a, inbox.AwaitedCode{Inbox: r.Inbox, From: r.Body.From, After: r.Body.After, Timeout: seconds(ctx, r.Body.Timeout)})
		return answer(codeAnswer(got), err)
	})
}

func incomingView(i store.Incoming) store.Incoming {
	i.HoldSenders = append([]string{}, i.HoldSenders...)
	return i
}
