# MyGo Router — Product Specification

## Summary

MyGo Router is a routing library for applications built with MyGo, a Go UI framework. It aims to bring the core strengths of TanStack Router to Go: a route tree, nested layouts, type-conscious URL state, data-loading hooks, and predictable navigation, without copying React-specific APIs or relying on runtime reflection as the primary programming model.

The router should make routes explicit, keep URL state canonical, and give application code clear extension points for rendering and navigation in the host environment (browser, server, or both).

> **Integration assumption:** The exact MyGo component, rendering, and lifecycle APIs have not yet been confirmed in this repository. The router core must therefore remain independent of MyGo and expose a small adapter layer to connect route matches and navigation events to MyGo.

## Problem

Applications need more than a path-to-view switch once they grow. They need to express shared layouts, parse and validate URL state, load data before rendering, handle missing routes and failures, and navigate without scattering path strings and parsing logic throughout the UI.

A Go router also has a distinct design constraint: Go does not provide TypeScript-style inference across a generated route tree. The product must provide strong, practical compile-time checks where possible, and clearly identify what is checked at runtime or through code generation.

## Product goals

1. **Make route structure explicit.** Support a hierarchical route tree with parent layouts, index routes, and nested child routes.
2. **Make URLs dependable.** Parse path parameters and query parameters at route boundaries, validate them, and provide consistent encoding and decoding.
3. **Keep core logic framework-independent.** Route matching, URL parsing, loading, and navigation state must be testable without rendering MyGo UI.
4. **Integrate cleanly with MyGo.** Provide an adapter for rendering matched routes and connecting links/navigation to the framework’s lifecycle and event model.
5. **Support progressively richer applications.** Start with a small useful API and leave room for code generation, preloading, server rendering, and history strategies.
6. **Be idiomatic Go.** Prefer explicit structs, interfaces, errors, and ordinary functions over hidden global state or reflection-heavy conventions.

## Non-goals

- Recreating TanStack Router’s React API or every feature in its ecosystem.
- Providing a general-purpose UI framework or replacing MyGo’s rendering system.
- Requiring file-based routing. It may be offered later as an optional generator/convention.
- Promising compile-time inference for arbitrary route trees without generated code.
- Bundling an application data cache or prescribing a particular API client.
- Hiding browser/server differences behind behavior that cannot be tested or explained.

## Target users

- Go developers building interactive applications with MyGo.
- Teams that need nested pages and layouts without hand-maintaining route switches.
- Developers who want URL state and navigation to be explicit, testable, and shareable.

## Core concepts

### Router

Owns the route tree, current location, matching, navigation, and configured history or location adapter. It coordinates transitions but does not own application UI state unrelated to routing.

### Route

A node in the route tree. A route may define:

- A stable route ID.
- A path segment or index/pathless behavior.
- Parent and child relationships.
- A view or render callback supplied by the MyGo adapter.
- Parameter and search parsing/validation.
- A loader, optional pre-navigation hook, and error/not-found handling.

### Match

The result of matching a location against the route tree. It contains the matched route chain, decoded path parameters, validated search state, and loader results/status for each route.

### Location

A normalized URL representation: pathname, query/search values, and fragment. The same parsing and serialization rules should be used by links, navigation calls, and direct URL entry.

### MyGo adapter

Connects the framework’s UI and lifecycle to the framework-independent router core. It renders the active match chain, supplies route context to views, and exposes navigation components or helpers using MyGo’s actual APIs.

## MVP scope

The first usable release should include:

### Route definitions and matching

- Declarative, code-based route tree.
- Static segments, named path parameters, and catch-all/not-found matching.
- Nested routes and shared layouts.
- Index routes and pathless layout routes.
- Stable route IDs and deterministic precedence rules.
- Clear errors for invalid or ambiguous route definitions.

### URL state

- Path parameter decoding and encoding.
- Query/search parameter parsing and serialization.
- Per-route validation hooks that return typed application values or actionable errors.
- Support for defaults and unknown query keys; exact preservation/stripping policy must be configurable or consistently documented.
- Safe handling of malformed percent-encoding and duplicate query keys.

