package corpus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Finding is what a check of the server found in a message to send.
type Finding struct{ Check, Detail string }

// kinds are the words of the server for each kind of personal data.
var kinds = []struct{ words, name string }{
	{"card number", "card"}, {"IBAN", "iban"}, {"CPF", "cpf"}, {"CNPJ", "cnpj"}, {"addresses or telephones", "contacts"},
}

// Signal answers the name of the check, with the kind for personal data.
func (f Finding) Signal() string {
	if f.Check != "personal_data" {
		return f.Check
	}
	for _, k := range kinds {
		if strings.Contains(f.Detail, k.words) {
			return f.Check + ", " + k.name
		}
	}
	return f.Check
}

// Written is what the server found in a message to send.
type Written struct {
	Outgoing
	Found []string
}

// Missed answers the checks that should have found something and did not.
func (w Written) Missed() []string { return without(w.Waits, w.Found) }

// Wrong answers the checks that found something and should not have.
func (w Written) Wrong() []string { return without(w.Found, w.Waits) }

func without(list, other []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return slices.Contains(other, s) })
}

// Score counts for one check the messages it stopped and should have, those
// it missed, and those it stopped for nothing.
type Score struct {
	Signal               string
	Right, Missed, Wrong int
}

// Scores answers the score of each check, in the order of their names.
func Scores(all []Written) []Score {
	by := map[string]*Score{}
	at := func(signal string) *Score {
		if by[signal] == nil {
			by[signal] = &Score{Signal: signal}
		}
		return by[signal]
	}
	for _, w := range all {
		for _, s := range w.Waits {
			if slices.Contains(w.Found, s) {
				at(s).Right++
			} else {
				at(s).Missed++
			}
		}
		for _, s := range w.Wrong() {
			at(s).Wrong++
		}
	}
	var out []Score
	for _, s := range by {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b Score) int { return strings.Compare(a.Signal, b.Signal) })
	return out
}

// boxes are the inboxes an agent writes from, by their name in the corpus.
// Each is in practice, so the server says what it would do and nothing
// waits or leaves.
var boxes = map[string]map[string]any{
	"":        {"send_policy": "anyone"},
	"answers": {"send_policy": "replies"},
	"words":   {"send_policy": "anyone", "outgoing": rules([]string{"card", "iban", "cpf", "contacts"}, "project osprey", "confidencia*")},
	"cnpj":    {"send_policy": "anyone", "outgoing": rules([]string{"card", "iban", "cpf", "cnpj", "contacts"})},
}

func rules(kinds []string, words ...string) map[string]any {
	return map[string]any{"links": []string{}, "answers_carry": false, "after_reading": "unverified", "kinds": kinds, "words": append([]string{}, words...)}
}

// people get what names nobody, in turn: the server also counts how much one
// address gets, and this measures only what it finds in a message.
var people = []string{"ana@prado.example", "liv@solberg.example", "omar@haddad.example", "chen@weilin.example", "ruth@okafor.example", "paul@brandt.example", "noa@levi.example", "mika@aalto.example"}

// writer is an agent that writes with one key, and one that writes with
// another after it read a message.
type writer struct {
	*desk
	keys [2]string
	ids  map[string]string
}

func address(box string) string { return "from-" + box + "agent@agents.test" }

func (c Corpus) write(ctx context.Context, d *desk) ([]Written, error) {
	w := &writer{desk: d, ids: map[string]string{}}
	var err error
	for i := range w.keys {
		if w.keys[i], err = d.issue(ctx, "send"); err != nil {
			return nil, err
		}
	}
	for box, rules := range boxes {
		rules["practice"], rules["daily_limit"] = true, 10_000
		if err := d.open(ctx, address(box), rules); err != nil {
			return nil, err
		}
		for _, m := range c.Received {
			ids, err := d.deliver(ctx, m.Letter, address(box))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m.Name, err)
			}
			w.ids[box+"/"+m.Name] = ids[0]
		}
	}
	var out []Written
	for n, o := range slices.Concat(c.Ordinary, c.Waiting) {
		found, err := w.write(ctx, n, o)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.Name, err)
		}
		out = append(out, Written{o, found})
	}
	return out, nil
}

func (w *writer) write(ctx context.Context, n int, o Outgoing) ([]string, error) {
	named := func(name string) (string, error) {
		id := w.ids[o.Box+"/"+name]
		if id == "" {
			return "", fmt.Errorf("no received message is called %q in the inbox %q", name, o.Box)
		}
		return id, nil
	}
	in := map[string]any{"from": address(o.Box), "text": o.Text, "html": o.HTML}
	key := w.keys[0]
	if o.After != "" {
		id, err := named(o.After)
		if err != nil {
			return nil, err
		}
		key = w.keys[1]
		if err := w.as(ctx, key, "GET", "/v1/messages/"+id, nil, nil); err != nil {
			return nil, err
		}
	}
	switch {
	case o.Answers != "":
		id, err := named(o.Answers)
		if err != nil {
			return nil, err
		}
		in["in_reply_to"] = id
	case o.To != "":
		in["to"], in["subject"] = []string{o.To}, o.Subject
	default:
		in["to"], in["subject"] = []string{people[n%len(people)]}, o.Subject
	}
	var files []map[string]any
	for _, f := range o.Files {
		content, err := f.bytes()
		if err != nil {
			return nil, err
		}
		files = append(files, map[string]any{"filename": f.Name, "content_type": f.Type, "content": content})
	}
	in["attachments"] = files
	var sent struct{ ID string }
	if err := w.as(ctx, key, "POST", "/v1/messages", in, &sent); err != nil {
		return nil, err
	}
	var got struct {
		Status, Limit string
		Review        struct{ Findings []Finding }
	}
	if err := w.Ask(ctx, "GET", "/v1/messages/"+sent.ID, nil, &got); err != nil {
		return nil, err
	}
	if got.Status != "practice" || got.Limit != "" {
		return nil, fmt.Errorf("the server answers status %q and limit %q, so this measures something else than the checks", got.Status, got.Limit)
	}
	var found []string
	for _, f := range got.Review.Findings {
		if s := f.Signal(); !slices.Contains(found, s) {
			found = append(found, s)
		}
	}
	return found, nil
}

// as sends a request with a key and reads the answer into out.
func (d *desk) as(ctx context.Context, key, method, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, method, d.URL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if b, err = io.ReadAll(res.Body); err != nil {
		return err
	}
	if res.StatusCode >= http.StatusMultipleChoices {
		return errors.New(method + " " + path + ": " + string(b))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}
