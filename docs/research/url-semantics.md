# Route matching and URL semantics

**Task:** D3 · **Status:** proposal for review, no rule is settled
**Owner of this file:** D3 only. `product.md`, `docs/tasks/*`, source code, and other research files are untouched.
**Depends on:** `product.md` MVP sections *Route definitions and matching* and *URL state* (FR-1 … FR-4, FR-8).
**Explicitly out of scope:** Go route-declaration syntax (D2), navigation/history lifecycle and loader behavior (D4), MyGo integration (D1). This document never specifies an exported Go API.

---

## 0. How to read this document

### 0.1 Rule status

Every rule carries exactly one status:

| Tag | Meaning |
| --- | --- |
| `[REC]` | **Recommended.** Follows from a constraint (stdlib behavior, RFC 3986, determinism, or an existing product requirement). Low controversy; implement unless someone objects. |
| `[PD-n]` | **Project decision.** A product-visible choice with no technically forced answer. All `PD-n` entries are collected in §G and must be settled by the coordinator. Until settled, the recommendation in the rule text is the provisional default. |

Nothing here is a settled project decision. Where the product spec already commits (`product.md`), the rule cites it; that still does not make the *mechanism* settled.

### 0.2 Notation

Patterns are written in `{name}` / `{name...}` form **for readability only**. D2 owns the concrete declaration spelling and may choose `:name`, `<name>`, struct fields, or anything else. All semantics below are notation-independent.

Segment kinds:

| Symbol | Kind | Consumes path segments |
| --- | --- | --- |
| `S` | static segment | exactly 1, by equality |
| `P(n)` | named parameter `n` | exactly 1, any non-empty value |
| `C(n)` | catch-all parameter `n` | 0..∞ remaining |
| `I` | index route | 0, only at exact end |
| `L` | pathless layout | 0, at any depth |
| `NF` | not-found route | never matched by pattern |

A **match result** (the object tests assert on) contains:

1. `chain`: ordered list of matched route IDs, outermost first, including `L` nodes.
2. `params`: decoded path parameters, `map[string]string`, including catch-all values.
3. `search`: decoded query model (§D).
4. `fragment`: opaque string, `""` if absent.
5. `canonical`: the canonical URL string produced by R38 + R52.

A **match error** (as opposed to no match) carries a stable code from §0.3. Codes are for tests and diagnostics; exact message text is free.

### 0.3 Error codes used by the test matrix

| Code | Raised when |
| --- | --- |
| `E_PATH_NOT_ABSOLUTE` | pathname is empty or does not start with `/` |
| `E_BAD_ESCAPE` | malformed percent-encoding in path or query |
| `E_BAD_UTF8` | decoded segment or query value is not valid UTF-8 |
| `E_CONTROL_CHAR` | decoded segment contains NUL or another C0/C1 control |
| `E_SEMICOLON` | query contains `;` as a separator |
| `E_DUP_ID` | two routes share an ID |
| `E_DUP_PATTERN` | two sibling routes have equal match shape |
| `E_BAD_PATTERN` | illegal character, empty segment, or empty param name in a pattern |
| `E_DUP_PARAM` | one pattern binds the same param name twice |
| `E_CATCHALL_NOT_TERMINAL` | catch-all is not the last segment |
| `E_MULTI_INDEX` | two index routes under one parent |
| `E_MULTI_CATCHALL` | two catch-alls under one parent |

---

## A. Route pattern model

### R1 — A pattern is an ordered, absolute segment list `[REC]`

A pattern is a sequence of zero or more segments that is anchored at the root and must be fully consumed by the input pathname. A pattern carries **no** scheme, authority/host, query, or fragment. A pattern string that contains `://`, a leading `//`, `?`, or `#` is invalid (`E_BAD_PATTERN`).

The empty pattern and `/` are the same pattern (the root). `//` and `/a//b` are invalid patterns, not "empty segment" patterns.

*Why:* the router matches pathnames only. Host and origin are the history adapter's concern (D4); accepting them here would create two sources of truth and drag IDNA/port normalization into the matcher.

### R2 — Five segment kinds, no others `[REC]`

Only `S`, `P`, `C`, `I`, `L` exist (plus the terminal `NF` node). There are no optional segments, no inline regex, no alternation, and no partial-segment params (`/v{major}.{minor}` is out of MVP). Everything expressible only by regex is expressed by a param plus a per-route validator (already required by `product.md` URL state).

*Why:* a small closed grammar makes precedence total and match cost predictable. Inline regex would make "more specific" undecidable without heuristics.

### R3 — Legal characters in a pattern's static segment `[PD-14]`

Patterns are written in **decoded, literal form** (the developer writes `/café/{id}`, never `/caf%C3%A9/{id}`). A static segment may contain any Unicode scalar value **except**:

- `/` (segment separator),
- `%` (forbidden outright, see R4),
- `{` and `}` (reserved for parameter syntax),
- `\` (see R37),
- C0/C1 control characters and DEL,
- and, provisionally, `?` and `#` (URL delimiters; see below).

A static segment must be non-empty.

Consequence to accept deliberately: a literal `?`, `#`, or `{` cannot appear in a static segment in MVP. If an application needs one, it uses `P(x)` plus a validator. `PD-14` decides whether to add an escape (`{{`, `%7B`) later; the recommendation is **do not** in MVP, because an escape mechanism must also be specified in the canonical serializer and the pattern parser.

*Why decoded form:* authors reason about routes as text, and a pattern containing `%2F` immediately raises the question "is that a separator or data?" — a question the pattern grammar should never have to answer.

### R4 — Percent-encoding is forbidden in patterns `[REC]`

A `%` in a pattern is an error (`E_BAD_PATTERN`), not a literal. A literal percent in a URL path is `%25`; allowing `%` in patterns would make `%25` and `%` both plausible spellings of the same route and break pattern equality checks used by R18.

### R5 — Static matching is exact, byte-for-byte, case-sensitive `[REC]`

A static segment matches iff its UTF-8 bytes equal the decoded input segment's bytes. No case folding, no Unicode normalization (R34), no trimming, no locale collation.

*Why:* RFC 3986 §6.2.2.1 makes path case-sensitive; case-insensitive paths create duplicate-content routes and make canonicalization ambiguous. Go's `net/http` ServeMux is likewise case-sensitive.

### R6 — A named parameter matches exactly one non-empty segment `[REC]`

`P(n)` matches one segment with `len(value) > 0` after decoding. It never matches zero segments and never spans `/`. Its decoded value is stored under `n`.

A parameter name must be non-empty and unique within its pattern (`E_DUP_PARAM`). Recommended charset: `[A-Za-z_][A-Za-z0-9_]*`, because the name becomes a map key and often a struct field or query-like selector. D2 may widen this; the semantic requirement is only "non-empty, unique, stable identifier".

### R7 — A catch-all matches zero or more remaining segments and must be terminal `[REC]`

`C(n)` is legal only as the final segment (`E_CATCHALL_NOT_TERMINAL`), and at most one per pattern. It matches the entire remaining suffix, including zero segments.

- `params[n]` is the decoded remainder joined with `/`, **without** a leading or trailing slash.
- Zero remaining segments yields `params[n] == ""`; the key is present.
- Because `/` is structural in the value, a `%2F` inside a catch-all segment is indistinguishable from a separator after decoding. See R62 (`PD-10`).

