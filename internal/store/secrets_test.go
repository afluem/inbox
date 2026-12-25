package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestSecretsOfEachSender(t *testing.T) {
	ctx, db := t.Context(), open(t)
	fill(t, db, 1, 0)
	now := time.UnixMilli(1_800_000_000_000)
	n := 0
	add := func(from string, trusted bool, result, status string, values ...string) {
		t.Helper()
		n++
		m := Message{ID: fmt.Sprintf("msg_%d", n), InboxID: "inb_0", ThreadID: "thr_a", Direction: Inbound, Status: status, From: from, HeaderID: fmt.Sprintf("%d@test", n), CreatedAt: now,
			Detail: Detail{To: []Address{}, Secrets: values, Trusted: trusted, Authentication: Authentication{Result: result}}}
		if err := db.Write(ctx, func(q Q) error { return InsertMessage(ctx, q, m) }); err != nil {
			t.Fatal(err)
		}
	}
	add("ana@partner.example", true, "pass", Received, "trusted-1")
	add("ops@vendor.example", false, "pass", Received, "vendor-1", "vendor-2")
	add("rui@mail.example", false, "pass", Received, "shared-1")
	add("x@held.example", false, "pass", Held, "held-1")
	add("x@held.example", false, "pass", Rejected, "rejected-1")
	flood := make([]string, 20)
	for i := range 20 {
		for k := range flood {
			flood[k] = fmt.Sprintf("flood-%d-%d", i, k)
		}
		add("x@flood.example", false, "pass", Received, flood...)
		add("mallory@mail.example", false, "pass", Received, flood...)
		add("ops@vendor.example", false, "none", Received, flood...)
	}
	list, err := Secrets(ctx, db.Read(), "inb_0", 250)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 250 || list[0] != (Kept{"trusted-1", Origin{"msg_1", "thr_a"}}) {
		t.Fatalf("%d values, the first one %+v", len(list), list[0])
	}
	from := map[string]int{}
	for _, k := range list {
		from[k.From.ID]++
	}
	if !slices.Contains(list, Kept{"vendor-1", Origin{"msg_2", "thr_a"}}) || !slices.Contains(list, Kept{"vendor-2", Origin{"msg_2", "thr_a"}}) || !slices.Contains(list, Kept{"shared-1", Origin{"msg_3", "thr_a"}}) || from["msg_4"]+from["msg_5"] > 0 {
		t.Errorf("a flood pushes out what another sender gave, or held mail counts: %v", from)
	}
}
