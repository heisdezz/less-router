package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"less-router/core"
	mygoadapter "less-router/mygo"
)

func newTestDemo(t *testing.T) (*demoApp, *ui.Tester) {
	t.Helper()
	app, err := newDemoApp("/")
	if err != nil {
		t.Fatalf("newDemoApp: %v", err)
	}
	t.Cleanup(app.close)
	app.history.Router().Transition = ui.TransitionNone
	tt := ui.NewTester(app.view, 1200, 780)
	tt.Frame()
	return app, tt
}

func TestExampleAppFlows(t *testing.T) {
	app, tt := newTestDemo(t)

	// 1. Initial home renders Lobe shell (sidebar + topbar + breadcrumb) and root workspace loader.
	if !tt.HasText("Welcome to MyGo Studio") ||
		!tt.HasText("MyGo Studio") ||
		!tt.HasText("Router Demos") ||
		!tt.HasText("Owner: destiny") {
		t.Fatalf("unexpected initial texts: %q", tt.Texts())
	}

	// 2. Increment root layout counter, then click a typed NamedLink.
	if err := tt.Click("Shell notes: 0"); err != nil {
		t.Fatalf("click shell notes: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Open Project #2 Tasks"); err != nil {
		t.Fatalf("click project #2 link: %v", err)
	}
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects/2?tab=tasks" {
		t.Fatalf("location = %q, want /projects/2?tab=tasks", got)
	}
	if !tt.HasText("Project #2: MyGo Native Adapter") || !tt.HasText("- Adopt OS deep links") {
		t.Fatalf("project #2 tasks missing: %q", tt.Texts())
	}

	// 3. Increment pathless layout counter, switch query tab, and verify both
	// root and pathless layout states survive.
	if err := tt.Click("Pinned items: 0"); err != nil {
		t.Fatalf("click pinned items: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Tab: Settings"); err != nil {
		t.Fatalf("click tab settings: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Settings for MyGo Native Adapter (tag=ui)") {
		t.Fatalf("settings tab missing: %q", tt.Texts())
	}
	if !tt.HasText("Shell notes: 1") || !tt.HasText("Pinned items: 1") {
		t.Fatalf("layout state lost across tab change: %q", tt.Texts())
	}

	// 4. Filter projects via sidebar navigation + query search (?q=router) and verify ProjectsSearch.
	if err := tt.Click("Projects"); err != nil {
		t.Fatalf("click projects: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Tag: router"); err != nil {
		t.Fatalf("click router filter: %v", err)
	}
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects?q=router" {
		t.Fatalf("filtered location = %q", got)
	}
	if !tt.HasText("Projects (1, filter=router)") || !tt.HasText("#1 less-router Core") {
		t.Fatalf("filtered projects missing: %q", tt.Texts())
	}

	// 5. Nested CatchAll inside /projects/...
	if err := tt.Click("Nested CatchAll"); err != nil {
		t.Fatalf("click nested catch-all: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Projects sub-route not found") || !tt.HasText("Unmatched tail: 1/extra/segments") {
		t.Fatalf("catch-all view missing: %q", tt.Texts())
	}

	// 6. Programmatic navigation via core.Named.
	app.navNamed("project", map[string]string{"projectID": "1"}, core.Search{
		Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
	})
	tt.Frame()
	if !tt.HasText("Project #1: less-router Core") || !tt.HasText("Owner: destiny | Active tab: overview") {
		t.Fatalf("named navigation failed: %q", tt.Texts())
	}

	// 7. Redirects: /projects/99 -> /projects/1?tab=overview and /legacy -> /projects.
	if err := app.core.Nav("/projects/99"); err != nil {
		t.Fatalf("Nav /projects/99: %v", err)
	}
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects/1?tab=overview" {
		t.Fatalf("redirected location = %q, want /projects/1?tab=overview", got)
	}
	if err := tt.Click("Legacy Redirect"); err != nil {
		t.Fatalf("click legacy redirect: %v", err)
	}
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects" {
		t.Fatalf("legacy redirect location = %q, want /projects", got)
	}

	// 8. Loader failure on /projects/3 + Retry recovery while preserving ancestor state.
	if err := app.core.Nav("/projects/3"); err == nil {
		t.Fatal("expected /projects/3 loader failure")
	}
	tt.Frame()
	if !tt.HasText("Route error (project)") || !tt.HasText("simulated backend timeout") {
		t.Fatalf("error boundary missing: %q", tt.Texts())
	}
	if err := tt.Click("Fix & Retry"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Project #3: Billing Migration") || !tt.HasText("Pinned items: 1") {
		t.Fatalf("retry did not recover view cleanly: %q", tt.Texts())
	}

	// 9. Top-level NotFound (/nowhere) via sidebar and Back key returning to /projects/3.
	if err := tt.Click("Missing Page"); err != nil {
		t.Fatalf("click missing page: %v", err)
	}
	tt.Frame()
	if app.core.State() != core.StateNotFound || !tt.HasText("404 — Page not found") {
		t.Fatalf("not-found state=%v texts=%q", app.core.State(), tt.Texts())
	}
	runsBeforeBack := app.loaderRuns.Load()
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects/3" || !tt.HasText("Project #3: Billing Migration") {
		t.Fatalf("back from 404 failed: loc=%q texts=%q", got, tt.Texts())
	}
	if got := app.loaderRuns.Load(); got != runsBeforeBack {
		t.Fatalf("back navigation re-ran loaders (%d -> %d); expected cache hit", runsBeforeBack, got)
	}

	// Revalidate button forces a fresh loader run.
	if err := tt.Click("Revalidate"); err != nil {
		t.Fatalf("click revalidate: %v", err)
	}
	tt.Frame()
	if app.loaderRuns.Load() <= runsBeforeBack {
		t.Fatalf("expected Revalidate to re-run active loaders")
	}

	// 10. Pre-flight validation errors (bad param & bad query) keep committed route and show Alert.
	app.navURL("/projects/abc")
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects/3" || !tt.HasText("Pre-flight blocked navigation") {
		t.Fatalf("invalid param altered location=%q texts=%q", got, tt.Texts())
	}
	app.navURL("/projects/3?tab=bogus")
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects/3" || !tt.HasText("unsupported tab") {
		t.Fatalf("invalid tab altered location=%q texts=%q", got, tt.Texts())
	}
	if err := tt.Click("Dismiss error"); err != nil {
		t.Fatalf("click dismiss error: %v", err)
	}
	tt.Frame()
	if tt.HasText("Pre-flight blocked navigation") {
		t.Fatalf("alert did not dismiss: %q", tt.Texts())
	}

	// 11. Deep link adoption.
	loc, err := mygoadapter.ParseDeepLink("lessrouter://projects/2?tab=tasks")
	if err != nil {
		t.Fatalf("ParseDeepLink: %v", err)
	}
	if err := app.history.Push(loc); err != nil {
		t.Fatalf("history push deep link: %v", err)
	}
	if err := app.core.Adopt(loc); err != nil {
		t.Fatalf("adopt deep link: %v", err)
	}
	tt.Frame()
	if got := app.core.Location().String(); got != "/projects/2?tab=tasks" || !tt.HasText("Project #2: MyGo Native Adapter") {
		t.Fatalf("deep link failed: loc=%q texts=%q", got, tt.Texts())
	}
}

