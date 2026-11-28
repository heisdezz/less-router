# D2 — Route definition and typed data API

**Status:** Proposal for coordinator review  
**Task:** [`../tasks/D2-route-api.md`](../tasks/D2-route-api.md)  
**Depends on:** D1 (MyGo component/render surface), D3 (path and query grammar), D4 (loader/navigation lifecycle)  
**Exclusive output:** this file

> **Every Go snippet in this document is illustrative, not committed.** Signatures are
> proposals to be reconciled with D1, D3, D4 and with the final package layout. Names
> (`router`, `Route`, `Decode`, `Match`, …) are placeholders.
>
> **Scope boundary.** This document proposes *declaration syntax and typed data access*.
> It does not define path precedence, segment grammar, percent-encoding, query
> semantics, loader ordering, cancellation, redirects, or MyGo rendering. Those belong
> to D3, D4 and D1 respectively. Where this API needs a rule from another task, the
> dependency is marked.

---

## 1. Recommendation in one page

The core idea is a **generic typed route handle**:

- A route is constructed by a generic function whose type parameter is the route's
  decoded URL data: `router.Path[ProjectData](…)`.
- The handle `*Route[ProjectData]` is simultaneously the tree node, the typed key for
  reading that route's data from a match, and the anchor for loaders/views.
- Decoding is an ordinary Go function `func(RawRouteData) (ProjectData, error)` built
  from small typed parsers (`router.Param[T]`, `router.Search[T]`). No struct tags, no
  reflection, no `unsafe`.
- The tree is assembled **bottom-up with named handles** (or by nested constructor
  calls when no attachment needs the handle). Attachments are separate statements so
  the handle is in scope.
- Anything the type system cannot prove is validated once at `New` (IDs, paths, tree
  shape) or reported as a typed error at match/navigation time.

```go
// Illustrative only — not a committed API.
type Node interface{ /* sealed */ }

func Root[D any](id string, decode Decode[D], children ...Node) *Route[D]
func Path[D any](id, segment string, decode Decode[D], children ...Node) *Route[D]
func Index[D any](id string, decode Decode[D]) *Route[D]
func Layout[D any](id string, decode Decode[D], children ...Node) *Route[D]
func CatchAll[D any](id string, decode Decode[D]) *Route[D]

func (r *Route[D]) Add(children ...Node) *Route[D]
func (r *Route[D]) Data(m *Match) (D, bool)

func WithLoader[D, R any](r *Route[D], fn func(context.Context, LoadInput[D]) (R, error)) *LoaderRef[R]
func (l *LoaderRef[R]) Get(m *Match) (R, bool)
func WithView[D, V any](r *Route[D], fn func(*RouteContext, D) V) *Route[D]

func Param[T any](raw RawRouteData, name string, parse func(string) (T, error)) (T, error)
func Search[T any](raw RawRouteData, key string, parse func(string) (T, error)) (T, error)

func New(root Node, opts ...Option) (*Router, error)
```

