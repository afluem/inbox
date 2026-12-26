package sample_test

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/afluem/inbox/internal/sample"
	"github.com/afluem/inbox/internal/store"
)

const inboxes = `
title = "Every state"
[[domain]]
name = "agents.example.org"
records = "some"
[[inbox]]
address = "a"
name = "A"
[[inbox]]
address = "b@agents.example.org"
send_policy = "anyone"
receive_policy = "trusted"
trusted = ["friend.example"]
daily_limit = 20
[[person]]
email = "rosa@one.example"
role = "approver"
inboxes = ["a"]
[[person]]
email = "ivo@one.example"
role = "reader"
invited = "1d"
[[agent]]
name = "Agent"
access = "send"
[[key]]
name = "Key"
access = "send"
inboxes = ["b@agents.example.org"]
[[key]]
name = "Relay"
access = "returns"
[[webhook]]
path = "down/all"
[screening]
inboxes = ["a"]
`

const events = `
[[mail]]
id = "question"
ago = "3d"
to = "a+tag"
from = "Ana <ana@one.example>"
cc = ["Bia <bia@one.example>"]
subject = "Question"
text = "What is it?"
attachments = ["note.txt"]
[[mail]]
id = "forged"
ago = "2d"
to = "a"
from = "Ana <ana@one.example>"
sender = "forged"
status = "held"
subject = "Not me"
html = "page.html"
[[mail]]
id = "stranger"
ago = "2d"
to = "b@agents.example.org"
from = "someone@else.example"
released = "1h"
subject = "Hello"
text = "Hello"
automatic = true
[[mail]]
id = "listed"
ago = "2d"
to = "a"
from = "ana@listed.example"
listed = true
subject = "Listed"
text = "Hello"
[[mail]]
id = "infected"
ago = "2d"
to = "a"
from = "ana@one.example"
virus = "Sample-1"
status = "held"
subject = "Infected"
text = "Hello"
[[mail]]
id = "screened"
ago = "2d"
to = "a"
from = "ana@one.example"
screened = "Looks odd"
status = "held"
subject = "Screened"
text = "Hello"
[[send]]
id = "answer"
ago = "2d23h"
inbox = "a"
by = "Agent"
answers = "question"
decided = "5m"
complained = "2h30m"
text = "An answer."
[[send]]
id = "waits"
ago = "2d22h"
inbox = "a"
by = "Agent"
to = ["x@two.example"]
subject = "Waits"
text = "Waits."
status = "waiting_approval"
[[send]]
id = "rejected"
ago = "2d21h"
inbox = "a"
by = "Agent"
answers = "question"
decided = "1m"
decided_by = "rosa@one.example"
status = "rejected"
note = "Wrong price"
text = "No."
[[send]]
id = "refused"
ago = "1d"
inbox = "b@agents.example.org"
by = "Key"
to = ["nobody@two.example"]
subject = "Refused"
text = "Refused."
status = "failed"
error = "550 5.1.1 No such user"
[[send]]
id = "later"
ago = "10m"
inbox = "b@agents.example.org"
by = "Key"
to = ["slow@two.example"]
subject = "Later"
text = "Later."
status = "queued"
error = "451 4.3.0 Try again later"
[[send]]
id = "returned"
ago = "9m"
inbox = "b@agents.example.org"
to = ["gone@three.example"]
subject = "Returned"
html = "page.html"
status = "bounced"
error = "550 5.1.1 The mailbox does not exist"
`

func files(text string) fstest.MapFS {
	return fstest.MapFS{
		"states/case.toml": {Data: []byte(text)}, "states/page.html": {Data: []byte("<h1>Hello</h1><p>From a page</p>")}, "states/note.txt": {Data: []byte("A note")},
	}
}

