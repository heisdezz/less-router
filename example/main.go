// Command example demonstrates a multi-screen native MyGo desktop app built
// with less-router/core, less-router/mygo, and github.com/lobehub/lobe-mygo.
//
// Interactive window: go run ./example
// With SQLite cache:  go run ./example -cache=sqlite -cache-path=/tmp/less-router.db
// With bbolt cache:   go run ./example -cache=bbolt  -cache-path=/tmp/less-router.bolt
// Headless checks:    go run ./example -headless
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"less-router/cache/bbolt"
	"less-router/cache/sqlite"
	"less-router/core"
	mygoadapter "less-router/mygo"
)

// ---- Domain models & decoded URL types ----

type Workspace struct {
	Name  string
	Owner string
}

type ProjectSummary struct {
	ID      int
	Name    string
	Tag     string
	Summary string
}

type ProjectDetail struct {
	ProjectSummary
	WorkspaceOwner string
	Tasks          []string
}

type ProjectsSearch struct {
	Query string
}

type ProjectData struct {
	ID  int
	Tab string
}

type CatchAllData struct {
	Rest string
}

var catalog = []ProjectSummary{
	{ID: 1, Name: "less-router Core", Tag: "router", Summary: "Deterministic matcher, URL codecs, and transition engine."},
	{ID: 2, Name: "MyGo Native Adapter", Tag: "ui", Summary: "Bridges core.Router to MyGo ui.Router and native links."},
	{ID: 3, Name: "Billing Migration", Tag: "ops", Summary: "Demonstrates loader error recovery via Retry()."},
}

var projectTasks = map[int][]string{
	1: {"Normalize path segments", "Canonicalize search params", "Run ancestor-gated loaders"},
	2: {"Retain pathless layout state", "Render nested error boundaries", "Adopt OS deep links"},
	3: {"Verify retryable loader failure", "Re-run failed leaf without refetching ancestors"},
}

// ---- Route decoders ----

func parseProjectsSearch(raw core.RawRouteData) (ProjectsSearch, error) {
	q, _ := raw.SearchValue("q")
	return ProjectsSearch{Query: strings.TrimSpace(q)}, nil
}

func parseProjectData(raw core.RawRouteData) (ProjectData, error) {
	rawID, ok := raw.Param("projectID")
	if !ok {
		return ProjectData{}, errors.New("missing projectID parameter")
	}
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return ProjectData{}, fmt.Errorf("projectID %q must be a positive integer", rawID)
	}
	tab, hasTab := raw.SearchValue("tab")
	if !hasTab || tab == "" {
		tab = "overview"
	}
	switch tab {
	case "overview", "tasks", "settings":
	default:
		return ProjectData{}, fmt.Errorf("unsupported tab %q (expected overview, tasks, or settings)", tab)
	}
	return ProjectData{ID: id, Tab: tab}, nil
}

func parseCatchAll(raw core.RawRouteData) (CatchAllData, error) {
	rest, _ := raw.Param("rest")
	return CatchAllData{Rest: rest}, nil
}

// ---- App wiring ----

type demoApp struct {
	core    *core.Router
	history *mygoadapter.History
	adapter *mygoadapter.Adapter
	cache   *core.MemoryCache

	cacheMode  string
	loaderRuns atomic.Int64

	// Shell UI state (main-thread-only).
	sidebarOpen   bool
	sidebarWidth  float32
	foldedGroups  map[string]bool
	themeOverride *bool

	mu           sync.Mutex
	failProject3 bool
	lastNavErr   string
	win          *mygo.Window
}

func openCacheBackend(mode, dbPath string) (*core.MemoryCache, string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "memory"
	}
	if mode == "none" || mode == "off" {
		return nil, "off", nil
	}

	var store core.PersistentCacheStore
	switch mode {
	case "memory":
	case "sqlite":
		if dbPath == "" {
			dbPath = filepath.Join(os.TempDir(), "less-router-example.sqlite")
		}
		s, err := sqlite.Open(dbPath)
		if err != nil {
			return nil, "", err
		}
		store = s
	case "bbolt", "bolt":
		mode = "bbolt"
		if dbPath == "" {
			dbPath = filepath.Join(os.TempDir(), "less-router-example.bolt")
		}
		s, err := bbolt.Open(dbPath)
		if err != nil {
			return nil, "", err
		}
		store = s
	default:
		return nil, "", fmt.Errorf("unknown -cache backend %q (expected memory, sqlite, bbolt, or none)", mode)
	}

	return core.NewMemoryCache(core.CacheConfig{
		MaxEntries: 128,
		DefaultPolicy: core.CachePolicy{
			StaleTime: 15 * time.Second,
			MaxAge:    5 * time.Minute,
		},
		Store: store,
	}), mode, nil
}

