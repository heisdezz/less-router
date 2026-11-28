// Package sqlite provides an optional durable SQLite-backed PersistentCacheStore
// for less-router/core's MemoryCache using modernc.org/sqlite (pure Go, no CGO)
// or any caller-supplied *sql.DB.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	_ "modernc.org/sqlite"

	"less-router/core"
)

const defaultTable = "less_router_cache"

var validIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type options struct {
	table string
}

// Option configures a SQLite cache Store.
type Option func(*options)

// WithTable sets the SQLite table name used for cached records.
func WithTable(name string) Option {
	return func(o *options) {
		if name != "" {
			o.table = name
		}
	}
}

// Store implements core.PersistentCacheStore backed by SQLite.
type Store struct {
	db      *sql.DB
	table   string
	ownedDB bool
}

var _ core.PersistentCacheStore = (*Store)(nil)

// Open opens (or creates) a SQLite database at path (including ":memory:") and
// ensures the cache table exists.
func Open(path string, opts ...Option) (*Store, error) {
	if path == "" {
		return nil, errors.New("less-router/cache/sqlite: empty database path")
	}
	cfg := options{table: defaultTable}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !validIdent.MatchString(cfg.table) {
		return nil, fmt.Errorf("less-router/cache/sqlite: invalid table name %q", cfg.table)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("less-router/cache/sqlite: open %q: %w", path, err)
	}
	// SQLite handles concurrent writers cleanly with a single connection pool
	// and WAL/busy_timeout pragmas.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("less-router/cache/sqlite: pragmas: %w", err)
	}
	s, err := newStore(db, cfg.table, true)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// New wraps an existing *sql.DB without taking ownership of its lifecycle
// (Close becomes a no-op). The database must support SQLite positional "?"
// placeholders and UPSERT syntax.
func New(db *sql.DB, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("less-router/cache/sqlite: nil *sql.DB")
	}
	cfg := options{table: defaultTable}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if !validIdent.MatchString(cfg.table) {
		return nil, fmt.Errorf("less-router/cache/sqlite: invalid table name %q", cfg.table)
	}
	return newStore(db, cfg.table, false)
}

func newStore(db *sql.DB, table string, owned bool) (*Store, error) {
	schema := fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS %s (
	cache_key  TEXT PRIMARY KEY,
	route_id   TEXT NOT NULL,
	payload    BLOB NOT NULL,
	stored_at  INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_%s_route_id ON %s (route_id);
`, table, table, table)
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("less-router/cache/sqlite: init schema: %w", err)
	}
	return &Store{db: db, table: table, ownedDB: owned}, nil
}

// Get retrieves a cached record by key.
func (s *Store) Get(ctx context.Context, key string) (core.CacheRecord, bool, error) {
	q := fmt.Sprintf(`SELECT route_id, payload, stored_at, expires_at FROM %s WHERE cache_key = ?`, s.table)
	var routeID string
	var payload []byte
	var storedNano, expiresNano int64
	err := s.db.QueryRowContext(ctx, q, key).Scan(&routeID, &payload, &storedNano, &expiresNano)
	if errors.Is(err, sql.ErrNoRows) {
		return core.CacheRecord{}, false, nil
	}
	if err != nil {
		return core.CacheRecord{}, false, err
	}
	var expiresAt time.Time
	if expiresNano != 0 {
		expiresAt = time.Unix(0, expiresNano).UTC()
	}
	return core.CacheRecord{
		RouteID:   routeID,
		Key:       key,
		Payload:   payload,
		StoredAt:  time.Unix(0, storedNano).UTC(),
		ExpiresAt: expiresAt,
	}, true, nil
}

// Set persists a cached record.
func (s *Store) Set(ctx context.Context, rec core.CacheRecord) error {
	var expires int64
	if !rec.ExpiresAt.IsZero() {
		expires = rec.ExpiresAt.UTC().UnixNano()
	}
	q := fmt.Sprintf(`
INSERT INTO %s (cache_key, route_id, payload, stored_at, expires_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(cache_key) DO UPDATE SET
	route_id   = excluded.route_id,
	payload    = excluded.payload,
	stored_at  = excluded.stored_at,
	expires_at = excluded.expires_at
`, s.table)
	_, err := s.db.ExecContext(ctx, q, rec.Key, rec.RouteID, rec.Payload, rec.StoredAt.UTC().UnixNano(), expires)
	return err
}

// Delete removes a single cached record by key.
func (s *Store) Delete(ctx context.Context, key string) error {
	q := fmt.Sprintf(`DELETE FROM %s WHERE cache_key = ?`, s.table)
	_, err := s.db.ExecContext(ctx, q, key)
	return err
}

// DeleteByRoute removes all cached records belonging to routeID.
func (s *Store) DeleteByRoute(ctx context.Context, routeID string) error {
	q := fmt.Sprintf(`DELETE FROM %s WHERE route_id = ?`, s.table)
	_, err := s.db.ExecContext(ctx, q, routeID)
	return err
}

// Clear removes all cached records.
func (s *Store) Clear(ctx context.Context) error {
	q := fmt.Sprintf(`DELETE FROM %s`, s.table)
	_, err := s.db.ExecContext(ctx, q)
	return err
}

// Close closes the SQLite database if it was opened by Open.
func (s *Store) Close() error {
	if s == nil || !s.ownedDB || s.db == nil {
		return nil
	}
	return s.db.Close()
}
