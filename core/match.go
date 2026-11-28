package core

import (
	"sort"
	"strings"
)

// RoutePattern is the framework-independent description of one route node.
// Pattern is a decoded, '/'-relative pattern such as "projects/{projectID}" or
// "{rest...}"; "" (or "/") denotes a zero-segment node. Index and Pathless
// mark the two zero-segment kinds that contribute no path segment.
type RoutePattern struct {
	ID       string
	Pattern  string
	Children []RoutePattern
	Index    bool
	Pathless bool
}

// MatchNode is one node of a successful chain, outermost first. Params holds
// only the parameters bound by this node, in pattern order (decoded). Search
// holds the location's decoded query pairs; filtering/validation belongs to
// the typed route layer, not to the matcher.
type MatchNode struct {
	ID     string
	Params []Pair
	Search Search
}

// MatchResult is a successful chain or a not-found outcome. NotFound is true
// only when no pattern matched; a parse error is returned as error instead
// (R56, R59). A failed match never contains a partial chain (R12).
type MatchResult struct {
	Chain    []MatchNode // root -> leaf, empty when NotFound
	NotFound bool
}

// Segment kinds. Numeric values double as specificity for R13.
const (
	kindCatchAll segKind = 1
	kindParam    segKind = 2
	kindStatic   segKind = 3
)

type segKind uint8

type parsedPattern struct {
	kinds []segKind
	texts []string // static text for kindStatic, name otherwise
}

// parsePattern parses the closed grammar of R1-R7. Patterns are decoded
// literal text: '%', '?', '#', '\\' and controls are illegal (R3, R4).
func parsePattern(pattern string) (parsedPattern, error) {
	p := pattern
	if strings.Contains(p, "://") || strings.HasPrefix(p, "//") {
		return parsedPattern{}, newError(CodeBadPattern, "", "", p, false)
	}
	if p == "/" {
		p = ""
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return parsedPattern{}, nil
	}
	if strings.ContainsAny(p, "?#%\\") || hasControlRune(p) {
		return parsedPattern{}, newError(CodeBadPattern, "", "", pattern, false)
	}

	parts := strings.Split(p, "/")
	pp := parsedPattern{
		kinds: make([]segKind, 0, len(parts)),
		texts: make([]string, 0, len(parts)),
	}
	seen := make(map[string]bool, len(parts))
	for i, raw := range parts {
		if raw == "" || hasControlRune(raw) {
			return parsedPattern{}, newError(CodeBadPattern, "", "", p, false)
		}
		if strings.HasPrefix(raw, "{") || strings.HasSuffix(raw, "}") {
			if !strings.HasSuffix(raw, "}") || strings.Count(raw, "{") != 1 || strings.Count(raw, "}") != 1 {
				return parsedPattern{}, newError(CodeBadPattern, "", "", p, false)
			}
			name := strings.TrimSuffix(strings.TrimPrefix(raw, "{"), "}")
			kind := kindParam
			if strings.HasSuffix(name, "...") {
				kind = kindCatchAll
				name = strings.TrimSuffix(name, "...")
			}
			if !validParamName(name) {
				return parsedPattern{}, newError(CodeBadPattern, "", "", p, false)
			}
			if seen[name] { // a param and a catch-all count too (R19.5)
				return parsedPattern{}, newError(CodeDupParam, "", "", name, false)
			}
			seen[name] = true
			if kind == kindCatchAll && i != len(parts)-1 { // R7
				return parsedPattern{}, newError(CodeCatchAllNotTerminal, "", "", p, false)
			}
			pp.kinds = append(pp.kinds, kind)
			pp.texts = append(pp.texts, name)
			continue
		}
		if strings.ContainsAny(raw, "{}") {
			return parsedPattern{}, newError(CodeBadPattern, "", "", p, false)
		}
		pp.kinds = append(pp.kinds, kindStatic)
		pp.texts = append(pp.texts, raw)
	}
	return pp, nil
}

func validParamName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		letter := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_'
		digit := c >= '0' && c <= '9'
		if !letter && !(i > 0 && digit) {
			return false
		}
	}
	return true
}

func isCatchAll(node RoutePattern) bool {
	pp, err := parsePattern(node.Pattern)
	return err == nil && len(pp.kinds) > 0 && pp.kinds[len(pp.kinds)-1] == kindCatchAll
}

// kindLess implements R13: at the first position where the kinds differ, the
// higher specificity wins (static > parameter > catch-all). Parameter names
// and static text never break ties (R16).
func kindLess(a, b RoutePattern) bool {
	pa, ea := parsePattern(a.Pattern)
	pb, eb := parsePattern(b.Pattern)
	if ea != nil || eb != nil {
		return false
	}
	for i := 0; i < len(pa.kinds) && i < len(pb.kinds); i++ {
		if pa.kinds[i] != pb.kinds[i] {
			return pa.kinds[i] > pb.kinds[i]
		}
	}
	return len(pa.kinds) < len(pb.kinds)
}

