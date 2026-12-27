189 of 189 benchmarks have a base result
REGRESSION BenchmarkEditorViewPacedFrames/open-wrap/100KiB: 3046 allocs/op, was 3045
REGRESSION BenchmarkEditorViewPacedFrames/scroll/100KiB: 10028 allocs/op, was 10023
REGRESSION BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB: 9733 allocs/op, was 9732
REGRESSION BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB: 30113 allocs/op, was 30112
REGRESSION BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB: 54880 allocs/op, was 54857
REGRESSION BenchmarkEditorViewWrapSettle/10MiB: 8666448 ns/op, 21% above the median 7145166 of the last 1 runs
REGRESSION BenchmarkEditorViewWorstFrame/open-wrap/100KiB: 628 allocs/op, was 627
REGRESSION BenchmarkEditorViewWorstFrame/jump-wrap/10MiB: 76 allocs/op, was 73
REGRESSION BenchmarkEditorViewWorstFrame/jump/100KiB: 68632 ns/op, 62% above the median 42301 of the last 1 runs
REGRESSION BenchmarkEditorViewWorstFrame/jump/100KiB: 17 allocs/op, was 15
REGRESSION BenchmarkEditorViewWorstFrame/fold/10MiB: 31 allocs/op, was 30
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
| BenchmarkEditorRopeBuild/go/100KiB | 9.61 µs | 112 KiB | 69 | MB/s: 10650 | +3.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeBuild/go/10MiB | 707 µs | 10.8 MiB | 5897 | MB/s: 14840 | -6.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/100KiB | 211 ns | 2.47 KiB | 6 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/10MiB | 289 ns | 2.91 KiB | 10 |  | -2.6% ns/op, allocs = | ✅ within (scale 1.37x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineStart/go/100KiB | 279 ns | 0 B | 0 |  | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineStart/go/10MiB | 390 ns | 0 B | 0 |  | +9.4% ns/op, allocs = | ✅ within (scale 1.40x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineOf/go/100KiB | 26.2 ns | 0 B | 0 |  | +2.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineOf/go/10MiB | 52.3 ns | 0 B | 0 |  | +2.1% ns/op, allocs = | ⚠️ over: scale 2.00x vs 100KiB > 2x |
| BenchmarkEditorRopeViewportLines/go/100KiB | 27.2 µs | 0 B | 0 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeViewportLines/go/10MiB | 41.6 µs | 0 B | 0 |  | +1.5% ns/op, allocs = | ✅ within (scale 1.53x vs 100KiB <= 2x) |
| BenchmarkEditorRopeBytes/go/100KiB | 4.05 µs | 104 KiB | 1 | MB/s: 25270 | +4.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeBytes/go/10MiB | 425 µs | 10 MiB | 1 | MB/s: 24660 | -2.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/100KiB | 78.4 µs | 17.6 KiB | 54 |  | -0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/1MiB | 78.1 µs | 18 KiB | 58 |  | -0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/100KiB | 73.6 µs | 16.8 KiB | 58 |  | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/1MiB | 79.3 µs | 17.2 KiB | 62 |  | +7.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/100KiB | 73.9 µs | 10.8 KiB | 170 |  | -0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/1MiB | 73.9 µs | 11.2 KiB | 174 |  | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/100KiB | 76.2 µs | 90.2 KiB | 81 |  | -1.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/10MiB | 83.1 µs | 109 KiB | 84 |  | -1.3% ns/op, allocs = | ✅ within (scale 1.09x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/java/100KiB | 89.5 µs | 109 KiB | 83 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/java/10MiB | 81.3 µs | 93.3 KiB | 81 |  | -0.8% ns/op, allocs = | ✅ within (scale 0.91x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/markdown/100KiB | 78.3 µs | 108 KiB | 224 |  | -0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/markdown/10MiB | 69 µs | 99.5 KiB | 166 |  | -1.5% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportWarm/go/100KiB | 967 ns | 0 B | 0 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/go/10MiB | 1.05 µs | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.08x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/java/100KiB | 1 µs | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/java/10MiB | 974 ns | 0 B | 0 |  | +1.9% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/markdown/100KiB | 905 ns | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/markdown/10MiB | 902 ns | 0 B | 0 |  | +0.9% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/go/100KiB | 2.48 µs | 2.47 KiB | 6 |  | +0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/go/10MiB | 2.63 µs | 2.89 KiB | 10 |  | -0.1% ns/op, allocs = | ✅ within (scale 1.06x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/java/100KiB | 2.41 µs | 2.47 KiB | 6 |  | +3.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/java/10MiB | 2.46 µs | 2.89 KiB | 10 |  | +2.1% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/markdown/100KiB | 2.33 µs | 2.47 KiB | 6 |  | -0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/markdown/10MiB | 2.49 µs | 2.89 KiB | 10 |  | -19.5% ns/op, allocs = | ✅ within (scale 1.07x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/go/100KiB | 35.3 µs | 3.02 KiB | 19 |  | -4.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/go/10MiB | 40.9 µs | 3.48 KiB | 23 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.16x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/java/100KiB | 40.1 µs | 3.03 KiB | 19 |  | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/java/10MiB | 32.5 µs | 3.47 KiB | 23 |  | +0.9% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB | 37.3 µs | 4.73 KiB | 114 |  | +0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB | 32.2 µs | 4.54 KiB | 83 |  | -0.6% ns/op, allocs = | ✅ within (scale 0.86x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxFullPass/go/100KiB | 1.13 ms | 120 KiB | 599 | MB/s: 91.02 | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFullPass/java/100KiB | 1.06 ms | 102 KiB | 573 | MB/s: 96.22 | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFullPass/markdown/100KiB | 601 µs | 96.5 KiB | 1213 | MB/s: 170.5 | +0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/go | 43.9 µs | 78.3 KiB | 92 |  | +2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/java | 45.5 µs | 84.3 KiB | 93 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/markdown | 41.5 µs | 74.9 KiB | 100 |  | -4.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/go/100KiB | 37.5 µs | 35.4 KiB | 157 |  | -5.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/go/10MiB | 5.33 ms | 3.38 MiB | 13853 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/longline/100KiB | 80.9 µs | 608 KiB | 16 |  | -0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewFrameJitter/idle | 11 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 38580, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2337, worst-cpu-ns: 34060, worst-ns: 41750 | -0.2% ns/op, allocs = | — no budget |
| BenchmarkEditorViewFrameJitter/busy | 14.2 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 68440, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2361, worst-cpu-ns: 40960, worst-ns: 684600 | +0.3% ns/op, allocs = | — no budget |
| BenchmarkEditorViewMinimapEdit/type/100KiB | 292 µs | 3.21 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 373.5 | +1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/type/10MiB | 283 µs | 3.88 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | -0.6% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/enter/100KiB | 287 µs | 3.2 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 372.5 | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/enter/10MiB | 285 µs | 3.88 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | -4.0% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/caret/100KiB | 13.8 µs | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/caret/10MiB | 12.8 µs | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | +0.0% ns/op, allocs = | ✅ within (scale 0.93x vs 100KiB <= 2x) |
| BenchmarkEditorViewPacedFrames/open-wrap/100KiB | 243 ms | 1.13 MiB | 3039 | dropped: 0, frames: 30, late-max-ns: 1358000, paint-max-ns: 1070000, wake-max-ns: 1017000 | -0.2% ns/op, allocs +4 | — no budget |
| BenchmarkEditorViewPacedFrames/open-wrap/10MiB | 243 ms | 3.32 MiB | 3734 | dropped: 0, frames: 30, late-max-ns: 1299000, paint-max-ns: 489500, wake-max-ns: 1023000 | -0.3% ns/op, allocs +2 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/100KiB | 993 ms | 3.38 MiB | 10021 | dropped: 0, frames: 120, late-max-ns: 1580000, paint-max-ns: 618100, wake-max-ns: 1036000 | -0.1% ns/op, allocs +13 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/10MiB | 993 ms | 2.47 MiB | 1224 | dropped: 0, frames: 120, late-max-ns: 1485000, paint-max-ns: 539400, wake-max-ns: 1038000 | -0.1% ns/op, allocs -3 | — no budget |
| BenchmarkEditorViewPaint/plain/100KiB | 10.5 µs | 0 B | 0 |  | +1.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/plain/10MiB | 9.21 µs | 0 B | 0 |  | +0.6% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/large-fold/100KiB | 18.1 µs | 0 B | 0 |  | +0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/large-fold/10MiB | 19.4 µs | 0 B | 0 |  | -3.9% ns/op, allocs = | ✅ within (scale 1.07x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/go/100KiB | 13.9 µs | 0 B | 0 |  | +0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/go/10MiB | 11.3 µs | 0 B | 0 |  | +2.2% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/indent-guides/100KiB | 17 µs | 0 B | 0 |  | +1.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/indent-guides/10MiB | 15 µs | 0 B | 0 |  | +2.0% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/java/100KiB | 15.3 µs | 0 B | 0 |  | +3.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/java/10MiB | 11.3 µs | 0 B | 0 |  | +2.0% ns/op, allocs = | ✅ within (scale 0.74x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/wrap/100KiB | 14 µs | 0 B | 0 |  | +2.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/wrap/10MiB | 11.4 µs | 0 B | 0 |  | +1.7% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/minimap/100KiB | 13.8 µs | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/minimap/10MiB | 11.2 µs | 0 B | 0 |  | -0.6% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline/100KiB | 3.92 µs | 0 B | 0 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline/10MiB | 3.94 µs | 0 B | 0 |  | -0.8% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline-wrap/100KiB | 27.2 µs | 0 B | 0 |  | -0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline-wrap/10MiB | 31.1 µs | 0 B | 0 |  | -0.4% ns/op, allocs = | ✅ within (scale 1.14x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/cjk/100KiB | 17.4 µs | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/cjk/10MiB | 14.4 µs | 0 B | 0 |  | -0.1% ns/op, allocs = | ✅ within (scale 0.83x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/mixed/100KiB | 18.5 µs | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/mixed/10MiB | 19.4 µs | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/selection/100KiB | 13.9 µs | 0 B | 0 |  | +0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/selection/10MiB | 11.3 µs | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/markers/100KiB | 19.1 µs | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/markers/10MiB | 15.7 µs | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/colors/100KiB | 14.5 µs | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/colors/10MiB | 11.6 µs | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 0.80x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/gutter/100KiB | 15.7 µs | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/gutter/10MiB | 12.8 µs | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewType/go/100KiB | 34.3 µs | 2.79 KiB | 6 |  | -1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/go/10MiB | 27.8 µs | 3.2 KiB | 10 |  | -6.2% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline/100KiB | 6.27 µs | 1.84 KiB | 6 |  | -1.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline/10MiB | 6.89 µs | 2.29 KiB | 10 |  | -1.2% ns/op, allocs = | ✅ within (scale 1.10x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap/100KiB | 37.2 µs | 2.27 KiB | 8 |  | -0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap/10MiB | 44 µs | 2.88 KiB | 13 |  | -0.9% ns/op, allocs = | ✅ within (scale 1.18x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/minimap/100KiB | 285 µs | 3.14 KiB | 6 |  | -1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/minimap/10MiB | 278 µs | 3.81 KiB | 10 |  | -0.5% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap-minimap/100KiB | 396 µs | 3.63 KiB | 20 |  | -1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap-minimap/10MiB | 409 µs | 4.57 KiB | 31 |  | -0.8% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/colors/100KiB | 36.1 µs | 2.79 KiB | 6 |  | -1.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/colors/10MiB | 30.4 µs | 3.21 KiB | 10 |  | -2.2% ns/op, allocs = | ✅ within (scale 0.84x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/wrap/100KiB | 26.6 µs | 2.77 KiB | 7 |  | -1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/wrap/10MiB | 27.5 µs | 3.21 KiB | 10 |  | -0.0% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkEditorViewEnter/go/100KiB | 28.5 µs | 2.77 KiB | 6 |  | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewEnter/go/10MiB | 25.7 µs | 3.2 KiB | 10 |  | -0.4% ns/op, allocs = | ✅ within (scale 0.90x vs 100KiB <= 2x) |
| BenchmarkEditorViewUndoRedo/go/100KiB | 34.4 µs | 11 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewUndoRedo/go/10MiB | 27.4 µs | 9 B | 0 |  | -0.1% ns/op, allocs = | ✅ within (scale 0.80x vs 100KiB <= 2x) |
| BenchmarkEditorViewCaretMove/go/100KiB | 14.6 µs | 32 B | 0 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewCaretMove/go/10MiB | 13 µs | 32 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPageMove/go/100KiB | 14.7 µs | 32 B | 0 |  | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPageMove/go/10MiB | 14.3 µs | 32 B | 0 |  | -1.7% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/go/100KiB | 14 µs | 0 B | 0 |  | -1.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/go/10MiB | 11.5 µs | 0 B | 0 |  | -1.5% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/large-fold/100KiB | 17.9 µs | 0 B | 0 |  | -1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/large-fold/10MiB | 19.3 µs | 0 B | 0 |  | -1.3% ns/op, allocs = | ✅ within (scale 1.08x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaste/go/100KiB | 896 µs | 1.09 MiB | 666 |  | -2.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaste/go/10MiB | 925 µs | 1.1 MiB | 727 |  | -1.5% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkEditorViewOpen/go/100KiB | 83 µs | 121 KiB | 515 |  | -3.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/go/10MiB | 83.2 µs | 121 KiB | 514 |  | -7.0% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/java/100KiB | 84.9 µs | 121 KiB | 515 |  | -4.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/java/10MiB | 85.2 µs | 121 KiB | 514 |  | -3.0% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/json/100KiB | 70.1 µs | 120 KiB | 515 |  | -4.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/json/10MiB | 70.3 µs | 119 KiB | 514 |  | -3.6% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/markdown/100KiB | 89.4 µs | 125 KiB | 521 |  | -5.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/markdown/10MiB | 89.2 µs | 125 KiB | 520 |  | -6.3% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/log/100KiB | 102 µs | 120 KiB | 512 |  | -6.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/log/10MiB | 103 µs | 120 KiB | 512 |  | -5.6% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/mixed/100KiB | 92.7 µs | 122 KiB | 517 |  | -3.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/mixed/10MiB | 92.9 µs | 122 KiB | 517 |  | -5.4% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewPrepareReload/go/100KiB | 109 µs | 112 KiB | 69 | MB/s: 941.7 | -2.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/go/10MiB | 5.04 ms | 11 MiB | 5907 | MB/s: 2081 | -2.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/java/100KiB | 103 µs | 112 KiB | 69 | MB/s: 993.2 | -1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/java/10MiB | 4.69 ms | 11 MiB | 5904 | MB/s: 2237 | -2.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/json/100KiB | 123 µs | 112 KiB | 69 | MB/s: 829.6 | -1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/json/10MiB | 12.6 ms | 10.8 MiB | 5836 | MB/s: 829.2 | -2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/markdown/100KiB | 77 µs | 112 KiB | 70 | MB/s: 1332 | -2.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/markdown/10MiB | 3.47 ms | 10.9 MiB | 5993 | MB/s: 3020 | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/log/100KiB | 39.5 µs | 112 KiB | 70 | MB/s: 2597 | -2.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/log/10MiB | 2.28 ms | 10.9 MiB | 6007 | MB/s: 4593 | -3.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/mixed/100KiB | 65.1 µs | 112 KiB | 70 | MB/s: 1574 | -3.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/mixed/10MiB | 3.44 ms | 10.9 MiB | 6005 | MB/s: 3053 | -5.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewRewrap/go/100KiB | 58.7 µs | 256 B | 15 |  | -2.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewRewrap/go/10MiB | 17.4 µs | 152 B | 9 |  | -1.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/100KiB | 1.38 ms | 239 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7603 | -1.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/10MiB | 6.68 ms | 11.1 MiB | 6460 | retained-B: 902 KiB, retained/text-byte: 0.08804 | +2.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/100KiB | 1.38 ms | 238 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7594 | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/10MiB | 14.2 ms | 10.9 MiB | 6389 | retained-B: 710 KiB, retained/text-byte: 0.06934 | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/100KiB | 1.33 ms | 244 KiB | 630 | retained-B: 78.4 KiB, retained/text-byte: 0.783 | -3.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/10MiB | 4.99 ms | 11 MiB | 6552 | retained-B: 836 KiB, retained/text-byte: 0.08163 | +0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/100KiB | 1.37 ms | 241 KiB | 626 | retained-B: 76.8 KiB, retained/text-byte: 0.7674 | -0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/10MiB | 5.37 ms | 11 MiB | 6561 | retained-B: 803 KiB, retained/text-byte: 0.07842 | +7.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB | 7.56 ms | 910 KiB | 2792 | edit-delta-B/doc: 188800, retained-B: 359 KiB, retained/text-byte: 3.589 | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB | 71.4 ms | 3.5 MiB | 2810 | edit-delta-B/doc: 1479000, retained-B: 1.61 MiB, retained/text-byte: 16.44 | +2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB | 2.87 ms | 2.76 MiB | 1230 | edit-delta-B/doc: 920900, retained-B: 974 KiB, retained/text-byte: 9.736 | +11.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB | 5.3 ms | 5.44 MiB | 1263 | edit-delta-B/doc: 2236000, retained-B: 2.26 MiB, retained/text-byte: 23.13 | +7.2% ns/op, allocs = | ⚠️ over: retained-B 2.26 MiB > 2.15 MiB (+5%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB | 2.52 ms | 1.51 MiB | 953 | edit-delta-B/doc: 353500, retained-B: 522 KiB, retained/text-byte: 5.221 | +4.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB | 4.57 ms | 4.17 MiB | 984 | edit-delta-B/doc: 1662000, retained-B: 1.81 MiB, retained/text-byte: 18.55 | +8.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB | 2.59 ms | 1.5 MiB | 936 | edit-delta-B/doc: 464000, retained-B: 528 KiB, retained/text-byte: 5.275 | +11.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB | 4.71 ms | 4.18 MiB | 969 | edit-delta-B/doc: 1778000, retained-B: 1.82 MiB, retained/text-byte: 18.66 | +5.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB | 3.78 ms | 2.6 MiB | 2286 | after-close-B: 44.8 B, edit-delta-B/doc: 232900, retained-B: 373 KiB, retained/text-byte: 3.729 | +9.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB | 6.51 ms | 10.5 MiB | 2349 | after-close-B: 71.2 B, edit-delta-B/doc: 1533000, retained-B: 2.48 MiB, retained/text-byte: 25.36 | +9.6% ns/op, allocs = | ⚠️ over: retained-B 2.48 MiB > 2.15 MiB (+15%) |
| BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB | 14.8 ms | 11.9 MiB | 9714 | edit-delta-B/doc: 220000, retained-B: 10.4 MiB, retained/text-byte: 1.043 | +5.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB | 76.8 ms | 14.5 MiB | 9732 | edit-delta-B/doc: 1511000, retained-B: 9.05 MiB, retained/text-byte: 0.9048 | +2.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB | 95.1 ms | 258 MiB | 53683 | edit-delta-B/doc: 44650000, retained-B: 43.5 MiB, retained/text-byte: 4.346 | +4.3% ns/op, allocs = | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB | 96 ms | 260 MiB | 53716 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.477 | +2.3% ns/op, allocs = | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB | 51.1 ms | 134 MiB | 30112 | edit-delta-B/doc: 33490000, retained-B: 40.3 MiB, retained/text-byte: 4.032 | +2.1% ns/op, allocs = | ⚠️ over: retained-B 40.3 MiB > 17 MiB (+137%) |
| BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB | 53 ms | 137 MiB | 30143 | edit-delta-B/doc: 34800000, retained-B: 41.6 MiB, retained/text-byte: 4.163 | +1.6% ns/op, allocs +1 | ⚠️ over: retained-B 41.6 MiB > 17 MiB (+145%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB | 52.3 ms | 134 MiB | 30087 | edit-delta-B/doc: 44640000, retained-B: 43.5 MiB, retained/text-byte: 4.345 | +2.9% ns/op, allocs = | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB | 54.9 ms | 137 MiB | 30120 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.476 | +3.1% ns/op, allocs = | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB | 89.5 ms | 218 MiB | 54790 | after-close-B: 805 B, edit-delta-B/doc: 22320000, retained-B: 28.8 MiB, retained/text-byte: 2.884 | +8.9% ns/op, allocs +7 | ⚠️ over: retained-B 28.8 MiB > 17 MiB (+70%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB | 90.5 ms | 226 MiB | 54856 | after-close-B: 768 B, edit-delta-B/doc: 23620000, retained-B: 31 MiB, retained/text-byte: 3.095 | +5.9% ns/op, allocs +1 | ⚠️ over: retained-B 31 MiB > 17 MiB (+82%) |
| BenchmarkEditorViewReload/go/100KiB | 146 ns | 229 B | 0 |  | +1.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewReload/go/10MiB | 183 ns | 229 B | 0 |  | +2.7% ns/op, allocs = | ✅ within (scale 1.25x vs 100KiB <= 2x) |
| BenchmarkEditorViewWrapSettle/100KiB | 304 µs | 201 KiB | 633 | frames: 1, gc-pause-max-ns: 55330, max-cpu-ns: 488400, mutex-wait-ns: 857500, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 488400, worst-ns: 579300 | +8.8% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWrapSettle/10MiB | 8.67 ms | 2.51 MiB | 2207 | frames: 367.2, gc-pause-max-ns: 103500, max-cpu-ns: 345400, mutex-wait-ns: 426500, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0.5, sched-wait-over-5ms: 0, worst-cpu-ns: 34770, worst-ns: 2442000 | +21.3% ns/op, allocs +2 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/100KiB | 352 µs | 198 KiB | 627 | p99-ns: 350000, worst-ns: 606600 | +2.8% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/10MiB | 2.94 ms | 278 KiB | 615.5 | p99-ns: 289300, worst-ns: 289300 | +5.1% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/100KiB | 169 µs | 639 B | 30 | p99-ns: 269200, worst-ns: 653200 | +2.4% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/10MiB | 42.9 µs | 620 B | 29 | p99-ns: 90190, worst-ns: 317000 | -4.5% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/100KiB | 49.3 µs | 4.55 KiB | 34.5 | p99-ns: 143800, worst-ns: 663200 | +6.5% ns/op, allocs -45 | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/10MiB | 50.5 µs | 7.26 KiB | 76 | p99-ns: 190300, worst-ns: 1085000 | +14.1% ns/op, allocs +5 | — no budget |
| BenchmarkEditorViewWorstFrame/jump/100KiB | 68.6 µs | 2.51 KiB | 14.5 | p99-ns: 356100, worst-ns: 5148000 | +62.2% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/jump/10MiB | 32.3 µs | 2.74 KiB | 13 | p99-ns: 41880, worst-ns: 73350 | -2.2% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/fold/100KiB | 37.3 µs | 3.94 KiB | 34.5 | p99-ns: 55710, worst-ns: 153100 | -5.4% ns/op, allocs -6 | — no budget |
| BenchmarkEditorViewWorstFrame/fold/10MiB | 28.8 µs | 3.74 KiB | 30 | p99-ns: 46710, worst-ns: 174800 | -2.9% ns/op, allocs = | — no budget |

This report never fails the build; overruns are findings to fix or to justify in the PR.

