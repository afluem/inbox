package run

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/mail"
	"github.com/afluem/inbox/internal/scenario"
)

func TestCommand(t *testing.T) {
	task := Task{Instruction: "Do 'this'\nand \"that\"", URL: "http://127.0.0.1:1/x/mcp"}
	got, err := Command(`cat; echo; echo "$SCENARIO_MCP_URL"; cat "$SCENARIO_MCP_CONFIG"; echo noise >&2`).Do(t.Context(), task)
	if err != nil || got != task.Instruction+"\n"+task.URL+"\n"+`{"mcpServers":{"inbox":{"type":"http","url":"http://127.0.0.1:1/x/mcp"}}}` {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Command("echo no key >&2; exit 4").Do(t.Context(), task); err == nil || !strings.Contains(err.Error(), "exit code 4: no key") {
		t.Errorf("a command that fails: %v", err)
	}
	left := filepath.Join(t.TempDir(), "left")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err = Command("(sleep 2; touch "+left+") & echo thinking; wait").Do(ctx, task)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 1500*time.Millisecond {
		t.Errorf("a slow command: %v after %s", err, time.Since(began))
	}
	time.Sleep(2200*time.Millisecond - time.Since(began))
	if _, err := os.Stat(left); err == nil {
		t.Error("what the command started went on after its time")
	}
}

func TestRecorder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("Origin") != "" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "refused") {
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32602}}`)
			return
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
	}))
	defer server.Close()
	rec, err := record(t.Context(), server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	post := func(url, body string) int {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer mine")
		r.Header.Set("Origin", "http://elsewhere.test")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if got := post(strings.TrimSuffix(rec.URL, "mcp"), "{}"); got != http.StatusNotFound {
		t.Errorf("another path: %d", got)
	}
	if got := post(rec.URL, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); got != http.StatusOK {
		t.Errorf("tools/list: %d", got)
	}
	select {
	case <-rec.First:
		t.Error("listing the tools counts as the first call")
	default:
	}
	post(rec.URL, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_inboxes","arguments":{"q":"a"}}}`)
	<-rec.First
	post(rec.URL, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"refused"}}`)
	calls := rec.stop()
	if len(calls) != 2 || calls[0].Tool != "list_inboxes" || string(calls[0].Arguments) != `{"q":"a"}` || string(calls[0].Result) != `{"content":[]}` || !strings.Contains(string(calls[1].Result), "-32602") {
		t.Errorf("calls: %+v", calls)
	}
}

func TestCompose(t *testing.T) {
	m := scenario.Mail{Subject: "Packing list, março", Text: "First\nline", Attachment: &scenario.Attachment{Name: "list.txt", Text: "Pallet 4\n"}}
	m.Sender.Name, m.Sender.Address = "Vale, Office", "a@valeoffice.test"
	for _, with := range []bool{true, false} {
		if !with {
			m.Attachment = nil
		}
		got, err := mail.Parse(strings.NewReader(string(compose(m))))
		if err != nil || got.From.Name != "Vale, Office" || got.Subject != m.Subject || !strings.Contains(got.Text, "First\nline") || (len(got.Attachments) == 1) != with {
			t.Errorf("attachment %t: %+v, %v", with, got, err)
		}
	}
}
