package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
)

// canonicalNode serializes a route's validated params and search using the
// URL core's byte-stable canonical Location serializer. It is the retention
// key: decoded application values need not be comparable.
func canonicalNode(n MatchNode) string {
	parts := make([]string, 0, len(n.Params)*2)
	for _, p := range n.Params {
		parts = append(parts, p.Key, p.Value)
	}
	return Location{Path: "/" + strings.Join(parts, "/"), Search: n.Search}.String()
}

func isAncestor(ancestor, node *routeBase) bool {
	for p := node.parent; p != nil; p = p.parent {
		if p == ancestor {
			return true
		}
	}
	return false
}

func entryForRM(m *MatchState, rm *RouteMatch) *matchEntry {
	for _, e := range m.entries {
		if e.rm == rm {
			return e
		}
	}
	return nil
}

// buildMatch validates and decodes the whole chain before any loader starts.
// Unchanged ancestors are retained from the router's current match.
func (r *Router) buildMatch(loc Location, mr MatchResult) (*MatchState, error) {
	m := &MatchState{Location: loc, entries: make(map[*routeBase]*matchEntry, len(mr.Chain))}
	r.mu.Lock()
	prev, state := r.committed, r.state
	r.mu.Unlock()
	// A failed entry keeps its partial match for retention until the next
	// navigation replaces it.
	if state == StateFailed && r.match != nil {
		prev = r.match
	}
	for _, node := range mr.Chain {
		b := r.byID[node.ID]
		if b == nil {
			return nil, &ConfigError{Op: "matched route ID", Err: fmt.Errorf("unknown route %q", node.ID)}
		}
		raw := RawRouteData{Params: node.Params, Search: node.Search}
		var data any
		if b.decodeFn != nil {
			var err error
			data, err = b.decodeFn(raw)
			if err != nil {
				return nil, &NavigationError{
					RouteID: b.id,
					Pattern: b.pattern,
					Op:      "decode",
					Err:     err,
				}
			}
		}

		canonical := canonicalNode(node)
		status := StatusPending
		if prev != nil {
			if pe := prev.entry(b); pe != nil && pe.canonical == canonical && pe.rm.Status == StatusReady {
				status = StatusRetained
			}
		}
		rm := &RouteMatch{
			RouteID:  b.id,
			FullPath: b.pattern,
			Params:   node.Params,
			Search:   node.Search,
			Status:   status,
		}
		e := &matchEntry{route: b, rm: rm, canonical: canonical, decoded: data, hasDecoded: true}
		if status == StatusRetained {
			e.decoded, e.hasDecoded, e.loaderData, e.hasLoaderData = peData(prev, b)
		} else if b.loader == nil {
			// A route without a loader is ready as soon as decoding succeeds.
			rm.Status = StatusReady
		}
		m.entries[b] = e
		m.Chain = append(m.Chain, rm)
	}
	return m, nil
}

func peData(m *MatchState, b *routeBase) (any, bool, any, bool) {
	if m == nil {
		return nil, false, nil, false
	}
	e := m.entry(b)
	if e == nil {
		return nil, false, nil, false
	}
	return e.decoded, e.hasDecoded, e.loaderData, e.hasLoaderData
}

type loadOutcomeKind uint8

const (
	loadDone loadOutcomeKind = iota
	loadFailed
	loadRedirect
	loadCancelled
	loadDeadline
)

type loadOutcome struct {
	kind     loadOutcomeKind
	redirect *Redirect
	err      error
	inFlight []string
}

type loadResult struct {
	idx int
	out LoaderOutput[any]
	err error
}

// runLoaders executes every pending loader in the chain. A loader starts once
// all of its typed-tree ancestors in the chain are ready; unrelated entries
// are gated independently so sibling subtrees run concurrently.
func (r *Router) runLoaders(t *transition, m *MatchState) loadOutcome {
	n := len(m.Chain)
	entries := make([]*matchEntry, n)
	for i, rm := range m.Chain {
		entries[i] = entryForRM(m, rm)
	}
	statuses := make([]RouteStatus, n)
	for i, e := range entries {
		statuses[i] = e.rm.Status
	}

	deps := make([][]int, n)
	for i := range entries {
		for j := 0; j < i; j++ {
			if isAncestor(entries[j].route, entries[i].route) {
				deps[i] = append(deps[i], j)
			}
		}
	}

	results := make(chan loadResult, n)
	started := make([]bool, n)
	remaining := 0

	launch := func(i int) {
		started[i] = true
		remaining++
		e := entries[i]
		spec := e.route.loader
		data := e.decoded
		go func() {
			if err := t.ctx.Err(); err != nil {
				results <- loadResult{idx: i, err: err}
				return
			}
			var stack []byte
			defer func() {
				if p := recover(); p != nil {
					if stack == nil {
						stack = debug.Stack()
					}
					log.Printf("less-router: loader panic in route %q: %v\n%s", e.route.id, p, stack)
					results <- loadResult{idx: i, err: &LoaderPanicError{RouteID: e.route.id, Panic: p, Stack: stack}}
				}
			}()
			out, err := spec.run(t.ctx, loaderInputAny{Location: m.Location, Data: data, Match: m})
			results <- loadResult{idx: i, out: out, err: err}
		}()
	}

	var checkContext func() (loadOutcome, bool)
	checkContext = func() (loadOutcome, bool) {
		if t.superseded.Load() {
			return loadOutcome{kind: loadCancelled}, true
		}
		err := t.ctx.Err()
		if err == nil {
			return loadOutcome{}, false
		}
		if errors.Is(err, context.DeadlineExceeded) {
			var inFlight []string
			for i := 0; i < n; i++ {
				if started[i] && statuses[i] == StatusPending {
					inFlight = append(inFlight, entries[i].route.id)
				}
			}
			return loadOutcome{kind: loadDeadline, err: &DeadlineError{Routes: inFlight, Err: err}, inFlight: inFlight}, true
		}
		// Caller cancellation or shutdown: abandon silently.
		return loadOutcome{kind: loadCancelled}, true
	}

	launchReady := func() {
		for i := 0; i < n; i++ {
			if started[i] || statuses[i] != StatusPending {
				continue
			}
			blocked, failedDep := false, false
			for _, d := range deps[i] {
				switch statuses[d] {
				case StatusReady, StatusRetained:
				case StatusFailed, StatusNotRun:
					failedDep = true
				default:
					blocked = true
				}
			}
			if failedDep {
				statuses[i] = StatusNotRun
				entries[i].rm.Status = StatusNotRun
				continue
			}
			if !blocked {
				launch(i)
			}
		}
	}

	launchReady()
	for remaining > 0 {
		select {
		case <-t.ctx.Done():
			if out, ok := checkContext(); ok {
				return out
			}
		case res := <-results:
			remaining--
			if out, ok := checkContext(); ok {
				return out
			}
			e := entries[res.idx]
			if res.out.Redirect != nil {
				return loadOutcome{kind: loadRedirect, redirect: res.out.Redirect}
			}
			if res.err != nil {
				statuses[res.idx] = StatusFailed
				e.rm.Status = StatusFailed
				e.rm.Err = res.err
			} else {
				statuses[res.idx] = StatusReady
				e.rm.Status = StatusReady
				e.loaderData = res.out.Data
				e.hasLoaderData = true
			}
			launchReady()
		}
	}
	if out, ok := checkContext(); ok {
		return out
	}
	for _, s := range statuses {
		if s == StatusFailed || s == StatusNotRun {
			return loadOutcome{kind: loadFailed}
		}
	}
	return loadOutcome{kind: loadDone}
}
