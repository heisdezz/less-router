package core

import (
	"reflect"
	"testing"
)

func i1Pat(id, pattern string, children ...RoutePattern) RoutePattern {
	return RoutePattern{ID: id, Pattern: pattern, Children: children}
}

func i1Index(id string) RoutePattern { return RoutePattern{ID: id, Index: true} }

func i1Layout(id string, children ...RoutePattern) RoutePattern {
	return RoutePattern{ID: id, Pathless: true, Children: children}
}

func i1Match(t *testing.T, root RoutePattern, raw string) MatchResult {
	t.Helper()
	if err := Validate(root); err != nil {
		t.Fatalf("invalid test tree: %v", err)
	}
	loc, err := ParseLocation(raw)
	if err != nil {
		t.Fatalf("ParseLocation(%q): %v", raw, err)
	}
	result, err := Match(root, loc)
	if err != nil {
		t.Fatalf("Match(%q): %v", raw, err)
	}
	return result
}

func i1Chain(result MatchResult) []string {
	ids := make([]string, 0, len(result.Chain))
	for _, node := range result.Chain {
		ids = append(ids, node.ID)
	}
	return ids
}

func i1Params(result MatchResult) map[string][]Pair {
	out := map[string][]Pair{}
	for _, node := range result.Chain {
		if len(node.Params) > 0 {
			out[node.ID] = node.Params
		}
	}
	return out
}

