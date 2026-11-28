# D3 — Specify route matching and URL semantics

**Status:** Ready  
**Can run in parallel with:** D1, D2, D4  
**Exclusive output:** [`../research/url-semantics.md`](../research/url-semantics.md)

## Goal

Define deterministic, testable semantics for route matching and URL/path/query handling from the MVP requirements in `product.md`. Produce rules and examples, not an API proposal or implementation.

## Scope

- Define route matching behavior for static segments, named parameters, catch-alls, index routes, pathless layouts, and not-found routes.
- Recommend conflict/precedence and invalid-route rules, including duplicate IDs or ambiguous sibling patterns.
- Specify pathname normalization, percent-decoding/encoding, trailing slash and case behavior.
- Specify query semantics: duplicate keys, empty values, defaults, unknown keys, malformed input, and stable serialization.
- Provide a compact test matrix covering matching, round trips, and malformed URLs.

## Out of scope

- Designing Go route declaration syntax (D2 owns that).
- Navigation/history lifecycle or loader behavior (D4 owns those).
- MyGo integration details (D1 owns those).
- Implementing matcher/codecs or editing shared files.

## Deliverable

Create only `docs/research/url-semantics.md`. State each recommended rule explicitly, give representative examples and test cases, flag decisions with product impact, and distinguish recommendation from settled project decision.
