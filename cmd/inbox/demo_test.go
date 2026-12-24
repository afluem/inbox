package main

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDemo(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	addr, err := free(t.Context(), "0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- demo(ctx, []string{"INBOX_HTTP_ADDR=" + addr, "INBOX_DATA_DIR=/nowhere"}, []string{"pilot"})
	}()
	login := func() int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/v1/login", strings.NewReader(`{"email":"demo@example.com","password":"`+samplePassword+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	status := 0
	for start := time.Now(); status == 0; time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("the demo ended: %v", err)
		default:
		}
		if time.Since(start) > time.Minute {
			t.Fatal("the demo does not answer")
		}
		status = login()
	}
	if status != http.StatusNoContent {
		t.Errorf("the login answers %d", status)
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the demo does not stop")
	}
	if left, err := filepath.Glob(filepath.Join(temp, "inbox-demo-*")); err != nil || len(left) > 0 {
		t.Errorf("the demo leaves %v, %v", left, err)
	}
}

func TestDemoRefuses(t *testing.T) {
	if err := demo(t.Context(), nil, []string{"nothing"}); err == nil || !strings.Contains(err.Error(), "nothing") {
		t.Errorf("a use case that does not exist: %v", err)
	}
}

func TestPrivate(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:8080": true, "[::1]:8080": true, "localhost:8080": true, ":8080": false, "0.0.0.0:8080": false, "192.0.2.1:8080": false, "8080": false} {
		if got := private(addr); got != want {
			t.Errorf("private(%q) = %v", addr, got)
		}
	}
}

func TestFree(t *testing.T) {
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, taken, _ := net.SplitHostPort(l.Addr().String())
	got, err := free(t.Context(), taken)
	if err != nil {
		t.Fatal(err)
	}
	if _, port, _ := net.SplitHostPort(got); port == taken || port == "0" {
		t.Errorf("while a program has port %s it answers %s", taken, got)
	}
}
