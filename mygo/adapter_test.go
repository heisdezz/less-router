package mygo

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"less-router/core"
)

type testApp struct {
	adapter *Adapter
	tester  *ui.Tester
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	reg := NewViewRegistry()

	root := core.Root("root", core.NoData)
	home := core.Index("home", core.NoData)
	projects := core.Path("projects", "projects", core.NoData)
	projectsIndex := core.Index("projects-index", core.NoData)
	project := core.Path("project", "{id}", core.NoData)
	catchAll := core.CatchAll("catchall", core.NoData)
	root.Add(home, projects, catchAll)
	projects.Add(projectsIndex, project)

	core.WithView(root, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) { ui.Text(c, "Root") }
	})
	core.WithView(home, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) {
			ui.Text(c, "Home")
			loc, _ := core.ParseLocation("/projects")
			Link(c, "Go projects", loc)
		}
	})
	core.WithView(projects, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) { ui.Text(c, "Projects") }
	})
	core.WithView(projectsIndex, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) { ui.Text(c, "ProjectsIndex") }
	})
	core.WithView(project, func(rc *core.RouteContext, d struct{}) View {
		return func(c *ui.Context, _ *ui.Route, ctx ViewContext) {
			for _, p := range ctx.Match.Params {
				ui.Text(c, "Project:"+p.Value)
			}
		}
	})
	core.WithView(catchAll, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) { ui.Text(c, "CatchAll") }
	})

	for _, node := range []core.Node{root, home, projects, projectsIndex, project, catchAll} {
		switch n := node.(type) {
		case *core.Route[struct{}]:
			Register(reg, n)
		}
	}

	hist := NewHistory(ui.NewRouter("/"))
	cr, err := core.New(root, core.WithHistory(hist))
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	a := New(cr, hist, reg)
	if err := a.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	ta := &testApp{adapter: a}
	ta.tester = ui.NewTester(a.View, 640, 480)
	ta.tester.Frame()
	return ta
}

func (ta *testApp) hasText(s string) bool { return ta.tester.HasText(s) }

func TestAdapterHeadless(t *testing.T) {
	a := newTestApp(t)
	if !a.hasText("Root") || !a.hasText("Home") {
		t.Fatalf("index: %q", a.tester.Texts())
	}

	// Typed link built from core's canonical serializer pushes on the router
	// (post-commit adoption happens on the next frame).
	if err := a.tester.Click("Go projects"); err != nil {
		t.Fatalf("link click: %v", err)
	}
	a.tester.Frame()
	if got := a.adapter.History.Current().Path; got != "/projects" || !a.hasText("Projects") || !a.hasText("ProjectsIndex") {
		t.Fatalf("link projects: path=%q texts=%q", got, a.tester.Texts())
	}

	if err := a.adapter.Core.Nav("/projects/42"); err != nil {
		t.Fatalf("Nav detail: %v", err)
	}
	a.tester.Frame()
	if !a.hasText("Project:42") || !a.hasText("Projects") || !a.hasText("Root") {
		t.Fatalf("detail: %q", a.tester.Texts())
	}

	if err := a.adapter.Core.Nav("/projects/42"); err != nil {
		t.Fatalf("Nav detail: %v", err)
	}
	a.tester.Frame()
	if !a.hasText("Project:42") || !a.hasText("Projects") || !a.hasText("Root") {
		t.Fatalf("detail: %q", a.tester.Texts())
	}

	// Layout state from a ready ancestor coexists with a leaf presentation.
	if !strings.Contains(strings.Join(a.tester.Texts(), "|"), "Root|") {
		t.Fatalf("root layout not rendered: %q", a.tester.Texts())
	}
}

// TestPathlessLayoutRetainsState is G-13 through the real core and adapter:
// a root layout and a pathless Layout, both mapped with /{rest...}, keep
// their MyGo element state across at least three history entries.
func TestPathlessLayoutRetainsState(t *testing.T) {
	reg := NewViewRegistry()
	root := core.Root("root", core.NoData)
	sidebar := core.Layout("sidebar", core.NoData)
	home := core.Index("home", core.NoData)
	page := core.Path("page", "{id}", core.NoData)
	root.Add(sidebar)
	// Static siblings of equal specificity are invalid (R16), so the three
	// entries use one parameterized leaf at /a, /b and /c.
	sidebar.Add(home, page)

	core.WithView(root, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) { ui.Text(c, "Root") }
	})
	core.WithView(sidebar, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) {
			col := ui.Column(c)
			col.Children(func() {
				n := ui.Local(col, "counter", func() int { return 0 })
				if ui.Button(c, "Count:"+itoa(*n)).Clicked() {
					*n++
				}
			})
		}
	})
	core.WithView(home, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, _ ViewContext) { ui.Text(c, "Page home") }
	})
	core.WithView(page, func(*core.RouteContext, struct{}) View {
		return func(c *ui.Context, _ *ui.Route, ctx ViewContext) {
			for _, p := range ctx.Match.Params {
				ui.Text(c, "Page "+p.Value)
			}
		}
	})
	for _, n := range []core.Node{root, sidebar, home, page} {
		Register(reg, n.(*core.Route[struct{}]))
	}

	hist := NewHistory(ui.NewRouter("/"))
	cr, err := core.New(root, core.WithHistory(hist))
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	a := New(cr, hist, reg)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 640, 480)
	tt.Frame()

	if err := tt.Click("Count:0"); err != nil {
		t.Fatalf("counter click: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Count:1") {
		t.Fatalf("counter not incremented: %q", tt.Texts())
	}
	for _, path := range []string{"/a", "/b", "/c", "/a"} {
		if err := cr.Nav(path); err != nil {
			t.Fatalf("Nav %s: %v", path, err)
		}
		tt.Frame()
		if !tt.HasText("Count:1") {
			t.Fatalf("%s lost layout state: %q", path, tt.Texts())
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestDeepLinkAndGeneration(t *testing.T) {
	loc, err := ParseDeepLink("lessrouter://projects/42?tab=info")
	if err != nil {
		t.Fatalf("ParseDeepLink: %v", err)
	}
	if loc.Path != "/projects/42" || !strings.Contains(loc.String(), "tab=info") {
		t.Fatalf("deep link = %q", loc.String())
	}

	a := newTestApp(t)
	gen := a.adapter.History.Generation()
	committed := false
	if a.adapter.Deliver(gen+1, func() { committed = true }) {
		t.Fatal("stale generation was accepted")
	}
	if committed {
		t.Fatal("stale loader committed")
	}
	if !a.adapter.Deliver(gen, func() { committed = true }) || !committed {
		t.Fatal("current generation was rejected")
	}
}
