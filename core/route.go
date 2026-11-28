// Package core implements the route tree, URL contract consumer, and the
// navigation/loader state machine. It has no MyGo or browser dependencies.
package core

import (
	"context"
	"fmt"
	"time"
)

// RouteKind identifies how a route contributes to the URL.
type RouteKind uint8

const (
	KindRoot RouteKind = iota
	KindPath
	KindIndex
	KindLayout
	KindCatchAll
)

func (k RouteKind) String() string {
	switch k {
	case KindRoot:
		return "root"
	case KindPath:
		return "path"
	case KindIndex:
		return "index"
	case KindLayout:
		return "layout"
	case KindCatchAll:
		return "catch-all"
	default:
		return fmt.Sprintf("RouteKind(%d)", k)
	}
}

// Node is the sealed interface for anything that can be a child of a route.
// Only *Route[D] implements it.
type Node interface{ node() *routeBase }

// routeBase is the non-generic part of a route. It allows a heterogeneous
// tree to be walked without reflection and provides the identity used as a
// typed key in a MatchState.
type routeBase struct {
	id       string
	kind     RouteKind
	segment  string // relative pattern contribution ("" for pathless routes)
	pattern  string // full composed pattern, for diagnostics
	decodeFn func(RawRouteData) (any, error)
	children []*routeBase
	parent   *routeBase
	frozen   bool
	loader   *loaderSpec
	view     func(*RouteContext, any) any
}

func (b *routeBase) node() *routeBase { return b }

// Route[D] is simultaneously the tree node, the typed key for reading decoded
// data from a match, and the anchor for loaders and views.
type Route[D any] struct {
	*routeBase
	decode Decode[D]
}

// Decode converts the raw, validated URL data for a route into its typed D.
type Decode[D any] func(RawRouteData) (D, error)

// NoData is the decoder for routes that carry no URL state.
func NoData(RawRouteData) (struct{}, error) { return struct{}{}, nil }

// RawRouteData is the validated input given to a decoder. Params and Search
// are the pairs contributed by this route as reported by the matcher.
type RawRouteData struct {
	Params []Pair
	Search Search
}

// Param returns the first decoded value for a named path parameter.
func (r RawRouteData) Param(name string) (string, bool) {
	for _, p := range r.Params {
		if p.Key == name {
			return p.Value, true
		}
	}
	return "", false
}

// ParamAll returns every decoded value for a named path parameter.
func (r RawRouteData) ParamAll(name string) []string {
	var out []string
	for _, p := range r.Params {
		if p.Key == name {
			out = append(out, p.Value)
		}
	}
	return out
}

// SearchValue returns the first decoded value for a search key.
func (r RawRouteData) SearchValue(key string) (string, bool) {
	for _, p := range r.Search.Pairs {
		if p.Key == key {
			return p.Value, true
		}
	}
	return "", false
}

// SearchAll returns every decoded value for a search key (duplicate keys are
// preserved by the URL core).
func (r RawRouteData) SearchAll(key string) []string {
	var out []string
	for _, p := range r.Search.Pairs {
		if p.Key == key {
			out = append(out, p.Value)
		}
	}
	return out
}

func eraseDecode[D any](fn Decode[D]) func(RawRouteData) (any, error) {
	if fn == nil {
		return func(RawRouteData) (any, error) { return struct{}{}, nil }
	}
	return func(raw RawRouteData) (any, error) { return fn(raw) }
}

func newRoute[D any](kind RouteKind, id, segment string, decode Decode[D], children []Node) *Route[D] {
	b := &routeBase{
		id:       id,
		kind:     kind,
		segment:  segment,
		decodeFn: eraseDecode(decode),
	}
	r := &Route[D]{routeBase: b, decode: decode}
	for _, c := range children {
		if c != nil {
			b.children = append(b.children, c.node())
		}
	}
	return r
}

// Root creates the single root route.
func Root[D any](id string, decode Decode[D], children ...Node) *Route[D] {
	return newRoute(KindRoot, id, "", decode, children)
}

// Path creates a route contributing one or more relative segments.
// Parameters are written inside the segment, e.g. "projects/{projectID}".
func Path[D any](id, segment string, decode Decode[D], children ...Node) *Route[D] {
	return newRoute(KindPath, id, segment, decode, children)
}

// Index creates a leaf route matching its parent's path exactly.
func Index[D any](id string, decode Decode[D]) *Route[D] {
	return newRoute(KindIndex, id, "", decode, nil)
}

// Layout creates a pathless route that can have children.
func Layout[D any](id string, decode Decode[D], children ...Node) *Route[D] {
	return newRoute(KindLayout, id, "", decode, children)
}

