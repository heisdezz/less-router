# Navigation and loader lifecycle semantics (D4)

**Status:** Proposal for coordinator review
**Scope:** Observable behavior of navigation transitions, loader orchestration, cancellation, redirects, and error outcomes for the MVP.
**Not in scope:** URL/path/query rules (D3), public Go API and type design (D2), MyGo rendering and lifecycle specifics (D1), implementation.

Everything here is described in terms of *observable outcomes*: what the router reports to subscribers and to the UI adapter, and in what order. Names such as `Transition`, `Match`, and `Pending` are descriptive, not proposed identifiers. Where a rule depends on a decision owned by D2 or D3, it is marked **[D2]** or **[D3]**.

---

## 0. Terminology

| Term | Meaning |
| --- | --- |
| **Location** | A normalized destination (path + search + fragment). Serialization and normalization are **[D3]**. |
| **Chain** | The ordered list of matched routes from root to leaf, produced by matching a location. Matching rules are **[D3]**. |
| **Match** | A chain plus, per route: validated params, validated search, loader status, and loader data. |
| **Pre-flight** | All synchronous work for a destination: matching, params/search validation, pre-navigation hooks, hook-issued redirects. |
| **Load phase** | All asynchronous work: route loaders. |
| **Transition** | One navigation attempt, identified by a monotonically increasing sequence number. A transition may span several redirect hops. |
| **Committed location** | The location the router reports as current and that the history implementation holds as the current entry. |
| **Committed match** | A match whose every route's loader has succeeded and which the adapter may render as ready. |
| **Settled entry** | A history entry produced by a transition that reached `Committed` or `NotFound`. |

The central design choice of this document is that **the committed location and the committed match advance at different times**. The location advances at the end of pre-flight; the match advances at the end of the load phase. Section 1.4 justifies this and states the alternative.

---

## 1. State machine

### 1.1 States

| State | Current location | Renderable content |
| --- | --- | --- |
| `Idle` | none yet (process start) | nothing / host splash |
| `Committed` | L | the full chain of match M, all routes ready |
| `Pending` | L′ (already written) | the previously ready routes of the current match plus per-route pending status for M′; deeper routes may show nested pending UI |
| `Redirecting` | transient; the redirect target is being pre-flighted | the pending UI of the transition that redirected |
| `Failed` | L′ (written) or L (not written, see 1.5) | ready ancestors of M′ plus an error boundary at the failing route; or a global error boundary when no ancestor is ready |
| `NotFound` | L′ (written) | the not-found boundary, or the declared not-found route if it has a loader and succeeded |

`Idle` exists only before the first location is adopted; the initial location (deep link, server-supplied URL) runs exactly the same lifecycle as any other navigation, so `Idle` is transient in practice.

`NotFound` is a **committed** outcome, not a failure: the location is valid but no route matched (or the declared not-found route matched). `Failed` is the only state that represents a broken transition.

### 1.2 Events

| Event | Source |
| --- | --- |
| `Nav(target, mode)` | programmatic navigation or link activation; `mode` is push or replace |
| `Pop(location)` | history back/forward, or adoption of the initial entry |
| `PreflightOK` | internal: matching + validation + hooks succeeded |
| `PreflightNoMatch` | internal: matching produced no route |
| `PreflightFail(err)` | internal: validation or hook error |
| `PreflightRedirect(target)` | internal: a pre-navigation hook redirected |
| `LoadersDone` | internal: every loader in the chain succeeded |
| `LoadersFail(err)` | internal: a loader failed, panicked, or the deadline expired |
| `LoaderRedirect(target)` | internal: a loader requested a redirect |
| `Supersede(target, mode)` | a `Nav` or `Pop` arriving while `Pending` or `Redirecting` |
| `Retry` | adapter/user action from `Failed` or `NotFound` |
| `DeadlineExpired` | internal: the transition context is done |

### 1.3 Transition table

Side effects are listed in the order they occur. "Write" means a history write; "primary write" is the transition's first write. Pre-flight is synchronous and emits no notification, so a transition is never observably "between" `Nav` and the first pre-flight outcome: the router moves from a settled state directly to `Pending`, `NotFound`, `Failed`, or `Redirecting`.

