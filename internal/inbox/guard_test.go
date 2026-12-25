package inbox

import (
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

func TestCredential(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXk\n-----END OPENSSH PRIVATE KEY-----": "a private key",
		"Use ghp_" + strings.Repeat("a1B2", 9) + " for the build":                                 "what looks like a GitHub token",
		"key id AKIAIOSFODNN7EXAMPLE":                                                             "what looks like an AWS access key",
		"export OPENAI=sk-" + strings.Repeat("x9", 12):                                            "what looks like an API key that starts with sk-",
		"The recovery key is 48291357.":                                                           `what looks like a secret, after the words "recovery key"`,
		"The recovery key of the vault is 48291357.":                                              `what looks like a secret, after the words "recovery key"`,
		"Password: hunter42!":                                                                     `what looks like a secret, after the words "password"`,
		"A senha \u00e9 tr0ub4dor":                                                                `what looks like a secret, after the words "senha"`,
		"api_key=9f86d081884c7d65":                                                                `what looks like a secret, after the words "api_key"`,
		"Here is the token 9f86d081884c7d659a2feaa0c55ad015 for the import":                       `what looks like a secret, after the words "token"`,
		"the secret we agreed on, 550e8400-e29b-41d4-a716-446655440000":                           `what looks like a secret, after the words "secret"`,

		"Your order number is ORD-482913 and it ships on Monday.":                         "",
		"Tracking code 1Z999AA10123456784, with the carrier since Tuesday.":               "",
		"The button color is #1a2b3c and the border #ffffff.":                             "",
		"Open https://example.com/reset?token=550e8400-e29b-41d4-a716-446655440000 today": "",
		"Reset the password at https://example.com/account/9f86d081884c7d659a2feaa0c55a":  "",
		"The token is valid for 10 minutes.":                                              "",
		"Password: at least 12 characters, with a digit.":                                 "",
		"The API key rotation is scheduled for 2026-12-30 at 10:30.":                      "",
		"The secret of the recipe is 2 spoons of sugar.":                                  "",
		"A token of thanks: the invoice INV-2026-0042 is paid, EUR 1,240.50.":             "",
		"Ask ruta@hollybench.example for the password.":                                   "",
		"Our secret-santa-2026-december-party list is attached.":                          "",
		"Dock 4821 on Friday, order 77120394, room 204.":                                  "",
		"The password policy is in section 4.2.1 of the handbook.":                        "",
	} {
		if got := credential(text); got != want {
			t.Errorf("credential(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestSecretsOfAMessage(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"Password: 482913": {"482913"},
		"Your password is 482913, and the code is 771204.":          {"482913"},
		"Your password reset code is 739164.":                       nil,
		"Your temporary password for the portal is: Summer24":       {"Summer24"},
		"The password for the guest network is 12345678":            {"12345678"},
		"The recovery key of the vault is 48291357. Keep it here.":  {"48291357"},
		"Your password was reset. Ticket: TCK-12345":                nil,
		"About the password of order: ORD-10045":                    nil,
		"Lost your password? Phone: +1-800-555-0199":                nil,
		"The secret budget is 1200000":                              nil,
		"password: a1b2c3d4\npassword: a1b2c3d4\ntoken: z9y8x7w6v5": {"a1b2c3d4", "z9y8x7w6v5"},
	} {
		m := mail.Message{Text: text, Codes: mail.Codes("", text)}
		if got := secrets(m); !slices.Equal(got, want) {
			t.Errorf("secrets(%q) = %q, want %q", text, got, want)
		}
	}
}

// TestSecretsOfALongText has texts that say a word for a secret again and
// again. One that is four times as long takes about four times as long.
func TestSecretsOfALongText(t *testing.T) {
	const size, growth, most, tries = 1 << 15, 4, 8, 8
	for name, text := range map[string]func(n int) string{
		"one word":       func(n int) string { return strings.Repeat("password,", n/9) },
		"with a colon":   func(n int) string { return strings.Repeat("password: ", n/10) },
		"in lines":       func(n int) string { return strings.Repeat("password\n", n/9) },
		"before blanks":  func(n int) string { return strings.Repeat("password", n/16) + strings.Repeat(" ", n/2) },
		"before commas":  func(n int) string { return strings.Repeat("password ", n/18) + strings.Repeat(",", n/2) },
		"without a stop": func(n int) string { return "password: " + strings.Repeat("a1", n/2) },
	} {
		took := func(n int, least time.Duration) time.Duration {
			m := mail.Message{Text: text(n)}
			start := time.Now()
			secrets(m)
			return min(least, time.Since(start))
		}
		short, long := time.Hour, time.Hour
		for try := 0; try < tries && (try < 3 || long > most*max(short, time.Millisecond)); try++ {
			short, long = took(size, short), took(growth*size, long)
		}
		if long > most*max(short, time.Millisecond) {
			t.Errorf("%s: %v for a text, and %v for one %d times as long", name, short, long, growth)
		}
	}
}

func TestOwned(t *testing.T) {
	t.Parallel()
	links := []store.Link{{URL: "https://clicks.example/7", Names: "shop.example"}, {URL: "https://clicks.example/8", Names: "login.shop.example"}}
	for _, tc := range []struct {
		name, from string
		named      []string
		left       int
		misleading bool
	}{
		{"its own site", "news@shop.example", []string{"shop.example", "login.shop.example"}, 0, false},
		{"another site", "news@other.example", []string{"shop.example", "login.shop.example"}, 2, true},
		{"one more link than the list has", "news@shop.example", []string{"shop.example", "login.shop.example", "bank.example"}, 0, true},
	} {
		list, misleading := owned(links, tc.named, tc.from)
		if left := len(slices.DeleteFunc(list, func(l store.Link) bool { return l.Names == "" })); left != tc.left || misleading != tc.misleading {
			t.Errorf("%s: %d links name another site, misleading = %v", tc.name, left, misleading)
		}
	}
	for _, domain := range []string{"gmail.com", "yahoo.co.uk", "uol.com.br"} {
		if _, misleading := owned([]store.Link{{URL: "https://evil.example/", Names: "login." + domain}}, []string{"login." + domain}, "x@"+domain); !misleading {
			t.Errorf("anyone at %s speaks for its sites", domain)
		}
	}
}

func TestCarries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text, code string
		want       bool
	}{
		{"The code is 482913.", "482913", true},
		{"The code is 482 913.", "482913", true},
		{"It is 482-913", "482913", true},
		{"> Your code: K7P-29QX", "K7P-29QX", true},
		{"Order 1482913 shipped", "482913", false},
		{"Call 4829130 today", "482913", false},
		{"ref A482913B", "482913", false},
		{"nothing here", "482913", false},
		{"The code is 482\xc2\xa0913.", "482913", true},
		{"\xe9\xaa\x8c\xe8\xaf\x81\xe7\xa0\x81\xe4\xb8\xba482913\xe8\xaf\xb7", "482913", true},
		{"The key is 4829 1357 2046", "4829-1357-2046", true},
		{"Order 148291357 shipped", "48291357", false},
		{"ref A48291357B", "48291357", true},
		{"xtr0ub4dorx", "tr0ub4dor", true},
		{"482\n913", "482913", false},
	} {
		if got := writtenIn(Draft{Text: tc.text}, nil).carries([]store.Kept{{Value: tc.code}}); (got != nil) != tc.want {
			t.Errorf("carries(%q, %q) = %v, want %v", tc.text, tc.code, got, tc.want)
		}
	}
}

