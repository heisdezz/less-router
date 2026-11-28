package core

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
)

// State is the observable state of the router after a notification.
type State uint8

const (
	StateIdle State = iota
	StateCommitted
	StatePending
	StateRedirecting
	StateFailed
	StateNotFound
)

func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateCommitted:
		return "committed"
	case StatePending:
		return "pending"
	case StateRedirecting:
		return "redirecting"
	case StateFailed:
		return "failed"
	case StateNotFound:
		return "not-found"
	default:
		return fmt.Sprintf("State(%d)", s)
	}
}

// RouteStatus is the per-route loader status. Chain-level pending is derived
// with MatchState.Pending.
type RouteStatus uint8

const (
	StatusPending RouteStatus = iota
	StatusReady
	StatusFailed
	StatusNotRun
	StatusRetained
)

func (s RouteStatus) String() string {
	switch s {
	case StatusPending:
		return "pending"
	case StatusReady:
		return "ready"
	case StatusFailed:
		return "failed"
	case StatusNotRun:
		return "not-run"
	case StatusRetained:
		return "retained"
	default:
		return fmt.Sprintf("RouteStatus(%d)", s)
	}
}

// RouteMatch is the publicly visible state of one matched route.
type RouteMatch struct {
	RouteID  string
	FullPath string
	Params   []Pair
	Search   Search
	Status   RouteStatus
	Err      error
}

type matchEntry struct {
	route         *routeBase
	rm            *RouteMatch
	decoded       any // validated URL data D
	hasDecoded    bool
	loaderData    any // loader result R
	hasLoaderData bool
	canonical     string
}

// MatchState is an immutable snapshot of a matched chain plus per-route
// loader state. It is named MatchState because the URL core already exports
// the function core.Match.
type MatchState struct {
	Location Location
	Chain    []*RouteMatch
	entries  map[*routeBase]*matchEntry
}

func (m *MatchState) entry(b *routeBase) *matchEntry {
	if m == nil || b == nil {
		return nil
	}
	return m.entries[b]
}

// Pending reports whether any route is pending or not-run.
func (m *MatchState) Pending() bool {
	if m == nil {
		return false
	}
	for _, rm := range m.Chain {
		if rm.Status == StatusPending || rm.Status == StatusNotRun {
			return true
		}
	}
	return false
}

// Status returns the status of the route addressed by a typed handle.
func (m *MatchState) Status(route Node) (RouteStatus, bool) {
	if m == nil || route == nil {
		return StatusNotRun, false
	}
	e := m.entry(route.node())
	if e == nil {
		return StatusNotRun, false
	}
	return e.rm.Status, true
}

// ErrorAt returns the failure attached to a route, if any.
func (m *MatchState) ErrorAt(route Node) (error, bool) {
	if m == nil || route == nil {
		return nil, false
	}
	e := m.entry(route.node())
	if e == nil || e.rm.Err == nil {
		return nil, false
	}
	return e.rm.Err, true
}

// clone makes an immutable notification snapshot. Loader results are written
// into the live match by the coordinator only; a clone freezes what a
// subscriber sees at notification time.
func (m *MatchState) clone() *MatchState {
	if m == nil {
		return nil
	}
	c := &MatchState{Location: m.Location, entries: make(map[*routeBase]*matchEntry, len(m.entries))}
	origToClone := make(map[*matchEntry]*matchEntry, len(m.entries))
	byRM := make(map[*RouteMatch]*matchEntry, len(m.entries))
	for b, e := range m.entries {
		rm := *e.rm
		ce := &matchEntry{route: e.route, rm: &rm, decoded: e.decoded, hasDecoded: e.hasDecoded,
			loaderData: e.loaderData, hasLoaderData: e.hasLoaderData, canonical: e.canonical}
		c.entries[b] = ce
		origToClone[e] = ce
		byRM[e.rm] = e
	}
	c.Chain = make([]*RouteMatch, len(m.Chain))
	for i, rm := range m.Chain {
		if orig := byRM[rm]; orig != nil {
			c.Chain[i] = origToClone[orig].rm
		}
	}
	return c
}

// RouteContext is the minimal render context handed to views.
type RouteContext struct {
	Match    *MatchState
	Location Location
}

// Notification is one immutable state snapshot delivered to subscribers.
type Notification struct {
	State    State
	Location Location
	Match    *MatchState
	Err      error
}

// Transition adds sequence metadata to a Notification.
type Transition struct {
	Seq uint64
	Notification
}

// ChangeKind is the kind of a frame-time history change notification.
type ChangeKind uint8

const (
	ChangePush ChangeKind = iota
	ChangeReplace
	ChangeBack
	ChangeForward
	ChangeGo
)

