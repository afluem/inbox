package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/afluem/inbox/internal/config"
)

const password = "correct horse battery"

func settings(t *testing.T, dir string) config.Config {
	t.Helper()
	cfg, err := config.Load([]string{"INBOX_DATA_DIR=" + dir, "INBOX_HTTP_ADDR=127.0.0.1:0", "INBOX_SMTP_ADDR=127.0.0.1:0", "INBOX_SETUP_CODE=0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func extract(t *testing.T, path, dir string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsLocal(h.Name) || h.Mode != 0o600 {
			t.Fatalf("the archive has %q with mode %o", h.Name, h.Mode)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(dir, filepath.FromSlash(h.Name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(to), 0o700), os.WriteFile(to, b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBackupRestores(t *testing.T) {
	ctx, log := t.Context(), slog.New(slog.DiscardHandler)
	cfg := settings(t, filepath.Join(t.TempDir(), "data"))
	s, closeDB, err := open(ctx, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB() //nolint:errcheck // the test ends here
	if _, err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	session, err := s.Setup(ctx, cfg.SetupCode, "ana@example.com", password)
	if err != nil {
		t.Fatal(err)
	}
	person, err := s.BySession(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateInbox(ctx, person, "support", ""); err != nil {
		t.Fatal(err)
	}
	sent, err := s.SendTest(ctx, person, "support@localhost")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "other.txt"), []byte("not of the instance"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(cfg.DataDir, "inbox.tar.gz")
	if err := backup(ctx, cfg, to); err != nil {
		t.Fatal(err)
	}
	if err := backup(ctx, cfg, to); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second backup to the same file: %v", err)
	}
	if info, err := os.Stat(to); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the backup has %v, %v", info, err)
	}
	if left, _ := filepath.Glob(filepath.Join(cfg.DataDir, "backup-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}

	restored := settings(t, filepath.Join(t.TempDir(), "restored"))
	extract(t, to, restored.DataDir)
	for _, name := range []string{"inbox.tar.gz", "other.txt"} {
		if _, err := os.Stat(filepath.Join(restored.DataDir, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the backup has %s", name)
		}
	}
	r, closeRestored, err := open(ctx, restored, log)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRestored() //nolint:errcheck // the test ends here
	got, err := r.Get(ctx, person, sent.ID)
	if err != nil || got.Subject != sent.Subject {
		t.Errorf("the restored message is %q, %v; want %q", got.Subject, err, sent.Subject)
	}
	raw, err := r.Blobs.Get(sent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Error(err)
	}
	if _, err := r.Login(ctx, "ana@example.com", password); err != nil {
		t.Errorf("log in after restoring: %v", err)
	}
	before, err := secretKey(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if after, err := secretKey(restored); err != nil || string(after) != string(before) {
		t.Errorf("the key of the instance changed: %v", err)
	}
}

func TestServeStopsAsItStarts(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	cfg := settings(t, filepath.Join(t.TempDir(), "data"))
	s, closeDB, err := open(t.Context(), cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB() //nolint:errcheck // the test ends here
	for range 100 {
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- listen(ctx, cfg, s, http.NotFoundHandler(), log, stop) }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the instance hangs")
		}
	}
}

func TestServeStops(t *testing.T) {
	cfg := settings(t, filepath.Join(t.TempDir(), "data"))
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // a free port
	if err != nil {
		t.Fatal(err)
	}
	cfg.HTTPAddr = l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg) }()
	for start := time.Now(); healthcheck(t.Context(), cfg) != nil; time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("the instance does not answer")
		}
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the instance does not stop")
	}
	if err := healthcheck(t.Context(), cfg); err == nil {
		t.Error("a stopped instance is healthy")
	}
}

func TestServeSaysWhichAddressIsTaken(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // a taken port
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken := l.Addr().String()
	for name, set := range map[string]func(*config.Config){
		"mail": func(c *config.Config) { c.SMTPAddr = taken },
		"web":  func(c *config.Config) { c.HTTPAddr = taken },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := settings(t, filepath.Join(t.TempDir(), "data"))
			set(&cfg)
			done := make(chan error, 1)
			go func() { done <- serve(t.Context(), cfg) }()
			select {
			case err := <-done:
				setting := map[string]string{"mail": "INBOX_SMTP_ADDR", "web": "INBOX_HTTP_ADDR"}[name]
				if want := taken + " is in use by another program; set " + setting + " to another address"; err == nil || err.Error() != want {
					t.Errorf("got %v, want %s", err, want)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the instance hangs")
			}
		})
	}
}

func TestRunRefuses(t *testing.T) {
	for args, want := range map[string]string{
		"backup":         "backup takes a file: inbox backup FILE",
		"reset-password": "reset-password takes the email address of an account: inbox reset-password EMAIL",
		"version now":    "version takes no arguments: inbox version",
		"remove":         "no such command: remove; inbox help lists them",
	} {
		if err := run(strings.Fields(args)); err == nil || err.Error() != want {
			t.Errorf("inbox %s answers %v, want %s", args, err, want)
		}
	}
}

func TestRunHelps(t *testing.T) {
	for _, args := range []string{"help", "-h", "--help", "demo --help", "demo -h", "serve help", "backup --help", "-v", "--version", "version"} {
		if err := run(strings.Fields(args)); err != nil {
			t.Errorf("inbox %s: %v", args, err)
		}
	}
	for _, want := range []string{"inbox demo [USE CASE ...]", "use cases: assistant, finance,", "; all when none is named", "inbox backup FILE", "https://github.com/afluem/inbox/blob/main/docs/configuration.md lists the others."} {
		if !strings.Contains(usage(), want) {
			t.Errorf("the usage has no %q:\n%s", want, usage())
		}
	}
}

func TestHealthcheckSaysThatNothingAnswers(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // a port that nothing has afterwards
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	cfg := settings(t, t.TempDir())
	cfg.HTTPAddr = "127.0.0.1:" + port
	if err := healthcheck(t.Context(), cfg); err == nil || err.Error() != "nothing answers at localhost:"+port+"; is the instance running with the same INBOX_HTTP_ADDR?" {
		t.Errorf("got %v", err)
	}
}
