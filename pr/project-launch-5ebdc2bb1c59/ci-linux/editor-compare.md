189 of 189 benchmarks have a base result
REGRESSION BenchmarkEditorViewPacedFrames/open-wrap/100KiB: 3041 allocs/op, was 3033
REGRESSION BenchmarkEditorViewPacedFrames/scroll/100KiB: 10063 allocs/op, was 10049
REGRESSION BenchmarkEditorViewPacedFrames/scroll/10MiB: 1204 allocs/op, was 1185
REGRESSION BenchmarkEditorViewMemory/json/10MiB: 6390 allocs/op, was 6389
REGRESSION BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB: 9715 allocs/op, was 9714
REGRESSION BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB: 53686 allocs/op, was 53684
REGRESSION BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB: 30116 allocs/op, was 30114
REGRESSION BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB: 30123 allocs/op, was 30122
REGRESSION BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB: 54825 allocs/op, was 54806
REGRESSION BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB: 54872 allocs/op, was 54869
REGRESSION BenchmarkEditorViewWrapSettle/10MiB: 2214 allocs/op, was 2201
REGRESSION BenchmarkEditorViewWorstFrame/open-wrap/10MiB: 606 allocs/op, was 603
REGRESSION BenchmarkEditorViewWorstFrame/jump-wrap/100KiB: 59 allocs/op, was 54
# Editor performance report

- Machine: linux/amd64, AMD EPYC 7763 64-Core Processor
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: not judged: CPU differs from the reference machine
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: linux/amd64, AMD EPYC 7763 64-Core Processor

