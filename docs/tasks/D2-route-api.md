# D2 — Propose an idiomatic Go route-definition API

**Status:** Ready  
**Can run in parallel with:** D1, D3, D4  
**Exclusive output:** [`../research/route-api.md`](../research/route-api.md)

## Goal

Propose a small, idiomatic public API for declaring a hierarchical route tree and accessing typed route data, consistent with `product.md`. This is a design proposal, not an implementation commitment.

## Scope

- Compare explicit struct/function/option patterns appropriate to Go for route IDs, paths, child routes, index routes, and pathless layouts.
- Show compact, coherent examples for defining routes and accessing parsed parameters/search values.
- Explain compile-time versus registration-time/runtime guarantees; avoid claiming TypeScript-like inference.
- Identify API tradeoffs and recommend a minimal MVP surface.
- Mark assumptions where the proposal depends on unresolved framework or URL semantics.

## Out of scope

- Specifying path matching precedence and URL encoding/query behavior (D3 owns those).
- Specifying load order, navigation transitions, redirects, or cancellation (D4 owns those).
- Binding to MyGo component APIs (D1 investigates framework integration).
- Implementing code or editing shared docs/tracker/product spec.

## Deliverable

Create only `docs/research/route-api.md`. Include proposed API examples, rationale, alternatives rejected, type-safety boundaries, and a list of decisions the coordinator must resolve before API freeze. Keep APIs clearly labeled as illustrative.
