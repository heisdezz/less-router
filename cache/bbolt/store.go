// Package bbolt provides an optional durable bbolt-backed PersistentCacheStore
// for less-router/core's MemoryCache.
package bbolt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	bolt "go.etcd.io/bbolt"

	"less-router/core"
)

const defaultBucket = "less_router_cache"

type options struct {
	bucket   string
	boltOpts *bolt.Options
}

// Option configures a bbolt cache Store.
type Option func(*options)

// WithBucket sets the bbolt bucket name used for cached records.
func WithBucket(name string) Option {
	return func(o *options) {
		if name != "" {
			o.bucket = name
		}
	}
}

// WithBoltOptions sets the bbolt.Options passed to bbolt.Open.
func WithBoltOptions(bo *bolt.Options) Option {
	return func(o *options) {
		o.boltOpts = bo
	}
}

type storedRecord struct {
	RouteID   string `json:"route_id"`
	Key       string `json:"key"`
	Payload   []byte `json:"payload"`
	StoredAt  int64  `json:"stored_at"`
	ExpiresAt int64  `json:"expires_at"`
}

// Store implements core.PersistentCacheStore on top of go.etcd.io/bbolt.
type Store struct {
	db      *bolt.DB
	bucket  []byte
	ownedDB bool
}

var _ core.PersistentCacheStore = (*Store)(nil)

// Open opens (or creates) a bbolt database at path and initializes the cache bucket.
func Open(path string, opts ...Option) (*Store, error) {
	if path == "" {
		return nil, errors.New("less-router/cache/bbolt: empty database path")
	}
	cfg := options{bucket: defaultBucket, boltOpts: &bolt.Options{Timeout: 2 * time.Second}}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	db, err := bolt.Open(path, 0o600, cfg.boltOpts)
	if err != nil {
		return nil, fmt.Errorf("less-router/cache/bbolt: open %q: %w", path, err)
	}
	s, err := newStore(db, cfg.bucket, true)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// New wraps an existing *bbolt.DB without taking ownership of its lifecycle
// (Close becomes a no-op).
func New(db *bolt.DB, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("less-router/cache/bbolt: nil *bbolt.DB")
	}
	cfg := options{bucket: defaultBucket}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return newStore(db, cfg.bucket, false)
}

func newStore(db *bolt.DB, bucket string, owned bool) (*Store, error) {
	b := []byte(bucket)
	if err := db.Update(func(tx *bolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists(b)
		return err
	}); err != nil {
		return nil, fmt.Errorf("less-router/cache/bbolt: init bucket %q: %w", bucket, err)
	}
	return &Store{db: db, bucket: b, ownedDB: owned}, nil
}

// Get retrieves a cached record by key.
func (s *Store) Get(ctx context.Context, key string) (core.CacheRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return core.CacheRecord{}, false, err
	}
	var out core.CacheRecord
	var found bool
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return nil
		}
		raw := b.Get([]byte(key))
		if raw == nil {
			return nil
		}
		var rec storedRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		var expiresAt time.Time
		if rec.ExpiresAt != 0 {
			expiresAt = time.Unix(0, rec.ExpiresAt).UTC()
		}
		out = core.CacheRecord{
			RouteID:   rec.RouteID,
			Key:       rec.Key,
			Payload:   append([]byte(nil), rec.Payload...),
			StoredAt:  time.Unix(0, rec.StoredAt).UTC(),
			ExpiresAt: expiresAt,
		}
		found = true
		return nil
	})
	if err != nil {
		return core.CacheRecord{}, false, err
	}
	return out, found, nil
}

// Set persists a cached record.
func (s *Store) Set(ctx context.Context, rec core.CacheRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var expires int64
	if !rec.ExpiresAt.IsZero() {
		expires = rec.ExpiresAt.UTC().UnixNano()
	}
	raw, err := json.Marshal(storedRecord{
		RouteID:   rec.RouteID,
		Key:       rec.Key,
		Payload:   rec.Payload,
		StoredAt:  rec.StoredAt.UTC().UnixNano(),
		ExpiresAt: expires,
	})
	if err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(s.bucket)
		if err != nil {
			return err
		}
		return b.Put([]byte(rec.Key), raw)
	})
}

// Delete removes a single cached record by key.
func (s *Store) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return nil
		}
		return b.Delete([]byte(key))
	})
}

// DeleteByRoute removes all cached records belonging to routeID.
func (s *Store) DeleteByRoute(ctx context.Context, routeID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return nil
		}
		var toDelete [][]byte
		c := b.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			var rec storedRecord
			if err := json.Unmarshal(v, &rec); err == nil && rec.RouteID == routeID {
				toDelete = append(toDelete, append([]byte(nil), k...))
			}
		}
		for _, k := range toDelete {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
}

// Clear removes all cached records.
func (s *Store) Clear(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := tx.DeleteBucket(s.bucket); err != nil && !errors.Is(err, bolt.ErrBucketNotFound) {
			return err
		}
		_, err := tx.CreateBucketIfNotExists(s.bucket)
		return err
	})
}

// Close closes the bbolt database if it was opened by Open.
func (s *Store) Close() error {
	if s == nil || !s.ownedDB || s.db == nil {
		return nil
	}
	return s.db.Close()
}
