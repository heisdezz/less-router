package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

// History is the minimal history sink the router needs. The history package
// exports the identical interface under the same name, so an adapter can pass
// its concrete implementation directly without an import cycle. Change
// notifications are polled at frame time via TakeChange; no goroutine
// subscription is required.
type History interface {
	Current() Location
	Push(Location) error
	Replace(Location) error
	Go(delta int) error
	TakeChange() (Change, bool)
}

const maxRedirects = 10

type writeMode uint8

const (
	writePush writeMode = iota
	writeReplace
)

type navFlags struct {
	bypassCache bool
	noRetain    bool
	forceReload bool
}

// Target is a sealed navigation destination.
type Target interface{ target() }

type urlTarget struct{ raw string }

func (t *urlTarget) target() {}

type namedTarget struct {
	id     string
	params map[string]string
	search Search
}

func (t *namedTarget) target() {}

// URL creates a target from a raw location string.
func URL(raw string) Target { return &urlTarget{raw: raw} }

// Named creates a target from a route ID plus structured params and search.
func Named(id string, params map[string]string, search Search) Target {
	return &namedTarget{id: id, params: params, search: search}
}

type config struct {
	history  History
	rootCtx  context.Context
	notFound func(*RouteContext) any
	cache    *MemoryCache
}

// Option configures a Router.
type Option func(*config)

// WithHistory injects the physical history implementation.
func WithHistory(h History) Option { return func(c *config) { c.history = h } }

// WithContext sets the root context from which every transition derives.
func WithContext(ctx context.Context) Option { return func(c *config) { c.rootCtx = ctx } }

// WithNotFound attaches the fallback used when no route matches.
func WithNotFound(fn func(*RouteContext) any) Option {
	return func(c *config) { c.notFound = fn }
}

// WithCache attaches an in-memory (and optionally persistent-backed) loader
// cache to the router.
func WithCache(cache *MemoryCache) Option {
	return func(c *config) { c.cache = cache }
}

// Router owns matching, validation, transition state and loader orchestration.
// All state mutations are serialized; subscribers are invoked one at a time
// with immutable snapshots by a dedicated dispatcher goroutine.
type Router struct {
	mu         sync.Mutex
	root       *routeBase
	byID       map[string]*routeBase
	patterns   RoutePattern
	compileErr error
	cfg        config

	hist    History
	rootCtx context.Context
	cache   *MemoryCache

	loc       Location
	match     *MatchState // current snapshot (may be partial or failed)
	committed *MatchState // last fully committed match, used for retention
	state     State
	active    *transition
	seq       uint64

	subscribers map[uint64]func(Transition)
	nextSub     uint64
	notify      chan []Transition
	waiters     []chan struct{}
	closed      atomic.Bool
}

// New validates and freezes a tree, then builds a router.
func New(root Node, opts ...Option) (*Router, error) {
	if root == nil {
		return nil, &ConfigError{Op: "root", Err: errors.New("nil route")}
	}
	cfg := config{rootCtx: context.Background()}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	r := &Router{
		root:        root.node(),
		byID:        make(map[string]*routeBase),
		cfg:         cfg,
		rootCtx:     cfg.rootCtx,
		cache:       cfg.cache,
		subscribers: make(map[uint64]func(Transition)),
		notify:      make(chan []Transition, 1024),
		state:       StateIdle,
	}
	if r.rootCtx == nil {
		r.rootCtx = context.Background()
	}
	if cfg.history != nil {
		r.hist = cfg.history
	} else {
		r.hist = newLocalHistory(Location{Path: "/", Search: Search{}})
	}
	r.loc = r.hist.Current()

	seen := make(map[*routeBase]bool)
	r.patterns = r.compile(r.root, nil, "", seen)
	if r.compileErr != nil {
		return nil, r.compileErr
	}
	if err := Validate(r.patterns); err != nil {
		return nil, err
	}
	go r.dispatch()
	return r, nil
}

// Cache returns the router's configured MemoryCache, if any.
func (r *Router) Cache() *MemoryCache {
	if r == nil {
		return nil
	}
	return r.cache
}

// Invalidate clears cached loader entries for each given route and all of its
// descendant routes (because descendants may derive data from ancestor loaders).
func (r *Router) Invalidate(nodes ...Node) {
	if r == nil || r.cache == nil {
		return
	}
	seen := make(map[*routeBase]struct{})
	for _, n := range nodes {
		if n == nil {
			continue
		}
		collectRouteSubtree(n.node(), seen)
	}
	for b := range seen {
		r.cache.InvalidateRoute(b.id)
	}
}

