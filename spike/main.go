// Command lessrouter-spike is a throwaway native MyGo app used to verify the
// integration assumptions in docs/research/mygo-integration.md and to settle
// G-13 (pathless-layout state retention). It is spike code, not library code:
// the "core" matcher below is deliberately a black-box placeholder so this
// file never freezes the I1/I2 API.
//
// Headless (CI, Linux):  go run ./spike
// Interactive window:    go run ./spike -app
package main

import (
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// placeholderLoc stands in for core.Location; its String is the canonical
// serializer the real adapter obtains from core.Location.String().
type placeholderLoc struct{ raw string }

func (l placeholderLoc) String() string { return l.raw }

// typedLink is the shape of the adapter's typed link helper: build an href
// from the canonical serializer, then hand it to MyGo's native Link widget.
func typedLink(c *ui.Context, label string, loc fmt.Stringer) ui.Element {
	return ui.Link(c, label, loc.String())
}

type delayedResult struct {
	gen  uint64
	path string
	text string
}

type check struct {
	name   string
	ok     bool
	detail string
}

type app struct {
	nav *ui.Router

	// last is the last location observed at frame time; gen is the
	// adapter-owned generation counter. It bumps when the committed
	// location changes, and supersedes in-flight loader results.
	last string
	gen  uint64

	// Fake loader state, all main-thread-only.
	pending string
	failed  string
	result  string
	delayed []delayedResult

	checks []check
}

func newApp() *app {
	a := &app{nav: ui.NewRouter("/")}
	a.nav.Transition = ui.TransitionNone // deterministic headless builds
	a.last = a.nav.Location()
	return a
}

func (a *app) verify(name string, ok bool, format string, args ...any) {
	a.checks = append(a.checks, check{name: name, ok: ok, detail: fmt.Sprintf(format, args...)})
}

// frame observes the committed location and bumps the generation. This is the
// frame-time change notification the adapter exposes to the core (ui.Router
// has no subscription hook).
func (a *app) frame(t *ui.Tester) {
	t.Frame()
	if loc := a.nav.Location(); loc != a.last {
		a.last, a.gen = loc, a.gen+1
		t.Frame()
	}
}

func (a *app) view(c *ui.Context) {
	a.nav.View(c, func(r *ui.Route) { a.page(c, r) })
}

func splitLoc(loc string) (path, query string) {
	i := strings.IndexByte(loc, '?')
	if i < 0 {
		return loc, ""
	}
	return loc[:i], loc[i:]
}

// page maps the whole chain into a root layout. The root layout is mapped
// with /{rest...}, which consumes zero segments at "/", so it is shared by
// every entry (G-13, root case).
func (a *app) page(c *ui.Context, r *ui.Route) {
	path, query := splitLoc(a.nav.Location())
	if r.Match("/{rest...}") {
		r.Title("Spike")
		col := ui.Column(c)
		col.Children(func() {
			n := ui.Local(col, "rootCounter", func() int { return 0 })
			if ui.Button(c, fmt.Sprintf("Root %d", *n)).Clicked() {
				*n++
			}
		})
		r.View(c, func(r *ui.Route) { a.level(c, r, path, query) })
		return
	}
	ui.Text(c, "root layout did not match")
}

// level holds either the path-consuming /projects layout or a pathless
// layout, also mapped with /{rest...} (G-13, pathless case).
func (a *app) level(c *ui.Context, r *ui.Route, path, query string) {
	switch {
	case r.Match("/projects/{rest...}"):
		r.Title("Projects")
		ui.Text(c, "Projects layout")
		col := ui.Column(c)
		col.Children(func() {
			n := ui.Local(col, "projectCounter", func() int { return 0 })
			if ui.Button(c, fmt.Sprintf("Projects %d", *n)).Clicked() {
				*n++
			}
			if ui.Button(c, "Open 42").Clicked() {
				a.nav.Push("/projects/42")
			}
			if ui.Button(c, "Load slow").Clicked() {
				a.pending = "/projects/99"
				a.result = ""
				// The push commits on this click; the frame-time observer
				// bumps gen once when the new location is first seen.
				a.delayed = append(a.delayed, delayedResult{gen: a.gen + 1, path: "/projects/99", text: "Loaded 99"})
				a.nav.Push("/projects/99")
			}
			if ui.Button(c, "Fail now").Clicked() {
				a.failed = "/projects/99"
				a.nav.Push("/projects/99")
			}
		})
		r.View(c, func(r *ui.Route) { a.projectsLeaf(c, r, path) })

	case r.Match("/{rest...}"): // pathless layout: no own path segment
		ui.Text(c, "Pages")
		col := ui.Column(c)
		col.Children(func() {
			n := ui.Local(col, "pathlessCounter", func() int { return 0 })
			if ui.Button(c, fmt.Sprintf("Pathless %d", *n)).Clicked() {
				*n++
			}
			ui.Link(c, "Go A", "/a")
			typedLink(c, "Go B", placeholderLoc{"/b"})
			ui.Link(c, "Go C", "/c")
		})
		r.View(c, func(r *ui.Route) { a.leaf(c, r, path, query) })

	default:
		ui.Text(c, "no layout matched")
	}
}

// statusText renders the pending/error/success region at the leaf position.
// It is shared by both leaves so ready ancestors coexist with a pending or
// failed descendant.
func (a *app) statusText(c *ui.Context, path, id string) bool {
	switch {
	case a.pending == path:
		ui.Text(c, "Loading "+id)
		return true
	case a.failed == path:
		ui.Text(c, "Error: "+id)
		return true
	case a.result != "" && strings.HasSuffix(path, "/"+id) && strings.Contains(a.result, id):
		ui.Text(c, a.result)
		return true
	}
	return false
}

func (a *app) projectsLeaf(c *ui.Context, r *ui.Route, path string) {
	switch {
	case r.Match(""):
		r.Title("Projects index")
		ui.Text(c, "Projects index")
	case r.Match("/{id}"):
		id := r.Param("id")
		r.Title("Project")
		if !a.statusText(c, path, id) {
			ui.Text(c, "Project "+id)
		}
	default:
		r.Title("Not found")
		ui.Text(c, "Not found: "+path)
	}
}

func (a *app) leaf(c *ui.Context, r *ui.Route, path, query string) {
	switch {
	case r.Match("/nope"):
		r.Title("Not found")
		ui.Text(c, "Not found: "+path)

	case r.Match("/{id}"):
		id := r.Param("id")
		r.Title("Item")
		if !a.statusText(c, path, id) {
			ui.Text(c, "Item "+id+query)
		}

	case r.Match(""):
		r.Title("Home")
		ui.Text(c, "Home")

	default:
		r.Title("Not found")
		ui.Text(c, "Not found: "+path)
	}
}

// applyDelayed simulates a loader result re-entering on the main thread. A
// result is committed only if its generation still matches and it belongs to
// the committed location.
func (a *app) applyDelayed(t *ui.Tester) {
	kept := a.delayed[:0]
	for _, d := range a.delayed {
		if d.gen == a.gen && a.nav.Location() == d.path {
			a.pending = ""
			a.result = d.text
		} else {
			kept = append(kept, d)
		}
	}
	a.delayed = kept
	a.frame(t)
}

// adopt is the headless-testable part of OnOpenURL: parse the raw URL and
// push its path+query on the main router.
func (a *app) adopt(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	// lessrouter://projects/42 puts "projects" in Host; the app's scheme
	// policy maps Host+Path to the router's canonical path.
	loc := u.Path
	if u.Host != "" {
		loc = "/" + u.Host + loc
	}
	if loc == "" {
		loc = "/"
	}
	if u.RawQuery != "" {
		loc += "?" + u.RawQuery
	}
	a.nav.Push(loc)
	return true
}

func (a *app) deepLink(raw string) {
	mygo.App.WhenReady(func() { a.adopt(raw) })
}

func headless() int {
	a := newApp()
	tt := ui.NewTester(a.view, 640, 480)
	a.frame(tt)

	// C1: index renders.
	a.verify("C1-index", tt.HasText("Home") && tt.HasText("Root 0") && tt.HasText("Pathless 0"), "texts=%q", tt.Texts())

	// C2/C3: native Link and the typed-link helper both push.
	if err := tt.Click("Go A"); err != nil {
		a.verify("C2-link", false, "click: %v", err)
	}
	a.frame(tt)
	a.verify("C2-link", a.nav.Location() == "/a" && tt.HasText("Item a"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())
	if err := tt.Click("Go B"); err != nil {
		a.verify("C3-typed-link", false, "click: %v", err)
	}
	a.frame(tt)
	a.verify("C3-typed-link", a.nav.Location() == "/b" && tt.HasText("Item b"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// Programmatic navigation.
	a.nav.Push("/c")
	a.frame(tt)
	a.verify("programmatic", a.nav.Location() == "/c" && tt.HasText("Item c"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// G-13: root + pathless layouts keep element state across >= 3 entries.
	// Start at "/", bump both counters, then visit /a, /b, /c and come back.
	a.nav.Push("/")
	a.frame(tt)
	if err := tt.Click("Root 0"); err != nil {
		a.verify("G13-root-counter", false, "click: %v", err)
	}
	a.frame(tt)
	if err := tt.Click("Pathless 0"); err != nil {
		a.verify("G13-pathless-counter", false, "click: %v", err)
	}
	a.frame(tt)
	a.verify("G13-counters-set", tt.HasText("Root 1") && tt.HasText("Pathless 1"), "texts=%q", tt.Texts())
	for _, path := range []string{"/a", "/b", "/c"} {
		a.nav.Push(path)
		a.frame(tt)
		a.verify("G13-entry-"+path, tt.HasText("Root 1") && tt.HasText("Pathless 1"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())
	}
	a.nav.Back()
	a.frame(tt)
	a.verify("G13-back-b", tt.HasText("Root 1") && tt.HasText("Pathless 1") && tt.HasText("Item b"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// C5: native back/forward keys reach the expected view after commit.
	tt.Key(0, ui.KeyBack)
	a.frame(tt)
	a.verify("C5-back-key", a.nav.Location() == "/a" && tt.HasText("Item a"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())
	tt.Key(0, ui.KeyForward)
	a.frame(tt)
	a.verify("C5-forward-key", a.nav.Location() == "/b" && tt.HasText("Item b"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// C6: not found commits history and does not panic.
	a.nav.Push("/nope")
	a.frame(tt)
	a.verify("C6-not-found", tt.HasText("Not found: /nope") && a.nav.CanGoBack(), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// C4: path-consuming /projects layout and parameterized leaf.
	a.nav.Push("/projects")
	a.frame(tt)
	a.verify("projects-layout", tt.HasText("Projects layout") && tt.HasText("Projects index"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())
	if err := tt.Click("Open 42"); err != nil {
		a.verify("param-leaf", false, "click: %v", err)
	}
	a.frame(tt)
	a.verify("param-leaf", a.nav.Location() == "/projects/42" && tt.HasText("Project 42"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// C7: pending -> success, result applied on the main thread.
	a.nav.Push("/projects")
	a.frame(tt)
	if err := tt.Click("Load slow"); err != nil {
		a.verify("pending", false, "click: %v", err)
	}
	a.frame(tt)
	a.verify("pending", a.nav.Location() == "/projects/99" && tt.HasText("Loading 99"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())
	a.applyDelayed(tt)
	a.verify("success", tt.HasText("Loaded 99"), "texts=%q", tt.Texts())

	// C8: loader error presentation; prior entry remains reachable.
	a.nav.Push("/projects")
	a.frame(tt)
	if err := tt.Click("Fail now"); err != nil {
		a.verify("error", false, "click: %v", err)
	}
	a.frame(tt)
	a.verify("error", tt.HasText("Error: 99"), "texts=%q", tt.Texts())
	a.nav.Back()
	a.frame(tt)
	a.verify("error-back", tt.HasText("Projects index"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())

	// C4(generation): a late loader cannot overwrite a newer location.
	a.result = ""
	a.pending = ""
	a.nav.Push("/projects")
	a.frame(tt)
	if err := tt.Click("Load slow"); err != nil {
		a.verify("generation", false, "click: %v", err)
	}
	a.frame(tt)
	a.nav.Push("/a") // newer location supersedes /projects/99
	a.frame(tt)
	a.applyDelayed(tt)
	a.verify("generation", !tt.HasText("Loaded 99") && tt.HasText("Item a"), "loc=%q texts=%q gen=%d", a.nav.Location(), tt.Texts(), a.gen)

	// C10: deep-link adoption (headless calls adopt directly; the real
	// handler defers through App.WhenReady).
	if !a.adopt("lessrouter://projects/42?tab=info") {
		a.verify("deep-link", false, "parse failed")
	} else {
		a.frame(tt)
		a.verify("deep-link", a.nav.Location() == "/projects/42?tab=info" && tt.HasText("Project 42"), "loc=%q texts=%q", a.nav.Location(), tt.Texts())
	}

	passed, g13, g13ok := 0, 0, true
	for _, c := range a.checks {
		status := "PASS"
		if !c.ok {
			status = "FAIL"
		} else {
			passed++
		}
		if strings.HasPrefix(c.name, "G13-") {
			g13++
			g13ok = g13ok && c.ok
		}
		fmt.Printf("%s  %-22s  %s\n", status, c.name, c.detail)
	}
	fmt.Printf("\n%d/%d checks passed\n", passed, len(a.checks))
	fmt.Printf("G-13: root + pathless /{rest...} layouts retain element state "+
		"across >=3 entries: %v (%d/%d G13 checks)\n", g13ok, g13, g13)
	if passed != len(a.checks) {
		return 1
	}
	return 0
}

func interactive() {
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

func main() {
	appFlag := flag.Bool("app", false, "launch the interactive native window instead of the headless checks")
	flag.Parse()
	if *appFlag {
		interactive()
		return
	}
	os.Exit(headless())
}
