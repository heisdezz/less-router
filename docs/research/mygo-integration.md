# MyGo Integration and Target Platforms

**Task:** D1 — Validate MyGo integration and target platforms  
**Output owner:** D1 (research only)  
**Verified:** 2026-11-28  
**Status:** Research output for coordinator review. It does not choose the router API, matching rules, or loader semantics (D2–D4 own those).

**Evidence base.** Primary source is the local Go module cache at
`~/go/pkg/mod/github.com/egoist/mygo@v0.10.0`, the version pinned by
`/home/destiny/Documents/projects/free/go.mod`. Spot checks were made against
`@v0.9.2`. Local apps `free`, `nameless`, `painless`, and `heartless` were
inspected for real usage. The upstream tag `v0.10.0` was confirmed to exist at
`github.com/egoist/mygo` with `git ls-remote` on 2026-11-28. Line numbers below
are from the local module cache; public files also link to the upstream tag.

**Legend.**

- **Fact** — directly observed in source or documentation, with a path and line reference.
- **Inference** — reasoning from facts; labelled as such.
- **Assumption** — unverified premise, collected in §6.
- **Open question** — cannot be settled from the available source, collected in §7.

---

## 1. Bottom line

- **MyGo is a desktop-first Go application framework**, not a browser framework with a Go backend. It builds one Go binary for macOS, Linux, and Windows, also targets iOS and Android, and can compile native UI to WebAssembly for browsers.
- **There are two UI kinds, and only one is relevant to a Go router.** A window either shows a web page in the OS webview (HTML/TypeScript frontend, typed IPC to Go) or **native UI written in Go** with package `ui`, drawn by MyGo on the GPU. The Go router belongs to the native-UI path.
- **MyGo already ships a small router**: `ui.Router` owns a browser-like history of path+query locations, supports `{name}` and trailing `{name...}` patterns, nested layouts, back/forward keys and buttons, browser fragment history in `js/wasm`, and the native stack on phones. It has **no typed params/search, loaders, redirects, route IDs, precedence rules, or not-found distinction** beyond a hand-written `switch`.
- **Deep links exist** as OS URL schemes (`myapp://open?note=42`) delivered to `App.OnOpenURL` on the main thread. On Windows/Linux a second launch forwards its URL through the single-instance lock. In browsers there is no OS scheme registration; the “deep link” is the URL fragment (`#/notes/42`) handled by `ui.Router`.
- **Recommended MVP target: native UI on desktop**, developed and tested headlessly on Linux with `ui.NewTester`, shipping the same code to macOS and Windows. Use the **browser/WASM build of the same native UI** to validate deep links and browser back/forward. Do **not** make webview frontends the MVP target: their routing is TypeScript/browser routing, not a Go adapter problem.
- **The adapter should treat `ui.Router` as the history/location owner** and render the core match chain inside `ui.Router.View`. The main costs are: no before-navigate interception, main-thread affinity, frame-driven builds, and layout state retention only along path-consuming `{name...}` prefixes.

> **Important correction to the product spec’s framing.** “Browser adapter” in MyGo means the same native UI compiled to `GOOS=js GOARCH=wasm`, not a webview page. A webview page is a real browser document whose router lives in the frontend, not in Go. The product spec’s “server” target has no corresponding MyGo capability in v0.10.0.

---

## 2. Verified facts

All line references were checked on **2026-11-28** against
`~/go/pkg/mod/github.com/egoist/mygo@v0.10.0` unless another version is named.

### 2.1 Project identity, version, and targets

**F1. The relevant MyGo version is v0.10.0.**
`/home/destiny/Documents/projects/free/go.mod:8-9` requires
`github.com/egoist/mygo v0.10.0` and
`github.com/lobehub/lobe-mygo v0.0.0-20261110162706-5e5fea5ef9e2`.
The module itself reports `Version = "0.10.0"` (`mygo.go:69-70`). The module
path is `github.com/egoist/mygo` and requires Go 1.27.3 (`go.mod:1-3`).
The repository under study is module `less-router`, Go 1.27.4
(`/home/destiny/Documents/projects/mygo-router/go.mod:1-3`).

