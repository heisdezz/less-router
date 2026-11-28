// Command example demonstrates a multi-screen native MyGo desktop app built
// with less-router/core and less-router/mygo.
//
// Interactive window: go run ./example
// Headless checks:    go run ./example -headless
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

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

	mu           sync.Mutex
	failProject3 bool
	lastNavErr   string
	win          *mygo.Window
}

func newDemoApp(initial string) (*demoApp, error) {
	app := &demoApp{failProject3: true}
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

	// Note: top-level unmatched routes (like /nowhere) fall through to
	// Adapter.NotFound (core.StateNotFound), while unmatched paths inside
	// /projects/... (like /projects/1/extra) hit projectsCatchAll.
	root.Add(home, workspaceLayout, legacy)
	workspaceLayout.Add(projects)
	projects.Add(projectsIndex, project, projectsCatchAll)

	// 2. Attach loaders. Ancestor loaders run before descendants and are
	// retained when their params/search are unchanged.
	workspaceLoader := core.WithLoader(root, func(ctx context.Context, in core.LoadInput[struct{}]) (core.LoaderOutput[Workspace], error) {
		return core.LoaderOutput[Workspace]{
			Data: Workspace{Name: "MyGo Studio", Owner: "destiny"},
		}, nil
	})

	projectsLoader := core.WithLoader(projects, func(ctx context.Context, in core.LoadInput[ProjectsSearch]) (core.LoaderOutput[[]ProjectSummary], error) {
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
		// Non-error loader redirect: archived project 99 -> project 1.
		if in.Data.ID == 99 {
			target, err := core.ParseLocation("/projects/1?tab=overview")
			if err != nil {
				return core.LoaderOutput[ProjectDetail]{}, err
			}
			return core.LoaderOutput[ProjectDetail]{
				Redirect: &core.Redirect{To: target, Replace: true},
			}, nil
		}

		// Retryable loader failure on project 3.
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

	// 3. Attach native MyGo views through core.WithView + mygo.Register.
	core.WithView(root, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			ws, _ := workspaceLoader.Get(rc.Match)
			ui.Column(c).Padding(16).Gap(10).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.BackButton(c, app.history.Router())
					ui.ForwardButton(c, app.history.Router())
					ui.Text(c, fmt.Sprintf("%s (%s)", ws.Name, ws.Owner)).FontSize(18).Bold()
					ui.Spacer(c)
					ui.Badge(c, ctx.Location.String())
				})

				ui.Row(c).Gap(8).Children(func() {
					mygoadapter.Link(c, "Home", mustLoc("/"))
					mygoadapter.Link(c, "Projects", mustLoc("/projects"))
					mygoadapter.Link(c, "Legacy Redirect", mustLoc("/legacy"))
					mygoadapter.Link(c, "Missing Page", mustLoc("/nowhere"))

					// Stateful widget inside the root layout: its count persists
					// across child navigations because root is mapped with /{rest...}.
					shellBox := ui.Row(c).Gap(4)
					shellBox.Children(func() {
						n := ui.Local(shellBox, "shellCounter", func() int { return 0 })
						if ui.Button(c, fmt.Sprintf("Shell notes: %d", *n)).Clicked() {
							*n++
						}
					})
				})

				app.mu.Lock()
				navErr := app.lastNavErr
				app.mu.Unlock()
				if navErr != "" {
					ui.Row(c).Gap(8).Children(func() {
						ui.Text(c, "Pre-flight blocked: "+navErr)
						if ui.Button(c, "Dismiss error").Clicked() {
							app.setNavErr("")
						}
					})
				}
				ui.Divider(c)
			})
		}
	})

	core.WithView(home, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			ws, _ := workspaceLoader.Get(rc.Match)
			ui.Column(c).Padding(16).Gap(10).Children(func() {
				ui.Text(c, "Welcome to "+ws.Name).FontSize(22).Bold()
				ui.Text(c, "Explore nested layouts, typed params & search validation, loaders, redirects, error recovery, and deep links.")

				ui.Row(c).Gap(8).Children(func() {
					_, _ = mygoadapter.NamedLink(c, "Browse Router Projects", "/projects", core.Search{
						Pairs: []core.Pair{{Key: "q", Value: "router"}},
					})
					_, _ = mygoadapter.NamedLink(c, "Open Project #2 Tasks", "/projects/2", core.Search{
						Pairs: []core.Pair{{Key: "tab", Value: "tasks"}},
					})
					if ui.PrimaryButton(c, "Navigate Named (#1)").Clicked() {
						app.navNamed("project", map[string]string{"projectID": "1"}, core.Search{
							Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
						})
					}
				})

				ui.Row(c).Gap(8).Children(func() {
					mygoadapter.Link(c, "Archived Project #99 (Redirect)", mustLoc("/projects/99"))
					mygoadapter.Link(c, "Failing Project #3 (Error + Retry)", mustLoc("/projects/3"))
					if ui.Button(c, "Trigger Invalid Param (/projects/abc)").Clicked() {
						app.navURL("/projects/abc")
					}
					if ui.Button(c, "Simulate Deep Link").Clicked() {
						if loc, err := mygoadapter.ParseDeepLink("lessrouter://projects/2?tab=tasks"); err == nil {
							_ = app.history.Push(loc)
							_ = app.core.Adopt(loc)
						}
					}
				})
			})
		}
	})

	core.WithView(workspaceLayout, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			ui.Column(c).Padding(16, 16, 4, 16).Gap(6).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, "Workspace Layout (pathless)").Bold()
					box := ui.Row(c).Gap(4)
					box.Children(func() {
						pinned := ui.Local(box, "pinnedCount", func() int { return 0 })
						if ui.Button(c, fmt.Sprintf("Pinned items: %d", *pinned)).Clicked() {
							*pinned++
						}
					})
				})
			})
		}
	})

	core.WithView(projects, func(rc *core.RouteContext, search ProjectsSearch) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			items, _ := projectsLoader.Get(rc.Match)
			filterLabel := search.Query
			if filterLabel == "" {
				filterLabel = "all"
			}
			ui.Column(c).Padding(16, 16, 8, 16).Gap(8).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, fmt.Sprintf("Projects (%d, filter=%s)", len(items), filterLabel)).FontSize(16).Bold()
					mygoadapter.Link(c, "All", mustLoc("/projects"))
					_, _ = mygoadapter.NamedLink(c, "Tag: router", "/projects", core.Search{
						Pairs: []core.Pair{{Key: "q", Value: "router"}},
					})
					_, _ = mygoadapter.NamedLink(c, "Tag: ui", "/projects", core.Search{
						Pairs: []core.Pair{{Key: "q", Value: "ui"}},
					})
					mygoadapter.Link(c, "Nested CatchAll", mustLoc("/projects/1/extra/segments"))
				})
				ui.Divider(c)
			})
		}
	})

	core.WithView(projectsIndex, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			items, _ := projectsLoader.Get(rc.Match)
			ui.Column(c).Padding(16, 16, 16, 16).Gap(8).Children(func() {
				if len(items) == 0 {
					ui.Text(c, "No projects match the active query filter.")
					return
				}
				for _, p := range items {
					p := p
					ui.Row(c).Gap(8).Children(func() {
						ui.Text(c, fmt.Sprintf("#%d %s [%s]", p.ID, p.Name, p.Tag)).Bold()
						ui.Text(c, p.Summary)
						_, _ = mygoadapter.NamedLink(c, fmt.Sprintf("Open #%d", p.ID), fmt.Sprintf("/projects/%d", p.ID), core.Search{
							Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
						})
					})
				}
			})
		}
	})

	core.WithView(project, func(rc *core.RouteContext, data ProjectData) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			detail, ok := projectLoader.Get(rc.Match)
			ui.Column(c).Padding(16).Gap(10).Children(func() {
				if !ok {
					ui.Text(c, fmt.Sprintf("Project #%d unavailable", data.ID))
					return
				}
				ui.Text(c, fmt.Sprintf("Project #%d: %s", detail.ID, detail.Name)).FontSize(20).Bold()
				ui.Text(c, fmt.Sprintf("Owner: %s | Active tab: %s", detail.WorkspaceOwner, data.Tab))

				ui.Row(c).Gap(8).Children(func() {
					path := fmt.Sprintf("/projects/%d", detail.ID)
					_, _ = mygoadapter.NamedLink(c, "Tab: Overview", path, core.Search{
						Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
					})
					_, _ = mygoadapter.NamedLink(c, "Tab: Tasks", path, core.Search{
						Pairs: []core.Pair{{Key: "tab", Value: "tasks"}},
					})
					_, _ = mygoadapter.NamedLink(c, "Tab: Settings", path, core.Search{
						Pairs: []core.Pair{{Key: "tab", Value: "settings"}},
					})
				})

				ui.Divider(c)
				switch data.Tab {
				case "overview":
					ui.Text(c, detail.Summary)
				case "tasks":
					for _, task := range detail.Tasks {
						ui.Text(c, "- "+task)
					}
				case "settings":
					ui.Text(c, fmt.Sprintf("Settings for %s (tag=%s)", detail.Name, detail.Tag))
				}
			})
		}
	})

	core.WithView(projectsCatchAll, func(rc *core.RouteContext, data CatchAllData) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			ui.Column(c).Padding(16).Gap(8).Children(func() {
				ui.Text(c, "Projects sub-route not found").FontSize(18).Bold()
				ui.Text(c, "Unmatched tail: "+data.Rest)
				mygoadapter.Link(c, "Return to Projects", mustLoc("/projects"))
			})
		}
	})

	mygoadapter.Register(views, root)
	mygoadapter.Register(views, home)
	mygoadapter.Register(views, workspaceLayout)
	mygoadapter.Register(views, projects)
	mygoadapter.Register(views, projectsIndex)
	mygoadapter.Register(views, project)
	mygoadapter.Register(views, projectsCatchAll)
	mygoadapter.Register(views, legacy)

	uiRouter := ui.NewRouter(initial)
	hist := mygoadapter.NewHistory(uiRouter)
	cr, err := core.New(root, core.WithHistory(hist))
	if err != nil {
		return nil, err
	}
	adapter := mygoadapter.New(cr, hist, views)
	adapter.Pending = func(c *ui.Context, _ *ui.Route, ctx mygoadapter.ViewContext) {
		ui.Column(c).Padding(16).Children(func() {
			ui.Text(c, "Loading "+ctx.Match.RouteID+"...")
		})
	}
	adapter.Error = func(c *ui.Context, _ *ui.Route, ctx mygoadapter.ViewContext) {
		ui.Column(c).Padding(16).Gap(8).Children(func() {
			ui.Text(c, "Route error ("+ctx.Match.RouteID+")").FontSize(18).Bold()
			if ctx.Err != nil {
				ui.Text(c, ctx.Err.Error())
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, "Fix & Retry").Clicked() {
					app.mu.Lock()
					app.failProject3 = false
					app.mu.Unlock()
					_ = app.core.Retry()
				}
				mygoadapter.Link(c, "Return to Projects", mustLoc("/projects"))
			})
		})
	}
	adapter.NotFound = func(c *ui.Context, _ *ui.Route, ctx mygoadapter.ViewContext) {
		ui.Column(c).Padding(16).Gap(10).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				ui.BackButton(c, app.history.Router())
				ui.ForwardButton(c, app.history.Router())
				ui.Text(c, "404 — Page not found").FontSize(20).Bold()
			})
			ui.Text(c, "No route matched: "+ctx.Location.String())
			mygoadapter.Link(c, "Back to Home", mustLoc("/"))
		})
	}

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
		return nil, err
	}
	return app, nil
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

