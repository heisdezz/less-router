package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheBackForwardFreshHit(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cache := NewMemoryCache(CacheConfig{
		DefaultPolicy: CachePolicy{StaleTime: 30 * time.Second, MaxAge: 5 * time.Minute},
		Now:           func() time.Time { return now },
	})

	root := Root("root", NoData)
	home := Index("home", NoData)
	projects := Path("projects", "projects", NoData)
	project := Path("project", "{id}", func(raw RawRouteData) (idData, error) {
		id, _ := raw.Param("id")
		return idData{ID: id}, nil
	})

	var runs atomic.Int32
	ref := WithLoader(project, func(_ context.Context, in LoadInput[idData]) (LoaderOutput[string], error) {
		n := runs.Add(1)
		return LoaderOutput[string]{Data: fmt.Sprintf("proj-%s-v%d", in.Data.ID, n)}, nil
	})
	projects.Add(project)
	root.Add(home, projects)

	r, _, _ := newTestRouter(t, root)
	// Build a cached router using WithCache.
	r.Close()
	r, err := New(root, WithHistory(newTestHistory()), WithCache(cache))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer r.Close()

	if err := waitNav(t, r, "/projects/42"); err != nil {
		t.Fatal(err)
	}
	if v, ok := ref.Get(r.Current()); !ok || v != "proj-42-v1" {
		t.Fatalf("got (%q, %v), want proj-42-v1", v, ok)
	}

	if err := waitNav(t, r, "/"); err != nil {
		t.Fatal(err)
	}
	if err := r.Pop(-1); err != nil {
		t.Fatal(err)
	}
	if v, ok := ref.Get(r.Current()); !ok || v != "proj-42-v1" {
		t.Fatalf("back hit got (%q, %v), want proj-42-v1", v, ok)
	}
	if runs.Load() != 1 {
		t.Fatalf("loader ran %d times, want 1 (cached across back navigation)", runs.Load())
	}
}

