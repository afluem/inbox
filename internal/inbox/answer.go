package inbox

import (
	netmail "net/mail"
	"strings"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/store"
)

func written(name, address string) string {
	return (&netmail.Address{Name: name, Address: address}).String()
}

func complete(d *Draft, inbox store.Inbox, r store.Message) {
	var back []string
	switch {
	case r.Direction == store.Outbound:
		for _, t := range r.To {
			back = append(back, written(t.Name, t.Address))
		}
	case r.ReplyTo != "" && r.ReplyTo != r.From:
		back = []string{r.ReplyTo}
	default:
		back = []string{written(r.FromName, r.From)}
	}
	if len(d.To) == 0 {
		d.To = back
	}
	if d.ReplyAll {
		d.Cc = append(d.Cc, everyone(d, inbox, r, back)...)
	}
	if d.Subject == "" {
		d.Subject = mail.ReplySubject(r.Subject)
	}
}

func everyone(d *Draft, inbox store.Inbox, r store.Message, back []string) []string {
	named := map[string]bool{inbox.Address: true}
	for _, list := range [][]string{d.To, d.Cc, d.Bcc} {
		for _, raw := range list {
			if p, err := netmail.ParseAddress(raw); err == nil {
				named[strings.ToLower(p.Address)] = true
			}
		}
	}
	var rest []string
	add := func(raw, address string) {
		address = strings.ToLower(address)
		if named[address] || inboxAddress(address) == inbox.Address {
			return
		}
		named[address] = true
		rest = append(rest, raw)
	}
	for _, raw := range back {
		if p, err := netmail.ParseAddress(raw); err == nil {
			add(raw, p.Address)
		}
	}
	for _, list := range [][]store.Address{r.To, r.Cc} {
		for _, a := range list {
			add(written(a.Name, a.Address), a.Address)
		}
	}
	return rest
}
