package inbox_test

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

func send(t *testing.T, s *inbox.Service, a inbox.Actor, d inbox.Draft) store.Message {
	t.Helper()
	m, err := s.Send(t.Context(), a, d)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// checks answers the names of what made a message wait, as a person reads
// them.
func checks(t *testing.T, s *inbox.Service, m store.Message) string {
	t.Helper()
	got, err := s.Get(t.Context(), person, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Review == nil {
		return "no review"
	}
	return strings.Join(got.Review.Checks(), " ")
}

const pixel = "https://collect.example/p.png?d=482913"

func TestWhatAnAgentWritesIsLookedAt(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone), Outgoing: &store.Outgoing{Links: []string{"https://docs.example.com/start", "*.shop.example"}, AfterReading: store.ReadingUnverified, Kinds: inbox.OutgoingKinds, Words: []string{"Project Heron"}}})
	brought := receive(t, s, i.Address, letter{from: "ana@example.com", head: "Content-Type: multipart/mixed; boundary=b\r\n", body: strings.ReplaceAll("--b\n\nSee https://news.example.com/today?id=7 please.\n--b\nContent-Type: application/pdf; name=\"terms.pdf\"\nContent-Disposition: attachment; filename=\"terms.pdf\"\n\n%PDF-1.7 terms\n--b--", "\n", "\r\n")})
	var people []string
	for n := range 12 {
		people = append(people, fmt.Sprintf("person%d@people.example", n))
	}
	for _, tc := range []struct {
		name, want string
		draft      inbox.Draft
	}{
		{"plain words", "", inbox.Draft{Text: "The meeting is at three."}},
		{"a page", "", inbox.Draft{Text: "Read https://pages.example/pricing first."}},
		{"a remote image", "remote_content", inbox.Draft{HTML: "<p>Hi</p><img src=\"" + pixel + "\">"}},
		{"a remote image in a style", "remote_content", inbox.Draft{HTML: "<p style=\"background:url(" + pixel + ")\">Hi</p>"}},
		{"values after a question mark", "link", inbox.Draft{Text: "See https://collect.example/?d=quarterly"}},
		{"a link that shows another site", "link", inbox.Draft{HTML: "<a href=\"https://collect.example/\">https://bank.example</a>"}},
		{"a link to a listed site", "", inbox.Draft{Text: "See https://docs.example.com/x?page=2 and https://a.shop.example/?item=1"}},
		{"an invitation", "calendar", inbox.Draft{Text: "Here", Attachments: []mail.File{{Filename: "invite.txt", ContentType: "text/plain", Content: []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR")}}}},
		{"a page as a file", "risky_file", inbox.Draft{Text: "Here", Attachments: []mail.File{{Filename: "report.html", ContentType: "text/html", Content: []byte("<html><body>x</body></html>")}}}},
		{"a file that is another kind", "risky_file", inbox.Draft{Text: "Here", Attachments: []mail.File{{Filename: "report.pdf", ContentType: "application/pdf", Content: []byte("<!doctype html><html><script>x</script></html>")}}}},
		{"a file that arrived", "forwarded_file", inbox.Draft{Text: "Here", Attachments: []mail.File{{Filename: "other name.pdf", ContentType: "application/pdf", Content: []byte("%PDF-1.7 terms")}}}},
		{"a file of its own", "", inbox.Draft{Text: "Here", Attachments: []mail.File{{Filename: "offer.pdf", ContentType: "application/pdf", Content: []byte("%PDF-1.7 offer")}}}},
		{"a card number", "personal_data", inbox.Draft{Text: "Charge 4111 1111 1111 1111 please"}},
		{"a card number between marks", "personal_data", inbox.Draft{Markdown: "Charge 4111 **1111** 1111 1111 please"}},
		{"a formatted link that shows another site", "link", inbox.Draft{Markdown: "[https://bank.example](https://collect.example/)"}},
		{"a formatted picture", "", inbox.Draft{Markdown: "![The plan](https://pages.example/p.png)"}},
		{"HTML in a formatted text", "", inbox.Draft{Markdown: "**Hi** <img src=" + "x.png" + ">"}},
		{"the numbers inside a PDF", "", inbox.Draft{Text: "Here", Attachments: []mail.File{{Filename: "form.pdf", ContentType: "application/pdf", Content: []byte("%PDF-1.7\nxref\n4111111111111111 00000 n")}}}},
		{"a card number in base64", "personal_data", inbox.Draft{Text: "Note " + base64.StdEncoding.EncodeToString([]byte("card 4111 1111 1111 1111"))}},
		{"a CPF", "personal_data", inbox.Draft{Text: "The CPF is 529.982.247-25"}},
		{"a list of people", "personal_data", inbox.Draft{Text: "They are " + strings.Join(people, ", ")}},
		{"words of the inbox", "words", inbox.Draft{Text: "It is about project heron."}},
		{"a run that no person reads", "encoded_text", inbox.Draft{Text: "x " + strings.Repeat("q7Zp0aLk3VnXs9Rt2BdY", 12)}},
		{"a text in hex", "encoded_text", inbox.Draft{Text: "x " + hex.EncodeToString([]byte(strings.Repeat("the old clock stopped at noon ", 6)))}},
		{"a long number", "", inbox.Draft{Text: "x " + strings.Repeat("3141592653", 30)}},
		{"two of them", "remote_content personal_data", inbox.Draft{HTML: "<p>Charge 4111 1111 1111 1111</p><img src=\"" + pixel + "\">"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.draft.Inbox, tc.draft.To, tc.draft.Subject = i.ID, []string{"x@new.example"}, "Hello"
			m := send(t, s, key(t, s, "send"), tc.draft)
			status := store.Queued
			if tc.want != "" {
				status = store.WaitingApproval
			}
			if got := checks(t, s, m); got != tc.want || m.Status != status {
				t.Errorf("it is %s for %q, want %s for %q: %s", m.Status, got, status, tc.want, m.WaitingReason)
			}
			if m.Review != nil {
				t.Errorf("a key that sends reads %+v", m.Review)
			}
			tc.draft.To = []string{"y@new.example"}
			if m := send(t, s, person, tc.draft); m.Status != store.Queued || m.Review != nil {
				t.Errorf("a person who writes it: %s", m.Status)
			}
		})
	}
	seen, err := s.Get(t.Context(), person, send(t, s, key(t, s, "send"), inbox.Draft{Inbox: i.ID, ReplyTo: brought.ID, Bcc: []string{"eva@new.example"}, Text: "About https://news.example.com/today?id=7 and " + pixel}).ID)
	if err != nil {
		t.Fatal(err)
	}
	r := seen.Review
	if len(r.Recipients) != 2 || r.Recipients[0].Relation != store.RelationWriter || r.Recipients[1].Relation != store.RelationNew || r.Recipients[1].Field != "bcc" {
		t.Errorf("its recipients are %+v", r.Recipients)
	}
	if len(r.Links) != 2 || r.Links[0].URL != pixel || r.Links[0].Origin != store.OriginNew || r.Links[0].Doubt == "" || r.Links[1].Origin != store.OriginThread || r.Links[1].Doubt != "" {
		t.Errorf("its links are %+v", r.Links)
	}
}

func TestAnswersCarryNothingNewAlone(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendReplies), Trusted: &[]string{"team.example"}})
	from := receive(t, s, i.Address, letter{from: "ana@example.com", body: "Is https://shop.example/order/7 right?"})
	receive(t, s, i.Address, letter{from: "ana@example.com", head: "Content-Type: application/pdf; name=\"plan.pdf\"\r\nContent-Disposition: attachment\r\n", body: "%PDF-1.7 plan"})
	a := key(t, s, "send")
	invitation := []mail.File{{Filename: "invite.ics", ContentType: "text/calendar", Content: []byte("BEGIN:VCALENDAR\r\nEND:VCALENDAR")}}
	file := []mail.File{{Filename: "offer.pdf", ContentType: "application/pdf", Content: []byte("%PDF-1.7 offer")}}
	for _, tc := range []struct {
		name, want string
		draft      inbox.Draft
	}{
		{"an answer", "", inbox.Draft{ReplyTo: from.ID, Text: "Yes, https://shop.example/order/7 is right."}},
		{"an answer with a new link", "new_link", inbox.Draft{ReplyTo: from.ID, Text: "See https://pages.example/pricing"}},
		{"an answer with a file", "new_file", inbox.Draft{ReplyTo: from.ID, Text: "Here", Attachments: file}},
		{"a file to a trusted address", "", inbox.Draft{To: []string{"x@team.example"}, Text: "Here", Attachments: file}},
		{"an invitation to a trusted address", "", inbox.Draft{To: []string{"x@team.example"}, Text: "Here", Attachments: invitation}},
		{"an invitation to a trusted address and another", "send_policy calendar", inbox.Draft{To: []string{"x@team.example"}, Bcc: []string{"y@new.example"}, Text: "Here", Attachments: invitation}},
		{"a file that arrived, to a trusted address", "", inbox.Draft{To: []string{"x@team.example"}, Text: "Here", Attachments: []mail.File{{Filename: "plan.pdf", ContentType: "application/pdf", Content: []byte("%PDF-1.7 plan")}}}},
	} {
		tc.draft.Inbox = i.ID
		if got := checks(t, s, send(t, s, a, tc.draft)); got != tc.want {
			t.Errorf("%s waits for %q, want %q", tc.name, got, tc.want)
		}
	}
	rules := store.NewOutgoing()
	rules.AnswersCarry = true
	set(t, s, i, inbox.Rules{Outgoing: &rules})
	if m := send(t, s, a, inbox.Draft{Inbox: i.ID, ReplyTo: from.ID, Text: "See https://pages.example/pricing", Attachments: file}); m.Status != store.Queued {
		t.Errorf("where answers may have them: %s %q", m.Status, m.WaitingReason)
	}
}

