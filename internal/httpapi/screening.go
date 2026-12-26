package httpapi

import (
	"context"
	"math"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
)

// ScreeningHook is the program that is asked about received mail before an
// agent can read it.
type ScreeningHook struct {
	URL        string           `json:"url" doc:"Where the questions go; empty when no program is set"`
	Inboxes    []string         `json:"inboxes" doc:"The ids of the inboxes whose mail it is asked about; empty is every inbox"`
	Timeout    int              `json:"timeout" doc:"How many seconds it has to answer"`
	Unanswered string           `json:"unanswered" enum:"let,hold" doc:"What becomes of a message when it does not answer. let: it goes on as without the program. hold: it is held for a person"`
	Shadow     bool             `json:"shadow" doc:"It only watches: the instance notes what it would have held, and holds nothing for it"`
	Secret     string           `json:"secret,omitempty" doc:"What signs the questions, in the answer that made it and never again"`
	Problem    string           `json:"problem,omitempty" doc:"Why no question can be signed"`
	CreatedAt  *time.Time       `json:"created_at,omitempty" doc:"When it was set"`
	Last       *ScreeningAnswer `json:"last,omitempty" doc:"The last question since the instance started"`
}

// ScreeningAnswer is what the program said to one question.
type ScreeningAnswer struct {
	At      time.Time `json:"at" doc:"When it was asked"`
	Seconds float64   `json:"seconds" doc:"How long it took"`
	Action  string    `json:"action" enum:"hold,none,unanswered" doc:"What it asked for. unanswered: it gave no answer in time, or none that can be read"`
	Note    string    `json:"note,omitempty" doc:"What it wrote for a person"`
	Problem string    `json:"problem,omitempty" doc:"Why it is unanswered, or what the instance did not take of the answer"`
}

// NewScreeningHook is a program to ask about received mail.
type NewScreeningHook struct {
	URL        string   `json:"url" maxLength:"2000" example:"https://screening.example.com/inbox" doc:"An https address. One in a private network needs INBOX_WEBHOOK_PRIVATE_NETWORKS=true"`
	Inboxes    []string `json:"inboxes,omitempty" doc:"The ids or addresses of the inboxes whose mail it is asked about; without it, all"`
	Timeout    int      `json:"timeout,omitempty" minimum:"1" maximum:"10" default:"5" doc:"How many seconds it has to answer. Who sends the message waits for it"`
	Unanswered string   `json:"unanswered,omitempty" enum:"let,hold" default:"let" doc:"What becomes of a message when it does not answer"`
	Shadow     bool     `json:"shadow,omitempty" doc:"Only note what it would have held"`
}

// ScreeningSecret is a new secret that signs the questions.
type ScreeningSecret struct {
	Secret string `json:"secret" doc:"The secret, shown once"`
}

type (
	// ScreeningEvent is what the screening program receives.
	ScreeningEvent struct {
		Type      string         `json:"type" enum:"message.screening" doc:"The event"`
		Timestamp time.Time      `json:"timestamp" doc:"When it was asked"`
		Data      inbox.Question `json:"data" doc:"The message, with what its inbox masks left out"`
	}
	// ScreeningReply is what the screening program may answer.
	ScreeningReply struct {
		Action string `json:"action" enum:"hold,none" doc:"hold keeps the message for a person. Any other value counts as none"`
		Note   string `json:"note,omitempty" maxLength:"200" doc:"What a person should know"`
	}
)

func screeningView(v inbox.Screening, secret string) ScreeningHook {
	out := ScreeningHook{URL: v.URL, Inboxes: v.Inboxes, Timeout: v.Timeout, Unanswered: v.Unanswered, Shadow: v.Shadow, Secret: secret, Problem: v.Problem, CreatedAt: used(v.CreatedAt)}
	if v.Last != nil {
		out.Last = new(askedView(*v.Last))
	}
	return out
}

func askedView(a inbox.Asked) ScreeningAnswer {
	return ScreeningAnswer{a.At, math.Round(a.Took.Seconds()*100) / 100, a.Action, a.Note, a.Problem}
}

func (s *server) screening(api huma.API) {
	add(s, api, route{"GET", "/v1/screening", "getScreening", admin, tagWebhooks, "Get the screening program", 200, 0, nil}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[ScreeningHook], error) {
		v, err := s.Screening(ctx, a)
		return answer(screeningView(v, ""), err)
	})
	add(s, api, route{"PUT", "/v1/screening", "setScreening", admin, tagWebhooks, "Set the program that is asked about received mail", 200, 0, []int{404}}, func(ctx context.Context, a inbox.Actor, r *in[NewScreeningHook]) (*out[ScreeningHook], error) {
		v, secret, err := s.SetScreening(ctx, a, inbox.NewScreening(r.Body))
		return answer(screeningView(v, secret), err)
	})
	add(s, api, route{"DELETE", "/v1/screening", "stopScreening", admin, tagWebhooks, "Ask no screening program", 204, 0, []int{404}}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*nothing, error) {
		return nil, s.StopScreening(ctx, a)
	})
	add(s, api, route{"POST", "/v1/screening/secret", "newScreeningSecret", admin, tagWebhooks, "Make a new secret for the screening program", 200, 0, []int{404}}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[ScreeningSecret], error) {
		secret, err := s.RenewScreeningSecret(ctx, a)
		return answer(ScreeningSecret{secret}, err)
	})
	add(s, api, route{"POST", "/v1/screening/test", "testScreening", admin, tagWebhooks, "Ask the screening program about a message made up for it", 200, 0, []int{404}}, func(ctx context.Context, a inbox.Actor, _ *nothing) (*out[ScreeningAnswer], error) {
		v, err := s.TestScreening(ctx, a)
		return answer(askedView(v), err)
	})
}
