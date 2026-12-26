package webhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"

func TestAsk(t *testing.T) {
	for name, tc := range map[string]struct {
		status        int
		says, problem string
	}{
		"an answer":            {200, `{"action":"hold"}`, ""},
		"a failure":            {500, "oops", "the endpoint answered 500"},
		"another place":        {302, "", "the endpoint answered 302"},
		"an answer of no size": {200, strings.Repeat("a", longestAnswer+1), "the answer is too long"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			at, _ := strconv.ParseInt(r.Header.Get("webhook-timestamp"), 10, 64)
			if want, _ := Sign(secret, "msg_1", at, body); r.Header.Get("webhook-signature") != want || string(body) != "{}" {
				t.Errorf("%s: got %v %s", name, r.Header, body)
			}
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.says)
		}))
		said, err := Ask(Client(true), time.Now)(t.Context(), srv.URL, secret, "msg_1", []byte("{}"))
		srv.Close()
		if tc.problem == "" && (err != nil || string(said) != tc.says) || tc.problem != "" && (err == nil || err.Error() != tc.problem) {
			t.Errorf("%s: %s, %v", name, said, err)
		}
	}
}

func TestAskWaitsNoLonger(t *testing.T) {
	end := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-end }))
	defer srv.Close()
	defer close(end)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := Ask(Client(true), time.Now)(ctx, srv.URL, secret, "msg_1", []byte("{}")); err == nil || err.Error() != "the endpoint did not answer in time" {
		t.Errorf("a slow one: %v", err)
	}
	if _, err := Ask(Client(false), time.Now)(t.Context(), srv.URL, secret, "msg_1", []byte("{}")); err == nil || !strings.Contains(err.Error(), "is private") {
		t.Errorf("a private one: %v", err)
	}
}
