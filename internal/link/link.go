// Package link reads the addresses of links: which site one goes to, which
// one its text names, and where a text has an address that leads to the
// same place.
package link

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/idna"
)

var (
	shownSite = regexp.MustCompile(`(?i)^(https?://)?((?:[\pL\pN](?:[\pL\pN-]*[\pL\pN])?\.)+\pL{2,})\.?(:\d+)?([/?#]\S*)?$`)
	fileEnds  = []string{
		"pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "csv", "txt", "rtf", "zip", "gz", "png", "jpg", "jpeg", "gif", "svg", "webp", "htm", "html", "md", "json",
		"xml", "yaml", "yml", "ics", "eml", "mp3", "mp4", "mov", "exe", "js", "ts", "css", "py", "go", "sh", "log", "sql",
	}
)

// maxTargets is for how many addresses Cut looks one by one.
const maxTargets = 100

// Href answers the address that a browser makes of the one in a link. It
// takes no line break and no space around it, "\\" for "/", and an address
// without "https:" before its slashes for one of the page it is in.
func Href(href string) string {
	href = strings.Map(func(c rune) rune {
		if c == '\n' || c == '\r' || c == '\t' {
			return -1
		}
		return c
	}, strings.TrimFunc(href, func(c rune) bool { return c <= ' ' }))
	scheme, rest := "https:", href
	if i := strings.IndexByte(href, ':'); i >= 0 && (strings.EqualFold(href[:i], "http") || strings.EqualFold(href[:i], "https")) {
		scheme, rest = strings.ToLower(href[:i+1]), href[i+1:]
	} else if len(href) < 2 || !strings.ContainsRune("/\\", rune(href[0])) || !strings.ContainsRune("/\\", rune(href[1])) {
		return href
	}
	end := strings.IndexAny(rest, "?#")
	if end < 0 {
		end = len(rest)
	}
	return scheme + "//" + strings.TrimLeft(strings.ReplaceAll(rest[:end], "\\", "/"), "/") + rest[end:]
}

// Named answers the site that the text of a link names when the link
// goes to another one, and "" for every other link. A text names a site
// when all of it is an address or a host name; words do not. The link
// goes to the same site when its host is the one named or a subdomain of
// it, whatever "www." stands before either. A name that ends like a
// file, such as report.pdf, is no host.
func Named(text, target string) string {
	m := shownSite.FindStringSubmatch(strings.Trim(strings.TrimSpace(text), "<>()[]\"'.,;:!"))
	if m == nil {
		return ""
	}
	shown := site(m[2])
	if end := shown[strings.LastIndexByte(shown, '.')+1:]; m[1] == "" && m[3] == "" && m[4] == "" && slices.Contains(fileEnds, end) {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	goes := site(u.Hostname())
	if goes == "" || goes == shown || strings.HasSuffix(goes, "."+shown) {
		return ""
	}
	return shown
}

// site answers a host name as DNS knows it, in lower case and without
// "www." before it.
func site(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = ascii
	}
	return strings.TrimPrefix(host, "www.")
}

// Site answers the host a link goes to, as Named compares it.
func Site(target string) string {
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return ""
	}
	return site(u.Hostname())
}

// written matches what a text may have as the address of a page, with or
// without "https://" before it.
var written = regexp.MustCompile(`(?i)https?:[/\\]{2,}[^\s<>"'\x60{}|^]+|[\pL\pN%][\pL\pN%.-]*\.[\pL\pN%-]{2,}\.?(?::\d+)?(?:[/?#][^\s<>"'\x60{}|\\^]*)?`)

// With answers what puts the same words in the place of every address.
func With(words string) func(site string) string { return func(string) string { return words } }

// Cut puts what with answers for its site in the place of each address in a
// text that leads to the site of one of the targets, however it is
// written. One that is no more than the name of a site stays, unless a
// target leads to its start. Of many targets it cuts every address that is
// more than a name.
func Cut(text string, with func(site string) string, targets ...string) string {
	if len(targets) == 0 {
		return text
	}
	if len(targets) > maxTargets {
		return Strip(text, with)
	}
	starts := map[string]bool{}
	for _, target := range targets {
		if host, path := destination(target); host != "" {
			starts[host] = starts[host] || path == ""
		}
	}
	text = replace(text, with, func(host, path string) bool {
		start, ok := starts[host]
		return ok && (path != "" || start)
	})
	for _, target := range targets {
		text = strings.ReplaceAll(text, target, with(Site(target)))
	}
	return text
}

// Strip puts what with answers in the place of each address in a text that
// is more than the name of a site.
func Strip(text string, with func(site string) string) string {
	return replace(text, with, func(_, path string) bool { return path != "" })
}

// secretLabel is the length from which a part of a host name with letters
// and digits is more than a name.
const secretLabel = 10

// All puts what with answers in the place of each address in a text that a
// reader could open, or that may hold a secret: all but the plain name of a
// site.
func All(text string, with func(site string) string) string {
	return written.ReplaceAllStringFunc(text, func(found string) string {
		host, path := destination(found)
		labels := strings.Split(host, ".")
		secret := !slices.Contains(fileEnds, labels[len(labels)-1]) && slices.ContainsFunc(labels, func(label string) bool {
			return len(label) >= secretLabel && strings.ContainsAny(label, "0123456789") && strings.ContainsAny(label, "abcdefghijklmnopqrstuvwxyz")
		})
		if path != "" || secret || strings.ContainsAny(found, ":/\\?#") {
			return with(host)
		}
		return found
	})
}

func replace(text string, with func(site string) string, goes func(host, path string) bool) string {
	return written.ReplaceAllStringFunc(text, func(found string) string {
		if host, path := destination(found); goes(host, path) {
			return with(host)
		}
		return found
	})
}

// Same reports whether two links lead to one address, whatever the ways
// they are written in.
func Same(a, b string) bool {
	host, path := destination(a)
	other, under := destination(b)
	return host != "" && host == other && path == under
}

// destination answers the site of an address, and what follows it but a
// fragment, which a site does not get.
func destination(address string) (host, place string) {
	address = Href(address)
	if low := strings.ToLower(address); !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		address = "https://" + address
	}
	scheme, rest, _ := strings.Cut(address, "://")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	if host, err := url.PathUnescape(rest[:end]); err == nil {
		address = scheme + "://" + host + rest[end:]
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", ""
	}
	if place = strings.TrimSuffix(path.Clean("/"+u.Path), "/"); u.RawQuery != "" {
		query, err := url.QueryUnescape(u.RawQuery)
		if err != nil {
			query = u.RawQuery
		}
		place += "?" + query
	}
	return site(u.Hostname()), place
}
