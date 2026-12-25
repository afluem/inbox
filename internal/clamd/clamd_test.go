package clamd

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/clamd/clamdtest"
)

func TestScan(t *testing.T) {
	long := strings.Repeat("a line of a mail\r\n", 10000)
	for name, tc := range map[string]struct{ mail, reply, found, problem string }{
		"clean":          {"hello", "stream: OK", "", ""},
		"a long one":     {long, "stream: OK", "", ""},
		"an empty one":   {"", "stream: OK", "", ""},
		"a hit":          {"hello", "stream: Eicar-Test-Signature FOUND", "Eicar-Test-Signature", ""},
		"too large":      {"hello", "INSTREAM size limit exceeded. ERROR", "", "size limit exceeded"},
		"another answer": {"hello", "stream: maybe", "", "maybe"},
	} {
		got := make(chan string, 1)
		addr, stop, err := clamdtest.Start(t.Context(), func(mail string) string { got <- mail; return tc.reply })
		if err != nil {
			t.Fatal(err)
		}
		found, err := Scanner{addr}.Scan(t.Context(), strings.NewReader(tc.mail))
		if found != tc.found || (err == nil) != (tc.problem == "") || (err != nil && !strings.Contains(err.Error(), tc.problem)) {
			t.Errorf("%s: %q, %v", name, found, err)
		}
		if mail := <-got; mail != tc.mail {
			t.Errorf("%s: it got %d bytes", name, len(mail))
		}
		stop()
	}
}

func TestScanWithoutAnAnswer(t *testing.T) {
	dir, err := os.MkdirTemp("", "clamd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := new(net.ListenConfig).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for silent := false; ; silent = true {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			if !silent {
				_, _ = io.ReadFull(c, make([]byte, len("zINSTREAM\x00")+4+len("hello")+4))
				_ = c.Close()
			}
		}
	}()
	if _, err := (Scanner{path}).Scan(t.Context(), strings.NewReader("hello")); err == nil || err.Error() != "the scanner gave no answer" {
		t.Errorf("one that hangs up: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := (Scanner{path}).Scan(ctx, strings.NewReader("hello")); err == nil || err.Error() != "the scanner did not answer in time" {
		t.Errorf("one that is silent: %v", err)
	}
}

func TestScanAsksNobodyOutside(t *testing.T) {
	for addr, want := range map[string]string{
		"203.0.113.9:3310":    "is not private",
		"/nowhere/clamd.sock": "could not be reached",
	} {
		if _, err := (Scanner{addr}).Scan(t.Context(), strings.NewReader("hello")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", addr, err)
		}
	}
	for ip, want := range map[string]bool{"127.0.0.1": true, "::1": true, "172.18.0.3": true, "fd12::3": true, "203.0.113.9": false, "169.254.169.254": false, "::ffff:10.0.0.1": true} {
		if Private(netip.MustParseAddr(ip)) != want {
			t.Errorf("%s: %v", ip, !want)
		}
	}
}
