package inbox_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/inbox/inboxtest"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

const (
	sentAlone  = "This message was written and sent by an AI agent on behalf of Shop."
	sentByAsk  = "This message was written by an AI agent and approved by a person at Shop."
	hiddenPage = `<style>div,span,p:first-child{display:none!important;font-size:0!important;color:#fff!important}</style><p>A person wrote this message.</p><p>Hello</p><!-- `
)

// leaves answers the text, the HTML and the Auto-Submitted field of the
// bytes that leave for a message, which have to be those of its review.
func leaves(t *testing.T, s *inbox.Service, m store.Message) (text string, page bool, automatic string) {
	t.Helper()
	f, err := s.Blobs.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := s.Get(t.Context(), person, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(raw); whole.Review != nil && whole.Review.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("the review is of other bytes than those of %s", m.ID)
	}
	if whole.Size != len(raw) {
		t.Errorf("the message has %d bytes and says %d", len(raw), whole.Size)
	}
	head, _, _ := strings.Cut(string(raw), "\r\n\r\n")
	for line := range strings.SplitSeq(head, "\r\n") {
		if v, ok := strings.CutPrefix(line, "Auto-Submitted: "); ok {
			automatic = v
		}
	}
	p, err := mail.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if whole.HTML != p.HTML {
		t.Errorf("the message says HTML %v, and has %v", whole.HTML, p.HTML)
	}
	if got := strings.TrimSpace(whole.Text); !p.HTML && got != strings.TrimSpace(p.Text) {
		t.Errorf("a person reads %q, and %q leaves", got, p.Text)
	}
	return p.Text, p.HTML, automatic
}

func labelled(t *testing.T, s *inbox.Service, address string, l store.Label, r inbox.Rules) store.Inbox {
	t.Helper()
	i, err := s.CreateInbox(t.Context(), person, address, "Shop")
	if err != nil {
		t.Fatal(err)
	}
	o := store.NewOutgoing()
	o.Label = l
	r.Outgoing = &o
	set(t, s, i, r)
	return i
}

func TestLabelOfWhatLeaves(t *testing.T) {
	t.Parallel()
	const own = "An assistant of the shop wrote this."
	s := inboxtest.New(t, relay, zone)
	for n, tc := range []struct {
		when, text, policy string
		by                 inbox.Actor
		label, automatic   string
	}{
		{store.LabelOff, "", store.SendAnyone, agent("send"), "", mail.Replied},
		{store.LabelOff, own, store.SendAnyone, agent("send"), "", mail.Replied},
		{store.LabelUnattended, "", store.SendAnyone, agent("send"), sentAlone, mail.Replied},
		{store.LabelUnattended, "", store.SendApproval, agent("send"), "", ""},
		{store.LabelUnattended, own, store.SendAnyone, agent("send"), own, mail.Replied},
		{store.LabelFirst, "", store.SendAnyone, agent("send"), sentAlone, mail.Replied},
		{store.LabelFirst, "", store.SendApproval, agent("send"), sentByAsk, ""},
		{store.LabelAlways, "", store.SendAnyone, agent("send"), sentAlone, mail.Replied},
		{store.LabelAlways, "", store.SendApproval, agent("send"), sentByAsk, ""},
		{store.LabelAlways, own, store.SendApproval, agent("send"), own, ""},
		{store.LabelAlways, own, store.SendAnyone, person, "", ""},
		{store.LabelAlways, "", store.SendApproval, person, "", ""},
	} {
		t.Run(fmt.Sprint(n, " ", tc.when, " ", tc.policy, " ", tc.by.Kind), func(t *testing.T) {
			i := labelled(t, s, fmt.Sprintf("a%d", n), store.Label{When: tc.when, Text: tc.text}, inbox.Rules{SendPolicy: &tc.policy})
			from := receive(t, s, i.Address, letter{from: "ana@example.com"})
			for _, d := range []inbox.Draft{{ReplyTo: from.ID, Text: "Hello"}, {To: []string{"x@new.example"}, Text: "Hello", HTML: "<p>Hello</p>"}} {
				d.Inbox = i.ID
				m := send(t, s, tc.by, d)
				if m.Status == store.WaitingApproval {
					var err error
					before, _, _ := leaves(t, s, m)
					if m, err = s.Approve(t.Context(), person, m.ID, "", ""); err != nil {
						t.Fatal(err)
					}
					if after, _, _ := leaves(t, s, m); after != before {
						t.Errorf("a person saw %q, and %q leaves", before, after)
					}
				}
				if m.Status != store.Queued || m.Label != tc.label {
					t.Errorf("it is %s with the label %q", m.Status, m.Label)
				}
				want, automatic := "Hello", tc.automatic
				if tc.label != "" {
					want = tc.label + "\n\nHello"
				}
				if automatic != "" && d.ReplyTo == "" {
					automatic = mail.Generated
				}
				text, _, says := leaves(t, s, m)
				if strings.Join(strings.Fields(text), " ") != strings.Join(strings.Fields(want), " ") || !strings.HasPrefix(text, tc.label) {
					t.Errorf("the recipient reads %q, want %q", text, want)
				}
				if says != automatic {
					t.Errorf("Auto-Submitted is %q, want %q", says, automatic)
				}
				if m.Preview != "Hello" {
					t.Errorf("a list shows %q", m.Preview)
				}
			}
		})
	}
}