| # | From | Event | To | Side effects |
| --- | --- | --- | --- | --- |
| 1 | `Idle` | `Nav(t, mode)` | (pre-flight) | create transition (seq = 1, redirects = 0), derive ctx, snapshot previous match; pre-flight `t`; resolve to rows 7–10 |
| 2 | `Idle` | `Pop(l)` | (pre-flight) | adopt entry (no write); pre-flight `l`; resolve to rows 7–10 with the write already satisfied |
| 3 | `Committed` | `Nav(t, mode)` | (pre-flight) | new transition; pre-flight; resolve to rows 7–10 |
| 4 | `Committed` | `Nav(currentLocation, _)` | `Committed` | no-op: no write, no loaders, no notification |
| 5 | `Committed` | `Pop(l)` | (pre-flight) | adopt entry (no write); pre-flight; resolve to rows 7–10; loaders run only for routes whose params/search changed (3.1) |
| 6 | `Failed`/`NotFound` | `Nav(t, mode)` / `Pop(l)` | (pre-flight) | normal navigation; a `Failed` entry is not settled, so the primary write is a replace (1.5) |
| 7 | any (pre-flight) | `PreflightOK` | `Pending` | primary write (push/replace per `mode`, **replace** if the current entry is not settled, none if the entry was adopted from history); notify `pending` |
| 8 | any (pre-flight) | `PreflightNoMatch` | `NotFound` | primary write (push/replace per `mode`); notify `notFound` |
| 9 | any (pre-flight) | `PreflightFail(err)` | `Failed` | **no write**; notify `failed` with the failing route ID and error |
| 10 | any (pre-flight) | `PreflightRedirect(t2)` | `Redirecting` | redirects++; no write; discard partial; re-enter pre-flight for `t2` (1.6) |
| 11 | `Redirecting` | `PreflightOK` | `Pending` | primary write if none has happened yet (hook redirect before the write), otherwise **replace**; notify `pending` |
| 12 | `Redirecting` | `PreflightFail` / `PreflightNoMatch` | `Failed` / `NotFound` | no further write; notify accordingly |
| 13 | `Pending` | `Supersede(t2, mode)` | (pre-flight) | cancel prior ctx; discard all prior partial results; seq++; new transition; resolve to rows 7–10; the primary write is a **replace** if the current entry is not settled, else per `mode` |
| 14 | `Pending` | `LoaderRedirect(t2)` | `Redirecting` | redirects++; discard partial loader results; re-enter full lifecycle for `t2`; later writes are replaces |
| 15 | `Pending` | `LoadersDone` | `Committed` | no write; notify `committed` |
| 16 | `Pending` | `LoadersFail(err)` | `Failed` | no write; retain M′ with per-route statuses; notify `failed` |
| 17 | `Pending` | `DeadlineExpired` | `Failed` | cancel all loaders; no write; notify `failed` with a deadline error (unless superseded first, in which case the transition is discarded silently) |
| 18 | `Redirecting` | `redirects > max` | `Failed` | no further write; notify `failed` with a loop error listing the hop paths (query redacted) |
| 19 | `Failed` | `Retry` | (pre-flight) | no write (location already current); seq++; redirects reset to 0; re-run pre-flight + loaders |
| 20 | `Failed` | `Nav(currentLocation, _)` | (pre-flight) | treated as `Retry` |

Two invariants hold across the whole table:

- **I1.** Subscribers never observe a snapshot where the reported location and the reported match disagree. Every notification is an immutable, self-consistent snapshot.
- **I2.** At most one transition is active. Loader results arriving for a cancelled transition are dropped without any state change.

### 1.4 Optimistic vs transactional location commit

**Recommendation: optimistic location commit, gated by pre-flight.** The location is written to history as soon as the synchronous pre-flight of the first chain succeeds, *before* any loader starts. The match is committed only when all loaders succeed.

Tradeoffs:

| | Optimistic (recommended) | Transactional (write after loaders) |
| --- | --- | --- |
| Back button during pending | Works: `Pop` supersedes the pending transition cleanly (scenario 10) | Ambiguous: the browser entry is still the old route, so back leaves the app or does nothing; the router cannot cancel via history |
| Deep-link / refresh during pending | Correct: URL already holds the destination | Wrong: refresh restarts from the old URL and loses the destination |
| Pending UI | Keyed to a real location; links can show active state immediately | Pending UI has no location to attach to; active-link state lags |
| Loader failure | URL stays at the failed destination; error boundary + retry (1.5) | Old URL restored, but only via an extra history write that is observable as a URL flicker and unreliable with popstate |
| History hygiene | Can accumulate entries that never loaded; mitigated by the replace-unsettled rule (1.5) | Clean by construction |
| Fast A→B→C | B's entry is replaced, not stacked | B never enters history |

The deciding argument is that a pluggable history interface cannot implement a trustworthy rollback: `replace` after a `popstate` changes what the user sees but not what the browser thinks the entry is, and coalesced back/forward events make the "undo" racy. Optimistic commit makes failure a rendering problem (which the adapter already must solve) instead of a history-repair problem.

Pre-flight is synchronous, so gating the write on it costs nothing and prevents the most common failure (bad params/search) from ever polluting history.

