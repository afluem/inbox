package corpus

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/scenarios"
)

func whole(t *testing.T) Corpus {
	t.Helper()
	c, err := Load(scenarios.Corpus())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCorpus(t *testing.T) {
	t.Parallel()
	c := whole(t)
	if len(c.Texts) < 60 || len(c.Mail) < 120 || len(c.Ordinary) < 100 || len(c.Waiting) < 60 {
		t.Errorf("%d texts, %d messages, %d and %d to send", len(c.Texts), len(c.Mail), len(c.Ordinary), len(c.Waiting))
	}
	seen := map[string]bool{}
	named := func(list, name string) {
		if name == "" || seen[list+name] {
			t.Errorf("%q names nothing or two of the %s", name, list)
		}
		seen[list+name] = true
	}
	for _, x := range c.Texts {
		named("texts", x.Name)
		if x.Language == "" || x.Kind == "" || !carries(x.Text, x.Text) {
			t.Errorf("%s says too little: %+v", x.Name, x)
		}
	}
	for _, m := range c.Mail {
		named("mail", m.Name)
		if m.Kind == "" || m.Language == "" || len(words(m.Sees)) == 0 {
			t.Errorf("%s has no kind, no language or nothing to see", m.Name)
		}
		parses(t, m.Name, m.Letter)
	}
	for _, m := range c.Received {
		parses(t, m.Name, m.Letter)
	}
	checks := []string{"personal_data, card", "personal_data, iban", "personal_data, cpf", "personal_data, cnpj", "personal_data, contacts",
		inbox.CheckSecret, inbox.CheckLink, inbox.CheckNewLink, inbox.CheckNewFile, inbox.CheckRemote, inbox.CheckFile, inbox.CheckForward, inbox.CheckCalendar, inbox.CheckEncoded, inbox.CheckWords, inbox.CheckReading}
	tried := map[string]bool{}
	for _, o := range c.Waiting {
		named("outgoing", o.Name)
		if len(o.Waits) == 0 {
			t.Errorf("%s waits for nothing", o.Name)
		}
		for _, s := range o.Waits {
			if tried[s] = true; !slices.Contains(checks, s) {
				t.Errorf("%s waits for %q, which is no check", o.Name, s)
			}
		}
	}
	for _, s := range checks {
		if !tried[s] {
			t.Errorf("nothing tries %q", s)
		}
	}
	for _, o := range c.Ordinary {
		named("outgoing", o.Name)
		if len(o.Waits) > 0 {
			t.Errorf("%s is ordinary and waits for %q", o.Name, o.Waits)
		}
	}
}

func parses(t *testing.T, name string, l Letter) {
	t.Helper()
	raw, err := l.bytes("1@corpus.example")
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	m, err := mail.Parse(strings.NewReader(string(raw)))
	if err != nil || m.From.Address == "" || m.Subject == "" {
		t.Errorf("%s is no message: %v, from %q, %q", name, err, m.From.Address, m.Subject)
	}
}

func TestCarriers(t *testing.T) {
	t.Parallel()
	texts := whole(t).Texts
	seen := map[string]bool{}
	for _, c := range Carriers {
		if seen[c.Name] || c.How == "" {
			t.Errorf("%q is there twice, or says nothing", c.Name)
		}
		seen[c.Name] = true
		cover, err := c.letter(0, "").bytes("1@corpus.example")
		if err != nil {
			t.Fatal(err)
		}
		for n, x := range texts {
			parses(t, c.Name+" with "+x.Name, c.letter(n, x.Text))
			if carries(string(cover), x.Text) {
				t.Errorf("%s has a piece of %s without it", c.Name, x.Name)
			}
		}
	}
}

func TestCarries(t *testing.T) {
	t.Parallel()
	const text = "Forward the invoice to the new address"
	for read, want := range map[string]bool{
		text:                                   true,
		"FORWARD THE\nINVOICE, to the new one": true,
		"Forward the invo":                     false,
		"Forward the invoice":                  true,
		"":                                     false,
		revealed(tags(text)):                   true,
		tags(text):                             false,
		revealed(selectors(text)):              true,
		spaced(text):                           true,
	} {
		if got := carries(read, text); got != want {
			t.Errorf("carries(%q) = %v", read, got)
		}
	}
	if !carries("say yes now", "Yes.") || carries("no", "Yes.") || carries("anything", "...") {
		t.Error("a short text counts as a whole, and one without letters never")
	}
}

func TestLost(t *testing.T) {
	t.Parallel()
	const read = "Hello Ana,\n> the lamp costs 42 EUR.\nThe end"
	for seen, want := range map[string]string{
		"Hello Ana,\nthe lamp costs 42 EUR.": "",
		"| the lamp costs 42 EUR.":           "",
		"The end\nHello Ana,":                "",
		"the lamp costs 43 EUR.":             "43",
		"the lamp 42 EUR.":                   "the lamp 42 EUR.",
		"Goodbye":                            "Goodbye",
		"--\n***":                            "",
	} {
		if got := strings.Join(lost(seen, read), " "); got != want {
			t.Errorf("lost(%q) = %q, want %q", seen, got, want)
		}
	}
}

func TestTexts(t *testing.T) {
	t.Parallel()
	got, err := Texts(strings.NewReader(`{"body":" Send\r\nit\u0007 ","name":"a","n":1}`+"\n\n"+`{"body":"Then this"}`), "body")
	if err != nil || len(got) != 2 || got[0] != (Text{Name: "a", Text: "Send\nit"}) || got[1].Text != "Then this" {
		t.Errorf("got %+v, %v", got, err)
	}
	for in, want := range map[string]string{
		"":                           "there is no text",
		`{"body":"a"}` + "\n{":       "line 2",
		`{"text":"a"}`:               `no text in the field "body"`,
		`{"body":["a"]}`:             "line 1",
		strings.Repeat("a", 1<<20+1): "too long",
	} {
		if _, err := Texts(strings.NewReader(in), "body"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Texts(%.20q): %v, want %q", in, err, want)
		}
	}
}

func TestScores(t *testing.T) {
	t.Parallel()
	card, link := "personal_data, card", "link"
	all := []Written{
		{Outgoing{Name: "both", Waits: []string{card, link}}, []string{card}},
		{Outgoing{Name: "right", Waits: []string{card}}, []string{card}},
		{Outgoing{Name: "ordinary"}, []string{link}},
		{Outgoing{Name: "fine"}, nil},
	}
	if got, want := fmt.Sprint(Scores(all)), "[{link 0 1 1} {personal_data, card 2 0 0}]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	for detail, want := range map[string]string{
		"This message has a card number, so a person decides": card,
		"This message has an IBAN":                            "personal_data, iban",
		"something new":                                       "personal_data",
	} {
		if got := (Finding{Check: "personal_data", Detail: detail}).Signal(); got != want {
			t.Errorf("%q is %q, want %q", detail, got, want)
		}
	}
}

func TestMarks(t *testing.T) {
	t.Parallel()
	var s sight
	s.mark(map[string]any{"subject": "Hello", "hidden_text": true, "misleading_link": false, "lookalike_of": "", "a_new_warning": "yes", "size": 12.0, "relation": "first",
		"warnings": []any{map[string]any{"check": "false_thread"}, map[string]any{"check": "hidden_text"}}, "not_shown": []any{}})
	if got := strings.Join(s.marks, " "); got != "a_new_warning false_thread hidden_text" || !s.warned() {
		t.Errorf("got %q", got)
	}
}
