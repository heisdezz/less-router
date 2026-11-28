# D4 — Specify navigation and loader lifecycle semantics

**Status:** Ready  
**Can run in parallel with:** D1, D2, D3  
**Exclusive output:** [`../research/navigation-loaders.md`](../research/navigation-loaders.md)

## Goal

Define predictable navigation transitions, route loader execution, cancellation, redirects, and error outcomes for the MVP. Describe observable behavior without choosing the public Go API or implementing it.

## Scope

- Define a navigation lifecycle from requested destination through validation, loading, redirect, commit, and failure.
- Recommend parent/child loader ordering and when parallel execution is safe; state how parent data is made available to children.
- Define behavior for `context.Context` cancellation, superseded navigation, and loader errors.
- Define redirect resolution and loop protection.
- Distinguish pending, success, not-found, redirect, and error states and what happens to the previously committed route on failure.
- Identify revalidation/caching/preloading behaviors that should be deferred beyond MVP.
- Provide scenarios/tests for success, cancellation, redirect, concurrent loaders, and failure.

## Out of scope

- URL/path/query rules (D3 owns those).
- Public route-definition API or Go type design (D2 owns those).
- MyGo rendering and lifecycle specifics (D1 owns those).
- Implementing router behavior or editing shared docs/tracker/product spec.

## Deliverable

Create only `docs/research/navigation-loaders.md`. Include a state-transition description, recommended sequencing/concurrency rules, edge-case scenarios, and unresolved decisions. Keep API details abstract so the coordinator can reconcile this with D2.
