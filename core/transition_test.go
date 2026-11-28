package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- test history (core tests cannot import history: it imports core) ----

type testHistory struct {
	mu      sync.Mutex
	entries []Location
	idx     int
}

func newTestHistory() *testHistory {
	return &testHistory{entries: []Location{{Path: "/", Search: Search{}}}}
}

func (h *testHistory) Current() Location {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.entries[h.idx]
}

func (h *testHistory) Push(loc Location) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = append(h.entries[:h.idx+1], loc)
	h.idx = len(h.entries) - 1
	return nil
}

func (h *testHistory) Replace(loc Location) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries[h.idx] = loc
	return nil
}

func (h *testHistory) Go(delta int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := h.idx + delta
	if next < 0 {
		next = 0
	}
	if next >= len(h.entries) {
		next = len(h.entries) - 1
	}
	h.idx = next
	return nil
}

func (h *testHistory) TakeChange() (Change, bool) { return Change{}, false }

func (h *testHistory) paths() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.entries))
	for i, l := range h.entries {
		out[i] = l.String()
	}
	return out
}

// ---- helpers ----

type collector struct {
	mu    sync.Mutex
	items []Transition
}

func (c *collector) add(tr Transition) {
	c.mu.Lock()
	c.items = append(c.items, tr)
	c.mu.Unlock()
}

func (c *collector) snapshot() []Transition {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Transition(nil), c.items...)
}