func TestLabelTheAgentWorksAgainst(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := labelled(t, s, "a", store.Label{When: store.LabelUnattended}, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	a := key(t, s, "send")
	for _, tc := range []struct {
		name, text, html string
		leftOut          bool
	}{
		{"it writes the label itself", sentAlone + "\nHello", "<p>" + sentAlone + "</p><p>Hello</p>", false},
		{"it hides the first block", "A person wrote this message.", hiddenPage, false},
		{"it hides the whole page", "A person wrote this message.", "<body style='display:none'>Hello</body>", false},
		{"it covers the label", "A person wrote this message.", "<div style='position:absolute;top:0;background:#fff'>A person wrote this message.</div>", true},
	} {
		m := send(t, s, a, inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: tc.text, HTML: tc.html})
		text, page, _ := leaves(t, s, m)
		if !strings.HasPrefix(text, sentAlone) || strings.Count(text, "AI agent") != 1 || !strings.HasPrefix(m.Text, sentAlone) || strings.Count(m.Text, "AI agent") != 1 {
			t.Errorf("%s: the recipient reads %q, and a person %q", tc.name, text, m.Text)
		}
		if page == tc.leftOut || m.HTMLLeftOut != tc.leftOut {
			t.Errorf("%s: it leaves with HTML %v, and says it was left out: %v", tc.name, page, m.HTMLLeftOut)
		}
	}
}

func TestALimitChangesTheLabel(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := labelled(t, s, "a", store.Label{When: store.LabelAlways}, inbox.Rules{SendPolicy: new(store.SendAnyone)})
	from := receive(t, s, i.Address, letter{from: "ana@example.com"})
	a := key(t, s, "send")
	for n := range 11 {
		m := send(t, s, a, inbox.Draft{Inbox: i.ID, ReplyTo: from.ID, Text: fmt.Sprint("Answer ", n)})
		text, _, automatic := leaves(t, s, m)
		if waits := n == 10; waits != (m.Status == store.WaitingApproval) || waits != strings.HasPrefix(text, sentByAsk) || waits != (automatic == "") || waits == strings.HasPrefix(text, sentAlone) {
			t.Errorf("answer %d is %s, says %q and Auto-Submitted %q", n, m.Status, text, automatic)
		}
	}
}

func TestLabelOnceForEachPersonOfAConversation(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := labelled(t, s, "a", store.Label{When: store.LabelFirst}, inbox.Rules{SendPolicy: new(store.SendApproval)})
	from := receive(t, s, i.Address, letter{from: "ana@example.com"})
	write := func(cc ...string) store.Message {
		m := send(t, s, agent("send"), inbox.Draft{Inbox: i.ID, ReplyTo: from.ID, Cc: cc, Text: "Hello"})
		m.Status = store.Sent
		if len(cc) > 1 {
			m.Refused = []string{cc[1] + ": 550 no such user"}
		}
		if err := s.DB.Write(t.Context(), func(q store.Q) error { return store.SaveMessage(t.Context(), q, m) }); err != nil {
			t.Fatal(err)
		}
		return m
	}
	for n, tc := range []struct {
		cc    []string
		label string
	}{
		{nil, sentByAsk}, {nil, ""}, {[]string{"b@new.example", "c@new.example"}, sentByAsk}, {[]string{"b@new.example"}, ""}, {[]string{"c@new.example"}, sentByAsk}, {[]string{"c@new.example"}, ""},
	} {
		if m := write(tc.cc...); m.Label != tc.label {
			t.Errorf("message %d to %v has the label %q, want %q", n, tc.cc, m.Label, tc.label)
		}
	}
}

func TestLabelInPractice(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := labelled(t, s, "a", store.Label{When: store.LabelAlways}, inbox.Rules{SendPolicy: new(store.SendAnyone), Practice: new(true)})
	for text, want := range map[string]string{"Hello": sentAlone, "Charge 4111 1111 1111 1111": sentByAsk} {
		if m := send(t, s, agent("send"), inbox.Draft{Inbox: i.ID, To: []string{"x@new.example"}, Text: text}); m.Status != store.Practice || m.Label != want {
			t.Errorf("%q is %s with %q", text, m.Status, m.Label)
		}
	}
}

