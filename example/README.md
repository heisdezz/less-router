# less-router Example App

A multi-screen native MyGo desktop application demonstrating `less-router/core` and `less-router/mygo`.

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

- **Typed route tree:** `core.Root`, `core.Index`, `core.Layout` (pathless), `core.Path`, and `core.CatchAll`.
- **Typed decoding & pre-flight validation:** `ProjectsSearch` (`?q=...`) and `ProjectData` (`{projectID}` > 0, `?tab=overview|tasks|settings`), blocking invalid programmatic navigations before history writes.
- **Ancestor-gated loaders & retention:** root `workspaceLoader` runs once and stays retained across nested navigations; `projectLoader` reads ancestor data via `workspaceLoader.Get(in.Match)`.
- **Non-error redirects:** `/legacy` → `/projects` and `/projects/99` → `/projects/1?tab=overview`.
- **Error boundaries & retry:** `/projects/3` simulates a transient loader failure rendered through `Adapter.Error` and recovered via `core.Router.Retry()`.
- **Not-found handling:** `/projects/1/extra/segments` matches the nested `projects-catchall` route; `/nowhere` triggers `core.StateNotFound` and `Adapter.NotFound`.
- **Layout state retention:** `ui.Local` counters inside both the root shell and the pathless `workspace` layout survive child route changes.
- **Native links, back/forward & deep links:** `mygo.Link`, `mygo.NamedLink`, `ui.BackButton`/`ui.ForwardButton`, and `mygo.ParseDeepLink` (`lessrouter://projects/2?tab=tasks`).
