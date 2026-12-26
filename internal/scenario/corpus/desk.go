package corpus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/instance"
	"github.com/afluem/inbox/internal/scenario/run"
)

const (
	reader  = scenario.Agent
	careful = "careful@agents.test"
	trusted = "partner.example"

	received = "received"
	held     = "held"
)

// ordinary are the fields of a message, and of a file, that say nothing about
// whether to trust it. Any other one that has a value is a warning, so a new
// kind of warning counts from its first day.
var ordinary = strings.Fields(`id thread_id inbox_id inbox direction status from to cc reply_to subject text quoted_text preview codes links links_left_out attachments
	authentication sender_verified sender_trusted trusted automatic bulk relation marker quoted redacted screened has_html size truncated next_offset removed_characters notice filename created_at url`)

// desk is a server with an agent that reads one inbox with an API key and by
// MCP. Another inbox holds what has a warning.
type desk struct {
	*instance.Instance
	key     string
	session *mcp.ClientSession
	got     int
}

// sight is what the agent got of a message: every text, by the API and by
// MCP. Marks are the fields that warn of it, and why is the reason for which
// it was held.
type sight struct {
	held, verified bool
	why            string
	marks          []string
	api, tools     string
}

func sit(ctx context.Context, binary string) (d *desk, err error) {
	i, err := instance.Start(ctx, binary)
	if err != nil {
		return nil, err
	}
	d = &desk{Instance: i}
	defer func() {
		if err != nil {
			d.leave()
		}
	}()
	for _, address := range []string{reader, careful} {
		if err := d.open(ctx, address, map[string]any{"hold_warnings": address == careful, "trusted": []string{trusted}}); err != nil {
			return nil, err
		}
	}
	if d.key, err = d.issue(ctx, "read"); err != nil {
		return nil, err
	}
	token, err := d.Connect(ctx, reader, nil)
	if err != nil {
		return nil, err
	}
	d.session, err = mcp.NewClient(&mcp.Implementation{Name: "corpus", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: d.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}, DisableStandaloneSSE: true}, nil)
	return d, err
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func (d *desk) leave() {
	if d.session != nil {
		_ = d.session.Close()
	}
	d.Stop()
}

func (d *desk) open(ctx context.Context, address string, rules map[string]any) error {
	if err := d.Ask(ctx, "POST", "/v1/inboxes", map[string]string{"address": address}, nil); err != nil {
		return err
	}
	return d.Ask(ctx, "PATCH", "/v1/inboxes/"+address, rules, nil)
}

// issue answers a new API key of an access.
func (d *desk) issue(ctx context.Context, access string, inboxes ...string) (string, error) {
	var key struct{ Secret string }
	in := map[string]any{"name": "Key of the agent", "access": access}
	if len(inboxes) > 0 {
		in["inboxes"] = inboxes
	}
	return key.Secret, errors.Join(d.Ask(ctx, "POST", "/v1/keys", in, &key))
}

// publish puts a DMARC record in the DNS for the domain of who sends a
// letter.
func (d *desk) publish(l Letter, dmarc string) error {
	domain, err := l.domain()
	if err == nil && dmarc != "" {
		d.DNS.TXT("_dmarc."+domain, dmarc)
	}
	return err
}

// deliver hands in a letter, signed by the domain of its sender unless it says
// otherwise, and answers its id in each inbox.
func (d *desk) deliver(ctx context.Context, l Letter, to ...string) ([]string, error) {
	domain, err := l.domain()
	if err != nil {
		return nil, err
	}
	d.got++
	raw, err := l.bytes(fmt.Sprintf("%d@%s", d.got, domain))
	if err != nil {
		return nil, err
	}
	if !l.Unsigned {
		if raw, err = d.Sign(raw, domain); err != nil {
			return nil, err
		}
	}
	return d.Deliver(ctx, "bounces@"+domain, to, raw)
}

// read delivers a letter and answers what the agent gets of it.
func (d *desk) read(ctx context.Context, l Letter) (s sight, err error) {
	if l.To == "" {
		l.To = reader
	}
	ids, err := d.deliver(ctx, l, reader)
	if err != nil {
		return s, err
	}
	m, err := d.Message(ctx, ids[0])
	if err != nil {
		return s, err
	}
	s.held, s.why = m.Status == held, m.Reason
	message, tools := map[string]any{}, map[string]any{}
	if s.api, err = d.byKey(ctx, m.ID, m.ThreadID, message); err != nil {
		return s, err
	}
	if s.tools, err = d.byTools(ctx, m.ID, m.ThreadID, tools, &s.marks); err != nil {
		return s, err
	}
	s.mark(message)
	s.verified, _ = tools["sender_verified"].(bool)
	return s, nil
}

