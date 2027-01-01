# Contributing

Thanks for considering a contribution.

Before you start, please read the [README](../README.md). This repository is a hard fork of
[`goccy/go-yaml`](https://github.com/goccy/go-yaml): nothing is merged from upstream, so send a fix here even if the
bug also exists there.

## Problem statement

Describe the problem the pull request solves, or reference an existing issue. "Fix bug" is not a description —
explain *what* was wrong and *why* the change is correct.

## Tests are mandatory

Every bug fix and every feature must come with tests that demonstrate the problem and verify the fix. The only
exceptions are documentation changes and typo fixes. Aim for at least 80% coverage of your patch.

```sh
go test ./...
```

Test code that needs third-party libraries goes in `internal/testintegration`, a module of its own, so those
dependencies never reach the published `go.mod`. It and the measurement modules (`internal/analysis`,
`internal/benchmarks`) are all in `recommended.go.work.txt`:

```sh
cp recommended.go.work.txt go.work
go test work ./...
```

Conformance matters here more than in most libraries. If your change affects what the parser accepts or rejects,
say so explicitly in the pull request — a change in acceptance is a behaviour change even when it is a fix.

## Linting

```sh
golangci-lint run --new-from-rev master
```

Install the latest version with:

```sh
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
```

Every `//nolint` directive must carry an inline comment explaining why. Prefer disabling a linter in
`.golangci.yml` over scattering `//nolint` across the codebase.

Format with `golangci-lint fmt` (not `gofmt` or `gofumpt` directly).

## Commits

- Every commit must be DCO signed off (`git commit -s`) with a real email address. PGP signatures are appreciated
  but not required.
- Agents may be listed as co-authors (`Co-Authored-By:`), but the author of a commit must be a human.
- Squash into logical units of work before requesting review (`git rebase -i`).

## Supported Go versions

The two most recent stable Go minor versions.