The full end-to-end example is in [§9](#9-end-to-end-illustrative-example). The
guarantee table is in [§7](#7-what-is-actually-guaranteed).

### Design constraints that drive everything

1. **Go has no structural inference across a hand-built tree.** Each constructor call
   infers its own `D` from the decode function. Nothing propagates types from parent to
   child, and nothing proves a route is attached. The API should exploit this where it
   is strong (view/loader input types) and admit it where it is not (route membership,
   param names, named navigation).
2. **Methods cannot have their own type parameters.** A builder method or a functional
   option cannot introduce `R` for a loader result. Any operation that introduces a
   new type must be a free generic function (`router.WithLoader`, `router.WithView`,
   `router.Decode`). This single rule eliminates most "fluent" designs.
3. **The core must not import MyGo.** Views are attached through a generic bridge whose
   result is opaque to the core (`any`), with the MyGo adapter narrowing it once. This
   is an explicit, documented `any` boundary, not a hidden one. **Assumption (D1):** the
   adapter can consume `func(*RouteContext, D) mygo.Node` and narrow the stored result.
4. **URL input is untrusted.** Decode runs before loaders, returns errors rather than
   panicking, and error values distinguish path values from query values so the latter
   can be redacted by default.

---

## 2. Route tree declaration

### 2.1 What the API must express

| Concept | URL contribution | Children | Notes |
| --- | --- | --- | --- |
| root | `/` | yes | exactly one; layout for the app |
| path route | one or more relative segments | yes | params are pattern syntax inside the segment string |
| index route | none (matches parent path exactly) | no | leaf; at most one per parent (D3) |
| pathless layout | none | yes | shared UI/data without a URL segment |
| catch-all / not-found | remainder (grammar owned by D3) | no | must be last sibling (D3) |

The example tree used throughout:

```text
/                          root layout
├── home                   index
├── /projects              projects list
│   └── /{projectID}       project detail
│       ├── overview       index
│       └── /activity      activity
└── *                      not found
```

### 2.2 Pattern A — nested constructor calls

This is the shape suggested by `product.md`. It reads top-down like the URL tree.

```go
// Illustrative only — not a committed API.
root := router.Root("root", router.NoData,
    router.Index("home", router.NoData),
    router.Path("projects", "projects", decodeProjects,
        router.Path("project", "{projectID}", decodeProject,
            router.Index("overview", router.NoData),
            router.Path("activity", "activity", router.NoData),
        ),
    ),
    router.CatchAll("not-found", router.NoData),
)
```

**What works.** Excellent visual correspondence with the URL tree; adding a sibling is
a one-line diff; the whole tree is one expression and therefore one value to pass to
`New`; `D` is inferred from each decode function without annotations.

**What breaks.** The handles for `project`, `projects` and `root` have no names. A
typed loader/view that needs to read a *parent's* data, or a view that needs its own
loader ref, must capture the handle:

```go
// Illustrative only — not a committed API.
// There is no `project` variable to capture here, so this cannot be written inline.
router.WithLoader(project, loadProject) // project: undefined
```

Inline typed options do not rescue this. `WithLoader[D, R]` does infer both types from
`loadProject`, but children cannot be options: `Node` and `Option[D]` are different
types, and a `Children(...)` helper cannot be a generic option because `D` would appear
only in its result, where Go does not infer. The remaining options are a
`children []Node` parameter before variadic options (noisy at call sites) or a separate
`Add` call — which is exactly the named-handle shape below.

**Variant A′ — named bottom-up (recommended).** Same constructors, but each node that
needs an attachment is assigned first:

```go
// Illustrative only — not a committed API.
project := router.Path("project", "{projectID}", decodeProject,
    router.Index("overview", router.NoData),
    router.Path("activity", "activity", router.NoData),
)
projectLoader := router.WithLoader(project, loadProject)
router.WithView(project, func(rc *router.RouteContext, d ProjectData) mygo.Node {
    p, ok := projectLoader.Get(rc.Match)
    if !ok {
        return projectPending(rc) // pending policy owned by D4
    }
    return projectPage(d, p)
})

projects := router.Path("projects", "projects", decodeProjects, project)
router.WithView(projects, projectsPage)

root := router.Root("root", router.NoData,
    router.Index("home", router.NoData),
    projects,
    router.CatchAll("not-found", router.NoData),
)
```

Children can also be appended when the handle exists first:

```go
// Illustrative only — not a committed API.
projects := router.Path("projects", "projects", decodeProjects)
projects.Add(project)
```

**Judgment.** Best readability for the common case, best diff behaviour (one route =
one statement or one nested block), and the only pattern that keeps typed handles in
scope for loaders and views. Validation is necessarily at `New` (constructors are
infallible). Extensible: a new route kind is a new constructor; a new attachment is a
new free function; no existing call site changes.

### 2.3 Pattern B — explicit `Route` structs with `Children []Node`

```go
// Illustrative only — not a committed API.
var project = &router.Route[ProjectData]{
    ID:      "project",
    Segment: "{projectID}",
    Kind:    router.KindPath,
    Decode:  decodeProject,
    Children: []router.Node{
        &router.Route[struct{}]{ID: "overview", Kind: router.KindIndex, Decode: router.NoData},
        &router.Route[struct{}]{ID: "activity", Segment: "activity", Kind: router.KindPath, Decode: router.NoData},
    },
}
```

**Strengths.** Fields are additive, so adding a route-level feature is source
compatible for keyed literals. Very diff-friendly for machine-generated trees.
Programmatic assembly (loops, slices from config) is natural. The shape is obvious to
any Go reader.

**Weaknesses.** Generic composite literals are verbose (`&router.Route[struct{}]{…}`
everywhere) and the type argument must be repeated. Exported fields make invalid states
constructible (`nil` decode, `Kind` disagreeing with `Segment`, index with children),
so `New` must validate far more. The loader result type cannot be a typed field
(a field cannot be generic in `R`), so typed loaders still need `WithLoader` after
construction. Nesting is expressed by slice literals, which is less legible than
constructor nesting at three or more levels.

**Judgment.** Strong second choice, and the right *generated* form. Not the primary
hand-written API because of literal noise and the larger invalid-state surface.

### 2.4 Pattern C — builder methods

```go
// Illustrative only — not a committed API.
b := router.NewBuilder()
root := b.Root("root", router.NoData)
b.Index(root, "home", router.NoData)
projects := b.Path(root, "projects", "projects", decodeProjects) // compile error: methods cannot declare D
```

`b.Path` cannot be generic: Go forbids type parameters on methods. The workarounds are
all worse:

- take `decode any` and type-assert later (loses the main guarantee);
- use free functions with the builder as first argument
  (`router.AddPath(b, root, …)`), which is a constructor API wearing a builder costume;
- make the builder itself generic in one `D` (cannot represent a heterogeneous tree).

**Judgment.** Rejected. The parent argument is explicit and the flat style is
diff-friendly, but the typed core cannot be expressed. A builder would also defer
structural errors to `Build`, after a long chain of side effects.

### 2.5 Pattern D — functional options for the whole node

```go
// Illustrative only — not a committed API.
project := router.NewRoute(
    router.ID("project"),
    router.Segment("{projectID}"),
    router.DecodeWith(decodeProject), // Option, not Option[ProjectData]: type erased
    router.Under(projects),
)
```

Options are excellent for *optional scalar* configuration (`WithHistory`,
`WithNotFound`). They are a poor fit for the route node itself: `DecodeWith[D]` must
return a non-generic `Option` to be storable in a `[]Option`, which erases `D`; the
resulting route can only be `*Route[any]` or require reflection. Ordering and duplicate
options also need policy. **Judgment.** Rejected for node declaration; retained for
router-level configuration (`New(root, opts ...Option)`).

### 2.6 The `router.Param` node in `product.md`

The sample in `product.md` nests a parameter as its own route:

```go
// From product.md; illustrative.
router.Path("projects", renderProjects,
    router.Param("projectID", "{projectID}", renderProject),
)
```

This should not survive into the real API:

1. Real routes mix static and dynamic segments (`{projectID}/settings`, `files/{path...}`);
   a node per parameter forces one tree level per parameter and gives intermediate
   nodes no independent meaning.
2. It makes parameter *identity* a function of tree position rather than of the pattern
   string, which complicates composition and D3's grammar.
3. `Path("projects", …)` is ambiguous: is `"projects"` a segment or a full path? Once
   params are pattern syntax, `Path` has exactly one path argument and the ambiguity
   disappears.

**Recommendation:** parameters are written inside the route's segment string; there is
no `Param` constructor. This is a product-doc change the coordinator must approve
(decision D-3).

### 2.7 Comparison

| Criterion | A′ named constructors | B struct literals | C builder | D options |
| --- | --- | --- | --- | --- |
| Readability (3–5 levels) | high | medium | medium | low |
| Diff-friendliness | high (one block/line) | high (fields/children) | high (flat) | medium |
| Invalid states constructible | few | many | medium | many |
| Validation timing | `New` | `New` (more work) | `Build` (late) | `New` |
| Typed loader/view in scope | yes (named handles) | partial (free funcs) | no | no |
| Adding a feature | new function | new field | new method | new option |
| Heterogeneous `D` per node | yes | yes | yes | erased |
| Generated-code friendly | medium | high | medium | low |
| **Verdict** | **recommended** | generated/secondary | rejected | router options only |

---

## 3. Route identity and paths

### 3.1 Route IDs

**Recommendation: IDs are explicit, required, flat strings, unique across the tree.**

```go
// Illustrative only — not a committed API.
router.Path("project", "{projectID}", decodeProject) // "project" is the ID
```

Why not derive IDs from paths:

- Renaming a path would rename the route and silently break named navigation, tests,
  and any generated code.
- Index and pathless routes contribute no segment, so a derived ID needs synthetic
  suffixes (`/projects/_index`, `/projects/_layout`) that leak implementation detail.
- Parameterized segments produce unstable IDs (`/projects/{projectID}`) unless the
  parameter name is substituted, which is a second naming rule to learn.
- Explicit IDs are the stable anchor that optional code generation would target.

Derivation can be added later as an opt-in (`ID` omitted, documented rule, collision
check at registration). It is not needed for MVP and would weaken the stability
argument.

**Typed data lookup does not use the string ID.** `Route[D]` is a pointer handle and the
match stores data against the node's identity. The string ID is for diagnostics,
navigation, and debugging. This matters because it keeps `Data` O(depth) with no map
allocation and because it allows IDs to become optional later without changing the
typed accessor.

**Assumption (D3):** ID grammar and uniqueness scope (global vs per-parent) are not URL
semantics, but they interact with named navigation. Proposal: non-empty, no
whitespace, global uniqueness; exact grammar is a coordinator decision (D-1).

### 3.2 Path composition

**Recommendation: every route's path argument is relative to its parent.**

| Node | Path argument | Full path resolved at registration |
| --- | --- | --- |
| `Root` | none | `/` |
| `Path("projects", …)` under root | `"projects"` | `/projects` |
| `Path("project", "{projectID}", …)` under projects | `"{projectID}"` | `/projects/{projectID}` |
| `Index` under project | none | `/projects/{projectID}` |
| `Layout` under project | none | `/projects/{projectID}` |
| `CatchAll` under root | none (grammar D3) | `/*` (illustrative; D3 owns syntax) |

Rules enforced at registration:

1. A `Path` segment is non-empty and does not start or end with `/`. Leading `/` is an
   error, not a silent reset to root; the root is the only absolute node. This removes
   the most common nested-router bug.
2. `Path` may contain multiple segments (`"settings/{tab}"`). All parameters in those
   segments belong to that node.
3. `Index` and `Layout` have no path argument. An empty `Path` is an error; use
   `Index` or `Layout`, which state intent.
4. `Index` is a leaf (no children) and, per D3, at most one per parent.
5. `CatchAll` is a leaf and must be the last sibling; its pattern grammar is D3's.
6. Full paths are computed once, during `New`, by joining ancestor contributions. They
   are stored on the internal node and exposed on `RouteMatch` for diagnostics. No
   string joining happens per navigation.

Composition is deliberately *not* resolved at match time. Matching operates on the
compiled tree built from these full paths; see §3.4.

### 3.3 Kinds and tree constraints

```go
// Illustrative only — not a committed API.
type RouteKind uint8

const (
    KindRoot RouteKind = iota
    KindPath
    KindIndex
    KindLayout
    KindCatchAll
)
```

The constructor chooses the kind; users do not set it. This keeps `Kind` from
disagreeing with the constructor's argument list (the weakness of Pattern B's exported
fields). Whether a pathless layout may have zero children, whether a layout may carry
search data, and whether an index may carry search data are all allowed by the API and
constrained by D3/registration rules (decision D-10).

### 3.4 What is resolved when

| Concern | When | Enforced by | Failure surface |
| --- | --- | --- | --- |
| Constructor arity and types | compile | Go | compile error |
| Decode result type matches view/loader `D` | compile | Go | compile error |
| ID non-empty and unique | registration | `New` tree walk | `error` |
| Node not attached twice (pointer identity) | registration | `New` tree walk | `error` |
| Path segment grammar and parameter syntax | registration | matcher validator (D3) | `error` |
| Full path composition | registration | `New` tree walk | `error` |
| Index/layout/catch-all placement | registration | `New` + D3 rules | `error` |
| Duplicate/ambiguous sibling patterns | registration | D3 validator | `error` |
| Matcher/trie compilation | registration | matcher | `error` |
| Which chain matches a location | match | matcher | not-found result |
| Raw param extraction | match | matcher | decode error |
| Param/search decode and validation | match or navigation | route `Decode` | `*DecodeError` |
| Loader execution and state | navigation (D4) | loader engine | loader error (D4) |
| View construction | render | adapter (D1) | adapter error |

Decode runs *after* the chain is known and *before* loader input is built. The exact
ordering of decode relative to loaders, redirects, and cancellation is D4's; the API
only guarantees that a loader never receives a zero or partially decoded `D` (it
receives `D` only on successful decode, otherwise the loader does not run).

### 3.5 Boundary with D3

This document fixes only the *shape* of the API:

- `Path` takes an opaque segment string; D3 owns its grammar.
- `CatchAll` is a node kind; D3 owns its pattern and precedence.
- `RawRouteData.Params` and `.Search` are the matcher's output; D3 owns their
  representation, decoding, duplicate-key behaviour, and unknown-key policy.
- Precedence between static, parameterized, and catch-all siblings is **not** defined
  here. The API merely requires that `New` can reject an ambiguous tree using D3's
  rules.

### 3.6 Immutability

**Recommendation:** the tree is frozen at `New`. `Add` after registration is a
programmer error and panics with a message naming the route ID; it does not silently
mutate a live router. Handles created but never attached are inert: they never match,
and `Data`/`Get` return `false`. This is the honest consequence of a hand-built tree and
should be documented rather than hidden.

---

## 4. Typed data access

### 4.1 One decoded type per route

**Recommendation: `Route[D]`, where `D` is a single struct containing every URL value
that route cares about (path params and search values).**

```go
// Illustrative only — not a committed API.
type ProjectID string
type ProjectTab string

type ProjectData struct {
    ID  ProjectID
    Tab ProjectTab
}

func decodeProject(raw router.RawRouteData) (ProjectData, error) {
    id, err := router.Param(raw, "projectID", parseProjectID)
    if err != nil {
        return ProjectData{}, err
    }
    tab, err := router.SearchDefault(raw, "tab", parseTab, TabOverview)
    if err != nil {
        return ProjectData{}, err
    }
    return ProjectData{ID: id, Tab: tab}, nil
}

func parseProjectID(s string) (ProjectID, error) { /* app code */ }
func parseTab(s string) (ProjectTab, error)      { /* app code */ }
```

Why one type rather than separate parameter and search type parameters:

- `Route[P, S]` doubles the arity of every declaration, including the many routes with
  no search state (`struct{}` noise).
- Options/methods cannot introduce `S` later (no method type parameters), so
  `Route[P]` could never gain search typing through a fluent call.
- A single `D` lets the route choose its own decomposition. A route with only params
  uses a one-field struct; a route with search only ignores `Params`; a route that
  wants raw strings can say so.
- It gives the view one argument to destructure, which is idiomatic Go.

Why not merge loader results into `D`: URL state is available synchronously and must be
validated before loading; loader data is asynchronous and has pending/error states. A
single struct would force zero values to mean "not loaded yet" and would couple every
loader to the URL shape. Loader results get their own typed handle (§4.5).

### 4.2 Raw input

```go
// Illustrative only — not a committed API.
type RawRouteData struct {
    // Params are the decoded path parameters contributed by this route's own
    // path segments. Parent params are not duplicated here; reach parent data
    // through the parent's typed handle.
    Params map[string]string

    // Search is the normalized query for the whole location. Its concrete
    // representation (duplicates, empty values, unknown keys) is owned by D3.
    Search SearchValues
}
```

**Own params only** is deliberate. Duplicating ancestor params into every descendant's
map invites two sources of truth and makes a child's `D` depend on its position. A child
that needs a parent's value reads the parent's typed data (§4.4). The alternative
(accumulated params) is recorded as decision D-4 because D3 may prefer it.

`SearchValues` is a placeholder for whatever D3 specifies. The public accessors below
hide it for MVP; `SearchAll` is deferred until D3 settles duplicate keys.

### 4.3 Typed parsers

```go
// Illustrative only — not a committed API.
func Param[T any](raw RawRouteData, name string, parse func(string) (T, error)) (T, error)

func Search[T any](raw RawRouteData, key string, parse func(string) (T, error)) (T, error)
func SearchOptional[T any](raw RawRouteData, key string, parse func(string) (T, error)) (T, bool, error)
func SearchDefault[T any](raw RawRouteData, key string, parse func(string) (T, error), def T) (T, error)
```

Properties:

- The parser unit is `func(string) (T, error)`: the same function works for path params
  and search values, and is trivially unit-testable without a router.
- Missing path params and missing required search keys return a `*DecodeError`; they
  never panic and never yield a zero value silently.
- `Param` for a name not present in the node's pattern is an error at decode time. An
  optional registration-time cross-check is described in §4.7.
- Unknown *query* keys are not an error here; the router's D3-configured policy decides
  whether they are preserved, ignored, or rejected.
- Defaults are applied by the accessor, not by the decoder, so the same parser is used
  whether or not a default exists. Serialization policy for defaults remains D3's.

```go
// Illustrative only — not a committed API.
type DecodeError struct {
    RouteID string
    Source  DecodeSource // Path | Search
    Key     string
    Value   string       // populated for path values; empty for search by default
    Err     error
}

func (e *DecodeError) Error() string
func (e *DecodeError) Unwrap() error
```

`Value` is omitted for search sources by default so tokens or emails in a query string
do not reach logs; the product security requirement is satisfied without a global
redaction pass.

### 4.4 Reading route data from a match

```go
// Illustrative only — not a committed API.
func (r *Route[D]) Data(m *Match) (D, bool)
```

The handle is the typed key. There is no `Key[P]` type to mint, no string lookup, and no
way to request the wrong type: `Data` is defined on `*Route[D]` and returns `D`. The
`bool` reports whether the route is in this match (it may be a handle that was never
attached, or a route on a different branch). It is not a type check.

```go
// Illustrative only — not a committed API.
// In a child loader or view:
projects, ok := projectsRoute.Data(in.Match)
if !ok {
    return ProjectData{}, fmt.Errorf("projects route not in match")
}
```

The alternative — a separately minted `Key[P]` value — was considered and folded into
the handle. A second key type would let a key outlive or diverge from its route, and
would add a concept without adding safety.

### 4.5 Loader results

```go
// Illustrative only — not a committed API.
type LoaderRef[R any] struct{ /* route identity + expected type */ }

func WithLoader[D, R any](
    r *Route[D],
    fn func(context.Context, LoadInput[D]) (R, error),
) *LoaderRef[R]

func (l *LoaderRef[R]) Get(m *Match) (R, bool)

type LoadInput[D any] struct {
    Location Location
    Data     D
    Match    *Match
}
```

`WithLoader` is a free generic function because a method cannot declare `R`. It returns
a typed reference rather than the route, so the loader's result type is captured at the
attachment site and cannot be requested with the wrong type later. `Get` returns
`(R, false)` when the route is absent or the loader has not produced a value; loader
*state* (pending/success/error) is D4's API.

Parent data reaches a child loader through the parent's handle
(`projectsRoute.Data(in.Match)`) or through the parent's loader ref
(`projectsLoader.Get(in.Match)`); both are typed at the call site.

### 4.6 View signature

```go
// Illustrative only — not a committed API.
func WithView[D, V any](r *Route[D], fn func(rc *RouteContext, data D) V) *Route[D]

type RouteContext struct {
    Match    *Match
    Location Location
    // Navigation handle, parent chain, and any adapter-supplied values are
    // deliberately unspecified here; D1 and D4 own them.
}
```

A MyGo view is just `V = mygo.Node` through the adapter bridge:

```go
// Illustrative only — depends on D1's actual node type.
// package mygo
func Page[D any](r *router.Route[D], fn func(*router.RouteContext, D) mygo.Node) *router.Route[D] {
    return router.WithView(r, fn)
}
```

The core stores `func(*RouteContext, D) any` and never inspects the value. The adapter
performs exactly one checked assertion when it renders. **Assumption (D1):** the adapter
can render a value of a single node type and can construct `RouteContext` from a match;
if MyGo requires a different rendering contract, only the bridge changes, not `Route[D]`.

### 4.7 Optional registration-time param check

Because `Param` takes a string name, a typo (`"projectId"` vs `"projectID"`) is only
caught at decode time. A cheap improvement is an optional declaration:

```go
// Illustrative only — not a committed API.
router.Path("project", "{projectID}", decodeProject,
    router.DeclaresParams("projectID"), // optional
)
```

If present, `New` compares the declared names with the names parsed from the segment
and fails on any mismatch or unused declaration. If absent, no cross-check is possible
without parsing the decoder body. This is decision D-9; the recommendation is to keep
it optional so simple routes stay short, and to encourage it for routes with several
params.

### 4.8 Alternatives rejected in this section

| Alternative | Why rejected |
| --- | --- |
| `Route[P, S]` (separate param/search types) | Arity noise, `struct{}` everywhere, and no way to add `S` via a method/option later. |
| `Route[D, R]` (loader result in the type) | Every loader-less route becomes `Route[D, struct{}]`; attaching a loader changes the handle's type and forces reassignment; options cannot change type parameters. |
| Per-route context struct (`ProjectContext{Params, Project}`) | The router cannot construct an arbitrary struct without reflection or adapter-specific wiring; merging async loader data with URL data hides pending/error states. |
| Struct tags + reflection (`query:"tab"`) | Runtime reflection, hidden failure modes, no compile-time field checks, contradicts product goal 6 and the performance requirement. |
| `map[string]string` passed to every view | Reintroduces unchecked lookups and assertions at every call site; the main thing this API exists to prevent. |
| Interface-typed `D` with `Validate() error` | Still requires a concrete decode step and adds an interface without adding type information; parsers are simpler. |

### 4.9 The two `any` boundaries

The design is assertion-free at user call sites, but not `any`-free internally. There
are exactly two:

1. **Match storage.** Decoded `D` and loader `R` are stored as `any` in the internal
   match entry. Retrieval goes through `*Route[D].Data` / `*LoaderRef[R].Get`, which
   perform a checked assertion and return `(value, false)` rather than panicking.
2. **View result.** The core stores the adapter's node as `any`; the adapter narrows it
   once at render time.

Neither uses `reflect` or `unsafe`. Both are documented invariants with a single
owner. If profiling later shows boxing costs for large `D` values, the match can store
`*D`; that is an internal change.

---

## 5. Loader and error hooks (signatures only)

This section fixes *where* behavior attaches and *what types* it sees. Ordering,
parallelism, cancellation, redirect resolution, revalidation, and state transitions are
D4's; the signatures below are deliberately compatible with several D4 outcomes.

```go
// Illustrative only — not a committed API.

// Loader runs for a matched route. D is already decoded and validated.
func WithLoader[D, R any](
    r *Route[D],
    fn func(ctx context.Context, in LoadInput[D]) (R, error),
) *LoaderRef[R]

type LoadInput[D any] struct {
    Location Location
    Data     D
    Match    *Match
}

// Optional pre-load hook. Returning an error aborts the transition; a redirect
// is represented as a typed error (see below). D4 owns loop protection.
func (r *Route[D]) BeforeLoad(
    fn func(ctx context.Context, in LoadInput[D]) error,
) *Route[D]

// Route-level error boundary. The value is a view, narrowed by the adapter.
func (r *Route[D]) OnError(
    fn func(rc *RouteContext, err error) any,
) *Route[D]

// Route-level pending UI. D4 owns when it is shown.
func (r *Route[D]) OnPending(
    fn func(rc *RouteContext) any,
) *Route[D]

// Router-level not-found handler. Per-route not-found boundaries are deferred.
func WithNotFound(fn func(*RouteContext) any) Option

// Redirect is an error value, not a control-flow panic. D4 owns resolution.
type Redirect struct {
    To       Location
    Replace  bool
    // Status/headers are adapter concerns; omitted for MVP.
}
func (r *Redirect) Error() string
```

Design notes:

- `LoadInput[D]` carries the typed URL data, the location, and the match. Parent data
  and parent loader results are read through handles (`parent.Data(in.Match)`,
  `parentLoader.Get(in.Match)`), which keeps the input struct small and fully typed.
- `ctx` is passed separately rather than duplicated as a struct field; caller values
  travel through the standard `context.Context`.
- Hooks return `any` for views because the core cannot name MyGo's node type. The
  adapter provides typed wrappers (`mygo.Page`, `mygo.ErrorPage`, …) so app code never
  writes `any`.
- `BeforeLoad` exists in the signature set because the product mentions a
  pre-navigation hook. Whether it ships in MVP is a scope decision (D-8), not a type
  question.
- Error-boundary inheritance (does a parent `OnError` catch a child's error?) is D4's.
  The API allows either: the hook attaches per route, and the engine decides traversal.

---

## 6. Router and navigation surface (API level)

The minimum needed to make the route API usable; transitions and history are D4/D1.

```go
// Illustrative only — not a committed API.
type Option func(*config)

func WithHistory(h History) Option
func WithNotFound(fn func(*RouteContext) any) Option
func WithSearchPolicy(p SearchPolicy) Option // shape owned by D3

func New(root Node, opts ...Option) (*Router, error)

func (r *Router) Match(loc Location) (*Match, error)
func (r *Router) Navigate(ctx context.Context, t Target) error
func (r *Router) Location() Location
func (r *Router) Subscribe(fn func(Transition)) (cancel func())

type Target interface{ /* sealed */ }

func URL(raw string) Target
func Named(id string, params map[string]string, search SearchValues) Target
```

```go
// Illustrative only — not a committed API.
type Match struct {
    Chain []*RouteMatch // root → leaf
    // Location and transition metadata owned by D4.
}

type RouteMatch struct {
    RouteID  string
    FullPath string // resolved at registration, for diagnostics
    // Decoded data and loader state are intentionally not exported as `any`;
    // use Route[D].Data / LoaderRef[R].Get.
}
```

**Honesty about `Named`:** its `params` are `map[string]string` in MVP. A typo in a
param name is a navigation-time error, not a compile error. Fully typed URL building
requires an encoder per route (`Encode[D]`) or generated code; both are deferred
(§8). The product's "named-route helpers accept structured inputs" requirement is met
for search/params *shape* only when code generation lands.

`URL(raw)` is the escape hatch for links built outside the router (emails, server
redirects) and for cases where a typed encoder does not exist yet.

---

## 7. What is actually guaranteed

No TypeScript-like inference exists across a hand-built tree. Each constructor call
infers `D` independently; the assembled tree is an interface (`Node`), so the compiler
cannot relate a parent's `D` to a child's, prove a route is attached, or enumerate the
routes for exhaustive navigation. The table below is the honest contract.

| # | Guarantee | Enforced | Mechanism | On failure | Limits |
| --- | --- | --- | --- | --- | --- |
| 1 | A view/loader receives its route's declared `D` | compile | `Decode[D]` flows into `WithView`/`WithLoader` | compile error | Only for handles you pass to those functions |
| 2 | `Route[D].Data` returns `D` | compile + checked runtime | generic method over stored `any` | `ok == false` | `false` means "not in match", not "wrong type" |
| 3 | Loader result type matches its ref | compile | `WithLoader[D,R]` returns `LoaderRef[R]` | compile error | Nothing prevents attaching two refs to one route (registration check) |
| 4 | Route IDs are unique and non-empty | registration | `New` tree walk | `error` | Global scope; grammar is a decision |
| 5 | Path grammar and parameter syntax are valid | registration | matcher validator (D3) | `error` | Grammar is D3's |
| 6 | Full paths compose correctly | registration | tree walk | `error` | N/A |
| 7 | Index/layout/catch-all placement is legal | registration | tree walk + D3 rules | `error` | Rules are D3's |
| 8 | Param names referenced by `Param` exist | match | lookup in `RawRouteData.Params` | `*DecodeError` | Optional registration cross-check via `DeclaresParams` |
| 9 | Search values parse and validate | match/navigation | `Search*` + parser | `*DecodeError` before loaders | Semantics are D3's |
| 10 | A route is attached to the tree | **not guaranteed** | — | `Data`/`Get` return `false`; route never renders | No compile check possible |
| 11 | A named navigation target exists | navigation | router lookup | `error` before commit | Target params are untyped in MVP |
| 12 | Every route is handled exhaustively | **not guaranteed** | — | — | Impossible without generated code |
| 13 | No reflection or `unsafe` in the hot path | design | explicit accessors | — | Two checked `any` boundaries (§4.9) |

Consequences worth stating in user-facing docs:

- `D` is inferred from *your decode function*, not from the tree. Two routes may share
  a `D` type; nothing links them.
- `Data` returning `false` is a normal outcome for a handle on another branch. Views
  attached to a route normally receive `D` directly, so they rarely call `Data` on
  themselves.
- Param names are strings. `DeclaresParams` is the only registration-time defense and
  is opt-in.
- Code generation (Phase 3) could produce a typed tree, typed `Href` functions, and
  exhaustive route enums. It is not required for the guarantees above to be useful.

---

## 8. MVP surface versus deferred surface

### 8.1 MVP (smallest coherent public API)

| Area | Surface | Why it is MVP |
| --- | --- | --- |
| Tree | `Node`, `Route[D]`, `Root`, `Path`, `Index`, `Layout`, `CatchAll` | Covers every tree shape in the product MVP. |
| Tree mutation | `Add`, `Route[D].ID()` | Programmatic assembly and diagnostics; `Add` is needed for generated trees too. |
| Decode | `Decode[D]`, `RawRouteData`, `NoData`, `Param`, `Search`, `SearchOptional`, `SearchDefault` | Typed URL state without reflection. |
| Typed access | `Route[D].Data` | Parent/ancestor data in loaders and views. |
| Loading | `WithLoader`, `LoaderRef[R].Get` | Typed loader results; state machine is D4's. |
| Rendering | `WithView` (core), adapter `Page` bridge | One `any` boundary; D1 owns the node type. |
| Errors | `OnError`, `WithNotFound`, `DecodeError`, `Redirect` | Route-boundary errors and not-found are product requirements. |
| Router | `New`, `Option`, `WithHistory`, `WithSearchPolicy` | Construction and environment injection. |
| Navigation | `Match`, `Navigate`, `Location`, `Subscribe`, `URL`, `Named` | Product FR-5/FR-6 at API level; D4 owns transitions. |
| Match data | `Match`, `RouteMatch`, `Location`, `RouteContext` | Read-only view of the chain. |

### 8.2 Deferred (with reason)

| Deferred item | Reason |
| --- | --- |
| Typed `Href` / `Encode[D]` | Needs a second per-route function or generated code; MVP `Named` + `URL` is enough to ship. |
| Code generation (typed tree, exhaustive routes, route ID constants) | Phase 3 per product; validate hand-written ergonomics first. |
| File-based routing | Explicitly optional in product; generator depends on the API freezing. |
| Route groups / pathless grouping sugar | `Layout` covers the need; groups add naming rules. |
| Lazy/async route modules | No confirmed MyGo code-splitting model (D1). |
| Preloading, revalidation, stale times | Post-MVP per FR-10; D4 owns. |
| Multiple roots | Single root matches a UI app and avoids precedence questions; synthetic root is trivial to add later. |
| Per-route not-found boundaries | Router-level `WithNotFound` is enough for MVP; subtree boundaries need D3/D4 rules. |
| `SearchAll` and duplicate-key accessors | Depends on D3's query representation. |
| `BeforeLoad` and `OnPending` in MVP | Signatures are compatible; whether they ship is scope (D-8), not design. |
| Server-side matching/rendering helpers | FR-12, subject to D1's platform findings. |
| Route-level `RouteContext` extension hooks | Would invite DI/reflection; revisit after D1. |

---

## 9. End-to-end illustrative example

This is the shape a small MyGo app would write. MyGo names are placeholders pending D1.

```go
// Illustrative only — not a committed API.
package app

import (
    "context"
    "errors"

    "github.com/egoist/mygo" // assumption: D1 confirms module path and API
    "github.com/example/mygo-router/router"
)

type (
    ProjectID string
    Tab       string
)

type ProjectsData struct{} // no URL state on the list page

type ProjectData struct {
    ID  ProjectID
    Tab Tab
}

func decodeProjects(router.RawRouteData) (ProjectsData, error) {
    return ProjectsData{}, nil
}

func decodeProject(raw router.RawRouteData) (ProjectData, error) {
    id, err := router.Param(raw, "projectID", func(s string) (ProjectID, error) {
        if s == "" {
            return "", errors.New("empty project id")
        }
        return ProjectID(s), nil
    })
    if err != nil {
        return ProjectData{}, err
    }
    tab, err := router.SearchDefault(raw, "tab", func(s string) (Tab, error) {
        return Tab(s), nil
    }, "overview")
    if err != nil {
        return ProjectData{}, err
    }
    return ProjectData{ID: id, Tab: tab}, nil
}

func loadProject(ctx context.Context, in router.LoadInput[ProjectData]) (Project, error) {
    return api.GetProject(ctx, string(in.Data.ID))
}

func routes() router.Node {
    project := router.Path("project", "{projectID}", decodeProject,
        router.Index("overview", router.NoData),
        router.Path("activity", "activity", router.NoData),
    )
    projectLoader := router.WithLoader(project, loadProject)
    router.WithView(project, func(rc *router.RouteContext, d ProjectData) mygo.Node {
        p, ok := projectLoader.Get(rc.Match)
        if !ok {
            return mygo.Text("Loading…") // real pending policy is D4's
        }
        return projectPage(d, p)
    })
    project.OnError(func(rc *router.RouteContext, err error) any {
        return errorPage(err)
    })

    projects := router.Path("projects", "projects", decodeProjects, project)
    router.WithView(projects, func(_ *router.RouteContext, _ ProjectsData) mygo.Node {
        return projectsPage()
    })

    return router.Root("root", router.NoData,
        router.Index("home", router.NoData),
        projects,
        router.CatchAll("not-found", router.NoData),
    )
}

func NewApp(history router.History) (*router.Router, error) {
    return router.New(routes(),
        router.WithHistory(history),
        router.WithNotFound(func(*router.RouteContext) any { return notFoundPage() }),
    )
}
```

Observations:

- Every decode is an ordinary function; `D` is inferred at the constructor and flows
  into the loader and view without annotations.
- The project view captures `projectLoader`, so its loader result is typed with no
  lookup by string and no assertion.
- The tree is assembled bottom-up. The nested part (`project`'s children) stays
  readable; only nodes that need attachments are named.
- `mygo.Text` and `mygo.Node` are placeholders. If D1 finds that views are not values
  but callbacks/lifecycle objects, only the adapter bridge and `WithView`'s `V` change.

---

## 10. Rejected designs, consolidated

| Rejected design | Core reason |
| --- | --- |
| `router.Param` as a child node (product sample) | Params are pattern syntax; a node per parameter distorts the tree and path composition. |
| Fully nested tree with all attachments inline | Typed loaders/views need the handle in scope; `Children` options cannot infer `D`. |
| Builder methods as the primary API | Methods cannot declare `D`/`R`, so the typed core cannot be expressed. |
| Functional options for the route node | Storing `[]Option` erases `D`; options fit router config, not heterogeneous nodes. |
| Non-generic `Route` plus `any` data and call-site assertions | Reintroduces exactly the unchecked access the API exists to remove. |
| Separate `Key[P]` type alongside handles | A second identity that can diverge from the route; handles already are typed keys. |
| `Route[P, S]` or `Route[D, R]` | Arity noise and no way to add type parameters through methods/options. |
| Struct tags / reflection decoding | Hidden runtime behavior, no compile-time field checks, violates product goal 6. |
| Global registry or `init()` registration | Hidden global state; violates explicit-construction goal. |
| File-based routing as the primary model | Product non-goal; optional generator later. |
| Merging loader data into `D` | Couples async state to URL state and hides pending/error. |

---

## 11. Decisions the coordinator must resolve before API freeze

Each item states the recommendation from this document; the coordinator may override.
"Blocks" names what cannot be implemented or documented until it is settled.

1. **D-1 — Route ID policy.** Require explicit, flat, globally unique IDs? Or allow
   derivation? *Recommendation: explicit and required for MVP; derivation deferred.*
   Blocks named navigation, diagnostics format, and any codegen contract.

2. **D-2 — Path argument semantics.** Confirm node-relative segments, no leading `/`,
   empty path invalid (use `Index`/`Layout`), and a single root. *Recommendation: yes.*
   Blocks matcher API and registration validation. (D3 co-owns.)

3. **D-3 — Remove `router.Param` from the product sample.** Params live inside the
   route's segment string; there is no parameter node. *Recommendation: remove it and
   update `product.md` at the coordinator's gate.* Blocks the declaration API and the
   developer-experience section of the product spec.

4. **D-4 — Raw params: own or accumulated?** Does `RawRouteData.Params` contain only
   this node's segments, or every ancestor's params too? *Recommendation: own only;
   reach ancestors through typed handles.* Blocks `Decode` input shape and D3's matcher
   output contract.

5. **D-5 — One `D` per route.** Confirm a single decoded struct (params + search)
   rather than `Route[P, S]`. *Recommendation: one `D`.* Blocks every constructor and
   decode signature.

6. **D-6 — Loader result access.** `LoaderRef[R]` returned by `WithLoader` (recommended),
   `Loaded[R](match, route)` (runtime type argument), or `Route[D, R]` (compile-time but
   `struct{}` noise)? *Recommendation: `LoaderRef[R]`.* Blocks loader/view wiring and
   the guarantee table.

7. **D-7 — View boundary and `RouteContext` contents.** Does the core hold an opaque
   `func(*RouteContext, D) any` render slot, or does the MyGo adapter keep a separate
   view registry keyed by route? What fields does `RouteContext` expose? *Recommendation:
   core slot + adapter bridge; `RouteContext` minimal (`Match`, `Location`, navigation)
   until D1/D4 report.* Blocks the adapter contract. (D1 co-owns.)

8. **D-8 — Are `BeforeLoad` and `OnPending` MVP?** Their signatures are fixed here, but
   shipping them expands D4's surface. *Recommendation: defer both to Phase 2; loaders
   can already return redirect errors, and the adapter can render pending state
   globally.* Blocks MVP scope and D4's lifecycle spec.

9. **D-9 — Param-name cross-check.** Ship optional `DeclaresParams(...)` for
   registration-time validation, or rely on match-time `DecodeError`? *Recommendation:
   ship optional; do not require it.* Blocks registration validator scope.

10. **D-10 — Index/layout constraints.** Confirm index is a leaf, at most one index per
    parent, index may carry search data, layout may have zero children, and index/layout
    may share a parent path. *Recommendation: as stated; exact conflicts are D3's.*
    Blocks tree validation.

11. **D-11 — Catch-all versus not-found.** Is `CatchAll` a route node (can have a view,
    maybe a loader) in addition to router-level `WithNotFound`, or is it sugar for a D3
    path pattern? *Recommendation: keep `CatchAll` as a constructor that expands to the
    D3 pattern; `WithNotFound` is the fallback when no catch-all exists.* Blocks 404
    behavior and D3's precedence rules.

12. **D-12 — Immutability after `New`.** Freeze the tree and panic on `Add` after
    registration, or allow live mutation? *Recommendation: freeze; `Add` panics with the
    route ID.* Blocks concurrency assumptions and the router's internal indexing.

13. **D-13 — Navigation inputs in MVP.** Is `Named(id, map[string]string, search)`
    acceptable for MVP, with typed `Href`/`Encode` deferred? *Recommendation: yes.*
    Blocks FR-5 API and the product's "structured inputs" wording.

14. **D-14 — Error-boundary inheritance.** Does a parent's `OnError` catch a child's
    decode/loader error when the child has no handler? *Recommendation: yes, nearest
    ancestor wins; D4 specifies traversal.* Blocks error presentation and D4's state
    machine.

15. **D-15 — Search ownership across the chain.** May two matched routes decode the
    same query key independently, or must each key have one owning route? *Recommendation:
    allow independent decoding in MVP; revisit if D3 introduces a schema.* Blocks
    validation rules and D3's query contract.

---

## 12. Assumptions and dependencies

### Assumption (D1) — MyGo surface

- A rendered view is a value of one node type (`mygo.Node` here), or can be wrapped as
  one; the adapter can narrow an `any` once at render time.
- The adapter can construct `RouteContext` from a match and can trigger navigation from
  a view/link.
- If MyGo instead requires imperative lifecycle objects or callbacks, `WithView`'s `V`
  and the adapter bridge change; `Route[D]`, `Decode`, and `Data` do not.

### Assumption (D3) — URL semantics

- The matcher can validate a segment pattern and expose named params at registration
  time; the API treats the pattern as opaque.
- Query values have a normalized representation with duplicate-key access; MVP accessors
  hide it.
- Precedence, trailing slashes, case, percent-encoding, unknown keys, and catch-all
  grammar are D3's and are intentionally absent here.

### Assumption (D4) — lifecycle

- Loaders receive `context.Context` and can return typed errors, including redirects.
- Decode failures prevent loader execution and surface at the route boundary.
- Loader ordering, parallelism, cancellation, revalidation, and redirect loop limits are
  D4's; this API only fixes attachment points and input/output types.

### Go version

Partial type argument lists (`Loaded[Project](m, route)`, `WithLoader(...)`) and generic
type declarations require a modern Go (1.21+). The implementation brief should pin the
`go` directive; nothing here needs experiments.

### Product changes implied

- Remove `router.Param` from the "Proposed developer experience" sample (D-3).
- Document the three guarantee tiers from §7 in user-facing docs, explicitly stating
  that no TypeScript-like inference exists.
- If code generation is pursued later, target the typed tree/href surface, not the
  hand-written declaration API.

---

## 13. Review checklist

A reviewer can accept this proposal without accepting every name if these hold:

- [ ] The tree declaration is bottom-up with typed handles, and attachments are separate
      statements (or the coordinator has chosen Pattern B for generated trees).
- [ ] No `Param` node; params are pattern syntax (pending D-3).
- [ ] One decoded `D` per route; `Decode[D]` returns it; parsers are `func(string) (T, error)`.
- [ ] Typed access uses handles (`Data`, `LoaderRef.Get`), never string lookups or
      unchecked assertions at call sites.
- [ ] Registration-time validation is specified separately from match-time decoding.
- [ ] Loader/error hooks have signatures only; D4 owns semantics.
- [ ] The guarantee table admits the gaps: route membership, param names, exhaustive
      navigation.
- [ ] MVP/deferred split is explicit and the 15 decisions are resolved or consciously
      deferred.
