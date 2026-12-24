package store

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMasksOfAnOlderDatabase(t *testing.T) {
	path, ctx := filepath.Join(t.TempDir(), "inbox.db"), t.Context()
	every := migrations
	migrations = every[:slices.Index(every, masks)]
	defer func() { migrations = every }()
	old, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	err = old.Write(ctx, func(q Q) error {
		_, err := q.ExecContext(ctx, `
			INSERT INTO domains (name, created_at) VALUES ('inbox.example', 1);
			INSERT INTO inboxes (id, address, domain, name, receive_policy, send_policy, daily_limit, created_by, created_at, redactions) VALUES
				('inb_masked', 'masked@inbox.example', 'inbox.example', '', 'anyone', 'approval', 1, 'x', 1, '{"kinds":["card"],"patterns":[]}'),
				('inb_words', 'words@inbox.example', 'inbox.example', '', 'anyone', 'approval', 1, 'x', 1, '{"kinds":[],"patterns":["heron"]}'),
				('inb_empty', 'empty@inbox.example', 'inbox.example', '', 'anyone', 'approval', 1, 'x', 1, '{"kinds":[],"patterns":[]}'),
				('inb_plain', 'plain@inbox.example', 'inbox.example', '', 'anyone', 'approval', 1, 'x', 1, '{}');
			INSERT INTO messages (id, inbox_id, thread_id, direction, status, from_address, subject, preview, header_id, created_at, detail, text) VALUES
				('msg_1', 'inb_masked', 'thr_1', 'inbound', 'received', 'ana@example.com', '', '', '1', 1, '{}', 'charge 4111 1111 1111 1111');
			INSERT INTO messages_fts (rowid, subject, sender, text, inbox) VALUES (1, '', 'ana@example.com', 'charge 4111 1111 1111 1111', 'inbmasked');
			INSERT INTO notices (inbox_id, at, reason, pending) VALUES ('inb_masked', 5, 'why', 1), ('inb_words', 6, 'why', 0);
			INSERT INTO webhooks (id, url, events, created_at) VALUES ('whk_1', 'https://example.com', '["message.received"]', 1);`)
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
	masked, err := MaskedInboxes(ctx, db.Read(), nil)
	if err != nil || len(masked) != 2 || masked[0].ID != "inb_masked" || masked[0].Before != 2 || masked[1].ID != "inb_words" {
		t.Fatalf("the inboxes that mask are %+v, %v", masked, err)
	}
	search := func(q string) int {
		t.Helper()
		if masked, err = MaskedInboxes(ctx, db.Read(), nil); err != nil {
			t.Fatal(err)
		}
		list, err := ListMessages(ctx, db.Read(), Filter{Query: q, Masked: masked, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if n := search("charge"); n != 0 {
		t.Errorf("mail that is not indexed yet is found %d times", n)
	}
	i, err := Unindexed(ctx, db.Read(), "inb_masked")
	if err != nil {
		t.Fatal(err)
	}
	m, err := GetMessage(ctx, db.Read(), "msg_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(q Q) error { return IndexMasked(ctx, q, i, []MaskedEntry{i.Entry(m)}, 0) }); err != nil {
		t.Fatal(err)
	}
	if found, hidden := search("charge"), search("4111"); found != 1 || hidden != 0 {
		t.Errorf("once indexed a word is found %d times and the card %d", found, hidden)
	}
	due, err := DueNotices(ctx, db.Read(), time.Now())
	if err != nil || len(due) != 1 || due[0].InboxID != "inb_masked" || due[0].AccountID != "" || due[0].Attempts != 0 || due[0].Reason != "why" {
		t.Errorf("the notices due are %+v, %v", due, err)
	}
	hooks, err := ListWebhooks(ctx, db.Read())
	if err != nil || len(hooks) != 1 || hooks[0].Originals {
		t.Errorf("the webhooks are %+v, %v", hooks, err)
	}
	inbox, err := GetInbox(ctx, db.Read(), "inb_masked")
	if err != nil || inbox.HoldWarnings || inbox.Redactions.UnmaskedFiles {
		t.Errorf("the inbox is %+v, %v", inbox, err)
	}
}

func TestMaskedSearchPages(t *testing.T) {
	db := open(t)
	fill(t, db, 3, 0)
	ctx, now := t.Context(), time.Now()
	texts := []string{"your order 4111 1111 1111 1111", "your invoice", "order heron", "4111 1111 1111 1111 heron"}
	err := db.Write(ctx, func(q Q) error {
		for n := range 2 {
			i, err := GetInbox(ctx, q, fmt.Sprint("inb_", n))
			if err != nil {
				return err
			}
			i.Redactions = Redactions{Kinds: []string{"card"}, Patterns: []string{"heron"}}
			if err := SaveInbox(ctx, q, i); err != nil {
				return err
			}
			if err := RenewMasks(ctx, q, i); err != nil {
				return err
			}
			u, err := Unindexed(ctx, q, i.ID)
			if err != nil {
				return err
			}
			if err := IndexMasked(ctx, q, u, nil, 0); err != nil {
				return err
			}
		}
		for n := range 90 {
			inbox := (n * 7) % 3
			m := Message{ID: fmt.Sprintf("msg_%d", n), InboxID: fmt.Sprintf("inb_%d", inbox), ThreadID: fmt.Sprintf("thr_%d_%d", inbox, n%7), Direction: Inbound, Status: Received, HeaderID: fmt.Sprint(n), Text: texts[n%4], CreatedAt: now}
			if n%5 == 0 {
				m.Status = Held
			}
			if err := InsertMessage(ctx, q, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	everything, err := ListMessages(ctx, db.Read(), Filter{Limit: 100, Text: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"your", "order", "4111", "heron", "order heron", "your 4111"} {
		for _, inboxes := range [][]string{nil, {"inb_1"}, {"inb_2"}, {"inb_0", "inb_2"}, {"inb_0", "inb_1"}} {
			masked, err := MaskedInboxes(ctx, db.Read(), inboxes)
			if err != nil {
				t.Fatal(err)
			}
			var messages, threads, gotMessages, gotThreads []string
			seen := map[string]bool{}
			for _, m := range everything {
				text := m.Text
				if m.InboxID != "inb_2" {
					text = strings.NewReplacer("4111 1111 1111 1111", "", "heron", "").Replace(text)
				}
				hidden := m.Status == Held || (inboxes != nil && !slices.Contains(inboxes, m.InboxID))
				if hidden || slices.ContainsFunc(strings.Fields(query), func(w string) bool { return !strings.Contains(text, w) }) {
					continue
				}
				if messages = append(messages, m.ID); !seen[m.ThreadID] {
					threads = append(threads, m.ID)
				}
				seen[m.ThreadID] = true
			}
			f := Filter{Inboxes: inboxes, Masked: masked, Hide: Held, Query: query, Limit: 3}
			for page := f; ; {
				list, err := ListMessages(ctx, db.Read(), page)
				if err != nil {
					t.Fatal(err)
				}
				if len(list) == 0 {
					break
				}
				for _, m := range list {
					gotMessages = append(gotMessages, m.ID)
				}
				page.Before = list[len(list)-1].Seq
			}
			for page := f; ; {
				list, err := ListThreads(ctx, db.Read(), page)
				if err != nil {
					t.Fatal(err)
				}
				if len(list) == 0 {
					break
				}
				for _, c := range list {
					gotThreads = append(gotThreads, c.Last.ID)
				}
				page.Before = list[len(list)-1].Last.Seq
			}
			if !slices.Equal(gotMessages, messages) {
				t.Errorf("%q in %v: got messages %v, want %v", query, inboxes, gotMessages, messages)
			}
			if !slices.Equal(gotThreads, threads) {
				t.Errorf("%q in %v: got threads %v, want %v", query, inboxes, gotThreads, threads)
			}
		}
	}
}
