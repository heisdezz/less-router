# I3 — MyGo adapter and integration spike

**Status:** Ready
**Depends on:** `docs/architecture.md` (G-1 native only, G-2 `ui.Router` owns history), `docs/research/mygo-integration.md`
**Can run in parallel with:** I1, I2
**Exclusive output (only these files may be created or edited):**

- `mygo/*.go` (package `mygo`; you choose the file names)
- `spike/main.go`, `spike/mygo.json`

Do not edit `go.mod`, `product.md`, `docs/tasks/*`, `docs/architecture.md`, or any `core/*` / `history/*` file owned by I1/I2. If you need a core API change, report it to the coordinator rather than editing it.

## Goal

Build the smallest native-UI adapter that connects the router to MyGo v0.10.0, and prove the unresolved integration questions with a throwaway spike. Follow D1's verified facts; do not assume browser/webview routing or SSR.

## Verified constraints (D1)

- Native UI lives in `github.com/egoist/mygo/ui`; a window uses `Content: ui.View(app.view)`.
- `ui.Router` owns committed path+query history. Adapter reads `nav.Location()`; do not use `ui.Route.Match` for decoding (it is stateful and order-sensitive).
- Layout state is retained only when mapped to a path-consuming `{name...}` prefix via `Route.View`. Root and pathless layouts may use `/{rest...}`, but this is **unproven** — G-13.
- `ui.Link(c, label, href)` pushes on the enclosing router and preserves native link semantics. Use it for typed links.
- Deep links arrive on the main thread as `App.OnOpenURL`; parse, pick the main router, and `Push`/`Replace` after `WhenReady`.
- No public before-navigate hook. Link clicks and back/forward commit before `View` runs. Programmatic nav can be validated before `Push`/`Replace`; link/back-forward nav is post-commit.
- All `*ui.Router` access is main-thread-only; loader results re-enter via `Window.Update` or `mygo.RunOnMain`.
- MyGo builds both leaving and entering pages during transitions: render callbacks must be side-effect-free, and loader kickoff idempotent and keyed by committed location plus page identity.
- Superseded navigation uses an adapter-owned generation counter; the router gives no cancellation signal.
- History is capped (100 entries, 10 kept pages) and not persisted; document this, do not promise a restorable stack.

## Adapter scope

- A history view over `ui.Router` implementing the `history` interface from I2: `Location`, `Push`, `Replace`, `Go`, `CanGoBack`, `CanGoForward`, frame-time change notification.
- Chain rendering inside `ui.Router.View`: map layouts to `Route.View` with a path-consuming prefix, render leaves, and render pending/error/not-found regions at the leaf position. Both ready ancestors and pending/failed descendants must be representable.
- A typed link helper that builds an href from the core's canonical serializer and calls `ui.Link`.
- Deep-link adoption from `OnOpenURL` to the main router after `WhenReady`.
- Narrow the core's opaque `func(*RouteContext, D) any` view slot to the MyGo node type once, at render time; app code never writes `any`.
- Keep the core import-free of MyGo. All MyGo types stay in this package.

## Spike acceptance checks (D1 §5, extended for G-13)

The spike is a throwaway native app, not library code. It must demonstrate:

1. One window with `Content: ui.View(app.view)` and one `*ui.Router` starting at `/`.
2. Routes: index, `/projects` layout + index, `/projects/{id}` parameterized leaf, and a not-found fallback.
3. A typed link and a programmatic navigation both reach the expected view.
4. Native back/forward keys reach the expected view after commit; a loader running late cannot overwrite a newer location (generation counter).
5. **G-13:** a root layout and a pathless layout each mapped with `/{rest...}` retain their MyGo element state across at least three entries, or a clear finding that they do not and that state is rebuilt.
6. Headless execution with `ui.NewTester` on Linux, or an explicit report of why the environment prevents it.

## Deliverable

Adapter code in `mygo/*.go` and the spike app. If I1/I2 are not yet present on disk, write against the contracts in `docs/tasks/I1-url-core.md` and `docs/tasks/I2-transition-engine.md` and report which packages could not be compiled. Report files created, G-13 result, headless-test result, and any core API you needed but could not obtain.

When done, report: files created, G-13 finding, spike test result, and required core API changes (if any).