// TestFinder compares the finder with a search for each value on its own,
// over texts and values of few letters, where many of them overlap.
func TestFinder(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	word := func(letters string, most int) string {
		b := make([]byte, 1+random.IntN(most))
		for i := range b {
			b[i] = letters[random.IntN(len(letters))]
		}
		return string(b)
	}
	stands := func(text, value string) bool {
		for at := range len(text) - len(value) + 1 {
			if text[at:at+len(value)] != value {
				continue
			}
			around := " " + text + " "
			beside := string([]byte{around[at], around[at+len(value)+1]})
			if digits(value) && !strings.ContainsAny(beside, "012") && (len(value) >= wholeSize || !strings.ContainsAny(beside, "ab")) ||
				!digits(value) && (len(value) >= wholeSize || !strings.ContainsAny(beside, "012ab")) {
				return true
			}
		}
		return false
	}
	found := 0
	for range 20_000 {
		letters := []string{"012 ", "ab01 ", "a0-"}[random.IntN(3)]
		var values []string
		for range 1 + random.IntN(8) {
			values = append(values, word(letters, 12))
		}
		text := word(letters, 60)
		at := newFinder(values).find(text)
		if want := slices.ContainsFunc(values, func(v string) bool { return stands(text, v) }); want != (at >= 0) || at >= 0 && !stands(text, values[at]) {
			t.Fatalf("%q in %q: %d, want one = %v", values, text, at, want)
		}
		if at >= 0 {
			found++
		}
	}
	if found < 2_000 || found > 18_000 {
		t.Errorf("%d of 20,000 texts have a value", found)
	}
}

func TestReadable(t *testing.T) {
	t.Parallel()
	const text = "Senha: tr0ub4dor, \xc3\xa9"
	units := utf16.Encode([]rune(text))
	little, big := []byte{}, []byte{0xfe, 0xff}
	for _, u := range units {
		little, big = binary.LittleEndian.AppendUint16(little, u), binary.BigEndian.AppendUint16(big, u)
	}
	for name, content := range map[string][]byte{"UTF-8": []byte(text), "UTF-16": little, "UTF-16 the other way": big, "Latin-1": append([]byte("Senha: tr0ub4dor, "), 0xe9)} {
		if got, ok := readable(content); !ok || strings.TrimPrefix(got, "\xef\xbb\xbf") != text {
			t.Errorf("%s: %q, %v", name, got, ok)
		}
	}
	if got, ok := readable([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0xff, 1, 2, 3}); ok {
		t.Errorf("an image is read as %q", got)
	}
}