### Navigation

- Programmatic navigation to a location or named route.
- Link/navigation helper compatible with MyGo.
- Back/forward integration through a pluggable history interface.
- Redirects from route hooks/loaders.
- Pending navigation state and cancellation of superseded transitions where supported.
- Scroll behavior left configurable; default browser behavior should not be unexpectedly overridden.

### Data loading and errors

- Route loaders run for the matched route chain.
- Independent loaders may run concurrently when dependencies permit.
- Loader input includes the location, validated parameters/search state, parent route data, and caller-provided context.
- Route-level loading and error states exposed to the UI adapter.
- Not-found handling distinct from ordinary loader failures.
- Cancellation/deadline propagation using Go `context.Context`.

### Testing and diagnostics

- Matcher and URL behavior testable without a browser or MyGo runtime.
- A test history/location implementation for navigation tests.
- Error messages include route IDs and the invalid value or configuration involved, without leaking sensitive query data by default.

## Type-safety strategy

Go’s type system should be used honestly rather than advertised as automatic route-tree inference.

- Route definitions should allow typed parameter/search parsers and typed loader results.
- Core matching returns explicit match data; unsafe assertions should not be required for common use.
- Named-route helpers should accept structured parameter/search inputs when generated or explicitly declared.
- If code generation is introduced, it should produce ordinary Go source with stable, reviewable APIs and compile-time checks for route IDs, parameter shapes, and navigation inputs.
- Without generation, the API must document which checks occur at registration time, navigation time, and request/match time.

Code generation is a follow-up candidate, not a prerequisite for the first matcher and router prototype.

## Proposed developer experience

The following is illustrative, not a committed API. It must be reconciled with MyGo conventions and Go ergonomics before implementation:

```go
routes := router.RouteTree{
    router.Root("root", renderApp,
        router.Index("home", renderHome),
        router.Path("projects", renderProjects,
            router.Param("projectID", "{projectID}", renderProject),
        ),
    ),
}

r, err := router.New(routes, router.WithHistory(history))
if err != nil {
    return err
}
```

A route can attach parsers and loading behavior explicitly:

```go
projectRoute := router.Path("project", "/projects/{projectID}", renderProject,
    router.WithParams(parseProjectID),
    router.WithLoader(loadProject),
)
```

The real API should avoid ambiguous overloads and make parent/child path semantics obvious. It should also fit MyGo’s actual component and event patterns instead of forcing React-like hooks onto Go.

## Functional requirements

| ID | Requirement | Priority |
| --- | --- | --- |
| FR-1 | Match a normalized location to a deterministic route chain | Must |
| FR-2 | Extract and decode named path parameters | Must |
| FR-3 | Support nested layouts, index routes, and pathless routes | Must |
| FR-4 | Parse and validate query/search state at a route boundary | Must |
| FR-5 | Navigate programmatically and update the configured history | Must |
| FR-6 | Integrate browser back/forward changes through the history interface | Must for browser adapter |
| FR-7 | Execute loaders with context cancellation and expose results to views | Must |
| FR-8 | Represent pending, not-found, redirect, and error outcomes distinctly | Must |
| FR-9 | Provide a MyGo adapter for matched-view rendering and navigation | Must for first MyGo-integrated release |
| FR-10 | Support intent-based preloading and configurable stale behavior | Should, after MVP |
| FR-11 | Provide optional route-definition/code generation | Could, after validating API ergonomics |
| FR-12 | Support server-side request matching and rendering integration | Could, subject to MyGo capabilities |

## Quality attributes

- **Correctness:** Matching and URL round-tripping are deterministic and covered by table-driven tests.
- **Predictability:** Route precedence, load order, redirect behavior, and state transitions are specified.
- **Performance:** Matching should scale with route count without requiring reflection on every navigation. Establish benchmarks before optimizing.
- **Accessibility:** The MyGo link adapter must preserve native link semantics and keyboard behavior where the host supports them.
- **Security:** Treat all URL input as untrusted. Validate before loaders consume it; avoid logging secrets from query strings.
- **Portability:** Keep routing core independent from browser-only APIs; inject history, location, and rendering integrations.

