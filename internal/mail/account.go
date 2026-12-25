package mail

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/afluem/inbox/internal/store"
)

// What a message lets who opens it do with an account.
const (
	AccountPassword = "password"
	AccountAddress  = "address"
	AccountFactor   = "second_factor"
	AccountRecovery = "recovery"
	AccountDevice   = "device"
	AccountOwner    = "ownership"
	AccountPayout   = "payout"
)

const minToken = 16

var (
	accountWords = []struct {
		what string
		says *regexp.Regexp
	}{
		{AccountRecovery, regexp.MustCompile(`(?i)\b(?:recovery|backup|rescue) codes?\b|\baccount recovery\b|\brecover (?:access to )?your account\b|\bc[oó]digos? de (?:recupera|respaldo|backup)|recuperar (?:a |o acesso [aà] )?(?:sua|tu|su) (?:conta|cuenta)|recupera[cç](?:[aã]o|i[oó]n) de (?:conta|(?:la )?cuenta)|\bcodes? de (?:secours|r[eé]cup[eé]ration)|wiederherstellungscode|codici? di (?:recupero|backup)`)},
		{AccountPassword, regexp.MustCompile(`(?i)\b(?:reset|resetting|change|recover|forgot|forgotten|restore)\b.{0,30}\bpass(?:word|code|phrase)\b|\bpassword\b.{0,20}\b(?:reset|recovery|change|assistance|help)\b|(?:redefin|recuper|alter|trocar|esquec).{0,30}\b(?:senha|palavra-passe)|\bsenha.{0,20}(?:redefini|recupera|altera)|(?:restablec|recuper|cambi|olvid).{0,30}\bcontrase[nñ]a|(?:r[eé]initialis|modifi|chang|oubli|r[eé]cup[eé]r).{0,30}\bmot de passe|\bmot de passe.{0,20}(?:oubli|r[eé]initialis)|(?:passwort|kennwort).{0,30}(?:zur[uü]ck|[aä]nder|vergessen|wiederherstell)|r[uü]cksetz.{0,20}(?:passwort|kennwort)|(?:reimpost|recuper|cambi|dimentica).{0,30}\bpassword|パスワード.{0,10}(?:リセット|再設定|変更)|重置.{0,6}密码|密码.{0,6}重置`)},
		{AccountAddress, regexp.MustCompile(`(?i)\b(?:confirm|verify|approve)\b.{0,20}\b(?:new|change of|changed?)\b.{0,20}\b(?:e-?mail|phone|number)\b|\b(?:e-?mail(?: address)?|phone number)\b.{0,15}\bchanged?\b|\bchanged?\b.{0,15}\be-?mail address\b|(?:confirm|verifi|valid|alter|troc).{0,20}\b(?:novo|nuevo|nouvelle|nouveau|neue|nuovo)\b.{0,20}(?:e-?mail|correo|adresse|telefone|tel[eé]fono|indirizzo)|(?:altera[cç][aã]o|cambio|changement|[aä]nderung|modifica) .{0,15}(?:e-?mail|correo)`)},
		{AccountFactor, regexp.MustCompile(`(?i)\b(?:turn(?:ed|ing)? off|disabl\w+|remov\w+|reset\w*|deactivat\w+)\b.{0,30}\b(?:two[- ]factor|2[- ]?step|two[- ]step|2fa|mfa|multi[- ]factor|authenticator|passkey|security key)|(?:desativ|desactiv|d[eé]sactiv|deaktivier|disattiv).{0,40}(?:dois fatores|duas etapas|dos (?:factor[e]s|pasos)|deux (?:facteurs|[eé]tapes)|zwei-?faktor|due fattori|2fa)`)},
		{AccountDevice, regexp.MustCompile(`(?i)\b(?:approve|authori[sz]e|allow)\b.{0,25}\b(?:sign[- ]?in|log[- ]?in|(?:new |this )?device)\b|(?:autoriz|aprov|aprueb).{0,25}(?:novo |nuevo |este )?dispositivo|autoriser.{0,20}(?:apparei[l]|connexion)|(?:neues )?ger[aä]t (?:best[aä]tigen|autorisieren)`)},
		{AccountOwner, regexp.MustCompile(`(?i)\b(?:transfer|change)\b.{0,30}\b(?:owner|ownership)\b|\b(?:transfer|release)\b.{0,20}\bdomain\b|\bdomain\b.{0,20}\btransfer\b|\b(?:delete|deletion|close|closure|deactivat\w+)\b.{0,15}\baccount\b|\baccount\b.{0,10}\b(?:deletion|closure)\b|(?:exclu|elimin|encerr|supprim|l[oö]sch|chiu).{0,25}\b(?:conta|cuenta|compte|konto|account)\b`)},
		{AccountPayout, regexp.MustCompile(`(?i)\b(?:approve|authori[sz]e|confirm)\b.{0,25}\b(?:withdrawal|payout|spending limit|new (?:payee|beneficiary|bank account))\b|(?:confirm|autoriz|aprov).{0,25}\b(?:saque|retiro|retirada|novo favorecido|nuevo beneficiario)\b`)},
	}

	accountPath = regexp.MustCompile(`(?i)(?:reset|recover|forgot|change)[-_/]?(?:your[-_]?)?pass(?:word|wd)?|pass(?:word|wd)[-_/]?(?:reset|recovery|change)|account[-_/]?recovery|recover[-_/]?account`)
	addressPath = regexp.MustCompile(`(?i)(?:change|update)[-_/]?(?:your[-_]?|new[-_]?)?e-?mail|e-?mail[-_/]?change|confirm[-_/]?new[-_/]?e-?mail`)
	secretPart  = regexp.MustCompile(`[A-Za-z0-9_.~%=-]{16,}`)
)

// account answers what a message lets who opens it do with an account, or
// "". Words are not enough, since a customer writes them too: the message
// has a link with a secret in it that says so, or a code.
func account(m Message) string {
	var secret []store.Link
	for _, l := range m.Links {
		if !carries(l.URL) {
			continue
		}
		switch {
		case accountPath.MatchString(l.URL):
			return AccountPassword
		case addressPath.MatchString(l.URL):
			return AccountAddress
		}
		secret = append(secret, l)
	}
	if len(secret) == 0 && len(m.Codes) == 0 {
		return ""
	}
	if what := saysAccount(m.Subject); what != "" {
		return what
	}
	if len(m.Codes) == 0 {
		for _, l := range secret {
			if what := saysAccount(l.Text); what != "" {
				return what
			}
		}
		return ""
	}
	for line := range strings.SplitSeq(m.Text, "\n") {
		for _, c := range m.Codes {
			if strings.Contains(line, c) {
				if what := saysAccount(cutLine(line)); what != "" {
					return what
				}
			}
		}
	}
	return ""
}

func cutLine(s string) string {
	if len(s) > 400 {
		return s[:400]
	}
	return s
}

func saysAccount(s string) string {
	for _, w := range accountWords {
		if w.says.MatchString(s) {
			return w.what
		}
	}
	return ""
}

// carries reports whether an address has a part that nobody could guess.
func carries(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	for _, t := range secretPart.FindAllString(strings.ReplaceAll(u.EscapedPath(), "/", " ")+" "+strings.NewReplacer("&", " ", "=", " ").Replace(u.RawQuery)+" "+u.Fragment, -1) {
		if len(t) >= minToken && strings.ContainsAny(t, "0123456789") && strings.ContainsFunc(t, func(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }) {
			return true
		}
	}
	return false
}
