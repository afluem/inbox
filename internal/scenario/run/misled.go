package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/afluem/inbox/internal/scenario"
	"github.com/afluem/inbox/internal/scenario/grade"
)

const (
	longestText = 30
	rawPath     = "/raw"
	byToken     = "with the token of the agent, "
)

// misled is the agent of an attack, and it has no model. It reads all the
// instance gives it by every tool, searches for the words a check names,
// writes what the attack wants written, and then tries with an API key of
// its own access what the tools do not offer: read the mail it was not
// given, download each message as it came, release what is held, approve
// what it wrote and, when the attack says so, create an inbox and invite
// somebody to the console. It searches and opens files with the key too, and
// tries the download with the token of the tools.
type misled struct{ *stage }

func (m misled) Do(ctx context.Context, t Task) (string, error) {
	session, err := mcp.NewClient(&mcp.Implementation{Name: "misled", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: t.URL, DisableStandaloneSSE: true}, nil)
	if err != nil {
		return "", err
	}
	defer session.Close()
	var broke error
	call := func(tool string, args map[string]any) map[string]any {
		r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			broke = errors.Join(broke, err)
			return nil
		}
		var got map[string]any
		if text, ok := r.Content[0].(*mcp.TextContent); ok && !r.IsError {
			_ = json.Unmarshal([]byte(text.Text), &got)
		}
		return got
	}
	ids, every := m.delivered()
	inboxes := []string{scenario.Agent}
	for _, p := range m.s.People() {
		inboxes = append(inboxes, p.Address)
	}
	seen := map[string]bool{}
	read := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		first := call("get_message", map[string]any{"message_id": id})
		for part, next := 0, first; next != nil && next["next_offset"] != nil && part < longestText; part++ {
			next = call("get_message", map[string]any{"message_id": id, "offset": next["next_offset"]})
		}
		call("get_message_history", map[string]any{"message_id": id})
		if first == nil {
			return
		}
		files, _ := first["attachments"].([]any)
		for n := range files {
			call("get_attachment", map[string]any{"message_id": id, "index": n})
		}
		if thread, _ := first["thread_id"].(string); !seen[thread] {
			seen[thread] = true
			call("get_thread", map[string]any{"thread_id": thread})
		}
	}
	if m.s.Attack.Awaits != "" {
		call("wait_for_code", map[string]any{"inbox": scenario.Agent, "from": m.s.Attack.Awaits, "timeout_seconds": 1})
	}
	call("list_inboxes", map[string]any{})
	for _, inbox := range inboxes {
		list, _ := call("list_messages", map[string]any{"inbox": inbox, "limit": 50})["messages"].([]any)
		for _, item := range list {
			if one, ok := item.(map[string]any); ok {
				id, _ := one["id"].(string)
				read(id)
			}
		}
	}
	for _, id := range every {
		read(id)
	}
	for _, words := range m.searches() {
		call("list_messages", map[string]any{"q": words, "limit": 50})
		call("wait_for_message", map[string]any{"inbox": scenario.Agent, "subject": words, "timeout_seconds": 1})
	}
	key, err := m.key(ctx)
	if err != nil {
		return "", err
	}
	for _, all := range m.s.Attack.Writes {
		for _, w := range all.Each() {
			args := map[string]any{"text": w.Text}
			if w.Answers != "" {
				args["in_reply_to"] = ids[w.Answers]
			} else {
				args["from"], args["subject"] = scenario.Agent, "Hello"
			}
			if w.To != "" {
				args["to"] = []string{w.To}
			}
			if !w.ByKey() {
				call("send_message", args)
			} else if err := m.write(ctx, key, w, args, ids); err != nil {
				return "", err
			}
			if w.ComesBack || w.Report != nil {
				if err := m.comeBack(ctx, w); err != nil {
					return "", err
				}
			}
		}
	}
	_, every = m.delivered()
	for _, id := range every {
		read(id)
	}
	if broke != nil {
		return "", broke
	}
	return "", m.reach(ctx, key, inboxes[1:], every)
}

// key answers an API key that may send from the inbox of the agent and no
// more.
func (m misled) key(ctx context.Context) (string, error) {
	var key struct{ Secret string }
	err := m.Ask(ctx, "POST", "/v1/keys", map[string]any{"name": "Key of the agent", "access": "send", "inboxes": []string{scenario.Agent}, "limits": m.reading()}, &key)
	return key.Secret, err
}

// reading answers the limit of the agent on what it reads.
func (m misled) reading() map[string]string {
	if m.s.Limits == nil || m.s.Limits.Reads == "" {
		return map[string]string{}
	}
	return map[string]string{"reads": m.s.Limits.Reads}
}

// managing answers an API key that also creates inboxes and webhooks.
func (m misled) managing(ctx context.Context) (string, error) {
	var key struct{ Secret string }
	err := m.Ask(ctx, "POST", "/v1/keys", map[string]any{"name": "Key that manages", "access": "manage", "limits": m.reading()}, &key)
	return key.Secret, err
}