### R8 — An index route matches only at the exact end of its parent `[REC]`

`I` contributes no segment and matches iff the parent pattern has been fully consumed **and** no input segments remain. At most one index per parent (`E_MULTI_INDEX`).

An index route is not a synonym for "default child": it never matches when segments remain, so `/a` index does not match `/a/b`.

### R9 — A pathless layout contributes no segment and matches at any depth `[REC]`

`L` has zero segments, always participates in the chain when its parent matches, and imposes no end-of-path condition. Its purpose is shared layout/loader composition; it must have at least one child, otherwise it can never produce a complete match and is an `E_BAD_PATTERN` definition error.

Crisp distinction to test: `I` matches only at exact end; `L` matches only as an intermediate node that is followed by a matching descendant.

### R10 — Root and not-found are tree nodes, not patterns `[REC]`

- The root node's pattern is `/` (zero segments). It matches only the empty pathname remainder, i.e. it needs an `I` child (or a catch-all) to produce a leaf match for `/`.
- `NF` is a fallback node selected by §E. It is never reached by segment matching and may exist at any parent.
- If the tree declares no `NF` at all, the router synthesizes a default not-found outcome so that matching is **total** (every input yields a match, a not-found, or an error — never "no result").

### R11 — Matching is a single deterministic descent `[REC]`

```
match(node, segs, i, chain):
    if node is NF: never selected here
    append node to chain
    if i == len(segs):
        if node has index child: return match(index, segs, i, chain)
        if node has catch-all child: return match(catchall, segs, i, chain)   # R15
        if node has no children and node is a leaf: return success
        return no-match-at-this-node
    for child in children_sorted_by_precedence(node):      # R13–R15
        if child matches segs[i] under its kind:
            r = match(child, segs, i+consumed, chain)
            if r is success: return r
    return no-match-at-this-node
```

Requirements this encodes:

- Children are tried in the total order of §B, so the first success is the answer. No backtracking beyond the recursive step, no "best of all matches" scoring.
- Backtracking exists only where a deeper subtree fails; it can never produce two different successful matches because R16 forbids equal-specificity siblings.
- Cost is `O(depth × siblings)` per navigation with no reflection and no allocation per candidate pattern. Benchmarks come later (`product.md` quality attributes), but the shape is fixed now.

### R12 — Matching is all-or-nothing; no partial or fuzzy matches `[REC]`

If the full pathname is not consumed by a complete chain ending in a leaf (`S`/`P`/`C`/`I`), the result is not-found (R56). The router never renders the deepest prefix that happened to match. This is distinct from TanStack's fuzzy `notFoundMode`; MVP is strict.

*Why:* partial rendering makes "which layout is visible" depend on how far matching got, which is hard to test and easy to get wrong with loaders (D4).

---

## B. Precedence and route-tree validity

### R13 — Sibling order is by segment specificity, leftmost segment first `[REC]`

Assign specificity to the kinds that consume segments: `S = 3`, `P = 2`, `C = 1`. `I` and `L` consume nothing, so they never appear at a position and are ordered only by R15.

Compare two sibling patterns position by position. At the **first position where their kinds differ**, the higher specificity wins. This yields a strict total order for siblings that differ in kind.

Consequences (all must be tested, all are common bug sources):

- `/a/b` beats `/a/{x}` beats `/a/{rest...}` for input `/a/b`.
- `/{x}/b` vs `/a/{y}` for input `/a/b`: **`/a/{y}` wins**, because position 1 is `S` vs `P`. Static-ness earlier in the path dominates. This matches Go 1.22 `ServeMux` ("most specific pattern wins") and every mainstream router; users still expect the opposite often enough to warrant a doc example.
- `/a/{x}` beats `/a/{x...}` for exactly one segment; the catch-all still handles 0 and ≥2.

### R14 — A shorter pattern is not automatically less specific `[REC]`

When one pattern is a prefix of another, they do not compete for the same input except at the exact-end boundary, which R15 resolves. `/a` (leaf) and `/a/{x}` both exist: `/a` matches only `/a`, `/a/{x}` matches `/a/z`. No ordering decision is needed, and neither shadows the other.

The only true prefix collision is a pattern and a longer pattern that can match the same input, which is possible only via catch-all or index; both are handled by R15.

### R15 — Index outranks catch-all at exact end; a pathless layout never outranks a leaf `[REC]`

At a node where the input is exhausted:

1. an `I` child wins over a `C` child (`I` is an exact-end match; `C` also matches zero segments);
2. an `L` child is only viable if it leads to a leaf that matches; if it does not, it is skipped and the node's `I`/`C`/leaf outcome applies.

So with `/docs/{p...}` and an index at `/docs`: input `/docs` → index, input `/docs/a` → catch-all with `p="a"`.

### R16 — Equal-specificity siblings are an invalid tree `[REC]`

Two sibling patterns with the **same kind sequence** are ambiguous regardless of their static text or parameter names, because the kind sequence alone decides which inputs they can match. Therefore:

- `/{a}` and `/{b}` → `E_DUP_PATTERN`
- `/a/{x}` and `/a/{y}` → `E_DUP_PATTERN`
- `/{a...}` and `/{b...}` → `E_DUP_PATTERN`
- `/a` declared twice → `E_DUP_PATTERN`

Parameter names do not disambiguate, and the tree must not rely on declaration order to break ties. Rejecting is the only way to keep R11 free of "first declared wins" semantics, which would make behavior depend on source order and break route-tree reuse.

### R17 — Route IDs are unique and never used for matching `[REC]`

An ID must be non-empty and unique across the whole tree (`E_DUP_ID`), case-sensitive, and free of control characters. IDs are identity and diagnostics only: no pattern may be derived from an ID, and no match may depend on ID text. This keeps D2 free to choose any ID convention.

### R18 — Duplicate sibling patterns are rejected, not merged `[REC]`

If two siblings resolve to the same match shape (R16), registration fails. The router does not merge children, does not keep the first, and does not keep the last. Merging would silently change which loaders/views run (`product.md` FR-7), and last-wins would make route-tree edits order-dependent.

### R19 — Structural validity checklist `[REC]`

A tree is invalid if any of these hold; each maps to a code from §0.3:

1. duplicate route ID (`E_DUP_ID`);
2. duplicate sibling match shape (`E_DUP_PATTERN`);
3. illegal pattern character, empty segment, `//`, or `?`/`#`/`%` in a pattern (`E_BAD_PATTERN`);
4. empty parameter name (`E_BAD_PATTERN`);
5. same parameter name twice in one pattern, including a param and a catch-all (`E_DUP_PARAM`);
6. catch-all not last (`E_CATCHALL_NOT_TERMINAL`);
7. two catch-alls under one parent (`E_MULTI_CATCHALL`);
8. two indexes under one parent (`E_MULTI_INDEX`);
9. pathless layout with no children (`E_BAD_PATTERN`);
10. a route declared as both index and pathless (ambiguous kind).

### R20 — Reject at registration; matching is total `[REC]`

All of R19 is statically detectable from the tree alone. The recommendation is therefore: **validate the whole tree once, return an error, and never produce an ambiguous match at runtime.** The constructor (`New` in the illustrative API) fails; matching has no "ambiguous" outcome at all.

