package core

import (
	"reflect"
	"strings"
	"testing"
)

// F.2: registration-time errors, T34-T44, plus R19 structural edges.
func TestI1ValidateMatrix(t *testing.T) {
	cases := []struct {
		name string
		tree RoutePattern
		code ErrorCode
	}{
		{"T34-R17-duplicate-id", i1Pat("root", "/", i1Pat("home", "a"), i1Pat("home", "b")), CodeDupID},
		{"T35-R16-two-params", i1Pat("root", "/", i1Pat("a", "{a}"), i1Pat("b", "{b}")), CodeDupPattern},
		{"T36-R16-param-names-do-not-disambiguate", i1Pat("root", "/", i1Pat("a", "a", i1Pat("x1", "{x}"), i1Pat("y1", "{y}"))), CodeDupPattern},
		{"T37-R18-duplicate-static", i1Pat("root", "/", i1Pat("a1", "a"), i1Pat("a2", "a")), CodeDupPattern},
		{"T38-R7-catchall-not-terminal", i1Pat("root", "/", i1Pat("bad", "a/{rest...}/b")), CodeCatchAllNotTerminal},
		{"T39-R19-two-catchalls", i1Pat("root", "/", i1Pat("c1", "{a...}"), i1Pat("c2", "{b...}")), CodeMultiCatchAll},
		{"T40-R19-two-indexes", i1Pat("root", "/", i1Index("i1"), i1Index("i2")), CodeMultiIndex},
		{"T41-R6-duplicate-param", i1Pat("root", "/", i1Pat("bad", "a/{x}/{x}")), CodeDupParam},
		{"T42-R4-percent-in-pattern", i1Pat("root", "/", i1Pat("bad", "a%2Fb")), CodeBadPattern},
		{"T43-R1-empty-pattern-segment", i1Pat("root", "/", i1Pat("bad", "a//b")), CodeBadPattern},
		{"T44-R9-pathless-without-children", i1Pat("root", "/", i1Layout("empty")), CodeBadPattern},
		{"R17-empty-id", i1Pat("", "/", i1Index("i1")), CodeBadPattern},
		{"R17-control-in-id", i1Pat("root", "/", i1Pat("bad\nid", "a")), CodeBadPattern},
		{"R3-question-in-pattern", i1Pat("root", "/", i1Pat("bad", "a?b")), CodeBadPattern},
		{"R1-hash-in-pattern", i1Pat("root", "/", i1Pat("bad", "a#b")), CodeBadPattern},
		{"R3-backslash-in-pattern", i1Pat("root", "/", i1Pat("bad", `a\b`)), CodeBadPattern},
		{"R3-scheme-in-pattern", i1Pat("root", "/", i1Pat("bad", "http://x")), CodeBadPattern},
		{"R1-leading-double-slash", i1Pat("root", "/", i1Pat("bad", "//a")), CodeBadPattern},
		{"R6-empty-param-name", i1Pat("root", "/", i1Pat("bad", "a/{}")), CodeBadPattern},
		{"R6-invalid-param-name", i1Pat("root", "/", i1Pat("bad", "a/{1x}")), CodeBadPattern},
		{"R19-param-and-catchall-same-name", i1Pat("root", "/", i1Pat("bad", "a/{x}/{x...}")), CodeDupParam},
		{"R19-index-and-pathless", i1Pat("root", "/", RoutePattern{ID: "both", Index: true, Pathless: true}), CodeBadPattern},
		{"R16-distinct-static-siblings-are-disjoint", i1Pat("root", "/", i1Pat("a", "a/{x}"), i1Pat("b", "b/{y}")), ""},
		{"R16-distinct-static-leaves-are-disjoint", i1Pat("root", "/", i1Pat("b", "b"), i1Pat("c", "c")), ""},
		{"R16-two-zero-segment-nodes", i1Pat("root", "/", i1Pat("a", ""), i1Pat("b", "/")), CodeDupPattern},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.tree)
			if tc.code == "" {
				if err != nil {
					t.Fatalf("expected a valid tree, got %v", err)
				}
				return
			}
			i1WantCode(t, err, tc.code)
		})
	}
}

// R19/R20: a valid tree validates cleanly; errors identify both conflicting
// route IDs and the structural path (R22).
func TestI1ValidateAcceptedTreeAndDiagnostics(t *testing.T) {
	tree := i1Pat("root", "/",
		i1Pat("docs", "docs", i1Index("docsIndex"), i1Pat("docsCatch", "{p...}")),
		i1Pat("files", "files/{name}"),
		i1Layout("shell", i1Pat("about", "about"), i1Index("home")),
	)
	if err := Validate(tree); err != nil {
		t.Fatalf("valid tree rejected: %v", err)
	}

	err := Validate(i1Pat("root", "/", i1Pat("a", "a",
		i1Pat("x1", "{x}"), i1Pat("y1", "{y}"))))
	i1WantCode(t, err, CodeDupPattern)
	msg := err.Error()
	for _, want := range []string{"x1", "y1", "/a", string(CodeDupPattern)} {
		if !strings.Contains(msg, want) {
			t.Fatalf("R22 diagnostic %q missing %q", msg, want)
		}
	}
	if strings.Contains(msg, "x1 and y1") { // Value is hidden from Error() by default
		t.Fatalf("R22: offending value leaked into Error(): %q", msg)
	}

	e, ok := AsError(err)
	if !ok || e.RouteID == "" || e.Path != "/a" || !reflect.DeepEqual(e.Related, []string{"x1"}) {
		t.Fatalf("R22: expected typed error with both IDs and path, got %#v", err)
	}
	if !strings.Contains(e.Revealed().Error(), "x1 and y1") {
		t.Fatalf("Revealed() should expose the offending value: %q", e.Revealed().Error())
	}
}
