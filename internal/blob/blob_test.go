package blob

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func open(t *testing.T) Dir {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "messages"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func temporaries(t *testing.T, d Dir) int {
	t.Helper()
	left, err := os.ReadDir(d.temporary())
	if err != nil {
		t.Fatal(err)
	}
	return len(left)
}

func TestPutGetRemove(t *testing.T) {
	d := open(t)
	want := strings.Repeat("Subject: hello\r\n", 5000)
	if err := d.Put("msg_01ab", strings.NewReader(want)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(d.root, "ab", "msg_01ab.eml.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 || info.Size() >= int64(len(want))/10 {
		t.Errorf("stored with mode %v and %d bytes", info.Mode(), info.Size())
	}
	r, err := d.Get("msg_01ab")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err = errors.Join(err, r.Close()); err != nil || string(got) != want {
		t.Errorf("read %d bytes, %v; want %d", len(got), err, len(want))
	}
	if err := errors.Join(d.Remove("msg_01ab"), d.Remove("msg_01ab")); err != nil {
		t.Errorf("removing twice: %v", err)
	}
	if _, err := d.Get("msg_01ab"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("reading a removed message: %v", err)
	}
	if n := temporaries(t, d); n != 0 {
		t.Errorf("%d temporary files left", n)
	}
}

func TestInterruptedPutLeavesNothing(t *testing.T) {
	d := open(t)
	broken := errors.New("connection lost")
	if err := d.Put("msg_01ab", io.MultiReader(strings.NewReader("half"), iotest.ErrReader(broken))); !errors.Is(err, broken) {
		t.Errorf("got %v, want %v", err, broken)
	}
	if _, err := d.Get("msg_01ab"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("half a message is there: %v", err)
	}
	if _, err := d.Spool(iotest.ErrReader(broken)); !errors.Is(err, broken) {
		t.Errorf("got %v, want %v", err, broken)
	}
	if n := temporaries(t, d); n != 0 {
		t.Errorf("%d temporary files left", n)
	}
}

func TestSpoolAndSweep(t *testing.T) {
	d := open(t)
	s, err := d.Spool(strings.NewReader("message"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(s); err != nil || string(got) != "message" {
		t.Errorf("read %q, %v", got, err)
	}
	if err := s.Close(); err != nil || temporaries(t, d) != 0 {
		t.Errorf("close: %v, %d left", err, temporaries(t, d))
	}
	if _, err := d.Spool(strings.NewReader("left by a crash")); err != nil {
		t.Fatal(err)
	}
	if err := d.Sweep(); err != nil || temporaries(t, d) != 0 {
		t.Errorf("sweep: %v, %d left", err, temporaries(t, d))
	}
}