func mustLoc(raw string) core.Location {
	loc, err := core.ParseLocation(raw)
	if err != nil {
		panic(err)
	}
	return loc
}

// ---- Headless walkthrough & interactive entry ----

func runHeadless() int {
	app, err := newDemoApp("/")
	if err != nil {
		fmt.Fprintf(os.Stderr, "init failed: %v\n", err)
		return 1
	}
	app.history.Router().Transition = ui.TransitionNone
	tt := ui.NewTester(app.adapter.View, 900, 640)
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

	record("initial-home", tt.HasText("Welcome to MyGo Studio") && tt.HasText("MyGo Studio (destiny)"), "loc=%s", app.core.Location())

	// Increment root & pathless layout state, then verify retention across child routes.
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

	// Redirect /legacy -> /projects.
	_ = tt.Click("Legacy Redirect")
	tt.Frame()
	record("redirect-legacy", app.core.Location().String() == "/projects" && tt.HasText("Projects (3, filter=all)"), "loc=%s", app.core.Location())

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
	record("preflight-invalid-param", app.core.Location().String() == "/projects/3" && tt.HasText("Pre-flight blocked:"), "loc=%s", app.core.Location())

	// Top-level not-found (/nowhere).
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

func runInteractive() {
	app, err := newDemoApp("/")
	if err != nil {
		log.Fatal(err)
	}
	mygo.App.OnOpenURL(app.adapter.DeepLinkHandler())
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:   "less-router Example — MyGo Studio",
			Width:   960,
			Height:  680,
			Content: ui.View(app.adapter.View),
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
	flag.Parse()
	if *headlessFlag {
		os.Exit(runHeadless())
	}
	runInteractive()
}