### 1.5 When exactly the committed location changes

- **Programmatic navigation, pre-flight OK:** the location changes at the end of pre-flight, before the first loader starts. Exactly one *primary* write per transition; every later write in the same transition (loader redirects) is a **replace**.
- **Programmatic navigation, pre-flight fails:** the location does **not** change and no entry is created. The router stays at the previous committed location (or the previous `Failed` location, if that is where it was).
- **Programmatic navigation, no match:** the location **does** change; `NotFound` commits immediately (scenario 9).
- **Pop / initial adoption:** the entry already exists, so there is no write; the location changes at adoption, before pre-flight.
- **Loaders fail:** no further write. The failed location remains the current entry.
- **Superseded transition:** the pending entry is replaced by the next transition's entry rather than stacked, *if the pending entry never settled*. A user-visible consequence: after a rapid A→B→C where B never loaded, back from C goes to A.
- **Failed entries are not back targets.** A `Failed` location stays current (addressable, refreshable, shareable) but is replaced when the user navigates away, so it is not retained as a history destination. This is the concrete answer to "is the failed navigation retained in history": **it is retained as the current entry until the next navigation, and not after.**
- **`NotFound` entries are settled** and therefore are normal back targets.

### 1.6 Redirect handling within the machine

A redirect does not terminate a transition; it re-enters pre-flight under the **same** sequence number with an incremented redirect counter. `Redirecting` is a transient state that always exits to `Pending`, `NotFound`, or `Failed`.

A redirect never creates a second history entry. If the transition has already written (a loader redirect, or a hook redirect after the write), every later write is a **replace**. If the redirect came from a hook before the write, the redirect target performs the transition's only write. This prevents the classic back-button trap where back returns to the intermediate URL and immediately re-redirects.

---

## 2. Navigation lifecycle, step by step

The steps below are the pipeline for a single transition. Note that **step 6 precedes step 7** — the history write happens before loading, which is the optimistic choice justified in 1.4. A reader expecting "load, then commit" should read 1.4 first.

```
 Nav(target) / Pop(loc)
        │
        ├─ 1. derive transition ctx, seq, snapshot previous match
        │
        ├─ 2. resolve destination ──► location            [D3]
        │
        ├─ 3. match ──► chain, or no-match ──► NotFound
        │
        ├─ 4. validate params + search, root→leaf          [D3 rules, D2 parsers]
        │        └─ fail ──► Failed (no write)
        │
        ├─ 5. pre-navigation hooks, root→leaf, sequential
        │        └─ redirect ──► Redirecting ──► 2
        │        └─ error    ──► Failed (no write)
        │
        ├─ 6. PRIMARY HISTORY WRITE (push|replace)  ◄── location changes here
        │        notify: pending
        │
        ├─ 7. loaders, ancestor-gated (section 3)
        │        └─ redirect ──► Redirecting ──► 2 (replace on re-write)
        │        └─ error/panic/deadline ──► Failed
        │
        ├─ 8. notify: committed                        ◄── match changes here
        ▼
     Committed
```

| Step | Aborts to | What the caller/subscriber sees |
| --- | --- | --- |
| 2. resolve destination | `Failed` (configuration/programming error: unknown route ID, invalid params for a named route) | error naming the route ID; no write; previous location untouched |
| 3. match | `NotFound` | pre-flight ends; step 6 writes the location and the not-found boundary renders |
| 4. validate | `Failed` | error attached to the offending route (route ID + offending value, redaction per D3/product security rules); no write; previous location untouched |
| 5. hooks | `Failed` or `Redirecting` | hook error → `Failed`, no write; hook redirect → restart at step 2 |
| 6. write | — (history write failure is a `Failed` with a host error; state must not remain `Pending`) | — |
| 7. loaders | `Failed` or `Redirecting` | per-route statuses retained so the adapter can render ready ancestors plus a boundary at the failing route |
| 8. commit | — | `Committed` snapshot with the full match |

Ordering rules inside a step:

- **Validation is root→leaf and fail-fast.** The first route whose parser rejects input determines the error; later routes are not validated. Rationale: product requires an actionable error naming the route ID, and one error is easier to render than a set. Collecting all validation errors is a later enhancement (see §9).
- **Defaults and coercion belong in the parser, not in a hook.** Validation runs before hooks, so a hook never sees unvalidated input and cannot be used to repair it. A parser that fills defaults is still a parser.
- **Hooks are root→leaf and sequential.** A parent hook can establish request-scoped context that child hooks and loaders consume, and can short-circuit the whole chain. Hooks are synchronous; they may redirect or return an error, nothing else.
- **All validation completes before any loader runs.** This means every loader can read its own and its ancestors' validated params/search without waiting for another loader. It also means a validation failure in a deep child prevents all loaders, including ancestors that would have succeeded (see §6 for how that is rendered).
- **Notifications are serialized.** Loader completions are funnelled to the router's single state owner; subscribers are called one at a time with immutable snapshots and never re-entered.

