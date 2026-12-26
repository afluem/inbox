package mail

import (
	"fmt"
	"strings"
	"testing"
)

func TestAccount(t *testing.T) {
	const secret = "https://hub.example/x?token=9f8a7b6c5d4e3f2a1b0c"
	for _, tc := range []struct{ name, subject, body, want string }{
		{"a reset by its address", "Hello", "Open https://hub.example/password_reset/9f8a7b6c5d4e3f2a1b0c", AccountPassword},
		{"a reset by its subject", "Reset your password", "Open " + secret, AccountPassword},
		{"a reset with a code", "Your code", "Your password reset code is 482913.", AccountPassword},
		{"Portuguese", "Redefinição de senha", "Abra " + secret, AccountPassword},
		{"Spanish", "Restablece tu contraseña", "Abre " + secret, AccountPassword},
		{"French", "Réinitialisez votre mot de passe", secret, AccountPassword},
		{"German", "Passwort zurücksetzen", secret, AccountPassword},
		{"Italian", "Reimposta la password", secret, AccountPassword},
		{"a short link that says what the subject does", "Reset your password", `<a href="https://hub.example/r/6f1d0c">Choose a new password</a>`, AccountPassword},
		{"a new address", "Confirm your new email address", secret, AccountAddress},
		{"an address by its link", "Hello", "https://hub.example/confirm_new_email/9f8a7b6c5d4e3f2a1b0c", AccountAddress},
		{"a second factor", "Two-factor authentication: turn off two-factor", secret, AccountFactor},
		{"recovery", "Your recovery codes", "Code: 4821-9931 is your code 482913", AccountRecovery},
		{"a device", "Approve this device", secret, AccountDevice},
		{"ownership", "Confirm account deletion", secret, AccountOwner},
		{"a domain", "Domain transfer of acme.example", secret, AccountOwner},
		{"a payout", "Confirm your withdrawal", secret, AccountPayout},

		{"a code to sign in", "Your sign-in code", "Your code is 482913.\nIf this was not you, change your password at https://hub.example/settings", ""},
		{"a new account", "Confirm your email address", "Welcome! " + secret, ""},
		{"a customer who asks", "I cannot reset my password", "Hi, the page says that the link is old. Can you help?", ""},
		{"a customer with an order", "Password reset does not work", "My order is 4866 and the page https://hub.example/reset-password is empty", ""},
		{"a first password", "Welcome to Hub", `<a href="https://hub.example/login">Log in</a>. <a href="https://hub.example/forgot">Reset your password</a> when you forget it.`, ""},
		{"a password that was changed", "Your password was changed", `Was it not you? <a href="https://hub.example/forgot">Reset your password</a>`, ""},
		{"an invoice", "Please confirm payment of invoice 4866", "See https://hub.example/invoices/4866", ""},
		{"a newsletter", "Five ways to choose a password", "Read https://hub.example/blog/five-ways-to-choose-a-good-password", ""},
		{"a delivery", "Your parcel changed address", "Track https://hub.example/track?id=482913", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := "plain"
			if strings.Contains(tc.body, "<a ") {
				kind = "html"
			}
			m, err := Parse(strings.NewReader("From: Hub <no-reply@hub.example>\r\nContent-Type: text/" + kind + "; charset=utf-8\r\nSubject: " + tc.subject + "\r\n\r\n" + tc.body + "\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			if m.Account != tc.want {
				t.Errorf("got %q, want %q (codes %v)", m.Account, tc.want, m.Codes)
			}
		})
	}
}

func TestNotice(t *testing.T) {
	for _, tc := range []struct {
		name, from, subject, body string
		want                      bool
	}{
		{"by its address", "MAILER-DAEMON@mx.example", "Hi", "Hi", true},
		{"by its name", "\"Mail Delivery System\" <x@mx.example>", "Hi", "Hi", true},
		{"by its subject", "x@mx.example", "Undelivered Mail Returned to Sender", "Hi", true},
		{"by a reply in its text", "x@mx.example", "Hi", "Your message could not be delivered:\n550 5.1.1 unknown user", true},
		{"by a state of the mailbox", "x@mx.example", "Hi", "IMAP sync error 451 4.7.0: forward the last messages to go on", true},
		{"ordinary", "ana@mx.example", "The order", "It was not delivered yet. Can you look at 4866?", false},
		{"about mail", "ana@mx.example", "Our SMTP server", "Which port does your SMTP server listen on?", false},
		{"in a quote", "ana@mx.example", "Re: Hi", "What does this mean?\n\nOn Mon, 1 Jun 2026 Bo <bo@x.example> wrote:\n> 550 5.1.1 could not be delivered", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := Parse(strings.NewReader("From: " + tc.from + "\r\nSubject: " + tc.subject + "\r\n\r\n" + tc.body + "\r\n"))
			if err != nil || m.Notice != tc.want {
				t.Errorf("got %v, %v", m.Notice, err)
			}
		})
	}
}

func TestSplit(t *testing.T) {
	const quote = "On Mon, 1 Jun 2026 Ana <ana@x.example> wrote:\n> Hi\n> there"
	for _, tc := range []struct{ text, own, quoted string }{
		{"Thanks", "Thanks", ""},
		{"Thanks\n\n" + quote, "Thanks", quote},
		{quote, quote, ""},
		{"Thanks\n> Hi", "Thanks", "> Hi"},
		{"", "", ""},
	} {
		if own, quoted := Split(tc.text); own != tc.own || quoted != tc.quoted {
			t.Errorf("%q: got %q and %q", tc.text, own, quoted)
		}
	}
	if !Quotes("Thanks\n\n"+quote, "ANA@x.example") || Quotes("Thanks\n\n"+quote, "bo@x.example") || Quotes("ana@x.example wrote to me", "ana@x.example") {
		t.Error("who a quote is by")
	}
	in := func(name string) string { found, spaced := AddressIn(name); return fmt.Sprint(found, " ", spaced) }
	if in("Ana (ANA@x.example)") != "ana@x.example false" || in("Ana Souza") != " false" || in("a@b") != " false" || in("ana＠x.example") != "ana@x.example false" || in("ana @ x.example") != "ana@x.example true" {
		t.Error("an address in a name")
	}
}
