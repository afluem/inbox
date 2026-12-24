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
