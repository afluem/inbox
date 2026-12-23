// Package blob keeps raw messages as compressed files.
package blob

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Dir is the directory that holds the messages.
type Dir struct{ root string }

// Open prepares the directory at root.
func Open(root string) (Dir, error) {
	d := Dir{root}
	if err := os.MkdirAll(d.temporary(), 0o700); err != nil {
		return d, fmt.Errorf("blob: %w", err)
	}
	return d, nil
}

// Sweep removes what an interrupted process left behind. Only the process
// that writes messages may call it, before it starts.
func (d Dir) Sweep() error {
	left, err := os.ReadDir(d.temporary())
	if err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	for _, f := range left {
		if err := os.Remove(filepath.Join(d.temporary(), f.Name())); err != nil {
			return fmt.Errorf("blob: %w", err)
		}
	}
	return nil
}

func (d Dir) temporary() string { return filepath.Join(d.root, "tmp") }

func (d Dir) path(id string) string {
	return filepath.Join(d.root, id[max(len(id)-2, 0):], id+".eml.gz")
}

// Spool copies r to a temporary file and answers it at its start. Close
// removes it.
func (d Dir) Spool(r io.Reader) (*Spooled, error) {
	f, err := os.CreateTemp(d.temporary(), "spool-*")
	if err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	s := &Spooled{f}
	if _, err := io.Copy(f, r); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

// Spooled is a temporary file.
type Spooled struct{ *os.File }

// Close closes and removes the file.
func (s *Spooled) Close() error { return errors.Join(s.File.Close(), os.Remove(s.Name())) }

var writers = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

// Put stores a message. When it returns nil, the message is on disk.
func (d Dir) Put(id string, r io.Reader) (err error) {
	f, err := os.CreateTemp(d.temporary(), "put-*")
	if err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(fmt.Errorf("blob: %w", err), f.Close(), os.Remove(f.Name()))
		}
	}()
	z, _ := writers.Get().(*gzip.Writer)
	defer writers.Put(z)
	z.Reset(f)
	if _, err = io.Copy(z, r); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	path := d.path(id)
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	if serr := syncDir(filepath.Dir(path)); serr != nil {
		return errors.Join(fmt.Errorf("blob: %w", serr), f.Close())
	}
	return f.Close()
}

func syncDir(path string) error {
	f, err := os.Open(path) //nolint:gosec // G304: a directory this package made
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// Get opens a stored message.
func (d Dir) Get(id string) (io.ReadCloser, error) {
	f, err := os.Open(d.path(id))
	if err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("blob: %w", err), f.Close())
	}
	return file{z, f}, nil
}

type file struct {
	*gzip.Reader
	f *os.File
}

func (f file) Close() error { return errors.Join(f.Reader.Close(), f.f.Close()) }

// Remove deletes a stored message; one that does not exist is no error.
func (d Dir) Remove(id string) error {
	if err := os.Remove(d.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("blob: %w", err)
	}
	return nil
}