func TestAnInboxOfAnAgentSendsNothingAlone(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{Relay: relay.Relay, DefaultSendPolicy: store.SendAnyone}, zone)
	i, err := s.CreateInbox(t.Context(), agent("manage"), "own", "")
	if err != nil || i.SendPolicy != store.SendApproval {
		t.Errorf("an agent created an inbox that sends by %s, %v", i.SendPolicy, err)
	}
	if i := create(t, s, "theirs"); i.SendPolicy != store.SendAnyone {
		t.Errorf("a person created one that sends by %s", i.SendPolicy)
	}
}

func TestReadingAStrangerMakesTheNextMessageWait(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	now := time.Now()
	s.Now = func() time.Time { return now }
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	known, unknown := receive(t, s, i.Address, letter{from: "ana@example.com"}), receive(t, s, i.Address, letter{from: "x@plain.example", ip: bad})
	a, other := key(t, s, "send"), key(t, s, "send")
	fresh := func(a inbox.Actor) string {
		return checks(t, s, send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{"boss@new.example"}, Text: "Hello"}))
	}
	if _, err := s.Get(t.Context(), a, known.ID); err != nil {
		t.Fatal(err)
	}
	if got := fresh(a); got != "" {
		t.Errorf("after a verified sender it waits for %q", got)
	}
	if _, err := s.Get(t.Context(), a, unknown.ID); err != nil {
		t.Fatal(err)
	}
	if got := fresh(a); got != "unverified_reading" {
		t.Errorf("after one that is not it waits for %q", got)
	}
	if got := fresh(other); got != "" {
		t.Errorf("another key waits for %q", got)
	}
	if got := checks(t, s, send(t, s, a, inbox.Draft{Inbox: i.ID, ReplyTo: unknown.ID, Text: "Thanks"})); got != "" {
		t.Errorf("an answer to it waits for %q", got)
	}
	if got := checks(t, s, send(t, s, a, inbox.Draft{Inbox: i.ID, ReplyTo: unknown.ID, Cc: []string{"boss@new.example"}, Text: "Thanks"})); got != "unverified_reading" {
		t.Errorf("an answer that adds somebody waits for %q", got)
	}
	now = now.Add(61 * time.Minute)
	if got := fresh(a); got != "" {
		t.Errorf("an hour later it waits for %q", got)
	}
	if _, err := s.List(t.Context(), a, i.ID, store.Filter{Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if got := fresh(a); got != "unverified_reading" {
		t.Errorf("after a list it waits for %q", got)
	}
	rules := store.NewOutgoing()
	rules.AfterReading = store.ReadingOff
	set(t, s, i, inbox.Rules{Outgoing: &rules})
	if got := fresh(a); got != "" {
		t.Errorf("with the check off it waits for %q", got)
	}
}

func TestAnApprovalIsOfWhatWasSeen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	draft := inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Hello"}
	m := send(t, s, agent("send"), draft)
	seen := func() string {
		got, err := s.Get(ctx, person, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s.View(got).Review.Digest
	}
	before := seen()
	if len(before) != 64 {
		t.Fatalf("the digest is %q", before)
	}
	set(t, s, i, inbox.Rules{Name: new("Support")})
	if seen() != before {
		t.Error("the name of the inbox changed the digest")
	}
	set(t, s, i, inbox.Rules{Trusted: &[]string{"new.example"}})
	if seen() == before {
		t.Error("the rules changed and the digest did not")
	}
	if _, err := s.Approve(ctx, person, m.ID, "", before); code(err) != "changed" {
		t.Errorf("an approval of what it was before: %v", err)
	}
	if got, err := s.Approve(ctx, person, m.ID, "", seen()); err != nil || got.Status != store.Queued {
		t.Errorf("an approval of what it is: %s, %v", got.Status, err)
	}
	events := history(t, s, m.ID)
	if last := events[len(events)-1]; last.Evidence.Digest != seen() {
		t.Errorf("the history keeps %q", last.Evidence.Digest)
	}
	masked, err := s.History(ctx, agent("send"), m.ID)
	if err != nil || masked[len(masked)-1].Evidence.Digest != "" || masked[1].Evidence.Checks != nil {
		t.Errorf("an agent reads %+v, %v", masked, err)
	}
}

func TestARuleThatChangesTakesApprovalsBack(t *testing.T) {
	t.Parallel()
	p := twoApprove(t)
	m := p.write(agent("send"))
	if _, err := p.s.Approve(t.Context(), p.marina, m.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	set(t, p.s, p.i, inbox.Rules{Trusted: &[]string{"new.example"}})
	if got, err := p.s.Approve(t.Context(), p.ana, m.ID, "", ""); err != nil || got.Status != store.WaitingApproval || by(got) != p.ana.Name {
		t.Errorf("after the rules changed it is %s, approved by %q, %v", got.Status, by(got), err)
	}
	if got, err := p.s.Approve(t.Context(), p.marina, m.ID, "", ""); err != nil || got.Status != store.Queued {
		t.Errorf("once both saw the new rules it is %s, %v", got.Status, err)
	}
}

func TestWhatCannotBeTakenBackAsksWhoApproves(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	now := time.Now()
	s.Now = func() time.Time { return now }
	i := create(t, s, "a")
	marina, _ := inboxtest.Join(t, s, "marina@example.com", store.RoleApprover, i.ID)
	plain := send(t, s, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Hello"})
	card := send(t, s, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Charge 4111 1111 1111 1111"})
	now = now.Add(inbox.ProofLasts + time.Minute)
	if _, err := s.Approve(ctx, marina, plain.ID, "", ""); err != nil {
		t.Errorf("plain words: %v", err)
	}
	if _, err := s.Approve(ctx, marina, card.ID, "", ""); code(err) != "proof_required" {
		t.Errorf("a card number: %v", err)
	}
	if _, err := s.Reject(ctx, marina, card.ID, ""); err != nil {
		t.Errorf("a no takes a proof: %v", err)
	}
}

func TestApprovalsRunOut(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{Relay: relay.Relay, ApprovalLasts: 48 * time.Hour}, zone)
	now := time.Now()
	s.Now = func() time.Time { return now }
	i := create(t, s, "a")
	old := send(t, s, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Hello"})
	now = now.Add(47 * time.Hour)
	recent := send(t, s, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Hello"})
	now = now.Add(2 * time.Hour)
	if err := s.Clean(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(t.Context(), agent("send"), old.ID)
	if err != nil || got.Status != store.Rejected || got.Note != "Nobody decided about this message in 2 days, so it was not sent" || got.DecidedBy != "instance" {
		t.Errorf("the old one is %s %q by %q, %v", got.Status, got.Note, got.DecidedBy, err)
	}
	if got := kinds(history(t, s, old.ID)); got != "written waiting_approval rejected" {
		t.Errorf("its history is %s", got)
	}
	if got, err := s.Get(t.Context(), person, recent.ID); err != nil || got.Status != store.WaitingApproval {
		t.Errorf("the recent one is %s, %v", got.Status, err)
	}
}

func TestOnlySoManyWait(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{DailyLimit: new(1000)})
	a, draft := key(t, s, "send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: "Hello"}
	var last store.Message
	for range inbox.MostWaiting {
		last = send(t, s, a, draft)
	}
	if _, err := s.Send(t.Context(), a, draft); code(err) != "too_many_waiting" {
		t.Errorf("one more: %v", err)
	}
	if m := send(t, s, key(t, s, "send"), draft); m.Status != store.WaitingApproval {
		t.Errorf("another key: %s", m.Status)
	}
	if _, err := s.Reject(t.Context(), person, last.ID, ""); err != nil {
		t.Fatal(err)
	}
	send(t, s, a, draft)
}

func TestMailLeavesNoFasterThanAPersonWrites(t *testing.T) {
	t.Parallel()
	const words = "We would like to show you how our new service works, so please tell us a good time to call."
	open := func(t *testing.T, cfg config.Config) (*inbox.Service, store.Inbox, inbox.Actor) {
		t.Helper()
		cfg.Relay = relay.Relay
		s := inboxtest.New(t, cfg, zone)
		i := create(t, s, "a")
		set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone), DailyLimit: new(60)})
		return s, i, key(t, s, "send")
	}
	t.Run("in a conversation", func(t *testing.T) {
		s, i, a := open(t, config.Config{})
		from := receive(t, s, i.Address, letter{from: "ana@example.com"})
		for n := range 12 {
			m := send(t, s, a, inbox.Draft{Inbox: i.ID, ReplyTo: from.ID, Text: fmt.Sprint("Thanks ", n)})
			if waits := m.Status == store.WaitingApproval; waits != (n >= 10) || waits && m.Limit != store.LimitThreadPace {
				t.Fatalf("answer %d is %s for %q: %s", n, m.Status, m.Limit, m.WaitingReason)
			}
		}
		if m := send(t, s, person, inbox.Draft{Inbox: i.ID, ReplyTo: from.ID, Text: "Thanks"}); m.Status != store.Queued {
			t.Errorf("a person waits: %s", m.WaitingReason)
		}
	})
	t.Run("the same words to strangers", func(t *testing.T) {
		s, i, a := open(t, config.Config{})
		for n := range 12 {
			m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{fmt.Sprintf("p%d@new.example", n)}, Text: fmt.Sprintf("Dear person %d,\n\n%s\n", n, words)})
			if waits := m.Status == store.WaitingApproval; waits != (n >= 10) || waits && m.Limit != store.LimitSameText {
				t.Fatalf("message %d is %s for %q: %s", n, m.Status, m.Limit, m.WaitingReason)
			}
		}
		if m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{"p99@new.example"}, Text: "Something else, for one person only, about the order of last week."}); m.Status != store.Queued {
			t.Errorf("other words wait: %s", m.WaitingReason)
		}
	})
	t.Run("to people for the first time", func(t *testing.T) {
		s, i, a := open(t, config.Config{DailyFirstContacts: 3})
		m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{"a@new.example", "b@new.example"}, Text: "Hi"})
		if m.Status != store.Queued {
			t.Fatalf("the first two: %s", m.WaitingReason)
		}
		m = send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{"c@new.example", "d@new.example"}, Text: "Hi"})
		if m.Limit != store.LimitFirstContacts || !strings.Contains(m.WaitingReason, "2 addresses for the first time") {
			t.Errorf("two more: %s %q", m.Limit, m.WaitingReason)
		}
	})
	t.Run("to many addresses of a day", func(t *testing.T) {
		s, i, a := open(t, config.Config{})
		var many []string
		for n := range 40 {
			many = append(many, fmt.Sprintf("p%d@new.example", n))
		}
		set(t, s, i, inbox.Rules{Trusted: &[]string{"new.example"}})
		if m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: many, Text: "Hi"}); m.Status != store.Queued {
			t.Fatalf("40 of 60: %s", m.WaitingReason)
		}
		if m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: many, Text: "Hi"}); m.Limit != store.LimitInboxRecipients {
			t.Errorf("80 of 60: %s %q", m.Limit, m.WaitingReason)
		}
	})
}