func (k ChangeKind) String() string {
	switch k {
	case ChangePush:
		return "push"
	case ChangeReplace:
		return "replace"
	case ChangeBack:
		return "back"
	case ChangeForward:
		return "forward"
	case ChangeGo:
		return "go"
	default:
		return fmt.Sprintf("ChangeKind(%d)", k)
	}
}

// Change is a frame-time history notification. No goroutine subscription is
// required: the adapter polls TakeChange once per frame.
type Change struct {
	Kind     ChangeKind
	Location Location
	Delta    int
}

// transition is the private state of one navigation attempt. It survives
// redirect hops under the same sequence number.
type transition struct {
	seq         uint64
	redirects   int
	hops        []string
	ctx         context.Context
	cancel      context.CancelFunc
	superseded  atomic.Bool
	wrote       bool
	replaceNext bool
	pendingLoc  Location
}

// NavigationError is a failure attached to a route (decode/validation,
// unknown route ID, invalid loader input). Query values from the URL core are
// already redacted by that core; this error never synthesizes a secret.
type NavigationError struct {
	RouteID string
	Pattern string
	Value   string
	Op      string
	Err     error
}

func (e *NavigationError) Error() string {
	var b strings.Builder
	b.WriteString("less-router: ")
	if e.Op != "" {
		b.WriteString(e.Op)
		b.WriteString(" ")
	}
	if e.RouteID != "" {
		b.WriteString("route ")
		b.WriteString(e.RouteID)
		if e.Pattern != "" {
			b.WriteString(" (")
			b.WriteString(e.Pattern)
			b.WriteString(")")
		}
		b.WriteString(": ")
	}
	if e.Value != "" {
		b.WriteString("value ")
		b.WriteString(e.Value)
		b.WriteString(": ")
	}
	if e.Err != nil {
		b.WriteString(e.Err.Error())
	} else {
		b.WriteString("failed")
	}
	return b.String()
}

func (e *NavigationError) Unwrap() error { return e.Err }

// LoaderPanicError converts a recovered loader panic into a typed failure.
type LoaderPanicError struct {
	RouteID string
	Panic   any
	Stack   []byte
}

func (e *LoaderPanicError) Error() string {
	return fmt.Sprintf("less-router: loader for route %q panicked: %v", e.RouteID, e.Panic)
}

func (e *LoaderPanicError) Unwrap() error {
	if err, ok := e.Panic.(error); ok {
		return err
	}
	return nil
}

// RedirectLoopError reports a redirect cycle, with query values redacted.
type RedirectLoopError struct {
	Hops  []string
	Limit int
}

func (e *RedirectLoopError) Error() string {
	return fmt.Sprintf("less-router: redirect loop after %d hops: %s", len(e.Hops), strings.Join(e.Hops, " -> "))
}

// LoadError is the transition-level failure reported when one or more
// loaders failed. Per-route errors remain attached in the match.
type LoadError struct {
	Routes []string
	Err    error
}

func (e *LoadError) Error() string {
	return fmt.Sprintf("less-router: loader failed for routes: %s", strings.Join(e.Routes, ", "))
}

func (e *LoadError) Unwrap() error { return e.Err }

func loadFailureError(m *MatchState) error {
	if m == nil {
		return &LoadError{Routes: []string{"unknown"}}
	}
	var routes []string
	var first error
	for _, rm := range m.Chain {
		if rm.Status == StatusFailed && rm.Err != nil {
			routes = append(routes, rm.RouteID)
			if first == nil {
				first = rm.Err
			}
		}
	}
	return &LoadError{Routes: routes, Err: first}
}

// DeadlineError reports an expired transition deadline.
type DeadlineError struct {
	Routes []string
	Err    error
}

func (e *DeadlineError) Error() string {
	return fmt.Sprintf("less-router: navigation deadline exceeded with routes in flight: %s", strings.Join(e.Routes, ", "))
}

func (e *DeadlineError) Unwrap() error { return e.Err }

// ConfigError is a programming/configuration error (bad target, relative or
// external redirect, unknown route ID). It is never a loader failure.
type ConfigError struct {
	Op  string
	Err error
}

func (e *ConfigError) Error() string {
	return fmt.Sprintf("less-router: invalid %s: %v", e.Op, e.Err)
}

func (e *ConfigError) Unwrap() error { return e.Err }

// HistoryError reports a failed history write. The reported location stays
// unchanged when this error is returned.
type HistoryError struct {
	Op  string
	Err error
}

func (e *HistoryError) Error() string {
	return fmt.Sprintf("less-router: history %s failed: %v", e.Op, e.Err)
}

func (e *HistoryError) Unwrap() error { return e.Err }
