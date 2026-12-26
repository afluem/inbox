package store

import (
	"errors"
	"testing"
)

func TestLabelOfAnOlderInbox(t *testing.T) {
	db, ctx := open(t), t.Context()
	fill(t, db, 1, 0)
	back := errors.New("undo")
	err := db.Write(ctx, func(q Q) error {
		if _, err := q.ExecContext(ctx, `UPDATE inboxes SET outgoing = '{"links":["docs.example.com"],"answers_carry":false,"after_reading":"unverified","kinds":["card"],"words":[]}'`); err != nil {
			return err
		}
		i, err := GetInbox(ctx, q, "inb_0")
		if err != nil || i.Outgoing.Label != (Label{When: LabelOff}) {
			t.Errorf("it has %+v, %v", i.Outgoing.Label, err)
		}
		if err := DeleteInbox(ctx, q, "inb_0"); err != nil {
			return err
		}
		again := Inbox{Address: i.Address, Outgoing: NewOutgoing()}
		if past, err := PastRules(ctx, q, &again); err != nil || !past || !again.Outgoing.Same(i.Outgoing) {
			t.Errorf("it comes back with %+v, %v", again.Outgoing, err)
		}
		return back
	})
	if !errors.Is(err, back) {
		t.Fatal(err)
	}
}