func TestCacheStaleWhileRevalidateUpdatesMatch(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	cache := NewMemoryCache(CacheConfig{
		DefaultPolicy: CachePolicy{StaleTime: 10 * time.Second, MaxAge: 5 * time.Minute},
		Now:           getNow,
	})

	root := Root("root", NoData)
	home := Index("home", NoData)
	item := Path("item", "item", NoData)

	var runs atomic.Int32
	swrDone := make(chan struct{}, 2)
	ref := WithLoader(item, func(context.Context, LoadInput[struct{}]) (LoaderOutput[string], error) {
		n := runs.Add(1)
		if n > 1 {
			swrDone <- struct{}{}
		}
		return LoaderOutput[string]{Data: fmt.Sprintf("v%d", n)}, nil
	})
	root.Add(home, item)

	c := &collector{}
	r, err := New(root, WithHistory(newTestHistory()), WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Subscribe(c.add)

	if err := waitNav(t, r, "/item"); err != nil {
		t.Fatal(err)
	}
	if err := waitNav(t, r, "/"); err != nil {
		t.Fatal(err)
	}

	// Advance past StaleTime (10s) while still inside MaxAge (5m).
	advance(20 * time.Second)
	if err := waitNav(t, r, "/item"); err != nil {
		t.Fatal(err)
	}

	// Wait for background SWR loader + subscriber notification to deliver v2.
	select {
	case <-swrDone:
	case <-time.After(time.Second):
		t.Fatal("background SWR loader did not run")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if v, ok := ref.Get(r.Current()); ok && v == "v2" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if v, ok := ref.Get(r.Current()); !ok || v != "v2" {
		t.Fatalf("after SWR expected v2, got (%q, %v)", v, ok)
	}
}

func TestCacheMaxAgeExpiryAndLRUEviction(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	cache := NewMemoryCache(CacheConfig{
		MaxEntries: 2,
		Now:        getNow,
	})

	root := Root("root", NoData)
	project := Path("project", "projects/{projectID}", func(raw RawRouteData) (idData, error) {
		id, _ := raw.Param("projectID")
		return idData{ID: id}, nil
	})
	var runs atomic.Int32
	WithLoader(project, func(_ context.Context, in LoadInput[idData]) (LoaderOutput[string], error) {
		return LoaderOutput[string]{Data: fmt.Sprintf("%s#%d", in.Data.ID, runs.Add(1))}, nil
	}, WithStaleTime(10*time.Second), WithMaxAge(20*time.Second))
	root.Add(project)

	r, err := New(root, WithHistory(newTestHistory()), WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Fill LRU capacity (2): 1, then 2, then 3 -> 1 evicted.
	for _, p := range []string{"/projects/1", "/projects/2", "/projects/3"} {
		if err := waitNav(t, r, p); err != nil {
			t.Fatal(err)
		}
	}
	if cache.Len() != 2 {
		t.Fatalf("cache len = %d, want 2", cache.Len())
	}
	before := runs.Load()
	if err := waitNav(t, r, "/projects/1"); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != before+1 {
		t.Fatalf("expected evicted /projects/1 to re-run loader; runs=%d before=%d", runs.Load(), before)
	}

	// Advance past MaxAge (20s): /projects/1 must expire and miss.
	advance(25 * time.Second)
	if err := waitNav(t, r, "/projects/3"); err != nil {
		t.Fatal(err)
	}
	before = runs.Load()
	if err := waitNav(t, r, "/projects/1"); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != before+1 {
		t.Fatalf("expected expired /projects/1 to miss cache")
	}
}

func TestCacheInvalidateCascadeAndRevalidate(t *testing.T) {
	cache := NewMemoryCache(CacheConfig{
		DefaultPolicy: CachePolicy{StaleTime: Forever, MaxAge: Forever},
	})

	root := Root("root", NoData)
	home := Index("home", NoData)
	parent := Path("parent", "org/{org}", func(raw RawRouteData) (string, error) {
		v, _ := raw.Param("org")
		return v, nil
	})
	child := Path("child", "board", NoData)

	var parentRuns, childRuns atomic.Int32
	parentRef := WithLoader(parent, func(_ context.Context, in LoadInput[string]) (LoaderOutput[string], error) {
		return LoaderOutput[string]{Data: fmt.Sprintf("%s-p%d", in.Data, parentRuns.Add(1))}, nil
	})
	childRef := WithLoader(child, func(_ context.Context, in LoadInput[struct{}]) (LoaderOutput[string], error) {
		p, _ := parentRef.Get(in.Match)
		return LoaderOutput[string]{Data: fmt.Sprintf("%s/c%d", p, childRuns.Add(1))}, nil
	})
	parent.Add(child)
	root.Add(home, parent)

	r, err := New(root, WithHistory(newTestHistory()), WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	if err := waitNav(t, r, "/org/acme/board"); err != nil {
		t.Fatal(err)
	}
	if v, _ := childRef.Get(r.Current()); v != "acme-p1/c1" {
		t.Fatalf("initial child = %q", v)
	}

	// Navigating to another org produces a distinct cache key for child.
	if err := waitNav(t, r, "/org/globex/board"); err != nil {
		t.Fatal(err)
	}
	if v, _ := childRef.Get(r.Current()); v != "globex-p2/c2" {
		t.Fatalf("globex child = %q", v)
	}

	// Revalidate current location forces fresh run bypassing cache.
	if err := r.Revalidate(); err != nil {
		t.Fatal(err)
	}
	if v, _ := childRef.Get(r.Current()); v != "globex-p3/c3" {
		t.Fatalf("revalidated child = %q, want globex-p3/c3", v)
	}

	// Navigate away, invalidate parent (cascades to child), then return: both re-run.
	if err := waitNav(t, r, "/"); err != nil {
		t.Fatal(err)
	}
	r.Invalidate(parent)
	if err := waitNav(t, r, "/org/acme/board"); err != nil {
		t.Fatal(err)
	}
	if v, _ := childRef.Get(r.Current()); v != "acme-p4/c4" {
		t.Fatalf("after parent invalidate child = %q, want acme-p4/c4", v)
	}
}

func TestCacheNoCacheRedirectAndErrorNotCached(t *testing.T) {
	cache := NewMemoryCache(CacheConfig{
		DefaultPolicy: CachePolicy{StaleTime: Forever, MaxAge: Forever},
	})

	root := Root("root", NoData)
	home := Index("home", NoData)
	uncached := Path("uncached", "uncached", NoData)
	flaky := Path("flaky", "flaky", NoData)
	redir := Path("redir", "redir", NoData)

	var uncachedRuns, redirRuns atomic.Int32
	WithLoader(uncached, func(context.Context, LoadInput[struct{}]) (LoaderOutput[int], error) {
		return LoaderOutput[int]{Data: int(uncachedRuns.Add(1))}, nil
	}, WithNoCache())

	shouldFail := atomic.Bool{}
	shouldFail.Store(true)
	flakyRef := WithLoader(flaky, func(context.Context, LoadInput[struct{}]) (LoaderOutput[string], error) {
		if shouldFail.Load() {
			return LoaderOutput[string]{}, errors.New("boom")
		}
		return LoaderOutput[string]{Data: "recovered"}, nil
	})

	WithLoader(redir, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		redirRuns.Add(1)
		to, _ := ParseLocation("/")
		return LoaderOutput[struct{}]{Redirect: &Redirect{To: to, Replace: true}}, nil
	})
	root.Add(home, uncached, flaky, redir)

	r, err := New(root, WithHistory(newTestHistory()), WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Uncached route runs every visit.
	_ = waitNav(t, r, "/uncached")
	_ = waitNav(t, r, "/")
	_ = waitNav(t, r, "/uncached")
	if uncachedRuns.Load() != 2 {
		t.Fatalf("uncached ran %d times, want 2", uncachedRuns.Load())
	}

	// Failed loader is not cached; Retry recovers cleanly.
	if err := waitNav(t, r, "/flaky"); err == nil {
		t.Fatal("expected flaky failure")
	}
	shouldFail.Store(false)
	if err := r.Retry(); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if v, _ := flakyRef.Get(r.Current()); v != "recovered" {
		t.Fatalf("flaky after retry = %q", v)
	}

	// Redirects are not cached.
	_ = waitNav(t, r, "/redir")
	_ = waitNav(t, r, "/uncached")
	_ = waitNav(t, r, "/redir")
	if redirRuns.Load() != 2 {
		t.Fatalf("redirect loader ran %d times, want 2", redirRuns.Load())
	}
}

func TestCacheInvalidateDuringInFlightPreventsPoison(t *testing.T) {
	cache := NewMemoryCache(CacheConfig{
		DefaultPolicy: CachePolicy{StaleTime: Forever, MaxAge: Forever},
	})

	root := Root("root", NoData)
	slow := Path("slow", "slow", NoData)

	started := make(chan struct{})
	release := make(chan struct{})
	var runs atomic.Int32
	ref := WithLoader(slow, func(context.Context, LoadInput[struct{}]) (LoaderOutput[string], error) {
		n := runs.Add(1)
		if n == 1 {
			close(started)
			<-release
		}
		return LoaderOutput[string]{Data: fmt.Sprintf("val-%d", n)}, nil
	})
	root.Add(slow)

	r, err := New(root, WithHistory(newTestHistory()), WithCache(cache))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	done := make(chan error, 1)
	go func() { done <- r.Nav("/slow") }()
	<-started

	// Invalidate while run #1 is in flight, then let run #1 finish.
	r.Invalidate(slow)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Run #1 should NOT have poisoned the cache; Revalidate or re-visit after home runs #2.
	if cache.Len() != 0 {
		t.Fatalf("expected invalidated in-flight load not to populate cache, len=%d", cache.Len())
	}
	if err := r.Revalidate(); err != nil {
		t.Fatal(err)
	}
	if v, _ := ref.Get(r.Current()); v != "val-2" {
		t.Fatalf("got %q, want val-2", v)
	}
}
