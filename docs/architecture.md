# MyGo Router — architecture and API contract (gate document)

**Status:** Gate open after review of D1–D4. All gate decisions are resolved: native Go UI only (G-1), `ui.Router` owns physical history (G-2). Implementation briefs I1–I3 are released below.
**Verified:** 2026-11-28
**Inputs:** `product.md`; `docs/tasks/D1–D4` briefs; `docs/research/{mygo-integration,route-api,url-semantics,navigation-loaders}.md`.
**Module:** `less-router`, Go 1.27.4 (`go.mod`). The `go.mod` created during the research batch is retained at the coordinator's instruction.

Status tags used here:

- **ADOPTED** — reconciles a cross-task conflict or fixes an implementation boundary; no further approval needed.
- **OPEN** — cannot be settled from available evidence; answered by a spike or by the coordinator.

---

## 1. Confirmed environment

D1 verified against `github.com/egoist/mygo@v0.10.0` in the local module cache and the upstream tag on 2026-11-28.

- MyGo is a **desktop-first native application framework** for macOS/Linux/Windows, also targeting iOS/Android and compilable to WebAssembly for browsers.
- A window shows either an HTML/TS webview page (routing belongs to the frontend) or **native UI written in Go** using package `ui`. Only the latter is relevant to a Go router.
- MyGo already ships `ui.Router`: path+query history with `{name}` and trailing `{name...}` patterns, nested layouts via `Route.View`, back/forward keys and buttons, browser-fragment sync in WASM, and the OS stack on phones. It has no typed params/search, loaders, redirects, route IDs, or not-found distinction.
- Deep links are OS URL schemes delivered to `App.OnOpenURL` on the main thread; in WASM the equivalent is the URL fragment.
- `ui.Router` has **no public before-navigate hook**. Link clicks, back/forward and `Push`/`Replace` commit the location before the adapter's `View` callback runs. Pre-commit validation is possible only when the adapter itself initiates the navigation.
- History is capped (100 entries, 10 kept pages), not persisted, and only the first router of a window syncs to browser history. There is no SSR path in v0.10.0.

**ADOPTED (coordinator) — first target:** native Go UI only, desktop first, developed and headlessly tested on Linux with `ui.NewTester`. WASM/browser builds, webview frontends, and server rendering are all out of scope for now; the adapter is not required to support fragment history or browser back/forward in the MVP. *This changes the product spec's "browser adapter" framing; `product.md` should be amended at the next product review.*

**ADOPTED (coordinator) — history owner:** `ui.Router` owns physical history and location; the core owns matching, URL semantics, and loader state. Programmatic navigation is validated before `Push`/`Replace`; link clicks and back/forward are validated, loaded, and redirected **after commit**. This preserves native back keys, the OS stack, focus, and layout state retention, and keeps the adapter small. The accepted cost is that a failed link or back/forward navigation leaves the URL at the failed destination until the next navigation, with an error boundary at the failing route.

**ADOPTED — D1 open questions:** OQ1 resolved above (`ui.Router` owns history). OQ3 resolved by G-1 (native only; webview frontends out). OQ9 resolved by G-1 (no SSR). OQ6: the adapter supports MyGo **v0.10.0+**; older pinned versions are not supported. OQ7: accept `ui.Router`'s 100-entry/10-kept-page policy; no persistence promise. OQ4: one router per window, OS deep links delivered to the app's main router after `WhenReady`; multi-window targeting is a later app-level policy. OQ8: keep MyGo transitions; loader kickoff must be idempotent and keyed by committed location, and supersession uses an adapter-owned generation counter. OQ10: no public before-navigate hook exists in v0.10.0; re-evaluate only if upstream adds one. OQ2 (pathless-layout state retention) remains open and is assigned to I3's spike.

**OPEN (D1 OQ2):** whether a pathless layout can use `/{rest...}` to retain MyGo element state. The spike must prove it; until then pathless layouts are allowed but state retention is not promised.

---

## 2. Package boundaries

