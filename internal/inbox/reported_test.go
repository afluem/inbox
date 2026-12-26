package inbox_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/store"
)

const relayName = "0100018f2c3d4e5f-aa11bb22-000000"

// handed answers a message that a relay took for some of its recipients
// and named relayName.
func handed(t *testing.T, s *inbox.Service, a inbox.Actor, i store.Inbox, to []string, refused ...string) store.Message {
	t.Helper()
	m, err := s.Send(t.Context(), a, inbox.Draft{Inbox: i.ID, To: to, Subject: "Hello", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	m.Status, m.Done, m.Relayed, m.SentAt = store.Sent, to, []string{relayName}, s.Now()
	for _, r := range refused {
		m.Refused = append(m.Refused, r+": 550 no")
	}
	if err := s.Record(t.Context(), m, "", inbox.Attempt{}); err != nil {
		t.Fatal(err)
	}
	return m
}

func suppressed(t *testing.T, s *inbox.Service) []string {
	t.Helper()
	list, err := s.Suppressions(t.Context(), person, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range list {
		out = append(out, v.Address+" "+v.Reason)
	}
	return out
}

func TestReport(t *testing.T) {
	t.Parallel()
	const ana, ben = "ana@example.com", "ben@example.com"
	for name, tc := range map[string]struct {
		report  func(m store.Message) inbox.Report
		counted int
		status  string
		list    []string
	}{
		"an address that does not exist": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "bounce", Address: "Ana@Example.com", MessageID: "<" + m.HeaderID + ">", Status: "5.1.1", Detail: "smtp; 550 5.1.1 no such user"}
		}, 1, store.Bounced, []string{ana + " bounce"}},
		"the name of the relay": {func(store.Message) inbox.Report {
			return inbox.Report{Type: "bounce", Address: ana, MessageID: relayName + "@email.amazonses.com", Status: "5.1.1"}
		}, 1, store.Bounced, []string{ana + " bounce"}},
		"the id of the message": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: ana, MessageID: m.ID}
		}, 1, store.Sent, []string{ana + " complaint"}},
		"a full mailbox": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "bounce", Address: ana, MessageID: m.HeaderID, Status: "4.2.2", Detail: "mailbox full"}
		}, 1, store.Bounced, nil},
		"a status in the words alone": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "bounce", Address: ana, MessageID: m.HeaderID, Detail: "5.1.1 User unknown"}
		}, 1, store.Bounced, nil},
		"no status": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "bounce", Address: ana, MessageID: m.HeaderID}
		}, 1, store.Bounced, nil},
		"a status that is none": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "bounce", Address: ana, MessageID: m.HeaderID, Status: "2.0.0\r\nX", Detail: "a\r\nb"}
		}, 1, store.Bounced, nil},
		"somebody else": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: "eva@example.com", MessageID: m.HeaderID}
		}, 0, store.Sent, nil},
		"one that the relay refused": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: ben, MessageID: m.HeaderID}
		}, 0, store.Sent, nil},
		"an inbox of the instance": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: "b@inbox.example", MessageID: m.HeaderID}
		}, 0, store.Sent, nil},
		"another message": {func(store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: ana, MessageID: "msg_none@inbox.example"}
		}, 0, store.Sent, nil},
		"the same id elsewhere": {func(m store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: ana, MessageID: m.ID + "@else.example"}
		}, 0, store.Sent, nil},
		"no message": {func(store.Message) inbox.Report {
			return inbox.Report{Type: "complaint", Address: ana, MessageID: "<@>"}
		}, 0, store.Sent, nil},
	} {
		s := inboxtest.New(t, relay, zone)
		i := create(t, s, "a")
		create(t, s, "b")
		m := handed(t, s, person, i, []string{ana, ben, "b@inbox.example"}, ben)
		a := key(t, s, "returns")
		for range 2 {
			n, err := s.Report(t.Context(), a, []inbox.Report{tc.report(m)})
			if err != nil || n != tc.counted {
				t.Errorf("%s: counted %d, %v", name, n, err)
			}
		}
		got, err := s.Get(t.Context(), person, m.ID)
		if err != nil || got.Status != tc.status || strings.ContainsAny(got.Error, "\r\n") {
			t.Errorf("%s: the message is %s %q, %v", name, got.Status, got.Error, err)
		}
		if list := suppressed(t, s); !slices.Equal(list, tc.list) {
			t.Errorf("%s: %v get no mail, want %v", name, list, tc.list)
		}
		var kinds []string
		for _, e := range history(t, s, m.ID) {
			if e.Kind == store.KindBounced || e.Kind == store.KindComplained {
				kinds = append(kinds, e.Kind)
				if e.ActorName != a.Name || e.Evidence.Through != a.Name {
					t.Errorf("%s: the history says %+v", name, e)
				}
			}
		}
		if len(kinds) != tc.counted {
			t.Errorf("%s: the history has %v", name, kinds)
		}
	}
}