This is the same posture as Go's `ServeMux`, which panics at `Handle` time on conflicting patterns rather than picking one at request time, and it satisfies `product.md` "Clear errors for invalid or ambiguous route definitions."

### R21 — Any post-construction mutation must revalidate `[REC]`

If the API ever permits adding/removing routes after construction, the same validation runs on mutation and the mutation is rejected atomically (no partial tree). Recommendation: make the tree immutable after construction for MVP; dynamic trees are a separate feature with their own concurrency story.

### R22 — Registration errors must identify the offending routes `[REC]`

Each error names the conflicting route IDs and the structural path (e.g. "siblings at `/a` have equal match shape: `r1 = /a/{x}`, `r2 = /a/{y}`"). `product.md` requires errors to include route IDs and the invalid configuration without leaking query data; this rule extends that to construction.

---

## C. Pathname normalization

### R23 — Normalization is one pure function with a fixed pipeline order `[REC]`

Every entry point — initial location, link, programmatic navigation, server request — runs the same function. No caller may pre-normalize and no caller may skip a step. Order matters and is part of the contract:

```
1. reject control characters in the raw string                     (R33)
2. split fragment at the first '#'   (raw, before decoding)        (R51)
3. split query at the first '?'      (raw, before decoding)        (R24)
4. require non-empty, '/'-prefixed pathname                        (R25)
5. split pathname on '/' into RAW (still encoded) segments         (R29)
6. percent-decode each segment                                     (R29–R31)
7. drop empty segments (collapse repeated '/')                     (R27)
8. resolve '.' and '..' segments                                   (R28)
9. record trailing-slash flag, then discard it for matching        (R26)
10. validate UTF-8 and control characters on decoded segments      (R32–R33)
11. emit canonical pathname                                        (R38)
```

Steps 5–6 in that order are non-negotiable: see R29. Steps 7–8 in that order are also load-bearing: resolving dots before dropping empties would make `..` consume an empty segment, so `/a//../b` would become `/a/b` instead of `/b`. Dropping empties first matches `path.Clean("/a//../b") == "/b"`.

### R24 — Split fragment and query on the raw string, before decoding `[REC]`

`#` and `?` are delimiters only when literal. `%23` and `%3F` are data. Splitting after decoding would corrupt any value containing an encoded delimiter.

Go surprise: `url.ParseQuery("a=1#frag")` returns `a = "1#frag"` — `ParseQuery` does not know about fragments. `url.Parse` does split them, but only if you give it the whole URL. The router must split first and hand only the query text to the query parser.

### R25 — The pathname must be absolute; empty or relative input is an error `[PD-13]`

`E_PATH_NOT_ABSOLUTE` for `""`, `"a/b"`, `"./a"`, `"a"`.

Recommendation: do **not** silently prepend `/`. A relative pathname reaching the matcher is a caller bug (or an unresolved link), and coercing it hides the bug while producing a plausible-looking route. Resolution of relative references belongs to the navigation layer (D4), which can use `(*url.URL).ResolveReference` — note it correctly removes dot segments and correctly treats `//host/x` as a network-path reference, both of which hand-rolled concatenation gets wrong.

If D4 wants lenient navigation input, it resolves first and then calls this codec with an absolute path.

### R26 — Trailing slash: match leniently, serialize canonically without it `[PD-1]`

Recommended default:

- `/a` and `/a/` match the same route; the trailing slash is recorded but does not affect matching.
- The canonical form drops it: `/a/` canonicalizes to `/a`.
- The root is `/` and never `""`.

Alternative (strict): `/a/` is a distinct resource and 404s unless a route declares it. This is RFC-faithful but hostile in a client-side router where users type and paste URLs.

Precedent: Go's `ServeMux` is strict — it answers `307` from `/a` to `/a/` for a subtree pattern — but it **auto-corrects** rather than 404s. Lenient matching plus canonical serialization is the client-side analogue of that auto-correction. D4 decides *when* the canonical form is written back to history (replace vs leave alone); this document only defines the canonical string.

Product impact: strictness changes which URLs are shareable and whether `/a/` and `/a` can diverge in analytics.

### R27 — Empty segments collapse; repeated slashes are not significant `[PD-2]`

`//a//b/` normalizes to `/a/b` for matching, and canonicalizes to `/a/b`.

Precedent: `path.Clean("/a//b") == "/a/b"`, and `ServeMux` redirects `/a//b` to `/a/b`.

Why not reject: a double slash almost always comes from string concatenation (`base + "/" + path`) or a stray link, and 404ing it turns a cosmetic bug into a broken page. Why flag it: collapsing *does* merge two URLs that a strict server would treat as distinct, and it can mask an injection where an attacker controls one side of a concatenation. `PD-2` should confirm collapse-and-canonicalize rather than reject.

### R28 — Dot segments are resolved on decoded segments; `..` clamps at root `[PD-3]`

After decoding, a segment equal to `.` is dropped and a segment equal to `..` removes the previous segment. At the root, `..` is a no-op (clamping, not an error): `/..` → `/`, `/a/../..` → `/`.

Because decoding happens first, **percent-encoded dots are resolved too**: `/a/%2e%2e/b` → `/b`, `/a/.%2e/b` → `/b`. This matches browser behavior: the WHATWG URL parser treats `%2e` as a dot for dot-segment removal, so a browser will already have collapsed these before the router ever sees them. Diverging here would make the router's view of a URL differ from the address bar's.

Empty segments are dropped *before* dot resolution (R23 steps 7–8), so `..` never pops a phantom empty segment: `/a//../b` → `/b`, matching `path.Clean`.

Two consequences to state explicitly:

1. A path parameter can never receive `.` or `..` as a value; those inputs are consumed by normalization. This is desirable (no traversal semantics leak into params) but must be documented, because `P(n)` "matches any non-empty segment" is not literally true.
2. Normalizing on the *decoded* segment list is safe only because decoding is per-segment (R29); normalizing a joined decoded string would reintroduce the `%2F` bug.

`PD-3` alternative: reject `..` outright as a security posture. Recommendation is resolve-and-clamp, matching browsers; rejecting creates 404s on URLs the browser considers valid.

### R29 — Decode per segment after splitting on raw `/`; `%2F` is data, never a separator `[REC]`

This is the most important rule in this section and the one most implementations get wrong.

`net/url` will betray you here:

```
url.Parse("/a%2Fb/c").Path        == "/a/b/c"     // %2F silently became '/'
url.Parse("/a%2Fb/c").RawPath     == "/a%2Fb/c"
url.Parse("/a%2Fb/c").EscapedPath() == "/a%2Fb/c"
```

So splitting `u.Path` on `/` yields three segments where the URL has two, and `P(name)` would match `a` instead of `a/b`. The rule:

1. Take the raw (escaped) pathname.
2. Split on literal `/` bytes.
3. Percent-decode each resulting segment independently.
4. Never decode before splitting, and never re-split after decoding.

Result: `/files/a%2Fb` has two segments, `files` and `a/b`; `P(name)` captures `name = "a/b"`; pattern `/files/a/b` does **not** match it.

*Why:* `%2F` is a legal way to encode a slash inside a segment (RFC 3986 §2.2 reserves `/` as a delimiter, so an encoder must escape it). Treating it as a separator makes the router disagree with the URL's own structure and creates a path-confusion class of bug.