func extendChain(chain []MatchNode, node MatchNode) []MatchNode {
	out := make([]MatchNode, len(chain)+1)
	copy(out, chain)
	out[len(chain)] = node
	return out
}

// Match performs one deterministic descent through root (R11). Children are
// tried in R13/R15 order and the first complete match wins; a subtree that
// fails deeper is backtracked, but no partial chain is returned (R12).
func Match(root RoutePattern, loc Location) (MatchResult, error) {
	segs, err := normalizePath(loc.Path)
	if err != nil {
		return MatchResult{}, err
	}
	result, ok := matchNode(root, segs, 0, nil)
	if !ok {
		return MatchResult{NotFound: true}, nil // R56: distinct from error
	}
	for i := range result.Chain {
		result.Chain[i].Search = Search{Pairs: append([]Pair(nil), loc.Search.Pairs...)}
	}
	return result, nil
}

func matchNode(node RoutePattern, segs []string, i int, chain []MatchNode) (MatchResult, bool) {
	pp, err := parsePattern(node.Pattern)
	if err != nil {
		return MatchResult{}, false // Validate rejects this at registration (R20)
	}
	chain = extendChain(chain, MatchNode{ID: node.ID})

	switch {
	case node.Pathless:
		// L contributes no segment and is viable only via a matching descendant
		// (R9, R15).
		return matchChildren(node, segs, i, chain)
	case node.Index:
		// I requires the exact end of the input (R8).
		if i != len(segs) {
			return MatchResult{}, false
		}
		return MatchResult{Chain: chain}, true
	case len(pp.kinds) > 0 && pp.kinds[len(pp.kinds)-1] == kindCatchAll:
		// C absorbs the whole remaining suffix, including zero segments (R7, R62).
		name := pp.texts[len(pp.texts)-1]
		chain[len(chain)-1].Params = []Pair{{Key: name, Value: strings.Join(segs[i:], "/")}}
		return MatchResult{Chain: chain}, true
	case len(pp.kinds) > 0:
		if i+len(pp.kinds) > len(segs) {
			return MatchResult{}, false
		}
		params := make([]Pair, 0, len(pp.kinds))
		for k, kind := range pp.kinds {
			seg := segs[i+k]
			switch kind {
			case kindStatic:
				if seg != pp.texts[k] { // byte-exact, case-sensitive (R5)
					return MatchResult{}, false
				}
			case kindParam:
				if seg == "" {
					return MatchResult{}, false
				}
				params = append(params, Pair{Key: pp.texts[k], Value: seg})
			}
		}
		chain[len(chain)-1].Params = params
		next := i + len(pp.kinds)
		if next == len(segs) && len(node.Children) == 0 {
			return MatchResult{Chain: chain}, true
		}
		return matchChildren(node, segs, next, chain)
	default:
		// Zero-segment container (root): no leaf match unless the input is
		// exhausted and there are no children (R10).
		if i == len(segs) && len(node.Children) == 0 {
			return MatchResult{Chain: chain}, true
		}
		return matchChildren(node, segs, i, chain)
	}
}

func matchChildren(node RoutePattern, segs []string, i int, chain []MatchNode) (MatchResult, bool) {
	var indexes, consuming, generics, pathless []RoutePattern
	for _, child := range node.Children {
		switch {
		case child.Index:
			indexes = append(indexes, child)
		case child.Pathless:
			pathless = append(pathless, child)
		default:
			pp, err := parsePattern(child.Pattern)
			if err != nil {
				continue
			}
			if len(pp.kinds) == 0 {
				generics = append(generics, child)
			} else {
				consuming = append(consuming, child)
			}
		}
	}
	// Catch-alls have the lowest specificity and therefore sort last among
	// segment-consuming children (R13).
	sort.SliceStable(consuming, func(a, b int) bool { return kindLess(consuming[a], consuming[b]) })

	var order []RoutePattern
	if i == len(segs) {
		order = append(order, indexes...)   // index outranks catch-all (R15, R58)
		order = append(order, consuming...) // a catch-all may bind the empty suffix
		order = append(order, generics...)
	} else {
		order = append(order, consuming...)
		order = append(order, generics...)
	}
	// A pathless layout never outranks a direct leaf (R15), so it is last.
	order = append(order, pathless...)

	for _, child := range order {
		if result, ok := matchNode(child, segs, i, chain); ok {
			return result, true
		}
	}
	return MatchResult{}, false
}