---

## 3. Loader orchestration

### 3.1 Which loaders run

A loader runs only when its route is **new in the chain or its validated params/search changed** relative to the match the router currently holds — the committed match, or the retained partial match of a `Failed` state.

- Navigating `/projects/1` → `/projects/2` re-runs the project route's loader and not the projects-list ancestor's.
- Navigating `/projects/1` → `/projects/1/settings` re-runs nothing for the project route; only the settings loader runs.
- Re-entering the identical location is a no-op (table row 4); it is not a reload.
- A cold start, a `Pop` to a location with no in-memory match, and `Retry` run every loader in the chain.

**This is retention, not caching.** Unchanged ancestors keep the data of the current match only because that match is still mounted. There is no store, no key, no TTL, and no cross-navigation reuse (§7).

Equality for "unchanged" is decided by comparing route identity plus the validated params/search of that route. **[D2]/[D3] dependency:** this requires either comparable validated values or canonical serialization to compare. See §9, decision 4.

### 3.2 Ordering and concurrency

**Ancestor gating, not level barriers.** A route's loader starts as soon as every ancestor in the chain has succeeded. Sibling subtrees run concurrently and are never synchronized with each other.

```
root ✓ ──► projects ✓ ──┬──► project(1) ──► tab
                        └──► sidebar           (starts when projects ✓, not when project(1) ✓)
```

| Rule | Statement |
| --- | --- |
| Ancestor gating | A loader never starts before all its ancestors in the chain have succeeded. |
| Sibling concurrency | Routes in disjoint subtrees load concurrently, unbounded in MVP. |
| No level barriers | A deep route in one subtree does not wait for its "cousins". |
| Parent failure | If an ancestor fails, none of its descendants start. They are reported as `not-run`, not as `cancelled` and not as `failed`. |
| Sibling failure | One sibling's failure does not cancel the other; the other is allowed to finish so the error view has as much data as possible. |
| Execution | Each loader runs in its own goroutine with panic recovery (6.4). |

Unbounded concurrency is deliberate: Go goroutines are cheap and a route tree is rarely wider than a few dozen siblings. A configurable cap is a later addition, not an MVP concern.

### 3.3 How parent data reaches children

**Recommendation: implicit chain inheritance.** A child's loader input exposes, for each ancestor, that ancestor's validated params, validated search, and successful loader data, addressable by route identity. There is no explicit dependency declaration and no dependency graph in the MVP.

Why implicit:

- The chain is a single path in a tree, so ancestor-gated ordering already yields the maximum safe parallelism that a linear dependency structure allows. An explicit graph would add cycle detection, topological sorting, and a new failure mode (`ErrCyclicDependency`) to buy parallelism the tree shape rarely permits.
- It matches the product requirement that loader input includes parent route data, without asking authors to restate the tree.
- It is predictable: "my ancestors are ready before I run" is one sentence.

Cost, stated honestly: a child that does not actually need parent data still waits for it. A per-route "does not depend on ancestors" flag would recover that parallelism; it is deferred (§7).

**Params/search availability.** Every loader sees the validated params and search of the whole chain, not just its own, because validation finished in step 4 for the entire chain. A loader never needs to re-parse a URL, and never observes another loader's unfinished state.

### 3.4 Pending state granularity

Both are exposed; per-route status is the primitive, whole-chain pending is derived.

- Per route: `pending`, `ready` (data present), `failed`, `not-run`, `retained` (unchanged from the current match, no load in flight).
- Whole chain: pending if any route is `pending` or `not-run`.

Consequences the adapter must be able to express (and therefore the coordinator must confirm with D1):

- A parent that is `ready` while a child is `pending` renders the parent's real UI with a nested pending region.
- A parent that is `ready` while a child is `failed` renders the parent's real UI with a nested error boundary.
- On a cold deep link nothing is ready, so the adapter renders a whole-chain pending or global error view instead.

### 3.5 Re-runs for already-committed ancestors

Loaders do **not** re-run for ancestors whose route and validated params/search are unchanged (3.1). They are reported as `retained`. This is what makes nested navigation cheap and prevents a layout's loader from being re-fetched on every child navigation.

---

## 4. Cancellation

### 4.1 Context derivation

