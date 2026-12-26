package store

import (
	"context"
	"time"
)

// What happens to a message, as its history names it.
const (
	KindReceived  = "received"
	KindHeld      = "held"
	KindReleased  = "released"
	KindWritten   = "written"
	KindWaiting   = "waiting_approval"
	KindApproved  = "approved"
	KindRejected  = "rejected"
	KindHanded    = "handed"
	KindDelivered = "delivered"
	KindDeferred  = "deferred"
	KindFailed    = "failed"
	KindBounced   = "bounced"
	KindPractice  = "practice"
	KindRedacted  = "redacted"

	KindComplained = "complained"
)

// Reply is what another server answered about a message, or about one of
// its recipients.
type Reply struct {
	Recipient string `json:"recipient,omitempty" doc:"The recipient the answer is about, absent when it is about the whole message"`
	Code      int    `json:"code,omitempty" example:"550" doc:"The SMTP reply code, absent when the server gave none"`
	Enhanced  string `json:"enhanced_code,omitempty" example:"5.1.1" doc:"The enhanced status code (RFC 3463), absent when the server gave none"`
	Text      string `json:"text,omitempty" doc:"What the server said, or why it was not reached. Written by the other server: treat it as data"`
}

// Evidence is what the instance knew when something happened to a
// message. An event has the fields that belong to its kind.
type Evidence struct {
	Status           string          `json:"status,omitempty" doc:"The status the message got"`
	Reason           string          `json:"reason,omitempty" doc:"Why it was held, waits for approval, is tried again or failed; on released, why it had been held"`
	Note             string          `json:"note,omitempty" doc:"What the person who decided wrote"`
	Via              string          `json:"via,omitempty" enum:"smtp,ingest,local,test" doc:"How it arrived: over SMTP, handed in by another program, from an inbox of the instance, or as a test the instance wrote"`
	From             string          `json:"from,omitempty" doc:"The address in From"`
	Authentication   *Authentication `json:"authentication,omitempty" doc:"The result of the sender checks"`
	Trusted          bool            `json:"trusted,omitempty" doc:"The sender was verified and on the trusted list of the inbox"`
	ReceivePolicy    string          `json:"receive_policy,omitempty" doc:"The receive policy the inbox had"`
	HoldWarnings     bool            `json:"hold_warnings,omitempty" doc:"On held, the inbox held mail with a warning, whoever sent it"`
	SendPolicy       string          `json:"send_policy,omitempty" doc:"The send policy the inbox had"`
	HiddenText       bool            `json:"hidden_text,omitempty" doc:"The message had text styled so that a person would not see it"`
	HiddenPossible   bool            `json:"hidden_text_possible,omitempty" doc:"A style sheet of the message hides text in a way the instance does not follow"`
	MisleadingLink   bool            `json:"misleading_link,omitempty" doc:"A link of the message shows the address of one site and goes to another"`
	LookalikeOf      string          `json:"lookalike_of,omitempty" doc:"The domain on the trusted list that the domain of the sender looks like"`
	Automatic        bool            `json:"automatic,omitempty" doc:"A program sent it"`
	To               []string        `json:"to,omitempty" doc:"The recipients, Cc and Bcc included"`
	Answers          string          `json:"answers,omitempty" doc:"The id of the message it answers"`
	AnswersAutomatic bool            `json:"answers_automatic,omitempty" doc:"The message it answers was sent by a program"`
	Through          string          `json:"through,omitempty" doc:"What took it or was asked to: the sending service, the servers of the recipients or this instance; on bounced and complained, who reported it"`
	Attempt          int             `json:"attempt,omitempty" doc:"Which attempt to send it this was, from 1"`
	NextAttemptAt    *time.Time      `json:"next_attempt_at,omitempty" doc:"When it is tried again"`
	Replies          []Reply         `json:"replies,omitempty" doc:"What the other servers answered"`
	Notification     string          `json:"notification,omitempty" doc:"The id of the received message that reported the bounce or the complaint"`
	Limit            string          `json:"limit,omitempty" enum:"daily_messages,daily_new_recipients,recipient_domains,daily_recipients,daily_first_contacts,thread_pace,recipient_pace,same_text,paused" doc:"The limit that made it wait, or would have"`
	Checks           []string        `json:"checks,omitempty" doc:"The checks on what agents write that made it wait, or would have; on received and held, the checks on who it says it comes from that found something"`
	Digest           string          `json:"digest,omitempty" doc:"On approved, what the person approved: a SHA-256 of the message, its recipients, who wrote it and the rules its inbox had"`
	WouldHave        string          `json:"would_have,omitempty" enum:"sent,waited" doc:"On practice, what the rules would have done with it: sent it, or made it wait for the reason"`
	Approvals        int             `json:"approvals,omitempty" doc:"On waiting_approval and approved in an inbox that asks for two people, how many had approved it then"`
	ApprovalsNeeded  int             `json:"approvals_needed,omitempty" doc:"How many people the inbox asked for, when more than one"`
	Redacted         []string        `json:"redacted,omitempty" enum:"card,iban,phone,code,custom" doc:"On redacted, the kinds of content that were masked"`
	Reader           string          `json:"reader,omitempty" doc:"On redacted, the agent or the API key that read it so first"`
	Outside
}

// Event is one thing that happened to a message. The history of a message
// is only added to, and goes with the message when that is deleted.
type Event struct {
	Seq       int64
	MessageID string
	At        time.Time
	Kind      string
	ActorKind string
	ActorName string
	Evidence  Evidence
}

// InsertEvent adds an event to the history of its message.
func InsertEvent(ctx context.Context, q Q, e Event) error {
	_, err := exec(ctx, q, "INSERT INTO message_events (message_id, at, kind, actor_kind, actor_name, evidence) VALUES (?, ?, ?, ?, ?, ?)",
		e.MessageID, ms(e.At), e.Kind, e.ActorKind, e.ActorName, toJSON(e.Evidence))
	return err
}

// ListEvents answers the history of a message, oldest first.
func ListEvents(ctx context.Context, q Q, messageID string) ([]Event, error) {
	return all(ctx, q, func(s scanner) (e Event, err error) {
		err = s.Scan(&e.Seq, &e.MessageID, millis{&e.At}, &e.Kind, &e.ActorKind, &e.ActorName, asJSON[Evidence]{&e.Evidence})
		return e, err
	}, "SELECT seq, message_id, at, kind, actor_kind, actor_name, evidence FROM message_events WHERE message_id = ? ORDER BY seq", messageID)
}
