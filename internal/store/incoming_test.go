package store

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestNamesOfAnOlderDatabase(t *testing.T) {
	path, ctx := filepath.Join(t.TempDir(), "inbox.db"), t.Context()
	every := migrations
	migrations = every[:slices.Index(every, incoming)]
	defer func() { migrations = every }()
	old, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	err = old.Write(ctx, func(q Q) error {
		_, err := q.ExecContext(ctx, `
			INSERT INTO domains (name, created_at) VALUES ('inbox.example', 1);
			INSERT INTO inboxes (id, address, domain, name, receive_policy, send_policy, daily_limit, created_by, created_at) VALUES
				('inb_1', 'agent@inbox.example', 'inbox.example', '', 'anyone', 'approval', 1, 'x', 1);
			INSERT INTO messages (id, inbox_id, thread_id, direction, status, from_address, subject, preview, header_id, created_at, detail, text) VALUES
				('msg_1', 'inb_1', 'thr_1', 'inbound', 'received', 'Joao@example.com', '', '', '1', 1, '{"from_name":"João Silva","authentication":{"result":"pass"}}', ''),
				('msg_2', 'inb_1', 'thr_1', 'inbound', 'received', 'ana@example.com', '', '', '2', 2, '{"from_name":"Souza, Ana","authentication":{"result":"pass"}}', ''),
				('msg_3', 'inb_1', 'thr_1', 'inbound', 'received', 'bia@example.com', '', '', '3', 3, '{"authentication":{"result":"pass"}}', ''),
				('msg_4', 'inb_1', 'thr_1', 'inbound', 'received', 'eve@example.com', '', '', '4', 4, '{"from_name":"Eve Reis","authentication":{"result":"none"}}', '');`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	migrations = every
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	inbox := Inbox{ID: "inb_1", Address: "agent@inbox.example", Trusted: []string{"example.com"}}
	for name, want := range map[string][]string{"joao silva": {"joao@example.com"}, "souza ana": {"ana@example.com"}, "eve reis": nil} {
		if got, err := Namesakes(ctx, db.Read(), inbox, "x@other.example", []string{name}); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v, %v", name, got, want, err)
		}
	}
	if met, err := Met(ctx, db.Read(), "inb_1", "bia@example.com"); err != nil || !met {
		t.Errorf("a sender without a name is known: %v, %v", met, err)
	}
	inbox.Trusted = []string{"*.example.com"}
	if got, err := Namesakes(ctx, db.Read(), inbox, "x@other.example", []string{"joao silva"}); err != nil || len(got) != 0 {
		t.Errorf("a list with the subdomains alone: %v, %v", got, err)
	}
}
