# less-router Example App

A multi-screen native MyGo desktop application demonstrating `less-router/core` and `less-router/mygo` inside a `github.com/lobehub/lobe-mygo` desktop shell, with optional in-memory, SQLite, or `bbolt` loader caching.

## Layout & Files

- `main.go` — typed route tree, decoders, loaders with cache policies, optional SQLite/`bbolt` L2 store flags, redirects, error simulation, and headless/interactive entrypoints.
- `shell.go` — `lobe-mygo` desktop frame: top toolbar (sidebar toggle, history back/forward, `Revalidate` trigger, canonical URL pill with copy button, cache status & router state tags, light/dark theme switcher), resizable `layout.DraggablePanel` left sidebar with collapsible navigation groups, `nav.Breadcrumb` header, `feedback.Alert` pre-flight error banner, and rounded scrollable content card hosting `mygo.Adapter.Render`.
- `views.go` — Lobe-styled route views and `Adapter.Pending` / `Adapter.Error` / `Adapter.NotFound` boundaries built with `layout.Block`, `display.Tag`, `display.Avatar`, `display.Empty`, `action.Button`, `feedback.Result`, `feedback.Spin`, `lucide`, `mygo.Link`, and `mygo.NamedLink`.
- `main_test.go` — headless `ui.NewTester` end-to-end coverage of the Lobe shell, sidebar/theme controls, cache hits/revalidation, SQLite/`bbolt` persistence, and all routing flows.

## Running

- **Interactive native window (in-memory loader cache):**
  ```bash
  go run ./example
  ```
- **Interactive with persistent SQLite or bbolt L2 cache:**
  ```bash
  go run ./example -cache=sqlite -cache-path=/tmp/less-router.db
  go run ./example -cache=bbolt  -cache-path=/tmp/less-router.bolt
  go run ./example -cache=none
  ```
- **Headless scripted verification:**
  ```bash
  go run ./example -headless
  ```
- **Automated test suite (headless via `ui.NewTester`):**
  ```bash
  go test -v ./example
  ```

## What it demonstrates

- **Desktop shell & sidebar (`lobe-mygo`):** resizable/collapsible left sidebar (`layout.DraggablePanel`), active-route highlighting, collapsible project & router-demo groups, live `nav.Breadcrumb`, URL copy pill (`action.CopyButton`), `Revalidate` button, cache status tag, and light/dark theme toggle.
- **Typed route tree:** `core.Root`, `core.Index`, `core.Layout` (pathless), `core.Path`, and `core.CatchAll`.
- **Typed decoding & pre-flight validation:** `ProjectsSearch` (`?q=...`) and `ProjectData` (`{projectID}` > 0, `?tab=overview|tasks|settings`), blocking invalid programmatic navigations before history writes and surfacing them via `feedback.Alert`.
- **Ancestor-gated loaders, caching & revalidation:** `core.MemoryCache` avoids re-running loaders on back/forward navigation (`WithStaleTime`, `WithMaxAge`), supports manual `core.Router.Revalidate()`, and optionally persists across restarts via `cache/sqlite` or `cache/bbolt`.
- **Non-error redirects:** `/legacy` → `/projects` and `/projects/99` → `/projects/1?tab=overview`.
- **Error boundaries & retry:** `/projects/3` simulates a transient loader failure rendered through `Adapter.Error` (`feedback.Result`) and recovered via `core.Router.Retry()`.
- **Not-found handling:** `/projects/1/extra/segments` matches the nested `projects-catchall` route; `/nowhere` triggers `core.StateNotFound` and `Adapter.NotFound`.
- **Layout state retention:** `ui.Local` counters inside both the root shell and the pathless `workspace` layout survive child route changes.
- **Native links, back/forward & deep links:** `mygo.Link`, `mygo.NamedLink`, `mygo.History.Back`/`Forward`, `ui.KeyBack`, and `mygo.ParseDeepLink` (`lessrouter://projects/2?tab=tasks`).