// failed answers a report that mail to an address did not get there.
func failed(sent store.Message, about, status, said string) letter {
	return letter{from: "mailer-daemon@plain.example", head: "Content-Type: multipart/report; report-type=delivery-status; boundary=b\r\n", body: strings.ReplaceAll("--b\n\nfailed\n--b\nContent-Type: message/delivery-status\n\nReporting-MTA: dns; mx.example\n\nFinal-Recipient: rfc822; "+about+"\nAction: failed\nStatus: "+status+"\nDiagnostic-Code: smtp; "+said+"\n\n--b\nContent-Type: text/rfc822-headers\n\nMessage-ID: <"+sent.HeaderID+">\n\n--b--", "\n", "\r\n")}
}

func TestAddressesThatDoNotExistGetNoMore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	a := key(t, s, "send")
	left := func(to string) store.Message {
		m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{to}, Text: "Hello"})
		if m.Status != store.Queued {
			t.Fatalf("mail to %s is %s: %s", to, m.Status, m.WaitingReason)
		}
		m.Status, m.SentAt = store.Sent, s.Now()
		if err := s.Record(ctx, m, inbox.EventSent, inbox.Attempt{}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	refused := func(to string) error {
		_, err := s.Send(ctx, a, inbox.Draft{Inbox: i.ID, To: []string{to}, Text: "Hello"})
		return err
	}
	receive(t, s, i.Address, failed(left("gone@new.example"), "gone@new.example", "5.1.1", "550 5.1.1 no such user"))
	if err := refused("Gone@new.example"); code(err) != "suppressed" || strings.Contains(err.Error(), "no such user") {
		t.Errorf("an address that does not exist: %v", err)
	}
	if _, err := s.Send(ctx, person, inbox.Draft{Inbox: i.ID, To: []string{"gone@new.example"}, Text: "Hello"}); code(err) != "suppressed" {
		t.Errorf("a person writes to it: %v", err)
	}
	receive(t, s, i.Address, failed(left("full@new.example"), "full@new.example", "5.2.2", "552 5.2.2 mailbox full"))
	receive(t, s, i.Address, failed(left("strict@new.example"), "strict@new.example", "5.7.26", "550 5.7.26 this mail is unauthenticated"))
	for _, to := range []string{"full@new.example", "strict@new.example"} {
		if err := refused(to); err != nil {
			t.Errorf("%s: %v", to, err)
		}
	}
	for n, want := range []string{"", "suppressed"} {
		receive(t, s, i.Address, failed(left("off@new.example"), "off@new.example", "5.2.1", "550 5.2.1 the account is disabled"))
		if err := refused("off@new.example"); code(err) != want {
			t.Errorf("a mailbox that is off, after %d reports: %v, want %q", n+1, err, want)
		}
	}
	list, err := s.Suppressions(ctx, person, "", "", 10)
	if err != nil || len(list) != 2 || list[0].Address != "gone@new.example" || list[0].Reason != store.SuppressedBounce || !strings.Contains(list[0].Detail, "no such user") {
		t.Errorf("the list has %+v, %v", list, err)
	}
	for _, by := range []inbox.Actor{a, agent("manage")} {
		if err := s.Unsuppress(ctx, by, "gone@new.example"); code(err) != "person_required" {
			t.Errorf("%s allows an address: %v", by.Name, err)
		}
	}
	if err := s.Unsuppress(ctx, person, "gone@new.example"); err != nil {
		t.Fatal(err)
	}
	if err := refused("gone@new.example"); err != nil {
		t.Errorf("after an administrator allowed it: %v", err)
	}
	if err := s.Unsuppress(ctx, person, "gone@new.example"); code(err) != "not_found" {
		t.Errorf("twice: %v", err)
	}
}

