# Instructions for coding agents — go-yaml

This file holds the instructions shared by all agents. `.claude/CLAUDE.md` imports it, and
`.github/copilot-instructions.md` is a symlink to it.

## Project overview

Go library to read, write and transform YAML documents. It parses YAML 1.2 strictly by default, and YAML 1.1 on request.

This is a hard fork of `goccy/go-yaml`. Fix bugs here: nothing is merged from upstream.
The exported API may still change between releases.

### Packages

Source bytes go through `internal/scanner` (tokens), then `parser` (nodes), then `codec` (Go values).

| Package | Purpose |
|---------|---------|
| `.` (`yaml`) | `Marshal`, `Unmarshal`, `ToJSON`, `FromJSON`: calls to `codec`, without options |
| `codec` | `Encoder` and `Decoder` with their options, `MapSlice`, conversions between YAML and JSON |
| `parser` | Builds a tree (`ParseBytes`, `Parser.Parse`) or passes nodes one at a time (`Parser.Walk`) |
| `ast` | Node types, and `Renderer` to write them back |
| `token` | Token types, and the rules that type a plain scalar |
| `errors` | Errors with their position in the source |
| `expressions` | YAML Path expressions |
| `transform`, `transform/colorize` | Rewrite a document piece by piece |
| `internal/scanner` | Splits the source into tokens |
| `internal/ledgers` | Lists of known defects, checked by tests |
| `internal/limits` | Limits on the expansion of aliases and merge keys |

Read the `README.md` of `internal/scanner`, `parser`, `token` or `internal/ledgers` before you change that package.
It records the design, the measurements and the rejected alternatives.

### Modules

Only the root module is meant for users. The others keep their dependencies out of its `go.mod`.

| Module | Purpose |
|--------|---------|
| `.` (root) | The library |
| `docs/examples` | Runnable examples shown on the documentation site |
| `internal/testintegration` | Property tests against generated documents and a YAML 1.2 recognizer |
| `internal/analysis` | Measures speed and memory use on real documents |
| `internal/benchmarks` | Benchmarks against `go.yaml.in/yaml/v3` and `goccy/go-yaml` |
| `hack/playground` | Back end of the documentation site's playground, built to WebAssembly |

The root module requires only `go-openapi/core/json` (JSON lexer) and `go-openapi/testify/v2` (tests).
Do not add a dependency to it: put a test that needs one in `internal/testintegration`.

## Workspace setup

`go.work` is not committed. Create it from the recommended one:

```sh
cp recommended.go.work.txt go.work
```

Without `go.work`, `go test work ./...` tests only the root module and still succeeds.
A new git worktree needs its own copy.

## Commands

Run these from the root, with `go.work` in place:

```sh
# Test all modules (several minutes of CPU time)
go test work ./...

# Test the root module, or one package
go test ./...
go test ./parser/

# Run the tests that count internal events, as the "ledgers" CI job does
go test -count=1 -tags yamlprobe ./...

# Lint the root module only
golangci-lint run

# Lint another module
golangci-lint run ./internal/testintegration/...

# Format
golangci-lint fmt
```

### Regenerating files

| After a change to | Run |
|-------------------|-----|
| the exported API | the commands of the `playground` skill, to update `hack/playground/exports/` |
| what `ast.Renderer` writes, on purpose | `go test ./ast/ -run TestTheRendererWritesWhatItWroteBefore -update` |
| the version of `conformance-suites/yaml/corpus` | `go test ./internal/testintegration/yamlcorpus/ -run TestTheCorpusCopyIsTheEmbeddedOne -args -yamlcorpus.write` |

## Conventions

Read the detailed rules in `.claude/rules/` before you change the matching files:

| Rule | Applies to |
|------|------------|
| `contributions.md` | every change |
| `commit.md` | commit messages |
| `go-conventions.md`, `linting.md` | `**/*.go` |
| `technical-writing.md` | `**/*.go`, `**/*.md`, commit messages |
| `testing.md` | `**/*_test.go` |
| `github-workflows-conventions.md` | `.github/workflows/` |

