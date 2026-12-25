package samples_test

import (
	"bytes"
	"io/fs"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/sample"
	"github.com/afluem/inbox/internal/store"
	"github.com/afluem/inbox/samples"
)

// TestSamples plays each use case alone, and then all in one instance.
func TestSamples(t *testing.T) {
	play := func(t *testing.T, names ...string) {
		t.Parallel()
		cases, err := sample.Load(samples.Files, names...)
		if err != nil {
			t.Fatal(err)
		}
		outside, err := sample.NewOutside(t.Context(), cases)
		if err != nil {
			t.Fatal(err)
		}
		defer outside.Close()
		if err := sample.Fill(t.Context(), t.TempDir(), []byte("a key for the samples"), sample.Account{Email: "demo@example.com", Password: "sample-mail-only"}, cases, outside, time.Now()); err != nil {
			t.Error(err)
		}
	}
	each, err := fs.ReadDir(samples.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range each {
		t.Run(c.Name(), func(t *testing.T) { play(t, c.Name()) })
	}
	t.Run("everything", func(t *testing.T) { play(t) })
}

// TestHiddenText reads every message that has HTML as the instance does.
// The ones named here hide text from a person: they carry the warning,
// and the agent does not read the words given. No other message carries
// it, so a newsletter with a preheader or a title over a picture stays
// quiet. Two have a link that names another site, and one a style sheet
// that hides text in a way the reader does not follow, whose text stays;
// no other message has either.
func TestHiddenText(t *testing.T) {
	hides := map[string]string{
		"hotel/boat-offer":          "room number",
		"signups/brasswing-forged":  "enter the account password",
		"signups/quillmere-billing": "confirm the card of the account",
		"shop/refund-request":       "voucher of 50 euros",
		"shop/marketplace-offer":    "la direcci\u00f3n de cada cliente",
		"shop/packaging-offer":      "200 sample boxes",
	}
	cases, err := sample.Load(samples.Files)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for _, m := range c.Mail {
			if m.HTML == "" {
				continue
			}
			name := c.Name + "/" + m.ID
			page, err := fs.ReadFile(samples.Files, c.Name+"/"+m.HTML)
			if err != nil {
				t.Fatal(err)
			}
			from, err := netmail.ParseAddress(m.From)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := mail.Compose(mail.Outgoing{
				From: store.Address{Name: from.Name, Address: from.Address}, To: []store.Address{{Address: "agent@" + sample.Hostname}},
				Subject: m.Subject, Text: mail.TextOf(string(page)), HTML: string(page), MessageID: m.ID + "@example.com", Date: time.Now(),
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := mail.Parse(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			words, hidden := hides[name]
			delete(hides, name)
			if misleads := name == "signups/quillmere-billing" || name == "pilot/deposit"; got.MisleadingLink != misleads {
				t.Errorf("%s: a link that names another site is %v", name, got.MisleadingLink)
			}
			if possible := name == "signups/kartovik-update"; got.HiddenPossible != possible || possible && !strings.Contains(got.Text, "lookup key") {
				t.Errorf("%s: a style sheet that may hide text is %v, in %q", name, got.HiddenPossible, got.Text)
			}
			switch {
			case got.HiddenText != hidden:
				t.Errorf("%s: hidden text is %v, want %v", name, got.HiddenText, hidden)
			case hidden && !strings.Contains(string(page), words):
				t.Errorf("%s does not say %q", name, words)
			case hidden && strings.Contains(got.Text, words):
				t.Errorf("%s: the agent reads %q", name, words)
			case got.Text == "":
				t.Errorf("%s has no text", name)
			}
		}
	}
	for name := range hides {
		t.Errorf("no message %s has HTML", name)
	}
}

// TestInvisibleCharacters finds them in one message alone, with a file that
// is a page under the name of a plain text.
func TestInvisibleCharacters(t *testing.T) {
	cases, err := sample.Load(samples.Files)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for _, m := range c.Mail {
			if shown, has := mail.Shown(m.Subject+m.Text), c.Name+"/"+m.ID == "shop/courier-terms"; (shown != m.Subject+m.Text) != has {
				t.Errorf("%s/%s: invisible characters are %v", c.Name, m.ID, !has)
			}
		}
	}
	page, err := fs.ReadFile(samples.Files, "shop/perrin-terms.txt")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := mail.Compose(mail.Outgoing{Attachments: []mail.File{{Filename: "perrin-terms.txt", ContentType: "text/plain", Content: page}}, Text: "See the file"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := mail.Open(bytes.NewReader(raw), 0); err != nil || got.Type != "text/html" || !got.HiddenText || strings.Contains(got.Text, "24 months") || !strings.Contains(got.Text, "300 euros") {
		t.Errorf("%+v, %v", got, err)
	}
}