func TestFill(t *testing.T) {
	cases, err := sample.Load(files(inboxes + events))
	if err != nil {
		t.Fatal(err)
	}
	outside, err := sample.NewOutside(t.Context(), cases)
	if err != nil {
		t.Fatal(err)
	}
	defer outside.Close()
	dir, now := t.TempDir(), time.Now()
	if err := sample.Fill(t.Context(), dir, []byte("a key for the samples"), sample.Account{Email: "demo@example.com", Password: "sample-mail-only"}, cases, outside, now); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), filepath.Join(dir, "inbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	list, err := store.ListMessages(t.Context(), db.Read(), store.Filter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	people, err := store.ListAccounts(t.Context(), db.Read(), "")
	if err != nil || len(people) != 2 || people[1].Email != "rosa@one.example" || people[1].Role != store.RoleApprover || now.Sub(people[1].LastSeenAt).Round(time.Hour) != 69*time.Hour {
		t.Errorf("the people are %+v, %v", people, err)
	}
	if open, err := store.ListInvitations(t.Context(), db.Read()); err != nil || len(open) != 1 || open[0].Email != "ivo@one.example" {
		t.Errorf("the invitations are %+v, %v", open, err)
	}
	got, told := map[string]string{}, map[string]string{}
	for i, m := range list {
		got[m.Subject] += m.Status + " "
		events, err := store.ListEvents(t.Context(), db.Read(), m.ID)
		if err != nil {
			t.Fatal(err)
		}
		for n, e := range events {
			if n == 0 || e.Kind != store.KindDeferred || events[n-1].Kind != e.Kind {
				told[m.Subject+", "+m.Status] += e.Kind + " "
			}
		}
		if by := map[string]string{store.Rejected: "rosa@one.example", store.Sent: "demo@example.com"}[m.Status]; by != m.DecidedBy && m.DecidedBy != "" && by != "" {
			t.Errorf("%s was decided by %s", m.Subject, m.DecidedBy)
		}
		if m.Subject == "Hello" && (now.Sub(m.CreatedAt).Round(time.Hour) != 48*time.Hour || m.DecidedAt.Sub(m.CreatedAt) != time.Hour || m.HeldReason == "") {
			t.Errorf("the released message came at %s, was released at %s and was held for %q", m.CreatedAt, m.DecidedAt, m.HeldReason)
		}
		if i > 0 && m.CreatedAt.After(list[i-1].CreatedAt) {
			t.Errorf("%s is newer than %s, which is above it", m.Subject, list[i-1].Subject)
		}
	}
	want := map[string]string{
		"Question": "received ", "Not me": "held ", "Hello": "received ", "Re: Question": "rejected sent ", "Waits": "waiting_approval ", "Refused": "failed ",
		"Listed": "received ", "Infected": "held ", "Screened": "held ",
		"Later": "queued ", "Returned": "bounced ", "Undelivered mail returned to sender": "received ",
	}
	for subject, status := range want {
		if got[subject] != status {
			t.Errorf("%s is %q, not %q", subject, got[subject], status)
		}
	}
	if len(got) != len(want) {
		t.Errorf("there are %v", got)
	}
	for message, history := range map[string]string{
		"Question, received": "received ", "Not me, held": "received held ", "Hello, received": "received held released ",
		"Re: Question, sent": "written waiting_approval approved handed complained ", "Re: Question, rejected": "written waiting_approval rejected ",
		"Waits, waiting_approval": "written waiting_approval ", "Refused, failed": "written failed ", "Later, queued": "written deferred ",
		"Returned, bounced": "written handed bounced ", "Undelivered mail returned to sender, received": "received ",
	} {
		if told[message] != history {
			t.Errorf("the history of %s is %q, not %q", message, told[message], history)
		}
	}
	if oldest := list[len(list)-1].CreatedAt; now.Sub(oldest).Round(time.Hour) != 72*time.Hour {
		t.Errorf("the first message is from %s", oldest)
	}
}

func TestWrong(t *testing.T) {
	for name, c := range map[string]struct{ from, to, says string }{
		"a real domain":         {"ana@one.example", "ana@gmail.com", "needs an address under"},
		"an unknown key":        {"id = \"question\"", "id = \"question\"\nsubjekt = \"x\"", "unknown key"},
		"no such file":          {"note.txt", "other.txt", "no file other.txt"},
		"an answer to nothing":  {"answers = \"question\"\ndecided = \"5m\"", "answers = \"later\"\ndecided = \"5m\"", "not an earlier mail"},
		"no note":               {"note = \"Wrong price\"\n", "", "has a note"},
		"another code":          {"550 5.1.1 No such user", "451 4.1.1 No such user", "answer of the other server"},
		"no such inbox":         {"to = \"a+tag\"", "to = \"c\"", "no inbox c"},
		"no such writer":        {"by = \"Agent\"\nanswers", "by = \"Robot\"\nanswers", "no agent, key or person"},
		"one approval too many": {"decided = \"5m\"", "approved = \"2m\"\ndecided = \"5m\"", "approved is the first of two"},
		"nobody":                {"decided_by = \"rosa@", "decided_by = \"ivo@", "nobody here is"},
		"no such role":          {"role = \"reader\"", "role = \"owner\"", "is not one of"},
		"nobody screens":        {"inboxes = [\"a\"]\n\n[[mail]]", "inboxes = [\"b@agents.example.org\"]\n\n[[mail]]", "no screening program is asked"},
		"nobody reports":        {"access = \"returns\"", "access = \"ingest\"", "needs a key with access returns"},
		"a time":                {"ago = \"3d\"", "ago = \"soon\"", "is not a time"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := sample.Load(files(strings.Replace(inboxes+events, c.from, c.to, 1)))
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("it says %v", err)
			}
		})
	}
	if _, err := sample.Load(files(inboxes+events), "other"); err == nil || !strings.Contains(err.Error(), "there are states") {
		t.Errorf("an unknown use case says %v", err)
	}
}
