# Contributing to Cuimhne

## Development Setup

- Install Go (version pinned in `go.mod` once initialized).
- Run `make help` to see all standardized commands.
- Development happens on the Forgejo development forge (`tea`), never directly on the public GitHub mirror (`gh`).

## Gate

Every change must pass the local gate before merge:

```sh
make check
```

This runs formatting checks, linting, unit tests, and `make repo-check`.

## Commits & Branches

- One branch per phase, cut from `main`. Merge `main` in; never rebase.
- Commit in vertical slices. The subject is a changelog-ready line (no `WIP`, `fixup`, or type prefixes).
- Merge strategy: squash-and-merge or fast-forward per repository settings (one strategy, documented here once enforced).

## Decisions

Significant architectural, storage, or dependency choices are recorded as numbered ADRs in `docs/DECISIONS/` in the same change.
