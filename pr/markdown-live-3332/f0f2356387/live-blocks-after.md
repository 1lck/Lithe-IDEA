2 of 3 benchmarks have a base result
# Editor performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: none seen
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 3 results, 0 within budget, 0 over budget, 3 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkDocBlockPaint | 10.9 µs | 0 B | 0 |  | +1.1% ns/op, allocs = | — no budget |
| BenchmarkDocBlockNavigate20 | 12.4 µs | 32 B | 0 |  | new | — no budget |
| BenchmarkDocBlockScroll | 10.8 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | — no budget |

This report never fails the build; overruns are findings to fix or to justify in the PR.
