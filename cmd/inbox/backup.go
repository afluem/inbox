package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/afluem/inbox/internal/config"
)

// backup writes the data directory to a compressed archive while the
// instance runs. The database goes in as a snapshot taken before the mail
// is read, so every message it names is there.
func backup(ctx context.Context, cfg config.Config, path string) (err error) {
	service, closeDB, err := open(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeDB()) }()
	dir, err := os.MkdirTemp(cfg.DataDir, "backup-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	snapshot := filepath.Join(dir, "inbox.db")
	if _, err := service.DB.Read().ExecContext(ctx, "VACUUM INTO ?", snapshot); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: the operator names the file
	if err != nil {
		return err
	}
	z := gzip.NewWriter(f)
	t := tar.NewWriter(z)
	err = errors.Join(archive(t, cfg.DataDir, snapshot), t.Close(), z.Close(), f.Sync(), f.Close())
	if err != nil {
		return errors.Join(err, os.Remove(path)) //nolint:gosec // G703: the operator names the file
	}
	fmt.Fprintln(os.Stderr, "Wrote "+path+". It holds every message and the key of the instance: keep it private.")
	return nil
}

func archive(t *tar.Writer, root, snapshot string) error {
	if err := addFile(t, snapshot, "inbox.db"); err != nil {
		return err
	}
	for _, part := range []string{"secret.key", "certificates", "messages"} {
		err := filepath.WalkDir(filepath.Join(root, part), func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if d.IsDir() {
				if name == filepath.Join("messages", "tmp") {
					return filepath.SkipDir
				}
				return nil
			}
			return addFile(t, path, filepath.ToSlash(name))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func addFile(t *tar.Writer, path, name string) error {
	f, err := os.Open(path) //nolint:gosec // G304: a file of the data directory
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(t, f)
	return err
}
