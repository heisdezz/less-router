# D1 — Validate MyGo integration and target platforms

**Status:** Ready  
**Can run in parallel with:** D2, D3, D4  
**Exclusive output:** [`../research/mygo-integration.md`](../research/mygo-integration.md)

## Goal

Resolve the product spec's open questions about the actual MyGo framework surface and recommend a realistic first integration target. Do not design the router core API or implement an adapter.

## Scope

- Identify the exact MyGo project/version/module relevant to this repository. Use available project references or authoritative upstream documentation/source; state what you were able to verify.
- Determine supported targets (browser/WASM, server, native, etc.) and the UI/component, event, lifecycle, and rendering model relevant to routing.
- Determine how navigation links, browser history/location, and deep links could integrate, if supported.
- Identify framework constraints that affect an adapter and list unresolved questions.
- Recommend the smallest demonstrable integration spike and acceptance checks.

## Out of scope

- Choosing route tree syntax, URL matching rules, or loader semantics (D2–D4 own those proposals).
- Editing `product.md`, task tracker, source code, or another task's output.
- Treating an unverified framework capability as fact.

## Deliverable

Create only `docs/research/mygo-integration.md`. Include sources/links and verification dates where possible, facts versus assumptions, a recommended MVP target, adapter boundary implications, and open questions. If MyGo cannot be identified confidently, document the ambiguity and the evidence needed rather than guessing.
