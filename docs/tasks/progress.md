# Progress tracker

Coordinator-maintained status for the work packets in this directory. Task agents should not edit this file; claim work and report completion to the coordinator, who will update it.

## Current batch

| ID | Status | Owner | Output | Depends on |
| --- | --- | --- | --- | --- |
| D1 | Done | coordinator (agent D1) | [`../research/mygo-integration.md`](../research/mygo-integration.md) | — |
| D2 | Done | coordinator (agent D2) | [`../research/route-api.md`](../research/route-api.md) | — |
| D3 | Done | coordinator (agent D3) | [`../research/url-semantics.md`](../research/url-semantics.md) | — |
| D4 | Done | coordinator (agent D4) | [`../research/navigation-loaders.md`](../research/navigation-loaders.md) | — |
| I1 | In progress | coordinator (agent I1) | [`I1-url-core.md`](I1-url-core.md) → `core/{url,match,validate,errors}*.go` | — |
| I2 | In progress | coordinator (agent I2) | [`I2-transition-engine.md`](I2-transition-engine.md) → `core/{route,router,transition,load}*.go`, `history/*.go` | I1 contract (specified in brief) |
| I3 | In progress | coordinator (agent I3) | [`I3-mygo-adapter.md`](I3-mygo-adapter.md) → `mygo/*.go`, `spike/*` | I1 + I2 contracts (specified in brief) |

**Status values:** `Ready` = may start; `In progress` = claimed; `Review` = output submitted; `Done` = coordinator accepted; `Blocked` = dependency not satisfied.

## Collision-avoidance rules

- One task ID has one active owner at a time. Assign different IDs to parallel agents.
- Every task has one exclusive output path. Do not create or modify another task's output.
- Only the coordinator edits this tracker and resolves disagreements between proposals.
- Do not edit `product.md` from a task brief. Send proposed product changes to the coordinator.
- Avoid shared implementation files until the implementation gate. The coordinator will publish exact package/file ownership for implementation tasks.
- If work discovers a dependency or overlap, stop at the boundary, record the question in your own output, and notify the coordinator rather than editing another task's scope.

## Gate to implementation

The coordinator reviewed D1–D4 and published [`../architecture.md`](../architecture.md) with the reconciled API/behavior contract. G-1 (native Go UI only) and G-2 (`ui.Router` owns history) are settled; I1–I3 are released with exact file ownership. The repository has no router implementation files yet, so package names and source ownership come from those briefs rather than parallel agents' assumptions. G-13 (pathless-layout state retention) is the only open item and is assigned to I3's spike.
