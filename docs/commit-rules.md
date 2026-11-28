# Commit rules

This repository follows [Conventional Commits](https://www.conventionalcommits.org/). This document is a project-local copy of the convention used by `my-commit-skill`; the release workflow in [`.github/workflows/release.yml`](../.github/workflows/release.yml) implements it.

Commit history determines the next semantic version automatically. Every commit merged into `main` must follow the format below.

## Format

```text
<type>(<scope>): <subject>

[optional body]

[optional footer(s)]
```

- **type** — required; one of the supported types listed below.
- **scope** — optional identifier for the area affected, e.g. `core`, `ui`, `api`, `storage`, `settings`, or `ci`.
- **subject** — imperative present tense, lowercase, no trailing period, at most 72 characters.
- **body** — optional; explain why the change was made, not simply what changed.
- **footer** — optional; issue references or a `BREAKING CHANGE:` declaration.

## Types and their effect on the version

| Type | Use for | Release |
| --- | --- | --- |
| `feat` | Introducing a new feature or capability | **minor** (`0.1.0 → 0.2.0`) |
| `fix` | Correcting a bug or unintended behaviour | **patch** (`0.1.0 → 0.1.1`) |
| `perf` | Improving performance or resource efficiency | **patch** |
| `revert` | Reverting a previous change | **patch** |
| `docs` | Documentation-only changes | none |
| `chore` | Maintenance, dependencies, and housekeeping | none |
| `style` | Formatting or whitespace changes without behavioural impact | none |
| `refactor` | Restructuring or improving implementation without changing behaviour | none |
| `test` | Adding or modifying tests | none |
| `build` | Build system, packaging, or toolchain changes | none |
| `ci` | Continuous integration and delivery configuration changes | none |

Any commit marked as breaking triggers a **major** version bump (`0.1.0 → 1.0.0`), regardless of its type.

## Breaking changes

Breaking changes must be identified in one of these ways:

1. Add `!` after the type or scope:

   ```text
   feat(api)!: replace the response payload format
   ```

2. Include a `BREAKING CHANGE:` footer:

   ```text
   refactor(storage): rename history fields

   BREAKING CHANGE: existing data requires migration.
   ```

Both methods may be used together.

## How versioning works

The release automation determines the next version as follows:

1. **Determine the baseline:** use the latest `vX.Y.Z` release tag. If no release tag exists, use the version declared in the project's release configuration. In this repository the workflow uses `0.0.0` until the first tag is published.
2. **Inspect commits:** scan all commits since the baseline and identify their versioning impact.
3. **Determine the highest bump:** apply the highest increment found across all commits (`major > minor > patch`).
4. **Skip unnecessary releases:** if no commit requires a version increment, no release is created.
5. **Publish the release:** if a version increment is required, create a release tag (`vX.Y.Z`) and publish the release with its artifacts.

Multiple commits requiring the same increment are consolidated into a single release:

- Multiple `fix` commits produce one patch release.
- Multiple `feat` commits produce one minor release.
- A combination of `feat` and `fix` commits produces one minor release.
- Any breaking change produces a major release, regardless of other commits.

## Examples

```text
feat(history): restore the previous response when opening a request
fix(sidebar): keep request entries interactive after searching
perf(history): reduce unnecessary data retrieval
docs: document the release workflow
refactor(ui)!: replace the request panel with a split layout
```

## Commit message template

```text
<type>(<scope>): <subject>

<why this change is needed>

<issue reference or BREAKING CHANGE: ...>
```

## Pull request titles

Pull request titles must follow the same `<type>(<scope>): <subject>` convention. This is particularly important when using squash merges: the pull request title becomes the resulting commit message in the primary development branch.

All contributors are responsible for ensuring their commit messages accurately describe the changes and follow this convention.