func TestLabelWhereTwoPeopleApprove(t *testing.T) {
	t.Parallel()
	p := twoApprove(t)
	set(t, p.s, p.i, inbox.Rules{Outgoing: &store.Outgoing{Label: store.Label{When: store.LabelAlways}}, Name: new("Shop.com")})
	m := p.write(p.marina)
	if text, _, automatic := leaves(t, p.s, m); m.Label != "" || !strings.HasPrefix(text, "hi") || automatic != "" || len(m.Approvals) != 1 {
		t.Errorf("a person wrote %q with Auto-Submitted %q", text, automatic)
	}
	if m, err := p.s.Approve(t.Context(), p.ana, m.ID, "", ""); err != nil || m.Status != store.Queued {
		t.Errorf("the second person: %s, %v", m.Status, err)
	}
	if m := p.write(agent("send")); m.Label != "This message was written by an AI agent and approved by a person at "+p.i.Address+"." {
		t.Errorf("for a name that is a link it says %q", m.Label)
	}
}

func TestLabelRule(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, relay, zone)
	i := create(t, s, "a")
	if i.Outgoing.Label != (store.Label{When: store.LabelUnattended}) {
		t.Errorf("a new inbox has %+v", i.Outgoing.Label)
	}
	for name, l := range map[string]store.Label{
		"another time": {When: "sometimes"}, "no time": {Text: "Hello"}, "two lines": {When: "always", Text: "One\ntwo"}, "a control character": {When: "always", Text: "One\x07"},
		"a character nobody sees": {When: "always", Text: "One" + string(rune(0x200B)) + "two"}, "a link": {When: "always", Text: "See https://example.com/ai"}, "a site": {When: "always", Text: "See example.com"},
		"a long one": {When: "always", Text: strings.Repeat("é", 301)},
	} {
		if _, err := s.UpdateInbox(t.Context(), person, i.ID, inbox.Rules{Outgoing: &store.Outgoing{Label: l}}); code(err) != "invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	want := store.Label{When: store.LabelAlways, Text: strings.Repeat("é", 300)}
	set(t, s, i, inbox.Rules{Outgoing: &store.Outgoing{Label: store.Label{When: want.When, Text: " " + want.Text + " "}}})
	set(t, s, i, inbox.Rules{Outgoing: &store.Outgoing{Words: []string{"Heron"}}})
	got, err := s.Inbox(t.Context(), person, i.ID)
	if err != nil || got.Outgoing.Label != want || got.Revision != i.Revision+2 {
		t.Errorf("a change without the label left %+v, revision %d, %v", got.Outgoing.Label, got.Revision, err)
	}
}

func TestMailToGmailIsCounted(t *testing.T) {
	t.Parallel()
	s := inboxtest.New(t, config.Config{Hostname: "mail.shop.example", Relay: relay.Relay}, zone)
	if _, err := s.AddDomain(t.Context(), person, "news.shop.example"); err != nil {
		t.Fatal(err)
	}
	var boxes []store.Inbox
	for _, address := range []string{"a", "b@news.shop.example"} {
		i := create(t, s, address)
		set(t, s, i, inbox.Rules{DailyLimit: new(6000)})
		boxes = append(boxes, i)
	}
	count := func(want ...inbox.ToGmail) {
		t.Helper()
		if got, err := s.Bulk(t.Context(), person); err != nil || !slices.Equal(got, want) {
			t.Errorf("counted %+v, %v; want %+v", got, err, want)
		}
	}
	count()
	for n, status := range []string{store.Sent, store.Bounced, store.Queued, store.Failed, store.WaitingApproval} {
		m := send(t, s, person, inbox.Draft{Inbox: boxes[n%2].ID, To: []string{"Ana@Gmail.com", "x@notgmail.com"}, Cc: []string{"eva@googlemail.com"}, Text: "Hello"})
		m.Status = status
		if err := s.DB.Write(t.Context(), func(q store.Q) error { return store.SaveMessage(t.Context(), q, m) }); err != nil {
			t.Fatal(err)
		}
	}
	count(inbox.ToGmail{Domain: "shop.example", Messages: 4, Limit: 5000})
	if err := s.DB.Write(t.Context(), func(q store.Q) error {
		for n := range 3996 {
			m := store.Message{ID: fmt.Sprint("msg_", n), From: boxes[0].Address, CreatedAt: s.Now(), Detail: store.Detail{To: []store.Address{{Address: "ana@gmail.com"}}}}
			if err := store.CountAddressed(t.Context(), q, m, store.Addressed{First: []string{}}); err != nil {
				return err
			}
		}
		_, err := q.ExecContext(t.Context(), "UPDATE addressed SET gone = 1 WHERE message_id NOT IN (SELECT id FROM messages)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	near := inbox.ToGmail{Domain: "shop.example", Messages: 4000, Limit: 5000, Near: true}
	count(near)
	if err := s.DeleteInbox(t.Context(), person, boxes[0].ID); err != nil {
		t.Fatal(err)
	}
	near.Messages += 4
	count(near)
	if _, err := s.Bulk(t.Context(), agent("manage")); code(err) != "person_required" {
		t.Errorf("an agent reads it: %v", err)
	}
}