func newDemoApp(initial string) (*demoApp, error) {
	return newDemoAppWithCache(initial, "memory", "")
}

func newDemoAppWithCache(initial, cacheMode, cachePath string) (*demoApp, error) {
	memCache, normalizedMode, err := openCacheBackend(cacheMode, cachePath)
	if err != nil {
		return nil, err
	}

	app := &demoApp{
		cache:        memCache,
		cacheMode:    normalizedMode,
		sidebarOpen:  true,
		sidebarWidth: 252,
		foldedGroups: make(map[string]bool),
		failProject3: true,
	}
	views := mygoadapter.NewViewRegistry()

	// 1. Declare typed route handles explicitly so loaders and views can read
	// ancestor data without string lookups or reflection.
	root := core.Root("root", core.NoData)
	home := core.Index("home", core.NoData)
	workspaceLayout := core.Layout("workspace", core.NoData)
	projects := core.Path("projects", "projects", parseProjectsSearch)
	projectsIndex := core.Index("projects-index", core.NoData)
	project := core.Path("project", "{projectID}", parseProjectData)
	projectsCatchAll := core.CatchAll("projects-catchall", parseCatchAll)
	legacy := core.Path("legacy", "legacy", core.NoData)

	// Top-level unmatched routes (like /nowhere) fall through to Adapter.NotFound
	// (core.StateNotFound), while unmatched paths inside /projects/... hit projectsCatchAll.
	root.Add(home, workspaceLayout, legacy)
	workspaceLayout.Add(projects)
	projects.Add(projectsIndex, project, projectsCatchAll)

	// 2. Attach loaders. Ancestor loaders run before descendants and are
	// retained when their params/search are unchanged; cached responses avoid
	// re-running loaders on back/forward navigation.
	workspaceLoader := core.WithLoader(root, func(ctx context.Context, in core.LoadInput[struct{}]) (core.LoaderOutput[Workspace], error) {
		app.loaderRuns.Add(1)
		return core.LoaderOutput[Workspace]{
			Data: Workspace{Name: "MyGo Studio", Owner: "destiny"},
		}, nil
	}, core.WithStaleTime(30*time.Second), core.WithMaxAge(10*time.Minute))

	projectsLoader := core.WithLoader(projects, func(ctx context.Context, in core.LoadInput[ProjectsSearch]) (core.LoaderOutput[[]ProjectSummary], error) {
		app.loaderRuns.Add(1)
		q := strings.ToLower(in.Data.Query)
		var out []ProjectSummary
		for _, p := range catalog {
			if q == "" || strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Tag), q) {
				out = append(out, p)
			}
		}
		return core.LoaderOutput[[]ProjectSummary]{Data: out}, nil
	})

	projectLoader := core.WithLoader(project, func(ctx context.Context, in core.LoadInput[ProjectData]) (core.LoaderOutput[ProjectDetail], error) {
		app.loaderRuns.Add(1)
		// Non-error loader redirect: archived project 99 -> project 1 (never cached).
		if in.Data.ID == 99 {
			target, err := core.ParseLocation("/projects/1?tab=overview")
			if err != nil {
				return core.LoaderOutput[ProjectDetail]{}, err
			}
			return core.LoaderOutput[ProjectDetail]{
				Redirect: &core.Redirect{To: target, Replace: true},
			}, nil
		}

		// Retryable loader failure on project 3 (errors are never cached).
		if in.Data.ID == 3 {
			app.mu.Lock()
			shouldFail := app.failProject3
			app.mu.Unlock()
			if shouldFail {
				return core.LoaderOutput[ProjectDetail]{}, errors.New("simulated backend timeout loading project #3")
			}
		}

		// Consume ancestor loader data via the typed LoaderRef handle.
		owner := "unknown"
		if ws, ok := workspaceLoader.Get(in.Match); ok {
			owner = ws.Owner
		}

		for _, p := range catalog {
			if p.ID == in.Data.ID {
				return core.LoaderOutput[ProjectDetail]{
					Data: ProjectDetail{
						ProjectSummary: p,
						WorkspaceOwner: owner,
						Tasks:          projectTasks[p.ID],
					},
				}, nil
			}
		}
		return core.LoaderOutput[ProjectDetail]{}, fmt.Errorf("project #%d does not exist", in.Data.ID)
	})

	// Legacy route redirects cleanly to /projects.
	core.WithLoader(legacy, func(ctx context.Context, in core.LoadInput[struct{}]) (core.LoaderOutput[struct{}], error) {
		target, err := core.ParseLocation("/projects")
		if err != nil {
			return core.LoaderOutput[struct{}]{}, err
		}
		return core.LoaderOutput[struct{}]{
			Redirect: &core.Redirect{To: target, Replace: true},
		}, nil
	})

	// 3. Register Lobe-styled views for every route.
	registerViews(
		app, views,
		root, home, workspaceLayout, projects, projectsIndex, project, projectsCatchAll, legacy,
		workspaceLoader, projectsLoader, projectLoader,
	)

	uiRouter := ui.NewRouter(initial)
	hist := mygoadapter.NewHistory(uiRouter)
	opts := []core.Option{core.WithHistory(hist)}
	if memCache != nil {
		opts = append(opts, core.WithCache(memCache))
	}
	cr, err := core.New(root, opts...)
	if err != nil {
		if memCache != nil {
			_ = memCache.Close()
		}
		return nil, err
	}
	adapter := mygoadapter.New(cr, hist, views)
	configureAdapterBoundaries(app, adapter)

	app.core = cr
	app.history = hist
	app.adapter = adapter

	cr.Subscribe(func(core.Transition) {
		app.mu.Lock()
		win := app.win
		app.mu.Unlock()
		if win != nil {
			win.Invalidate()
		}
	})

	if err := adapter.Start(); err != nil {
		cr.Close()
		if memCache != nil {
			_ = memCache.Close()
		}
		return nil, err
	}
	return app, nil
}

