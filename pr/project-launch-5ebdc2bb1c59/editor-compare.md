189 of 189 benchmarks have a base result
REGRESSION BenchmarkEditorViewPacedFrames/open-wrap/100KiB: 3045 allocs/op, was 3042
REGRESSION BenchmarkEditorViewPacedFrames/scroll/10MiB: 1260 allocs/op, was 1227
REGRESSION BenchmarkEditorViewPrepareReload/json/100KiB: 195957 ns/op, 58% above the median 123880 of the last 1 runs
REGRESSION BenchmarkEditorViewWrapSettle/100KiB: 636 allocs/op, was 635
REGRESSION BenchmarkEditorViewWorstFrame/jump-wrap/100KiB: 77 allocs/op, was 76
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
| BenchmarkEditorRopeBuild/go/100KiB | 8.9 µs | 112 KiB | 69 | MB/s: 11510 | -5.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeBuild/go/10MiB | 720 µs | 10.8 MiB | 5897 | MB/s: 14560 | +5.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/100KiB | 214 ns | 2.47 KiB | 6 |  | +6.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/10MiB | 302 ns | 2.91 KiB | 10 |  | +3.6% ns/op, allocs = | ✅ within (scale 1.41x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineStart/go/100KiB | 283 ns | 0 B | 0 |  | +9.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineStart/go/10MiB | 365 ns | 0 B | 0 |  | +7.0% ns/op, allocs = | ✅ within (scale 1.29x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineOf/go/100KiB | 26.1 ns | 0 B | 0 |  | +5.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineOf/go/10MiB | 52.7 ns | 0 B | 0 |  | +4.9% ns/op, allocs = | ⚠️ over: scale 2.02x vs 100KiB > 2x |
| BenchmarkEditorRopeViewportLines/go/100KiB | 27.4 µs | 0 B | 0 |  | +8.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeViewportLines/go/10MiB | 41.5 µs | 0 B | 0 |  | +9.0% ns/op, allocs = | ✅ within (scale 1.52x vs 100KiB <= 2x) |
| BenchmarkEditorRopeBytes/go/100KiB | 3.86 µs | 104 KiB | 1 | MB/s: 26540 | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeBytes/go/10MiB | 439 µs | 10 MiB | 1 | MB/s: 23900 | +2.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/100KiB | 78.8 µs | 17.6 KiB | 54 |  | +2.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/1MiB | 78.5 µs | 18 KiB | 58 |  | +2.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/100KiB | 74.2 µs | 16.8 KiB | 58 |  | +2.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/1MiB | 74.4 µs | 17.2 KiB | 62 |  | +3.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/100KiB | 73.7 µs | 10.8 KiB | 170 |  | +1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/1MiB | 73.9 µs | 11.2 KiB | 174 |  | +1.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/100KiB | 82.3 µs | 90.2 KiB | 81 |  | +9.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/10MiB | 86.7 µs | 109 KiB | 84 |  | +5.3% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/java/100KiB | 92.2 µs | 109 KiB | 83 |  | +6.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/java/10MiB | 82.6 µs | 93.3 KiB | 81 |  | +3.4% ns/op, allocs = | ✅ within (scale 0.90x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/markdown/100KiB | 78.3 µs | 108 KiB | 224 |  | +1.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/markdown/10MiB | 69.9 µs | 99.5 KiB | 166 |  | +1.8% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportWarm/go/100KiB | 988 ns | 0 B | 0 |  | +2.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/go/10MiB | 1.04 µs | 0 B | 0 |  | +0.8% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/java/100KiB | 1 µs | 0 B | 0 |  | +1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/java/10MiB | 962 ns | 0 B | 0 |  | +1.9% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/markdown/100KiB | 895 ns | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/markdown/10MiB | 885 ns | 0 B | 0 |  | -0.7% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/go/100KiB | 2.48 µs | 2.47 KiB | 6 |  | +3.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/go/10MiB | 2.62 µs | 2.89 KiB | 10 |  | +2.6% ns/op, allocs = | ✅ within (scale 1.06x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/java/100KiB | 2.33 µs | 2.47 KiB | 6 |  | +3.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/java/10MiB | 2.44 µs | 2.89 KiB | 10 |  | +1.4% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/markdown/100KiB | 2.37 µs | 2.47 KiB | 6 |  | +2.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeInLine/markdown/10MiB | 2.45 µs | 2.89 KiB | 10 |  | +2.3% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/go/100KiB | 35.4 µs | 3.02 KiB | 19 |  | +1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/go/10MiB | 40.5 µs | 3.48 KiB | 23 |  | +1.9% ns/op, allocs = | ✅ within (scale 1.15x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/java/100KiB | 40.3 µs | 3.03 KiB | 19 |  | +2.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/java/10MiB | 32.4 µs | 3.47 KiB | 23 |  | +2.0% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB | 36.6 µs | 4.73 KiB | 114 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB | 32.1 µs | 4.54 KiB | 83 |  | +0.4% ns/op, allocs = | ✅ within (scale 0.87x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxFullPass/go/100KiB | 1.12 ms | 120 KiB | 599 | MB/s: 91.65 | +1.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFullPass/java/100KiB | 1.06 ms | 102 KiB | 573 | MB/s: 96.45 | +1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFullPass/markdown/100KiB | 593 µs | 96.5 KiB | 1213 | MB/s: 172.9 | +0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/go | 42.3 µs | 78.3 KiB | 92 |  | +0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/java | 45.3 µs | 84.3 KiB | 93 |  | +2.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxFirstUse/markdown | 41.7 µs | 74.9 KiB | 100 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/go/100KiB | 38.1 µs | 35.4 KiB | 157 |  | +3.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/go/10MiB | 5.26 ms | 3.38 MiB | 13853 |  | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxSemanticBuild/longline/100KiB | 81.9 µs | 608 KiB | 16 |  | +3.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewFrameJitter/idle | 11 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 38750, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2338, worst-cpu-ns: 38750, worst-ns: 46250 | +0.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewFrameJitter/busy | 13.8 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 73350, mutex-wait-ns: 8664, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.232, worst-cpu-ns: 44810, worst-ns: 173000 | -1.0% ns/op, allocs = | — no budget |
| BenchmarkEditorViewMinimapEdit/type/100KiB | 285 µs | 3.2 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 373.5 | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/type/10MiB | 285 µs | 3.88 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | +1.4% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/enter/100KiB | 287 µs | 3.2 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 372.5 | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/enter/10MiB | 287 µs | 3.9 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | +1.3% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/caret/100KiB | 13.8 µs | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | +0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/caret/10MiB | 12.7 µs | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | +0.9% ns/op, allocs = | ✅ within (scale 0.92x vs 100KiB <= 2x) |
| BenchmarkEditorViewPacedFrames/open-wrap/100KiB | 243 ms | 1.12 MiB | 3038 | dropped: 0, frames: 30, late-max-ns: 2246000, paint-max-ns: 1145000, wake-max-ns: 2013000 | -0.3% ns/op, allocs +25 | — no budget |
| BenchmarkEditorViewPacedFrames/open-wrap/10MiB | 244 ms | 3.32 MiB | 3733 | dropped: 0, frames: 30, late-max-ns: 2220000, paint-max-ns: 555700, wake-max-ns: 2027000 | -0.0% ns/op, allocs +4 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/100KiB | 993 ms | 3.37 MiB | 9999 | dropped: 0, frames: 120, late-max-ns: 2327000, paint-max-ns: 634000, wake-max-ns: 2040000 | -0.1% ns/op, allocs -26 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/10MiB | 993 ms | 2.47 MiB | 1224 | dropped: 0, frames: 120, late-max-ns: 2304000, paint-max-ns: 525000, wake-max-ns: 2043000 | -0.1% ns/op, allocs +2 | — no budget |
| BenchmarkEditorViewPaint/plain/100KiB | 10.4 µs | 0 B | 0 |  | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/plain/10MiB | 9.13 µs | 0 B | 0 |  | +0.8% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/large-fold/100KiB | 17.8 µs | 0 B | 0 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/large-fold/10MiB | 19.2 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 1.08x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/go/100KiB | 13.8 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/go/10MiB | 11.1 µs | 0 B | 0 |  | +0.9% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/indent-guides/100KiB | 16.8 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/indent-guides/10MiB | 14.8 µs | 0 B | 0 |  | +0.9% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/java/100KiB | 15.2 µs | 0 B | 0 |  | +1.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/java/10MiB | 11.2 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 0.74x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/wrap/100KiB | 13.6 µs | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/wrap/10MiB | 11.3 µs | 0 B | 0 |  | +1.0% ns/op, allocs = | ✅ within (scale 0.83x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/minimap/100KiB | 13.8 µs | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/minimap/10MiB | 11.3 µs | 0 B | 0 |  | +0.8% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline/100KiB | 3.94 µs | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline/10MiB | 3.96 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline-wrap/100KiB | 27.3 µs | 0 B | 0 |  | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline-wrap/10MiB | 31.1 µs | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within (scale 1.14x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/cjk/100KiB | 17.4 µs | 0 B | 0 |  | 0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/cjk/10MiB | 14.5 µs | 0 B | 0 |  | +0.6% ns/op, allocs = | ✅ within (scale 0.83x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/mixed/100KiB | 18.4 µs | 0 B | 0 |  | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/mixed/10MiB | 19.6 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 1.06x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/selection/100KiB | 14 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/selection/10MiB | 11.4 µs | 0 B | 0 |  | +1.1% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/markers/100KiB | 19.2 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/markers/10MiB | 15.8 µs | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/colors/100KiB | 14.6 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/colors/10MiB | 11.7 µs | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 0.80x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/gutter/100KiB | 15.7 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/gutter/10MiB | 13 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within (scale 0.82x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewType/go/100KiB | 34.4 µs | 2.79 KiB | 6 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/go/10MiB | 28 µs | 3.2 KiB | 10 |  | +0.8% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline/100KiB | 6.31 µs | 1.84 KiB | 6 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline/10MiB | 6.96 µs | 2.28 KiB | 10 |  | +0.8% ns/op, allocs = | ✅ within (scale 1.10x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap/100KiB | 37.4 µs | 2.26 KiB | 8 |  | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap/10MiB | 44.2 µs | 2.88 KiB | 13 |  | -0.2% ns/op, allocs = | ✅ within (scale 1.18x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/minimap/100KiB | 283 µs | 3.15 KiB | 6 |  | +1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/minimap/10MiB | 278 µs | 3.81 KiB | 10 |  | +0.8% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap-minimap/100KiB | 398 µs | 3.63 KiB | 20 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap-minimap/10MiB | 410 µs | 4.57 KiB | 31 |  | -0.0% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/colors/100KiB | 36.3 µs | 2.79 KiB | 6 |  | +0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/colors/10MiB | 30.5 µs | 3.21 KiB | 10 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.84x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/wrap/100KiB | 26.9 µs | 2.78 KiB | 7 |  | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/wrap/10MiB | 27.5 µs | 3.21 KiB | 10 |  | -0.3% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 2x) |
| BenchmarkEditorViewEnter/go/100KiB | 28.8 µs | 2.77 KiB | 6 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewEnter/go/10MiB | 25.9 µs | 3.2 KiB | 10 |  | +0.4% ns/op, allocs = | ✅ within (scale 0.90x vs 100KiB <= 2x) |
| BenchmarkEditorViewUndoRedo/go/100KiB | 34.8 µs | 11 B | 0 |  | +1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewUndoRedo/go/10MiB | 27.4 µs | 9 B | 0 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.79x vs 100KiB <= 2x) |
| BenchmarkEditorViewCaretMove/go/100KiB | 14.7 µs | 32 B | 0 |  | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewCaretMove/go/10MiB | 13.1 µs | 32 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 0.89x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPageMove/go/100KiB | 14.8 µs | 32 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPageMove/go/10MiB | 14.4 µs | 32 B | 0 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/go/100KiB | 14.2 µs | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/go/10MiB | 11.6 µs | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/large-fold/100KiB | 18.1 µs | 0 B | 0 |  | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/large-fold/10MiB | 19.3 µs | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.07x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaste/go/100KiB | 905 µs | 1.09 MiB | 666 |  | +1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaste/go/10MiB | 936 µs | 1.1 MiB | 727 |  | +1.7% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkEditorViewOpen/go/100KiB | 84.2 µs | 121 KiB | 515 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/go/10MiB | 84.2 µs | 121 KiB | 514 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/java/100KiB | 86.2 µs | 121 KiB | 515 |  | +0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/java/10MiB | 86.3 µs | 121 KiB | 514 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/json/100KiB | 71.1 µs | 120 KiB | 515 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/json/10MiB | 71.3 µs | 119 KiB | 514 |  | -0.1% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/markdown/100KiB | 90 µs | 125 KiB | 521 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/markdown/10MiB | 90.4 µs | 125 KiB | 520 |  | -0.0% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/log/100KiB | 103 µs | 120 KiB | 512 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/log/10MiB | 104 µs | 120 KiB | 512 |  | -0.2% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/mixed/100KiB | 93.9 µs | 122 KiB | 517 |  | +0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewOpen/mixed/10MiB | 94.3 µs | 122 KiB | 517 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 4x) |
| BenchmarkEditorViewPrepareReload/go/100KiB | 109 µs | 112 KiB | 69 | MB/s: 935.6 | +2.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/go/10MiB | 5.09 ms | 11 MiB | 5907 | MB/s: 2061 | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/java/100KiB | 103 µs | 112 KiB | 69 | MB/s: 990.9 | +1.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/java/10MiB | 4.73 ms | 11 MiB | 5904 | MB/s: 2218 | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/json/100KiB | 196 µs | 112 KiB | 69 | MB/s: 522.8 | +58.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/json/10MiB | 12.8 ms | 10.8 MiB | 5836 | MB/s: 819.2 | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/markdown/100KiB | 78.4 µs | 112 KiB | 70 | MB/s: 1307 | -2.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/markdown/10MiB | 3.46 ms | 10.9 MiB | 5993 | MB/s: 3027 | -3.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/log/100KiB | 39.9 µs | 112 KiB | 70 | MB/s: 2567 | +1.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/log/10MiB | 2.3 ms | 10.9 MiB | 6007 | MB/s: 4562 | -0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/mixed/100KiB | 65.3 µs | 112 KiB | 70 | MB/s: 1570 | +1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPrepareReload/mixed/10MiB | 3.49 ms | 10.9 MiB | 6005 | MB/s: 3006 | +1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewRewrap/go/100KiB | 58.5 µs | 255 B | 15 |  | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewRewrap/go/10MiB | 17.4 µs | 151 B | 9 |  | +0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/100KiB | 1.39 ms | 239 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7603 | -1.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/10MiB | 6.69 ms | 11.1 MiB | 6460 | retained-B: 902 KiB, retained/text-byte: 0.08804 | +1.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/100KiB | 1.46 ms | 238 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7594 | +5.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/10MiB | 14.4 ms | 10.9 MiB | 6389 | retained-B: 710 KiB, retained/text-byte: 0.06934 | +1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/100KiB | 1.37 ms | 244 KiB | 630 | retained-B: 78.4 KiB, retained/text-byte: 0.783 | +0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/10MiB | 5.02 ms | 11 MiB | 6552 | retained-B: 836 KiB, retained/text-byte: 0.08162 | +1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/100KiB | 1.38 ms | 241 KiB | 626 | retained-B: 76.8 KiB, retained/text-byte: 0.7674 | +2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/10MiB | 5.03 ms | 11 MiB | 6561 | retained-B: 803 KiB, retained/text-byte: 0.07842 | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB | 7.64 ms | 910 KiB | 2792 | edit-delta-B/doc: 188800, retained-B: 359 KiB, retained/text-byte: 3.589 | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB | 70.1 ms | 3.5 MiB | 2810 | edit-delta-B/doc: 1479000, retained-B: 1.61 MiB, retained/text-byte: 16.44 | +0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB | 2.59 ms | 2.76 MiB | 1230 | edit-delta-B/doc: 920900, retained-B: 974 KiB, retained/text-byte: 9.736 | -0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB | 4.99 ms | 5.44 MiB | 1263 | edit-delta-B/doc: 2236000, retained-B: 2.26 MiB, retained/text-byte: 23.13 | -0.4% ns/op, allocs = | ⚠️ over: retained-B 2.26 MiB > 2.15 MiB (+5%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB | 2.44 ms | 1.51 MiB | 953 | edit-delta-B/doc: 353500, retained-B: 522 KiB, retained/text-byte: 5.221 | +5.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB | 4.23 ms | 4.17 MiB | 984 | edit-delta-B/doc: 1662000, retained-B: 1.81 MiB, retained/text-byte: 18.55 | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB | 2.32 ms | 1.5 MiB | 936 | edit-delta-B/doc: 464000, retained-B: 528 KiB, retained/text-byte: 5.275 | -2.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB | 4.5 ms | 4.18 MiB | 969 | edit-delta-B/doc: 1778000, retained-B: 1.82 MiB, retained/text-byte: 18.66 | +0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB | 3.42 ms | 2.6 MiB | 2286 | after-close-B: 43.6 B, edit-delta-B/doc: 232900, retained-B: 373 KiB, retained/text-byte: 3.729 | +1.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB | 6.01 ms | 10.5 MiB | 2349 | after-close-B: 67.5 B, edit-delta-B/doc: 1533000, retained-B: 2.48 MiB, retained/text-byte: 25.36 | -1.0% ns/op, allocs = | ⚠️ over: retained-B 2.48 MiB > 2.15 MiB (+15%) |
| BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB | 14.1 ms | 11.9 MiB | 9714 | edit-delta-B/doc: 220000, retained-B: 10.5 MiB, retained/text-byte: 1.045 | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB | 75.1 ms | 14.5 MiB | 9732 | edit-delta-B/doc: 1511000, retained-B: 9.05 MiB, retained/text-byte: 0.9048 | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB | 91.9 ms | 258 MiB | 53683 | edit-delta-B/doc: 44650000, retained-B: 43.5 MiB, retained/text-byte: 4.346 | -4.4% ns/op, allocs = | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB | 95.4 ms | 260 MiB | 53716 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.477 | -0.7% ns/op, allocs = | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB | 51.5 ms | 134 MiB | 30112 | edit-delta-B/doc: 33490000, retained-B: 40.3 MiB, retained/text-byte: 4.032 | +1.6% ns/op, allocs = | ⚠️ over: retained-B 40.3 MiB > 17 MiB (+137%) |
| BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB | 53.2 ms | 137 MiB | 30143 | edit-delta-B/doc: 34800000, retained-B: 41.6 MiB, retained/text-byte: 4.163 | -0.6% ns/op, allocs +1 | ⚠️ over: retained-B 41.6 MiB > 17 MiB (+145%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB | 51.8 ms | 134 MiB | 30087 | edit-delta-B/doc: 44640000, retained-B: 43.5 MiB, retained/text-byte: 4.345 | +0.8% ns/op, allocs = | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB | 54.8 ms | 137 MiB | 30120 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.476 | +1.9% ns/op, allocs -1 | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB | 83.4 ms | 218 MiB | 54792 | after-close-B: 787 B, edit-delta-B/doc: 22320000, retained-B: 28.8 MiB, retained/text-byte: 2.884 | -0.5% ns/op, allocs -1 | ⚠️ over: retained-B 28.8 MiB > 17 MiB (+70%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB | 87.5 ms | 226 MiB | 54843 | after-close-B: 768 B, edit-delta-B/doc: 23620000, retained-B: 31 MiB, retained/text-byte: 3.095 | +0.6% ns/op, allocs -13 | ⚠️ over: retained-B 31 MiB > 17 MiB (+82%) |
| BenchmarkEditorViewReload/go/100KiB | 142 ns | 229 B | 0 |  | -1.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewReload/go/10MiB | 176 ns | 229 B | 0 |  | -0.4% ns/op, allocs = | ✅ within (scale 1.24x vs 100KiB <= 2x) |
| BenchmarkEditorViewWrapSettle/100KiB | 285 µs | 202 KiB | 635 | frames: 1, gc-pause-max-ns: 108500, max-cpu-ns: 410100, mutex-wait-ns: 691300, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 387800, worst-ns: 520300 | +2.1% ns/op, allocs +3 | — no budget |
| BenchmarkEditorViewWrapSettle/10MiB | 7.05 ms | 2.51 MiB | 2206 | frames: 369.6, gc-pause-max-ns: 89830, max-cpu-ns: 202200, mutex-wait-ns: 242000, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 200000, worst-ns: 220300 | -2.1% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/100KiB | 347 µs | 198 KiB | 626 | p99-ns: 325400, worst-ns: 542100 | +0.9% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/10MiB | 2.8 ms | 278 KiB | 616 | p99-ns: 198900, worst-ns: 198900 | -0.2% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/100KiB | 167 µs | 638 B | 30 | p99-ns: 222200, worst-ns: 275400 | +3.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/10MiB | 44.8 µs | 622 B | 29 | p99-ns: 51520, worst-ns: 120900 | +1.3% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/100KiB | 53.7 µs | 5.19 KiB | 75 | p99-ns: 76600, worst-ns: 238500 | +1.5% ns/op, allocs +3 | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/10MiB | 49.5 µs | 7.21 KiB | 71 | p99-ns: 94250, worst-ns: 324300 | +2.7% ns/op, allocs +1 | — no budget |
| BenchmarkEditorViewWorstFrame/jump/100KiB | 46.1 µs | 2.11 KiB | 15 | p99-ns: 70230, worst-ns: 178300 | -0.8% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/jump/10MiB | 34 µs | 2.75 KiB | 13 | p99-ns: 44710, worst-ns: 146800 | +0.8% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/fold/100KiB | 35.8 µs | 3.7 KiB | 29 | p99-ns: 53850, worst-ns: 137100 | -0.1% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/fold/10MiB | 29.7 µs | 3.73 KiB | 30 | p99-ns: 48130, worst-ns: 122400 | -0.0% ns/op, allocs = | — no budget |

This report never fails the build; overruns are findings to fix or to justify in the PR.