// CatchAll creates a leaf route matching the remaining path.
func CatchAll[D any](id string, decode Decode[D]) *Route[D] {
	return newRoute(KindCatchAll, id, "{rest...}", decode, nil)
}

// Add appends children to an unfrozen route. It panics, naming the route ID,
// if called after New has frozen the tree.
func (r *Route[D]) Add(children ...Node) *Route[D] {
	if r.frozen {
		panic(fmt.Sprintf("less-router: route %q is frozen; Add after New is not allowed", r.id))
	}
	for _, c := range children {
		if c != nil {
			r.children = append(r.children, c.node())
		}
	}
	return r
}

// ID returns the route's stable diagnostic ID.
func (r *Route[D]) ID() string { return r.id }

// Kind returns the route kind.
func (r *Route[D]) Kind() RouteKind { return r.kind }

// Data reads this route's decoded value from a match. ok is false when the
// route is absent from the match or has not produced data yet.
func (r *Route[D]) Data(m *MatchState) (D, bool) {
	var zero D
	if m == nil {
		return zero, false
	}
	e := m.entry(r.routeBase)
	if e == nil || !e.hasDecoded {
		return zero, false
	}
	d, ok := e.decoded.(D)
	if !ok {
		return zero, false
	}
	return d, true
}

// LoaderOutput is the non-error outcome of a loader. A redirect is a value,
// never an error.
type LoaderOutput[R any] struct {
	Data     R
	Redirect *Redirect
}

// Redirect requests a new location. It deliberately does not implement error.
type Redirect struct {
	To      Location
	Replace bool
}

// LoadInput is the typed input given to a loader.
type LoadInput[D any] struct {
	Location Location
	Data     D
	Match    *MatchState
}

type loaderInputAny struct {
	Location Location
	Data     any
	Match    *MatchState
}

type loaderSpec struct {
	route          *routeBase
	run            func(context.Context, loaderInputAny) (LoaderOutput[any], error)
	policyDisabled bool
	hasStaleTime   bool
	staleTime      time.Duration
	hasMaxAge      bool
	maxAge         time.Duration
	encode         func(any) ([]byte, error)
	decode         func([]byte) (any, error)
}

// LoaderRef is the typed handle for a loader's result.
type LoaderRef[R any] struct{ route *routeBase }

// WithLoader attaches a loader to r and returns a typed reference to its
// result. It is a free function because methods cannot introduce R.
func WithLoader[D, R any](r *Route[D], fn func(context.Context, LoadInput[D]) (LoaderOutput[R], error), opts ...LoaderOption) *LoaderRef[R] {
	spec := &loaderSpec{
		route:  r.routeBase,
		encode: defaultJSONEncode[R](r.id),
		decode: defaultJSONDecode[R](),
	}
	spec.run = func(ctx context.Context, in loaderInputAny) (LoaderOutput[any], error) {
		d, ok := in.Data.(D)
		if !ok {
			return LoaderOutput[any]{}, fmt.Errorf("less-router: loader input for route %q has wrong type", r.id)
		}
		out, err := fn(ctx, LoadInput[D]{Location: in.Location, Data: d, Match: in.Match})
		if err != nil {
			return LoaderOutput[any]{}, err
		}
		return LoaderOutput[any]{Data: out.Data, Redirect: out.Redirect}, nil
	}
	for _, opt := range opts {
		if opt != nil {
			opt(spec)
		}
	}
	r.loader = spec
	return &LoaderRef[R]{route: r.routeBase}
}

// Get reads the loader result from a match. ok is false when the route is
// absent or the loader has not produced a value.
func (l *LoaderRef[R]) Get(m *MatchState) (R, bool) {
	var zero R
	if l == nil || m == nil {
		return zero, false
	}
	e := m.entry(l.route)
	if e == nil || !e.hasLoaderData {
		return zero, false
	}
	v, ok := e.loaderData.(R)
	if !ok {
		return zero, false
	}
	return v, true
}

// RouteID returns the ID of the route this loader is attached to.
func (l *LoaderRef[R]) RouteID() string {
	if l == nil || l.route == nil {
		return ""
	}
	return l.route.id
}

// WithView attaches a render callback whose result is opaque to the core.
func WithView[D, V any](r *Route[D], fn func(*RouteContext, D) V) *Route[D] {
	r.view = func(rc *RouteContext, d any) any {
		typed, ok := d.(D)
		if !ok {
			return nil
		}
		return fn(rc, typed)
	}
	return r
}

// View invokes the attached view callback, if any.
func (r *Route[D]) View(rc *RouteContext) any {
	if r.view == nil {
		return nil
	}
	d, _ := r.Data(rc.Match)
	return r.view(rc, d)
}