Module `less-router`; import paths are `less-router/core`, `less-router/history`, `less-router/mygo`. Ownership of individual files is assigned in implementation briefs, not here.

| Package | Owns | Must not import |
| --- | --- | --- |
| `core` | route tree, registration validation, matcher, URL codecs, typed errors, transition state, loader orchestration | `mygo`, browser APIs, `history` concrete implementations |
| `history` | `History` interface (location, push/replace, go, frame-time change notification) and an in-memory test implementation | `mygo`, `core` internals |
| `mygo` | adapter: `ui.Router` history view, chain rendering, typed link helper, deep-link adoption, pending/error/not-found presentation | none externally; depends on `core` and `history` |
| `cmd`/`examples` | sample native app and spike; no library code | — |

The core is testable without MyGo or a browser. All `*ui.Router` access is main-thread-only; loader results re-enter through `Window.Update` or `mygo.RunOnMain`. Render callbacks must be side-effect free because MyGo builds the leaving and entering pages during a transition; loader kickoff must be idempotent and keyed by location plus page identity.

---

## 3. Resolved cross-task conflicts

| # | Conflict | Resolution | Status |
| --- | --- | --- | --- |
| 1 | D2 models `Redirect` as an `error`; D4 requires a non-error outcome. | **ADOPTED:** `Redirect` is a plain value, never an `error`. A loader returns `(LoaderOutput[R], error)`, where `LoaderOutput[R]` carries `Data R` and `Redirect *Redirect`. `error` is reserved for real failures. `BeforeLoad` and any guard return the same shape. | ADOPTED |
| 2 | D4 needs "same route, same params/search" to retain ancestors; D2's decoded `D` may not be comparable. | **ADOPTED:** retention compares D3's canonical serialized path params and search per route, not decoded application values. This works for any `D` and reuses D3's byte-stable serializer. | ADOPTED |
| 3 | D2 has both `CatchAll` and `WithNotFound`; D3 has catch-all patterns and strict not-found; D4 treats not-found as a committed state. | **ADOPTED:** a catch-all is an ordinary matched route (view, data, loader allowed). `WithNotFound` is the fallback only when no pattern matches. Not-found commits history and reports no error, per D4 S9. Deepest-match-wins, strict (D3 PD-11). | ADOPTED |
| 4 | D4 assumes per-route statuses; D2's view slot is a single opaque `any`. | **ADOPTED:** per-route status (`pending`, `ready`, `failed`, `not-run`, `retained`) is primitive; chain-level pending is derived. The core holds an opaque `func(*RouteContext, D) any` slot and the adapter narrows it once. Nested pending/error regions are therefore representable. | ADOPTED |
| 5 | D4's pre-navigation hooks and D2's `BeforeLoad`/`OnPending` differ in MVP scope. | **ADOPTED:** `BeforeLoad` and `OnPending` are **deferred** from MVP. Auth-guard redirects are expressed as loader redirects. Hook redirects are revisited only if the core owns history. | ADOPTED |
| 6 | D2's `router.Param` constructor conflicts with D3's param-in-pattern grammar. | **ADOPTED:** no `Param` node; parameters are pattern syntax. `product.md`'s illustrative sample is amended at the next product review, not by a task agent. | ADOPTED |
| 7 | D2's parent-data access via typed handles vs D4's "addressable by route identity". | **ADOPTED:** `LoadInput[D]` carries typed `Data`, the canonical `Location`, and `*MatchState`; ancestors' data and loader results are read through typed handles. No string lookups, no reflection. | ADOPTED |
| 8 | D4's pre-commit validation vs D1's missing before-navigate hook. | **ADOPTED:** "validated before commit" means before `Push`/`Replace` for programmatic navigation, and at adoption for link clicks and back/forward. D4's optimistic model is retained: the location advances at adoption/primary write, the match advances when loaders finish. No transactional rollback is attempted. | ADOPTED |

---

## 4. API contract (illustrative names, committed shapes)

The tree uses a generic typed handle: `*Route[D]` is simultaneously the tree node, the typed key for reading decoded data, and the anchor for loaders/views. Tree assembly is bottom-up so handles are in scope for attachments. Constructors are free generic functions because Go methods cannot introduce their own type parameters.