Summary: 189 results, 117 within budget, 11 over budget, 18 without budget, 43 not judged

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkEditorRopeBuild/go/100KiB | 21.6 µs (not judged: CPU differs from the reference machine) | 112 KiB | 69 | MB/s: 4742 | -1.9% ns/op, allocs = | — not judged |
| BenchmarkEditorRopeBuild/go/10MiB | 2.48 ms (not judged: CPU differs from the reference machine) | 10.8 MiB | 5897 | MB/s: 4229 | +4.4% ns/op, allocs = | — not judged |
| BenchmarkEditorRopeTypePair/go/100KiB | 431 ns (not judged: CPU differs from the reference machine) | 2.47 KiB | 6 |  | +1.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeTypePair/go/10MiB | 647 ns (not judged: CPU differs from the reference machine) | 2.91 KiB | 10 |  | +1.4% ns/op, allocs = | ✅ within (scale 1.50x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineStart/go/100KiB | 323 ns (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineStart/go/10MiB | 596 ns (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.4% ns/op, allocs = | ✅ within (scale 1.84x vs 100KiB <= 2x) |
| BenchmarkEditorRopeLineOf/go/100KiB | 34 ns (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeLineOf/go/10MiB | 108 ns (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.5% ns/op, allocs = | ⚠️ over: scale 3.18x vs 100KiB > 2x |
| BenchmarkEditorRopeViewportLines/go/100KiB | 30.8 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorRopeViewportLines/go/10MiB | 45.5 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -2.6% ns/op, allocs = | ✅ within (scale 1.48x vs 100KiB <= 2x) |
| BenchmarkEditorRopeBytes/go/100KiB | 8.81 µs (not judged: CPU differs from the reference machine) | 104 KiB | 1 | MB/s: 11630 | -3.7% ns/op, allocs = | — not judged |
| BenchmarkEditorRopeBytes/go/10MiB | 1.27 ms (not judged: CPU differs from the reference machine) | 10 MiB | 1 | MB/s: 8279 | -7.1% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxCandidates/go/100KiB | 164 µs (not judged: CPU differs from the reference machine) | 17.6 KiB | 54 |  | -0.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/go/1MiB | 162 µs (not judged: CPU differs from the reference machine) | 18 KiB | 58 |  | -0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/100KiB | 149 µs (not judged: CPU differs from the reference machine) | 16.8 KiB | 58 |  | -1.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/java/1MiB | 149 µs (not judged: CPU differs from the reference machine) | 17.2 KiB | 62 |  | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/100KiB | 157 µs (not judged: CPU differs from the reference machine) | 10.8 KiB | 170 |  | -1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxCandidates/markdown/1MiB | 158 µs (not judged: CPU differs from the reference machine) | 11.2 KiB | 174 |  | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportCold/go/100KiB | 174 µs (not judged: CPU differs from the reference machine) | 90.1 KiB | 81 |  | -3.2% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxViewportCold/go/10MiB | 189 µs (not judged: CPU differs from the reference machine) | 109 KiB | 84 |  | -1.2% ns/op, allocs = | ✅ within (scale 1.08x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/java/100KiB | 193 µs (not judged: CPU differs from the reference machine) | 109 KiB | 83 |  | -0.9% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxViewportCold/java/10MiB | 185 µs (not judged: CPU differs from the reference machine) | 93.3 KiB | 81 |  | +0.4% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportCold/markdown/100KiB | 173 µs (not judged: CPU differs from the reference machine) | 108 KiB | 224 |  | +1.0% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxViewportCold/markdown/10MiB | 152 µs (not judged: CPU differs from the reference machine) | 99.5 KiB | 166 |  | +0.4% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 2x) |
| BenchmarkEditorSyntaxViewportWarm/go/100KiB | 2.16 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/go/10MiB | 2.24 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.4% ns/op, allocs = | ✅ within (scale 1.04x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/java/100KiB | 2.21 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.8% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/java/10MiB | 2.15 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.3% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxViewportWarm/markdown/100KiB | 2.07 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorSyntaxViewportWarm/markdown/10MiB | 2.06 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.1% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/go/100KiB | 5.25 µs (not judged: CPU differs from the reference machine) | 2.47 KiB | 6 |  | -0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxTypeInLine/go/10MiB | 5.58 µs (not judged: CPU differs from the reference machine) | 2.89 KiB | 10 |  | +0.3% ns/op, allocs = | ✅ within (scale 1.06x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/java/100KiB | 5.03 µs (not judged: CPU differs from the reference machine) | 2.47 KiB | 6 |  | -1.1% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxTypeInLine/java/10MiB | 5.37 µs (not judged: CPU differs from the reference machine) | 2.89 KiB | 10 |  | +0.6% ns/op, allocs = | ✅ within (scale 1.07x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeInLine/markdown/100KiB | 5.09 µs (not judged: CPU differs from the reference machine) | 2.47 KiB | 6 |  | -0.5% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxTypeInLine/markdown/10MiB | 5.34 µs (not judged: CPU differs from the reference machine) | 2.89 KiB | 10 |  | -0.3% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/go/100KiB | 75.6 µs (not judged: CPU differs from the reference machine) | 3.02 KiB | 19 |  | +0.6% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxTypeCatchUp/go/10MiB | 84.7 µs (not judged: CPU differs from the reference machine) | 3.5 KiB | 23 |  | +0.4% ns/op, allocs = | ✅ within (scale 1.12x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/java/100KiB | 85.4 µs (not judged: CPU differs from the reference machine) | 3.06 KiB | 19 |  | -0.4% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxTypeCatchUp/java/10MiB | 68.8 µs (not judged: CPU differs from the reference machine) | 3.49 KiB | 23 |  | -0.0% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB | 78 µs (not judged: CPU differs from the reference machine) | 4.73 KiB | 114 |  | -0.1% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB | 68.4 µs (not judged: CPU differs from the reference machine) | 4.54 KiB | 83 |  | -0.3% ns/op, allocs = | ✅ within (scale 0.88x vs 100KiB <= 1.5x) |
| BenchmarkEditorSyntaxFullPass/go/100KiB | 2.52 ms (not judged: CPU differs from the reference machine) | 120 KiB | 599 | MB/s: 40.58 | +0.5% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxFullPass/java/100KiB | 2.37 ms (not judged: CPU differs from the reference machine) | 102 KiB | 573 | MB/s: 43.3 | +0.5% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxFullPass/markdown/100KiB | 1.3 ms (not judged: CPU differs from the reference machine) | 96.5 KiB | 1213 | MB/s: 78.97 | -0.2% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxFirstUse/go | 95.2 µs (not judged: CPU differs from the reference machine) | 78.3 KiB | 92 |  | -1.0% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxFirstUse/java | 99.1 µs (not judged: CPU differs from the reference machine) | 84.3 KiB | 93 |  | -0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxFirstUse/markdown | 92 µs (not judged: CPU differs from the reference machine) | 74.9 KiB | 100 |  | +0.3% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxSemanticBuild/go/100KiB | 62.2 µs (not judged: CPU differs from the reference machine) | 35.4 KiB | 157 |  | -1.2% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxSemanticBuild/go/10MiB | 8.25 ms (not judged: CPU differs from the reference machine) | 3.38 MiB | 13853 |  | +0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorSyntaxSemanticBuild/longline/100KiB | 173 µs (not judged: CPU differs from the reference machine) | 608 KiB | 16 |  | +0.5% ns/op, allocs = | — not judged |
| BenchmarkEditorViewFrameJitter/idle | 27.6 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 70720, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2187, worst-cpu-ns: 69110, worst-ns: 92840 | -0.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewFrameJitter/busy | 30.1 µs | 16 B | 0 | gc-pause-max-ns: 0, max-cpu-ns: 76800, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, seconds: 0.2343, worst-cpu-ns: 72620, worst-ns: 82600 | +4.0% ns/op, allocs = | — no budget |
| BenchmarkEditorViewMinimapEdit/type/100KiB | 474 µs (not judged: CPU differs from the reference machine) | 3.31 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 373.5 | -0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/type/10MiB | 479 µs (not judged: CPU differs from the reference machine) | 3.98 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | +0.8% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/enter/100KiB | 475 µs (not judged: CPU differs from the reference machine) | 3.32 KiB | 6 | minimap-px/op: 320000, minimap-rows/op: 372.5 | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/enter/10MiB | 482 µs (not judged: CPU differs from the reference machine) | 3.97 KiB | 10 | minimap-px/op: 320000, minimap-rows/op: 377.5 | +0.5% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 2x) |
| BenchmarkEditorViewMinimapEdit/caret/100KiB | 34.5 µs (not judged: CPU differs from the reference machine) | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | -0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMinimapEdit/caret/10MiB | 30.9 µs (not judged: CPU differs from the reference machine) | 32 B | 0 | minimap-px/op: 0, minimap-rows/op: 0 | -0.4% ns/op, allocs = | ✅ within (scale 0.90x vs 100KiB <= 2x) |
| BenchmarkEditorViewPacedFrames/open-wrap/100KiB | 242 ms | 1.12 MiB | 3018 | dropped: 0, frames: 30, late-max-ns: 1153000, paint-max-ns: 665000, wake-max-ns: 1046000 | +0.0% ns/op, allocs -12 | — no budget |
| BenchmarkEditorViewPacedFrames/open-wrap/10MiB | 243 ms | 3.31 MiB | 3715 | dropped: 0, frames: 30, late-max-ns: 1194000, paint-max-ns: 415900, wake-max-ns: 1034000 | +0.3% ns/op, allocs +18 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/100KiB | 992 ms | 3.36 MiB | 10010 | dropped: 0, frames: 120, late-max-ns: 1210000, paint-max-ns: 354800, wake-max-ns: 1064000 | +0.0% ns/op, allocs +4 | — no budget |
| BenchmarkEditorViewPacedFrames/scroll/10MiB | 992 ms | 2.4 MiB | 1177 | dropped: 0, frames: 120, late-max-ns: 1168000, paint-max-ns: 281100, wake-max-ns: 1066000 | +0.0% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewPaint/plain/100KiB | 24.7 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/plain/10MiB | 21.5 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.5% ns/op, allocs = | ✅ within (scale 0.87x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/large-fold/100KiB | 38 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/large-fold/10MiB | 39.8 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/go/100KiB | 35.3 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/go/10MiB | 27.3 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.77x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/indent-guides/100KiB | 40.1 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/indent-guides/10MiB | 32.6 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.3% ns/op, allocs = | ✅ within (scale 0.81x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/java/100KiB | 37.9 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/java/10MiB | 27.1 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.1% ns/op, allocs = | ✅ within (scale 0.71x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/wrap/100KiB | 35.2 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/wrap/10MiB | 27.7 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.5% ns/op, allocs = | ✅ within (scale 0.79x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/minimap/100KiB | 35.7 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/minimap/10MiB | 27.5 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -3.2% ns/op, allocs = | ✅ within (scale 0.77x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline/100KiB | 8.09 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline/10MiB | 8.06 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.0% ns/op, allocs = | ✅ within (scale 1.00x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/longline-wrap/100KiB | 64.4 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/longline-wrap/10MiB | 73.3 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.1% ns/op, allocs = | ✅ within (scale 1.14x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/cjk/100KiB | 41.6 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/cjk/10MiB | 34.8 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 0.84x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/mixed/100KiB | 41.9 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/mixed/10MiB | 44.1 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/selection/100KiB | 35.8 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/selection/10MiB | 27.6 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.0% ns/op, allocs = | ✅ within (scale 0.77x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/markers/100KiB | 44.2 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/markers/10MiB | 35.1 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.4% ns/op, allocs = | ✅ within (scale 0.80x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/colors/100KiB | 37.5 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/colors/10MiB | 28.6 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.76x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaint/gutter/100KiB | 40 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPaint/gutter/10MiB | 31.5 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.7% ns/op, allocs = | ✅ within (scale 0.79x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewType/go/100KiB | 62.2 µs (not judged: CPU differs from the reference machine) | 2.86 KiB | 6 |  | +0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/go/10MiB | 52.6 µs (not judged: CPU differs from the reference machine) | 3.27 KiB | 10 |  | -0.1% ns/op, allocs = | ✅ within (scale 0.85x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline/100KiB | 13.5 µs (not judged: CPU differs from the reference machine) | 1.88 KiB | 6 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline/10MiB | 15.1 µs (not judged: CPU differs from the reference machine) | 2.32 KiB | 10 |  | -0.7% ns/op, allocs = | ✅ within (scale 1.12x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap/100KiB | 87.3 µs (not judged: CPU differs from the reference machine) | 2.39 KiB | 8 |  | +0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap/10MiB | 102 µs (not judged: CPU differs from the reference machine) | 3 KiB | 13 |  | -1.7% ns/op, allocs = | ✅ within (scale 1.17x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/minimap/100KiB | 471 µs (not judged: CPU differs from the reference machine) | 3.23 KiB | 6 |  | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/minimap/10MiB | 466 µs (not judged: CPU differs from the reference machine) | 3.86 KiB | 10 |  | -0.2% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/longline-wrap-minimap/100KiB | 708 µs (not judged: CPU differs from the reference machine) | 3.83 KiB | 20 |  | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/longline-wrap-minimap/10MiB | 724 µs (not judged: CPU differs from the reference machine) | 4.73 KiB | 31 |  | -0.2% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/colors/100KiB | 66.9 µs (not judged: CPU differs from the reference machine) | 2.87 KiB | 6 |  | +0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/colors/10MiB | 58.2 µs (not judged: CPU differs from the reference machine) | 3.29 KiB | 10 |  | -0.1% ns/op, allocs = | ✅ within (scale 0.87x vs 100KiB <= 2x) |
| BenchmarkEditorViewType/wrap/100KiB | 56.2 µs (not judged: CPU differs from the reference machine) | 2.84 KiB | 7 |  | +0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewType/wrap/10MiB | 54.9 µs (not judged: CPU differs from the reference machine) | 3.29 KiB | 10 |  | -0.3% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkEditorViewEnter/go/100KiB | 54.7 µs (not judged: CPU differs from the reference machine) | 2.84 KiB | 6 |  | -1.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewEnter/go/10MiB | 50.4 µs (not judged: CPU differs from the reference machine) | 3.25 KiB | 10 |  | -0.2% ns/op, allocs = | ✅ within (scale 0.92x vs 100KiB <= 2x) |
| BenchmarkEditorViewUndoRedo/go/100KiB | 60.8 µs (not judged: CPU differs from the reference machine) | 20 B | 0 |  | -0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewUndoRedo/go/10MiB | 50.3 µs (not judged: CPU differs from the reference machine) | 17 B | 0 |  | -0.3% ns/op, allocs = | ✅ within (scale 0.83x vs 100KiB <= 2x) |
| BenchmarkEditorViewCaretMove/go/100KiB | 37.1 µs (not judged: CPU differs from the reference machine) | 32 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewCaretMove/go/10MiB | 32 µs (not judged: CPU differs from the reference machine) | 32 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 0.86x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPageMove/go/100KiB | 37 µs (not judged: CPU differs from the reference machine) | 32 B | 0 |  | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewPageMove/go/10MiB | 35.4 µs (not judged: CPU differs from the reference machine) | 32 B | 0 |  | +0.3% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/go/100KiB | 36.5 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/go/10MiB | 29 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.1% ns/op, allocs = | ✅ within (scale 0.79x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewScroll/large-fold/100KiB | 39.7 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewScroll/large-fold/10MiB | 41.7 µs (not judged: CPU differs from the reference machine) | 0 B | 0 |  | +0.0% ns/op, allocs = | ✅ within (scale 1.05x vs 100KiB <= 1.5x) |
| BenchmarkEditorViewPaste/go/100KiB | 1.18 ms (not judged: CPU differs from the reference machine) | 1.09 MiB | 666 |  | -0.3% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPaste/go/10MiB | 1.26 ms (not judged: CPU differs from the reference machine) | 1.1 MiB | 727 |  | +2.1% ns/op, allocs = | ✅ within (scale 1.07x vs 100KiB <= 2x) |
| BenchmarkEditorViewOpen/go/100KiB | 189 µs (not judged: CPU differs from the reference machine) | 121 KiB | 515 |  | -0.4% ns/op, allocs = | — not judged |
| BenchmarkEditorViewOpen/go/10MiB | 184 µs (not judged: CPU differs from the reference machine) | 121 KiB | 514 |  | -1.3% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/java/100KiB | 189 µs (not judged: CPU differs from the reference machine) | 121 KiB | 515 |  | +0.7% ns/op, allocs = | — not judged |
| BenchmarkEditorViewOpen/java/10MiB | 192 µs (not judged: CPU differs from the reference machine) | 121 KiB | 514 |  | -0.5% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/json/100KiB | 164 µs (not judged: CPU differs from the reference machine) | 120 KiB | 515 |  | +1.2% ns/op, allocs = | — not judged |
| BenchmarkEditorViewOpen/json/10MiB | 168 µs (not judged: CPU differs from the reference machine) | 120 KiB | 514 |  | +1.0% ns/op, allocs = | ✅ within (scale 1.03x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/markdown/100KiB | 197 µs (not judged: CPU differs from the reference machine) | 125 KiB | 521 |  | -0.1% ns/op, allocs = | — not judged |
| BenchmarkEditorViewOpen/markdown/10MiB | 205 µs (not judged: CPU differs from the reference machine) | 125 KiB | 520 |  | -0.5% ns/op, allocs = | ✅ within (scale 1.04x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/log/100KiB | 243 µs (not judged: CPU differs from the reference machine) | 120 KiB | 512 |  | -0.3% ns/op, allocs = | — not judged |
| BenchmarkEditorViewOpen/log/10MiB | 246 µs (not judged: CPU differs from the reference machine) | 120 KiB | 512 |  | -1.1% ns/op, allocs = | ✅ within (scale 1.01x vs 100KiB <= 4x) |
| BenchmarkEditorViewOpen/mixed/100KiB | 217 µs (not judged: CPU differs from the reference machine) | 123 KiB | 517 |  | +0.0% ns/op, allocs = | — not judged |
| BenchmarkEditorViewOpen/mixed/10MiB | 222 µs (not judged: CPU differs from the reference machine) | 123 KiB | 517 |  | +1.5% ns/op, allocs = | ✅ within (scale 1.02x vs 100KiB <= 4x) |
| BenchmarkEditorViewPrepareReload/go/100KiB | 144 µs (not judged: CPU differs from the reference machine) | 112 KiB | 69 | MB/s: 709.6 | +0.3% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/go/10MiB | 7.52 ms (not judged: CPU differs from the reference machine) | 11 MiB | 5907 | MB/s: 1395 | +3.5% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/java/100KiB | 139 µs (not judged: CPU differs from the reference machine) | 112 KiB | 69 | MB/s: 736.6 | +1.5% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/java/10MiB | 7.07 ms (not judged: CPU differs from the reference machine) | 11 MiB | 5904 | MB/s: 1484 | +1.5% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/json/100KiB | 347 µs (not judged: CPU differs from the reference machine) | 112 KiB | 69 | MB/s: 295.3 | -0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/json/10MiB | 37.5 ms (not judged: CPU differs from the reference machine) | 10.8 MiB | 5836 | MB/s: 279.5 | -1.5% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/markdown/100KiB | 112 µs (not judged: CPU differs from the reference machine) | 112 KiB | 70 | MB/s: 911.8 | -0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/markdown/10MiB | 6 ms (not judged: CPU differs from the reference machine) | 10.9 MiB | 5993 | MB/s: 1749 | -6.3% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/log/100KiB | 61 µs (not judged: CPU differs from the reference machine) | 112 KiB | 70 | MB/s: 1678 | -0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/log/10MiB | 3.99 ms (not judged: CPU differs from the reference machine) | 10.9 MiB | 6007 | MB/s: 2627 | -4.3% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/mixed/100KiB | 103 µs (not judged: CPU differs from the reference machine) | 112 KiB | 70 | MB/s: 995.1 | -0.8% ns/op, allocs = | — not judged |
| BenchmarkEditorViewPrepareReload/mixed/10MiB | 6.13 ms (not judged: CPU differs from the reference machine) | 10.9 MiB | 6005 | MB/s: 1711 | -0.6% ns/op, allocs = | — not judged |
| BenchmarkEditorViewRewrap/go/100KiB | 114 µs (not judged: CPU differs from the reference machine) | 256 B | 15 |  | +0.3% ns/op, allocs = | — not judged |
| BenchmarkEditorViewRewrap/go/10MiB | 39.7 µs (not judged: CPU differs from the reference machine) | 152 B | 9 |  | +0.6% ns/op, allocs = | — not judged |
| BenchmarkEditorViewMemory/go/100KiB | 2.85 ms | 238 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7603 | +1.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/go/10MiB | 13.1 ms | 11.1 MiB | 6460 | retained-B: 902 KiB, retained/text-byte: 0.08804 | -2.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/100KiB | 3 ms | 237 KiB | 623 | retained-B: 76 KiB, retained/text-byte: 0.7594 | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/json/10MiB | 40 ms | 10.9 MiB | 6389 | retained-B: 710 KiB, retained/text-byte: 0.06934 | -1.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/100KiB | 2.83 ms | 243 KiB | 630 | retained-B: 78.4 KiB, retained/text-byte: 0.783 | +0.6% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/markdown/10MiB | 11.5 ms | 11 MiB | 6552 | retained-B: 836 KiB, retained/text-byte: 0.08162 | -5.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/100KiB | 2.86 ms | 240 KiB | 626 | retained-B: 76.8 KiB, retained/text-byte: 0.7674 | +0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/mixed/10MiB | 11.3 ms | 11 MiB | 6561 | retained-B: 803 KiB, retained/text-byte: 0.07842 | -4.9% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB | 14.6 ms | 909 KiB | 2792 | edit-delta-B/doc: 188800, retained-B: 355 KiB, retained/text-byte: 3.554 | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB | 112 ms | 3.5 MiB | 2810 | edit-delta-B/doc: 1479000, retained-B: 1.59 MiB, retained/text-byte: 16.27 | -0.5% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB | 5.33 ms | 2.76 MiB | 1230 | edit-delta-B/doc: 920900, retained-B: 974 KiB, retained/text-byte: 9.736 | -0.2% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB | 9.04 ms | 5.44 MiB | 1263 | edit-delta-B/doc: 2236000, retained-B: 2.26 MiB, retained/text-byte: 23.13 | -0.2% ns/op, allocs = | ⚠️ over: retained-B 2.26 MiB > 2.15 MiB (+5%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB | 4.85 ms | 1.51 MiB | 953 | edit-delta-B/doc: 353600, retained-B: 521 KiB, retained/text-byte: 5.211 | +0.7% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB | 7.74 ms | 4.17 MiB | 984 | edit-delta-B/doc: 1662000, retained-B: 1.81 MiB, retained/text-byte: 18.54 | -0.0% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB | 4.9 ms | 1.5 MiB | 936 | edit-delta-B/doc: 464000, retained-B: 528 KiB, retained/text-byte: 5.276 | +0.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB | 8.18 ms | 4.18 MiB | 969 | edit-delta-B/doc: 1778000, retained-B: 1.82 MiB, retained/text-byte: 18.66 | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB | 7.03 ms | 2.6 MiB | 2286 | after-close-B: 53.4 B, edit-delta-B/doc: 232900, retained-B: 373 KiB, retained/text-byte: 3.729 | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB | 14.4 ms | 10.5 MiB | 2349 | after-close-B: 143 B, edit-delta-B/doc: 1533000, retained-B: 2.48 MiB, retained/text-byte: 25.36 | -4.6% ns/op, allocs = | ⚠️ over: retained-B 2.48 MiB > 2.15 MiB (+15%) |
| BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB | 25.6 ms | 11.9 MiB | 9714 | edit-delta-B/doc: 220100, retained-B: 9.85 MiB, retained/text-byte: 0.9848 | +3.4% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB | 127 ms | 14.5 MiB | 9733 | edit-delta-B/doc: 1511000, retained-B: 7.38 MiB, retained/text-byte: 0.7381 | -0.1% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB | 184 ms | 258 MiB | 53685 | edit-delta-B/doc: 44650000, retained-B: 43.5 MiB, retained/text-byte: 4.346 | +2.1% ns/op, allocs +1 | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB | 183 ms | 260 MiB | 53717 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.477 | -5.8% ns/op, allocs = | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB | 111 ms | 134 MiB | 30114 | edit-delta-B/doc: 33490000, retained-B: 37.8 MiB, retained/text-byte: 3.782 | +0.2% ns/op, allocs = | ⚠️ over: retained-B 37.8 MiB > 17 MiB (+122%) |
| BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB | 114 ms | 137 MiB | 30140 | edit-delta-B/doc: 34800000, retained-B: 39.1 MiB, retained/text-byte: 3.913 | -1.8% ns/op, allocs -1 | ⚠️ over: retained-B 39.1 MiB > 17 MiB (+130%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB | 112 ms | 134 MiB | 30089 | edit-delta-B/doc: 44650000, retained-B: 43.5 MiB, retained/text-byte: 4.346 | -1.1% ns/op, allocs -1 | ⚠️ over: retained-B 43.5 MiB > 17 MiB (+156%) |
| BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB | 117 ms | 137 MiB | 30122 | edit-delta-B/doc: 45960000, retained-B: 44.8 MiB, retained/text-byte: 4.476 | -0.9% ns/op, allocs +1 | ⚠️ over: retained-B 44.8 MiB > 17 MiB (+163%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB | 168 ms | 218 MiB | 54806 | after-close-B: 1.18 KiB, edit-delta-B/doc: 22320000, retained-B: 28.8 MiB, retained/text-byte: 2.884 | -0.3% ns/op, allocs +1 | ⚠️ over: retained-B 28.8 MiB > 17 MiB (+70%) |
| BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB | 171 ms | 226 MiB | 54869 | after-close-B: 1.23 KiB, edit-delta-B/doc: 23620000, retained-B: 31 MiB, retained/text-byte: 3.095 | +0.2% ns/op, allocs +1 | ⚠️ over: retained-B 31 MiB > 17 MiB (+82%) |
| BenchmarkEditorViewReload/go/100KiB | 375 ns (not judged: CPU differs from the reference machine) | 229 B | 0 |  | -0.3% ns/op, allocs = | ✅ within |
| BenchmarkEditorViewReload/go/10MiB | 463 ns (not judged: CPU differs from the reference machine) | 229 B | 0 |  | -0.4% ns/op, allocs = | ✅ within (scale 1.23x vs 100KiB <= 2x) |
| BenchmarkEditorViewWrapSettle/100KiB | 689 µs | 182 KiB | 607.5 | frames: 1, gc-pause-max-ns: 274500, max-cpu-ns: 1198000, mutex-wait-ns: 470900, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 1198000, worst-ns: 1363000 | +1.3% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWrapSettle/10MiB | 37.2 ms | 2.52 MiB | 2201 | frames: 804.8, gc-pause-max-ns: 0, max-cpu-ns: 404500, mutex-wait-ns: 0, over-25ms: 0, over-5ms: 0, sched-wait-over-1ms: 0, sched-wait-over-5ms: 0, worst-cpu-ns: 404500, worst-ns: 424600 | +3.1% ns/op, allocs +1 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/100KiB | 758 µs | 184 KiB | 614 | p99-ns: 799800, worst-ns: 1251000 | +0.4% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/open-wrap/10MiB | 3.73 ms | 269 KiB | 604.5 | p99-ns: 416400, worst-ns: 416400 | +3.0% ns/op, allocs +2 | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/100KiB | 332 µs | 679 B | 30 | p99-ns: 427100, worst-ns: 548000 | -1.6% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/resize-wrap/10MiB | 105 µs | 621 B | 29 | p99-ns: 139500, worst-ns: 161600 | -0.2% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/100KiB | 96.5 µs | 5.08 KiB | 50 | p99-ns: 246400, worst-ns: 394400 | -10.7% ns/op, allocs +8 | — no budget |
| BenchmarkEditorViewWorstFrame/jump-wrap/10MiB | 103 µs | 7.62 KiB | 47 | p99-ns: 213200, worst-ns: 532900 | -3.1% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/jump/100KiB | 91.5 µs | 2.18 KiB | 14 | p99-ns: 194700, worst-ns: 272800 | +8.4% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/jump/10MiB | 51 µs | 2.76 KiB | 13.5 | p99-ns: 80000, worst-ns: 153200 | +1.6% ns/op, allocs = | — no budget |
| BenchmarkEditorViewWorstFrame/fold/100KiB | 66.7 µs | 3.55 KiB | 24 | p99-ns: 185600, worst-ns: 273400 | +0.9% ns/op, allocs -1 | — no budget |
| BenchmarkEditorViewWorstFrame/fold/10MiB | 55.8 µs | 3.59 KiB | 26 | p99-ns: 102000, worst-ns: 202900 | -2.2% ns/op, allocs +1 | — no budget |

This report never fails the build; overruns are findings to fix or to justify in the PR.

