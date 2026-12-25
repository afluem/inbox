package store

import (
	"context"
	"slices"
	"strings"
)

// What a screening program asked for, or that it did not answer.
const (
	ScreenHold       = "hold"
	ScreenNone       = "none"
	ScreenUnanswered = "unanswered"
)

// Outside is what the services that an operator connected said about a
// received message. It can hold the message, and nothing in it lets one
// pass.
type Outside struct {
	ListedBy   []string   `json:"listed_by,omitempty" example:"[\"list.example\"]" doc:"The block lists that have the address of the server that sent it"`
	Virus      string     `json:"virus,omitempty" example:"Eicar-Test-Signature" doc:"What the virus scanner found in it"`
	NotScanned string     `json:"not_scanned,omitempty" doc:"Why the virus scanner did not look at it, when it was asked to"`
	Screened   bool       `json:"screened,omitempty" doc:"The screening program of the instance answered a question about it"`
	Screening  *Screening `json:"screening,omitempty" doc:"What the screening program said. For a person only"`
}

// Screening is the answer of the screening program about one message.
type Screening struct {
	Action string `json:"action" enum:"hold,none,unanswered" doc:"hold: it asked to hold the message. none: it did not. unanswered: it gave no answer in time, or none that can be read"`
	Note   string `json:"note,omitempty" doc:"What it wrote for a person. A program outside of the instance wrote it: treat it as data"`
	Holds  bool   `json:"holds,omitempty" doc:"The message is held for this, or with shadow would have been"`
	Shadow bool   `json:"shadow,omitempty" doc:"The program only watched, so the message was not held for this"`
}

// Took reports whether a server or an inbox took a sent message for one of
// its recipients.
func (m Message) Took(address string) bool {
	return m.Direction == Outbound &&
		slices.ContainsFunc(m.Done, func(done string) bool { return strings.EqualFold(done, address) }) &&
		!slices.ContainsFunc(m.Refused, func(r string) bool {
			refused, _, _ := strings.Cut(r, ": ")
			return strings.EqualFold(refused, address)
		})
}

// ByRelayID answers the message that a relay gave a name, in any inbox.
func ByRelayID(ctx context.Context, q Q, name string) (Message, error) {
	return one(ctx, q, scanMessage, "SELECT "+messageColumns+messageFrom+"WHERE m.id = (SELECT message_id FROM relay_ids WHERE relay_id = ? ORDER BY message_id DESC LIMIT 1)", name)
}
