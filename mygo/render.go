package mygo

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"less-router/core"
)

// View is the native render function. The core's opaque "any" view slot is
// narrowed to this type exactly once, in ViewRegistry, so app code never
// writes an assertion to any.
type View func(c *ui.Context, r *ui.Route, ctx ViewContext)

// ViewContext is the typed, read-only state handed to a narrow View. Status
// is per-route; chain-level pending is derived with core.MatchState.Pending.
type ViewContext struct {
	Match    *core.RouteMatch
	Location core.Location
	State    core.State
	Status   core.RouteStatus
	Err      error
	Leaf     bool
}

// ViewRegistry maps route IDs to opaque view callbacks. Register is generic,
// so app code names its own data type and never writes "any".
type ViewRegistry struct {
	views map[string]func(*core.RouteContext) any
}

// NewViewRegistry creates an empty registry.
func NewViewRegistry() *ViewRegistry { return &ViewRegistry{views: make(map[string]func(*core.RouteContext) any)} }

// Register attaches a typed core route's view to reg. Call it once per route
// after the tree is built (and after core.WithView has attached the view).
func Register[D any](reg *ViewRegistry, route *core.Route[D]) {
	if reg == nil || route == nil {
		return
	}
	if reg.views == nil {
		reg.views = make(map[string]func(*core.RouteContext) any)
	}
	reg.views[route.ID()] = func(rc *core.RouteContext) any { return route.View(rc) }
}

// lookup is the single narrowing boundary between core's opaque view slot
// and the MyGo node type. A nil slot or a wrong type is not a render error:
// the adapter falls back to a diagnostic label.
func (reg *ViewRegistry) lookup(id string, rc *core.RouteContext) (View, bool) {
	if reg == nil {
		return nil, false
	}
	get, ok := reg.views[id]
	if !ok || get == nil {
		return nil, false
	}
	v, ok := get(rc).(View) // the one and only any-assertion
	return v, ok && v != nil
}

// Adapter renders a core match chain inside a ui.Router. Create one per
// window, pass its History to core.WithHistory, and use View as the window's
// Content: ui.View(adapter.View).
type Adapter struct {
	Core    *core.Router
	History *History
	Views   *ViewRegistry

	// Pending, Error and NotFound override the default leaf presentation.
	Pending  View
	Error    View
	NotFound View

	// MatchErr renders a URL parse error at the leaf position.
	MatchErr func(c *ui.Context, r *ui.Route, err error)
}

// New builds an Adapter. It does not start the core router; call Start or
// let the first frame adopt the history's current entry.
func New(cr *core.Router, h *History, views *ViewRegistry) *Adapter {
	return &Adapter{Core: cr, History: h, Views: views}
}

// Start adopts the history's current entry (cold start).
func (a *Adapter) Start() error {
	if a == nil || a.Core == nil {
		return nil
	}
	return a.Core.Start()
}

// View is the frame entry point. It polls history for native (post-commit)
// navigation, adopts it, then renders the chain inside ui.Router.View. Do not
// mutate app state in the render callbacks: MyGo builds leaving pages too.
func (a *Adapter) View(c *ui.Context) {
	if a == nil || a.History == nil {
		return
	}
	a.History.Poll()
	for {
		ch, ok := a.History.TakeChange()
		if !ok {
			break
		}
		if a.Core != nil {
			// Link clicks and back/forward are already committed; adopt
			// without a history write. Failures keep that entry current.
			_ = a.Core.Adopt(ch.Location)
		}
	}
	a.History.Router().View(c, func(r *ui.Route) { a.Render(c, r) })
}

// Render renders the current core state at the given router page.
func (a *Adapter) Render(c *ui.Context, r *ui.Route) {
	if a == nil || r == nil {
		return
	}
	m, state := a.match()
	if state == core.StateNotFound || m == nil || len(m.Chain) == 0 {
		a.renderNotFound(c, r, m)
		return
	}
	a.renderChain(c, r, m, m.Chain, 0)
}

func (a *Adapter) match() (*core.MatchState, core.State) {
	if a.Core == nil {
		return nil, core.StateIdle
	}
	return a.Core.Current(), a.Core.State()
}

func (a *Adapter) renderNotFound(c *ui.Context, r *ui.Route, m *core.MatchState) {
	r.Title("Not found")
	ctx := ViewContext{State: core.StateNotFound, Leaf: true}
	if m != nil {
		ctx.Location = m.Location
	}
	if a.NotFound != nil {
		a.NotFound(c, r, ctx)
		return
	}
	ui.Text(c, "Not found: "+ctx.Location.Path)
}

// renderChain maps each layout to a path-consuming {name...} prefix via
// Route.View, so its MyGo element state survives as inner pages change. A
// root or pathless layout has an empty FullPath and uses /{rest...}, which
// consumes zero segments (G-13: verified to retain state in MyGo v0.10.0).
func (a *Adapter) renderChain(c *ui.Context, r *ui.Route, m *core.MatchState, chain []*core.RouteMatch, consumed int) {
	rm := chain[0]
	leaf := len(chain) == 1
	ctx := ViewContext{
		Match:    rm,
		Location: m.Location,
		State:    a.state(),
		Status:   rm.Status,
		Err:      rm.Err,
		Leaf:     leaf,
	}
	r.Title(rm.RouteID)
	a.renderNode(c, r, ctx, m)
	if leaf {
		return
	}

	pattern, next := layoutPattern(rm.FullPath, consumed)
	// Match is stateful in MyGo: call View immediately after it, before any
	// other Match on this Route. Never use Route.Param for decoding; the core
	// already decoded the params into ViewContext.Match.Params.
	if r.Match(pattern) {
		r.View(c, func(inner *ui.Route) {
			a.renderChain(c, inner, m, chain[1:], next)
		})
		return
	}
	ui.Text(c, "layout mismatch: "+pattern)
}

func (a *Adapter) state() core.State {
	if a.Core == nil {
		return core.StateIdle
	}
	return a.Core.State()
}

func (a *Adapter) renderNode(c *ui.Context, r *ui.Route, ctx ViewContext, m *core.MatchState) {
	var rc *core.RouteContext
	if a.Core != nil {
		rc = &core.RouteContext{Match: m, Location: ctx.Location}
	}
	switch ctx.Status {
	case core.StatusPending, core.StatusNotRun:
		if a.Pending != nil {
			a.Pending(c, r, ctx)
		} else {
			ui.Text(c, "Loading "+ctx.Match.RouteID)
		}
		return
	case core.StatusFailed:
		if a.Error != nil {
			a.Error(c, r, ctx)
		} else {
			ui.Text(c, "Error: "+errorText(ctx.Err))
		}
		return
	}
	if v, ok := a.Views.lookup(ctx.Match.RouteID, rc); ok {
		v(c, r, ctx)
		return
	}
	ui.Text(c, ctx.Match.RouteID)
}

func errorText(err error) string {
	if err == nil {
		return "navigation failed"
	}
	return err.Error()
}

// layoutPattern derives the MyGo layout pattern from a core route's composed
// pattern relative to the segments already consumed by ancestor layouts. It
// returns the pattern and the new consumed-segment count.
func layoutPattern(full string, consumed int) (string, int) {
	if full == "" {
		return "/{rest...}", consumed
	}
	segs := strings.Split(strings.Trim(full, "/"), "/")
	if consumed >= len(segs) {
		return "/{rest...}", consumed
	}
	rel := segs[consumed:]
	return "/" + strings.Join(rel, "/") + "/{rest...}", consumed + len(rel)
}