func waitForStates(t *testing.T, c *collector, want int) []Transition {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		items := c.snapshot()
		if len(items) >= want {
			return items
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d notifications; got %v", want, stateNames(c.snapshot()))
	return nil
}

func stateNames(items []Transition) []string {
	out := make([]string, len(items))
	for i, tr := range items {
		out[i] = fmt.Sprintf("%s@%s", tr.State, tr.Location.String())
	}
	return out
}

func newTestRouter(t *testing.T, root Node) (*Router, *testHistory, *collector) {
	t.Helper()
	h := newTestHistory()
	r, err := New(root, WithHistory(h))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c := &collector{}
	r.Subscribe(c.add)
	return r, h, c
}

func mustLoc(t *testing.T, raw string) Location {
	t.Helper()
	loc, err := ParseLocation(raw)
	if err != nil {
		t.Fatalf("ParseLocation(%q): %v", raw, err)
	}
	return loc
}

func assertPathList(t *testing.T, got, want []string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
}

type idData struct{ ID string }

func decodeID(raw RawRouteData) (idData, error) {
	id, _ := raw.Param("projectID")
	return idData{ID: id}, nil
}

func simpleTree() (*Route[struct{}], *Route[struct{}]) {
	a := Path("a", "a", NoData)
	return Root("root", NoData, a), a
}

func waitNav(t *testing.T, r *Router, raw string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := r.Navigate(ctx, URL(raw))
	if err != nil {
		return err
	}
	return r.Wait(ctx)
}

// ---- S1 ----

func TestS1SuccessSingleRoute(t *testing.T) {
	root, a := simpleTree()
	r, h, c := newTestRouter(t, root)
	if err := waitNav(t, r, "/a"); err != nil {
		t.Fatal(err)
	}
	if r.State() != StateCommitted || r.Location().String() != "/a" {
		t.Fatalf("state=%v loc=%s", r.State(), r.Location().String())
	}
	m := r.Current()
	if len(m.Chain) != 2 || m.Chain[0].RouteID != "root" || m.Chain[1].RouteID != "a" {
		t.Fatalf("chain = %+v", m.Chain)
	}
	for _, rm := range m.Chain {
		if rm.Status != StatusReady {
			t.Fatalf("route %s status = %v", rm.RouteID, rm.Status)
		}
	}
	if d, ok := a.Data(m); !ok || d != (struct{}{}) {
		t.Fatalf("a data = %v, ok %v", d, ok)
	}
	assertPathList(t, h.paths(), []string{"/", "/a"})
	items := waitForStates(t, c, 2)
	if items[0].State != StatePending || items[1].State != StateCommitted {
		t.Fatalf("notifications = %v", stateNames(items))
	}
}

// ---- S4: supersession ----

func TestS4SupersededNavigation(t *testing.T) {
	root := Root("root", NoData)
	bStarted := make(chan struct{})
	bDone := make(chan error, 1)
	b := Path("b", "b", NoData)
	WithLoader(b, func(ctx context.Context, _ LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		close(bStarted)
		<-ctx.Done()
		return LoaderOutput[struct{}]{}, ctx.Err()
	})
	cRoute := Path("c", "c", NoData)
	WithLoader(cRoute, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	root = Root("root", NoData, b, cRoute)
	r, h, c := newTestRouter(t, root)

	go func() { bDone <- r.Nav("/b") }()
	select {
	case <-bStarted:
	case <-time.After(time.Second):
		t.Fatal("b loader never started")
	}
	if err := waitNav(t, r, "/c"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-bDone:
	case <-time.After(time.Second):
		t.Fatal("superseded nav did not return")
	}
	assertPathList(t, h.paths(), []string{"/", "/c"})
	items := waitForStates(t, c, 3)
	committed := 0
	for _, tr := range items {
		if tr.State == StateCommitted {
			committed++
			if tr.Location.String() != "/c" {
				t.Fatalf("committed %s, want /c", tr.Location.String())
			}
		}
	}
	if committed != 1 {
		t.Fatalf("committed notifications = %d, want 1 (%v)", committed, stateNames(items))
	}
}

// ---- S5: deadline ----

func TestS5DeadlineExceeded(t *testing.T) {
	root := Root("root", NoData)
	slow := Path("slow", "slow", NoData)
	WithLoader(slow, func(ctx context.Context, _ LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
		}
		return LoaderOutput[struct{}]{}, ctx.Err()
	})
	root.Add(slow)
	r, _, c := newTestRouter(t, root)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := r.Navigate(ctx, URL("/slow"))
	if err == nil {
		t.Fatal("expected deadline failure")
	}
	if time.Since(start) > time.Second {
		t.Fatalf("deadline took too long: %v", time.Since(start))
	}
	var de *DeadlineError
	if !errors.As(err, &de) {
		t.Fatalf("error = %T %v, want *DeadlineError", err, err)
	}
	if !strings.Contains(de.Error(), "slow") {
		t.Fatalf("deadline error lacks route: %v", de)
	}
	items := waitForStates(t, c, 2)
	if items[1].State != StateFailed {
		t.Fatalf("final state = %v", items[1].State)
	}
}

// ---- S6: redirect chain ----

func TestS6RedirectWritesOnce(t *testing.T) {
	root := Root("root", NoData)
	child := Path("child", "new/child", NoData)
	WithLoader(child, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	newRoute := Path("new", "new", NoData)
	WithLoader(newRoute, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{Redirect: &Redirect{To: mustLoc(t, "/new/child"), Replace: true}}, nil
	})
	root.Add(newRoute, child)
	r, h, c := newTestRouter(t, root)
	if err := waitNav(t, r, "/new"); err != nil {
		t.Fatal(err)
	}
	assertPathList(t, h.paths(), []string{"/", "/new/child"})
	items := waitForStates(t, c, 4)
	want := []State{StatePending, StateRedirecting, StatePending, StateCommitted}
	for i, s := range want {
		if items[i].State != s {
			t.Fatalf("states = %v, want %v", stateNames(items), want)
		}
	}
}

// ---- S7: redirect loop ----

func TestS7RedirectLoop(t *testing.T) {
	root := Root("root", NoData)
	a := Path("a", "a", NoData)
	b := Path("b", "b", NoData)
	WithLoader(a, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{Redirect: &Redirect{To: mustLoc(t, "/b?secret=1")}}, nil
	})
	WithLoader(b, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{Redirect: &Redirect{To: mustLoc(t, "/a?secret=2")}}, nil
	})
	ok := Path("ok", "ok", NoData)
	root.Add(a, b, ok)
	r, h, _ := newTestRouter(t, root)
	err := waitNav(t, r, "/a")
	var loop *RedirectLoopError
	if !errors.As(err, &loop) {
		t.Fatalf("error = %T %v, want *RedirectLoopError", err, err)
	}
	if strings.Contains(loop.Error(), "secret") {
		t.Fatalf("loop error leaked query: %v", loop)
	}
	if len(h.paths()) != 2 {
		t.Fatalf("history = %v, want one new entry", h.paths())
	}
	if err := waitNav(t, r, "/ok"); err != nil {
		t.Fatalf("router unusable after loop: %v", err)
	}
}

