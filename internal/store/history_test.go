package store

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHistoryIsOnlyAddedTo(t *testing.T) {
	db := open(t)
	fill(t, db, 1, 3)
	ctx := t.Context()
	write := func(run func(Q) error) error { return db.Write(ctx, run) }
	for _, kind := range []string{KindReceived, KindHeld} {
		e := Event{MessageID: "msg_0_1", At: time.Now(), Kind: kind, ActorKind: "system", ActorName: "instance", Evidence: Evidence{Reason: "why", Replies: []Reply{{Code: 550, Enhanced: "5.1.1"}}}}
		if err := write(func(q Q) error { return InsertEvent(ctx, q, e) }); err != nil {
			t.Fatal(err)
		}
	}
	kinds := func(id string) string {
		list, err := ListEvents(ctx, db.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range list {
			out = append(out, e.Kind)
			if e.Evidence.Reason != "why" || !slices.Equal(e.Evidence.Replies, []Reply{{Code: 550, Enhanced: "5.1.1"}}) {
				t.Errorf("the evidence is %+v", e.Evidence)
			}
		}
		return strings.Join(out, " ")
	}
	for name, query := range map[string]string{
		"an update": "UPDATE message_events SET kind = 'released' WHERE message_id = 'msg_0_1'",
		"a delete":  "DELETE FROM message_events WHERE message_id = 'msg_0_1'",
	} {
		err := write(func(q Q) error { _, err := q.ExecContext(ctx, query); return err })
		if err == nil || !strings.Contains(err.Error(), "the history of a message") {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	if err := write(func(q Q) error { return InsertEvent(ctx, q, Event{MessageID: "msg_none", Kind: KindReceived}) }); err == nil {
		t.Error("an event of no message was stored")
	}
	if got := kinds("msg_0_1"); got != "received held" {
		t.Errorf("the history is %q", got)
	}

	m, err := GetMessage(ctx, db.Read(), "msg_0_1")
	if err != nil {
		t.Fatal(err)
	}
	created := m.CreatedAt
	m.Status, m.DecidedAt = Held, created.Add(time.Hour)
	if err := write(func(q Q) error { return MoveLast(ctx, q, &m) }); err != nil {
		t.Fatal(err)
	}
	moved, err := GetMessage(ctx, db.Read(), "msg_0_1")
	if err != nil || moved.Seq != 4 || moved.Status != Held || !moved.CreatedAt.Equal(created) || !moved.DecidedAt.Equal(created.Add(time.Hour).Truncate(time.Millisecond)) {
		t.Errorf("moved: %+v, %v", moved, err)
	}
	if got := kinds("msg_0_1"); got != "received held" {
		t.Errorf("after the move the history is %q", got)
	}
	found, err := ListMessages(ctx, db.Read(), Filter{Query: "hello", Limit: 5})
	if err != nil || len(found) != 3 || found[0].ID != "msg_0_1" {
		t.Errorf("a search finds %d messages, %v; want the moved one first of 3", len(found), err)
	}
	if n, err := NewestBefore(ctx, db.Read(), "inb_0", created.Add(time.Minute)); err != nil || n != 3 {
		t.Errorf("the newest before the move is %d, %v; want 3", n, err)
	}

	if err := write(func(q Q) error { return DeleteMessage(ctx, q, moved) }); err != nil {
		t.Fatal(err)
	}
	if got := kinds("msg_0_1"); got != "" {
		t.Errorf("after its message was deleted the history is %q", got)
	}
	next := Message{ID: "msg_next", InboxID: "inb_0", ThreadID: "thr_next", Direction: Inbound, Status: Received, HeaderID: "next@x", CreatedAt: time.Now()}
	if err := write(func(q Q) error { return InsertMessage(ctx, q, next) }); err != nil {
		t.Fatal(err)
	}
	if got, err := GetMessage(ctx, db.Read(), "msg_next"); err != nil || got.Seq != 5 {
		t.Errorf("the next message has seq %d, %v; want 5, after the one that was moved and deleted", got.Seq, err)
	}
}