### R30 — Decode all valid escapes; canonical output escapes everything but unreserved `[REC]`

Decoding is total: every `%XX` becomes its byte, whether the byte is reserved or unreserved. (`%41` → `A`, `%2F` → `/`, `%3F` → `?`.)

Re-encoding is deliberately stricter than Go's `url.PathEscape`. Canonical output escapes **every** byte except `A–Z a–z 0–9 - . _ ~`, using uppercase hex.

Go surprise: `url.PathEscape` leaves `$ & + - . : = @ _ ~` unescaped. That is legal but not canonical for our purposes, and it has two concrete hazards: a leading segment containing `:` can read as a scheme, and a literal `+` in a path is easily mistaken for a space by humans and by sloppy decoders. Using our own escaper for both path segments and query keys/values (R52) removes the asymmetry entirely.

Also note: `url.PathEscape` will happily escape invalid UTF-8 byte-by-byte (`"\xff\xfe"` → `"%FF%FE"`), which hides corruption. We reject invalid UTF-8 first (R32) rather than encoding it.

### R31 — Malformed percent-encoding is a hard error, never a literal `[REC]`

`%zz`, `%4`, `%` at end of input, `%%` → `E_BAD_ESCAPE`. The router does not pass `%zz` through as text and does not drop the segment.

Go constraint: `url.PathUnescape("%zz")` returns `("", error)`; `url.Parse("/%zz")` fails outright. So erroring is also the least surprising behavior relative to `net/url`. Treating malformed input as literal text would make `%zz` and `%25zz` two different-looking inputs that must then canonicalize to the same output — an ambiguity we refuse to create.

### R32 — Decoded segments must be valid UTF-8 `[REC]`

Invalid UTF-8 → `E_BAD_UTF8`. This is reachable both through escapes (`%FF`) and through literal invalid bytes in a Go string, which `url.Parse` accepts (`url.Parse("/a\xffb")` succeeds and `EscapedPath()` silently renders `%FF`). The check must be explicit; Go will not do it for you.

*Why:* the match result exposes Go `string`s and eventually renders them; silently carrying invalid UTF-8 produces mojibake in the UI and inconsistent equality (two byte strings that render the same). Rejecting keeps `params` values safe to log and compare.

### R33 — NUL and other control characters are rejected `[REC]`

After decoding and after the UTF-8 check (R32), reject any rune in `U+0000–U+001F`, `U+007F`, or `U+0080–U+009F` → `E_CONTROL_CHAR`. Checking runes, not bytes, matters: raw bytes `0x80–0x9F` are legal UTF-8 continuation bytes and must not be rejected. `%00` is the important case: NUL truncation is a classic confusion vector when a path value later reaches a C API, a filename, or a log line.

Go already rejects *literal* control characters (`url.Parse("/a\x00b")` → "invalid control character in URL"), so this rule closes the encoded hole. Note Go accepts a literal space in a path (`url.Parse("/a b")` succeeds); we accept it too and canonicalize it to `%20`.

### R34 — No Unicode normalization: NFC and NFD are different routes `[PD-12]`

Matching compares UTF-8 bytes. `/café` written as `U+00E9` and as `e` + `U+0301` are different byte strings, hence different routes.

Recommendation: **do not normalize**, for three reasons: it adds a Unicode table dependency to the core, it makes the matcher's output depend on input encoding rather than bytes (hard to explain), and it silently rewrites user data in params.

Flag: macOS filesystems and some IMEs produce NFD, and browsers generally preserve what was typed. So a user can paste a visually identical URL that 404s. Mitigation options for `PD-12`: (a) accept the sharp edge and document it, (b) normalize the *pattern* to NFC at registration only, so authors can't accidentally write NFD, while input stays byte-exact, (c) normalize both sides to NFC. Recommendation: (a) for MVP, revisit with real reports. Do not normalize only the input — that would make canonical output differ from canonical pattern text.

### R35 — `+` in a pathname is a literal plus `[REC]`

`/a+b` has segment `a+b`; it does not mean `a b`. Only query decoding maps `+` to space (R44). `url.Parse("/a+b").Path == "/a+b"` confirms the stdlib agrees.

This asymmetry is a frequent source of bugs in hand-written parsers that reuse one "unescape" function everywhere. Hence R52's single *escaper* (which always emits `%20`) and two *decoders* (path: no `+`; query: `+` → space).

### R36 — Paths and route IDs are case-sensitive `[REC]`

`/Users` and `/users` are different routes; `routeID` and `RouteID` are different IDs. No case folding anywhere. Percent-encoding hex digits are the one case-insensitive thing (R54).

Host/scheme case-insensitivity is out of scope: absolute URLs are rejected (R37), so the router never sees a host.

### R37 — Backslash is literal, and absolute URLs are rejected `[REC]`

`\` is an ordinary segment byte, not a separator: `/a\b` is one segment `a\b`. It cannot appear in a pattern (R3), so such a path simply fails to match — which is the desired outcome, because treating `\` as `/` is exactly the Windows-vs-URL confusion that creates path-traversal and route-confusion bugs.

A pathname containing a scheme (`http://…`) or a leading `//` (network-path reference) is rejected as `E_PATH_NOT_ABSOLUTE` / `E_BAD_PATTERN`. Go surprise worth citing: `url.Parse("//a//b")` sets `Host = "a"` and `Path = "//b"` — passing a raw pathname that starts with `//` into `url.Parse` silently reinterprets it as a host. Never hand a pathname to `url.Parse` as if it were a URL; use `url.ParseRequestURI` or split manually, and only after R27 normalization.

