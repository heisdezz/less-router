package bbolt_test

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"less-router/cache/bbolt"
	"less-router/core"
)

type projectPayload struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func TestStoreCRUDAndNonOwnedDB(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.bbolt")

	db, err := bolt.Open(path, 0o600, nil)
	if err != nil {
		t.Fatalf("bolt.Open: %v", err)
	}
	defer db.Close()

	s, err := bbolt.New(db, bbolt.WithBucket("custom_bucket"))
	if err != nil {
		t.Fatalf("bbolt.New: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	rec := core.CacheRecord{
		RouteID:   "project",
		Key:       "project\nproject=id:1",
		Payload:   []byte(`{"id":"1","name":"alpha"}`),
		StoredAt:  now,
		ExpiresAt: now.Add(time.Hour),
	}
	if err := s.Set(ctx, rec); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, ok, err := s.Get(ctx, rec.Key)
	if err != nil || !ok {
		t.Fatalf("Get: ok=%v err=%v", ok, err)
	}
	if got.RouteID != rec.RouteID || string(got.Payload) != string(rec.Payload) {
		t.Fatalf("unexpected record: %+v", got)
	}

	if err := s.Set(ctx, core.CacheRecord{
		RouteID:  "other",
		Key:      "other\nother=/",
		Payload:  []byte(`"ok"`),
		StoredAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteByRoute(ctx, "project"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, rec.Key); ok {
		t.Fatal("expected project record deleted")
	}
	if _, ok, _ := s.Get(ctx, "other\nother=/"); !ok {
		t.Fatal("expected other record kept")
	}

	if err := s.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "other\nother=/"); ok {
		t.Fatal("expected clear to remove remaining record")
	}

	// Close on New(db) must not close caller's db.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *bolt.Tx) error { return nil }); err != nil {
		t.Fatalf("caller db unexpectedly closed: %v", err)
	}
}

func TestRouterPersistsAcrossRestartsBbolt(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "router.bbolt")

	buildTree := func(runs *atomic.Int32) (*core.Route[struct{}], *core.LoaderRef[projectPayload]) {
		root := core.Root("root", core.NoData)
		project := core.Path("project", "projects/{id}", func(raw core.RawRouteData) (string, error) {
			id, _ := raw.Param("id")
			return id, nil
		})
		ref := core.WithLoader(project, func(_ context.Context, in core.LoadInput[string]) (core.LoaderOutput[projectPayload], error) {
			runs.Add(1)
			return core.LoaderOutput[projectPayload]{
				Data: projectPayload{ID: in.Data, Name: "Project " + in.Data},
			}, nil
		}, core.WithStaleTime(time.Hour), core.WithMaxAge(24*time.Hour))
		root.Add(project)
		return root, ref
	}

	// Launch #1: populate disk cache.
	var runs1 atomic.Int32
	tree1, ref1 := buildTree(&runs1)
	store1, err := bbolt.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cache1 := core.NewMemoryCache(core.CacheConfig{Store: store1})
	r1, err := core.New(tree1, core.WithCache(cache1))
	if err != nil {
		t.Fatal(err)
	}
	if err := r1.Nav("/projects/42"); err != nil {
		t.Fatal(err)
	}
	if v, ok := ref1.Get(r1.Current()); !ok || v.Name != "Project 42" {
		t.Fatalf("launch 1 got (%+v, %v)", v, ok)
	}
	if runs1.Load() != 1 {
		t.Fatalf("launch 1 runs = %d, want 1", runs1.Load())
	}
	r1.Close()
	if err := cache1.Close(); err != nil {
		t.Fatal(err)
	}

	// Launch #2: fresh Router + fresh MemoryCache backed by the same bbolt file.
	var runs2 atomic.Int32
	tree2, ref2 := buildTree(&runs2)
	store2, err := bbolt.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cache2 := core.NewMemoryCache(core.CacheConfig{Store: store2})
	defer cache2.Close()

	r2, err := core.New(tree2, core.WithCache(cache2))
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()

	if err := r2.Nav("/projects/42"); err != nil {
		t.Fatal(err)
	}
	if v, ok := ref2.Get(r2.Current()); !ok || v.Name != "Project 42" {
		t.Fatalf("launch 2 got (%+v, %v)", v, ok)
	}
	if runs2.Load() != 0 {
		t.Fatalf("launch 2 loader ran %d times, want 0 (served from bbolt)", runs2.Load())
	}
}