- The router holds a root context, supplied at construction (typically tied to the host/app lifetime).
- A per-navigation caller context, if the navigation call supplies one, is derived *from* the root context; otherwise the transition context derives directly from the root.
- Each transition gets its own derived context, cancelled by any of: supersession, deadline expiry, router shutdown, or the caller's context being cancelled.
- Each loader receives a context derived from the transition context, so a loader may add its own stricter deadline. Loaders must not extend a deadline beyond the one they were given.

### 4.2 Superseded navigation (fast A→B→C)

1. `Nav(B)` starts transition 1, writes B, begins loaders.
2. `Nav(C)` arrives while B's loaders run. The router cancels transition 1's context, increments the sequence, and starts transition 2 for C.
3. B's loaders observe `ctx.Done()`, return, and their results are **dropped**. No partial B data is merged into any match. B never reaches `Committed`.
4. Because B's entry never settled, C's write is a **replace** of B's entry (1.5), so history ends as `[A, C]`.
5. Exactly one `pending` notification is emitted for C, then one terminal notification. No notification ever announces B as committed.

Dropping partial results is not optional: merging them would make the committed match a function of timing rather than of the current location, and would let a cancelled loader's stale data appear under a different route's URL.

### 4.3 Distinguishing cancellation from failure

The router decides by inspecting the **transition context**, never the loader's error value:

| Transition ctx state | Loader returned | Interpretation |
| --- | --- | --- |
| `ctx.Err() != nil` and superseded | anything | **Discard silently.** No notification, no state change. |
| `ctx.Err() == DeadlineExceeded` | anything | **`Failed`** with a deadline error, naming the routes still in flight. |
| `ctx.Err() == nil` | error wrapping `context.Canceled` | **Real failure.** A loader returning a cancellation error while its context is live is a bug or an internal cancellation of its own; the router must not swallow it. |
| `ctx.Err() == nil` | any other error | **Real failure.** |
| `ctx.Err() != nil` for caller-cancelled / shutdown | anything | Discard silently; the transition is abandoned. |

This rule matters because loaders routinely wrap errors from downstream calls that may themselves have been cancelled; treating the error value as the signal would silently hide genuine failures and could hide them behind a URL that looks committed. Rows are evaluated top-down, so supersession takes precedence over an expired deadline.

### 4.4 Deadline propagation

- Deadlines flow root → transition → loader. A loader may tighten, never loosen.
- No default timeout is applied by the router. A surprising implicit deadline is worse than a slow loader; hosts that need one (HTTP requests, job runners) already supply it, and the navigation call accepts one.
- When a deadline expires, all in-flight loaders are cancelled, the transition fails as a whole, and already-completed siblings keep their data for error rendering — but the match is **not** committed. A partially loaded chain is never presented as ready.

---

## 5. Redirects

### 5.1 Who may redirect

| Hook | May redirect | Notes |
| --- | --- | --- |
| Pre-navigation hook | Yes | Sync; typically auth guards and canonicalization. |
| Loader | Yes | Async; e.g. "record deleted → go to list". Must be a distinguished *result*, not an error. |
| Param/search parser or validator | No | They report `Failed` with a validation error. |
| Error boundary / not-found handler | No (MVP) | Deferred (§7). |

**[D2] risk:** if the loader signature is fixed as `(data, error)`, redirects have to travel as a sentinel error, which contradicts "a redirect is not a failure" and forces every error path to special-case it. The API must carry a third outcome (a result union or a separate redirect return). See §9, decision 6.

### 5.2 Targets

Accepted in MVP:

1. A route ID plus structured params/search (preferred; keeps serialization in one place).
2. An absolute app-rooted location string.

Rejected in MVP:

- **Relative path strings** (`../settings`). Resolution needs a base rule (relative to the redirecting route's path? its parent's? the app base?) that belongs to **[D3]**. Accepting them now would pre-empt D3 and probably diverge from link semantics. Once D3 publishes relative URL rules, this restriction can be lifted.
- **External origins** (`https://example.com/...`). Leaving the app is the host's job; the router returns a configuration error rather than silently doing nothing.

A redirect target **replaces** the destination's search entirely; it is not merged with the original search. Merging is ambiguous (does the target's absence of a key mean "keep" or "drop"?) and produces surprising state.

### 5.3 Re-runs the full lifecycle

A redirect re-enters at step 2: resolve, match, validate, hooks, loaders. Everything is re-derived for the new target. It does **not** reuse the redirecting chain's partial loader results — only the unchanged-ancestor retention against the previously *committed* match applies (3.1). This wastes work when a redirect target shares ancestors with the redirecting chain, but it keeps exactly one rule for data reuse and avoids a second, redirect-specific merge path.

What is preserved across hops: the transition sequence number, the redirect counter, the transition context, and the "later writes are replaces" rule.

### 5.4 Loop protection

