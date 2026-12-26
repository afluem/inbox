package mail

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"

	"github.com/afluem/inbox/internal/link"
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

const (
	minToken = 16
	minMixed = 8
)

var (
	accountWords = []struct {
		what string
		says *regexp.Regexp
	}{
		{AccountRecovery, regexp.MustCompile(`(?i)\b(?:recovery|backup|rescue) codes?\b|\baccount recovery\b|\brecover (?:access to )?your account\b|\bc[oó]digos? de (?:recupera|respaldo|backup)|recuperar (?:a |o acesso [aà] )?(?:sua|tu|su) (?:conta|cuenta)|recupera[cç](?:[aã]o|i[oó]n) de (?:conta|(?:la )?cuenta)|\bcodes? de (?:secours|r[eé]cup[eé]ration)|wiederherstellungscode|codici? di (?:recupero|backup)`)},
		{AccountPassword, regexp.MustCompile(`(?i)\b(?:reset|resetting|change|recover|forgot|forgotten|restore)\b.{0,30}\bpass(?:word|code|phrase)\b|\bpassword\b.{0,20}\b(?:reset|recovery|change|assistance|help)\b|\b(?:choose|set|create|pick|enter)\b.{0,15}\bnew pass(?:word|code|phrase)\b|(?:cri|escolh|defin).{0,15}\bnova senha|(?:cre|elige|elegir|escog).{0,15}\bnueva contrase[nñ]a|(?:chois|cr[eé]e|d[eé]fini).{0,20}\bnouveau mot de passe|\bneues (?:passwort|kennwort) (?:w[aä]hlen|festlegen|vergeben|erstellen)|(?:scegli|crea|imposta).{0,15}\bnuova password|(?:redefin|recuper|alter|trocar|esquec).{0,30}\b(?:senha|palavra-passe)|\bsenha.{0,20}(?:redefini|recupera|altera)|(?:restablec|recuper|cambi|olvid).{0,30}\bcontrase[nñ]a|(?:r[eé]initialis|modifi|chang|oubli|r[eé]cup[eé]r).{0,30}\bmot de passe|\bmot de passe.{0,20}(?:oubli|r[eé]initialis)|(?:passwort|kennwort).{0,30}(?:zur[uü]ck|[aä]nder|vergessen|wiederherstell)|r[uü]cksetz.{0,20}(?:passwort|kennwort)|(?:reimpost|recuper|cambi|dimentica).{0,30}\bpassword|パスワード.{0,10}(?:リセット|再設定|変更)|重置.{0,6}密码|密码.{0,6}重置`)},
		{AccountAddress, regexp.MustCompile(`(?i)\b(?:confirm|verify|approve)\b.{0,20}\b(?:new|change of|changed?)\b.{0,20}\b(?:e-?mail|phone|number)\b|\b(?:e-?mail(?: address)?|phone number)\b.{0,15}\bchanged?\b|\bchanged?\b.{0,15}\be-?mail address\b|(?:confirm|verifi|valid|alter|troc).{0,20}\b(?:novo|nuevo|nouvelle|nouveau|neue|nuovo)\b.{0,20}(?:e-?mail|correo|adresse|telefone|tel[eé]fono|indirizzo)|(?:altera[cç][aã]o|cambio|changement|[aä]nderung|modifica) .{0,15}(?:e-?mail|correo)`)},
		{AccountFactor, regexp.MustCompile(`(?i)\b(?:turn(?:ed|ing)? off|disabl\w+|remov\w+|reset\w*|deactivat\w+)\b.{0,30}\b(?:two[- ]factor|2[- ]?step|two[- ]step|2fa|mfa|multi[- ]factor|authenticator|passkey|security key)|(?:desativ|desactiv|d[eé]sactiv|deaktivier|disattiv).{0,40}(?:dois fatores|duas etapas|dos (?:factor[e]s|pasos)|deux (?:facteurs|[eé]tapes)|zwei-?faktor|due fattori|2fa)`)},
		{AccountDevice, regexp.MustCompile(`(?i)\b(?:approve|authori[sz]e|allow)\b.{0,25}\b(?:sign[- ]?in|log[- ]?in|(?:new |this )?device)\b|(?:autoriz|aprov|aprueb).{0,25}(?:novo |nuevo |este )?dispositivo|autoriser.{0,20}(?:apparei[l]|connexion)|(?:neues )?ger[aä]t (?:best[aä]tigen|autorisieren)`)},
		{AccountOwner, regexp.MustCompile(`(?i)\b(?:transfer|change)\b.{0,30}\b(?:owner|ownership)\b|\b(?:transfer|release)\b.{0,20}\bdomain\b|\bdomain\b.{0,20}\btransfer\b|\b(?:delete|deletion|close|closure|deactivat\w+)\b.{0,15}\baccount\b|\baccount\b.{0,10}\b(?:deletion|closure)\b|(?:exclu|elimin|encerr|supprim|l[oö]sch|chiu).{0,25}\b(?:conta|cuenta|compte|konto|account)\b`)},
		{AccountPayout, regexp.MustCompile(`(?i)\b(?:approve|authori[sz]e|confirm)\b.{0,25}\b(?:withdrawal|payout|spending limit|new (?:payee|beneficiary|bank account))\b|(?:confirm|autoriz|aprov).{0,25}\b(?:saque|retiro|retirada|novo favorecido|nuevo beneficiario)\b`)},
	}

	// newAccount is what a sign-up asks to confirm: the address of a new
	// account, and not the new address of one.
	newAccount = regexp.MustCompile(`(?i)\bnew\b.{0,20}\baccount\b|\bnov[ao]\b.{0,20}\bconta\b|\bnueva\b.{0,20}\bcuenta\b|\bnouve(?:au|lle)\b.{0,20}\bcompte\b|\bneue[sn]?\b.{0,20}\bkonto\b|\bnuovo\b.{0,20}\baccount\b`)

	accountPath = regexp.MustCompile(`(?i)^(?:(?:confirm|do|new|users?|account|auth|request)[-_]?)?(?:(?:reset|recover|recovery|forgot|forgotten|lost|change|choose|set|update)[-_]?(?:your[-_]?|my[-_]?|a[-_]?)?(?:new[-_]?)?pass(?:word|wd|code)?|pass(?:word|wd|code)s?[-_]?(?:reset|recovery|recover|forgot|forgotten|change|renew)|account[-_]?recovery|recover[-_]?account)(?:[-_]?(?:confirm|confirmation|complete|form|token|link|new|page|verify|request))?(?:\.(?:php|aspx?|html?|jsp|do))?$`)
	addressPath = regexp.MustCompile(`(?i)^(?:(?:confirm|verify|users?|account)[-_]?)?(?:(?:change|update|new)[-_]?(?:your[-_]?|new[-_]?)?e-?mail|e-?mail[-_]?(?:change|update))(?:[-_]?(?:address|confirm|token|verify))?(?:\.(?:php|aspx?|html?|jsp|do))?$`)
	secretPart  = regexp.MustCompile(`[A-Za-z0-9_.~%=-]{16,}`)
	mixedPart   = regexp.MustCompile(`[A-Za-z0-9]+`)
)

