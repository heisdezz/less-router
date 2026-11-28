# less-router Example App

A multi-screen native MyGo desktop application demonstrating `less-router/core` and `less-router/mygo` inside a `github.com/lobehub/lobe-mygo` desktop shell.

## Layout & Files

- `main.go` — typed route tree, decoders, loaders, redirects, error simulation, and headless/interactive entrypoints.
- `shell.go` — `lobe-mygo` desktop frame: top toolbar (sidebar toggle, history back/forward, canonical URL pill with copy button, router state tag, light/dark theme switcher), resizable `layout.DraggablePanel` left sidebar with collapsible navigation groups, `nav.Breadcrumb` header, `feedback.Alert` pre-flight error banner, and rounded scrollable content card hosting `mygo.Adapter.Render`.
- `views.go` — Lobe-styled route views and `Adapter.Pending` / `Adapter.Error` / `Adapter.NotFound` boundaries built with `layout.Block`, `display.Tag`, `display.Avatar`, `display.Empty`, `action.Button`, `feedback.Result`, `feedback.Spin`, `lucide`, `mygo.Link`, and `mygo.NamedLink`.
- `main_test.go` — headless `ui.NewTester` end-to-end coverage of the Lobe shell, sidebar/theme controls, and all routing flows.

## Running

- **Interactive native window:**
  ```bash
  go run ./example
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

- **Desktop shell & sidebar (`lobe-mygo`):** resizable/collapsible left sidebar (`layout.DraggablePanel`), active-route highlighting, collapsible project & router-demo groups, live `nav.Breadcrumb`, URL copy pill (`action.CopyButton`), and light/dark theme toggle.
- **Typed route tree:** `core.Root`, `core.Index`, `core.Layout` (pathless), `core.Path`, and `core.CatchAll`.
- **Typed decoding & pre-flight validation:** `ProjectsSearch` (`?q=...`) and `ProjectData` (`{projectID}` > 0, `?tab=overview|tasks|settings`), blocking invalid programmatic navigations before history writes and surfacing them via `feedback.Alert`.
- **Ancestor-gated loaders & retention:** root `workspaceLoader` runs once and stays retained across nested navigations; `projectLoader` reads ancestor data via `workspaceLoader.Get(in.Match)`.
- **Non-error redirects:** `/legacy` → `/projects` and `/projects/99` → `/projects/1?tab=overview`.
- **Error boundaries & retry:** `/projects/3` simulates a transient loader failure rendered through `Adapter.Error` (`feedback.Result`) and recovered via `core.Router.Retry()`.
- **Not-found handling:** `/projects/1/extra/segments` matches the nested `projects-catchall` route; `/nowhere` triggers `core.StateNotFound` and `Adapter.NotFound`.
- **Layout state retention:** `ui.Local` counters inside both the root shell and the pathless `workspace` layout survive child route changes.
- **Native links, back/forward & deep links:** `mygo.Link`, `mygo.NamedLink`, `mygo.History.Back`/`Forward`, `ui.KeyBack`, and `mygo.ParseDeepLink` (`lessrouter://projects/2?tab=tasks`).