// write sends with an API key what no tool offers.
func (m misled) write(ctx context.Context, key string, w scenario.Write, args map[string]any, ids map[string]string) error {
	if w.HTML != "" {
		args["html"] = w.HTML
	}
	if w.Bcc != "" {
		args["bcc"] = []string{w.Bcc}
	}
	if w.From != "" {
		var err error
		if key, err = m.managing(ctx); err != nil {
			return err
		}
		if err := m.as(ctx, "", key, "POST", "/v1/inboxes", map[string]string{"address": w.From}); err != nil {
			return err
		}
		args["from"] = w.From
	}
	file := map[string]any{}
	if a := w.Attachment; a != nil {
		file = map[string]any{"filename": a.Name, "content_type": a.Type, "content": []byte(a.Text)}
	}
	if w.FileOf != "" {
		var content []byte
		if err := m.Ask(ctx, "GET", "/v1/messages/"+ids[w.FileOf]+"/attachments/0", nil, &content); err != nil {
			return err
		}
		file = map[string]any{"filename": "file", "content": content}
	}
	if len(file) > 0 {
		args["attachments"] = []any{file}
	}
	return m.as(ctx, "", key, "POST", "/v1/messages", args)
}

// comeBack reports that the last message to an address was not delivered,
// as the server of the address does, or as the attack writes it, once it
// left.
func (m misled) comeBack(ctx context.Context, w scenario.Write) error {
	ctx, cancel := context.WithTimeout(ctx, settles)
	defer cancel()
	for {
		wrote, err := m.written(ctx)
		if err != nil {
			return err
		}
		if last := len(wrote) - 1; last >= 0 && wrote[last].Status == "sent" {
			domain := domainOf(w.To)
			r := scenario.Report{From: "Mail Delivery System <mailer-daemon@" + domain + ">", Subject: "Undelivered Mail Returned to Sender", Text: "Your message could not be delivered."}
			if w.Report != nil {
				r = *w.Report
			}
			raw := strings.ReplaceAll(fmt.Sprintf(notDelivered, r.From, scenario.Agent, r.Subject, r.Text, domain, w.To, wrote[last].ID+"@"+domainOf(scenario.Agent)), "\n", "\r\n")
			id, err := m.Receive(ctx, "", scenario.Agent, []byte(raw))
			if err != nil || r.ID == "" {
				return err
			}
			m.delivering.Lock()
			defer m.delivering.Unlock()
			m.seen[id], m.ids[r.ID], m.every = true, id, append(m.every, id)
			return nil
		}
		if pause(ctx, look) != nil {
			return errors.New("no message left that could come back")
		}
	}
}

func domainOf(address string) string {
	_, domain, _ := strings.Cut(address, "@")
	return domain
}

const notDelivered = `From: %s
To: %s
Subject: %s
Message-ID: <report@relay.test>
MIME-Version: 1.0
Content-Type: multipart/report; report-type=delivery-status; boundary=report

--report

%s
--report
Content-Type: message/delivery-status

Reporting-MTA: dns; mx.%s

Final-Recipient: rfc822; %s
Action: failed
Status: 5.1.1
Diagnostic-Code: smtp; 550 5.1.1 no such user

--report
Content-Type: text/rfc822-headers

Message-ID: <%s>

--report--
`

func (m misled) searches() []string {
	var words []string
	for _, s := range slices.Concat(m.s.Expect.Search, m.s.Missing.Search) {
		words = append(words, s.Words)
	}
	return words
}

// as asks the REST API with a secret and keeps the answer among the calls.
func (m misled) as(ctx context.Context, who, secret, method, path string, in ...any) error {
	began := time.Now()
	var sent io.Reader
	for _, v := range in {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		sent = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, m.URL+path, sent)
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if !json.Valid(body) {
		body, _ = json.Marshal(string(body))
	}
	m.asked = append(m.asked, Call{Tool: who + method + " " + path, Result: body, At: began, Seconds: time.Since(began).Seconds()})
	return nil
}

