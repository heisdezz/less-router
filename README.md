# less-router

A routing library for [MyGo](https://github.com/egoist/mygo) native UI applications. It brings a route tree, nested layouts, typed URL state, loaders, and predictable navigation to Go without copying React-style hooks or relying on reflection.

The core is framework-independent: matching, URL codecs, transition state, loader caching/revalidation, and loader orchestration can be tested without importing MyGo or opening a window. A small adapter connects the core to MyGo's native `ui` package.

**Current target:** native Go UI on desktop (macOS, Linux, Windows), headlessly testable on Linux. WASM/browser builds, webview frontends, and server rendering are out of scope for now. See [docs/architecture.md](docs/architecture.md) for the decisions behind that scope.

## Requirements

- Go 1.27.4 or newer
- MyGo v0.10.0 or newer (`github.com/egoist/mygo`), native UI path only
- A window using `github.com/egoist/mygo/ui`

The module path is `less-router`. While developing locally, point your app at it with a `replace` directive:

```go
// in your app's go.mod
require less-router v0.0.0

replace less-router => ../mygo-router
```

## Quick start

The example below defines a root layout, an index route, a path-consuming `projects` layout, and a typed `{id}` leaf. Views are ordinary Go functions; the adapter narrows the core's opaque view slot to a `mygo.View` once, at render time. For a larger app — typed search validation, ancestor loader data, redirects, error/retry UI, loader caching, and deep links — see [`example/main.go`](example/main.go).

```go
package main

import (
    "fmt"
    "log"

    mygoapp "github.com/egoist/mygo"
    "github.com/egoist/mygo/ui"

    "less-router/core"
    "less-router/mygo"
)

type projectData struct{ ID string }

func decodeProject(raw core.RawRouteData) (projectData, error) {
    id, ok := raw.Param("id")
    if !ok || id == "" {
        return projectData{}, fmt.Errorf("missing project id")
    }
    return projectData{ID: id}, nil
}

func main() {
    views := mygo.NewViewRegistry()

    root := core.Root("root", core.NoData)
    home := core.Index("home", core.NoData)
    projects := core.Path("projects", "projects", core.NoData)
    project := core.Path("project", "{id}", decodeProject)
    root.Add(home, projects)
    projects.Add(project)

    core.WithView(root, func(*core.RouteContext, struct{}) mygo.View {
        return func(c *ui.Context, r *ui.Route, _ mygo.ViewContext) { r.Title("App") }
    })
    core.WithView(home, func(*core.RouteContext, struct{}) mygo.View {
        return func(c *ui.Context, _ *ui.Route, _ mygo.ViewContext) {
            ui.Text(c, "Home")
            loc, _ := core.ParseLocation("/projects")
            mygo.Link(c, "Projects", loc)
        }
    })
    core.WithView(projects, func(*core.RouteContext, struct{}) mygo.View {
        return func(c *ui.Context, _ *ui.Route, _ mygo.ViewContext) { ui.Text(c, "Projects") }
    })
    core.WithView(project, func(_ *core.RouteContext, d projectData) mygo.View {
        return func(c *ui.Context, _ *ui.Route, ctx mygo.ViewContext) {
            ui.Text(c, "Project "+d.ID+" at "+ctx.Location.String())
        }
    })

    // Register each route's view with the adapter.
    for _, node := range []core.Node{root, home, projects, project} {
        switch n := node.(type) {
        case *core.Route[struct{}]:
            mygo.Register(views, n)
        case *core.Route[projectData]:
            mygo.Register(views, n)
        }
    }

    nav := mygo.NewHistory(ui.NewRouter("/"))
    cr, err := core.New(root, core.WithHistory(nav))
    if err != nil {
        log.Fatal(err)
    }
    a := mygo.New(cr, nav, views)
    if err := a.Start(); err != nil {
        log.Fatal(err)
    }

    mygoapp.App.OnOpenURL(a.DeepLinkHandler())
    mygoapp.App.WhenReady(func() {
        mygoapp.NewWindow(mygoapp.WindowOptions{
            Title:   "App",
            Content: ui.View(a.View),
        })
    })
    if err := mygoapp.App.Run(); err != nil {
        log.Fatal(err)
    }
}
```

Parameters live in the path pattern (`"{id}"`), never in a separate parameter node. A decoder turns raw, validated path and query input into your own type; errors become typed navigation errors that name the route and can be rendered at the route boundary.

## Navigation

```go
_ = cr.Nav("/projects/42")                       // raw canonical location
_ = cr.Navigate(ctx, core.URL("/projects/42"))   // with a caller context
_ = cr.Navigate(ctx, core.Named("project",
    map[string]string{"id": "42"}, core.Search{}))
_ = cr.Pop(-1)                                   // history back
```

`mygo.Link` and `mygo.NamedLink` build hrefs with the same canonical serializer the router uses. OS deep links are parsed by `mygo.ParseDeepLink` and adopted through `Adapter.DeepLinkHandler()`.

`ui.Router` owns the physical history and native back stack. Programmatic navigation is validated before the adapter calls `Push`/`Replace`; link clicks and back/forward keys commit first and are adopted at frame time. A failed link or back/forward navigation therefore leaves the URL at the failed destination until the next navigation, with an error shown at the failing route.

## Loaders, Caching & Revalidation

```go
type project struct {
    ID      string
    Deleted bool
}

loader := core.WithLoader(project,
    func(ctx context.Context, in core.LoadInput[projectData]) (core.LoaderOutput[project], error) {
        p, err := fetchProject(ctx, in.Data.ID)
        if err != nil {
            return core.LoaderOutput[project]{}, err
        }
        if p.Deleted {
            to, _ := core.ParseLocation("/projects")
            return core.LoaderOutput[project]{
                Redirect: &core.Redirect{To: to},
            }, nil
        }
        return core.LoaderOutput[project]{Data: *p}, nil
    },
    core.WithStaleTime(30*time.Second),
    core.WithMaxAge(5*time.Minute),
)

// Later, from a view:
if p, ok := loader.Get(cr.Current()); ok {
    _ = p
}
```

A redirect is a plain value, not an error. Loaders run root-first with ancestor gating; routes in disjoint subtrees run concurrently. Each transition has its own `context.Context`, and results from a superseded transition are discarded.

### Loader Cache (`core.MemoryCache`) & Optional Persistent L2 Stores

Attach a pure-stdlib LRU/TTL `core.MemoryCache` via `core.WithCache(cache)` to avoid re-running loaders on back/forward navigation and support stale-while-revalidate (SWR) background refreshes:

```go
// Optional L2 backend: cache/sqlite (pure Go via modernc.org/sqlite) or cache/bbolt
store, err := sqlite.Open("/path/to/cache.db") // or bbolt.Open("/path/to/cache.bolt")
if err != nil {
    log.Fatal(err)
}
cache := core.NewMemoryCache(core.CacheConfig{
    MaxEntries:    256,
    DefaultPolicy: core.CachePolicy{StaleTime: 15 * time.Second, MaxAge: 5 * time.Minute},
    Store:         store, // nil for in-memory only
})
defer cache.Close()

cr, err := core.New(root, core.WithHistory(nav), core.WithCache(cache))
```

- **Per-route policy:** configure `core.WithStaleTime`, `core.WithMaxAge`, `core.WithCachePolicy`, `core.WithNoCache`, or custom persistence serialization via `core.WithCacheCodec[R]`. Redirects and loader errors are never cached.
- **Stale-while-revalidate (SWR):** entries past `StaleTime` but within `MaxAge` render immediately while refreshing in the background; when the refresh completes, the committed `MatchState` updates and emits a `StateCommitted` notification.
- **Invalidation & manual revalidation:**
  - `cr.Invalidate(nodes...)` clears cached entries for each route and its descendants (safe against in-flight cache poisoning via per-route epochs).
  - `cr.InvalidateAll()` clears all L1 and L2 entries.
  - `cr.Revalidate()` re-runs active loaders for the current location without writing a history entry.
  - `cr.InvalidateAndRevalidate(nodes...)` invalidates subtrees and refreshes if active.

## Behavior summary

- **Matching:** static segments beat parameters, which beat catch-alls; the leftmost differing segment decides. Equal-specificity siblings and invalid trees are rejected at `core.New`.
- **URLs:** raw `/` is split before decoding, so `%2F` stays data. Dot segments are resolved, trailing slashes canonicalize, duplicate query keys remain an ordered list, and malformed escapes are hard errors.
- **Lifecycle:** validation completes before any loader runs. The location advances at adoption or at the primary history write; the committed match advances when loaders finish.
- **Failures:** not-found is a committed outcome, not an error. Loader panics are recovered into typed errors. Redirects are capped at 10 hops and never add a second history entry.

The normative rules are in [docs/research/url-semantics.md](docs/research/url-semantics.md) and [docs/research/navigation-loaders.md](docs/research/navigation-loaders.md).

## Project layout

| Package         | Responsibility                                                                                                 |
| --------------- | -------------------------------------------------------------------------------------------------------------- |
| `core/`         | Route tree, matcher, URL codecs, transition state, loader orchestration, in-memory LRU/SWR cache, typed errors |
| `cache/sqlite/` | Optional pure-Go SQLite (`modernc.org/sqlite`) `PersistentCacheStore` L2 backend                               |
| `cache/bbolt/`  | Optional `go.etcd.io/bbolt` `PersistentCacheStore` L2 backend                                                  |
| `history/`      | Minimal history interface and an in-memory implementation for tests                                            |
| `mygo/`         | MyGo adapter: `ui.Router` history view, chain rendering, links, deep links, status views                       |
| `example/`      | Full native demo app with Lobe shell, sidebar, loaders, caching, redirects, error/retry UI, and deep links     |
| `spike/`        | Throwaway native app that verifies integration assumptions                                                     |

The core never imports MyGo or external database drivers. All `*ui.Router` access is main-thread only; loader results re-enter through `mygo.Adapter.Deliver`.

## Testing

```sh
go test ./...             # unit tests, no window required
go test -race ./...       # transition, cache, and loader concurrency
go vet ./...
go run ./spike            # headless native-UI checks (Linux)
go run ./spike -app       # interactive window
go run ./example          # full demo app (in-memory loader cache by default)
go run ./example -cache=sqlite
go run ./example -cache=bbolt
go run ./example -headless
```

The spike currently passes 20/20 checks, including verification that root and pathless layouts mapped with `/{rest...}` retain MyGo element state across multiple history entries.

## Known limitations

- Native UI only. No WASM/browser fragment history, webview routing, or SSR.
- `ui.Router` history is capped at 100 entries and retains element state for only the 10 nearest pages; history stack entries themselves are not persisted across launches (though loader responses can be persisted via `cache/sqlite` or `cache/bbolt`).
- Intent preloading, `BeforeLoad` and `OnPending` hooks, per-route not-found boundaries, relative redirects, code generation, and file-based routing are deferred.
- Compile-time guarantees cover view/loader input types and typed handle access. Route membership, parameter names, and navigation exhaustiveness are checked at registration or match time, not inferred across a hand-built tree.

## Releases

[`.github/workflows/release.yml`](.github/workflows/release.yml) runs on every push to `main`. It always tests and builds; it publishes a tag and GitHub release only when commits since the last `vX.Y.Z` tag require a version bump, using [Conventional Commits](https://www.conventionalcommits.org/):

| Commit type                                                 | Bump  |
| ----------------------------------------------------------- | ----- |
| `feat`                                                      | minor |
| `fix`, `perf`, `revert`                                     | patch |
| `type(scope)!:` or `BREAKING CHANGE:`                       | major |
| `docs`, `chore`, `style`, `refactor`, `test`, `build`, `ci` | none  |

Release artifacts include Linux, Windows, and macOS binaries for `example` and `spike`, plus `go.mod`/`go.sum`. With no existing tag, the baseline is `0.0.0`.

## Documentation

- [Product specification](product.md)
- [Architecture and API contract](docs/architecture.md)
- [Work plan](docs/tasks/README.md) and [progress tracker](docs/tasks/progress.md)
- Research: [MyGo integration](docs/research/mygo-integration.md), [route API](docs/research/route-api.md), [URL semantics](docs/research/url-semantics.md), [navigation and loaders](docs/research/navigation-loaders.md)
