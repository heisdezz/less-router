# I2 — Route tree, router and transition/loader engine

**Status:** Ready
**Depends on:** I1's exported URL/matcher contract in `docs/tasks/I1-url-core.md`, `docs/architecture.md`, `docs/research/navigation-loaders.md`
**Can run in parallel with:** I1, I3
**Exclusive output (only these files may be created or edited):**

- `core/route.go`, `core/router.go`
- `core/transition.go`, `core/load.go`
- `core/transition_test.go`, `core/load_test.go`
- `history/history.go`, `history/memory.go`, `history/memory_test.go`

Do not edit `go.mod`, `product.md`, `docs/tasks/*`, `docs/architecture.md`, or any I1/I3 file (`core/url.go`, `core/match.go`, `core/validate.go`, `core/errors.go`, `mygo/*`, `spike/*`).

## Goal

Implement the typed route tree, router, transition state machine, loader orchestration, cancellation, redirects, and a pluggable history interface with an in-memory test implementation. No MyGo imports and no browser APIs. The engine works against I1's exported contract; assume those names exist and do not duplicate them.

## Contract from I1 (do not redefine)

`core.Location`, `core.Search`, `core.Pair`, `core.RoutePattern`, `core.MatchResult`, `core.MatchNode`, `core.ParseLocation`, `core.Match`, `core.Validate`. Convert your typed tree into `[]core.RoutePattern` and call `core.Match`. Use `core.Location.String()` for all canonical comparisons.

## Shapes fixed by the gate (see `docs/architecture.md` §4)

```go
func Root[D any](id string, decode Decode[D], children ...Node) *Route[D]
func Path[D any](id, segment string, decode Decode[D], children ...Node) *Route[D]
func Index[D any](id string, decode Decode[D]) *Route[D]
func Layout[D any](id string, decode Decode[D], children ...Node) *Route[D]
func CatchAll[D any](id string, decode Decode[D]) *Route[D]
func (r *Route[D]) Add(children ...Node) *Route[D]     // panics after New
func (r *Route[D]) Data(m *MatchState) (D, bool)

func WithLoader[D, R any](r *Route[D], fn func(context.Context, LoadInput[D]) (LoaderOutput[R], error)) *LoaderRef[R]
func (l *LoaderRef[R]) Get(m *MatchState) (R, bool)
func WithView[D, V any](r *Route[D], fn func(*RouteContext, D) V) *Route[D]

type Redirect struct{ To Location; Replace bool } // plain value, NOT an error
type LoaderOutput[R any] struct{ Data R; Redirect *Redirect }
type LoadInput[D any] struct{ Location Location; Data D; Match *MatchState }
func New(root Node, opts ...Option) (*Router, error)
```

Naming note (resolved during implementation): the match snapshot is `MatchState`, because `core.Match` is already I1's matcher function. Go cannot have a type and function with the same name in one package. I1's raw matcher output is `core.MatchResult`/`core.MatchNode`; `MatchState` adds per-route status, error, and derived pending.

`Redirect` must not implement `error`. `error` from a loader is always a real failure. `BeforeLoad`/`OnPending` are deferred — do not implement them.

## Behavior to implement

Follow `docs/research/navigation-loaders.md` §1–§6 and the adopted contract in `docs/architecture.md` §5:

- Location advances at adoption (`Pop`) or at the primary write after pre-flight (`Nav`); the committed match advances when loaders finish. Failed programmatic validation performs no write.
- Validation root→leaf and fail-fast, before any loader. Decode errors carry route ID and are redactable.
- Loader runs only when its route is new or its canonical serialized params/search changed; unchanged ancestors are `retained`. Same-location navigation is a no-op.
- Ancestor-gated ordering, sibling subtrees concurrent and unbounded, no level barriers. Parent failure marks descendants `not-run`; sibling failure does not cancel siblings.
- Parent data inherited implicitly through typed handles (`parent.Data(m)`, `parentLoader.Get(m)`). Every loader sees the full validated chain.
- Per-route status (`pending`, `ready`, `failed`, `not-run`, `retained`) with chain-level pending derived. Freeze the tree at `New`; `Add` afterwards panics with the route ID.
- Each transition derives a context from a root context; supersession cancels it and drops all partial results. Decide cancellation from `ctx.Err()`, never the loader's error value. No default deadline. Recover loader panics into a typed error with route ID and stack; never re-panic.
- Redirects replace search (never merge), never add a second history entry (later writes are `Replace`), re-run the full lifecycle, bounded at 10 hops with immediate self-redirect detection. Relative and external targets are configuration errors.
- Not-found is a committed outcome, not an error; `WithNotFound` is the no-match fallback. Failed entries stay current until the next navigation, then are replaced.

`history/history.go` must expose the minimal interface the router needs: current location, push, replace, go(back/forward), and a frame-time change notification (no goroutine subscription required — D1 verified `ui.Router` has none). `history/memory.go` is a deterministic in-memory implementation for tests; it must not depend on MyGo.

## Deliverable

Working Go code in the nine listed files plus tests for the 17 scenarios in `docs/research/navigation-loaders.md` §8, with emphasis on S2, S3, S4, S5, S6, S7, S8, S9, S11, S13, S16, S17. Use the in-memory history; no UI runtime. Run `go test ./...` (I1 files may not exist yet — if so, run `go test ./history/...` and report the dependency). Report files, exported API, test counts, and any place where I1's contract is insufficient.

When done, report: files created, exported API actually produced, test counts, and any contract mismatch you had to work around.