Two skills describe maintenance tasks. Read them even if your tool does not load skills:

| Skill | Read it before you change |
|-------|---------------------------|
| `.claude/skills/doc-site/SKILL.md` | the documentation site |
| `.claude/skills/playground/SKILL.md` | the playground, the exported API, or the recipes in `docs/examples` |

### Summary

- All `.go` files must have SPDX license headers (Apache-2.0).
- Commits require DCO sign-off (`git commit -s`). The author must be a human; list agents as `Co-Authored-By:`.
- Go version policy: support the 2 latest stable Go minor versions.
- Linting: config in `.golangci.yml` (posture: `default: all` with explicit disables), rationale in `docs/STYLE.md`.
- Every `//nolint` directive **must** have an inline comment explaining why.
- Test framework: `github.com/go-openapi/testify/v2` (not `stretchr/testify`; `testifylint` does not work).
- Every bug fix or feature needs tests.
- Comments describe what the code does now. Leave out its history, dates, commit SHAs, and who decided what.

### Rules specific to this repository

- **Conformance**: where the YAML specification settles a question, follow it. Where it does not,
  `docs/doc-site/about/posture.md` gives our answer. State in the pull request any change to what the parser accepts
  or rejects.
- **Ledgers**: a ledger test fails on a new defect, and on a listed defect that is fixed. When you fix one, delete its
  entry. Never add an entry to make a test pass without explaining the defect.
- **Two decoders**: `codec` decodes either while it walks the document or from a tree. Both must give the same value
  and the same errors. Test a decoding change on both: in `package codec`, `treeOnly()` selects the tree.
- **Untrusted documents**: `internal/limits` bounds the expansion of aliases and merge keys, and `codec` limits the
  nesting depth (`ErrExceededMaxDepth`). Keep these limits when you change `codec` or `ast`, and test them.
- **Performance**: peak memory comes first, then garbage, then time. Measure a change to the scanner, the parser or the
  codec with `internal/benchmarks`; its `README.md` gives the commands.
- **Adversarial documents**: real documents do not show quadratic behaviour. Test a change to the scanner or the parser
  on wide, deep and malformed documents too.

## Documentation

The site is in `docs/doc-site/`, its Hugo configuration in `hack/doc-site/hugo/`. Every page is written by hand.
When you change an option or a behaviour that a page describes, update the page in the same pull request.

The site's playground runs Go code against go-yaml in the browser. Its back end is `hack/playground`, its front end
`hack/doc-site/playground`. Generated files in `hack/playground/exports/` list the exported symbols: regenerate them
when the API changes.

## CI and release

Most workflows call shared workflows from `go-openapi/ci-workflows`. The main ones:

| Workflow | Trigger | Purpose |
|----------|---------|---------|
| `go-test.yml` | PR, push to master | Lint, unit tests, fuzz tests, coverage, and the `yamlprobe` tests |
| `front-end-test.yml` | PR, push to master | Type-check, test and build the playground's front end |
| `update-doc.yml` | PR, push to master, tag `v*` | Build the documentation site; publish it except on PRs |
| `codeql.yml`, `scanner.yml` | push to master, schedule (`codeql.yml` also on PR) | Security analysis, vulnerability scans |
| `auto-merge.yml` | PR | Approve and merge dependabot updates |
| `bump-release.yml` | manual | Prepare a release: update the `go.mod` files and tag all modules |
| `tag-release.yml` | tag `v*` | Create the GitHub release |

All modules share the same version number. Do not edit the `go-openapi/go-yaml` versions in the `go.mod` files by hand:
`bump-release.yml` updates them.

See the [maintainers documentation](https://go-openapi.github.io/doc-site/maintainers/index.html) for the details.