func (a *demoApp) close() {
	if a.core != nil {
		a.core.Close()
	}
	if a.cache != nil {
		_ = a.cache.Close()
	}
}

func (a *demoApp) setNavErr(msg string) {
	a.mu.Lock()
	a.lastNavErr = msg
	a.mu.Unlock()
}

func (a *demoApp) navURL(raw string) {
	if err := a.core.Nav(raw); err != nil {
		a.setNavErr(err.Error())
		return
	}
	a.setNavErr("")
}

func (a *demoApp) navNamed(id string, params map[string]string, search core.Search) {
	if err := a.core.Navigate(context.Background(), core.Named(id, params, search)); err != nil {
		a.setNavErr(err.Error())
		return
	}
	a.setNavErr("")
}

func (a *demoApp) triggerDeepLink(raw string) {
	loc, err := mygoadapter.ParseDeepLink(raw)
	if err != nil {
		a.setNavErr(err.Error())
		return
	}
	if err := a.history.Push(loc); err != nil {
		a.setNavErr(err.Error())
		return
	}
	if err := a.core.Adopt(loc); err != nil {
		a.setNavErr(err.Error())
		return
	}
	a.setNavErr("")
}

func mustLoc(raw string) core.Location {
	loc, err := core.ParseLocation(raw)
	if err != nil {
		panic(err)
	}
	return loc
}

// ---- Headless walkthrough & interactive entry ----