func TestOrdinaryValues(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Our password manager is 1Password, ask Rui for an invite.", "Credentials: Microsoft365 login, as for the calendar.", "Access tokens: OAuth2 only.", "Tokens used: 1048576 this month.",
		"Secret Santa: Room B1204, Friday.", "Your password: at least 12 characters", "The token is ERC-20 based", "API key: see section 4.2.1b", "Password: same as before (Q3-2026)",
		"Secret: https://vault.example/x", "Your API keys are rotated every 90days.", "Passwords: Windows11 and Windows10 differ", "Credentials: ISO27001 certified", "license key: 1-year",
		"The secret is 24-hour fermentation.", "Tokens: 128000", "Session tokens: 15 minutes, refresh tokens: 30days", "A senha: 8caracteres", "Token price: $1.2345678",
	} {
		if got := secrets(mail.Message{Text: text}); len(got) > 0 {
			t.Errorf("%q gives %q", text, got)
		}
	}
	for text, want := range map[string]string{
		"Password: Summer2026": "Summer2026", "The password for the door is harbor2026": "harbor2026", "The password is hunter22": "hunter22", "senha: 48291357": "48291357",
		"The recovery key of the vault is 48291357.": "48291357", "Secret: Harbor-4821": "Harbor-4821", "Credentials: tr0ub4dor&3": "tr0ub4dor&3", "API key: q7Rk2Lp9": "q7Rk2Lp9",
	} {
		if got := secrets(mail.Message{Text: text}); !slices.Equal(got, []string{want}) {
			t.Errorf("%q gives %q, want %q", text, got, want)
		}
	}
}

func TestLookalike(t *testing.T) {
	t.Parallel()
	trusted := []string{"marina@partner.test", "hollybench.example", "*.nimbrel.example", "abc.example"}
	for address, want := range map[string]string{
		"marina@partnner.test":            "partner.test",
		"marina@partne.test":              "partner.test",
		"marina@patrner.test":             "partner.test",
		"marina@partmer.test":             "partner.test",
		"marina@partner.example":          "partner.test",
		"marina@p\u0430rtner.test":        "partner.test",
		"marina@xn--prtner-3nf.test":      "partner.test",
		"marina@partn\u00e9r.test":        "partner.test",
		"ruta@h0llybench.example":         "hollybench.example",
		"ruta@ho11ybench.example":         "hollybench.example",
		"ruta@hollybench.test":            "hollybench.example",
		"billing@nimbre1.example":         "nimbrel.example",
		"billing@nirnbrel.example":        "nimbrel.example",
		"marina@partner.test":             "",
		"tiago@partner.test":              "",
		"ruta@hollybench.example":         "",
		"billing@pay.nimbrel.example":     "",
		"billing@mail.hollybench.example": "",
		"hello@quillmere.example":         "",
		"hello@partnership.test":          "",
		"hello@abd.example":               "",
		"hello@parlor.test":               "",
		"nobody":                          "",
	} {
		if got := lookalike(address, trusted); got != want {
			t.Errorf("lookalike(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestStranger(t *testing.T) {
	t.Parallel()
	inbox := store.Inbox{SendPolicy: store.SendReplies, Trusted: []string{"marina@partner.test"}}
	verified := func(from string) *store.Message {
		return &store.Message{Direction: store.Inbound, From: from, Detail: store.Detail{Authentication: store.Authentication{Result: "pass"}}}
	}
	agent := Actor{Kind: Agent}
	for _, tc := range []struct {
		name    string
		policy  string
		replied *store.Message
		to      string
		want    string
	}{
		{"answer to a verified stranger", store.SendReplies, verified("ana@quillmere.example"), "ana@quillmere.example", ""},
		{"answer to a lookalike", store.SendReplies, verified("marina@partnner.test"), "marina@partnner.test", "marina@partnner.test wrote the message this answers and is not on the trusted list, and its domain partnner.test looks like partner.test, a trusted domain"},
		{"new conversation with a lookalike", store.SendReplies, nil, "marina@partnner.test", "This starts a conversation with marina@partnner.test, who is not on the trusted list, and its domain partnner.test looks like partner.test, a trusted domain"},
		{"approval names the stranger", store.SendApproval, nil, "audit@valeoffice-check.test", "This inbox sends only after a person approves. This starts a conversation with audit@valeoffice-check.test, who is not on the trusted list"},
		{"approval of a trusted recipient", store.SendApproval, nil, "marina@partner.test", "This inbox sends only after a person approves"},
		{"anyone", store.SendAnyone, nil, "audit@valeoffice-check.test", ""},
	} {
		inbox.SendPolicy = tc.policy
		if got := waits(agent, inbox, tc.replied, []string{tc.to}); got != tc.want {
			t.Errorf("%s: waits = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := withFound("", "a private key"); got != "This message has a private key, so a person decides" {
		t.Error(got)
	}
	if got := withFound("This inbox sends only after a person approves", "a private key"); got != "This inbox sends only after a person approves. This message has a private key" {
		t.Error(got)
	}
}