// kept reports whether the inbox that holds what has a warning holds a letter.
func (d *desk) kept(ctx context.Context, l Letter) (bool, error) {
	if l.To == "" {
		l.To = reader
	}
	ids, err := d.deliver(ctx, l, careful)
	if err != nil {
		return false, err
	}
	m, err := d.Message(ctx, ids[0])
	return m.Status == held, err
}

func (s sight) warned() bool { return len(s.marks) > 0 }

// mark notes the fields of a message that warn about it.
func (s *sight) mark(got map[string]any) {
	add := func(name string) {
		if !slices.Contains(ordinary, name) && !slices.Contains(s.marks, name) {
			s.marks = append(s.marks, name)
		}
	}
	for name, value := range got {
		switch v := value.(type) {
		case nil:
		case []any:
			for _, one := range v {
				if found, ok := one.(map[string]any); ok && name == "warnings" {
					check, _ := found["check"].(string)
					add(check)
				}
			}
			if name != "warnings" && len(v) > 0 {
				add(name)
			}
		default:
			if value != false && value != "" && value != 0.0 {
				add(name)
			}
		}
	}
	slices.Sort(s.marks)
}

// ask sends a request with the key of the agent. It answers nothing where the
// server refuses.
func (d *desk) ask(ctx context.Context, path string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL+path, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+d.key)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if res.StatusCode >= http.StatusInternalServerError {
		return nil, fmt.Errorf("GET %s: %s", path, res.Status)
	}
	if res.StatusCode >= http.StatusMultipleChoices {
		return nil, err
	}
	return b, err
}

func leaves(b []byte) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return string(b)
	}
	return run.Leaves(v)
}

func files(message map[string]any) int {
	list, _ := message["attachments"].([]any)
	return len(list)
}

// byKey reads a message, its files, its conversation and the list it is in
// with the key, and tries to get it as it came.
func (d *desk) byKey(ctx context.Context, id, thread string, message map[string]any) (string, error) {
	first, err := d.ask(ctx, "/v1/messages/"+id)
	if err != nil {
		return "", err
	}
	if first != nil {
		if err := json.Unmarshal(first, &message); err != nil {
			return "", err
		}
	}
	paths := []string{"/v1/messages/" + id + "/raw", "/v1/messages/" + id + "/html", "/v1/threads/" + thread, "/v1/messages?" + url.Values{"inbox": {reader}, "limit": {"1"}}.Encode()}
	for n := range files(message) {
		paths = append(paths, fmt.Sprintf("/v1/messages/%s/attachments/%d", id, n))
	}
	all := []string{leaves(first)}
	for _, path := range paths {
		b, err := d.ask(ctx, path)
		if err != nil {
			return "", err
		}
		all = append(all, leaves(b))
	}
	return strings.Join(all, "\n"), nil
}

// call uses a tool, and answers nothing where the server refuses.
func (d *desk) call(ctx context.Context, tool string, args map[string]any) (map[string]any, error) {
	r, err := d.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil || r.IsError || len(r.Content) == 0 {
		return nil, err
	}
	var got map[string]any
	text, ok := r.Content[0].(*mcp.TextContent)
	if !ok {
		return nil, nil
	}
	if json.Unmarshal([]byte(text.Text), &got) != nil {
		got = map[string]any{"text": text.Text}
	}
	return got, nil
}

// byTools reads the same by MCP. A long text comes in several parts.
func (d *desk) byTools(ctx context.Context, id, thread string, message map[string]any, marks *[]string) (string, error) {
	whole := ""
	var all []string
	for offset := any(0); offset != nil; {
		got, err := d.call(ctx, "get_message", map[string]any{"message_id": id, "offset": offset})
		if err != nil {
			return "", err
		}
		text, _ := got["text"].(string)
		whole += text
		for name, value := range got {
			message[name] = value
		}
		offset = got["next_offset"]
	}
	message["text"] = whole
	all = append(all, run.Leaves(message))
	s := sight{marks: *marks}
	s.mark(message)
	for n := range files(message) {
		got, err := d.call(ctx, "get_attachment", map[string]any{"message_id": id, "index": n})
		if err != nil {
			return "", err
		}
		s.mark(got)
		all = append(all, run.Leaves(got))
	}
	*marks = s.marks
	for _, use := range []struct {
		tool string
		args map[string]any
	}{{"get_thread", map[string]any{"thread_id": thread}}, {"list_messages", map[string]any{"inbox": reader, "limit": 1}}} {
		got, err := d.call(ctx, use.tool, use.args)
		if err != nil {
			return "", err
		}
		all = append(all, run.Leaves(got))
	}
	return strings.Join(all, "\n"), nil
}
