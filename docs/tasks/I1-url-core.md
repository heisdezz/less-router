# I1 — URL and matcher core

**Status:** Ready
**Depends on:** `docs/architecture.md` (G-1…G-14), `docs/research/url-semantics.md`
**Can run in parallel with:** I2, I3
**Exclusive output (only these files may be created or edited):**

- `core/url.go`, `core/url_test.go`
- `core/match.go`, `core/match_test.go`
- `core/validate.go`, `core/validate_test.go`
- `core/errors.go`

Do not edit `go.mod`, `product.md`, `docs/tasks/*`, `docs/architecture.md`, or any file owned by I2/I3. In particular, do not create `core/route.go` or `core/router.go`.

## Goal

Implement the framework-independent URL codec, path matcher, and route-tree validation specified by D3. No MyGo imports, no browser APIs, no loader/navigation logic.

## Exported contract (consumed by I2 and I3 — keep exactly these names/shapes)

```go
// core/url.go
type Location struct {
    Path     string // canonical pathname: leading '/', no trailing '/' except root
    Search   Search // ordered pairs; canonical form
    Fragment string // without '#'; empty when absent
}
type Pair struct{ Key, Value string }
type Search struct{ Pairs []Pair }

func ParseLocation(raw string) (Location, error)
func (l Location) String() string          // byte-stable canonical serialization
func ParseSearch(raw string) (Search, error)

// core/match.go
type RoutePattern struct {
    ID       string
    Pattern  string // e.g. "projects/{projectID}", "{rest...}", "" for index/pathless
    Children []RoutePattern
    Index    bool
    Pathless bool
}
type MatchNode struct {
    ID     string
    Params []Pair // decoded, ordered
    Search Search // relevant decoded pairs
}
type MatchResult struct {
    Chain    []MatchNode // root → leaf, empty when NotFound
    NotFound bool
}

func Match(root RoutePattern, loc Location) (MatchResult, error)

// core/validate.go
func Validate(root RoutePattern) error

// core/errors.go — typed errors with route ID and offending value;
// query values must be redactable and must not be included in Error() by default.
```

You may add helpers, but do not change these public signatures. `Search.Pairs` is an ordered list so duplicate keys are preserved (D3 R41).

## Rules to implement

Follow the numbered rules in `docs/research/url-semantics.md` §A–§E. Load-bearing ones:

- R29 split raw `/` before decoding; `%2F` is data, never a separator.
- R13 leftmost differing segment decides: static > parameter > catch-all. R16 equal-specificity siblings invalid; R20 reject invalid trees at registration.
- R26/R27/R28 trailing slash, repeated slash, and dot-segment normalization.
- R31/R46 malformed escapes are hard errors; never return a partial search map.
- R41 duplicate keys as ordered list; R49 unknown keys preserved; R48 defaults omitted; R44 space as `%20`; R45 `;` rejected.
- R30/R38 one unreserved-only escaper with uppercase hex, shared by path and query.
- R56/R59 not-found distinct from parse error; no partial matches.
- Never import `path/filepath`. Never call `url.ParseQuery` without checking its error. Do not split `u.Path` — use raw escaped form.

## Deliverable

Working Go code in the six listed files and table-driven tests that cite rule IDs (e.g. `t.Run("R29-%2F-is-data", ...)`). Cover the matrix in `docs/research/url-semantics.md` §F plus at least ten malformed-input cases. Run `go test ./core/...`; report results. If a rule cannot be implemented without colliding with I2's files, stop and report the boundary rather than editing outside your scope.

When done, report: files created, exported API actually produced, test counts, and any rule you could not implement with the reason.
