package httpapi

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

// ReportedReturns are what a sending service said became of messages.
type ReportedReturns struct {
	Events []ReportedReturn `json:"events" minItems:"1" maxItems:"500" doc:"The events, in any order. One that was sent before counts once"`
}

// ReportedReturn is one message that came back or that its recipient
// reported.
type ReportedReturn struct {
	Type      string `json:"type" enum:"bounce,complaint" doc:"bounce: the message did not reach the address. complaint: its owner reported it as spam"`
	Address   string `json:"address" maxLength:"254" example:"ana@example.com" doc:"The recipient"`
	MessageID string `json:"message_id" maxLength:"998" example:"msg_06f0k3m8x1@inbox.example.com" doc:"The Message-ID of the message, or the id the service gave when it took it"`
	Status    string `json:"status,omitempty" maxLength:"20" example:"5.1.1" doc:"The enhanced status code of a bounce (RFC 3463). 5.1.1 is an address that does not exist, which gets no more mail. Without it the address stays"`
	Detail    string `json:"detail,omitempty" maxLength:"2000" doc:"What the server of the recipient answered"`
}

// CountedReturns is how many events were about mail of the instance.
type CountedReturns struct {
	Counted int `json:"counted" doc:"Events about a message and a recipient that this instance sent"`
	Ignored int `json:"ignored" doc:"The others, which change nothing"`
}

func (s *server) reported(api huma.API) {
	op := route{"POST", "/v1/returns", "reportReturns", store.AccessReturns, tagMessages, "Report mail that came back at the service that sends it", 200, smallBody, nil}
	add(s, api, op, func(ctx context.Context, a inbox.Actor, r *in[ReportedReturns]) (*out[CountedReturns], error) {
		list := views(r.Body.Events, func(e ReportedReturn) inbox.Report { return inbox.Report(e) })
		n, err := s.Report(ctx, a, list)
		return answer(CountedReturns{n, len(list) - n}, err)
	})
}