func collectRouteSubtree(b *routeBase, seen map[*routeBase]struct{}) {
	if b == nil {
		return
	}
	if _, ok := seen[b]; ok {
		return
	}
	seen[b] = struct{}{}
	for _, ch := range b.children {
		collectRouteSubtree(ch, seen)
	}
}

// InvalidateAll clears all cached loader entries from memory and any
// PersistentCacheStore.
func (r *Router) InvalidateAll() {
	if r == nil || r.cache == nil {
		return
	}
	r.cache.Clear()
}

// Revalidate re-runs all loaders for the current location, bypassing the
// loader cache and updating cached entries on success. No history entry is written.
func (r *Router) Revalidate() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed.Load() {
		r.mu.Unlock()
		return &ConfigError{Op: "revalidation", Err: errors.New("router is closed")}
	}
	state := r.state
	loc := r.loc
	r.mu.Unlock()

	if state == StateIdle || state == StateNotFound {
		return nil
	}
	return r.runNavWithFlags(context.Background(), loc, writePush, true, navFlags{
		bypassCache: true,
		noRetain:    true,
		forceReload: true,
	})
}

// InvalidateAndRevalidate invalidates nodes (and their descendants) and
// revalidates the current route if any invalidated route is currently active
// (or when no nodes are specified, invalidates all and revalidates).
func (r *Router) InvalidateAndRevalidate(nodes ...Node) error {
	if r == nil {
		return nil
	}
	if len(nodes) == 0 {
		r.InvalidateAll()
		return r.Revalidate()
	}
	seen := make(map[*routeBase]struct{})
	for _, n := range nodes {
		if n != nil {
			collectRouteSubtree(n.node(), seen)
		}
	}
	if r.cache != nil {
		for b := range seen {
			r.cache.InvalidateRoute(b.id)
		}
	}
	r.mu.Lock()
	m := r.committed
	if m == nil {
		m = r.match
	}
	r.mu.Unlock()

	if m == nil {
		return nil
	}
	for b := range seen {
		if m.entry(b) != nil {
			return r.Revalidate()
		}
	}
	return nil
}

func (r *Router) compile(b *routeBase, parent *routeBase, parentFull string, seen map[*routeBase]bool) RoutePattern {
	if seen[b] {
		r.compileErr = &ConfigError{Op: "route tree", Err: fmt.Errorf("route %q is attached more than once", b.id)}
		return RoutePattern{ID: b.id + "#duplicate", Pattern: ""}
	}
	seen[b] = true
	b.parent = parent
	b.frozen = true

	if b.id == "" || strings.TrimSpace(b.id) != b.id || strings.ContainsAny(b.id, " \t\n") {
		r.compileErr = &ConfigError{Op: "route ID", Err: fmt.Errorf("invalid or empty route ID %q", b.id)}
	}
	if _, exists := r.byID[b.id]; exists && r.compileErr == nil {
		r.compileErr = &ConfigError{Op: "route ID", Err: fmt.Errorf("duplicate route ID %q", b.id)}
	}
	if b.kind == KindPath {
		if b.segment == "" || strings.HasPrefix(b.segment, "/") || strings.HasSuffix(b.segment, "/") {
			r.compileErr = &ConfigError{Op: "route pattern", Err: fmt.Errorf("invalid segment %q for route %q", b.segment, b.id)}
		}
	}
	if (b.kind == KindIndex || b.kind == KindCatchAll) && len(b.children) != 0 {
		r.compileErr = &ConfigError{Op: "route tree", Err: fmt.Errorf("route %q must be a leaf", b.id)}
	}
	for i, c := range b.children {
		if c.kind == KindCatchAll && i != len(b.children)-1 {
			r.compileErr = &ConfigError{Op: "route tree", Err: fmt.Errorf("catch-all %q must be the last sibling", c.id)}
		}
	}

	full := parentFull
	pattern := ""
	switch b.kind {
	case KindPath, KindCatchAll:
		pattern = b.segment
	}
	if pattern != "" {
		if parentFull == "" {
			full = pattern
		} else {
			full = parentFull + "/" + pattern
		}
	}
	b.pattern = full
	r.byID[b.id] = b

	rp := RoutePattern{
		ID:       b.id,
		Pattern:  pattern,
		Index:    b.kind == KindIndex,
		Pathless: b.kind == KindRoot || b.kind == KindLayout,
	}
	for _, c := range b.children {
		rp.Children = append(rp.Children, r.compile(c, b, full, seen))
	}
	return rp
}

