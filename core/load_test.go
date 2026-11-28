package core

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// schedulerMatch builds a match directly, without going through I1's matcher.
// It lets these tests exercise ancestor gating and sibling concurrency on a
// tree shape the URL matcher cannot produce from a single path.
func schedulerMatch(routes ...*routeBase) *MatchState {
	m := &MatchState{entries: make(map[*routeBase]*matchEntry, len(routes))}
	for _, b := range routes {
		e := &matchEntry{route: b, rm: &RouteMatch{RouteID: b.id, Status: StatusPending}, decoded: struct{}{}, hasDecoded: true}
		m.entries[b] = e
		m.Chain = append(m.Chain, e.rm)
	}
	return m
}

func okLoader(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
	return LoaderOutput[struct{}]{Data: struct{}{}}, nil
}

// ---- S2: sibling subtrees concurrent, no level barriers ----

func TestS2ParallelSiblingLoaders(t *testing.T) {
	root := Root("root", NoData)
	dash := Layout("dash", NoData)
	left := Layout("left", NoData)
	right := Layout("right", NoData)
	dash.routeBase.parent = root.routeBase
	left.routeBase.parent = dash.routeBase
	right.routeBase.parent = dash.routeBase

	dashDone := make(chan struct{})
	WithLoader(root, okLoader)
	WithLoader(dash, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		close(dashDone)
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	started := make(chan string, 2)
	release := make(chan struct{})
	var gatedWrongly atomic.Bool
	checkGate := func(name string) {
		select {
		case <-dashDone:
		default:
			gatedWrongly.Store(true)
		}
		started <- name
		<-release
	}
	WithLoader(left, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		checkGate("left")
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	WithLoader(right, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		checkGate("right")
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})

	m := schedulerMatch(root.routeBase, dash.routeBase, left.routeBase, right.routeBase)
	tctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr := &transition{ctx: tctx, cancel: cancel}
	type result struct {
		out loadOutcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out := (&Router{}).runLoaders(tr, m)
		done <- result{out: out}
	}()

	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case name := <-started:
			seen[name] = true
		case <-time.After(time.Second):
			t.Fatalf("siblings did not both start before finishing; saw %v", seen)
		}
	}
	if !seen["left"] || !seen["right"] {
		t.Fatalf("saw %v, want left and right", seen)
	}
	if gatedWrongly.Load() {
		t.Fatal("a sibling started before its parent resolved")
	}
	close(release)
	res := <-done
	if res.out.kind != loadDone {
		t.Fatalf("outcome = %v", res.out.kind)
	}
	for _, rm := range m.Chain {
		if rm.Status != StatusReady {
			t.Fatalf("route %s = %v", rm.RouteID, rm.Status)
		}
	}
}

// ---- S3: parent failure marks descendants not-run ----

func TestS3ParentFailureDescendantsNotRun(t *testing.T) {
	root := Root("root", NoData)
	dash := Layout("dash", NoData)
	left := Layout("left", NoData)
	right := Layout("right", NoData)
	dash.routeBase.parent = root.routeBase
	left.routeBase.parent = dash.routeBase
	right.routeBase.parent = dash.routeBase

	sentinel := errors.New("dash failed")
	WithLoader(root, okLoader)
	WithLoader(dash, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		return LoaderOutput[struct{}]{}, sentinel
	})
	var started atomic.Int32
	childLoader := func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		started.Add(1)
		return LoaderOutput[struct{}]{}, nil
	}
	WithLoader(left, childLoader)
	WithLoader(right, childLoader)

	m := schedulerMatch(root.routeBase, dash.routeBase, left.routeBase, right.routeBase)
	tr := &transition{ctx: context.Background()}
	out := (&Router{}).runLoaders(tr, m)
	if out.kind != loadFailed {
		t.Fatalf("outcome = %v", out.kind)
	}
	if started.Load() != 0 {
		t.Fatalf("descendant loaders started %d times", started.Load())
	}
	if m.Chain[0].Status != StatusReady || m.Chain[1].Status != StatusFailed {
		t.Fatalf("statuses = %v, %v", m.Chain[0].Status, m.Chain[1].Status)
	}
	if m.Chain[2].Status != StatusNotRun || m.Chain[3].Status != StatusNotRun {
		t.Fatalf("descendant statuses = %v, %v", m.Chain[2].Status, m.Chain[3].Status)
	}
	if !errors.Is(m.Chain[1].Err, sentinel) {
		t.Fatalf("failure error = %v", m.Chain[1].Err)
	}
}