// F.1: matching, precedence and tree structure, T1-T33.
func TestI1MatchingMatrix(t *testing.T) {
	rootIndex := i1Pat("root", "/", i1Index("home"))
	rootA := i1Pat("root", "/", i1Pat("a", "a"))
	rootFilesParam := i1Pat("root", "/", i1Pat("files", "files/{name}"))
	rootDocs := i1Pat("root", "/", i1Pat("docs", "docs",
		i1Index("di"), i1Pat("dc", "{p...}")))
	rootAChildren := i1Pat("root", "/", i1Pat("a", "a",
		i1Pat("ab", "b"), i1Pat("ax", "{x}"), i1Pat("arest", "{rest...}")))
	rootAParamCatch := i1Pat("root", "/", i1Pat("a", "a",
		i1Pat("ax", "{x}"), i1Pat("ac", "{x...}")))
	rootLayout := i1Pat("root", "/", i1Layout("L",
		i1Pat("about", "about"), i1Index("home")))
	rootD := i1Pat("root", "/", i1Pat("d", "d", i1Pat("dc", "{p...}")))

	cases := []struct {
		name      string
		root      RoutePattern
		raw       string
		wantChain []string
		wantParam map[string][]Pair
		notFound  bool
		canon     string
	}{
		{"T1-R1-R8-index-at-root", rootIndex, "/", []string{"root", "home"}, nil, false, "/"},
		{"T4-R26-trailing-slash", rootA, "/a/", []string{"root", "a"}, nil, false, "/a"},
		{"T5-R27-repeated-slash", rootA, "//a//", []string{"root", "a"}, nil, false, "/a"},
		{"T6-R36-case-sensitive", rootA, "/A", nil, nil, true, ""},
		{"T7-R5-exact-static", i1Pat("root", "/", i1Pat("a", "a b")), "/a%20b", []string{"root", "a"}, nil, false, "/a%20b"},
		{"T8-R35-plus-is-literal-in-path", i1Pat("root", "/", i1Pat("a", "a b")), "/a+b", nil, nil, true, ""},
		{"T9-R30-plus-escaped", i1Pat("root", "/", i1Pat("a", "a+b")), "/a+b", []string{"root", "a"}, nil, false, "/a%2Bb"},
		{"T10-R29-encoded-slash-is-data", rootFilesParam, "/files/a%2Fb", []string{"root", "files"}, map[string][]Pair{"files": {{"name", "a/b"}}}, false, "/files/a%2Fb"},
		{"T11-R29-param-beats-static-with-encoded-slash", i1Pat("root", "/", i1Pat("fab", "files/a/b"), i1Pat("fx", "files/{x}")), "/files/a%2Fb", []string{"root", "fx"}, map[string][]Pair{"fx": {{"x", "a/b"}}}, false, "/files/a%2Fb"},
		{"T12-R6-param-spans-one-segment", rootFilesParam, "/files/a/b", nil, nil, true, ""},
		{"T13-R6-R27-collapsed-param-has-no-segment", rootFilesParam, "/files/", nil, nil, true, ""},
		{"T14-R6-two-params", i1Pat("root", "/", i1Pat("u", "users/{id}/posts/{postID}")), "/users/7/posts/9", []string{"root", "u"}, map[string][]Pair{"u": {{"id", "7"}, {"postID", "9"}}}, false, "/users/7/posts/9"},
		{"T15-R28-dot", i1Pat("root", "/", i1Pat("ab", "a/b")), "/a/./b", []string{"root", "ab"}, nil, false, "/a/b"},
		{"T16-R28-parent", i1Pat("root", "/", i1Pat("ac", "a/c")), "/a/b/../c", []string{"root", "ac"}, nil, false, "/a/c"},
		{"T17-R28-encoded-parent", i1Pat("root", "/", i1Pat("ab", "a/b")), "/a/%2e%2e/b", nil, nil, true, ""},
		{"T18-R28-param-cannot-be-dot-dot", i1Pat("root", "/", i1Pat("px", "{x}")), "/..", nil, nil, true, ""},
		{"T19-R13-static-wins", rootAChildren, "/a/b", []string{"root", "a", "ab"}, nil, false, "/a/b"},
		{"T20-R13-param-wins", rootAChildren, "/a/c", []string{"root", "a", "ax"}, map[string][]Pair{"ax": {{"x", "c"}}}, false, "/a/c"},
		{"T21-R13-catchall-takes-rest", rootAChildren, "/a/b/c", []string{"root", "a", "arest"}, map[string][]Pair{"arest": {{"rest", "b/c"}}}, false, "/a/b/c"},
		{"T22-R13-leftmost-static-wins", i1Pat("root", "/", i1Pat("xb", "{x}/b"), i1Pat("ay", "a/{y}")), "/a/b", []string{"root", "ay"}, map[string][]Pair{"ay": {{"y", "b"}}}, false, "/a/b"},
		{"T23-R13-param-beats-catchall", rootAParamCatch, "/a/b", []string{"root", "a", "ax"}, map[string][]Pair{"ax": {{"x", "b"}}}, false, "/a/b"},
		{"T24-R7-catchall-binds-empty", rootAParamCatch, "/a", []string{"root", "a", "ac"}, map[string][]Pair{"ac": {{"x", ""}}}, false, "/a"},
		{"T25-R7-catchall-joins-segments", i1Pat("root", "/", i1Pat("a", "a", i1Pat("cx", "{x...}"))), "/a/b/c", []string{"root", "a", "cx"}, map[string][]Pair{"cx": {{"x", "b/c"}}}, false, "/a/b/c"},
		{"T26-R58-R15-index-at-exact-end", rootDocs, "/docs", []string{"root", "docs", "di"}, nil, false, "/docs"},
		{"T27-R15-catchall-for-deeper-path", rootDocs, "/docs/x/y", []string{"root", "docs", "dc"}, map[string][]Pair{"dc": {{"p", "x/y"}}}, false, "/docs/x/y"},
		{"T28-R9-layout-in-chain", rootLayout, "/about", []string{"root", "L", "about"}, nil, false, "/about"},
		{"T29-R9-layout-participates-at-root", rootLayout, "/", []string{"root", "L", "home"}, nil, false, "/"},
		{"T30-R12-no-partial-match", rootA, "/a/b", nil, nil, true, ""},
		{"T31-R57-catchall-beats-not-found", rootD, "/d/a/b", []string{"root", "d", "dc"}, map[string][]Pair{"dc": {{"p", "a/b"}}}, false, "/d/a/b"},
		{"T32-R62-catchall-lossy-for-encoded-slash", rootD, "/d/a%2Fb/c", []string{"root", "d", "dc"}, map[string][]Pair{"dc": {{"p", "a/b/c"}}}, false, "/d/a%2Fb/c"},
		{"T33-R10-R56-not-found-distinct-from-error", rootIndex, "/zzz", nil, nil, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := i1Match(t, tc.root, tc.raw)
			if result.NotFound != tc.notFound {
				t.Fatalf("NotFound = %v, want %v", result.NotFound, tc.notFound)
			}
			if tc.notFound {
				if len(result.Chain) != 0 {
					t.Fatalf("R12: partial chain on not-found: %#v", result.Chain)
				}
				return
			}
			if got := i1Chain(result); !reflect.DeepEqual(got, tc.wantChain) {
				t.Fatalf("chain = %v, want %v", got, tc.wantChain)
			}
			if got := i1Params(result); len(got) != 0 || len(tc.wantParam) != 0 {
				if !reflect.DeepEqual(got, tc.wantParam) {
					t.Fatalf("params = %#v, want %#v", got, tc.wantParam)
				}
			}
			if tc.canon != "" {
				loc, err := ParseLocation(tc.raw)
				if err != nil {
					t.Fatal(err)
				}
				if got := loc.String(); got != tc.canon {
					t.Fatalf("canonical = %q, want %q", got, tc.canon)
				}
			}
		})
	}
}