**F2. Supported targets are desktop, mobile, and browser/WASM.**
macOS, Linux, and Windows use the system webview and/or the native GPU
renderer; iOS and Android are supported; browsers run native UI compiled to
`GOOS=js GOARCH=wasm`
([`AGENTS.md:27-34`](https://github.com/egoist/mygo/blob/v0.10.0/AGENTS.md),
[`README.md:34-40`](https://github.com/egoist/mygo/blob/v0.10.0/README.md)).

**F3. Desktops are pure Go with no cgo; phones link their own toolchains.**
Desktop and browser builds must pass with `CGO_ENABLED=0`; iOS and Android use
`CGO_ENABLED=1` only in `internal/mobile` glue
([`AGENTS.md:14-21`](https://github.com/egoist/mygo/blob/v0.10.0/AGENTS.md)).

**F4. Backend selection is by build tags.**
`backend_darwin.go`, `backend_linux.go`, and `backend_windows.go` select the
desktop backends; `backend_mobile.go` selects `internal/mobile`;
`backend_js.go` selects `internal/web`; `backend_other.go` selects
`internal/unsupported` (`backend_*.go:1-10` each).

**F5. `backend_js.go` is the browser/WASM backend, not a JavaScript server
backend.**
It imports `github.com/egoist/mygo/internal/web` and is guarded by
`//go:build js` (`backend_js.go:1-10`). Browser native UI is documented as
`GOOS=js GOARCH=wasm`
([`docs/ui/browsers.md:1-16`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/browsers.md)).

**F6. No server-rendering mode was found.**
The documented build targets are desktop bundles/installers, mobile packages,
and static web sites (`AGENTS.md:27-34, 75-82`); web frontends are static files
embedded in the binary (`docs/frontend.md:20-40`). This is a negative finding:
no SSR API, build target, or documentation was present in v0.10.0.

### 2.2 Two UI kinds, rendering, and component model

**F7. A window shows either a web page or native UI.**
“Each MyGo window shows one of two kinds of interface”: a page in the system
webview (WKWebView / WebKitGTK / WebView2), or native UI drawn by MyGo on the
GPU
([`README.md:24-32`](https://github.com/egoist/mygo/blob/v0.10.0/README.md)).
An app or a window may mix them.

**F8. Native UI is Go-only: no HTML, no JavaScript, no webview.**
The view is a Go function of the app’s state, and the window opens immediately
with low memory use
([`README.md:30-32, 83-109`](https://github.com/egoist/mygo/blob/v0.10.0/README.md);
[`docs/ui/README.md:1-14`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/README.md)).

**F9. Native UI is drawn on the GPU.**
Metal on macOS, Direct3D 11 on Windows, OpenGL on Linux, WebGL 2 in browsers,
with a CPU fallback
([`docs/ui/rendering.md:1-6`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/rendering.md);
[`docs/ui/browsers.md:63-69`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/browsers.md)).

**F10. The component model is a view function rebuilt per frame, not a
virtual DOM.**
`func(c *ui.Context)` is called on the main thread after input, model changes,
and animations; a frame may contain several build passes
([`docs/ui/views.md:1-6`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/views.md)).
Elements are constructed by ordinary calls (`ui.Column`, `ui.Text`,
`ui.Button`); each `ui.Element` belongs to one build pass. Persistent state
lives in the app’s structs, in `ui.Local`, or in `ui.Handle`; `Key` controls
element identity (`docs/ui/views.md:8-20, 150-181`).

**F11. There is no DOM or CSS in native UI.**
Layout is expressed with `ui.Row`, `ui.Column`, flex/grid APIs, and style
methods; the same element tree is drawn by the GPU renderer. A webview page,
by contrast, is a real browser document with a DOM (F36–F39).

**F12. Events are polled or callback-based.**
`Clicked`, `Changed`, and `Submitted` are queried inline during the build;
`OnClick`, `OnChange`, and `OnSubmit` run after construction and bound input;
handled input is consumed before rebuilding
([`docs/ui/views.md:60-104, 132-149`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/views.md)).

**F13. Lifecycle entry points are `App.Run`, `App.WhenReady`, and
`Window.Update`.**
`App.Run` must be called from the main goroutine and blocks
(`app.go:105-123`). `WhenReady` schedules work on the main thread once the app
launches (`app.go:171-183`). `Window.Update` runs a function on the main thread
and redraws; `Invalidate` only redraws (`content.go:159-195`;
[`docs/ui/views.md:183-200`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/views.md)).

**F14. All UI state is main-thread state.**
Public methods are safe from any goroutine, but the view reads and changes app
state on the main thread; other goroutines marshal through `Window.Update` or
`mygo.RunOnMain` (`AGENTS.md:38-40`; `docs/ui/views.md:183-200`).

**F15. Element cleanup is explicit.**
A `ui.Local` value that is an `io.Closer` closes when the element is no longer
built; `OnUnmount` runs a function at the same point, after the first frame
that no longer builds the element
([`docs/ui/views.md:218-256`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/views.md)).

**F16. Views are testable without a window.**
`ui.NewTester` renders frames in memory and supports clicks, typing, keys, and
menus
([`docs/ui/testing.md:1-20`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/testing.md)).
The module’s own router tests use this to drive links, back/forward keys, and
nested layouts (`ui/router_test.go:145-242, 641-754`).

### 2.3 Location, history, and the existing `ui.Router`

**F17. `ui.Router` is a browser-like history of path+query locations.**
A page is a location such as `/notes/42?tab=info`. The public operations are
`NewRouter`, `Push`, `Replace`, `Back`, `Forward`, `Go`, `Path`, `Location`,
`Query`, `Title`, `CanGoBack`, and `CanGoForward`
([`ui/router.go:12-61, 185-352`](https://github.com/egoist/mygo/blob/v0.10.0/ui/router.go)).

**F18. Pages keep their element state while in history.**
The history holds at most 100 entries and keeps the state of the 10 pages
nearest the one shown (`ui/router.go:175-183, 785-812`;
[`docs/ui/navigation.md:139-145`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/navigation.md)).

**F19. `Push` resolves relative paths like web links.**
`Push("?tab=info")` changes the query, `Push("edit")` goes to a sibling, and
`Push("../settings/")` resolves upward. Pushing the current location does
nothing; pushing drops the forward entries. The same path with another query
is the same page in another history entry, keeping its state
(`ui/router.go:210-270`; `ui/router_test.go:66-143`).

**F20. `ui.Route.Match` is a minimal, stateful pattern matcher.**
`{name}` matches one path segment; a trailing `{name...}` matches the rest,
which may be empty; a trailing slash is ignored. A `{name...}` that does not
end the pattern panics. `Param` reads the parameters of the last successful
match; a failed match leaves the previous parameters in place. `Route.View`
builds nested layout pages and panics if the last matched pattern has no
`{name...}` (`ui/router.go:418-546`; `ui/router_test.go:14-64`).

**F21. Nested layouts are supported and retain state.**
`Route.View` builds the rest of the path inside a layout; the layout stays as
inner pages change and keeps its state. The module test proves a layout’s
counter survives navigating deeper
(`ui/router.go:510-546, 574-654`; `ui/router_test.go:641-754`;
[`docs/ui/navigation.md:108-133`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/navigation.md)).

**F22. `ui.Link` pushes scheme-less paths on the enclosing router.**
Inside a page of a `ui.Router`, `ui.Link(c, "Next", "/notes/42")` pushes;
a URL with a scheme opens the system browser or the registered app
(`ui/widgets.go:195-215`;
[`docs/ui/link.md:5-24`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/link.md)).

**F23. Back/forward input is built into the router.**
Cmd+[ and Cmd+] on macOS, Alt+Left/Right elsewhere, mouse back/forward
buttons, and `BackButton`/`ForwardButton`; keys go to the focused router, else
the window’s first router (`ui/router.go:656-688, 855-908`;
[`docs/ui/navigation.md:82-91`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/navigation.md)).

**F24. In browsers, the first router of a window follows the tab history.**
The location lives in the URL fragment (`#/notes/42`) and the entry number in
`history.state`: `Push` is `pushState`, `Replace` is `replaceState`, `Go` is
`history.go`, and `popstate` moves the router
([`ui/router_js.go:10-149`](https://github.com/egoist/mygo/blob/v0.10.0/ui/router_js.go);
`docs/architecture.md:980-986`;
[`docs/ui/browsers.md:81-84`](https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/browsers.md)).

**F25. Only the first router of a window claims browser history.**
Testers and routers inside an iframe leave the tab history alone
(`ui/router_js.go:31-43`; `docs/ui/navigation.md:100-106`).

**F26. On phones, `Router.SystemStack` maps history to the native stack.**
The history up to the shown page becomes UIKit’s navigation stack on iOS
(with swipe-back) or Material’s toolbar on Android; Android predictive back
follows the router
(`ui/router.go:72-91`; `ui/router_stack.go:9-18`;
[`docs/mobile/interface.md:35-44`](https://github.com/egoist/mygo/blob/v0.10.0/docs/mobile/interface.md);
[`docs/mobile/README.md:150-154`](https://github.com/egoist/mygo/blob/v0.10.0/docs/mobile/README.md)).

**F27. `Router` has no public change subscription or before-navigate hook.**
The public surface is the list in F17 plus `View` and `InSystemStack`
(`ui/api_gen.go:112-131`). `changed()` and `browserHistory` are unexported
(`ui/router.go:320-330, 354-364`). No `OnNavigate`, `OnChange`, or
`BeforeNavigate` method exists on `Router` in v0.10.0. This is a negative
finding about the public API, not a guarantee about future versions.

**F28. No router-history persistence API was found.**
`Router.Location()` returns the current path+query and `NewRouter(location)`
restores that one location at launch, but there is no API to save or restore
the back/forward stack (`ui/router.go:337-344`;
`docs/ui/navigation.md:78-80`). `WindowState` covers window geometry, not
router entries (`window_state.go:1-30`).

**F29. Router state is main-thread-only.**
The `Router` documentation says it is read and changed on the main thread;
from another goroutine, change it in `Window.Update`
(`ui/router.go:59-61`; `docs/ui/navigation.md:8-10`).

### 2.4 Deep links

**F30. Deep links are OS URL schemes handled by `App.OnOpenURL`.**
An app declares `urlSchemes: ["myapp"]` in `mygo.config.ts` and handles
`myapp://open?note=42` with `App.OnOpenURL(func(rawURL string))`. Registering
before `Run` also receives the URL the app was launched with
([`docs/app.md:148-180`](https://github.com/egoist/mygo/blob/v0.10.0/docs/app.md);
[`docs/configuration.md:76`](https://github.com/egoist/mygo/blob/v0.10.0/docs/configuration.md);
`app.go:655-663`).

**F31. Delivery differs by platform.**
macOS delivers through Apple Events to bundles that declare the scheme;
Windows and Linux pass the URL as a launch argument, and later instances
forward it through `RequestSingleInstanceLock`/`OnSecondInstance`. Linux
writes a hidden `.desktop` handler; Windows writes
`HKCU\Software\Classes\<scheme>`; macOS calls
`LSSetDefaultHandlerForURLScheme`
(`deeplink.go:44-48, 136-160, 187-199`; `docs/architecture.md:2091-2104`;
`docs/app.md:173-180`).

**F32. Phones also deliver deep links through `OnOpenURL`.**
`urlSchemes`, iOS universal links (`ios.associatedDomains`), and Android app
links (`android.appLinks`) reach `App.OnOpenURL`
([`docs/mobile/README.md:162`](https://github.com/egoist/mygo/blob/v0.10.0/docs/mobile/README.md);
[`docs/mobile/building.md:78-95`](https://github.com/egoist/mygo/blob/v0.10.0/docs/mobile/building.md)).

**F33. Browsers do not register URL schemes.**
`RegisterURLScheme` returns `errUnsupported` in the web backend
(`internal/web/web.go:245`). In the browser the equivalent deep link is the
URL fragment read by `ui.Router` (`ui/router_js.go:141-149`;
`docs/ui/browsers.md:81-84`).

**F34. `OnOpenURL` handlers run on the main thread.**
Launch delivery is documented as main-thread (`deeplink.go:187-199`);
second-instance delivery is wrapped in `postMain`
(`single_instance.go:215-222`); backend handler callbacks run on the main
thread (`AGENTS.md:38`).

**F35. Deep links are app-level, not window- or router-level.**
The app receives a string and decides what to do; MyGo does not route it to a
window or a `ui.Router` (`docs/app.md:163-170`;
`docs/ui/navigation.md:78-80`).

### 2.5 Webview pages (the other UI kind)

**F36. A window can show a web page with its own history.**
`win.Page()` exposes `LoadURL`, `LoadHTML`, `LoadFile`, `Reload`, `GoBack`,
`GoForward`, `CanGoBack`, `CanGoForward`, `URL`, and `Eval`
([`docs/windows.md:803-816`](https://github.com/egoist/mygo/blob/v0.10.0/docs/windows.md)).

**F37. Webview navigation can be observed and vetoed.**
`OnWillNavigate` can `PreventDefault`; `OnDidNavigate`, `OnDOMReady`,
`OnDidFinishLoad`, and `OnDidFailLoad` report later stages;
`SwipeNavigation` enables back/forward gestures (`docs/windows.md:848-858`).

**F38. Web frontends support client-side routers.**
Paths without a file extension that match no file serve `index.html`, so a
frontend router works (`docs/frontend.md:38-40`). The frontend is a real
browser document with its own URL and history.

**F39. Native UI can embed a web view.**
`ui.WebView` and `Window.NewWebView` show a page inside a native window; its
page has the same navigation APIs (`docs/ui/web-view.md:1-60`).

### 2.6 Real local apps

**F40. Local apps show both patterns: use `ui.Router`, or hand-roll
navigation.**
`free` (mygo v0.10.0) uses native UI via `Content: ui.View(a.view)` and no
`ui.Router` (`free/go.mod:8-9`; `free/main.go:437-445`).
`heartless` (mygo v0.9.0) uses `ui.NewRouter`, `Router.View`, `Match`, `Push`,
`Back`, and `CanGoBack`
(`heartless/internal/screens/app.go:110, 936-961`;
`heartless/internal/screens/titlebar.go:105-107`).
`nameless` (v0.8.4 pseudo-version) uses a screen enum switch
(`nameless/ui_common.go:77-115`).
`painless` (v0.9.2) uses a store with `Navigate(state.Screen…)`
(`painless/internal/ui/shell/dashboard_source.go:115-117`).

**F41. `lobe-mygo` is a component kit, not a router.**
It provides `action`, `layout`, `nav`, `overlay`, `theme`, and similar
packages on top of `ui`; its `nav` package has breadcrumbs, tabs, pagination,
and steps, but no router
(`~/go/pkg/mod/github.com/lobehub/lobe-mygo@v0.0.0-20261110162706-5e5fea5ef9e2/README.md:1-10`,
`pkg/nav/`).

### 2.7 Negative findings, stated explicitly

**F42.** In v0.10.0’s public surface, `ui.Router` has **no** typed
parameter/search schema, route IDs, loader/redirect/error/not-found model,
navigation interception, change subscription, or history persistence. These
absences are what a router library can add; they are negative findings from
the public API, not claims about future releases.

---

## 3. How a router could integrate (analysis)

This section is **inference** from the facts above. It describes integration
mechanics, not the router core API (D2–D4 own that).

### 3.1 Where the matched route chain would render

The natural boundary is `ui.Router.View`:

```go
func (a *app) view(c *ui.Context) {
    a.nav.View(c, func(r *ui.Route) {
        loc := a.nav.Location() // committed path + query
        m := a.core.Match(loc)  // placeholder for the core matcher
        a.renderChain(c, r, m)
    })
}
```

- The adapter owns one `*ui.Router` per window (or per pane with its own
  history) and renders the core match chain inside its `View` callback.
- The adapter reads the committed location from `nav.Location()`, not from
  `ui.Route.Match`. `Route.Match` is stateful and minimal (F20); using the core
  matcher keeps D3’s semantics authoritative.
- For each layout in the chain, the adapter maps the layout to `Route.View` so
  that MyGo retains the layout’s element state (F21). A path-consuming layout
  at prefix `/projects` becomes `r.Match("/projects/{rest...}")` followed by
  `r.View(c, next)`. A layout with parameters, such as `/orgs/{orgID}`, becomes
  `r.Match("/orgs/{orgID}/{rest...}")`.
- A **root layout** can be modelled as `r.Match("/{rest...}")` + `r.View`:
  the wildcard consumes zero segments and the layout page is shared by all
  entries. A **pathless layout** can use the same `/{rest...}` technique at its
  level. Both are candidate mappings inferred from `Router.shared` and
  `Route.View`; the spike in §5 must prove them, especially state retention
  across several entries.
- `Route.Title` names the page for screen readers, the back-button menu, and
  the native stack; inside a layout the innermost title names the entry
  (F21, F26).
- Not-found, pending, and error states render at the leaf position inside the
  same router page. MyGo has no separate route boundary to attach them to.

### 3.2 How a link or navigation action would be expressed

- **Declarative link:** `ui.Link(c, label, href)` with a scheme-less `href`
  pushes on the enclosing router (F22). A typed link helper in the adapter
  would build the `href` from a core route plus parameters, then call
  `ui.Link`. This preserves MyGo’s link role, keyboard behavior, and
  accessibility.
- **Programmatic navigation:** `nav.Push(href)`, `nav.Replace(href)`,
  `nav.Back()`, `nav.Forward()`, or `nav.Go(n)` on the main thread (or inside
  `Window.Update`) (F13, F29).
- **External URL:** `ui.Link` with a scheme opens the system browser or the
  registered app (F22).
- **Commit ordering:** for programmatic navigation the adapter can validate,
  resolve, and load *before* calling `Push`/`Replace`, because it calls them
  itself. For a click on `ui.Link`, the router pushes first; the adapter sees
  the new location on the next build. That asymmetry is unavoidable with the
  current public API.

### 3.3 How back/forward maps

- **Desktop native UI:** the framework handles Cmd+[ / Cmd+] / Alt+Left/Right,
  mouse buttons, and `BackButton`/`ForwardButton` by calling `Go` directly
  (F23). The adapter observes the new `Location()` on the next build.
- **Browser/WASM native UI:** `Go` calls `history.go`; `popstate` moves the
  router and updates the fragment (F24). The adapter again observes on the
  next build.
- **Phones:** with `SystemStack`, the history is the native screen stack;
  iOS swipe-back and Android back/predictive back move it (F26). The adapter
  observes on the next build.
- **Webview pages:** back/forward is the page’s own browser history
  (`Page.GoBack`/`GoForward`, `SwipeNavigation`), separate from any Go router
  (F36–F37).

### 3.4 What cannot be intercepted

There is no public before-navigate hook on `ui.Router` (F27). Back/forward,
link clicks, and `Push`/`Replace` commit the location before the adapter’s
`View` callback runs. Consequences for the adapter contract:

1. **Loaders on back/forward must run after commit** (“render pending, then
   load”), unless the adapter keeps its own overlay and a separate logical
   location. The previous page is no longer the committed location.
2. **Redirects after back/forward are a second navigation** (`Replace`), not a
   veto of the first.
3. **Superseded navigation** must be cancelled by an adapter-owned generation
   counter, because the router gives no cancellation signal. A loader that
   finishes after a newer location must not commit its result.
4. **Pre-commit validation is only possible for programmatic navigation**,
   where the adapter itself calls `Push`/`Replace`. It is not possible for a
   `ui.Link` click or a back/forward gesture.

This is the single largest constraint on matching the product spec’s
“validate the destination before committing it” journey (product.md §Key user
journeys). The coordinator must decide whether post-commit loading is
acceptable for the MVP or whether the core must own history instead of
`ui.Router` (see OQ1).

---

## 4. Adapter-boundary implications

These are the concrete constraints the adapter contract must encode. They are
derived from the facts in §2 and the analysis in §3.

1. **History ownership must be explicit.** Recommended: `ui.Router` owns
   committed history and location; the core owns matching, URL semantics, and
   loader state. The adapter exposes a history view over `ui.Router`
   (`Location`, `Push`, `Replace`, `Go`, `CanGoBack`, `CanGoForward`) and a
   frame-time change notification, not a true subscription. If the core owns
   history instead, it must reimplement browser fragment sync, transitions,
   focus, state retention, and the native stack.
2. **Everything router-related is main-thread-only.** The core must not touch
   `*ui.Router` from loader goroutines. Loader results cross the boundary via
   `Window.Update` or `mygo.RunOnMain` (F13–F14, F29).
3. **Rendering is frame-driven, and the leaving page is built during a
   transition.** `Router.View` builds both the page going out and the page
   coming in while a transition runs (`ui/router.go:574-654, 752-783`).
   Adapter render callbacks must be free of side effects; loader kickoff must
   be idempotent and keyed by committed location and page identity.
4. **Layout state retention requires `Route.View` and a path-consuming
   wildcard.** The adapter can only preserve a layout’s element state if the
   layout maps to a `{name...}` prefix (F21). Pathless layouts need the
   `/{rest...}` workaround or must accept that their state is rebuilt with the
   page. This interacts with D2’s pathless-layout design and must be resolved
   before API freeze.
5. **`ui.Route.Match` is stateful and order-sensitive.** A `Match` call
   overwrites the last parameters and `rest` index; `View` must be called
   immediately after the layout match. The adapter should use core-decoded
   params, not `Route.Param`, to avoid double decoding and stale state (F20).
6. **`ui.Link` is coupled to the enclosing router.** It pushes `c.router`,
   which MyGo sets while building a router page. A link cannot target a
   different router or run a custom navigation action without a custom
   click handler. Nested routers are possible, but only the window’s first
   router syncs to browser history (F22, F25).
7. **Deep links must be mapped by the app.** `OnOpenURL` delivers a raw URL on
   the main thread; the adapter must parse it, choose the target window/router,
   and `Push`/`Replace` after `WhenReady` when the app is still starting
   (F30–F35). Multiple windows or multiple routers need an explicit policy.
8. **History is capped and not persisted.** 100 entries, 10 kept pages; only
   the current location can be restored at launch (F18, F28). The adapter must
   document this, and cannot promise a restorable back/forward stack.
9. **Browser history is single-owner per window.** Only the first router of a
   window claims the URL fragment; nested routers are in-memory only (F25).
   The adapter must not promise URL-addressable nested panes.
10. **Webview frontends are a separate integration.** A Go router adapter
    built on `ui.Router` does not apply to HTML/TS pages. Those apps use their
    frontend router; Go can observe navigation through `Page` events but
    cannot participate in the page’s history without JS cooperation
    (F36–F38).
11. **No SSR.** There is no server-rendering path for native UI; the router’s
    server-rendering requirement (FR-12) cannot be satisfied by the MyGo
    adapter in v0.10.0 (F6).
12. **Version floor should be v0.10.0.** v0.9.2 also exposes `Router` and
    `Route.View` (checked), but `SystemStack` and the current browser-history
    behavior are verified in v0.10.0. Local apps pin v0.8.4-pseudo, v0.9.0,
    v0.9.2, and v0.10.0, so the adapter’s supported-version policy is a real
    adoption constraint (F1, F40).

---

## 5. Smallest demonstrable integration spike

### 5.1 Scope

A throwaway native-UI app (not committed to the router core) using MyGo
v0.10.0. The core router is used as a black box with placeholder calls; the
spike must not freeze D2–D4’s API.

Minimum surface:

- One window with `Content: ui.View(app.view)`.
- One `*ui.Router` in app state, initial location `/`.
- Routes: `/` (index), `/projects` (layout + index), `/projects/{id}`
  (parameterized leaf), and a not-found fallback.
- A layout-level counter or text input to prove state retention across
  navigation.
- A simulated loader with pending, success, error, and redirect outcomes.
- A deep-link handler registered before `Run`.

### 5.2 Sketch (illustrative only)

```go
type app struct {
    nav  *ui.Router
    core *coreRouter // placeholder: D2–D4 decide the real type
}

func newApp() *app { return &app{nav: ui.NewRouter("/")} }

func (a *app) view(c *ui.Context) {
    a.nav.View(c, func(r *ui.Route) {
        loc := a.nav.Location()
        m := a.core.Match(loc) // placeholder
        if m.NotFound {
            r.Title("Not found")
            notFound(c, loc)
            return
        }
        a.renderChain(c, r, m.Chain) // layouts -> r.View; leaf -> route view
    })
}

func (a *app) deepLink(raw string) {
    u, err := url.Parse(raw)
    if err != nil {
        return
    }
    loc := u.Path // scheme-specific mapping is app policy
    if u.RawQuery != "" {
        loc += "?" + u.RawQuery
    }
    mygo.App.WhenReady(func() { a.nav.Push(loc) })
}

func main() {
    a := newApp()
    mygo.App.OnOpenURL(a.deepLink)
    mygo.App.WhenReady(func() {
        mygo.NewWindow(mygo.WindowOptions{
            Title:   "less-router spike",
            Content: ui.View(a.view),
        })
    })
    if err := mygo.App.Run(); err != nil {
        log.Fatal(err)
    }
}
```

The MyGo-side calls here are verified APIs; the `coreRouter`/`Match` calls are
placeholders, not an API proposal.

### 5.3 Acceptance checks

| # | Check | How |
|---|---|---|
| C1 | Headless render of `/` | `ui.NewTester(app.view, …)`; assert index text; no window |
| C2 | Link navigation | `tt.Click("Projects")`; assert `nav.Location() == "/projects"` |
| C3 | Parameterized leaf | click a link to `/projects/42`; assert the core’s decoded `id == "42"` and the detail view renders |
| C4 | Layout state retention | increment a counter or type text in the layout, navigate deeper, assert the value survives |
| C5 | Back and forward | `tt.Click("Back")` or `tt.Key(ui.Alt, ui.KeyLeft)` on Linux / `ui.Super, ui.KeyBracketLeft` on macOS; assert location and retained page state |
| C6 | Not found | `nav.Push("/nope")`; assert the not-found view, no panic, `CanGoBack() == true` |
| C7 | Loader pending → success | fake loader with a delayed result; assert pending text, then success after the result is applied on the main thread |
| C8 | Loader error | load id `"boom"`; assert the error view and that the prior page remains reachable |
| C9 | Redirect | navigate to `/old`; assert the adapter’s `Replace("/projects")` and final location |
| C10 | Deep link | call `app.deepLink("lessrouter://projects/42")`; assert `/projects/42` renders |
| C11 | Browser fragment | `mygo dev -web`; open `http://localhost:5174/#/projects/42`; use browser back/forward and reload |
| C12 | Build health | `go test ./...`; `GOOS=js GOARCH=wasm go vet ./...` for the adapter package |

C11 is the only manual check; it exercises the `ui/router_js.go` integration
that headless tests cannot cover. C1–C10 and C12 run in CI on Linux.

### 5.4 Recommended first target

**Native UI on desktop is the MVP target.** Reasons:

- It is the Go-native UI path where a Go router adds value (F7–F8).
- The framework already provides history, back/forward, transitions, focus,
  state retention, and native stack integration (F17–F26); the adapter can
  build on it instead of reimplementing it.
- `ui.NewTester` makes the whole adapter testable headlessly (F16), which
  suits the repository’s CI.
- The same code compiles to browser/WASM, giving a second deployment without
  a second UI stack (F2, F5).

Use **Linux for the development/CI loop** and the **browser/WASM build for
deep-link and browser-history validation**. Ship the same native UI to macOS
and Windows. Treat **mobile as phase 2** (SystemStack and device testing) and
**webview frontends as out of scope** for this adapter.

---

## 6. Assumptions

These are **not verified** by the sources above.

- **A1.** The router library will support MyGo **v0.10.0+** as its adapter
  baseline. Older apps (v0.8.x–v0.9.x) are adoption targets only if the
  coordinator chooses to backport or version-gate the adapter.
- **A2.** “MyGo application” in this project means **native UI**, not a
  webview frontend. If webview frontends are in scope, the product needs a
  separate TypeScript-side routing story.
- **A3.** `ui.Router` is a stable enough public API to build on. No stability
  or deprecation policy was found in the docs.
- **A4.** Post-commit loading for back/forward and link clicks is acceptable
  for MVP, or the coordinator will choose a different history strategy. This
  is the largest unverified product decision (see OQ1).
- **A5.** The `/{rest...}` mapping for root and pathless layouts works for
  state retention in practice. It is inferred from `Router.shared` and
  `Route.View`, not yet exercised by a spike.
- **A6.** Loaders may run on goroutines and marshal results through
  `Window.Update`/`RunOnMain`; the core will not require synchronous loading
  during a build pass.
- **A7.** Deep links target a single window/router in the MVP. Multi-window
  targeting is a later policy decision.
- **A8.** Browser/WASM is a supported deployment of native UI, not a separate
  “web app” product. The module documents it as the same app compiled to
  WebAssembly.
- **A9.** The core package can remain independent of MyGo, with the adapter in
  a separate package that imports `github.com/egoist/mygo/ui`. This matches
  product.md’s architecture boundary but is not yet an implemented fact.

---

## 7. Open questions

These **cannot be answered from the available source**. The first three are
the ones the coordinator must resolve before the adapter contract can freeze.

1. **OQ1 — Who owns history: `ui.Router` or the core?**  
   `ui.Router` already owns committed history and provides native behavior,
   but exposes no before-navigate hook. If the core must validate or redirect
   *before* commit on back/forward and link clicks, it cannot use `ui.Router`
   as-is; it would need its own history and would have to reimplement browser
   fragment sync, transitions, focus, and the native stack. If post-commit
   loading is acceptable, `ui.Router` is the right owner. **This decides the
   entire adapter shape.**
2. **OQ2 — How should pathless layouts map to `ui.Router`’s path-prefix
   layout model?**  
   `Route.View` only nests along a `{name...}` prefix. The `/{rest...}`
   zero-segment workaround is inferred but unproven. If it fails, pathless
   layouts lose state retention or must be flattened into the page. D2’s
   route-tree design and D4’s loader scoping depend on this.
3. **OQ3 — Is the MVP native UI only, or must webview frontends be
   supported?**  
   If webview frontends are in scope, the Go router adapter is the wrong
   layer: those pages route in TypeScript and the browser. The product needs
   an explicit decision, because it changes the target platform, the test
   strategy, and the meaning of “deep link” (OS scheme vs URL fragment).
4. **OQ4 — Is multi-window deep-link targeting required?**  
   `OnOpenURL` is app-level. There is no API to say “open this in window B’s
   router”. A policy (focused window, single main window, or app-defined
   routing) must be chosen.
5. **OQ5 — Should router history survive relaunch?**  
   There is no router persistence API; only `Location()` can be saved. If the
   product promises restorable back/forward stacks, the adapter must own that
   state, which pushes toward OQ1’s core-owned history.
6. **OQ6 — What is the supported MyGo version floor?**  
   v0.10.0 is verified; v0.9.2 has `Router` and `Route.View` but not
   `SystemStack`; local apps pin v0.8.4-pseudo through v0.10.0. The coordinator
   must decide whether the adapter supports one version, a range, or
   build-tag-gated variants.
7. **OQ7 — Is `ui.Router`’s 100-entry / 10-kept-page policy acceptable?**  
   The adapter cannot configure it. If the product needs a different history
   depth or state-retention policy, the adapter must own history (OQ1).
8. **OQ8 — Can the adapter rely on `ui.Router`’s transition and focus
   behavior, or must it suppress transitions for loader-driven navigation?**  
   The framework builds the leaving page during transitions, which interacts
   with loader kickoff and pending UI. No public API was found to disable
   transitions per navigation beyond `Router.Transition` and
   `Router.Animation`.
9. **OQ9 — Is server-side rendering (FR-12) still a product goal?**  
   No MyGo SSR capability was found in v0.10.0. If FR-12 remains, it needs a
   separate design and probably a different rendering target.
10. **OQ10 — Does MyGo plan to add a public router navigation hook or a
    history interface?**  
    This cannot be answered from the pinned source. If upstream adds one, the
    adapter could avoid polling and support pre-commit interception.

---

## 8. Source index

**Local, authoritative for the pinned version**

- `~/go/pkg/mod/github.com/egoist/mygo@v0.10.0/`
  - `README.md`, `AGENTS.md`, `app.go`, `deeplink.go`, `navigation.go`,
    `content.go`, `events.go`, `single_instance.go`, `mygo.go`
  - `backend_darwin.go`, `backend_linux.go`, `backend_windows.go`,
    `backend_mobile.go`, `backend_js.go`, `backend_other.go`
  - `ui/router.go`, `ui/router_js.go`, `ui/router_stack.go`,
    `ui/router_test.go`, `ui/widgets.go`, `ui/context.go`, `ui/api_gen.go`
  - `internal/web/web.go`
  - `docs/app.md`, `docs/frontend.md`, `docs/windows.md`,
    `docs/configuration.md`, `docs/architecture.md`
  - `docs/ui/README.md`, `docs/ui/views.md`, `docs/ui/navigation.md`,
    `docs/ui/link.md`, `docs/ui/browsers.md`, `docs/ui/web-view.md`,
    `docs/ui/testing.md`, `docs/ui/rendering.md`
  - `docs/mobile/README.md`, `docs/mobile/building.md`,
    `docs/mobile/interface.md`
- `~/go/pkg/mod/github.com/egoist/mygo@v0.9.2/` (spot check: `ui/router.go`,
  `ui/api_gen.go`, `ui/router_js.go`; no `SystemStack`)
- `~/go/pkg/mod/github.com/lobehub/lobe-mygo@v0.0.0-20261110162706-5e5fea5ef9e2/`
  (`README.md`, `pkg/nav/`)

**Local apps**

- `/home/destiny/Documents/projects/free/` — `go.mod`, `main.go`
- `/home/destiny/Documents/projects/nameless/` — `go.mod`, `ui_common.go`
- `/home/destiny/Documents/projects/painless/` — `go.mod`,
  `internal/ui/shell/dashboard_source.go`
- `/home/destiny/Documents/projects/heartless/` — `go.mod`,
  `internal/screens/app.go`, `internal/screens/titlebar.go`

**Upstream (tag confirmed 2026-11-28 with `git ls-remote`)**

- https://github.com/egoist/mygo/tree/v0.10.0
- https://github.com/egoist/mygo/blob/v0.10.0/ui/router.go
- https://github.com/egoist/mygo/blob/v0.10.0/ui/router_js.go
- https://github.com/egoist/mygo/blob/v0.10.0/deeplink.go
- https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/navigation.md
- https://github.com/egoist/mygo/blob/v0.10.0/docs/ui/browsers.md
- https://github.com/egoist/mygo/blob/v0.10.0/docs/app.md
- https://github.com/egoist/mygo/blob/v0.10.0/docs/windows.md

**Repository**

- `/home/destiny/Documents/projects/mygo-router/product.md` (product intent)
- `/home/destiny/Documents/projects/mygo-router/docs/tasks/D1-mygo-integration.md`
  (this task’s brief)
