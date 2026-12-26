package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type explained struct {
	Q
	t     *testing.T
	plans []string
	count int
}

func (e *explained) explain(ctx context.Context, query string, args []any) {
	e.count++
	rows, err := e.Q.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			e.t.Fatal(err)
		}
		e.plans = append(e.plans, detail)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
}

func (e *explained) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	e.explain(ctx, query, args)
	return e.Q.QueryContext(ctx, query, args...)
}

func (e *explained) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	e.explain(ctx, query, args)
	return e.Q.QueryRowContext(ctx, query, args...)
}

func (e *explained) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	e.explain(ctx, query, args)
	return e.Q.ExecContext(ctx, query, args...)
}

func open(t testing.TB) *DB {
	t.Helper()
	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "inbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func fill(t testing.TB, db *DB, inboxes, each int) {
	t.Helper()
	ctx, now := t.Context(), time.Now()
	err := db.Write(ctx, func(q Q) error {
		if err := AddDomain(ctx, q, "inbox.example", now); err != nil {
			return err
		}
		if err := InsertAccount(ctx, q, Account{ID: "acc_a", Email: "ana@example.com", Role: RoleAdmin, CreatedAt: now}); err != nil {
			return err
		}
		for i := range inboxes {
			id := fmt.Sprintf("inb_%d", i)
			if err := InsertInbox(ctx, q, Inbox{ID: id, Address: id + "@inbox.example", Domain: "inbox.example", ReceivePolicy: ReceiveAnyone, SendPolicy: SendApproval, Trusted: []string{}, DailyLimit: 1, CreatedAt: now}); err != nil {
				return err
			}
			if err := InsertWebhook(ctx, q, Webhook{ID: "whk_" + id, URL: "https://example.com", Events: []string{"message.received"}, Inboxes: []string{}, CreatedAt: now}); err != nil {
				return err
			}
			for n := range each {
				m := Message{ID: fmt.Sprintf("msg_%d_%d", i, n), InboxID: id, ThreadID: fmt.Sprintf("thr_%d_%d", i, n/2), Direction: Inbound, Status: Received, From: "ana@example.com", Subject: "Hello", Text: "hi", HeaderID: fmt.Sprintf("%d.%d@x", i, n), CreatedAt: now}
				if err := InsertMessage(ctx, q, m); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlans(t *testing.T) {
	db := open(t)
	fill(t, db, 3, 10)
	ctx, now := t.Context(), time.Now()
	one := []string{"inb_0"}
	two := []string{"inb_0", "inb_1"}
	masked := []MaskedInbox{{ID: "inb_0", Version: 1}, {ID: "inb_1", Version: 2}}
	list := func(f Filter) func(Q) error {
		f.Limit = 5
		return func(q Q) error { _, err := ListMessages(ctx, q, f); return err }
	}
	threads := func(f Filter) func(Q) error {
		f.Limit = 5
		return func(q Q) error { _, err := ListThreads(ctx, q, f); return err }
	}
	expected := map[string][]string{
		"messages":            {"SCAN m"},
		"secrets":             {"SCAN (subquery-1)", "SCAN (subquery-3)", "SCAN (subquery-5)"},
		"codes":               {"SCAN (subquery-1)", "SCAN (subquery-3)", "SCAN (subquery-5)"},
		"threads":             {"SCAN m"},
		"activity":            {"SCAN activity"},
		"activity search":     {"SCAN activity"},
		"oldest since":        {"SCAN messages"},
		"pending":             {"SCAN messages USING COVERING INDEX messages_waiting", "SCAN messages USING COVERING INDEX messages_held"},
		"domains":             {"SCAN d USING INDEX sqlite_autoindex_domains_1"},
		"webhooks":            {"SCAN webhooks", "SCAN w USING COVERING INDEX sqlite_autoindex_webhooks_1", "USE TEMP B-TREE FOR ORDER BY", "USE TEMP B-TREE FOR LAST TERM OF ORDER BY"},
		"due":                 {"SCAN w", "USE TEMP B-TREE FOR ORDER BY"},
		"asked about":         {"SCAN r", "SCAN t VIRTUAL TABLE INDEX 1:"},
		"move last":           {"SCAN sqlite_sequence"},
		"usage":               {"USE TEMP B-TREE FOR count(DISTINCT)"},
		"usage of all":        {"SCAN actor_sends USING COVERING INDEX actor_sends_actor", "USE TEMP B-TREE FOR count(DISTINCT)"},
		"known senders":       {"SCAN a VIRTUAL TABLE INDEX 0:"},
		"people":              {"SCAN a USING INDEX sqlite_autoindex_accounts_2"},
		"people with notices": {"SCAN a"},
		"other administrator": {"SCAN accounts"},
		"load":                {"SCAN w", "SCAN webhooks"},

		"restart notices": {"SCAN notices USING INDEX notices_due"},
		"masked inboxes":  {"SCAN inboxes USING INDEX inboxes_masked"},
		"unindexed":       {"SCAN inboxes USING INDEX inboxes_unindexed"},

		"pace":               {"USE TEMP B-TREE FOR count(DISTINCT)"},
		"received file":      {"USE TEMP B-TREE FOR ORDER BY"},
		"exposed":            {"USE TEMP B-TREE FOR ORDER BY"},
		"returns of actor":   {"USE TEMP B-TREE FOR GROUP BY", "USE TEMP B-TREE FOR count(DISTINCT)"},
		"returns of domain":  {"USE TEMP B-TREE FOR GROUP BY", "USE TEMP B-TREE FOR count(DISTINCT)"},
		"returns of all":     {"USE TEMP B-TREE FOR GROUP BY", "USE TEMP B-TREE FOR count(DISTINCT)"},
		"domains written to": {"SCAN d", "USE TEMP B-TREE FOR DISTINCT"},
		"sent to Gmail":      {"SCAN i", "SCAN i USING COVERING INDEX sqlite_autoindex_inboxes_2"},
		"pauses":             {"SCAN pauses", "USE TEMP B-TREE FOR ORDER BY"},
	}
	for name, run := range map[string]func(Q) error{
		"messages":               list(Filter{}),
		"messages of an inbox":   list(Filter{Inboxes: one, Hide: Held}),
		"messages of two":        list(Filter{Inboxes: two, Hide: Held}),
		"messages held":          list(Filter{Status: Held}),
		"messages held of one":   list(Filter{Inboxes: one, Status: Held}),
		"messages found":         list(Filter{Query: "hello"}),
		"messages of a thread":   list(Filter{Thread: "thr_0_0"}),
		"next message":           list(Filter{Inboxes: one, After: 3, Oldest: true, Text: true}),
		"threads":                threads(Filter{}),
		"threads of an inbox":    threads(Filter{Inboxes: one, Hide: Held}),
		"threads of two":         threads(Filter{Inboxes: two, Hide: Held}),
		"threads found":          threads(Filter{Query: "hello"}),
		"newest":                 func(q Q) error { _, err := Newest(ctx, q, "inb_0"); return err },
		"newest before":          func(q Q) error { _, err := NewestBefore(ctx, q, "inb_0", now); return err },
		"digest":                 func(q Q) error { _, err := HasDigest(ctx, q, "inb_0", []byte("x")); return err },
		"header ids":             func(q Q) error { _, err := ByHeaderIDs(ctx, q, "inb_0", []string{"0.1@x", "0.2@x"}); return err },
		"relay ids":              func(q Q) error { _, err := ByRelayIDs(ctx, q, "inb_0", []string{"a@x", "b@x"}); return err },
		"relay id":               func(q Q) error { _, err := ByRelayID(ctx, q, "a"); return err },
		"asked about":            func(q Q) error { _, err := AskedAbout(ctx, q, "inb_0", "ana@example.com", "Hello"); return err },
		"wrote to":               func(q Q) error { _, err := WroteTo(ctx, q, "thr_0_0", "x"); return err },
		"sends":                  func(q Q) error { _, _, err := CountSends(ctx, q, "x", now); return err },
		"claim":                  func(q Q) error { _, err := ClaimQueued(ctx, q, now, 4); return err },
		"settled":                func(q Q) error { _, err := SettledMessages(ctx, q, 4, 4); return err },
		"oldest since":           func(q Q) error { _, err := OldestSince(ctx, q, now); return err },
		"messages failed":        list(Filter{Status: Failed}),
		"messages failed of one": list(Filter{Inboxes: one, Status: Failed}),
		"messages held of two":   list(Filter{Inboxes: two, Status: Held}),
		"found in one":           list(Filter{Inboxes: one, Query: "hello"}),
		"found in two":           list(Filter{Inboxes: two, Query: "hello"}),
		"requeue":                func(q Q) error { _, err := RequeueSending(ctx, q); return err },
		"delete inbox":           func(q Q) error { return DeleteInbox(ctx, q, "inb_2") },
		"next to delete":         list(Filter{Inboxes: one, Oldest: true}),
		"deliver":                func(q Q) error { return SaveDelivery(ctx, q, WebhookDelivery{ID: "x"}) },
		"spent":                  func(q Q) error { _, err := GrantBySpentRefresh(ctx, q, []byte("x")); return err },
		"domains":                func(q Q) error { _, err := ListDomains(ctx, q); return err },
		"domain":                 func(q Q) error { _, err := GetDomain(ctx, q, "example.com"); return err },
		"signing":                func(q Q) error { _, err := GetSigning(ctx, q, "example.com"); return err },
		"save signing":           func(q Q) error { return SaveSigning(ctx, q, "example.com", Signing{}) },
		"TLS policy":             func(q Q) error { _, err := GetTLSPolicy(ctx, q, "example.com"); return err },
		"save a TLS policy":      func(q Q) error { return SaveTLSPolicy(ctx, q, TLSPolicy{Domain: "example.com"}) },
		"load":                   func(q Q) error { _, err := MeasureLoad(ctx, q, now); return err },
		"pending":                func(q Q) error { _, _, err := Pending(ctx, q, nil, "acc_x"); return err },
		"pending in two":         func(q Q) error { _, _, err := Pending(ctx, q, two, "acc_x"); return err },
		"was an inbox":           func(q Q) error { _, err := WasInbox(ctx, q, "a@example.com"); return err },
		"undecided":              func(q Q) error { _, err := Undecided(ctx, q, nil, "acc_x"); return err },
		"undecided in two":       func(q Q) error { _, err := Undecided(ctx, q, two, "acc_x"); return err },
		"hide the first steps":   func(q Q) error { return HideFirstSteps(ctx, q, "acc_x", true) },
		"take approvals back":    func(q Q) error { return Withdraw(ctx, q, "acc_x") },
		"people":                 func(q Q) error { _, err := ListAccounts(ctx, q, "x"); return err },
		"people with notices":    func(q Q) error { _, err := ListNoticed(ctx, q); return err },
		"forget notices":         func(q Q) error { return forgetNotices(ctx, q, "acc_x") },
		"person":                 func(q Q) error { _, err := GetAccount(ctx, q, "acc_x"); return err },
		"person of a session":    func(q Q) error { _, err := SessionAccount(ctx, q, []byte("x"), now); return err },
		"other administrator":    func(q Q) error { _, err := OtherAdmin(ctx, q, "acc_x"); return err },
		"access of a person":     func(q Q) error { return SaveAccess(ctx, q, Account{ID: "acc_x", Role: RoleReader}) },
		"touch a person":         func(q Q) error { return TouchAccount(ctx, q, "acc_x", now) },
		"delete a person":        func(q Q) error { return DeleteAccount(ctx, q, "acc_x") },
		"link":                   func(q Q) error { _, err := LinkByToken(ctx, q, []byte("x"), now); return err },
		"invitations":            func(q Q) error { _, err := ListInvitations(ctx, q); return err },
		"save a link": func(q Q) error {
			return SaveLink(ctx, q, PasswordLink{ID: "inv_x", Email: "x@example.com", Role: RoleReader}, []byte("x"))
		},
		"withdraw":            func(q Q) error { _, err := DeleteInvitation(ctx, q, "inv_x"); return err },
		"links of a person":   func(q Q) error { return DeleteLinksBy(ctx, q, "ana@example.com") },
		"links to a password": func(q Q) error { return DeletePasswordLinks(ctx, q, "acc_x") },
		"set a password":      func(q Q) error { return SetPassword(ctx, q, "acc_x", "x") },
		"sessions":            func(q Q) error { _, err := CountSessions(ctx, q, "acc_x", []byte("x"), now); return err },
		"prove a session":     func(q Q) error { return ProveSession(ctx, q, []byte("x"), now) },
		"session proved":      func(q Q) error { _, err := SessionProved(ctx, q, []byte("x")); return err },
		"end sessions":        func(q Q) error { _, err := DeleteSessions(ctx, q, "acc_x", []byte("x")); return err },
		"passkeys":            func(q Q) error { _, err := ListPasskeys(ctx, q, "acc_x", "x"); return err },
		"count passkeys":      func(q Q) error { _, err := CountPasskeys(ctx, q, "acc_x", "x"); return err },
		"any passkey":         func(q Q) error { _, err := AnyPasskey(ctx, q, "x"); return err },
		"passkey":             func(q Q) error { _, err := PasskeyByCredential(ctx, q, "x", []byte("x")); return err },
		"add a passkey": func(q Q) error {
			return InsertPasskey(ctx, q, Passkey{ID: "pky_x", AccountID: "acc_a", Site: "x", CredentialID: []byte("x"), PublicKey: []byte("x")})
		},
		"use a passkey":        func(q Q) error { return UsePasskey(ctx, q, "pky_none", 1, now) },
		"remove a passkey":     func(q Q) error { _, err := DeletePasskey(ctx, q, "acc_x", "pky_none"); return err },
		"remove every passkey": func(q Q) error { return DeletePasskeys(ctx, q, "acc_x") },
		"inboxes":              func(q Q) error { _, err := ListInboxes(ctx, q, nil, "", "", 5); return err },
		"inbox":                func(q Q) error { _, err := GetInbox(ctx, q, "inb_0"); return err },
		"webhooks":             func(q Q) error { _, err := ListWebhooks(ctx, q); return err },
		"due":                  func(q Q) error { _, err := DueDeliveries(ctx, q, now, 4); return err },
		"activity":             func(q Q) error { _, err := ListActivity(ctx, q, "", 0, 5); return err },
		"activity search":      func(q Q) error { _, err := ListActivity(ctx, q, "ana refused|rejected", 0, 5); return err },
		"key":                  func(q Q) error { _, err := KeyByHash(ctx, q, []byte("x")); return err },
		"access":               func(q Q) error { _, err := GrantByAccess(ctx, q, []byte("x")); return err },
		"history":              func(q Q) error { _, err := ListEvents(ctx, q, "msg_0_0"); return err },
		"add to history":       func(q Q) error { return InsertEvent(ctx, q, Event{MessageID: "msg_0_0", Kind: KindReceived}) },
		"delete message":       func(q Q) error { return DeleteMessage(ctx, q, Message{ID: "msg_0_1", Seq: 2}) },
		"move last":            func(q Q) error { return MoveLast(ctx, q, &Message{ID: "msg_0_2", Seq: 3, InboxID: "inb_0"}) },
		"messages in practice": list(Filter{Inboxes: one, Status: Practice}),
		"known senders": func(q Q) error {
			_, err := KnownSenders(ctx, q, "inb_0", []string{"ana@example.com", "x@new.example"})
			return err
		},
		"usage":        func(q Q) error { _, _, err := ActorUsage(ctx, q, "key_x", now, []string{"x@new.example"}); return err },
		"usage of all": func(q Q) error { _, err := UsageByActor(ctx, q, now); return err },
		"count for an actor": func(q Q) error {
			return CountActorSend(ctx, q, "key_x", Message{ID: "msg_0_3", CreatedAt: now}, []string{"x@new.example"})
		},
		"uncount":            func(q Q) error { return UncountSend(ctx, q, "msg_0_3") },
		"limits of a key":    func(q Q) error { _, err := SetKeyLimits(ctx, q, "key_x", Limits{}); return err },
		"limits of an agent": func(q Q) error { return SetGrantLimits(ctx, q, "agt_x", Limits{}) },
		"start of text":      func(q Q) error { _, err := StartOfText(ctx, q, []string{"msg_0_3", "msg_0_4"}, 100); return err },
		"mark masked":        func(q Q) error { return MarkMasked(ctx, q, "msg_0_3", []string{"card"}) },
		"ask for a notice": func(q Q) error {
			_, err := QueueNotice(ctx, q, Notice{InboxID: "inb_0", At: now, Reason: "x"}, time.Minute)
			return err
		},
		"notices":           func(q Q) error { _, err := DueNotices(ctx, q, now); return err },
		"settle a notice":   func(q Q) error { return SettleNotice(ctx, q, Notice{InboxID: "inb_0"}, now, time.Minute) },
		"defer a notice":    func(q Q) error { return DeferNotice(ctx, q, Notice{InboxID: "inb_0"}, now) },
		"drop a notice":     func(q Q) error { return DropNotice(ctx, q, Notice{InboxID: "inb_0"}) },
		"restart notices":   func(q Q) error { return RestartNotices(ctx, q, now) },
		"found masked":      list(Filter{Query: "hello", Masked: masked}),
		"found masked in 1": list(Filter{Query: "hello", Inboxes: one, Masked: masked[:1]}),
		"found masked in 2": list(Filter{Query: "hello", Inboxes: two, Masked: masked[:1]}),
		"threads masked":    threads(Filter{Query: "hello", Masked: masked}),
		"masked inboxes":    func(q Q) error { _, err := MaskedInboxes(ctx, q, nil); return err },
		"masked of two":     func(q Q) error { _, err := MaskedInboxes(ctx, q, two); return err },
		"unindexed":         func(q Q) error { _, err := Unindexed(ctx, q, ""); return err },
		"unindexed one":     func(q Q) error { _, err := Unindexed(ctx, q, "inb_0"); return err },
		"renew masks":       func(q Q) error { return RenewMasks(ctx, q, Inbox{ID: "inb_1"}) },
		"index masked": func(q Q) error {
			return IndexMasked(ctx, q, MaskedInbox{ID: "inb_0", Masks: Redactions{Kinds: []string{"card"}}}, []MaskedEntry{{seq: 1, id: "msg_0_0"}}, 0)
		},
		"secrets":           func(q Q) error { _, err := Secrets(ctx, q, "inb_0", 9); return err },
		"codes":             func(q Q) error { _, err := Codes(ctx, q, "inb_0", 1, 9); return err },
		"codes of a thread": func(q Q) error { _, _, err := CodesOf(ctx, q, "thr_0_0"); return err },
		"meet":              func(q Q) error { return Meet(ctx, q, "inb_0", "ana@example.com", "ana souza") },
		"met":               func(q Q) error { _, err := Met(ctx, q, "inb_0", "ana@example.com"); return err },
		"sent to": func(q Q) error {
			_, err := SentTo(ctx, q, Inbox{ID: "inb_0", Address: "a@inbox.example"}, "ana@example.com")
			return err
		},
		"sent in a thread": func(q Q) error { _, err := SentIn(ctx, q, "thr_0"); return err },
		"namesakes": func(q Q) error {
			_, err := Namesakes(ctx, q, Inbox{ID: "inb_0", Address: "a@b.example", Trusted: []string{"*.example.com"}}, "x@y.example", []string{"ana souza"})
			return err
		},
		"domains written to": func(q Q) error {
			_, err := DomainsWrittenTo(ctx, q, Inbox{ID: "inb_0", Address: "a@inbox.example"})
			return err
		},
		"expect":        func(q Q) error { _, err := Expect(ctx, q, "inb_0", "example.com", "key_x", now, now); return err },
		"expected":      func(q Q) error { _, err := Expected(ctx, q, "inb_0", "example.com", now); return err },
		"mark expected": func(q Q) error { return MarkExpected(ctx, q, "msg_0_3") },

		"count addressed": func(q Q) error {
			return CountAddressed(ctx, q, Message{ID: "msg_0_3", CreatedAt: now, Detail: Detail{To: []Address{{Address: "x@new.example"}}}}, Addressed{Actor: "key_x", Gist: "x"})
		},
		"pace": func(q Q) error {
			_, err := PaceOf(ctx, q, Message{ID: "msg_0_3", From: "inb_0@inbox.example", ThreadID: "thr_0_0", Detail: Detail{To: []Address{{Address: "x@new.example"}}}}, "x", now, now)
			return err
		},
		"acquainted": func(q Q) error {
			_, err := Acquainted(ctx, q, Inbox{ID: "inb_0"}, []string{"ana@example.com"})
			return err
		},
		"strangers":     func(q Q) error { _, err := Strangers(ctx, q, []string{"ana@example.com"}); return err },
		"conversation":  func(q Q) error { _, _, err := Conversation(ctx, q, "thr_0_0"); return err },
		"keep files":    func(q Q) error { return KeepFiles(ctx, q, Message{ID: "msg_0_3", InboxID: "inb_0"}, []string{"ab"}) },
		"received file": func(q Q) error { _, err := ReceivedFile(ctx, q, "inb_0", "ab"); return err },
		"expose":        func(q Q) error { return Expose(ctx, q, "key_x", []Reading{{Origin: Origin{ID: "msg_0_3"}}}, now) },
		"exposed":       func(q Q) error { _, err := Exposed(ctx, q, "key_x", now, 5); return err },
		"waiting of":    func(q Q) error { _, err := WaitingOf(ctx, q, "key_x"); return err },
		"overdue":       func(q Q) error { _, err := Overdue(ctx, q, now, 5); return err },
		"suppress":      func(q Q) error { _, err := Suppress(ctx, q, Suppression{Address: "x@new.example"}); return err },
		"suppressed":    func(q Q) error { _, err := Suppressed(ctx, q, []string{"x@new.example"}); return err },
		"suppressions":  func(q Q) error { _, err := ListSuppressions(ctx, q, "", "a", 5); return err },
		"unsuppress":    func(q Q) error { return Unsuppress(ctx, q, "x@new.example") },
		"count return": func(q Q) error {
			_, err := CountReturn(ctx, q, Message{ID: "msg_0_3"}, "x@new.example", "hard", "inbox.example", now)
			return err
		},
		"returns of":        func(q Q) error { _, err := ReturnsOf(ctx, q, "x@new.example", "hard"); return err },
		"returns of actor":  func(q Q) error { _, err := Returns(ctx, q, "key_x", "", now); return err },
		"returns of domain": func(q Q) error { _, err := Returns(ctx, q, "", "inbox.example", now); return err },
		"returns of all":    func(q Q) error { _, err := Returns(ctx, q, "", "", now); return err },
		"sent to Gmail":     func(q Q) error { _, err := SentToGmail(ctx, q, now); return err },
		"labelled":          func(q Q) error { _, err := Labelled(ctx, q, "thr_0_0"); return err },
		"sent from":         func(q Q) error { _, err := SentFrom(ctx, q, "inbox.example", now); return err },
		"pause": func(q Q) error {
			_, err := PauseSending(ctx, q, Pause{Kind: PausedActor, Subject: "key_x"})
			return err
		},
		"pauses":     func(q Q) error { _, err := ListPauses(ctx, q); return err },
		"paused for": func(q Q) error { _, err := PausedFor(ctx, q, "key_x", "inbox.example"); return err },
		"resume":     func(q Q) error { _, err := ResumeSending(ctx, q, PausedActor, "key_x"); return err },
	} {
		e := &explained{t: t}
		if err := db.Write(ctx, func(q Q) error { e.Q = q; return run(e) }); err != nil && !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		for _, step := range e.plans {
			slow := strings.HasPrefix(step, "SCAN ") && !strings.Contains(step, "VIRTUAL TABLE") && step != "SCAN CONSTANT ROW" || strings.Contains(step, "TEMP B-TREE")
			if slow && !slices.Contains(expected[name], step) {
				t.Errorf("%s: %s, in\n%s", name, step, strings.Join(e.plans, "\n"))
			}
		}
		if e.count > 2 && !slices.Contains([]string{"delete inbox", "delete message", "move last", "index masked", "threads masked", "uncount", "pace"}, name) {
			t.Errorf("%s takes %d queries", name, e.count)
		}
	}
}

func TestPagesOfSeveralInboxes(t *testing.T) {
	db := open(t)
	fill(t, db, 3, 0)
	ctx, now := t.Context(), time.Now()
	err := db.Write(ctx, func(q Q) error {
		for n := range 40 {
			inbox := (n * 7) % 3
			m := Message{ID: fmt.Sprintf("msg_%d", n), InboxID: fmt.Sprintf("inb_%d", inbox), ThreadID: fmt.Sprintf("thr_%d_%d", inbox, n%5), Direction: Inbound, Status: Received, HeaderID: fmt.Sprint(n), CreatedAt: now}
			if n%4 == 0 {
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
	two := []string{"inb_0", "inb_1"}
	everything, err := ListMessages(ctx, db.Read(), Filter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var messages, conversations []string
	seen := map[string]bool{}
	for _, m := range everything {
		if m.Status == Held || !slices.Contains(two, m.InboxID) {
			continue
		}
		messages = append(messages, m.ID)
		if !seen[m.ThreadID] {
			conversations = append(conversations, m.ID)
		}
		seen[m.ThreadID] = true
	}
	var gotMessages, gotConversations []string
	for f := (Filter{Inboxes: two, Hide: Held, Limit: 3}); ; {
		list, err := ListMessages(ctx, db.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 0 {
			break
		}
		for _, m := range list {
			gotMessages = append(gotMessages, m.ID)
		}
		f.Before = list[len(list)-1].Seq
	}
	for f := (Filter{Inboxes: two, Hide: Held, Limit: 3}); ; {
		list, err := ListThreads(ctx, db.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 0 {
			break
		}
		for _, c := range list {
			gotConversations = append(gotConversations, c.Last.ID)
		}
		f.Before = list[len(list)-1].Last.Seq
	}
	if !slices.Equal(gotMessages, messages) {
		t.Errorf("messages: got %v, want %v", gotMessages, messages)
	}
	if !slices.Equal(gotConversations, conversations) {
		t.Errorf("threads: got %v, want %v", gotConversations, conversations)
	}
}

func TestThreadReturned(t *testing.T) {
	db := open(t)
	fill(t, db, 1, 0)
	ctx := t.Context()
	to := []Address{{Name: "Ana", Address: "ana@example.com"}}
	add := func(id, direction, status string) {
		m := Message{ID: id, InboxID: "inb_0", HeaderID: id, ThreadID: "thr_a", Direction: direction, Status: status, Subject: "Hello", CreatedAt: time.Now(), Detail: Detail{To: to}}
		if err := db.Write(ctx, func(q Q) error { return InsertMessage(ctx, q, m) }); err != nil {
			t.Fatal(err)
		}
	}
	returned := func() *Returned {
		list, err := ListThreads(ctx, db.Read(), Filter{Limit: 1})
		if err != nil || len(list) != 1 {
			t.Fatalf("got %d threads, %v", len(list), err)
		}
		return list[0].Returned
	}
	add("msg_a", Outbound, Bounced)
	add("msg_b", Inbound, Received)
	if got, want := returned(), (&Returned{ID: "msg_a", To: to, Subject: "Hello"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	add("msg_c", Outbound, Sent)
	if got := returned(); got != nil {
		t.Errorf("after another message was sent, got %+v, want none", got)
	}
}

func TestThreadWaiting(t *testing.T) {
	db := open(t)
	fill(t, db, 1, 0)
	ctx := t.Context()
	waiting := func(f Filter) string {
		f.Limit = 1
		list, err := ListThreads(ctx, db.Read(), f)
		if err != nil || len(list) != 1 {
			t.Fatalf("got %d threads, %v", len(list), err)
		}
		return list[0].Waiting
	}
	for n, step := range []struct{ direction, status, want, shown string }{
		{Outbound, WaitingApproval, WaitingApproval, WaitingApproval},
		{Outbound, Sent, WaitingApproval, WaitingApproval},
		{Inbound, Held, Held, WaitingApproval},
		{Inbound, Received, Held, WaitingApproval},
	} {
		m := Message{ID: fmt.Sprintf("msg_w%d", n), InboxID: "inb_0", HeaderID: fmt.Sprint("w", n), ThreadID: "thr_w", Direction: step.direction, Status: step.status, CreatedAt: time.Now()}
		if err := db.Write(ctx, func(q Q) error { return InsertMessage(ctx, q, m) }); err != nil {
			t.Fatal(err)
		}
		if got := waiting(Filter{}); got != step.want {
			t.Errorf("after %s: got %q, want %q", step.status, got, step.want)
		}
		if got := waiting(Filter{Hide: Held}); got != step.shown {
			t.Errorf("after %s, without held mail: got %q, want %q", step.status, got, step.shown)
		}
	}
}

func TestThreadSender(t *testing.T) {
	db := open(t)
	fill(t, db, 1, 0)
	ctx, now := t.Context(), time.Now()
	err := db.Write(ctx, func(q Q) error {
		for n, m := range []Message{
			{ThreadID: "thr_answered", Direction: Inbound, Status: Received, From: "ana@example.com", Detail: Detail{FromName: "Ana"}},
			{ThreadID: "thr_answered", Direction: Outbound, Status: Sent, From: "inb_0@inbox.example"},
			{ThreadID: "thr_answered", Direction: Inbound, Status: Held, From: "ana@evil.example"},
			{ThreadID: "thr_written", Direction: Outbound, Status: Sent, From: "inb_0@inbox.example"},
		} {
			m.ID, m.InboxID, m.HeaderID, m.CreatedAt = fmt.Sprintf("msg_%d", n), "inb_0", fmt.Sprint(n), now
			if err := InsertMessage(ctx, q, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		filter Filter
		want   Address
	}{
		"a person sees who wrote last":      {Filter{Limit: 5}, Address{Address: "ana@evil.example"}},
		"held mail is hidden from an agent": {Filter{Hide: Held, Limit: 5}, Address{Name: "Ana", Address: "ana@example.com"}},
	} {
		list, err := ListThreads(ctx, db.Read(), c.filter)
		if err != nil || len(list) != 2 {
			t.Fatalf("%s: got %d threads, %v", name, len(list), err)
		}
		if list[0].Last.ThreadID != "thr_written" {
			slices.Reverse(list)
		}
		if list[0].From != nil {
			t.Errorf("%s: a thread without received mail has the sender %v", name, *list[0].From)
		}
		if list[1].From == nil || *list[1].From != c.want {
			t.Errorf("%s: got %v, want %v", name, list[1].From, c.want)
		}
	}
}

func TestSearchPages(t *testing.T) {
	db := open(t)
	fill(t, db, 3, 0)
	ctx, now := t.Context(), time.Now()
	texts := []string{"your order shipped", "your invoice", "order 0042", "nothing here"}
	err := db.Write(ctx, func(q Q) error {
		for n := range 60 {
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
	for query, holds := range map[string]func(string) bool{
		"your":    func(s string) bool { return strings.Contains(s, "your") },
		"o":       func(s string) bool { return strings.Contains(s, "order") },
		"ord YOU": func(s string) bool { return s == texts[0] },
		"0042":    func(s string) bool { return strings.Contains(s, "0042") },
		"inb0":    func(string) bool { return false },
		"-- *":    func(string) bool { return false },
	} {
		for _, inboxes := range [][]string{nil, {"inb_1"}, {"inb_0", "inb_2"}} {
			var messages, threads []string
			sizes, seen := map[string]int{}, map[string]bool{}
			for _, m := range everything {
				if m.Status == Held || (inboxes != nil && !slices.Contains(inboxes, m.InboxID)) {
					continue
				}
				sizes[m.ThreadID]++
				if !holds(m.Text) {
					continue
				}
				messages = append(messages, m.ID)
				if !seen[m.ThreadID] {
					threads = append(threads, m.ID)
				}
				seen[m.ThreadID] = true
			}
			var gotMessages, gotThreads []string
			f := Filter{Inboxes: inboxes, Hide: Held, Query: query, Limit: 3}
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
					if c.Messages != sizes[c.Last.ThreadID] {
						t.Errorf("%q in %v: %s has %d messages, want %d", query, inboxes, c.Last.ThreadID, c.Messages, sizes[c.Last.ThreadID])
					}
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