// dispatch delivers notifications serially, outside the state lock.
func (r *Router) dispatch() {
	for batch := range r.notify {
		for _, tr := range batch {
			r.mu.Lock()
			subs := make([]func(Transition), 0, len(r.subscribers))
			for _, fn := range r.subscribers {
				subs = append(subs, fn)
			}
			r.mu.Unlock()
			for _, fn := range subs {
				fn(tr)
			}
		}
	}
}

// Subscribe registers a notification callback and returns an unsubscribe func.
func (r *Router) Subscribe(fn func(Transition)) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := r.nextSub
	r.nextSub++
	r.subscribers[id] = fn
	return func() {
		r.mu.Lock()
		delete(r.subscribers, id)
		r.mu.Unlock()
	}
}

// State returns the latest observable state.
func (r *Router) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// Location returns the currently reported location.
func (r *Router) Location() Location {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loc
}

// Current returns the current match snapshot.
func (r *Router) Current() *MatchState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.match
}

// Wait blocks until no transition is active or ctx is done.
func (r *Router) Wait(ctx context.Context) error {
	r.mu.Lock()
	if r.active == nil {
		r.mu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	r.waiters = append(r.waiters, ch)
	r.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close shuts down the router and cancels an active transition.
func (r *Router) Close() {
	r.mu.Lock()
	r.closed.Store(true)
	t := r.active
	r.mu.Unlock()
	if t != nil {
		t.cancel()
	}
}

// Navigate starts a programmatic push navigation.
func (r *Router) Navigate(ctx context.Context, t Target) error {
	return r.navigate(ctx, t, writePush, false)
}

// Nav is Navigate with a raw URL and a background context.
func (r *Router) Nav(raw string) error {
	return r.Navigate(context.Background(), URL(raw))
}

// NavigateReplace starts a programmatic replace navigation.
func (r *Router) NavigateReplace(ctx context.Context, t Target) error {
	return r.navigate(ctx, t, writeReplace, false)
}

func (r *Router) navigate(ctx context.Context, t Target, mode writeMode, adopted bool) error {
	if t == nil {
		return &ConfigError{Op: "target", Err: errors.New("nil target")}
	}
	loc, err := r.resolve(t)
	if err != nil {
		return err
	}
	return r.runNav(ctx, loc, mode, adopted)
}

// Adopt starts the lifecycle for an entry that already exists in history
// (cold start/deep link). It performs no history write.
func (r *Router) Adopt(loc Location) error {
	return r.runNav(context.Background(), loc, writePush, true)
}

// Start adopts the history's current entry.
func (r *Router) Start() error { return r.Adopt(r.hist.Current()) }

// Pop moves in history and adopts the resulting entry. It supersedes any
// active transition; no history write is performed by the router.
func (r *Router) Pop(delta int) error {
	if err := r.hist.Go(delta); err != nil {
		return &HistoryError{Op: "go", Err: err}
	}
	return r.Adopt(r.hist.Current())
}

// Retry re-runs the current location after a failure, with no history write.
func (r *Router) Retry() error {
	r.mu.Lock()
	loc := r.loc
	r.mu.Unlock()
	return r.runNav(context.Background(), loc, writePush, true)
}

func (r *Router) resolve(t Target) (Location, error) {
	switch tg := t.(type) {
	case *urlTarget:
		loc, err := ParseLocation(tg.raw)
		if err != nil {
			return Location{}, &ConfigError{Op: "URL", Err: err}
		}
		return loc, nil
	case *namedTarget:
		r.mu.Lock()
		b := r.byID[tg.id]
		r.mu.Unlock()
		if b == nil {
			return Location{}, &ConfigError{Op: "named route", Err: fmt.Errorf("unknown route ID %q", tg.id)}
		}
		path, err := substituteParams(b.pattern, tg.params)
		if err != nil {
			return Location{}, &ConfigError{Op: "named route " + tg.id, Err: err}
		}
		raw := "/" + path
		if qs := searchString(tg.search); qs != "" {
			raw += "?" + qs
		}
		loc, err := ParseLocation(raw)
		if err != nil {
			return Location{}, &ConfigError{Op: "named route " + tg.id, Err: err}
		}
		return loc, nil
	default:
		return Location{}, &ConfigError{Op: "target", Err: errors.New("unsupported target type")}
	}
}

func substituteParams(pattern string, params map[string]string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(pattern); {
		if pattern[i] != '{' {
			b.WriteByte(pattern[i])
			i++
			continue
		}
		end := strings.IndexByte(pattern[i:], '}')
		if end < 0 {
			return "", fmt.Errorf("malformed pattern %q", pattern)
		}
		name := pattern[i+1 : i+end]
		name = strings.TrimSuffix(name, "...")
		value, ok := params[name]
		if !ok {
			return "", fmt.Errorf("missing param %q for pattern %q", name, pattern)
		}
		b.WriteString(value)
		i += end + 1
	}
	return b.String(), nil
}

func searchString(s Search) string {
	str := Location{Path: "/", Search: s}.String()
	if i := strings.IndexByte(str, '?'); i >= 0 {
		if j := strings.IndexByte(str, '#'); j > i {
			return str[i+1 : j]
		}
		return str[i+1:]
	}
	return ""
}

func validateTarget(loc Location) error {
	if loc.Path == "" || loc.Path[0] != '/' {
		return fmt.Errorf("relative redirect target %q is not supported", loc.Path)
	}
	if strings.HasPrefix(loc.Path, "//") || strings.Contains(loc.Path, "://") {
		return fmt.Errorf("external redirect target %q is not supported", loc.Path)
	}
	if _, err := ParseLocation(loc.String()); err != nil {
		return err
	}
	return nil
}

func (r *Router) runNav(ctx context.Context, loc Location, mode writeMode, adopted bool) error {
	return r.runNavWithFlags(ctx, loc, mode, adopted, navFlags{})
}

func (r *Router) runNavWithFlags(ctx context.Context, loc Location, mode writeMode, adopted bool, flags navFlags) error {
	r.mu.Lock()
	if r.closed.Load() {
		r.mu.Unlock()
		return &ConfigError{Op: "navigation", Err: errors.New("router is closed")}
	}
	canonical := loc.String()
	if !flags.forceReload && r.state == StateCommitted && canonical == r.loc.String() {
		// Same-location navigation is a no-op.
		r.mu.Unlock()
		return nil
	}
	if r.state == StateFailed && canonical == r.loc.String() {
		// Navigation to the failed location is a retry.
		adopted = true
	}
	if old := r.active; old != nil {
		old.superseded.Store(true)
		old.cancel()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	tctx, cancel := transitionContext(r.rootCtx, ctx)
	t := &transition{seq: r.seq + 1, ctx: tctx, cancel: cancel}
	r.seq++
	r.active = t
	if adopted {
		t.wrote = true // the entry already exists
		r.loc = loc
	}
	r.mu.Unlock()

	// A caller deadline is already propagated by transitionContext; cancelling
	// from the Done goroutine in that case would downgrade DeadlineExceeded to
	// Canceled. Only explicit caller cancellation needs forwarding.
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		go func() {
			select {
			case <-ctx.Done():
				cancel()
			case <-tctx.Done():
			}
		}()
	}

	err := r.lifecycle(t, loc, mode, adopted, flags)
	r.finish(t)
	return err
}

func transitionContext(root, caller context.Context) (context.Context, context.CancelFunc) {
	if dl, ok := caller.Deadline(); ok {
		return context.WithDeadline(root, dl)
	}
	if dl, ok := root.Deadline(); ok {
		return context.WithDeadline(root, dl)
	}
	return context.WithCancel(root)
}

func (r *Router) finish(t *transition) {
	r.mu.Lock()
	if r.active == t {
		r.active = nil
	}
	for _, ch := range r.waiters {
		close(ch)
	}
	r.waiters = nil
	r.mu.Unlock()
}

func (r *Router) write(t *transition, loc Location, mode writeMode, adopted bool) error {
	if adopted && !t.wrote {
		return nil
	}
	r.mu.Lock()
	state := r.state
	r.mu.Unlock()
	replace := mode == writeReplace || t.replaceNext || state == StatePending ||
		state == StateFailed || state == StateRedirecting
	var err error
	if replace {
		err = r.hist.Replace(loc)
	} else {
		err = r.hist.Push(loc)
	}
	if err != nil {
		return &HistoryError{Op: "write", Err: err}
	}
	t.wrote = true
	t.replaceNext = false
	return nil
}

func (r *Router) lifecycle(t *transition, loc Location, mode writeMode, adopted bool, flags navFlags) error {
	for {
		if t.superseded.Load() {
			return nil
		}
		if err := validateTarget(loc); err != nil {
			return r.fail(t, &ConfigError{Op: "redirect target", Err: err}, nil)
		}
		canonical := loc.String()
		// Hop paths are redacted: query values never enter a loop error.
		t.hops = append(t.hops, loc.Path)
		if t.redirects >= maxRedirects || (len(t.hops) > 1 && t.hops[len(t.hops)-1] == t.hops[len(t.hops)-2]) {
			return r.fail(t, &RedirectLoopError{Hops: t.hops, Limit: maxRedirects}, nil)
		}
		if canonical == t.pendingLoc.String() && len(t.hops) > 1 {
			return r.fail(t, &RedirectLoopError{Hops: t.hops, Limit: maxRedirects}, nil)
		}

		mr, err := Match(r.patterns, loc)
		if err != nil {
			return r.fail(t, &NavigationError{Op: "match", Err: err}, nil)
		}
		if mr.NotFound || len(mr.Chain) == 0 {
			if !t.wrote || t.replaceNext {
				if err := r.write(t, loc, mode, adopted); err != nil {
					return r.fail(t, err, nil)
				}
			}
			r.setState(t, StateNotFound, loc, nil, nil)
			return nil
		}

		next, err := r.buildMatch(loc, mr, flags.noRetain)
		if err != nil {
			return r.fail(t, err, nil)
		}
		if !t.wrote || t.replaceNext {
			if err := r.write(t, loc, mode, adopted); err != nil {
				return r.fail(t, err, nil)
			}
		}

		t.pendingLoc = loc
		// Pre-flight succeeded: notify Pending before any loader runs, even
		// when every route turns out to need no loading.
		r.setState(t, StatePending, loc, next, nil)
		if !next.Pending() {
			r.setState(t, StateCommitted, loc, next, nil)
			return nil
		}

		out := r.runLoadersWithOptions(t, next, flags.bypassCache)
		switch out.kind {
		case loadDone:
			if r.setState(t, StateCommitted, loc, next, nil) {
				r.scheduleSWR(next, out.swr)
			}
			return nil
		case loadFailed:
			return r.fail(t, loadFailureError(next), next)
		case loadDeadline:
			return r.fail(t, out.err, next)
		case loadRedirect:
			t.redirects++
			t.replaceNext = true
			r.setState(t, StateRedirecting, loc, nil, nil)
			// Redirect target search replaces, never merges.
			loc = out.redirect.To
			continue
		case loadCancelled:
			return nil
		}
	}
}

func (r *Router) setState(t *transition, state State, loc Location, m *MatchState, err error) bool {
	r.mu.Lock()
	if r.active != t {
		r.mu.Unlock()
		return false
	}
	r.state = state
	r.loc = loc
	if m != nil {
		r.match = m
	}
	if state == StateCommitted {
		r.committed = m
	}
	snapshot := m.clone()
	seq := r.seq
	r.mu.Unlock()

	tr := Transition{Seq: seq, Notification: Notification{State: state, Location: loc, Match: snapshot, Err: err}}
	r.send(tr)
	return true
}

func (r *Router) fail(t *transition, err error, m *MatchState) error {
	r.mu.Lock()
	if r.active != t {
		r.mu.Unlock()
		return err
	}
	r.state = StateFailed
	if m != nil {
		r.match = m
	}
	loc := r.loc
	var snapshot *MatchState
	if m != nil {
		snapshot = m.clone()
	}
	seq := r.seq
	r.mu.Unlock()
	r.send(Transition{Seq: seq, Notification: Notification{State: StateFailed, Location: loc, Match: snapshot, Err: err}})
	return err
}

func (r *Router) send(tr Transition) {
	if r.closed.Load() {
		return
	}
	batch := []Transition{tr}
	select {
	case r.notify <- batch:
	default:
		go func() { r.notify <- batch }()
	}
}

// localHistory is the dependency-free default history sink. Concrete
// implementations live in the history package; the core cannot import them.
type localHistory struct {
	mu      sync.Mutex
	entries []Location
	index   int
	pending *Change
}

func newLocalHistory(initial Location) *localHistory {
	return &localHistory{entries: []Location{initial}, index: 0}
}

func (h *localHistory) Current() Location {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.entries[h.index]
}

func (h *localHistory) Push(loc Location) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = append(h.entries[:h.index+1], loc)
	h.index++
	h.pending = &Change{Kind: ChangePush, Location: loc}
	return nil
}

func (h *localHistory) Replace(loc Location) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries[h.index] = loc
	h.pending = &Change{Kind: ChangeReplace, Location: loc}
	return nil
}

func (h *localHistory) Go(delta int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := h.index + delta
	if next < 0 {
		next = 0
	}
	if next >= len(h.entries) {
		next = len(h.entries) - 1
	}
	h.index = next
	kind := ChangeGo
	if delta == -1 {
		kind = ChangeBack
	} else if delta == 1 {
		kind = ChangeForward
	}
	h.pending = &Change{Kind: kind, Location: h.entries[h.index], Delta: delta}
	return nil
}

func (h *localHistory) TakeChange() (Change, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending == nil {
		return Change{}, false
	}
	c := *h.pending
	h.pending = nil
	return c, true
}
