package core

import (
	"strings"
)

// Validate checks the whole route tree at registration time (R19, R20). It is
// deterministic and fail-fast: no ambiguous or structurally invalid tree may
// reach Match. It is a pure function of RoutePattern values; I2's typed tree
// converts to these values and calls Validate before freezing the router.
func Validate(root RoutePattern) error {
	return validateNode(root, "/", make(map[string]bool))
}

func validateNode(node RoutePattern, path string, ids map[string]bool) error {
	if node.ID == "" {
		return &Error{Code: CodeBadPattern, Path: path, Value: "empty route ID"}
	}
	if hasControlRune(node.ID) {
		return &Error{Code: CodeBadPattern, RouteID: node.ID, Path: path, Value: "control character in route ID"}
	}
	if ids[node.ID] {
		return &Error{Code: CodeDupID, RouteID: node.ID, Path: path, Value: node.ID}
	}
	ids[node.ID] = true

	if _, err := parsePattern(node.Pattern); err != nil {
		if e, ok := err.(*Error); ok {
			e.RouteID = node.ID
			e.Path = path
			return e
		}
		return err
	}
	if node.Index && node.Pathless {
		return &Error{Code: CodeBadPattern, RouteID: node.ID, Path: path, Value: "index and pathless"}
	}
	if node.Pathless && len(node.Children) == 0 { // R9, R19.9
		return &Error{Code: CodeBadPattern, RouteID: node.ID, Path: path, Value: "pathless layout without children"}
	}

	// At most one index and one catch-all child per parent (R8, R7, R19.7-8).
	var firstIndex, firstCatch *RoutePattern
	for i := range node.Children {
		child := &node.Children[i]
		if child.Index {
			if firstIndex != nil {
				return &Error{Code: CodeMultiIndex, RouteID: child.ID, Related: []string{firstIndex.ID},
					Path: childPath(path, *child), Value: firstIndex.ID + " and " + child.ID}
			}
			firstIndex = child
		}
		if isCatchAll(*child) && !child.Index && !child.Pathless {
			if firstCatch != nil {
				return &Error{Code: CodeMultiCatchAll, RouteID: child.ID, Related: []string{firstCatch.ID},
					Path: childPath(path, *child), Value: firstCatch.ID + " and " + child.ID}
			}
			firstCatch = child
		}
	}

	// Siblings that can match the same input are invalid: parameter names never
	// disambiguate (R16, R18, R22). Distinct static siblings such as /b and /c
	// are disjoint, so they are allowed; only the static text can separate two
	// otherwise identical shapes.
	var seen []RoutePattern
	for _, child := range node.Children {
		cp := childPath(path, child)
		if err := validateNode(child, cp, ids); err != nil {
			return err
		}
		for _, prev := range seen {
			if !siblingsOverlap(prev, child) {
				continue
			}
			code := CodeDupPattern
			switch {
			case child.Index && prev.Index:
				code = CodeMultiIndex
			case isCatchAll(child) && isCatchAll(prev):
				code = CodeMultiCatchAll
			}
			return &Error{Code: code, RouteID: child.ID, Related: []string{prev.ID},
				Path: path, Value: prev.ID + " and " + child.ID}
		}
		seen = append(seen, child)
	}
	return nil
}

// siblingsOverlap reports whether two siblings can match the same input.
// Different kinds are resolved by R13; equal kinds overlap unless a static
// segment has different text. Prefix patterns of different lengths are
// disjoint except at the exact end, which R15 handles (R14).
func siblingsOverlap(a, b RoutePattern) bool {
	if a.Index || b.Index {
		return a.Index && b.Index ||
			a.Index && !b.Pathless && zeroSegments(b) ||
			b.Index && !a.Pathless && zeroSegments(a)
	}
	if a.Pathless || b.Pathless {
		return a.Pathless && b.Pathless
	}
	pa, ea := parsePattern(a.Pattern)
	pb, eb := parsePattern(b.Pattern)
	if ea != nil || eb != nil || len(pa.kinds) != len(pb.kinds) {
		return false
	}
	for i := range pa.kinds {
		if pa.kinds[i] != pb.kinds[i] {
			return false // leftmost differing kind decides (R13)
		}
		if pa.kinds[i] == kindStatic && pa.texts[i] != pb.texts[i] {
			return false // distinct static text means disjoint inputs
		}
	}
	return true
}

func zeroSegments(node RoutePattern) bool {
	pp, err := parsePattern(node.Pattern)
	return err == nil && len(pp.kinds) == 0
}

func childPath(parent string, child RoutePattern) string {
	p := strings.TrimPrefix(child.Pattern, "/")
	if child.Index || p == "" {
		return parent
	}
	return strings.TrimSuffix(parent, "/") + "/" + p
}