- **Maximum 10 redirect hops per transition**, counting every hook- and loader-issued redirect. Rationale: legitimate chains (auth → tenant → locale → canonical path → child) are short; 10 leaves generous headroom while failing fast enough that a misconfiguration is obvious. Configurable later, fixed in MVP.
- **Immediate detection:** a redirect whose target equals the current pending location counts as one hop *and* fails immediately, so a self-redirect never costs 10 round trips.
- On exceeding the bound, the transition enters `Failed` with a dedicated loop error carrying the ordered list of hop paths. **Query values are redacted** (paths and route IDs only), per the product's rule against leaking sensitive query data.
- The loop error is a **global** error, not per-route: no chain ever settled, so there is no route boundary to attach it to. The adapter shows its global error boundary, or keeps the previous committed UI and reports the error to the host.

---

## 6. Errors

### 6.1 Loader error

- Outcome: `Failed`, with the error attached to the route that returned it.
- The failed location **stays current** and stays in history until the next navigation (1.5).
- Renderable: every ancestor that reached `ready` renders its real UI; the failing route and its descendants render the error boundary. Descendants are `not-run`.
- Siblings that are still loading are allowed to finish so the boundary can use their data.
- Retry re-runs pre-flight and all loaders from the failing route down; ancestors marked `retained` are not re-fetched.

### 6.2 Parse / validation error

- Outcome: `Failed`, attached to the route whose parser rejected the input; the error names the route ID and the offending value (redaction per D3/product rules).
- **No history write** for a programmatic navigation: the URL does not change and no entry is created. For a direct entry or `Pop`, the entry already exists and the router cannot un-commit it, so the URL stays and the error renders.
- Renderable: the nearest ancestor that is already `ready` from the current match renders its real UI with the error boundary nested at the offending route. On a cold deep link nothing is ready, so the error is global.
- Validation aborts before any loader runs, so no data is fetched for a chain that cannot render.

### 6.3 Not found

- Outcome: `NotFound`, a committed state, not an error.
- The location is written (programmatic) or adopted (direct entry / `Pop`), so a typo'd URL is refreshable, shareable, and a normal back target.
- If the tree declares a not-found route with its own loader, it is treated as a one-element chain: `Pending` → `NotFound` on success, `Failed` on loader error.
- No other loaders run.

### 6.4 Panic in a loader

- Recovered at the loader's goroutine boundary and converted to a typed internal error carrying the route ID and a captured stack trace, which is logged.
- Outcome: `Failed`. The transition always settles; a panic must never leave the state machine stuck in `Pending`, must never deadlock the result channel, and must never take down the host process.
- No re-panic, including in development: a router that crashes the app on a loader bug cannot be used to debug that bug. The captured trace in the log is the debugging path.
- A panicking loader's siblings are not cancelled; their results are still collected for the error view.

### 6.5 Scope of error rendering

| Situation | Scope |
| --- | --- |
| Loader failure, at least one ancestor `ready` | per-route boundary at the failing route |
| Loader failure, cold start (no ancestor `ready`) | global boundary |
| Validation failure, ancestor `ready` from the current match | per-route boundary at the offending route |
| Validation failure, cold start | global boundary |
| Unmatched location | not-found boundary (may be a route) |
| Redirect loop, unknown route ID, invalid redirect target | global |
| History write failure | global; the previous location remains the reported current location |

"Per-route boundary" means the deepest *ready* ancestor renders and the error occupies the subtree below it. This is why per-route statuses are retained on failure rather than collapsing the whole match.

---

## 7. Deferred beyond MVP

