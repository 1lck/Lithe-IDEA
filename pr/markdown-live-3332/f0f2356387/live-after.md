# Editor performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 18 results, 18 within budget, 0 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkEditorViewPaint/go/100KiB | 13.9 µs | 0 B | 0 |  | +0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/go/10MiB | 11.2 µs | 0 B | 0 |  | +1.1% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/wrap/100KiB | 13.7 µs | 0 B | 0 |  | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/wrap/10MiB | 11.3 µs | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline-wrap/100KiB | 27.3 µs | 0 B | 0 |  | -1.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline-wrap/10MiB | 32 µs | 0 B | 0 |  | +2.9% ns/op, allocs = | ✅ within (scale 1.17x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewType/go/100KiB | 34.7 µs | 2.78 KiB | 6 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/go/10MiB | 28.5 µs | 3.2 KiB | 10 |  | +1.7% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap/100KiB | 40 µs | 2.26 KiB | 8 |  | +6.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap/10MiB | 45.3 µs | 2.87 KiB | 13 |  | +1.8% ns/op, allocs = | ✅ within (scale 1.13x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/wrap/100KiB | 27.1 µs | 2.78 KiB | 7 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/wrap/10MiB | 27.7 µs | 3.2 KiB | 10 |  | +0.7% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 2x) |
| BenchmarkEditorViewCaretMove/go/100KiB | 14.8 µs | 32 B | 0 |  | +1.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewCaretMove/go/10MiB | 13.2 µs | 32 B | 0 |  | +1.2% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPageMove/go/100KiB | 15 µs | 32 B | 0 |  | +1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPageMove/go/10MiB | 14.4 µs | 32 B | 0 |  | +0.3% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/go/100KiB | 14.3 µs | 0 B | 0 |  | +1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/go/10MiB | 11.6 µs | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |

This report never fails the build; overruns are findings to fix or to justify in the PR.