func TestExampleOptionalPersistentBackends(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		mode string
		file string
	}{
		{mode: "sqlite", file: filepath.Join(dir, "cache.sqlite")},
		{mode: "bbolt", file: filepath.Join(dir, "cache.bolt")},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			app1, err := newDemoAppWithCache("/", tc.mode, tc.file)
			if err != nil {
				t.Fatalf("open %s: %v", tc.mode, err)
			}
			_ = app1.core.Nav("/projects/2?tab=tasks")
			if app1.loaderRuns.Load() == 0 {
				t.Fatalf("expected initial loader runs > 0")
			}
			app1.close()

			app2, err := newDemoAppWithCache("/projects/2?tab=tasks", tc.mode, tc.file)
			if err != nil {
				t.Fatalf("reopen %s: %v", tc.mode, err)
			}
			defer app2.close()
			if got := app2.loaderRuns.Load(); got != 0 {
				t.Fatalf("%s cold restart ran %d loaders, want 0 (served from %s L2 store)", tc.mode, got, tc.mode)
			}
		})
	}
}

func TestLobeShellSidebarAndThemeControls(t *testing.T) {
	app, tt := newTestDemo(t)

	// Collapse and expand the sidebar via top bar ActionIcon.
	if !app.sidebarOpen || !tt.HasText("Workspace Projects") {
		t.Fatalf("expected sidebar open initially")
	}
	if err := tt.Click("Collapse sidebar"); err != nil {
		t.Fatalf("click collapse sidebar: %v", err)
	}
	tt.Frame()
	if app.sidebarOpen {
		t.Fatalf("expected sidebarOpen=false after collapsing")
	}
	if err := tt.Click("Expand sidebar"); err != nil {
		t.Fatalf("click expand sidebar: %v", err)
	}
	tt.Frame()
	if !app.sidebarOpen {
		t.Fatalf("expected sidebarOpen=true after expanding")
	}

	// Fold and unfold the Workspace Projects sidebar group.
	if err := tt.Click("Workspace Projects"); err != nil {
		t.Fatalf("click Workspace Projects group: %v", err)
	}
	tt.Frame()
	if !app.foldedGroups["projects"] {
		t.Fatalf("expected projects group to fold")
	}
	if err := tt.Click("Workspace Projects"); err != nil {
		t.Fatalf("click Workspace Projects group to unfold: %v", err)
	}
	tt.Frame()
	if app.foldedGroups["projects"] {
		t.Fatalf("expected projects group to unfold")
	}

	// Toggle light/dark theme via top bar ActionIcon.
	if app.themeOverride != nil {
		t.Fatalf("expected nil themeOverride initially")
	}
	if err := tt.Click("Toggle theme"); err != nil {
		t.Fatalf("click toggle theme: %v", err)
	}
	tt.Frame()
	if app.themeOverride == nil {
		t.Fatalf("expected themeOverride to be set after toggle")
	}
	first := *app.themeOverride
	if err := tt.Click("Toggle theme"); err != nil {
		t.Fatalf("click toggle theme second time: %v", err)
	}
	tt.Frame()
	if app.themeOverride == nil || *app.themeOverride == first {
		t.Fatalf("expected themeOverride to flip on second toggle")
	}
}
