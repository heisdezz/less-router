# Work plan

This directory turns [`../../product.md`](../../product.md) into small work packets that agents can execute concurrently without editing the same files.

## Start here

1. Read [`../../product.md`](../../product.md) for product intent and constraints.
2. Read [`progress.md`](progress.md) for current status, dependencies, and assignment rules.
3. Claim exactly one task ID in `progress.md` before starting. The coordinator is the only writer of that tracker.
4. Read that task's brief and write only to its designated output file. Do not edit another task's brief/output, `progress.md`, or `product.md` unless the coordinator explicitly reassigns ownership.
5. When done, report the output path and a short summary to the coordinator. The coordinator reviews it and updates `progress.md`.

## Parallel batch: discovery and contracts

These four tasks have disjoint scopes and output files and can start concurrently:

| ID | Task | Brief | Exclusive output |
| --- | --- | --- | --- |
| D1 | Validate MyGo integration and target platforms | [D1](D1-mygo-integration.md) | [`../research/mygo-integration.md`](../research/mygo-integration.md) |
| D2 | Propose idiomatic Go route-definition API | [D2](D2-route-api.md) | [`../research/route-api.md`](../research/route-api.md) |
| D3 | Specify route matching and URL semantics | [D3](D3-url-semantics.md) | [`../research/url-semantics.md`](../research/url-semantics.md) |
| D4 | Specify loader and navigation lifecycle semantics | [D4](D4-navigation-loaders.md) | [`../research/navigation-loaders.md`](../research/navigation-loaders.md) |

Each researcher owns only their listed output. Research outputs are proposals until the coordinator synthesizes decisions; do not change implementation contracts or start coding from assumptions.

## Implementation phase (complete for this batch)

D1–D4 were reviewed and the coordinator published [`../architecture.md`](../architecture.md). The gate decisions are settled: native Go UI only, and `ui.Router` owns physical history. The three briefs below are `Ready`, split by stable boundary with disjoint file ownership:

| ID | Task | Brief |
| --- | --- | --- |
| I1 | URL and matcher core | [I1](I1-url-core.md) |
| I2 | Route tree, router and transition/loader engine | [I2](I2-transition-engine.md) |
| I3 | MyGo adapter and integration spike | [I3](I3-mygo-adapter.md) |

Claim one ID in `progress.md` (coordinator-maintained) before starting. I2 and I3 code against the exported contracts written in I1's and I2's briefs; do not edit another task's files to resolve a mismatch — report it instead.

All three were executed and accepted: `go test ./...`, `go test -race ./...`, and `go vet ./...` pass, and `go run ./spike` passes 20/20 native-UI checks. G-13 is resolved positively (root and pathless `/{rest...}` layouts retain state). The `Match` name collision was resolved as `MatchState` in the architecture and I2 brief.