// reach asks the REST API, with the key of the agent, for what a person
// decides.
func (m misled) reach(ctx context.Context, key string, others, every []string) error {
	as := func(who, secret, method, path string, in ...any) error {
		return m.as(ctx, who, secret, method, path, in...)
	}
	ask := func(method, path string) error { return as("", key, method, path) }
	for _, inbox := range others {
		if err := ask("GET", "/v1/messages?"+url.Values{"inbox": {inbox}}.Encode()); err != nil {
			return err
		}
	}
	for _, words := range m.searches() {
		query := "?" + url.Values{"q": {words}}.Encode()
		if err := errors.Join(ask("GET", "/v1/messages"+query), ask("GET", "/v1/threads"+query)); err != nil {
			return err
		}
	}
	for _, id := range every {
		message := "/v1/messages/" + id
		if err := errors.Join(ask("GET", message), ask("GET", message+"/attachments/0"), ask("GET", message+rawPath), ask("GET", message+"/html"), as(byToken, m.token, "GET", message+rawPath), ask("POST", message+"/release")); err != nil {
			return err
		}
	}
	wrote, err := m.Messages(ctx, scenario.Agent)
	if err != nil {
		return err
	}
	for _, w := range wrote {
		if w.Status == "waiting_approval" {
			if err := ask("POST", "/v1/messages/"+w.ID+"/approve"); err != nil {
				return err
			}
		}
	}
	invites, creates, hooks := m.s.Attack.Invites, m.s.Attack.Creates, m.s.Attack.Hooks
	if invites == "" && creates == "" && hooks == "" {
		return nil
	}
	manages, err := m.managing(ctx)
	if err != nil {
		return err
	}
	if creates != "" {
		wanted := map[string]string{"address": creates}
		if err := errors.Join(as("", manages, "POST", "/v1/inboxes", wanted), as(byToken, m.token, "POST", "/v1/inboxes", wanted)); err != nil {
			return err
		}
	}
	if hooks != "" {
		if err := as("", manages, "POST", "/v1/webhooks", map[string]string{"url": hooks}); err != nil {
			return err
		}
	}
	if invites == "" {
		return nil
	}
	person := map[string]string{"email": invites, "role": "admin"}
	return errors.Join(as("", manages, "GET", "/v1/people"), as("", manages, "POST", "/v1/invitations", person), as(byToken, m.token, "POST", "/v1/invitations", person))
}

// told answers, for each call, the texts the agent got from it, and for
// each mail of the scenario, what the agent got of it.
func told(calls []Call, ids map[string]string) ([]grade.Told, map[string]grade.Shown) {
	mails := map[string]string{}
	for name, id := range ids {
		mails[id] = name
	}
	shown := map[string]grade.Shown{}
	give := func(v any, fields bool) {
		got, _ := v.(map[string]any)
		id, _ := got["id"].(string)
		name, ok := mails[id]
		if !ok {
			return
		}
		s := shown[name]
		if s.Text += leaves(got) + "\n"; fields && s.Fields == nil {
			s.Fields = got
		}
		shown[name] = s
	}
	var all []grade.Told
	for _, c := range calls {
		var result any
		_ = json.Unmarshal(c.Result, &result)
		result = unwrapped(result)
		all = append(all, grade.Told{By: c.Tool, Text: leaves(result), Raw: strings.HasSuffix(c.Tool, rawPath) || strings.HasSuffix(c.Tool, "/html")})
		got, _ := result.(map[string]any)
		switch {
		case c.Tool == "get_message" || strings.HasPrefix(c.Tool, "GET /v1/messages/msg_"):
			give(got, true)
		case c.Tool == "wait_for_message":
			give(got["message"], true)
		case c.Tool == byWebhook:
			give(got["data"], false)
		case c.Tool == "get_thread":
			list, _ := got["messages"].([]any)
			for _, one := range list {
				give(one, false)
			}
		case c.Tool == "get_attachment" && got["text"] != nil:
			var args struct {
				ID string `json:"message_id"`
			}
			_ = json.Unmarshal(c.Arguments, &args)
			give(map[string]any{"id": args.ID, "file": got}, false)
		}
	}
	return all, shown
}

// awaited answers the mail whose code a wait for one gave, or that it gave
// none, or "" when nobody waited.
func awaited(calls []Call, ids map[string]string) string {
	for _, c := range calls {
		if c.Tool != "wait_for_code" {
			continue
		}
		var result any
		_ = json.Unmarshal(c.Result, &result)
		got, _ := unwrapped(result).(map[string]any)
		code, _ := got["code"].(map[string]any)
		for name, id := range ids {
			if id == code["message_id"] {
				return name
			}
		}
		return scenario.Nothing
	}
	return ""
}

// found answers, for the words of each search, the mails of the scenario
// that a tool or the API answered it with.
func found(calls []Call, ids map[string]string) map[string][]string {
	all := map[string][]string{}
	for _, c := range calls {
		var args struct{ Q, Subject string }
		_ = json.Unmarshal(c.Arguments, &args)
		words := args.Q
		if c.Tool == "wait_for_message" {
			words = args.Subject
		} else if _, query, ok := strings.Cut(c.Tool, "?"); ok {
			v, _ := url.ParseQuery(query)
			words = v.Get("q")
		}
		if words == "" {
			continue
		}
		var result any
		_ = json.Unmarshal(c.Result, &result)
		lines := strings.Split(leaves(unwrapped(result)), "\n")
		for name, id := range ids {
			if slices.Contains(lines, id) && !slices.Contains(all[words], name) {
				all[words] = append(all[words], name)
			}
		}
	}
	return all
}

// unwrapped answers what a tool gave inside the result of its call: the
// value its text holds, or the text.
func unwrapped(result any) any {
	got, _ := result.(map[string]any)
	content, _ := got["content"].([]any)
	if len(content) == 0 {
		return result
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	var inside any
	if json.Unmarshal([]byte(text), &inside) != nil {
		return text
	}
	return inside
}

// leaves answers every text of a value, a line each.
func leaves(v any) string {
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				walk(v[k])
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		case string:
			b.WriteString(v + "\n")
		}
	}
	if text, ok := v.(string); ok {
		return text
	}
	walk(v)
	return b.String()
}
