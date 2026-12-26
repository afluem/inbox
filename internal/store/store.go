// Package store keeps the instance in one SQLite file: every query the
// other packages run is here.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed" // schema.sql and the migrations after it
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"modernc.org/sqlite"

	"github.com/afluem/inbox/internal/names"
)

// The migrations write names as names.Key does, so that a sender from before
// an upgrade is known by the same name as one from after it.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("name_key", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		name, _ := args[0].(string)
		return names.Key(name), nil
	})
}

//go:embed schema.sql
var schema string

//go:embed relay_ids.sql
var relayIDs string

//go:embed webhook_stops.sql
var webhookStops string

//go:embed history.sql
var history string

//go:embed control.sql
var control string

//go:embed masks.sql
var masks string

//go:embed people.sql
var people string

//go:embed person_notices.sql
var personNotices string

//go:embed passkeys.sql
var passkeys string

//go:embed approvals.sql
var approvals string

//go:embed secrets.sql
var secrets string

//go:embed transport.sql
var transport string

//go:embed outgoing.sql
var outgoing string

//go:embed incoming.sql
var incoming string

//go:embed returns_access.sql
var returnsAccess string

//go:embed first_steps.sql
var firstSteps string

//go:embed webhook_tries.sql
var webhookTries string

var migrations = []string{schema, relayIDs, webhookStops, history, control, masks, people, passkeys, personNotices, approvals, secrets, transport, outgoing, incoming, returnsAccess, firstSteps, webhookTries}

// ErrNotFound means no row matches.
var ErrNotFound = errors.New("store: not found")

// Q runs queries: the read pool or a write transaction.
type Q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB is the database: one connection writes, several read.
type DB struct {
	w, r *sql.DB
}

// Open opens the database at path, creating it, readable only by its
// owner, and brings its schema up to date.
func Open(ctx context.Context, path string) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the operator names the data directory
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	q := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"journal_mode(WAL)", "synchronous(FULL)", "busy_timeout(5000)", "foreign_keys(1)", "secure_delete(1)", "journal_size_limit(67108864)",
	}}
	dsn := (&url.URL{Scheme: "file", OmitHost: true, Path: filepath.ToSlash(abs), RawQuery: q.Encode()}).String()
	d := &DB{}
	if d.w, err = sql.Open("sqlite", dsn); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	d.w.SetMaxOpenConns(1)
	if err := d.migrate(ctx); err != nil {
		return nil, errors.Join(err, d.w.Close())
	}
	if d.r, err = sql.Open("sqlite", dsn); err != nil {
		return nil, errors.Join(fmt.Errorf("store: %w", err), d.w.Close())
	}
	d.r.SetMaxOpenConns(4)
	return d, nil
}

// Close closes the database.
func (d *DB) Close() error { return errors.Join(d.r.Close(), d.w.Close()) }

// Read runs queries outside a transaction.
func (d *DB) Read() Q { return d.r }

// Write runs fn in a transaction that commits when fn returns nil.
func (d *DB) Write(ctx context.Context, fn func(Q) error) error {
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}

func (d *DB) migrate(ctx context.Context) error {
	var version int
	if err := d.w.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("store: read the schema version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("store: the database has schema %d and this version knows %d; run the version that wrote it, or a newer one", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		err := d.Write(ctx, func(q Q) error {
			if _, err := q.ExecContext(ctx, migrations[i]); err != nil {
				return err
			}
			_, err := q.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
	}
	return nil
}

type scanner interface{ Scan(dest ...any) error }

func all[T any](ctx context.Context, q Q, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return out, nil
}

func one[T any](ctx context.Context, q Q, scan func(scanner) (T, error), query string, args ...any) (T, error) {
	v, err := scan(q.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, fmt.Errorf("store: %w", err)
	}
	return v, nil
}

func value[T any](s scanner) (T, error) {
	var v T
	err := s.Scan(&v)
	return v, err
}

func exec(ctx context.Context, q Q, query string, args ...any) (int64, error) {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}
	return n, nil
}

func must(ctx context.Context, q Q, query string, args ...any) error {
	n, err := exec(ctx, q, query, args...)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// asJSON stores a value as JSON text in a column.
type asJSON[T any] struct{ v *T }

func (j asJSON[T]) Scan(src any) error {
	s, ok := src.(string)
	if !ok {
		return fmt.Errorf("a JSON column holds %T", src)
	}
	return json.Unmarshal([]byte(s), j.v)
}

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("store: " + err.Error())
	}
	return string(b)
}