## Architecture boundaries

1. **Core package:** route definitions, matcher, URL codecs, transition state, loader orchestration, and typed errors.
2. **History/location interface:** current location, push/replace, subscriptions, and back/forward events. Browser and in-memory implementations can be separate packages.
3. **MyGo integration:** view rendering, route context propagation, links, pending/error/not-found presentation. This layer depends on the confirmed MyGo API; the core must not.
4. **Optional tooling:** route generator or file-route discovery, kept out of core runtime dependencies.

The exact package names and module layout are implementation decisions for the repository, not fixed by this product spec.

## Key user journeys

### Open a deep link

1. The host supplies the initial location.
2. The router matches it and parses/validates route parameters and search state.
3. Matched loaders run with cancellation context.
4. The adapter renders the nested route chain, or the appropriate pending/error/not-found UI.

### Navigate between routes

1. The application creates a link or requests navigation by route/location.
2. The router resolves and validates the destination before committing it.
3. Hooks/loaders run; redirects are resolved with bounded loop protection.
4. On success, history and active match update together; on failure, the prior committed location remains usable.

### Handle an invalid URL

1. Malformed path or search values produce structured parse/validation errors.
2. The router exposes the error to the relevant route boundary or not-found handler.
3. The error can be rendered or logged without a panic or partial route state.

## Success measures

- A small MyGo application can define nested pages and layouts without a hand-written path switch.
- Deep links, refreshes, and back/forward navigation reach the expected view in the browser adapter.
- Path and query parsing/serialization pass round-trip and malformed-input tests.
- Loader cancellation, redirects, failures, and not-found cases have deterministic tests.
- The core can be tested without importing MyGo or requiring a browser.
- A developer can navigate to common destinations without scattering raw URL construction and unchecked type assertions.

## Risks and open questions

1. **MyGo API and runtime model:** Confirm whether MyGo has components, lifecycle callbacks, browser bindings, or server rendering, and design the adapter around those actual capabilities.
2. **Target platform:** Is the first target browser-only, server-rendered, native, or multiple platforms? This determines history and location implementations.
3. **Typed route API:** Decide whether MVP uses explicit typed parsers only, or whether generated named-route helpers are required for adoption.
4. **Loader semantics:** Specify parent/child ordering, parallelism, revalidation, caching, and cancellation before locking the API.
5. **Search semantics:** Decide how repeated keys, empty values, defaults, and unknown keys are represented and serialized.
6. **Scope of file routing:** Validate demand before introducing a generator or filesystem convention.

## Release plan

### Phase 0 — API and platform validation

- Inspect MyGo documentation/source and build a minimal adapter spike.
- Confirm supported target platforms and lifecycle/navigation integration.
- Prototype the route tree and parameter parser API with a small sample application.

### Phase 1 — Core router

- Implement deterministic matching, route tree validation, location normalization, path parameters, and in-memory history.
- Add focused unit tests and benchmarks.

### Phase 2 — MyGo MVP

- Add browser/history integration appropriate to MyGo.
- Add nested rendering, links/navigation, loaders, redirects, error and not-found handling.
- Document a complete minimal application.

### Phase 3 — Adoption improvements

- Add preloading/revalidation based on user needs.
- Evaluate code generation for typed route references.
- Evaluate file-based route tooling and server rendering based on MyGo capabilities.

## MVP acceptance criteria

The MVP is ready when:

- A sample MyGo app can declare a root layout, index page, parameterized nested route, and not-found view.
- Direct URL entry and browser back/forward work in the supported browser setup.
- A route can validate path and query input before its loader runs.
- Loaders receive cancellation context and expose pending, success, redirect, and error outcomes.
- Route matching, URL codecs, and transition behavior have automated tests independent of the UI runtime.
- The public API clearly distinguishes compile-time guarantees from runtime validation.
- Documentation identifies platform requirements and demonstrates adding a route and navigating to it.