func runHeadless(cacheMode, cachePath string) int {
	app, err := newDemoAppWithCache("/", cacheMode, cachePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init failed: %v\n", err)
		return 1
	}
	defer app.close()
	app.history.Router().Transition = ui.TransitionNone
	tt := ui.NewTester(app.view, 1200, 780)
	tt.Frame()

	type check struct {
		name string
		ok   bool
		info string
	}
	var checks []check
	record := func(name string, ok bool, format string, args ...any) {
		checks = append(checks, check{name: name, ok: ok, info: fmt.Sprintf(format, args...)})
	}

	record("initial-home", tt.HasText("Welcome to MyGo Studio") && tt.HasText("MyGo Studio") && tt.HasText("Router Demos"), "loc=%s", app.core.Location())

	// Increment root layout state and navigate via sidebar / NamedLink.
	_ = tt.Click("Shell notes: 0")
	tt.Frame()
	_ = tt.Click("Open Project #2 Tasks")
	tt.Frame()
	record("named-link-project2", app.core.Location().String() == "/projects/2?tab=tasks" && tt.HasText("Project #2: MyGo Native Adapter") && tt.HasText("- Adopt OS deep links"), "loc=%s", app.core.Location())

	_ = tt.Click("Pinned items: 0")
	tt.Frame()
	_ = tt.Click("Tab: Settings")
	tt.Frame()
	record("tab-search-and-state", app.core.Location().String() == "/projects/2?tab=settings" && tt.HasText("Shell notes: 1") && tt.HasText("Pinned items: 1"), "loc=%s", app.core.Location())

	// Redirect /legacy -> /projects via sidebar.
	_ = tt.Click("Legacy Redirect")
	tt.Frame()
	record("redirect-legacy", app.core.Location().String() == "/projects" && tt.HasText("Projects (3, filter=all)"), "loc=%s", app.core.Location())

	// Back/forward cache hit when enabled.
	runsBeforeBack := app.loaderRuns.Load()
	app.history.Back()
	tt.Frame()
	runsAfterBack := app.loaderRuns.Load()
	cacheOK := app.cache == nil || runsAfterBack == runsBeforeBack
	record("back-cache-hit", app.core.Location().String() == "/projects/2?tab=settings" && cacheOK, "runs=%d->%d", runsBeforeBack, runsAfterBack)
	app.history.Forward()
	tt.Frame()

	// Loader failure on /projects/3 + Retry recovery.
	_ = app.core.Nav("/projects/3")
	tt.Frame()
	record("loader-error", tt.HasText("Route error (project)") && tt.HasText("simulated backend timeout"), "loc=%s", app.core.Location())
	_ = tt.Click("Fix & Retry")
	tt.Frame()
	record("loader-retry", tt.HasText("Project #3: Billing Migration") && tt.HasText("Pinned items: 1"), "loc=%s", app.core.Location())

	// Pre-flight validation failure leaves committed route untouched.
	app.navURL("/projects/abc")
	tt.Frame()
	record("preflight-invalid-param", app.core.Location().String() == "/projects/3" && tt.HasText("Pre-flight blocked navigation"), "loc=%s", app.core.Location())

	// Top-level not-found (/nowhere) via sidebar.
	_ = tt.Click("Missing Page")
	tt.Frame()
	record("not-found", app.core.State() == core.StateNotFound && tt.HasText("404 — Page not found"), "loc=%s state=%s", app.core.Location(), app.core.State())

	passed := 0
	for _, c := range checks {
		status := "PASS"
		if !c.ok {
			status = "FAIL"
		} else {
			passed++
		}
		fmt.Printf("%s  %-26s  %s\n", status, c.name, c.info)
	}
	fmt.Printf("\n%d/%d headless checks passed\n", passed, len(checks))
	if passed != len(checks) {
		return 1
	}
	return 0
}

func runInteractive(cacheMode, cachePath string) {
	app, err := newDemoAppWithCache("/", cacheMode, cachePath)
	if err != nil {
		log.Fatal(err)
	}
	defer app.close()
	mygo.App.OnOpenURL(app.adapter.DeepLinkHandler())
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "less-router — MyGo Studio",
			Width:           1200,
			Height:          780,
			MinWidth:        880,
			MinHeight:       560,
			BackgroundColor: "light-dark(#f8f8f8, #000000)",
			Content:         ui.View(app.view),
		})
		app.mu.Lock()
		app.win = win
		app.mu.Unlock()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func main() {
	headlessFlag := flag.Bool("headless", false, "run headless verification checks instead of opening a native window")
	cacheFlag := flag.String("cache", "memory", "loader cache backend: memory, sqlite, bbolt, or none")
	cachePathFlag := flag.String("cache-path", "", "optional database path for sqlite or bbolt cache")
	flag.Parse()
	if *headlessFlag {
		os.Exit(runHeadless(*cacheFlag, *cachePathFlag))
	}
	runInteractive(*cacheFlag, *cachePathFlag)
}