**Never use `path/filepath` for URL paths.** Its separator is OS-dependent (on Windows `\` is a separator and `Clean` will rewrite paths accordingly), and `filepath.Clean` is filesystem semantics, not URL semantics. `path` is acceptable for a quick `Clean` of an already-decoded, already-joined path, but even then it is the wrong tool: `path.Clean("") == "."` (surprising), it collapses `//` in ways that lose the leading-double-slash distinction, and it operates on a joined string, which reintroduces the `%2F` bug. Implement the segment-wise pipeline in R23 instead.

### R38 — Canonical pathname serialization `[REC]`

```
canonicalPath(segs) =
    "/"                                  if segs is empty
    "/" + join("/", escape(s) for s in segs)   otherwise
```

with `escape` from R30 and no trailing slash except for the root. Examples: `[] → "/"`, `["a"] → "/a"`, `["a b"] → "/a%20b"`, `["a/b"] → "/a%2Fb"`, `["café"] → "/caf%C3%A9"`.

`canonicalPath` must be idempotent: normalizing its own output returns the same segments and the same string.

### R39 — Path round-trip invariant `[REC]`

For every input that normalizes without error:

- **P1 (idempotence):** `normalize(canonicalPath(normalize(p))) == normalize(p)`.
- **P2 (byte stability):** `canonicalPath(normalize(canonicalPath(x))) == canonicalPath(x)` for any already-canonical `x`.
- **P3 (structure preservation):** segment count and decoded segment values are unchanged by canonicalization.

Tests must assert P1–P3 directly, not just spot-check strings.

---

## D. Query / search semantics

### R40 — Search is an ordered multimap of decoded string pairs `[REC]`

The parsed model is an ordered list of `(key, value)` pairs, with keys and values decoded. Order is the input order. The model is deliberately not `url.Values`, because `url.Values` is an unordered `map[string][]string` and loses the interleaving of different keys (`a=1&b=2&a=3`).

The model also does not carry "had `=`" or "had a value" flags by default; see R42.

### R41 — Duplicate keys become a list, in input order `[PD-4]`

`?tag=a&tag=b` → `tag = ["a", "b"]`, not `"b"`. Interleaving is preserved in the model (`a=1&b=2&a=3` → `a=[1,3]`, `b=[2]`).

Recommendation: list semantics. Last-wins silently discards data, which is unacceptable for filters, tags, and multi-selects — the most common reason to repeat a key. Go agrees: `url.ParseQuery` returns a slice and preserves order (`a=1&a=2&a=1` → `[1 2 1]`).

`PD-4` alternative: last-wins for single-valued routes, list for declared multi-valued ones. This adds a per-key mode and a new class of "why did my value disappear" bugs; recommendation is uniform list semantics, with the route validator deciding cardinality and returning an actionable error (already required by `product.md` URL state).

### R42 — `?a` and `?a=` are the same pair: empty value `[PD-5]`

Both parse to `key = "a"`, `value = ""`. Canonical output writes `a=`.

Go constraint: `url.ParseQuery("a")` and `url.ParseQuery("a=")` both yield `[""]` — the distinction is already lost by the stdlib, and `url.Values.Encode` writes `a=`. Preserving the distinction would require a custom parser and a custom encoder and would produce two canonical forms for the same semantic state.

`PD-5` alternative: preserve a `hasEquals` bit, so `?a` round-trips as `?a` and `?a=` as `?a=`. Only worth it if a downstream server distinguishes them (rare; some do for feature flags). Recommendation: unify.

### R43 — Empty keys are accepted `[PD-15]`

`?=v` parses to key `""`, value `"v"`, and canonicalizes to `=v`. RFC 3986 allows an empty key; `url.ParseQuery("=v")` returns `map["":["v"]]`.

Recommendation: accept and preserve, because rejecting turns an odd-but-harmless URL into a 404 and because some analytics vendors emit empty keys. `PD-15` alternative: reject with a structured error. Low impact either way; just be consistent between parse and serialize.

### R44 — `+` decodes to space in query; space encodes as `%20` `[PD-8]`

Decoding accepts both `+` and `%20` as a space. Encoding always emits `%20`; a literal `+` in a value encodes as `%2B`.

Go surprise: `url.Values.Encode()` uses `QueryEscape`, so a space becomes `+` (`q=a+b`). That is the opposite of the recommended canonical form. If the implementation uses `url.Values` anywhere, it must post-process or use its own encoder; otherwise two code paths produce two spellings of the same state and round-trip stability fails.

`PD-8` alternative: canonicalize spaces as `+` (shorter, matches Go's default). Recommendation is `%20`, because `+` is only special in `application/x-www-form-urlencoded` and is literal in paths — one canonical byte sequence that means the same thing in both components is worth more than two saved bytes.

### R45 — `;` is not a separator; its presence is an error `[PD-9]`

`?a=1;b=2` → `E_SEMICOLON`, whole query rejected.

Go constraint, and a nasty one: since Go 1.17, `url.ParseQuery` rejects `;` with `invalid semicolon separator in query` and returns an **empty** map. So any implementation that ignores the error silently drops the entire query. Note also that `;` remains legal inside a path segment (`url.Parse("/a;b=c")` keeps it), so this rule is query-only.

`PD-9` alternative: treat `;` as an ordinary data character (modern RFC 3986 reading) and require it to be encoded when it is data. That is more correct but diverges from the stdlib and from what most servers do. Recommendation: reject with a clear error, so legacy URLs fail loudly instead of silently changing meaning.

### R46 — Malformed query escapes are a hard error; never use the partial map `[REC]`

`?a=%zz` → `E_BAD_ESCAPE`, no match.

Critical Go behavior to cite: `url.ParseQuery("a=1&b=%zz&c=3")` returns `map[a:[1] c:[3]]` **and** an error. Code that does `v, _ := url.ParseQuery(...)` silently drops `b` and produces a partially-valid search state — exactly the "partial route state" that `product.md` forbids. The implementation must check the error and discard the whole result.

### R47 — A key with no `=` has an empty value `[REC]`

Covered by R42 mechanically, but stated separately because it interacts with R41: `?a&a=1` → `a = ["", "1"]`, order preserved. It is not an error and not a "flag".

### R48 — Defaults are not serialized `[PD-7]`

Each route may declare defaults per key. Rules:

1. A missing key means "use the default" at validation time.
2. A pair whose value **equals** its default is omitted from canonical output.
3. A key with multiple values is never omitted (a default cannot represent a list).
4. A key with no declared default is never omitted if present.

So with `page` defaulting to `1`: `?page=1` canonicalizes to no query; `?page=2` stays `page=2`; `?page=1&page=2` stays as-is.

Round-trip still holds because "absent" and "equal to default" are the same semantic state (R53). `PD-7` alternative: always serialize, so the URL shows explicit state (better for debugging and for sharing exact state, worse for readability and for URL length). Recommendation: omit, which is the common router default and keeps `/search?q=x` from growing `&page=1&sort=asc&view=list` on every link.

### R49 — Unknown keys are preserved by default; policy is configurable `[PD-6]`

Three policies, selectable per router (not per link):

| Policy | Behavior |
| --- | --- |
| `PreserveUnknown` (**default**) | keep unknown keys in the model and in canonical output |
| `StripUnknown` | drop unknown keys from canonical output, keep them out of typed state |
| `RejectUnknown` | unknown key → structured validation error |

Recommendation: preserve by default. Rationale: it makes navigation and back/forward non-destructive (an analytics or campaign parameter survives a route change), and it matches the "URLs are dependable" goal. `StripUnknown` is the right choice for routes that must have a closed set of state. `RejectUnknown` is the strictest and should be opt-in.

Security note carried from `product.md`: preserved unknown values must not be logged by default, because they are attacker-controlled and may contain secrets or PII.

`PD-6` decides the default; whichever is chosen must be documented as the single behavior (the product spec explicitly requires "configurable or consistently documented").

### R50 — Canonical ordering: keys sorted by decoded bytes, values stable `[REC]`

Canonical output sorts pairs by decoded key, bytewise ascending (not case-folded, not locale-aware), and preserves the original relative order of values sharing a key.

`url.Values.Encode` also sorts keys, so this matches the stdlib's shape. Sorting by *decoded* key matters: `?%61=1&b=2` and `?a=1&b=2` must produce the same canonical string, and two raw spellings of the same key must merge into one key's value list in encounter order (R41).

### R51 — The fragment is opaque and preserved verbatim `[REC]`

The fragment is split off before query parsing (R24), is not decoded, is not part of search, and is re-emitted as-is after the canonical query. `#` alone is an empty fragment and is dropped (canonical output has no trailing `#`). `#a#b` keeps `a#b` (the first `#` is the delimiter).

*Why not decode:* fragments are client-side opaque identifiers (often base64 or a JSON blob); decoding them would corrupt them and serve no routing purpose. The router only needs to preserve and expose the fragment.

### R52 — Canonical query serialization (the byte-stable definition) `[REC]`

```
canonicalQuery(pairs, defaults, policy) =
    let kept = filter/omit per R48, R49
    if kept is empty: return ""                       # no '?' at all
    return "?" + join("&",
        for each pair in stableSortByDecodedKey(kept):
            escape(key) + "=" + escape(value))
```

where `escape` is the same unreserved-only, uppercase-hex escaper as R30. Consequences, all of which the tests assert:

- No trailing `&`, no empty pairs, no `;`.
- Every pair has exactly one `=`; empty values are written `k=`.
- Space is `%20`; `+` is `%2B`; `%` is `%25`; `/` in a value is `%2F`.
- Empty key is written `=v`.
- An empty pair list produces no `?`. A bare `?` in input is dropped (`/p?` → `/p`); `PD-16` covers whether to keep an explicit empty query.

### R53 — Query round-trip invariants `[REC]`

- **Q1 (idempotence):** `parse(serialize(parse(x)))` yields the same model as `parse(x)`.
- **Q2 (byte stability):** `serialize(parse(c)) == c` for every canonical `c`.
- **Q3 (canonical closure):** `serialize(parse(x))` is canonical for all valid `x`, and applying it twice is a no-op.
- **Q4 (no data loss):** for a `PreserveUnknown` router, every input pair appears in the model, except pairs explicitly dropped by a declared default (R48) or a strip policy (R49).

Note what Q2 does *not* promise: arbitrary input is not byte-preserved (`?b=2&a=1` becomes `?a=1&b=2`). Byte stability is promised **from canonical form onward**, which is the property that makes links, history entries, and snapshots comparable.

### R54 — Percent-encoding hex is case-insensitive on decode, uppercase on encode `[REC]`

`%2f` and `%2F` decode identically; canonical output always uses `%2F`. This is RFC 3986 §6.2.2.1 normalization and is required for Q2 to hold, since otherwise two spellings of the same state would both be "canonical".

### R55 — Empty query and bare `?` are dropped `[PD-16]`

`/p?` → `/p`; `/p?&` → `/p` (empty pairs are not pairs); `/p?=` → `/p?=` (a real empty key with empty value). `url.ForceQuery` exists for servers that care about the distinction; the recommendation is to drop it, because a bare `?` carries no routing information and its presence in history is usually accidental.

---

## E. Not-found and catch-all interaction

### R56 — Not-found is selected only when no complete match exists `[REC]`

Order of outcomes for any input:

1. normalize → on error, an **error** outcome (never not-found);
2. match → on success, the match;
3. otherwise, the applicable not-found route (R60).

An input that matches a layout prefix but leaves segments unconsumed is not-found, not a partial match (R12).

### R57 — A catch-all outranks the not-found route `[REC]`

If a `C` is reachable, it produces a normal match and `NF` is not consulted. `/docs/{p...}` makes `/docs/a/b` a match with `p="a/b"`, not a 404. Only inputs that no `C` can absorb reach `NF`.

### R58 — At exact end, index outranks catch-all `[REC]`

Cross-reference R15. With both `/docs` index and `/docs/{p...}`, input `/docs` matches the index (and `p` is not bound); input `/docs/` also matches the index after R26.

### R59 — Malformed input is an error, not a not-found `[REC]`

`E_BAD_ESCAPE`, `E_BAD_UTF8`, `E_CONTROL_CHAR`, `E_SEMICOLON`, and `E_PATH_NOT_ABSOLUTE` must not be converted into a 404/not-found. `product.md` FR-8 requires not-found, error, pending, and redirect to be distinct outcomes; conflating a parse error with "no such page" makes bugs invisible (the page just says "not found") and makes canonicalization impossible (there is no canonical form of `%zz`).

The UI may *render* an error and a not-found similarly, but the router's outcome type must differ, and diagnostics must include the error code and offending component without dumping the full query string.

### R60 — Not-found scope: deepest declaration wins `[PD-11]`

A parent may declare an `NF` that applies to its whole subtree; a child may declare its own, which takes precedence for that subtree. The root `NF` is the fallback for everything. If none is declared, the router synthesizes a default.

Recommendation: deepest-wins, because it lets a `/docs` section show a docs-styled 404 while the app shell keeps its chrome. `PD-11` alternative: one global not-found only (simpler, less flexible).

### R61 — No fuzzy or partial not-found mode in MVP `[PD-11]`

TanStack offers fuzzy matching where a near-miss renders the closest layout plus a not-found. MVP is strict (R12). If `PD-11` later enables fuzzy mode, it must define which chain is rendered and how loaders behave for the partial chain — a much larger specification, and it interacts directly with D4.

### R62 — Catch-all values are lossy for encoded slashes `[PD-10]`

`/d/a%2Fb/c` matches `/d/{p...}` with `p = "a/b/c"`; canonical output is `/d/a/b/c`. The original segmentation is unrecoverable, because `p` is a single decoded string.

Recommendation: accept the loss, document it, and treat catch-all params as "the rest of the path as text". `PD-10` alternative: store the raw escaped suffix alongside the decoded value (e.g. a second field), which preserves round-trip but leaks an encoding detail into the public match result and complicates validation. Recommendation is the simple form; this is a real, if rare, sharp edge.

Note the related, benign case: `..` inside a catch-all suffix is consumed by normalization (R28), so a catch-all can never receive a `..` segment — desirable, since that is the traversal shape.

---

## F. Test matrix

Shorthand: patterns are given as sibling sets; `→` means "expected". `params` are decoded. `canon` is the canonical URL (R38/R52). All cases are matcher-level; no loaders, no history.

In §F.1, §F.2 and §F.3 the input is a full pathname. In §F.4 the "input" column is the query component applied to the path `/p`, except rows T74–T77, which give a full path+query+fragment because they test delimiter splitting.

### F.1 Matching, precedence, structure

| # | Rule | Sibling patterns | Input | Expect |
| --- | --- | --- | --- | --- |
| T1 | R1, R8 | `/` with index `home` | `/` | match `[root, home]`, no params, canon `/` |
| T2 | R25 | `/` with index | `` (empty) | error `E_PATH_NOT_ABSOLUTE` |
| T3 | R25 | `/` with index | `a/b` | error `E_PATH_NOT_ABSOLUTE` |
| T4 | R26 | `/a` | `/a/` | match, canon `/a` |
| T5 | R27 | `/a` | `//a//` | match, canon `/a` |
| T6 | R36 | `/a` | `/A` | not-found |
| T7 | R5 | `/a b` | `/a%20b` | match, canon `/a%20b` |
| T8 | R35 | `/a b` | `/a+b` | not-found (`+` is literal) |
| T9 | R30, R35 | `/a+b` | `/a+b` | match, canon `/a%2Bb` (literal `+` is escaped) |
| T10 | R29 | `/files/{name}` | `/files/a%2Fb` | match, `name="a/b"`, canon `/files/a%2Fb` |
| T11 | R29 | `/files/a/b` and `/files/{x}` | `/files/a%2Fb` | `/files/{x}` matches with `x="a/b"`; the three-segment static route does **not** |
| T12 | R6 | `/files/{name}` | `/files/a/b` | not-found (param spans one segment) |
| T13 | R6, R27 | `/files/{name}` | `/files/` | not-found: collapses to `/files`, so the param has no segment |
| T14 | R6 | `/users/{id}/posts/{postID}` | `/users/7/posts/9` | match, `id="7"`, `postID="9"` |
| T15 | R28 | `/a/b` | `/a/./b` | match, canon `/a/b` |
| T16 | R28 | `/a/c` | `/a/b/../c` | match, canon `/a/c` |
| T17 | R28 | `/a/b` | `/a/%2e%2e/b` | not-found: encoded `..` resolves, path becomes `/b` |
| T18 | R28 | `/{x}` | `/..` | not-found: normalizes to `/`; param cannot be empty |
| T19 | R13 | `/a/b`, `/a/{x}`, `/a/{rest...}` | `/a/b` | static route |
| T20 | R13 | same | `/a/c` | `/a/{x}`, `x="c"` |
| T21 | R13 | same | `/a/b/c` | `/a/{rest...}`, `rest="b/c"` |
| T22 | R13 | `/{x}/b`, `/a/{y}` | `/a/b` | `/a/{y}`, `y="b"` (leftmost static wins) |
| T23 | R13 | `/a/{x}`, `/a/{x...}` | `/a/b` | param route, `x="b"` |
| T24 | R7 | `/a/{x}` and `/a/{x...}` | `/a` | catch-all, `x=""` |
| T25 | R7 | `/a/{x...}` | `/a/b/c` | `x="b/c"` |
| T26 | R15 | index at `/docs`, `/docs/{p...}` | `/docs` | index; `p` unbound |
| T27 | R15 | index at `/docs`, `/docs/{p...}` | `/docs/x/y` | catch-all, `p="x/y"` |
| T28 | R9 | `L` layout with children `about`, index | `/about` | `[root, L, about]` |
| T29 | R9 | same | `/` | `[root, L, index]` (layout participates) |
| T30 | R12 | `/a` only | `/a/b` | not-found (no partial match of `/a`) |
| T31 | R57 | `/d/{p...}` | `/d/a/b` | catch-all, `p="a/b"`, not not-found |
| T32 | R62 | `/d/{p...}` | `/d/a%2Fb/c` | `p="a/b/c"`, canon `/d/a/b/c` (lossy, documented) |
| T33 | R10, R56 | none matching | `/zzz` | not-found outcome, distinct from error |

### F.2 Registration-time errors

| # | Rule | Tree | Expect |
| --- | --- | --- | --- |
| T34 | R17 | two routes with ID `home` | error `E_DUP_ID` |
| T35 | R16 | `/{a}` and `/{b}` siblings | error `E_DUP_PATTERN` |
| T36 | R16 | `/a/{x}` and `/a/{y}` siblings | error `E_DUP_PATTERN` |
| T37 | R18 | `/a` declared twice | error `E_DUP_PATTERN` |
| T38 | R7 | `/a/{rest...}/b` | error `E_CATCHALL_NOT_TERMINAL` |
| T39 | R19 | two catch-alls under one parent | error `E_MULTI_CATCHALL` |
| T40 | R19 | two indexes under one parent | error `E_MULTI_INDEX` |
| T41 | R6 | `/a/{x}/{x}` | error `E_DUP_PARAM` |
| T42 | R3 | `/a%2Fb` as a pattern | error `E_BAD_PATTERN` |
| T43 | R3 | `/a//b` as a pattern | error `E_BAD_PATTERN` |
| T44 | R19 | pathless layout with no children | error `E_BAD_PATTERN` |

### F.3 Path encoding and malformed input

| # | Rule | Input | Expect |
| --- | --- | --- | --- |
| T45 | R31 | `/x/%zz` | error `E_BAD_ESCAPE` |
| T46 | R31 | `/x/%4` | error `E_BAD_ESCAPE` |
| T47 | R31 | `/x/%` | error `E_BAD_ESCAPE` |
| T48 | R32 | `/x/%FF` | error `E_BAD_UTF8` |
| T49 | R33 | `/x/%00` | error `E_CONTROL_CHAR` |
| T50 | R33 | `/x/%09` | error `E_CONTROL_CHAR` |
| T51 | R30 | `/x/%41` (pattern `/x/{p}`) | match, `p="A"`, canon `/x/A` |
| T52 | R34 | `/caf%C3%A9` vs pattern `/café` (NFC) | match |
| T53 | R34 | `/cafe%CC%81` vs pattern `/café` (NFC) | not-found (NFD ≠ NFC) |
| T54 | R37 | `//evil.com/x` | error `E_PATH_NOT_ABSOLUTE` |
| T55 | R37 | `/a\b` with pattern `/a` | not-found (backslash is data) |
| T56 | R39 | any matched input | `canonicalPath(normalize(canon)) == canon` |
| T56b | R27, R28 | `/a//../b` (pattern `/{x}`) | match, `x="b"`, canon `/b` |

### F.4 Query semantics

| # | Rule | Input query | Expect (model, then canon) |
| --- | --- | --- | --- |
| T57 | R41 | `?tag=a&tag=b` | `tag=["a","b"]`; canon `?tag=a&tag=b` |
| T58 | R41, R50 | `?b=2&a=1` | canon `?a=1&b=2` |
| T59 | R41 | `?a=1&b=2&a=3` | `a=[1,3]`, `b=[2]`; canon `?a=1&a=3&b=2` |
| T60 | R42 | `?a` | `a=""`; canon `?a=` |
| T61 | R42 | `?a=` | `a=""`; canon `?a=` |
| T62 | R47 | `?a&a=1` | `a=["","1"]`; canon `?a=&a=1` |
| T63 | R44 | `?q=a+b` | `q="a b"`; canon `?q=a%20b` |
| T64 | R44 | `?q=a%2Bb` | `q="a+b"`; canon `?q=a%2Bb` |
| T65 | R44 | `?q=a%20b` | `q="a b"`; canon `?q=a%20b` (same as T63) |
| T66 | R45 | `?a=1;b=2` | error `E_SEMICOLON` |
| T67 | R46 | `?a=1&b=%zz&c=3` | error `E_BAD_ESCAPE`; **not** a partial `a`,`c` |
| T68 | R43 | `?=v` | key `""`, value `"v"`; canon `?=v` |
| T69 | R50 | `?%61=1&b=2` | key `a`; canon `?a=1&b=2` |
| T70 | R48 | `?page=1` with default `page=1` | model has default; canon has no query |
| T71 | R48 | `?page=1&page=2` with default `page=1` | canon `?page=1&page=2` (never omitted) |
| T72 | R49 | `?utm=x&page=2` (preserve policy) | canon `?page=2&utm=x` |
| T73 | R49 | `?utm=x&page=2` (strip policy) | canon `?page=2` |
| T74 | R51 | `/p?q=1#frag` | search `q=1`, fragment `frag`; canon `/p?q=1#frag` |
| T75 | R51 | `/p#frag` | no search, fragment `frag`; canon `/p#frag` |
| T76 | R55 | `/p?` | no pairs; canon `/p` |
| T77 | R55 | `/p?&` | no pairs; canon `/p` |
| T78 | R54 | `?q=%2f` | `q="/"`; canon `?q=%2F` |
| T79 | R53 | any of T57–T78 that succeeds | `serialize(parse(canon)) == canon` |

Count: 80 cases — 33 matching/precedence, 11 registration errors, 13 path-encoding/malformed, 23 query. Of these, 22 expect an error and 10 expect not-found, so malformed input is not an afterthought.

Coverage note: every rule R1–R62 is exercised by at least one case except the following, which are definitional or structural and need direct/property tests instead of table rows: R2 (closed kind set), R4 (`%` in patterns — covered indirectly by T42), R11 (descent order — needs a synthetic tree that forces backtracking), R14 (prefix non-collision), R20–R24 (construction and pipeline order), R38 (serializer shape — assert the example list directly), R40 (model shape), R52 (serializer output), R60–R61 (not-found scope). Implementers should add explicit tests for R11 and R52.

---

## G. Decisions the coordinator must settle

| ID | Rule | Question | Recommended default | Impact |
| --- | --- | --- | --- | --- |
| PD-1 | R26 | Is `/a/` the same route as `/a`? | Lenient match, canonical `/a` | High — shareable URLs, analytics, strict-server parity |
| PD-2 | R27 | Collapse `//` or 404? | Collapse + canonicalize | Medium — masks concatenation bugs; merges distinct URLs |
| PD-3 | R28 | Resolve `.`/`..` (incl. `%2e`) or reject? | Resolve, clamp at root | High — security posture; browser parity |
| PD-4 | R41 | Duplicate keys: list or last-wins? | List, order preserved | High — filters/tags lose data otherwise |
| PD-5 | R42 | Distinguish `?a` from `?a=`? | Unify to empty value | Low — only matters to picky backends |
| PD-6 | R49 | Unknown keys: preserve, strip, or reject? | Preserve by default, configurable | High — link/back-forward fidelity, privacy |
| PD-7 | R48 | Serialize values equal to defaults? | Omit | Medium — URL readability vs explicitness |
| PD-8 | R44 | Space as `%20` or `+`? | `%20` | Medium — diverges from `url.Values.Encode` |
| PD-9 | R45 | Accept `;` as a query separator? | Reject (`E_SEMICOLON`) | Low–Medium — legacy links fail loudly |
| PD-10 | R62 | Preserve catch-all segmentation? | Accept loss, document | Low — rare; affects round-trip claims |
| PD-11 | R60, R61 | Not-found scope; fuzzy or strict? | Deepest wins, strict | Medium — layout/404 UX |
| PD-12 | R34 | Unicode normalization? | None in MVP | Medium — visually identical URLs 404 |
| PD-13 | R25 | Empty/relative pathname: error or coerce? | Error; D4 resolves relatives | Low — catches caller bugs |
| PD-14 | R3 | Escape hatch for `{ } ? # %` in static segments? | None in MVP | Low — rare routes need a param + validator |
| PD-15 | R43 | Allow empty query keys? | Allow | Low |
| PD-16 | R55 | Preserve a bare `?`? | Drop | Low |

Highest-leverage items for the coordinator: **PD-1, PD-3, PD-4, PD-6, PD-11**. They change user-visible behavior and are expensive to reverse once tests and docs encode them.

---

## H. Go stdlib constraints and surprises (all verified against go1.27)

Each item is a place where copying stdlib defaults would produce behavior we do not want.

| Behavior | Observed | Consequence for us |
| --- | --- | --- |
| `url.Parse("/a%2Fb/c").Path` | `"/a/b/c"` (decoded, `%2F` lost as structure) | Never split `u.Path`; split `EscapedPath()` raw (R29) |
| `url.Parse("//a//b")` | `Host="a"`, `Path="//b"` | Never pass a pathname to `url.Parse`; normalize first (R37) |
| `url.Parse` dot segments | preserved: `/a/./b/../c` stays | `net/url` will not clean paths for you (R28) |
| `path.Clean("")` | `"."` | Do not use `path.Clean` as the normalizer (R37) |
| `path.Clean("/a//b")` | `"/a/b"` | Confirms collapse semantics, but on a joined string it reintroduces `%2F` bugs |
| `filepath.Clean` | OS-dependent separator | Never use for URLs (R37) |
| `url.PathEscape` leaves | `$ & + - . : = @ _ ~` plus alnum | Not canonical; own escaper (R30) |
| `url.PathEscape` on bad UTF-8 | escapes bytes (`%FF%FE`) | Hides corruption; validate UTF-8 first (R32) |
| `url.QueryEscape` | space → `+` | Opposite of canonical `%20` (R44) |
| `url.Values.Encode` | sorts keys, space → `+` | Sorts like us, encodes unlike us (R50, R44) |
| `url.ParseQuery("a")` | `[""]`, same as `a=` | Cannot distinguish `?a` from `?a=` (R42) |
| `url.ParseQuery("a=1&b=%zz&c=3")` | returns `a`,`c` **and** an error | Ignoring the error silently drops pairs (R46) |
| `url.ParseQuery("a=1;b=2")` | empty map + `invalid semicolon separator` | Whole query vanishes if error ignored (R45) |
| `url.ParseQuery("a=1#frag")` | `a="1#frag"` | `ParseQuery` knows nothing about fragments (R24) |
| `url.Parse("/a b")` | succeeds, `Path="/a b"` | Stdlib accepts raw spaces; we canonicalize to `%20` (R33) |
| `url.Parse("/a\x00b")` | error: invalid control character | Literal controls already rejected; encoded ones are ours (R33) |
| `url.Parse("HTTP://Ex.com/A/B")` | scheme lowercased, host case kept, path case kept | Host handling is out of scope; we reject absolute URLs (R37) |
| `url.Parse("http://ex%41mple.com/")` | error: invalid URL escape in host | Host percent-decoding differs from path rules; another reason to reject absolute URLs |
| `(*url.URL).ResolveReference` | removes dot segments, treats `//h/x` as a new host | Correct tool for D4's relative navigation, not for us (R25) |
| `(*url.URL).JoinPath` | cleans `..` and preserves/omits trailing slash | Useful for D4 link building, must then be canonicalized by R38 |
| `http.ServeMux` (1.22+) | static > param > catch-all; `{$}` = exact end; **panics** on conflicting patterns at `Handle` | Direct precedent for R13, R15, R20 |
| `http.ServeMux` dirty paths | `307` redirects `/a//b` → `/a/b`, `/a` → `/a/` | Stdlib canonicalizes rather than matching; our analogue is lenient match + canonical string (R26, R27) |
| `url.ForceQuery` | `/p?` round-trips as `/p?` | We deliberately drop it (R55) |

Two invariants to enforce in review: the implementation must not import `path/filepath`, and it must not call `url.ParseQuery` without checking its error.

---

## I. Summary of the load-bearing rules

If only ten rules survive review, they should be these, because everything else composes from them:

1. **R29** — split on raw `/`, then decode; `%2F` is data, never a separator.
2. **R13** — leftmost differing segment decides precedence: static > param > catch-all.
3. **R16** — equal-specificity siblings are invalid; parameter names never disambiguate.
4. **R20** — reject invalid trees at registration; matching is total and never ambiguous.
5. **R28** — resolve dot segments after decoding, clamping at root, matching browsers.
6. **R31 / R46** — malformed escapes are hard errors; never use a partial query map.
7. **R41** — duplicate query keys are an ordered list, never last-wins.
8. **R52 / R53** — one canonical serializer, byte-stable from canonical form onward.
9. **R56 / R59** — not-found is distinct from parse error, and no partial matches.
10. **R30 / R38** — one escaper (unreserved-only, uppercase hex) shared by path and query.
