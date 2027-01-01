# analysis

Reproducible measurements behind [`docs/ANALYSIS-go-openapi.md`](../../docs/ANALYSIS-go-openapi.md).

This is a **separate module**, because it compares against `go.yaml.in/yaml/v3` and the library must not
depend on it. `go test ./...` from the repository root does not run it. To run it from there, copy
`recommended.go.work.txt` to `go.work` and use `go test work ./...`.

```sh
# the findings, as readable output
go test -v ./...

# throughput
go test -run XXX -bench . -benchtime 2s ./...

# where the time and the allocations go
go test -run XXX -bench Parse -cpuprofile cpu.out -memprofile mem.out ./...
go tool pprof -top -cum  -nodecount=20 cpu.out
go tool pprof -top -sample_index=alloc_space   -nodecount=15 mem.out
go tool pprof -top -sample_index=alloc_objects -nodecount=15 mem.out
```

## The workload corpus

`workloads/` holds five real documents rewritten as block-style YAML: the corpus commonly used to
compare JSON parsers, and an Azure OpenAPI 2.0 specification. `workloads/SOURCE.md` records their
origin and how to rewrite them again with `workloads/gen`.

```sh
# the parser on real documents, by stage, in MB/s
go test -run XXX -bench BenchmarkWorkload -benchtime 1s ./

# the cost of a token, and how far the token grouping looks ahead
go test -run 'TestTokenDensity|TestGroupSpans' -v ./

# compare a change against the baseline
go test -run XXX -bench BenchmarkWorkload -count 6 ./ > new.txt
benchstat testdata/baseline-master.txt new.txt
```

`testdata/baseline-master.txt` records master at `1525ccf`, six runs of each: parsing runs at
7.0 to 12.9 MiB/s, and a 544 KB OpenAPI specification costs 29.6 MiB over 415,200 allocations --
57x the source, one allocation per 1.3 input bytes.

## The synthetic shapes

`BenchmarkFlatMapWidth` parses one flat mapping of 1,000 to 64,000 keys three ways: the scanner alone, the
parser, and yaml.v3 as a reference. Read its `ns/key` metric down a column: flat is linear, growing is super-linear.

```sh
go test -run XXX -bench FlatMapWidth -count 6 ./
```

The tests that fail a build are beside the code. `parser`'s `TestParseScalesLinearlyInWidth` and
`internal/testintegration/yamlgen`'s `TestNestingCostStaysLinear` count allocations, and `parser`'s
`TestWindowShiftStaysLinear` counts the grouper's work under `-tags yamlprobe`. None of them measures time.