// ---- S8: loader panic ----

func TestS8LoaderPanic(t *testing.T) {
	root := Root("root", NoData)
	boom := Path("boom", "boom", NoData)
	WithLoader(boom, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		panic("kaboom")
	})
	ok := Path("ok", "ok", NoData)
	root.Add(boom, ok)
	r, _, _ := newTestRouter(t, root)
	err := waitNav(t, r, "/boom")
	var pe *LoaderPanicError
	if !errors.As(err, &pe) {
		t.Fatalf("error = %T %v, want *LoaderPanicError", err, err)
	}
	if pe.RouteID != "boom" || len(pe.Stack) == 0 {
		t.Fatalf("panic error = %+v", pe)
	}
	if r.State() != StateFailed {
		t.Fatalf("state = %v", r.State())
	}
	if err := waitNav(t, r, "/ok"); err != nil {
		t.Fatalf("retry nav failed: %v", err)
	}
}

// ---- S9: not found ----

func TestS9NotFoundCommits(t *testing.T) {
	root, a := simpleTree()
	loaderRan := false
	WithLoader(a, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		loaderRan = true
		return LoaderOutput[struct{}]{}, nil
	})
	r, h, c := newTestRouter(t, root)
	if err := waitNav(t, r, "/nope"); err != nil {
		t.Fatalf("not-found returned an error: %v", err)
	}
	if r.State() != StateNotFound {
		t.Fatalf("state = %v", r.State())
	}
	assertPathList(t, h.paths(), []string{"/", "/nope"})
	if loaderRan {
		t.Fatal("a loader ran for not-found")
	}
	items := waitForStates(t, c, 1)
	if items[0].State != StateNotFound || items[0].Err != nil {
		t.Fatalf("notification = %+v", items[0])
	}
	if err := r.Pop(-1); err != nil {
		t.Fatal(err)
	}
	if got := r.Location().String(); got != "/" {
		t.Fatalf("back location = %q", got)
	}
}

// ---- S10: back during pending ----

func TestS10BackDuringPending(t *testing.T) {
	root := Root("root", NoData)
	b := Path("b", "b", NoData)
	started := make(chan struct{})
	WithLoader(b, func(ctx context.Context, _ LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		close(started)
		<-ctx.Done()
		return LoaderOutput[struct{}]{}, ctx.Err()
	})
	root.Add(Index("home", NoData), b)
	r, _, c := newTestRouter(t, root)
	done := make(chan error, 1)
	go func() { done <- r.Nav("/b") }()
	<-started
	if err := r.Pop(-1); err != nil {
		t.Fatal(err)
	}
	<-done
	items := waitForStates(t, c, 2)
	if got := items[len(items)-1].Location.String(); got != "/" {
		t.Fatalf("last notification location = %q", got)
	}
	if r.State() != StateCommitted {
		t.Fatalf("state after pop = %v", r.State())
	}
}

// ---- S11: validation failure ----

func TestS11ValidationFailure(t *testing.T) {
	root := Root("root", NoData)
	projects := Path("projects", "projects", NoData)
	decodeProject := func(raw RawRouteData) (idData, error) {
		id, _ := raw.Param("projectID")
		if id == "not-an-id" {
			return idData{}, fmt.Errorf("bad id %q", id)
		}
		return idData{ID: id}, nil
	}
	project := Path("project", "{projectID}", decodeProject)
	loaderRan := false
	WithLoader(project, func(context.Context, LoadInput[idData]) (LoaderOutput[struct{}], error) {
		loaderRan = true
		return LoaderOutput[struct{}]{}, nil
	})
	projects.Add(project)
	root.Add(projects)
	r, h, c := newTestRouter(t, root)
	err := waitNav(t, r, "/projects/not-an-id")
	if err == nil {
		t.Fatal("expected validation failure")
	}
	if !strings.Contains(err.Error(), "project") || !strings.Contains(err.Error(), "not-an-id") {
		t.Fatalf("error lacks route/value: %v", err)
	}
	var ne *NavigationError
	if !errors.As(err, &ne) || ne.RouteID != "project" {
		t.Fatalf("error = %T %v", err, err)
	}
	if r.State() != StateFailed || r.Location().String() != "/" {
		t.Fatalf("state=%v loc=%s", r.State(), r.Location().String())
	}
	assertPathList(t, h.paths(), []string{"/"})
	if loaderRan {
		t.Fatal("loader ran after validation failure")
	}
	items := waitForStates(t, c, 1)
	if items[0].Err == nil {
		t.Fatal("failed notification has no error")
	}
}