```go
// Illustrative — names are placeholders, shapes are contracted.
func Root[D any](id string, decode Decode[D], children ...Node) *Route[D]
func Path[D any](id, segment string, decode Decode[D], children ...Node) *Route[D]
func Index[D any](id string, decode Decode[D]) *Route[D]
func Layout[D any](id string, decode Decode[D], children ...Node) *Route[D]
func CatchAll[D any](id string, decode Decode[D]) *Route[D]

func (r *Route[D]) Add(children ...Node) *Route[D]        // panics after New
func (r *Route[D]) Data(m *MatchState) (D, bool)

func WithLoader[D, R any](r *Route[D], fn func(context.Context, LoadInput[D]) (LoaderOutput[R], error)) *LoaderRef[R]
func (l *LoaderRef[R]) Get(m *MatchState) (R, bool)
func WithView[D, V any](r *Route[D], fn func(*RouteContext, D) V) *Route[D]

type Redirect struct { To Location; Replace bool } // NOT an error
type LoaderOutput[R any] struct { Data R; Redirect *Redirect }
type LoadInput[D any] struct { Location Location; Data D; Match *MatchState }
```

**Naming resolution (ADOPTED):** the loader-facing match snapshot is `core.MatchState`, not `Match`. `Match` is already the I1 matcher *function* (`core.Match(root, loc)`), and Go does not allow a type and function with the same name in one package. `MatchState` exposes per-route `Status`, `ErrorAt`, and derived `Pending`. I1's raw matcher output remains `core.MatchResult`/`core.MatchNode`.

Guarantee tiers (documented to users): **compile-time** — view/loader input types, typed handle access; **registration-time** — unique route IDs, path grammar, tree shape, index/layout constraints; **match/runtime time** — parameter/search decoding, not-found, loader outcomes. No TypeScript-like inference across a hand-built tree.

---

## 5. Behavior contract adopted from D3 and D4

D3's numbered rules (`R1`–`R62`) and D4's transition table are the normative behavior. Points below are adopted defaults; where D3 tagged a rule `PD-n`, the recommended default in `docs/research/url-semantics.md` is adopted unless a brief overrides it.

### Matching and URLs

- Split on raw `/`, then decode; `%2F` is data, never a separator (`R29`).
- Leftmost differing segment decides precedence: static > parameter > catch-all (`R13`). Equal-specificity siblings are invalid; parameter names never disambiguate (`R16`). Invalid trees are rejected at registration (`R20`); matching is total and never ambiguous.
- Dot segments are resolved after decoding and clamped at root (`R28`); repeated slashes collapse (`R27`); trailing slash matches leniently and canonicalizes without it (`R26`).
- Malformed percent-encoding is a hard error; never use a partial query map (`R31`, `R46`).
- Duplicate query keys are an ordered list, never last-wins (`R41`); unknown keys are preserved by default and configurable to strip (`R49`); defaults are omitted from canonical serialization (`R48`); space is `%20` (`R44`); `;` is rejected (`R45`).
- One canonical serializer for path and query, unreserved-only escaping with uppercase hex, byte-stable from canonical form onward (`R30`, `R38`, `R52`, `R53`). Path and query must not call `url.ParseQuery` unchecked and must never import `path/filepath`.
- Not-found is distinct from a parse error; no partial matches (`R56`, `R59`).

### Navigation and loaders

