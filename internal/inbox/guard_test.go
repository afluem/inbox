package inbox

import (
	"strings"
	"testing"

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
	} {
		if got := carries(tc.text, tc.code); got != tc.want {
			t.Errorf("carries(%q, %q) = %v, want %v", tc.text, tc.code, got, tc.want)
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
