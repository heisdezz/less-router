// Package mygo is the native-UI adapter between less-router/core and MyGo's
// github.com/egoist/mygo/ui. It never leaks MyGo types into the core: all
// *ui.Router access here is main-thread-only, matching MyGo's contract.
package mygo

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"less-router/core"
	"less-router/history"
)

// History is a history view over a *ui.Router. ui.Router owns the physical
// entries (capped at 100 entries with the 10 pages nearest the shown one
// keeping their element state); this type only reads and drives it. The stack
// is not persisted, so no restorable back/forward stack is promised.
//
// Programmatic writes come from the core. Native actions (ui.Link clicks and
// back/forward keys) write straight to ui.Router; Poll detects those at frame
// time and reports them through TakeChange so the adapter can Adopt them
// after commit.
//
// All methods are main-thread-only.
type History struct {
	router *ui.Router

	mu      sync.Mutex
	seen    string        // last raw ui.Router location we observed
	last    core.Location // last successfully parsed location
	pending *core.Change  // external change awaiting frame-time adoption
	gen     uint64        // bumps whenever the committed location changes
}

var _ history.History = (*History)(nil)

// NewHistory wraps r. The router must be the main router of its window.
func NewHistory(r *ui.Router) *History {
	if r == nil {
		r = ui.NewRouter("/")
	}
	raw := r.Location()
	loc, err := core.ParseLocation(raw)
	if err != nil {
		loc = core.Location{Path: "/"}
	}
	return &History{router: r, seen: raw, last: loc}
}

// Router exposes the underlying router for ui.BackButton, ui.ForwardButton
// and native-style back/forward bindings.
func (h *History) Router() *ui.Router { return h.router }

// Current implements history.History. A malformed raw location cannot be
// represented by core.Location; the last good location is reported instead
// and the parse error is observable through ParseError on a later Poll.
func (h *History) Current() core.Location {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.last
}

// Push implements history.History with a canonical core serialization.
func (h *History) Push(loc core.Location) error {
	return h.write(loc, false)
}

// Replace implements history.History with a canonical core serialization.
func (h *History) Replace(loc core.Location) error {
	return h.write(loc, true)
}

func (h *History) write(loc core.Location, replace bool) error {
	raw := loc.String()
	if replace {
		h.router.Replace(raw)
	} else {
		h.router.Push(raw)
	}
	h.mu.Lock()
	h.seen = h.router.Location()
	h.last = loc
	h.gen++
	h.mu.Unlock()
	return nil
}

// Go implements history.History. delta < 0 goes back, delta > 0 forward;
// ui.Router clamps at both ends.
func (h *History) Go(delta int) error {
	h.router.Go(delta)
	h.mu.Lock()
	h.seen = h.router.Location()
	if loc, err := core.ParseLocation(h.seen); err == nil {
		h.last = loc
	}
	h.gen++
	h.mu.Unlock()
	return nil
}

// Back and Forward are conveniences for native buttons and tests. They move
// ui.Router only; use core.Router.Pop to adopt the new entry with its loaders.
func (h *History) Back()    { h.router.Back() }
func (h *History) Forward() { h.router.Forward() }

// Poll observes the committed ui.Router location once per frame. A change
// that did not come from this History (a ui.Link click or a back/forward key)
// is queued as an external Change for frame-time adoption.
func (h *History) Poll() {
	raw := h.router.Location()
	h.mu.Lock()
	defer h.mu.Unlock()
	if raw == h.seen {
		return
	}
	h.seen = raw
	h.gen++
	loc, err := core.ParseLocation(raw)
	if err != nil {
		return
	}
	h.last = loc
	h.pending = &core.Change{Kind: core.ChangeGo, Location: loc}
}

// TakeChange implements history.History: it returns the pending external
// change and clears it. Core writes are not reported — the router that made
// them already ran the lifecycle.
func (h *History) TakeChange() (history.Change, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending == nil {
		return history.Change{}, false
	}
	c := *h.pending
	h.pending = nil
	return c, true
}

// Generation is the adapter-owned supersession counter. A loader result
// captured at generation g is stale once Generation() != g.
func (h *History) Generation() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gen
}

// Deliver commits fn on the main thread only while gen is still current.
// Loader goroutines must re-enter through Window.Update or mygo.RunOnMain and
// then call Deliver; a superseded result is silently dropped.
func (a *Adapter) Deliver(gen uint64, fn func()) bool {
	if a == nil || a.History == nil || gen != a.History.Generation() {
		return false
	}
	fn()
	return true
}