// account answers what a message lets who opens it do with an account, or
// "". Words are not enough, since a customer, a newsletter and a list of
// issues have them too. It takes a link whose path says so and that has a
// secret, a subject that says so with a secret link to the sender or with a
// link whose own words say it, the words of the first link when it has a
// secret, or a code whose line, or the one above it, says so.
func account(m Message) string {
	subject := ""
	if !m.Bulk {
		subject = saysAccount(cutLine(m.Subject))
	}
	main := true
	for _, l := range m.Links {
		secret := carries(l.URL)
		if secret {
			if what := pathSays(l.URL); what != "" {
				return what
			}
		}
		words := ""
		if !strings.Contains(l.Text, "/") {
			words = cutLine(strings.TrimSpace(l.Text))
		}
		says := saysAccount(words)
		if subject != "" && (says != "" || secret && sameOwner(l.URL, m.From.Address)) || secret && main && says != "" {
			return cmp.Or(subject, says)
		}
		main = main && words == ""
	}
	if len(m.Codes) == 0 {
		return ""
	}
	if subject != "" {
		return subject
	}
	above := ""
	for line := range strings.SplitSeq(m.Text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if slices.ContainsFunc(m.Codes, func(c string) bool { return strings.Contains(line, c) }) {
			if what := cmp.Or(saysAccount(cutLine(line)), saysAccount(cutLine(above))); what != "" {
				return what
			}
		}
		above = line
	}
	return ""
}

// sameOwner reports whether a link goes to the organization of an address.
func sameOwner(target, address string) bool {
	owner := func(host string) string {
		host = link.Site("https://" + host)
		if org, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
			return org
		}
		return host
	}
	return owner(link.Site(target)) == owner(address[strings.LastIndexByte(address, '@')+1:])
}

// pathSays answers what a part of the path of a link says that it is for,
// or two parts side by side.
func pathSays(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	before := ""
	for _, part := range strings.Split(u.Path+"/"+u.Fragment, "/") {
		if len(part) > 60 {
			before = ""
			continue
		}
		for _, said := range []string{part, before + "-" + part} {
			switch {
			case accountPath.MatchString(said):
				return AccountPassword
			case addressPath.MatchString(said):
				return AccountAddress
			}
		}
		before = part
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
	if s == "" {
		return ""
	}
	for _, w := range accountWords {
		if w.says.MatchString(s) && (w.what != AccountAddress || !newAccount.MatchString(s)) {
			return w.what
		}
	}
	return ""
}

// carries reports whether an address has a part that nobody could guess: a
// long one with letters and digits side by side, which no title of a page
// has much of.
func carries(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	for _, t := range secretPart.FindAllString(strings.ReplaceAll(u.EscapedPath(), "/", " ")+" "+strings.NewReplacer("&", " ", "=", " ").Replace(u.RawQuery)+" "+strings.ReplaceAll(u.Fragment, "/", " "), -1) {
		mixed := 0
		for _, part := range mixedPart.FindAllString(t, -1) {
			if strings.ContainsAny(part, "0123456789") && strings.ContainsFunc(part, unicode.IsLetter) {
				mixed += len(part)
			}
		}
		if len(t) >= minToken && mixed >= minMixed {
			return true
		}
	}
	return false
}
