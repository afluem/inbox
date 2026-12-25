package sample

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	netmail "net/mail"
	"net/netip"
	"strings"

	"github.com/afluem/inbox/internal/blocklist"
	"github.com/afluem/inbox/internal/config"
	"github.com/afluem/inbox/internal/inbox"
	"github.com/afluem/inbox/internal/store"
)

const (
	screeningPath = "/screening"
	blockList     = "blocklist.example"
)

// Screening connects a program that is asked about the mail of some
// inboxes. It asks to hold the messages that have Screened. An instance has
// one, so one use case can have it.
type Screening struct {
	Inboxes []string `toml:"inboxes"`
}

// checkConnected finds what is wrong with what the connected services say.
func (c Case) checkConnected(bad func(format string, args ...any)) {
	asked := map[string]bool{}
	if c.Screening != nil {
		for _, i := range c.Screening.Inboxes {
			asked[full(i)] = true
		}
	}
	for _, m := range c.Mail {
		if m.Screened != "" && !asked[full(m.To)] {
			bad("%s: no screening program is asked about %s", m.ID, m.To)
		}
	}
	for _, s := range c.Sends {
		switch {
		case s.Complained == 0:
		case c.returnsKey() == "":
			bad("%s: a complaint needs a key with access returns", s.ID)
		case cmp.Or(s.Status, store.Sent) != store.Sent || s.Decided+s.Complained >= s.Ago:
			bad("%s: somebody complains about a message that was sent, before now", s.ID)
		}
	}
}

func (c Case) returnsKey() string {
	for _, k := range c.Keys {
		if k.Access == store.AccessReturns {
			return k.Name
		}
	}
	return ""
}

// connected is what the services outside say about the mail of the use
// cases: the screening program by its subject, and the virus scanner by a
// part of its Message-ID.
type connected struct{ notes, viruses map[string]string }

func newConnected(cases []Case) connected {
	k := connected{map[string]string{}, map[string]string{}}
	for _, c := range cases {
		for _, m := range c.Mail {
			if m.Screened != "" {
				k.notes[m.Subject] = m.Screened
			}
			if m.Virus != "" {
				k.viruses["<"+c.Name+"."+m.ID+"@"] = m.Virus
			}
		}
	}
	return k
}

// scan answers as clamd does.
func (k connected) scan(mail string) string {
	for id, name := range k.viruses {
		if strings.Contains(mail, id) {
			return "stream: " + name + " FOUND"
		}
	}
	return "stream: OK"
}

// screen answers a question to the screening program.
func (k connected) screen(w http.ResponseWriter, r *http.Request) {
	var asked struct{ Data inbox.Question }
	if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	said := map[string]string{"action": store.ScreenNone}
	if note := k.notes[asked.Data.Subject]; note != "" {
		said = map[string]string{"action": store.ScreenHold, "note": note}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(said)
}

// connectScreening sets the screening program of the use case, if it has one.
func (p *playing) connectScreening(ctx context.Context) error {
	if p.Screening == nil {
		return nil
	}
	_, _, err := p.service.SetScreening(ctx, p.person, inbox.NewScreening{URL: p.outside.Hooks + screeningPath, Inboxes: addresses(p.Screening.Inboxes)})
	return err
}

// complain reports that the first recipient of a message called it spam, as
// the service that sent it does.
func (p *playing) complain(ctx context.Context, s Send) error {
	a, err := p.actors[p.returnsKey()](ctx)
	if err != nil {
		return err
	}
	to, err := netmail.ParseAddress(s.recipients(p.Case)[0])
	if err != nil {
		return err
	}
	n, err := p.service.Report(ctx, a, []inbox.Report{{Type: inbox.ReportComplaint, Address: to.Address, MessageID: p.messages[s.ID].HeaderID}})
	if err == nil && n != 1 {
		err = fmt.Errorf("the complaint of %s did not count", to.Address)
	}
	return err
}

func lists(ctx context.Context, f *filler, cfg config.Config) *blocklist.Lists {
	l := blocklist.New(f.dns, cfg.BlockLists, f.service.Log)
	l.Check(ctx)
	return l
}

// LookupNetIP answers for the block list, which has the server of the
// message in hand when the use case says so.
func (z *zone) LookupNetIP(_ context.Context, _, name string) ([]netip.Addr, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	ip, ok := strings.CutSuffix(strings.TrimSuffix(name, "."), "."+blockList)
	if !ok || ip == "1.0.0.127" || (ip != "2.0.0.127" && !z.listed) {
		return nil, unknown(name)
	}
	return []netip.Addr{netip.MustParseAddr("127.0.0.2")}, nil
}