- Optimistic location commit: the location advances at adoption (links/back-forward) or at the primary write after pre-flight (programmatic navigation); the committed *match* advances only when loaders finish. Failed entries remain current until the next navigation.
- Validation is root→leaf and fail-fast; all validation completes before any loader runs. Validation failure in a programmatic navigation performs no history write.
- A loader runs only when its route is new in the chain or its canonical params/search changed. Unchanged ancestors are `retained`. Same-location navigation is a no-op; explicit reload is deferred.
- Ancestor-gated ordering; sibling subtrees run concurrently and unbounded; no level barriers. A parent's failure marks descendants `not-run`, not cancelled. Parent data is inherited implicitly and read through typed handles.
- Each transition derives its own `context.Context` from the host root context; supersession cancels it and drops all partial results. Cancellation is decided from `ctx.Err()`, never the loader's error value. No default deadline. A deadline expires the whole transition to `Failed`.
- Redirects replace rather than merge search. A programmatic redirect performs the transition's only write; a post-commit redirect is a `Replace`, never a second entry. Redirects re-run the full lifecycle with a fixed bound of 10 hops plus immediate self-redirect detection. Relative and external redirect targets are rejected until D3 defines relative resolution.
- Loader panics are recovered at the goroutine boundary, logged with route ID and stack, and converted to `Failed`; the state machine never sticks in `Pending`.
- Per-route statuses plus a derived chain-level pending flag are exposed. Failed entries remain the current entry until the next navigation, then are replaced. Not-found commits history. Back/forward re-runs loaders in MVP (no cache).

### Deferred beyond MVP

Response caching, revalidation/staleness, intent preloading, automatic retries, explicit dependency graphs, concurrency caps, scroll restoration, per-route not-found boundaries, `BeforeLoad`/`OnPending`, relative redirects, SSR, code generation, file-based routing.

---

## 6. Gate decision register

| ID | Decision | Status |
| --- | --- | --- |
| G-1 | Native Go UI only (desktop first); no WASM, webview frontend, or SSR in MVP | ADOPTED — coordinator decision 2026-11-28 |
| G-2 | `ui.Router` owns physical history; post-commit load for links/back-forward | ADOPTED — coordinator decision 2026-11-28 |
| G-3 | Redirect is a value, not an error; loader returns `LoaderOutput[R]` | ADOPTED |
| G-4 | Ancestor retention uses canonical serialized params/search | ADOPTED |
| G-5 | Catch-all is a route; `WithNotFound` is the no-match fallback; 404 commits | ADOPTED |
| G-6 | Per-route statuses are primitive; opaque view slot narrowed by adapter | ADOPTED |
| G-7 | `BeforeLoad`/`OnPending` deferred; guards use loader redirects | ADOPTED |
| G-8 | No `Param` node; parameters are pattern syntax; amend product sample | ADOPTED |
| G-9 | Typed handles for ancestor data; `LoadInput` carries `*Match` | ADOPTED |
| G-10 | D3 recommended defaults for PD-1…PD-16 | ADOPTED |
| G-11 | D4 transition table, cancellation, redirect loop bound 10, no default deadline | ADOPTED |
| G-12 | `go.mod` retained as module `less-router` | ADOPTED (user instruction) |
| G-13 | Pathless/root layout state retention via `/{rest...}` | ADOPTED — I3 spike proved retention across ≥3 entries incl. back navigation |
| G-14 | MyGo adapter floor v0.10.0+ | ADOPTED |

---

## 7. Implementation briefs (released)

All gate decisions are settled. Three briefs are `Ready` with disjoint file ownership:

- **[I1](tasks/I1-url-core.md) — URL/matcher core:** `core/url.go`, `core/url_test.go`, `core/match.go`, `core/match_test.go`, `core/validate.go`, `core/validate_test.go`, `core/errors.go`.
- **[I2](tasks/I2-transition-engine.md) — transition/loader engine:** `core/route.go`, `core/router.go`, `core/transition.go`, `core/load.go`, `core/transition_test.go`, `core/load_test.go`, `history/history.go`, `history/memory.go`, `history/memory_test.go`.
- **[I3](tasks/I3-mygo-adapter.md) — MyGo adapter + spike:** `mygo/*.go`, `spike/main.go`, `spike/mygo.json`.

I2 consumes I1's exported matcher/URL contract; I3 consumes both through the public surface. No agent may edit another brief's files. `product.md` and `docs/tasks/progress.md` remain coordinator-owned; proposed product amendments go to the coordinator, who will update the illustrative sample (no `Param` node) and the target-platform language (native only) at the next product review.