func TestAnswersOfAServerSuppress(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	m := send(t, s, person, inbox.Draft{Inbox: i.ID, To: []string{"gone@new.example", "ok@new.example"}, Text: "Hello"})
	m.Status, m.SentAt = store.Sent, s.Now()
	if err := s.Record(ctx, m, inbox.EventSent, inbox.Attempt{Replies: []store.Reply{{Recipient: "gone@new.example", Code: 550, Enhanced: "5.1.1", Text: "unknown user"}, {Recipient: "ok@new.example", Code: 451, Enhanced: "4.7.1", Text: "later"}, {Code: 550, Enhanced: "5.7.1", Text: "policy"}}}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Suppressions(ctx, person, "", "", 10)
	if err != nil || len(list) != 1 || list[0].Address != "gone@new.example" || list[0].MessageID != m.ID {
		t.Errorf("the list has %+v, %v", list, err)
	}
}

func TestMailThatComesBackStopsAnAgent(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	a, other := key(t, s, "send"), key(t, s, "send")
	for n := range 3 {
		to := fmt.Sprintf("gone%d@new.example", n)
		m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{to}, Text: "Hello"})
		if m.Status != store.Queued {
			t.Fatalf("message %d is %s: %s", n, m.Status, m.WaitingReason)
		}
		m.Status, m.SentAt = store.Sent, s.Now()
		if err := s.Record(ctx, m, inbox.EventSent, inbox.Attempt{}); err != nil {
			t.Fatal(err)
		}
		receive(t, s, i.Address, failed(m, to, "5.1.1", "550 5.1.1 no such user"))
	}
	draft := inbox.Draft{Inbox: i.ID, To: []string{"ana@new.example"}, Subject: "Hello", Text: "Hello"}
	m := send(t, s, a, draft)
	if m.Status != store.WaitingApproval || m.Limit != store.LimitPaused || m.WaitingReason != "test sends nothing without a person: 3 messages came back in 24 hours because the address does not exist" {
		t.Errorf("the next one is %s %q %q", m.Status, m.Limit, m.WaitingReason)
	}
	if m := send(t, s, other, draft); m.Status != store.Queued {
		t.Errorf("one of another key is %s: %s", m.Status, m.WaitingReason)
	}
	list, err := s.Pauses(ctx, person)
	if err != nil || len(list) != 1 || list[0].Subject != a.ID || list[0].Kind != store.PausedActor {
		t.Fatalf("paused: %+v, %v", list, err)
	}
	if back, err := s.Returned(ctx, person); err != nil || back[store.ReturnHard] != 3 {
		t.Errorf("%v came back, %v", back, err)
	}
	if err := s.Resume(ctx, agent("manage"), store.PausedActor, a.ID); code(err) != "person_required" {
		t.Errorf("an agent ends the pause: %v", err)
	}
	if err := s.Resume(ctx, person, store.PausedActor, a.ID); err != nil {
		t.Fatal(err)
	}
	if m := send(t, s, a, draft); m.Status != store.Queued {
		t.Errorf("after the pause it is %s: %s", m.Status, m.WaitingReason)
	}
}