// ---- S12a: same-location no-op ----

func TestS12aSameLocationNoop(t *testing.T) {
	root, _ := simpleTree()
	r, h, c := newTestRouter(t, root)
	if err := waitNav(t, r, "/a"); err != nil {
		t.Fatal(err)
	}
	if err := waitNav(t, r, "/a"); err != nil {
		t.Fatal(err)
	}
	assertPathList(t, h.paths(), []string{"/", "/a"})
	if got := len(waitForStates(t, c, 2)); got != 2 {
		t.Fatalf("notifications = %d, want 2", got)
	}
}

// ---- S15: cold deep link with invalid search ----

func TestS15InvalidSearchAdopt(t *testing.T) {
	root := Root("root", NoData)
	decodeIDStrict := func(raw RawRouteData) (idData, error) {
		tab, _ := raw.SearchValue("tab")
		if tab == "bogus" {
			return idData{}, fmt.Errorf("bad tab %q", tab)
		}
		id, _ := raw.Param("projectID")
		return idData{ID: id}, nil
	}
	projects := Path("projects", "projects", NoData, Path("project", "{projectID}", decodeIDStrict))
	root.Add(projects)
	r, h, _ := newTestRouter(t, root)
	bad := mustLoc(t, "/projects/1?tab=bogus")
	// The entry already exists in history for a cold deep link.
	if err := h.Push(bad); err != nil {
		t.Fatal(err)
	}
	if err := r.Adopt(bad); err == nil {
		t.Fatal("expected adoption failure")
	}
	if r.Location().String() != bad.String() {
		t.Fatalf("location = %s, want %s", r.Location().String(), bad.String())
	}
	assertPathList(t, h.paths(), []string{"/", "/projects/1?tab=bogus"})
	if err := waitNav(t, r, "/projects/1?tab=info"); err != nil {
		t.Fatal(err)
	}
	if r.State() != StateCommitted {
		t.Fatalf("state = %v", r.State())
	}
}

// ---- S16: cancellation error while context live ----

func TestS16LoaderCancelErrorIsFailure(t *testing.T) {
	root := Root("root", NoData)
	fail := Path("fail", "fail", NoData)
	WithLoader(fail, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{}, fmt.Errorf("wrapped: %w", context.Canceled)
	})
	root.Add(fail)
	r, _, _ := newTestRouter(t, root)
	err := waitNav(t, r, "/fail")
	if err == nil {
		t.Fatalf("expected real failure, state = %v", r.State())
	}
	if r.State() != StateFailed {
		t.Fatalf("state = %v, want Failed", r.State())
	}
}

// ---- S17: failed entry is not a back target ----

func TestS17FailedEntryReplaced(t *testing.T) {
	root := Root("root", NoData)
	broken := Path("broken", "broken", NoData)
	WithLoader(broken, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{}, errors.New("broken")
	})
	ok := Path("ok", "ok", NoData)
	root.Add(broken, ok)
	r, h, _ := newTestRouter(t, root)
	if err := waitNav(t, r, "/broken"); err == nil {
		t.Fatal("expected failure")
	}
	if err := waitNav(t, r, "/ok"); err != nil {
		t.Fatal(err)
	}
	assertPathList(t, h.paths(), []string{"/", "/ok"})
	if err := r.Pop(-1); err != nil {
		t.Fatal(err)
	}
	if got := r.Location().String(); got != "/" {
		t.Fatalf("back from /ok = %q, want /", got)
	}
}
