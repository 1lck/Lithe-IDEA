189 of 189 benchmarks have a base result
REGRESSION BenchmarkEditorRopeBuild/go/10MiB: 1268034 ns/op, 46% above the median 868416 of the last 1 runs
REGRESSION BenchmarkEditorViewPacedFrames/open-wrap/100KiB: 3042 allocs/op, was 3035
REGRESSION BenchmarkEditorViewPacedFrames/scroll/100KiB: 10068 allocs/op, was 10060
REGRESSION BenchmarkEditorViewPaint/mixed/10MiB: 26399 ns/op, 28% above the median 20680 of the last 1 runs
REGRESSION BenchmarkEditorViewType/longline/100KiB: 8182 ns/op, 20% above the median 6834 of the last 1 runs
REGRESSION BenchmarkEditorViewType/minimap/100KiB: 389811 ns/op, 22% above the median 318458 of the last 1 runs
REGRESSION BenchmarkEditorViewType/minimap/10MiB: 381496 ns/op, 25% above the median 304372 of the last 1 runs
REGRESSION BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB: 10593884 ns/op, 28% above the median 8291633 of the last 1 runs
REGRESSION BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB: 3181012 ns/op, 19% above the median 2680610 of the last 1 runs
REGRESSION BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB: 53684 allocs/op, was 53683
REGRESSION BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB: 30113 allocs/op, was 30112
REGRESSION BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB: 54881 allocs/op, was 54868
REGRESSION BenchmarkEditorViewWorstFrame/fold/10MiB: 28 allocs/op, was 27
# Editor performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 189 results, 160 within budget, 11 over budget, 18 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkEditorRopeBuild/go/100KiB | 13 µs | 112 KiB | 69 | MB/s: 7869 | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeBuild/go/10MiB | 1.27 ms | 10.8 MiB | 5897 | MB/s: 8273 | +46.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/100KiB | 307 ns | 2.47 KiB | 6 |  | +13.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/10MiB | 419 ns | 2.91 KiB | 10 |  | -4.4% ns/op, allocs = | ✅ within (scale 1.36x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineStart/go/100KiB | 286 ns | 0 B | 0 |  | -10.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineStart/go/10MiB | 405 ns | 0 B | 0 |  | -6.5% ns/op, allocs = | ✅ within (scale 1.41x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineOf/go/100KiB | 27 ns | 0 B | 0 |  | -2.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineOf/go/10MiB | 55.5 ns | 0 B | 0 |  | -8.4% ns/op, allocs = | ⚠️ over: scale 2.05x vs 100KiB > 2x |
| BenchmarkEditorRopeViewportLines/go/100KiB | 27.6 µs | 0 B | 0 |  | -5.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeViewportLines/go/10MiB | 42.3 µs | 0 B | 0 |  | -4.1% ns/op, allocs = | ✅ within (scale 1.53x vs 100KiB <= 2x) |
| BenchmarkEditorRopeBytes/go/100KiB | 6.04 µs | 104 KiB | 1 | MB/s: 16970 | -10.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeBytes/go/10MiB | 792 µs | 10 MiB | 1 | MB/s: 13240 | +1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/100KiB | 84.9 µs | 17.6 KiB | 54 |  | -5.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/1MiB | 82.8 µs | 18 KiB | 58 |  | -4.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/100KiB | 79.3 µs | 16.7 KiB | 58 |  | -1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/1MiB | 78.2 µs | 17.2 KiB | 62 |  | -5.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/100KiB | 78 µs | 10.8 KiB | 170 |  | -7.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/1MiB | 78.1 µs | 11.2 KiB | 174 |  | -2.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/100KiB | 90.4 µs | 90.1 KiB | 81 |  | -5.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/10MiB | 93.2 µs | 109 KiB | 84 |  | -4.8% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/java/100KiB | 99 µs | 109 KiB | 83 |  | -2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/java/10MiB | 88.3 µs | 93.3 KiB | 81 |  | -3.3% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/markdown/100KiB | 86.1 µs | 108 KiB | 224 |  | -6.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/markdown/10MiB | 75.8 µs | 99.5 KiB | 166 |  | -3.8% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportWarm/go/100KiB | 999 ns | 0 B | 0 |  | -2.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/go/10MiB | 1.06 µs | 0 B | 0 |  | -2.1% ns/op, allocs = | ✅ within (scale 1.06x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/java/100KiB | 1.04 µs | 0 B | 0 |  | -0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/java/10MiB | 975 ns | 0 B | 0 |  | -4.2% ns/op, allocs = | ✅ within (scale 0.94x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/markdown/100KiB | 915 ns | 0 B | 0 |  | -3.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/markdown/10MiB | 920 ns | 0 B | 0 |  | -2.6% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/go/100KiB | 2.56 µs | 2.47 KiB | 6 |  | -5.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/go/10MiB | 2.61 µs | 2.89 KiB | 10 |  | -10.2% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/java/100KiB | 2.77 µs | 2.47 KiB | 6 |  | +8.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/java/10MiB | 2.47 µs | 2.89 KiB | 10 |  | -8.5% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/markdown/100KiB | 2.41 µs | 2.47 KiB | 6 |  | -7.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/markdown/10MiB | 2.53 µs | 2.89 KiB | 10 |  | -6.0% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/go/100KiB | 37.9 µs | 3.02 KiB | 19 |  | -3.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/go/10MiB | 41.8 µs | 3.48 KiB | 23 |  | -5.1% ns/op, allocs = | ✅ within (scale 1.10x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/java/100KiB | 44.5 µs | 3.03 KiB | 19 |  | +1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/java/10MiB | 36.8 µs | 3.47 KiB | 23 |  | +4.0% ns/op, allocs = | ✅ within (scale 0.83x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB | 41.2 µs | 4.73 KiB | 114 |  | +4.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB | 35.7 µs | 4.54 KiB | 83 |  | +6.3% ns/op, allocs = | ✅ within (scale 0.87x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxFullPass/go/100KiB | 1.26 ms | 120 KiB | 599 | MB/s: 81.09 | +8.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFullPass/java/100KiB | 1.17 ms | 102 KiB | 573 | MB/s: 87.29 | +2.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFullPass/markdown/100KiB | 681 µs | 96.5 KiB | 1213 | MB/s: 150.4 | +8.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/go | 50.3 µs | 78.3 KiB | 92 |  | +4.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/java | 53.2 µs | 84.3 KiB | 93 |  | +4.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/markdown | 50 µs | 74.9 KiB | 100 |  | -25.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/go/100KiB | 43.5 µs | 35.4 KiB | 157 |  | -36.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/go/10MiB | 5.99 ms | 3.38 MiB | 13853 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/longline/100KiB | 97.3 µs | 608 KiB | 16 |  | -8.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewFrameJitter/idle | 11.3 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 67420, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2339, worst-cpu-ns: 63940, worst-ns: 75400 | -9.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewFrameJitter/busy | 11.7 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 77600, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2335, worst-cpu-ns: 42290, worst-ns: 317700 | -15.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewMinimapEdit/type/100KiB | 302 µs | 3.24 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 373.5 | -6.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/type/10MiB | 297 µs | 3.93 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | -8.4% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/enter/100KiB | 315 µs | 3.27 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 372.5 | -1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/enter/10MiB | 306 µs | 3.95 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | -6.8% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/caret/100KiB | 14.2 µs | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | -10.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/caret/10MiB | 13.2 µs | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | -11.6% ns/op, allocs = | ✅ within (scale 0.93x vs 100KiB <= 2x) |
| BenchmarkEditorViewPacedFrames/open-wrap/100KiB | 243 ms | 1.12 MiB | 3031 | dropped: 0, frames: 30, late-max-ns: 2184000, paint-max-ns: 410500, wake-max-ns: 2026000 | -0.3% ns/op, allocs +3 | — no budget |
| BenchmarkEditorViewPacedFrames/open-wrap/10MiB | 243 ms | 3.3 MiB | 3713 | dropped: 0, frames: 30, late-max-ns: 2172000, paint-max-ns: 252300, wake-max-ns: 2031000 | +0.1% ns/op, allocs -3 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/100KiB | 993 ms | 3.37 MiB | 10020 | dropped: 0, frames: 120, late-max-ns: 2214000, paint-max-ns: 277000, wake-max-ns: 2039000 | -0.0% ns/op, allocs -17 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/10MiB | 992 ms | 2.47 MiB | 1230 | dropped: 0, frames: 120, late-max-ns: 2273000, paint-max-ns: 299100, wake-max-ns: 2043000 | -0.1% ns/op, allocs +4 | — no budget |
| BenchmarkEditorViewPaint/plain/100KiB | 10.7 µs | 0 B | 0 |  | -15.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/plain/10MiB | 9.41 µs | 0 B | 0 |  | -17.9% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/large-fold/100KiB | 18.5 µs | 0 B | 0 |  | -19.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/large-fold/10MiB | 20.1 µs | 0 B | 0 |  | -11.8% ns/op, allocs = | ✅ within (scale 1.09x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/go/100KiB | 14 µs | 0 B | 0 |  | -5.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/go/10MiB | 11.4 µs | 0 B | 0 |  | -14.6% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/indent-guides/100KiB | 17.2 µs | 0 B | 0 |  | -14.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/indent-guides/10MiB | 15.2 µs | 0 B | 0 |  | -11.9% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/java/100KiB | 15.7 µs | 0 B | 0 |  | -12.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/java/10MiB | 11.6 µs | 0 B | 0 |  | -14.1% ns/op, allocs = | ✅ within (scale 0.74x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/wrap/100KiB | 14.4 µs | 0 B | 0 |  | -7.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/wrap/10MiB | 11.8 µs | 0 B | 0 |  | -49.9% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/minimap/100KiB | 14.6 µs | 0 B | 0 |  | -34.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/minimap/10MiB | 11.8 µs | 0 B | 0 |  | -11.8% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline/100KiB | 4.05 µs | 0 B | 0 |  | -7.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline/10MiB | 4.08 µs | 0 B | 0 |  | -53.8% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline-wrap/100KiB | 29.3 µs | 0 B | 0 |  | -50.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline-wrap/10MiB | 33.2 µs | 0 B | 0 |  | -8.2% ns/op, allocs = | ✅ within (scale 1.13x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/cjk/100KiB | 19.3 µs | 0 B | 0 |  | +4.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/cjk/10MiB | 16.2 µs | 0 B | 0 |  | +5.1% ns/op, allocs = | ✅ within (scale 0.84x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/mixed/100KiB | 20.4 µs | 0 B | 0 |  | +3.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/mixed/10MiB | 26.4 µs | 0 B | 0 |  | +27.7% ns/op, allocs = | ✅ within (scale 1.30x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/selection/100KiB | 15.8 µs | 0 B | 0 |  | -43.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/selection/10MiB | 12.9 µs | 0 B | 0 |  | +1.2% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/markers/100KiB | 20.9 µs | 0 B | 0 |  | +3.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/markers/10MiB | 19.4 µs | 0 B | 0 |  | +12.6% ns/op, allocs = | ✅ within (scale 0.93x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/colors/100KiB | 18.3 µs | 0 B | 0 |  | +13.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/colors/10MiB | 14.2 µs | 0 B | 0 |  | +13.6% ns/op, allocs = | ✅ within (scale 0.78x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/gutter/100KiB | 16.9 µs | 0 B | 0 |  | -13.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/gutter/10MiB | 13.3 µs | 0 B | 0 |  | -6.9% ns/op, allocs = | ✅ within (scale 0.79x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewType/go/100KiB | 36.4 µs | 2.78 KiB | 6 |  | -22.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/go/10MiB | 34.2 µs | 3.22 KiB | 10 |  | +3.9% ns/op, allocs = | ✅ within (scale 0.94x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline/100KiB | 8.18 µs | 1.86 KiB | 6 |  | +19.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline/10MiB | 8.04 µs | 2.29 KiB | 10 |  | +9.1% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap/100KiB | 43.9 µs | 2.27 KiB | 8 |  | +3.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap/10MiB | 56.3 µs | 2.88 KiB | 13 |  | +13.1% ns/op, allocs = | ✅ within (scale 1.28x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/minimap/100KiB | 390 µs | 3.34 KiB | 6 |  | +22.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/minimap/10MiB | 381 µs | 3.78 KiB | 10 |  | +25.3% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap-minimap/100KiB | 503 µs | 3.64 KiB | 20 |  | +2.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap-minimap/10MiB | 507 µs | 4.73 KiB | 31 |  | +6.5% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/colors/100KiB | 41.5 µs | 2.8 KiB | 6 |  | +5.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/colors/10MiB | 33.8 µs | 3.22 KiB | 10 |  | +2.0% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/wrap/100KiB | 29.6 µs | 2.79 KiB | 7 |  | +2.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/wrap/10MiB | 28.7 µs | 3.2 KiB | 10 |  | -5.7% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkEditorViewEnter/go/100KiB | 29.9 µs | 2.77 KiB | 6 |  | -2.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewEnter/go/10MiB | 27 µs | 3.21 KiB | 10 |  | -2.1% ns/op, allocs = | ✅ within (scale 0.90x vs 100KiB <= 2x) |
| BenchmarkEditorViewUndoRedo/go/100KiB | 35.4 µs | 12 B | 0 |  | -2.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewUndoRedo/go/10MiB | 28.1 µs | 9 B | 0 |  | -2.2% ns/op, allocs = | ✅ within (scale 0.79x vs 100KiB <= 2x) |
| BenchmarkEditorViewCaretMove/go/100KiB | 15.6 µs | 32 B | 0 |  | -4.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewCaretMove/go/10MiB | 13.9 µs | 32 B | 0 |  | -3.2% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPageMove/go/100KiB | 15.9 µs | 32 B | 0 |  | -2.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPageMove/go/10MiB | 15.3 µs | 32 B | 0 |  | -1.2% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/go/100KiB | 15.2 µs | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/go/10MiB | 12.3 µs | 0 B | 0 |  | -6.6% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/large-fold/100KiB | 19.1 µs | 0 B | 0 |  | -1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/large-fold/10MiB | 20.8 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 1.09x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaste/go/100KiB | 996 µs | 1.09 MiB | 666 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaste/go/10MiB | 1.01 ms | 1.1 MiB | 727 |  | -11.4% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 2x) |
| BenchmarkEditorViewOpen/go/100KiB | 91.8 µs | 121 KiB | 515 |  | -7.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/go/10MiB | 92 µs | 121 KiB | 514 |  | -7.6% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/java/100KiB | 93.1 µs | 121 KiB | 515 |  | -24.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/java/10MiB | 93.9 µs | 121 KiB | 514 |  | -22.2% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/json/100KiB | 77.5 µs | 120 KiB | 515 |  | -22.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/json/10MiB | 77.7 µs | 119 KiB | 514 |  | -22.6% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/markdown/100KiB | 97.4 µs | 125 KiB | 521 |  | -22.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/markdown/10MiB | 98 µs | 125 KiB | 520 |  | -22.5% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/log/100KiB | 111 µs | 120 KiB | 512 |  | -22.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/log/10MiB | 112 µs | 120 KiB | 512 |  | -22.1% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/mixed/100KiB | 101 µs | 122 KiB | 517 |  | -22.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/mixed/10MiB | 103 µs | 122 KiB | 517 |  | -21.6% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewPrepareReload/go/100KiB | 119 µs | 112 KiB | 69 | MB/s: 858.3 | -14.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/go/10MiB | 5.74 ms | 11 MiB | 5907 | MB/s: 1828 | -10.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/java/100KiB | 110 µs | 112 KiB | 69 | MB/s: 932.4 | -0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/java/10MiB | 5.26 ms | 11 MiB | 5904 | MB/s: 1992 | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/json/100KiB | 128 µs | 112 KiB | 69 | MB/s: 799.1 | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/json/10MiB | 13.9 ms | 10.8 MiB | 5836 | MB/s: 754.8 | +3.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/markdown/100KiB | 82.4 µs | 112 KiB | 70 | MB/s: 1243 | +0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/markdown/10MiB | 3.99 ms | 10.9 MiB | 5993 | MB/s: 2629 | -0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/log/100KiB | 42.7 µs | 112 KiB | 70 | MB/s: 2399 | +0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/log/10MiB | 2.78 ms | 10.9 MiB | 6007 | MB/s: 3769 | -1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/mixed/100KiB | 69.3 µs | 112 KiB | 70 | MB/s: 1477 | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/mixed/10MiB | 4 ms | 10.9 MiB | 6005 | MB/s: 2620 | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewRewrap/go/100KiB | 60.8 µs | 256 B | 15 |  | +0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewRewrap/go/10MiB | 18.3 µs | 152 B | 9 |  | +1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/100KiB | 1.51 ms | 238 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7603 | -2.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/10MiB | 7.7 ms | 11.1 MiB | 6460 | retained-B: 902 KiB, retained/text-byte: 0.08804 | -2.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/100KiB | 1.46 ms | 237 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7594 | -1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/10MiB | 15.6 ms | 10.9 MiB | 6389 | retained-B: 710 KiB, retained/text-byte: 0.06934 | +1.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/100KiB | 1.45 ms | 243 KiB | 630 | retained-B: 78.4 KiB, retained/text-byte: 0.783 | -0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/10MiB | 5.27 ms | 11 MiB | 6552 | retained-B: 836 KiB, retained/text-byte: 0.08162 | -13.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/100KiB | 1.28 ms | 240 KiB | 626 | retained-B: 76.8 KiB, retained/text-byte: 0.7674 | -12.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/10MiB | 4.95 ms | 11 MiB | 6561 | retained-B: 803 KiB, retained/text-byte: 0.07842 | -18.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB | 10.6 ms | 909 KiB | 2792 | edit-delta-B/doc: 188800, retained-B: 358 KiB, retained/text-byte: 3.584 | +27.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB | 72 ms | 3.5 MiB | 2810 | edit-delta-B/doc: 1479000, retained-B: 1.61 MiB, retained/text-byte: 16.44 | -2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB | 2.54 ms | 2.76 MiB | 1230 | edit-delta-B/doc: 920900, retained-B: 974 KiB, retained/text-byte: 9.736 | -24.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB | 6.48 ms | 5.44 MiB | 1263 | edit-delta-B/doc: 2236000, retained-B: 2.26 MiB, retained/text-byte: 23.13 | +9.5% ns/op, allocs = | ⚠️ over: retained-B 2.26 MiB > 2.15 MiB (+5%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB | 3.18 ms | 1.51 MiB | 953 | edit-delta-B/doc: 353500, retained-B: 522 KiB, retained/text-byte: 5.218 | +18.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB | 5.67 ms | 4.17 MiB | 984 | edit-delta-B/doc: 1662000, retained-B: 1.81 MiB, retained/text-byte: 18.55 | +13.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB | 2.86 ms | 1.5 MiB | 936 | edit-delta-B/doc: 464000, retained-B: 528 KiB, retained/text-byte: 5.275 | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB | 5.3 ms | 4.18 MiB | 969 | edit-delta-B/doc: 1778000, retained-B: 1.82 MiB, retained/text-byte: 18.66 | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB | 4.1 ms | 2.6 MiB | 2286 | after-close-B: 30.5 B, edit-delta-B/doc: 232900, retained-B: 373 KiB, retained/text-byte: 3.729 | -2.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB | 7.66 ms | 10.5 MiB | 2349 | after-close-B: 58.5 B, edit-delta-B/doc: 1533000, retained-B: 2.48 MiB, retained/text-byte: 25.36 | +1.3% ns/op, allocs = | ⚠️ over: retained-B 2.48 MiB > 2.15 MiB (+15%) |
| BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB | 16.1 ms | 11.9 MiB | 9714 | edit-delta-B/doc: 220000, retained-B: 10.4 MiB, retained/text-byte: 1.038 | +2.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB | 83.9 ms | 14.5 MiB | 9732 | edit-delta-B/doc: 1511000, retained-B: 9.05 MiB, retained/text-byte: 0.9048 | +5.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB | 108 ms | 258 MiB | 53680 | edit-delta-B/doc: 44650000, retained-B: 43.5 MiB, retained/text-byte: 4.346 | +1.5% ns/op, allocs +1 | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB | 111 ms | 260 MiB | 53716 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.477 | +3.9% ns/op, allocs = | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB | 59.3 ms | 134 MiB | 30112 | edit-delta-B/doc: 33490000, retained-B: 40.3 MiB, retained/text-byte: 4.032 | +1.4% ns/op, allocs = | ⚠️ over: retained-B 40.3 MiB > 17 MiB (+137%) |
| BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB | 62.3 ms | 137 MiB | 30140 | edit-delta-B/doc: 34800000, retained-B: 41.6 MiB, retained/text-byte: 4.163 | +2.9% ns/op, allocs -1 | ⚠️ over: retained-B 41.6 MiB > 17 MiB (+145%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB | 60.4 ms | 134 MiB | 30087 | edit-delta-B/doc: 44640000, retained-B: 43.5 MiB, retained/text-byte: 4.345 | +2.7% ns/op, allocs = | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB | 63.7 ms | 137 MiB | 30119 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.476 | +1.7% ns/op, allocs -1 | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB | 96.4 ms | 218 MiB | 54805 | after-close-B: 805 B, edit-delta-B/doc: 22320000, retained-B: 28.8 MiB, retained/text-byte: 2.884 | +1.8% ns/op, allocs = | ⚠️ over: retained-B 28.8 MiB > 17 MiB (+70%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB | 97.3 ms | 226 MiB | 54862 | after-close-B: 805 B, edit-delta-B/doc: 23620000, retained-B: 31 MiB, retained/text-byte: 3.095 | -1.1% ns/op, allocs +6 | ⚠️ over: retained-B 31 MiB > 17 MiB (+82%) |
| BenchmarkEditorViewReload/go/100KiB | 147 ns | 229 B | 0 |  | -1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewReload/go/10MiB | 181 ns | 229 B | 0 |  | -1.4% ns/op, allocs = | ✅ within (scale 1.23x vs 100KiB <= 2x) |
| BenchmarkEditorViewWrapSettle/100KiB | 323 µs | 199 KiB | 630.5 | frames: 1, gc-pause-max-ns: 84500, max-cpu-ns: 780900, mutex-wait-ns: 1005000, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 727100, worst-ns: 819800 | -1.1% ns/op, allocs +1 | — no budget |
| BenchmarkEditorViewWrapSettle/10MiB | 20.4 ms | 2.51 MiB | 2193 | frames: 1142, gc-pause-max-ns: 0, max-cpu-ns: 317800, mutex-wait-ns: 233500, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 317600, worst-ns: 356500 | -3.7% ns/op, allocs +1 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/100KiB | 379 µs | 193 KiB | 623 | p99-ns: 532800, worst-ns: 784600 | +5.8% ns/op, allocs -7 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/10MiB | 3 ms | 277 KiB | 614 | p99-ns: 328000, worst-ns: 328000 | +2.3% ns/op, allocs -3 | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/100KiB | 173 µs | 638 B | 30 | p99-ns: 351200, worst-ns: 476100 | +1.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/10MiB | 45.8 µs | 617 B | 29 | p99-ns: 103100, worst-ns: 146500 | +8.6% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/100KiB | 54.8 µs | 4.6 KiB | 38.5 | p99-ns: 132800, worst-ns: 381300 | +13.5% ns/op, allocs -17 | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/10MiB | 55 µs | 7.45 KiB | 71.5 | p99-ns: 158900, worst-ns: 453400 | -21.0% ns/op, allocs +1 | — no budget |
| BenchmarkEditorViewWorstFrame/jump/100KiB | 60.1 µs | 2.54 KiB | 15 | p99-ns: 152900, worst-ns: 356000 | -30.2% ns/op, allocs -3 | — no budget |
| BenchmarkEditorViewWorstFrame/jump/10MiB | 43.5 µs | 3.07 KiB | 13 | p99-ns: 101800, worst-ns: 465600 | -5.6% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/fold/100KiB | 36.4 µs | 3.55 KiB | 25 | p99-ns: 91060, worst-ns: 168300 | -0.2% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/fold/10MiB | 32.7 µs | 3.55 KiB | 25.5 | p99-ns: 86710, worst-ns: 163100 | -1.6% ns/op, allocs = | — no budget |

This report never fails the build; overruns are findings to fix or to justify in the PR.