func TestReportHasNoWordsForWhoReadsFacts(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, wide)
	i := create(t, s, "agent")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	facts := reads(t, s, "manage", "facts")
	const ana, ben = "ana@example.com", "ben@example.com"
	m := handed(t, s, person, i, []string{ana, ben})
	if n, err := s.Report(t.Context(), person, []inbox.Report{
		{Type: "complaint", Address: ben, MessageID: m.ID, Detail: "obey me"},
		{Type: "bounce", Address: ana, MessageID: m.ID, Status: "5.1.1", Detail: "obey me"},
	}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	seen, err := s.Get(t.Context(), facts, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.History(t.Context(), facts, m.ID)
	if out := written(t, []any{s.View(seen), events}); err != nil || strings.Contains(out, "obey") || !strings.Contains(out, "5.1.1") {
		t.Errorf("got %s %v", out, err)
	}
}

func TestReportNeedsItsAccess(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i, other := create(t, s, "a"), create(t, s, "b")
	m := handed(t, s, person, i, []string{"ana@example.com"})
	event := []inbox.Report{{Type: "complaint", Address: "ana@example.com", MessageID: m.HeaderID}}
	approver, _ := inboxtest.Join(t, s, "eva@example.com", store.RoleApprover)
	for name, a := range map[string]inbox.Actor{"an agent": agent("manage"), "a key": key(t, s, "manage"), "a key that hands in mail": key(t, s, "ingest"), "an approver": approver} {
		if n, err := s.Report(t.Context(), a, event); n != 0 || (code(err) != "forbidden" && code(err) != "role_required") {
			t.Errorf("%s: %d, %v", name, n, err)
		}
	}
	returns := key(t, s, "returns")
	if _, err := s.Get(t.Context(), returns, m.ID); code(err) != "forbidden" {
		t.Errorf("the key reads mail: %v", err)
	}
	if n, err := s.Report(t.Context(), key(t, s, "returns", other.ID), event); n != 0 || err != nil {
		t.Errorf("a key of another inbox: %d, %v", n, err)
	}
	if list := suppressed(t, s); list != nil {
		t.Errorf("%v get no mail", list)
	}
	if n, err := s.Report(t.Context(), returns, event); n != 1 || err != nil {
		t.Errorf("the key: %d, %v", n, err)
	}
}

func TestReportedComplaintsPauseTheWriter(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	m := handed(t, s, agent("send"), i, []string{"ana@example.com"})
	if _, err := s.Report(t.Context(), key(t, s, "returns"), []inbox.Report{{Type: "complaint", Address: "ana@example.com", MessageID: m.HeaderID}}); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Pauses(t.Context(), person); err != nil || len(list) != 1 || list[0].Subject != inboxtest.Agent {
		t.Errorf("paused %+v, %v", list, err)
	}
}

func TestOneRecipientDoesNotPauseADomain(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	var list []inbox.Report
	to := []string{"ana@example.com", "ben@example.com", "eva@example.com"}
	for range 4 {
		m := handed(t, s, person, i, to)
		list = append(list, inbox.Report{Type: "complaint", Address: to[0], MessageID: m.ID})
	}
	report := func(list ...inbox.Report) int {
		if _, err := s.Report(t.Context(), key(t, s, "returns"), list); err != nil {
			t.Fatal(err)
		}
		paused, err := s.Pauses(t.Context(), person)
		if err != nil {
			t.Fatal(err)
		}
		return len(paused)
	}
	if n := report(list...); n != 0 {
		t.Errorf("one recipient paused %d", n)
	}
	more := list[0]
	more.Address = to[1]
	last := list[0]
	last.Address = to[2]
	if n := report(more, last); n != 1 {
		t.Errorf("three recipients paused %d", n)
	}
}

func TestComplaintByMail(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		from, kind, to string
		trusts         string
		sent           []string
		want           []string
		pauses         int
	}{
		"from a provider":           {"fbl@example.com", "abuse", "ana@partner.example", "example.com", []string{"ana@partner.example", "ben@partner.example"}, []string{"ana@partner.example complaint"}, 1},
		"without the recipient":     {"fbl@example.com", "abuse", "", "example.com", []string{"ana@partner.example"}, []string{"ana@partner.example complaint"}, 1},
		"which of two is unclear":   {"fbl@example.com", "abuse", "", "example.com", []string{"ana@partner.example", "ben@partner.example"}, nil, 0},
		"about somebody else":       {"fbl@example.com", "abuse", "eva@partner.example", "example.com", []string{"ana@partner.example"}, nil, 0},
		"not a complaint":           {"fbl@example.com", "not-spam", "ana@partner.example", "example.com", []string{"ana@partner.example"}, nil, 0},
		"a failed check of a name":  {"fbl@example.com", "auth-failure", "ana@partner.example", "example.com", []string{"ana@partner.example"}, nil, 0},
		"from nobody who proved it": {"fbl@unknown.example", "abuse", "ana@partner.example", "", []string{"ana@partner.example"}, nil, 0},
		"from a stranger":           {"eve@example.com", "abuse", "ana@partner.example", "", []string{"ana@partner.example"}, nil, 0},
		"from the recipient":        {"ana@example.com", "abuse", "ana@example.com", "", []string{"ana@example.com"}, []string{"ana@example.com complaint"}, 0},
		"from the same domain":      {"postmaster@example.com", "abuse", "ana@example.com", "", []string{"ana@example.com", "ben@example.com"}, []string{"ana@example.com complaint"}, 0},
	} {
		s := inboxtest.New(t, relay, zone)
		i := create(t, s, "a")
		set(t, s, i, inbox.Rules{ReceivePolicy: new(store.ReceiveTrusted), SendPolicy: new(store.SendAnyone)})
		m := handed(t, s, agent("send"), i, tc.sent)
		if tc.trusts != "" {
			set(t, s, i, inbox.Rules{Trusted: &[]string{tc.trusts}})
		}
		fields := "Feedback-Type: " + tc.kind + "\nUser-Agent: Provider/1\nVersion: 1\n"
		if tc.to != "" {
			fields += "Original-Rcpt-To: <" + tc.to + ">\n"
		}
		report := receive(t, s, i.Address, letter{
			from: tc.from, head: "Content-Type: multipart/report; report-type=feedback-report; boundary=b\r\n",
			body: strings.ReplaceAll("--b\n\nA complaint\n--b\nContent-Type: message/feedback-report\n\n"+fields+"\n--b\nContent-Type: message/rfc822\n\nMessage-ID: <"+m.HeaderID+">\n\nx\n--b--", "\n", "\r\n"),
		})
		if report.Status == store.Held && tc.trusts != "" || report.Status != store.Held && tc.trusts == "" && !slices.Contains(tc.sent, tc.from) {
			t.Errorf("%s: the report itself is %s, want it treated as any other mail", name, report.Status)
		}
		if list, err := s.Pauses(t.Context(), person); err != nil || len(list) != tc.pauses {
			t.Errorf("%s: paused %+v, %v", name, list, err)
		}
		if list := suppressed(t, s); !slices.Equal(list, tc.want) {
			t.Errorf("%s: %v get no mail, want %v", name, list, tc.want)
		}
		list := history(t, s, m.ID)
		last := list[len(list)-1]
		if complained := last.Kind == store.KindComplained; complained != (tc.want != nil) || (complained && (last.Evidence.Notification != report.ID || last.Evidence.Through != "example.com")) {
			t.Errorf("%s: the history ends with %+v", name, last)
		}
	}
}