// R11: a deeper subtree failure must backtrack to the next sibling, and the
// winner must still be the first complete match, not a "best score".
func TestI1BacktrackingR11(t *testing.T) {
	root := i1Pat("root", "/", i1Pat("a", "a",
		i1Pat("deep", "b/c"), i1Pat("param", "{x}")))
	result := i1Match(t, root, "/a/b")
	if got, want := i1Chain(result), []string{"root", "a", "param"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("chain = %v, want %v", got, want)
	}
	if got := i1Params(result)["param"]; !reflect.DeepEqual(got, []Pair{{"x", "b"}}) {
		t.Fatalf("params = %#v, want x=b", got)
	}
}

// R15: a pathless layout is skipped unless one of its descendants completes
// the match; a direct leaf wins at the same node.
func TestI1PathlessLayoutFallbackR15(t *testing.T) {
	root := i1Pat("root", "/", i1Pat("docs", "docs",
		i1Index("index"), i1Layout("L", i1Pat("about", "about"))))
	if got, want := i1Chain(i1Match(t, root, "/docs")), []string{"root", "docs", "index"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("exact end: chain = %v, want %v", got, want)
	}
	if got, want := i1Chain(i1Match(t, root, "/docs/about")), []string{"root", "docs", "L", "about"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("layout descendant: chain = %v, want %v", got, want)
	}
	if !i1Match(t, root, "/docs/other").NotFound {
		t.Fatal("R9/R12: pathless layout with no matching descendant must not match")
	}
}

// R56/R59: an error is never a not-found, and Match does not return a chain
// for malformed hand-built locations.
func TestI1ErrorsAreNotNotFound(t *testing.T) {
	root := i1Pat("root", "/", i1Index("home"))
	if err := Validate(root); err != nil {
		t.Fatal(err)
	}
	_, err := Match(root, Location{Path: "/x/%zz"})
	i1WantCode(t, err, CodeBadEscape)

	_, err = Match(root, Location{Path: "relative"})
	i1WantCode(t, err, CodePathNotAbsolute)

	result, err := Match(root, i1MustParse(t, "/nothing"))
	if err != nil || !result.NotFound || len(result.Chain) != 0 {
		t.Fatalf("R56: want clean not-found, got %#v, %v", result, err)
	}
}

// Search is the location's decoded pair list, in order, on every chain node.
func TestI1MatchSearchPropagation(t *testing.T) {
	root := i1Pat("root", "/", i1Pat("a", "a", i1Index("ai")))
	loc := i1MustParse(t, "/a?b=2&a=1&a=3#f")
	result, err := Match(root, loc)
	if err != nil {
		t.Fatal(err)
	}
	want := []Pair{{"b", "2"}, {"a", "1"}, {"a", "3"}}
	for _, node := range result.Chain {
		if !reflect.DeepEqual(node.Search.Pairs, want) {
			t.Fatalf("node %s search = %#v, want %#v", node.ID, node.Search.Pairs, want)
		}
	}
	if !reflect.DeepEqual(loc.Search.Pairs, want) {
		t.Fatalf("non-destructive search: %#v", loc.Search.Pairs)
	}

	// R62 note: the match's catch-all value is lossy; Location.String() keeps
	// the original segmentation per R38, while a match-level canonical built
	// from params would render /d/a/b/c.
	catchAll := i1Pat("root", "/", i1Pat("d", "d", i1Pat("dc", "{p...}")))
	got := i1Params(i1Match(t, catchAll, "/d/a%2Fb/c"))["dc"]
	if !reflect.DeepEqual(got, []Pair{{"p", "a/b/c"}}) {
		t.Fatalf("R62 catch-all value = %#v", got)
	}
}