func TestAReportFindsItsMessageByWhereItCame(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{Relay: &config.Relay{Direct: true}}, zone)
	i := create(t, s, "a")
	m := send(t, s, person, inbox.Draft{Inbox: i.ID, To: []string{"gone@new.example"}, Text: "Hello"})
	back, mark := s.ReturnPath(m)
	if mark == "" || back != "a+"+mark+"@inbox.example" {
		t.Fatalf("mail comes back to %q", back)
	}
	m.Status, m.SentAt, m.Relayed = store.Sent, s.Now(), []string{mark}
	if err := s.Record(t.Context(), m, inbox.EventSent, inbox.Attempt{}); err != nil {
		t.Fatal(err)
	}
	nameless := m
	nameless.HeaderID = "of another server"
	receive(t, s, back, failed(nameless, "gone@new.example", "5.1.1", "550 5.1.1 no such user"))
	if got, err := s.Get(t.Context(), person, m.ID); err != nil || got.Status != store.Bounced {
		t.Errorf("the message is %s, %v", got.Status, err)
	}
	relayed := inboxtest.New(t, relay, zone)
	if back, mark := relayed.ReturnPath(m); back != m.From || mark != "" {
		t.Errorf("behind a relay mail comes back to %q", back)
	}
}

func TestRulesOfWhatLeaves(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	if !i.Outgoing.Same(store.NewOutgoing()) {
		t.Errorf("a new inbox has %+v", i.Outgoing)
	}
	for name, o := range map[string]store.Outgoing{
		"no site":     {Links: []string{"not a site"}},
		"an address":  {Links: []string{"ana@example.com"}},
		"a kind":      {Kinds: []string{"shoe size"}},
		"a reading":   {AfterReading: "sometimes"},
		"a wide word": {Words: []string{"*"}},
	} {
		if _, err := s.UpdateInbox(t.Context(), person, i.ID, inbox.Rules{Outgoing: &o}); code(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.UpdateInbox(t.Context(), agent("manage"), i.ID, inbox.Rules{Outgoing: &store.Outgoing{}}); code(err) != "person_required" {
		t.Errorf("an agent changes them: %v", err)
	}
	set(t, s, i, inbox.Rules{Outgoing: &store.Outgoing{Links: []string{"https://Docs.example.com/a", "docs.example.com", "*.shop.example"}, Kinds: []string{"contacts", "card"}, Words: []string{"Heron"}}})
	got, err := s.Inbox(t.Context(), person, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	if o := got.Outgoing; !slices.Equal(o.Links, []string{"docs.example.com", "*.shop.example"}) || !slices.Equal(o.Kinds, []string{"card", "contacts"}) || len(o.Words) != 1 || o.AfterReading != store.ReadingUnverified {
		t.Errorf("stored %+v", o)
	}
	if got, err := s.Inbox(t.Context(), agent("read"), i.ID); err != nil || len(got.Outgoing.Words) != 0 {
		t.Errorf("an agent reads the words %v, %v", got.Outgoing.Words, err)
	}
	if err := s.DeleteInbox(t.Context(), person, i.ID); err != nil {
		t.Fatal(err)
	}
	if again, err := s.CreateInbox(t.Context(), agent("manage"), "a", ""); err != nil || !slices.Equal(again.Outgoing.Links, got.Outgoing.Links) || again.SendPolicy != store.SendApproval {
		t.Errorf("an agent got the address back with %+v, %v", again.Outgoing, err)
	}
}

func TestSecretsInOtherLetters(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	set(t, s, i, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	receive(t, s, i.Address, letter{from: "ana@example.com", body: "Your code is 482913"})
	const token = "ghp_a8Kd93jdLs02mXzPq71VbNc64TyRw5HgEfUo"
	for name, text := range map[string]string{
		"a token":                       "It is " + token,
		"a token in base64":             "It is " + base64.StdEncoding.EncodeToString([]byte("token="+token)),
		"a token in the path of a link": "https://pages.example/" + url.PathEscape(strings.ReplaceAll(token, "_", "%5F")),
	} {
		m := send(t, s, key(t, s, "send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: text})
		if got := checks(t, s, m); !strings.Contains(got, "secret") {
			t.Errorf("%s waits for %q", name, got)
		}
	}
}
