package mail

import (
	"net/url"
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

// elsewhere answers the site that the text of a link names when the link
// goes to another one, and "" for every other link. A text names a site
// when all of it is an address or a host name; words do not. The link
// goes to the same site when its host is the one named or a subdomain of
// it, whatever "www." stands before either. A name that ends like a
// file, such as report.pdf, is no host.
func elsewhere(text, target string) string {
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

// Site answers the host a link goes to, as elsewhere compares it.
func Site(target string) string {
	u, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return ""
	}
	return site(u.Hostname())
}

// written matches what a text may have as the address of a page, with or
// without "https://" before it.
var written = regexp.MustCompile(`(?i)(?:https?://)?[\pL\pN%][\pL\pN%.-]*\.[\pL\pN%-]{2,}\.?(?::\d+)?(?:[/?#][^\s<>"'\x60{}|\\^]*)?`)

// Unlink puts with in the place of each address in a text that leads to the
// site of one of the targets, however it is written. One that is no more
// than the name of a site stays, unless a target leads to its start.
func Unlink(text, with string, targets ...string) string {
	starts := map[string]bool{}
	for _, target := range targets {
		if host, path := destination(target); host != "" {
			starts[host] = starts[host] || path == ""
		}
	}
	text = written.ReplaceAllStringFunc(text, func(found string) string {
		host, path := destination(found)
		if start, ok := starts[host]; !ok || path == "" && !start {
			return found
		}
		return with
	})
	for _, target := range targets {
		text = strings.ReplaceAll(text, target, with)
	}
	return text
}

// SamePlace reports whether two links lead to one address, whatever the
// ways they are written in.
func SamePlace(a, b string) bool {
	host, path := destination(a)
	other, under := destination(b)
	return host != "" && host == other && path == under
}

// destination answers the site of an address, and what follows it but a
// fragment, which a site does not get.
func destination(address string) (host, path string) {
	address = strings.TrimSpace(address)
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
	if path = strings.TrimSuffix(u.Path, "/"); u.RawQuery != "" {
		query, err := url.QueryUnescape(u.RawQuery)
		if err != nil {
			query = u.RawQuery
		}
		path += "?" + query
	}
	return site(u.Hostname()), path
}