// ---- S13 / S12c: retention and changed params ----

func TestS13UnchangedAncestorReuse(t *testing.T) {
	root := Root("root", NoData)
	projects := Path("projects", "projects", NoData)
	projectsRuns := &atomic.Int32{}
	WithLoader(projects, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		projectsRuns.Add(1)
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	project := Path("project", "{projectID}", func(raw RawRouteData) (idData, error) {
		id, _ := raw.Param("projectID")
		return idData{ID: id}, nil
	})
	projectRuns := &atomic.Int32{}
	projectLoader := WithLoader(project, func(context.Context, LoadInput[idData]) (LoaderOutput[struct{}], error) {
		projectRuns.Add(1)
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	settings := Path("settings", "settings", NoData)
	settingsRuns := &atomic.Int32{}
	seenID := ""
	WithLoader(settings, func(_ context.Context, in LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		settingsRuns.Add(1)
		d, ok := project.Data(in.Match)
		if ok {
			seenID = d.ID
		}
		if _, ok := projectLoader.Get(in.Match); !ok {
			return LoaderOutput[struct{}]{}, fmt.Errorf("parent loader result missing")
		}
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	projects.Add(project)
	project.Add(settings, Index("overview", NoData))
	root.Add(projects)
	r, _, _ := newTestRouter(t, root)

	if err := waitNav(t, r, "/projects/1"); err != nil {
		t.Fatal(err)
	}
	if err := waitNav(t, r, "/projects/1/settings"); err != nil {
		t.Fatal(err)
	}
	if projectsRuns.Load() != 1 || projectRuns.Load() != 1 || settingsRuns.Load() != 1 {
		t.Fatalf("runs: projects=%d project=%d settings=%d", projectsRuns.Load(), projectRuns.Load(), settingsRuns.Load())
	}
	if seenID != "1" {
		t.Fatalf("settings saw project ID %q", seenID)
	}
	for _, rm := range r.Current().Chain {
		if rm.RouteID == "project" && rm.Status != StatusRetained {
			t.Fatalf("project status = %v, want retained", rm.Status)
		}
	}
}

func TestS12cChangedParamRerunsLoader(t *testing.T) {
	root := Root("root", NoData)
	projects := Path("projects", "projects", NoData)
	projectsRuns := &atomic.Int32{}
	WithLoader(projects, func(context.Context, LoadInput[struct{}]) (LoaderOutput[struct{}], error) {
		projectsRuns.Add(1)
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	project := Path("project", "{projectID}", func(raw RawRouteData) (idData, error) {
		id, _ := raw.Param("projectID")
		return idData{ID: id}, nil
	})
	projectRuns := &atomic.Int32{}
	WithLoader(project, func(context.Context, LoadInput[idData]) (LoaderOutput[struct{}], error) {
		projectRuns.Add(1)
		return LoaderOutput[struct{}]{Data: struct{}{}}, nil
	})
	projects.Add(project)
	root.Add(projects)
	r, _, _ := newTestRouter(t, root)
	if err := waitNav(t, r, "/projects/1"); err != nil {
		t.Fatal(err)
	}
	if err := waitNav(t, r, "/projects/2"); err != nil {
		t.Fatal(err)
	}
	if projectsRuns.Load() != 1 || projectRuns.Load() != 2 {
		t.Fatalf("runs: projects=%d project=%d", projectsRuns.Load(), projectRuns.Load())
	}
}

func TestCanonicalNodeIgnoresDecodedValues(t *testing.T) {
	a := MatchNode{ID: "p", Params: []Pair{{Key: "id", Value: "1"}}, Search: Search{Pairs: []Pair{{Key: "q", Value: "a"}}}}
	b := MatchNode{ID: "p", Params: []Pair{{Key: "id", Value: "1"}}, Search: Search{Pairs: []Pair{{Key: "q", Value: "a"}}}}
	c := MatchNode{ID: "p", Params: []Pair{{Key: "id", Value: "2"}}, Search: Search{Pairs: []Pair{{Key: "q", Value: "a"}}}}
	if canonicalNode(a) != canonicalNode(b) || canonicalNode(a) == canonicalNode(c) {
		t.Fatalf("canonical keys wrong: %q %q %q", canonicalNode(a), canonicalNode(b), canonicalNode(c))
	}
}
