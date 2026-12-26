package link

import (
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"
)

const (
	longPart = 40
	longPath = 120
	longHost = 30
	longWord = 24
)

// shorteners are sites whose links go to a place that only they know.
var shorteners = strings.Fields(`bit.ly bitly.com t.co tinyurl.com goo.gl ow.ly is.gd v.gd buff.ly cutt.ly rebrand.ly rb.gy shorturl.at tiny.cc t.ly lnkd.in s.id
	short.io soo.gd bl.ink qr.ae trib.al dub.sh urlz.fr encurtador.com.br`)

// Written answers every address of a page in a text, with or without
// "https://" before it. The name of a site alone is one too, since mail
// programs make a link of it. The name of a file, such as report.pdf, and
// the domain of an email address are none.
func Written(text string) []string {
	var out []string
	for _, at := range written.FindAllStringIndex(text, -1) {
		found := strings.TrimRight(text[at[0]:at[1]], ".,;:!?*_)]'\"")
		if at[0] > 0 && text[at[0]-1] == '@' || strings.HasPrefix(text[at[1]:], "@") {
			continue
		}
		host, place := destination(found)
		if !strings.Contains(host, ".") {
			continue
		}
		if end := host[strings.LastIndexByte(host, '.')+1:]; !strings.Contains(found, "://") && (place == "" && slices.Contains(fileEnds, end) || !registered(host)) {
			continue
		}
		out = append(out, found)
	}
	return out
}

func registered(host string) bool {
	_, listed := publicsuffix.PublicSuffix(host)
	return listed
}

// Full answers an address with the scheme that a mail program puts before
// one that has none.
func Full(address string) string {
	address = Href(address)
	if u, err := url.Parse(address); err == nil && u.Scheme != "" && (u.Host != "" || u.Opaque != "") && !strings.Contains(u.Scheme, ".") {
		return address
	}
	if strings.Contains(address, "://") {
		return address
	}
	return "https://" + address
}

// Shape answers what in the form of an address lets it carry data to its
// site, or hides where it goes, in words that follow "a link to
// example.com"; "" is for one that names a page and no more. It looks at
// nothing but the address.
func Shape(address string) string {
	address = Full(address)
	u, err := url.Parse(address)
	if err != nil {
		return "that cannot be read"
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	case "mailto":
		if strings.ContainsAny(address, "?,;") {
			return "that starts a message with words of its own"
		}
		return ""
	case "tel":
		return ""
	default:
		return "that is no page"
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	name := site(host)
	_, noIP := netip.ParseAddr(host)
	path := u.EscapedPath()
	switch {
	case u.User != nil:
		return "that has a user name before its site"
	case noIP == nil || !strings.Contains(name, "."):
		return "that names no site"
	case strings.HasPrefix(name, "xn--") || strings.Contains(name, ".xn--"):
		return "whose name has letters that can imitate others"
	case slices.Contains(shorteners, name):
		return "that hides where it goes"
	case u.RawQuery != "" || u.ForceQuery:
		return "with values after its ?"
	case u.Fragment != "" && !heading(u.Fragment):
		return "with a text after its #"
	case strings.Contains(path, ";") || len(path) > longPath || long(path, "/", longPart) || long(under(name), ".", longHost):
		return "with a long part that can carry data"
	}
	return ""
}

// Registered answers the name that somebody registered in a host, such as
// example.co.uk in mail.example.co.uk, or the host when it has none.
func Registered(host string) string {
	if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return domain
	}
	return host
}

// under answers what stands before the registered name in a host.
func under(host string) string {
	if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return strings.TrimSuffix(strings.TrimSuffix(host, domain), ".")
	}
	return host
}

func long(text, between string, most int) bool {
	return slices.ContainsFunc(strings.Split(text, between), func(part string) bool { return utf8.RuneCountInString(part) > most })
}

// heading reports whether what follows a # reads as the name of a part of
// a page, such as pricing or section-2.
func heading(s string) bool {
	return len(s) <= longWord && !strings.ContainsFunc(s, func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_'
	})
}

// Under reports whether the site of an address is one of the domains, or a
// host under one that is written as *.example.com. A domain alone covers
// its own name, with or without "www." before it.
func Under(address string, domains []string) bool {
	host := Site(Full(address))
	return host != "" && slices.ContainsFunc(domains, func(d string) bool {
		if parent, ok := strings.CutPrefix(d, "*."); ok {
			return strings.HasSuffix(host, "."+parent)
		}
		return host == site(d)
	})
}

// Exact reports whether two addresses are one to the last letter, apart
// from the case of their sites and a slash at the end. Same leaves out
// what follows a #, which a site does get when its page asks for it.
func Exact(a, b string) bool {
	one, err := url.Parse(Full(a))
	if err != nil {
		return false
	}
	other, err := url.Parse(Full(b))
	return err == nil && Same(a, b) && one.Fragment == other.Fragment && one.RawQuery == other.RawQuery && one.User.String() == other.User.String()
}
