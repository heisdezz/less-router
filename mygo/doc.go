// Package mygo adapts less-router/core to MyGo v0.10.0+ native UI
// (package github.com/egoist/mygo/ui). It contains all MyGo types; the core
// remains framework-independent.
//
// Ownership. ui.Router owns the committed path+query history and the native
// back/forward stack. The core owns matching, URL semantics and loader state.
// History is a view over ui.Router: the adapter reads ui.Router.Location()
// (never ui.Route.Match, which is stateful) and serializes core locations with
// core.Location.String() before Push/Replace.
//
// Commit ordering. ui.Router has no public before-navigate hook. Link clicks
// and native back/forward keys commit before the adapter sees them; the
// adapter polls at frame time (History.Poll), adopts the new entry with
// core.Router.Adopt, and renders pending/error/not-found at the leaf position.
// The accepted cost is that a failed link or back/forward navigation leaves
// the URL at the failed destination until the next navigation. Programmatic
// navigation validates before the adapter calls Push/Replace itself.
//
// Threading. Every *ui.Router method is main-thread-only. Loader results must
// re-enter via Window.Update or mygo.RunOnMain and then Adapter.Deliver,
// which drops a result whose generation was superseded. Render callbacks are
// side-effect-free: MyGo builds the leaving page as well as the entering one
// during a transition, so loader kickoff belongs outside the render path.
//
// Layout state. A layout keeps its MyGo element state only when mapped to a
// path-consuming {name...} prefix with ui.Route.View. Root and pathless
// layouts are mapped with /{rest...}; this was verified to retain element
// state across at least three entries in MyGo v0.10.0 (G-13).
//
// Limits inherited from ui.Router and deliberately not hidden: history is
// capped at 100 entries and keeps the element state of only the 10 pages
// nearest the shown one. Only the current location can be restored at launch;
// there is no persisted back/forward stack. Only the first router of a window
// syncs to browser history. No webview routing or SSR is supported.
package mygo
