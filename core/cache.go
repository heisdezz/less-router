package core

import (
	"container/list"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Forever indicates that cached loader data does not become stale (for StaleTime)
// or expire by wall clock (for MaxAge) until explicitly invalidated or evicted.
const Forever time.Duration = -1

const (
	defaultCacheMaxEntries = 256
	defaultCacheMaxAge     = 5 * time.Minute
)

// CachePolicy configures freshness and retention for a route loader or as a
// router-wide default.
type CachePolicy struct {
	// StaleTime controls how long cached data is considered fresh. Fresh hits
	// resolve immediately without invoking the loader. Zero means cached entries
	// are immediately stale (SWR: serve cached data immediately while within
	// MaxAge and revalidate in the background). Negative (e.g. Forever) means
	// fresh until invalidated or expired.
	StaleTime time.Duration

	// MaxAge controls how long cached data is retained before expiring. Zero
	// defaults to 5 minutes (or StaleTime if StaleTime is larger). Negative
	// (e.g. Forever) disables wall-clock expiration.
	MaxAge time.Duration

	// Disabled opts a route out of router-level caching.
	Disabled bool
}

// LoaderOption configures optional behavior on a route loader, such as caching
// policy or custom persistence serialization.
type LoaderOption func(*loaderSpec)

// WithCachePolicy sets the full CachePolicy for a loader.
func WithCachePolicy(p CachePolicy) LoaderOption {
	return func(s *loaderSpec) {
		s.policyDisabled = p.Disabled
		s.hasStaleTime = true
		s.staleTime = p.StaleTime
		if p.MaxAge != 0 {
			s.hasMaxAge = true
			s.maxAge = p.MaxAge
		}
	}
}

// WithStaleTime sets how long a cached result for this loader stays fresh.
func WithStaleTime(d time.Duration) LoaderOption {
	return func(s *loaderSpec) {
		s.hasStaleTime = true
		s.staleTime = d
	}
}

// WithMaxAge sets how long a cached result for this loader is retained before
// expiring.
func WithMaxAge(d time.Duration) LoaderOption {
	return func(s *loaderSpec) {
		s.hasMaxAge = true
		s.maxAge = d
	}
}

// WithNoCache disables loader caching for this route even when the Router has
// a cache attached.
func WithNoCache() LoaderOption {
	return func(s *loaderSpec) {
		s.policyDisabled = true
	}
}

// WithCacheCodec overrides the default JSON serialization used when persisting
// this loader's result to a PersistentCacheStore.
func WithCacheCodec[R any](encode func(R) ([]byte, error), decode func([]byte) (R, error)) LoaderOption {
	return func(s *loaderSpec) {
		if encode != nil {
			s.encode = func(v any) ([]byte, error) {
				typed, ok := v.(R)
				if !ok {
					return nil, fmt.Errorf("less-router: cache encode for route %q got %T", s.route.id, v)
				}
				return encode(typed)
			}
		}
		if decode != nil {
			s.decode = func(raw []byte) (any, error) {
				return decode(raw)
			}
		}
	}
}

func defaultJSONEncode[R any](routeID string) func(any) ([]byte, error) {
	return func(v any) ([]byte, error) {
		typed, ok := v.(R)
		if !ok {
			return nil, fmt.Errorf("less-router: cache encode for route %q got %T", routeID, v)
		}
		return json.Marshal(typed)
	}
}

func defaultJSONDecode[R any]() func([]byte) (any, error) {
	return func(raw []byte) (any, error) {
		var out R
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// CacheRecord is the serialized entry stored by a PersistentCacheStore.
type CacheRecord struct {
	RouteID   string
	Key       string
	Payload   []byte
	StoredAt  time.Time
	ExpiresAt time.Time // zero means no expiry
}

// PersistentCacheStore is an optional durable L2 backend (such as bbolt or
// SQLite) paired with MemoryCache. All methods must be safe for concurrent use.
type PersistentCacheStore interface {
	Get(ctx context.Context, key string) (CacheRecord, bool, error)
	Set(ctx context.Context, rec CacheRecord) error
	Delete(ctx context.Context, key string) error
	DeleteByRoute(ctx context.Context, routeID string) error
	Clear(ctx context.Context) error
	Close() error
}

// CacheConfig configures a MemoryCache.
type CacheConfig struct {
	// MaxEntries caps the number of in-memory entries using LRU eviction.
	// Zero defaults to 256; negative disables the LRU cap.
	MaxEntries int

	// DefaultPolicy applies to cached routes without explicit per-route overrides.
	DefaultPolicy CachePolicy

	// CacheUnconfiguredRoutes caches loaders that do not pass explicit cache
	// options (defaults to true when nil). Set false to require per-route opt-in.
	CacheUnconfiguredRoutes *bool

	// Store is an optional durable L2 backend (e.g. cache/sqlite or cache/bbolt).
	Store PersistentCacheStore

	// Now overrides time.Now for deterministic tests.
	Now func() time.Time
}

type cacheHitKind uint8

const (
	cacheMiss cacheHitKind = iota
	cacheFresh
	cacheStale
)

type cacheEntry struct {
	key       string
	routeID   string
	data      any
	storedAt  time.Time
	expiresAt time.Time
	elem      *list.Element
}

type cacheLoadToken struct {
	routeEpoch uint64
	clearEpoch uint64
}

// MemoryCache is an in-memory LRU/TTL loader cache with optional SWR
// background revalidation and an optional PersistentCacheStore L2 backend.
type MemoryCache struct {
	cfg               CacheConfig
	maxEntries        int
	cacheUnconfigured bool
	nowFn             func() time.Time

	mu          sync.Mutex
	lru         *list.List
	byKey       map[string]*cacheEntry
	byRoute     map[string]map[string]struct{}
	routeEpochs map[string]uint64
	clearEpoch  uint64
	inflightSWR map[string]bool
}

// NewMemoryCache constructs a MemoryCache with the given configuration.
func NewMemoryCache(cfg CacheConfig) *MemoryCache {
	maxEntries := cfg.MaxEntries
	if maxEntries == 0 {
		maxEntries = defaultCacheMaxEntries
	}
	cacheUnconfigured := true
	if cfg.CacheUnconfiguredRoutes != nil {
		cacheUnconfigured = *cfg.CacheUnconfiguredRoutes
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &MemoryCache{
		cfg:               cfg,
		maxEntries:        maxEntries,
		cacheUnconfigured: cacheUnconfigured,
		nowFn:             nowFn,
		lru:               list.New(),
		byKey:             make(map[string]*cacheEntry),
		byRoute:           make(map[string]map[string]struct{}),
		routeEpochs:       make(map[string]uint64),
		inflightSWR:       make(map[string]bool),
	}
}

// Store returns the configured PersistentCacheStore, if any.
func (c *MemoryCache) Store() PersistentCacheStore {
	if c == nil {
		return nil
	}
	return c.cfg.Store
}

// Close closes the underlying PersistentCacheStore, if configured.
func (c *MemoryCache) Close() error {
	if c == nil || c.cfg.Store == nil {
		return nil
	}
	return c.cfg.Store.Close()
}

// Len returns the number of entries currently held in memory.
func (c *MemoryCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.byKey)
}

func (c *MemoryCache) resolvePolicy(spec *loaderSpec) (CachePolicy, bool) {
	if c == nil || spec == nil || spec.policyDisabled || c.cfg.DefaultPolicy.Disabled && !spec.hasStaleTime && !spec.hasMaxAge {
		return CachePolicy{}, false
	}
	hasPerRoute := spec.hasStaleTime || spec.hasMaxAge
	if !c.cacheUnconfigured && !hasPerRoute {
		return CachePolicy{}, false
	}
	p := c.cfg.DefaultPolicy
	if spec.hasStaleTime {
		p.StaleTime = spec.staleTime
	}
	if spec.hasMaxAge {
		p.MaxAge = spec.maxAge
	}
	if p.MaxAge == 0 {
		p.MaxAge = defaultCacheMaxAge
		if p.StaleTime > p.MaxAge {
			p.MaxAge = p.StaleTime
		}
	}
	return p, true
}

func (c *MemoryCache) beginLoad(routeID string) cacheLoadToken {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cacheLoadToken{
		routeEpoch: c.routeEpochs[routeID],
		clearEpoch: c.clearEpoch,
	}
}

func (c *MemoryCache) tokenValidLocked(routeID string, tok cacheLoadToken) bool {
	return c.clearEpoch == tok.clearEpoch && c.routeEpochs[routeID] == tok.routeEpoch
}

func (c *MemoryCache) isTokenValid(routeID string, tok cacheLoadToken) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokenValidLocked(routeID, tok)
}

func (c *MemoryCache) lookup(ctx context.Context, spec *loaderSpec, key string, policy CachePolicy) (any, cacheHitKind, cacheLoadToken) {
	now := c.nowFn()
	c.mu.Lock()
	tok := cacheLoadToken{
		routeEpoch: c.routeEpochs[spec.route.id],
		clearEpoch: c.clearEpoch,
	}
	if ent, ok := c.byKey[key]; ok {
		if c.isExpiredLocked(ent.storedAt, ent.expiresAt, policy, now) {
			c.deleteEntryLocked(ent)
		} else {
			c.lru.MoveToFront(ent.elem)
			data := ent.data
			kind := freshnessKind(ent.storedAt, policy, now)
			c.mu.Unlock()
			return data, kind, tok
		}
	}
	store := c.cfg.Store
	c.mu.Unlock()

	if store == nil || spec.decode == nil {
		return nil, cacheMiss, tok
	}

	rec, ok, err := store.Get(ctx, key)
	if err != nil || !ok {
		return nil, cacheMiss, tok
	}
	if (!rec.ExpiresAt.IsZero() && !now.Before(rec.ExpiresAt)) ||
		(policy.MaxAge > 0 && !now.Before(rec.StoredAt.Add(policy.MaxAge))) {
		_ = store.Delete(ctx, key)
		return nil, cacheMiss, tok
	}
	decoded, err := spec.decode(rec.Payload)
	if err != nil {
		_ = store.Delete(ctx, key)
		return nil, cacheMiss, tok
	}

	c.mu.Lock()
	if !c.tokenValidLocked(spec.route.id, tok) {
		c.mu.Unlock()
		return nil, cacheMiss, c.beginLoad(spec.route.id)
	}
	c.insertMemoryLocked(spec.route.id, key, decoded, rec.StoredAt, rec.ExpiresAt)
	kind := freshnessKind(rec.StoredAt, policy, now)
	c.mu.Unlock()
	return decoded, kind, tok
}

func freshnessKind(storedAt time.Time, policy CachePolicy, now time.Time) cacheHitKind {
	if policy.StaleTime < 0 {
		return cacheFresh
	}
	if policy.StaleTime == 0 {
		return cacheStale
	}
	if now.Sub(storedAt) < policy.StaleTime {
		return cacheFresh
	}
	return cacheStale
}

func (c *MemoryCache) isExpiredLocked(storedAt, expiresAt time.Time, policy CachePolicy, now time.Time) bool {
	if !expiresAt.IsZero() && !now.Before(expiresAt) {
		return true
	}
	if policy.MaxAge > 0 && !now.Before(storedAt.Add(policy.MaxAge)) {
		return true
	}
	return false
}

func (c *MemoryCache) putIfValid(ctx context.Context, tok cacheLoadToken, spec *loaderSpec, key string, data any, policy CachePolicy) {
	now := c.nowFn()
	var expiresAt time.Time
	if policy.MaxAge > 0 {
		expiresAt = now.Add(policy.MaxAge)
	}

	c.mu.Lock()
	if !c.tokenValidLocked(spec.route.id, tok) {
		c.mu.Unlock()
		return
	}
	c.insertMemoryLocked(spec.route.id, key, data, now, expiresAt)
	store := c.cfg.Store
	c.mu.Unlock()

	if store != nil && spec.encode != nil {
		if payload, err := spec.encode(data); err == nil {
			_ = store.Set(ctx, CacheRecord{
				RouteID:   spec.route.id,
				Key:       key,
				Payload:   payload,
				StoredAt:  now,
				ExpiresAt: expiresAt,
			})
		}
	}
}

func (c *MemoryCache) insertMemoryLocked(routeID, key string, data any, storedAt, expiresAt time.Time) {
	if ent, exists := c.byKey[key]; exists {
		ent.data = data
		ent.storedAt = storedAt
		ent.expiresAt = expiresAt
		c.lru.MoveToFront(ent.elem)
		return
	}
	if c.maxEntries > 0 && c.lru.Len() >= c.maxEntries {
		if tail := c.lru.Back(); tail != nil {
			if evicted, ok := tail.Value.(*cacheEntry); ok {
				c.deleteEntryLocked(evicted)
			}
		}
	}
	ent := &cacheEntry{
		key:       key,
		routeID:   routeID,
		data:      data,
		storedAt:  storedAt,
		expiresAt: expiresAt,
	}
	ent.elem = c.lru.PushFront(ent)
	c.byKey[key] = ent
	keys := c.byRoute[routeID]
	if keys == nil {
		keys = make(map[string]struct{})
		c.byRoute[routeID] = keys
	}
	keys[key] = struct{}{}
}

func (c *MemoryCache) deleteEntryLocked(ent *cacheEntry) {
	if ent.elem != nil {
		c.lru.Remove(ent.elem)
	}
	delete(c.byKey, ent.key)
	if keys := c.byRoute[ent.routeID]; keys != nil {
		delete(keys, ent.key)
		if len(keys) == 0 {
			delete(c.byRoute, ent.routeID)
		}
	}
}

func (c *MemoryCache) tryAcquireSWR(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inflightSWR[key] {
		return false
	}
	c.inflightSWR[key] = true
	return true
}

func (c *MemoryCache) releaseSWR(key string) {
	c.mu.Lock()
	delete(c.inflightSWR, key)
	c.mu.Unlock()
}

// InvalidateRoute clears cached entries for routeID (from both memory and any
// PersistentCacheStore) and bumps its epoch so in-flight loads do not repopulate
// stale results.
func (c *MemoryCache) InvalidateRoute(routeID string) {
	if c == nil || routeID == "" {
		return
	}
	c.mu.Lock()
	c.routeEpochs[routeID]++
	if keys := c.byRoute[routeID]; keys != nil {
		for k := range keys {
			if ent := c.byKey[k]; ent != nil {
				if ent.elem != nil {
					c.lru.Remove(ent.elem)
				}
				delete(c.byKey, k)
			}
		}
		delete(c.byRoute, routeID)
	}
	store := c.cfg.Store
	c.mu.Unlock()

	if store != nil {
		_ = store.DeleteByRoute(context.Background(), routeID)
	}
}

// Clear removes all cached entries from memory and any PersistentCacheStore.
func (c *MemoryCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.clearEpoch++
	c.lru.Init()
	c.byKey = make(map[string]*cacheEntry)
	c.byRoute = make(map[string]map[string]struct{})
	store := c.cfg.Store
	c.mu.Unlock()

	if store != nil {
		_ = store.Clear(context.Background())
	}
}

func chainCacheKey(entries []*matchEntry, depIndices []int, idx int) string {
	var b strings.Builder
	b.WriteString(entries[idx].route.id)
	b.WriteByte('\n')
	for _, d := range depIndices {
		b.WriteString(entries[d].route.id)
		b.WriteByte('=')
		b.WriteString(entries[d].canonical)
		b.WriteByte('\n')
	}
	b.WriteString(entries[idx].route.id)
	b.WriteByte('=')
	b.WriteString(entries[idx].canonical)
	return b.String()
}