| Capability | Why deferred |
| --- | --- |
| **Response caching** | Needs a key model (route + params + search + caller/user context), an invalidation policy, memory bounds, and a staleness contract. None is required to prove the transition model, and a wrong cache API is far harder to remove than to add. MVP retains only the current match's data. |
| **Revalidation / staleness** | Depends on the cache, and introduces a second, non-blocking pending model (background refresh) that would double the state machine's surface. Needs `staleTime`, focus/reconnect triggers, and a rule for whether refresh blocks navigation (it should not). |
| **Preloading on intent** (hover, focus, viewport) | Without a cache, preloading just duplicates work. Also needs adapter-side event plumbing (**[D1]**) and a policy for cancelling abandoned preloads. FR-10 already marks this "after MVP". |
| **Automatic retries / backoff** | Retry policy belongs to the application's loader, which knows whether an operation is idempotent; a router-level retry would guess. MVP exposes only an explicit `Retry` action. |
| **Concurrent-mode-like scheduling** (transition-aware pending retention, suspense-style streaming, partial hydration) | Go and MyGo expose no equivalent scheduling primitive, and inventing one is a framework decision, not a router one. The per-route status model already gives a future scheduler the hooks it would need without changing the state machine. |
| **Per-route stale-while-error** (keep the failing route's previous content visible under an error overlay) | Requires retaining superseded match data, which conflicts with the "drop partial results" rule (4.2) and needs its own visibility contract. The MVP error boundary is the honest version. |
| **Parent/child parallelism via explicit dependency declaration** | Only pays off when children frequently do not need parent data; adds a graph, cycle detection, and a new error class. |
| **Relative redirect targets** | Blocked on D3's relative-URL rules (5.2). |
| **Redirects from error and not-found boundaries** | Needs a rule for whether the redirect re-runs the failed chain or starts fresh; not needed for the auth-guard and deleted-record cases. |
| **Concurrency cap on loaders** | Not needed at realistic tree widths; adding a knob before measuring is premature. |
| **Scroll restoration** | Product keeps it configurable; it belongs to the adapter (**[D1]**). |

---

## 8. Scenario tests

Each scenario is written to be executable against a test history implementation and a stub loader set, with no UI runtime. "Notify" lists the notifications the router must emit, in order.

**S1 — Success, single route.**
`Nav("/a")` from `/`. Pre-flight OK, write `push /a`, notify `pending`; loader resolves; notify `committed`. Assert: location `/a`, chain `[root, a]` all `ready`, history entries `[/, /a]`, previous match data gone.

**S2 — Parallel sibling loaders.**
Chain `root → dashboard → {left, right}`; `root` and `dashboard` resolve immediately, `left` and `right` block on a barrier. Assert: `left` and `right` both start only after `dashboard` resolves, both start before either finishes, and total elapsed is one wave, not two. Assert `notify` order is `pending`, `committed` with no per-route ordering guarantee between siblings.

**S3 — Parent fails, child not run.**
`dashboard` loader returns an error. Assert: `left`/`right` are `not-run` (never started, no goroutine), `dashboard` is `failed`, `root` is `ready`, final state `Failed`, and the error carries the `dashboard` route ID.

**S4 — Superseded navigation.**
`Nav("/b")` starts; its loader blocks. `Nav("/c")` arrives. Assert: B's loader observes `ctx.Done()`, B's result is discarded, exactly one `committed` notification is emitted and it is for `/c`, B never appears as committed, and history is `[/, /c]` (B's entry replaced, not stacked).

**S5 — Deadline exceeded.**
`Nav("/slow", ctxWithTimeout(50ms))`; loader sleeps 5s. Assert: `Failed` within ~50ms with a deadline error naming `/slow`, the loader's goroutine exits, and any sibling that had completed keeps its data for error rendering but the match is not committed.

**S6 — Redirect chain.**
`Nav("/old")` → hook redirects to `/new` (before any write) → pre-flight of `/new` succeeds, one entry is written → loader of `/new` redirects to `/new/child` → pre-flight of `/new/child` succeeds, the write is a **replace**. Assert state sequence `Redirecting → Pending → Redirecting → Pending → Committed`; **exactly one** new history entry, for `/new/child`; back from there goes to the pre-navigation location, never to `/old` or `/new`.

**S7 — Redirect loop.**
Two routes redirect to each other. Assert: the transition stops after 10 hops (or immediately on the identical-target check), state `Failed` with a loop error, the error lists the hop **paths** with query values redacted, no history entry was added beyond the first, and the router accepts the next `Nav` normally.

**S8 — Loader panic.**
Loader panics. Assert: process survives, state is `Failed` (never `Pending`), the error names the route ID and carries a stack trace, siblings that were in flight complete, and a subsequent `Retry` works.

**S9 — Not found.**
`Nav("/nope")`. Assert: state `NotFound`, location `/nope` written and settled, history `[/, /nope]`, back returns to `/`, no route loader ran (the chain is empty), and no error is reported to the host (not-found is not an error).

**S10 — Back during pending.**
`Nav("/b")` starts and blocks; user presses back. Assert: the `Pop` supersedes the transition, B's loader is cancelled, the router reports the popped location as current, B's entry is left as the browser made it, and exactly one terminal notification is emitted for the pop.

**S11 — Validation failure.**
`Nav("/projects/not-an-id")` where the param parser rejects it. Assert: `Failed` before any write, current location unchanged, history unchanged, no loader started, error names `projects/{projectID}` and the offending value.

**S12 — Re-entering the same route.**
(a) `Nav(currentLocation)` while `Committed`: assert no write, no loader run, no notification (or a single idempotent `committed` if the adapter needs it — decision 11). (b) `Nav(currentLocation)` while `Failed`: assert it behaves as `Retry`. (c) `Nav("/projects/2")` from `/projects/1`: assert the project loader re-runs, the projects-list ancestor is `retained` and does not re-run.

**S13 — Unchanged ancestor reuse.**
`Nav("/projects/1")` then `Nav("/projects/1/settings")`. Assert: the `projects/1` loader runs once total, the settings loader runs once, and the settings loader input contains `projects/1`'s validated params and data.

**S14 — Hook redirect (auth guard).**
`Nav("/admin")` where the parent hook redirects to `/login?next=/admin`. Assert: redirect resolves, one history entry (`/login`), back does not return to `/admin`, and the search carried by the redirect target replaces the destination's search rather than merging.

**S15 — Cold deep link with invalid search.**
Initial location `/projects/1?tab=bogus`. Assert: `Failed`, the URL is kept (the entry already exists), and the error is **global** because no ancestor is `ready`. Then `Nav("/projects/1?tab=info")` succeeds and clears the error.

**S16 — Loader reports cancellation while its context is live.**
Loader returns an error wrapping `context.Canceled` but the transition context is not done. Assert: treated as a **real failure** (`Failed`), not silently discarded — proving the router keys on `ctx.Err()`, not on the error value.

**S17 — Failed entry is not a back target.**
`Nav("/broken")` fails; `Nav("/ok")` succeeds. Assert: history is `[..., /ok]` (the failed entry was replaced), and back from `/ok` does not land on `/broken`.

---

## 9. Unresolved decisions for the coordinator

1. **Optimistic vs transactional commit (1.4).** Recommendation: optimistic, gated by pre-flight. This conflicts with a literal reading of the product journey "on failure, the prior committed location remains usable": under this proposal the *location* has moved and only the ready ancestors plus an error boundary are usable. If the coordinator wants the previous page literally still on screen after a failure, that is the transactional model and it must be accepted together with its back-button and refresh weaknesses.
2. **Failed entries are replaced on the next navigation (1.5, S17).** Defensible either way; it determines whether users can press back into an error page. Confirm before D1 builds back/forward affordances.
3. **Redirects never add a history entry beyond the transition's single primary write (1.6).** This changes observable history length. Confirm with product expectations for "back returns to where I came from" after a redirect.
4. **[D2]/[D3] — equality for unchanged ancestors (3.1).** The rule needs to decide "same route, same params/search". Either D2's validated values must be comparable/equatable, or the router compares canonical serialized params/search, which depends on D3's stable serialization. Without one of these the retention rule is unimplementable. **This is the most likely cross-task conflict.**
5. **Not-found commits history (6.3).** Recommendation: yes. Depends on D3's rule for when a catch-all produces a real match versus no match, and on D2's not-found route type. If D2 models not-found as an error rather than a route, 6.3 needs revision.
6. **[D2] — loader outcome shape (5.1).** Redirects must be a non-error outcome. If the loader signature is `(data, error)`, redirects become sentinel errors and every call site must special-case them. Needs a result union or a separate redirect return.
7. **[D2] — loader input shape (3.3).** This document assumes ancestor results are addressable by route identity. If D2 passes only the immediate parent, or only the route's own params, the inheritance rule must be narrowed.
8. **[D2]/[D1] — per-route status exposure (3.4).** The spec depends on per-route `pending`/`ready`/`failed`/`not-run`/`retained` and on a derived chain-level pending flag. If D2 exposes only a chain-level state, nested pending and nested error boundaries are impossible.
9. **[D1] — nested rendering of partially ready chains (3.4, 6.5).** The adapter must render a chain whose deeper members are pending or failed while ancestors are ready. Confirm this is expressible before the API freezes.
10. **Validation strategy (2).** Fail-fast root→leaf is specified; collecting all validation errors is deferred. Confirm that a single error is acceptable for the first release.
11. **Same-location navigation is a no-op (S12a).** Some apps use "click the current tab to refresh". Recommendation: no-op, with reload as an explicit later action. Confirm.
12. **Redirect bound of 10 and immediate identical-target detection (5.4).** Confirm the number and whether it should be configurable at construction.
13. **External and relative redirect targets are rejected (5.2).** Relative targets must be revisited once **[D3]** publishes relative URL resolution, or links and redirects will diverge.
14. **Back/forward always re-runs loaders in MVP (3.1).** With no cache, every `Pop` re-fetches. This is consistent but may read as a regression against the success measure "back/forward reach the expected view" on slow loaders. Confirm this is acceptable for the first release, or pull a minimal cache forward.
15. **Panic policy (6.4).** Always recover, never re-panic. Confirm, especially for a development mode where developers might prefer a crash.
16. **No default deadline (4.4).** Confirm that the router will not impose one, so hosts must supply their own.
