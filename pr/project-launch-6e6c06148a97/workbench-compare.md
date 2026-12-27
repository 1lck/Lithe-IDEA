36 of 36 benchmarks have a base result
REGRESSION BenchmarkWorkbenchStartup/welcome: 1624 allocs/op, was 1481
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 8442383 ns/op, 26% above the median 6715454 of the last 1 runs
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 1793 allocs/op, was 1493
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 1470 allocs/op, was 1431
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/1000rows: 690 allocs/op, was 687
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/20000rows: 1228 allocs/op, was 1037
REGRESSION BenchmarkWorkbenchTreeSelect/click/1000rows: 912 allocs/op, was 775
REGRESSION BenchmarkWorkbenchTreeSelect/click/20000rows: 1486 allocs/op, was 1199
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/20000rows: 178 allocs/op, was 157
REGRESSION BenchmarkWorkbenchSearch/cold/1000files: 732 allocs/op, was 504
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 211049844 ns/op, 16% above the median 181588458 of the last 1 runs
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 651 allocs/op, was 639
REGRESSION BenchmarkWorkbenchOutputAppend/line/4000lines: 136 allocs/op, was 135
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/0lines: 2910 allocs/op, was 2905
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2898 allocs/op, was 2891
REGRESSION BenchmarkWorkbenchOutputScroll/wheel/4000lines: 104 allocs/op, was 103
REGRESSION BenchmarkWorkbenchType/plain/100KiB: 162 allocs/op, was 159
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 153 allocs/op, was 152
REGRESSION BenchmarkWorkbenchType/breakpointBelow/100KiB: 193 allocs/op, was 191
REGRESSION BenchmarkWorkbenchType/breakpointBelow/10MiB: 200 allocs/op, was 180
REGRESSION BenchmarkWorkbenchType/breakpointEnd/100KiB: 221 allocs/op, was 190
REGRESSION BenchmarkWorkbenchType/breakpointEnd/10MiB: 181 allocs/op, was 180
REGRESSION BenchmarkWorkbenchTypeLayers/window/100KiB: 59 allocs/op, was 29
REGRESSION BenchmarkWorkbenchTypeLayers/window/10MiB: 56493 ns/op, 16% above the median 48815 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/100KiB: 165 allocs/op, was 164
REGRESSION BenchmarkWorkbenchTypeLayers/console/100KiB: 291 allocs/op, was 286
REGRESSION BenchmarkWorkbenchTypeLayers/console/10MiB: 278 allocs/op, was 275
REGRESSION BenchmarkWorkbenchTypeLayers/output/100KiB: 324 allocs/op, was 319
REGRESSION BenchmarkWorkbenchTypeLayers/output/10MiB: 309 allocs/op, was 308
REGRESSION BenchmarkWorkbenchAgentStream/delta/10turns: 233 allocs/op, was 232
# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 36 results, 35 within budget, 1 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 5.78 ms | 2.27 MiB | 1393 |  | -8.8% ns/op, allocs +17 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 8.44 ms | 4.62 MiB | 1493 |  | +25.7% ns/op, allocs +124 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/20000files | 7.78 ms | 4.59 MiB | 1435 |  | +8.0% ns/op, allocs +27 | ✅ within (scale 0.92x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 1.43 ms | 143 KiB | 687 |  | +3.6% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 1.54 ms | 232 KiB | 1061 |  | +9.3% ns/op, allocs +31 | ✅ within (scale 1.08x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 1.67 ms | 120 KiB | 741.5 |  | +7.0% ns/op, allocs -9 | ✅ within |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 1.61 ms | 216 KiB | 1148 |  | +3.6% ns/op, allocs +24 | ✅ within (scale 0.97x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 295 µs | 16.7 KiB | 109 |  | +5.6% ns/op, allocs +22 | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 286 µs | 29.7 KiB | 156.5 |  | +1.8% ns/op, allocs +3 | ✅ within (scale 0.97x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 9.5 ms | 36.3 KiB | 325 |  | -0.4% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 17.4 ms | 42.2 KiB | 387.5 |  | +9.4% ns/op, allocs -4 | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 51.5 ms | 108 KiB | 619.5 |  | +0.4% ns/op, allocs -8 | ⚠️ over: time 51.5 ms > 50 ms (+3%); scale 5.41x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 211 ms | 109 KiB | 616.5 |  | +16.2% ns/op, allocs -17 | ✅ within (scale 12.13x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 237 µs | 6.79 KiB | 110 | MB/s: 0.31 | +5.4% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 251 µs | 9.94 KiB | 136 | MB/s: 0.295 | +4.4% ns/op, allocs +4 | ✅ within (scale 1.06x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 2.1 ms | 1.03 MiB | 2907 | MB/s: 31.3 | +5.1% ns/op, allocs +5 | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 2.09 ms | 1.05 MiB | 2894 | MB/s: 31.38 | +6.5% ns/op, allocs +5 | ✅ within (scale 1.00x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 238 µs | 7.05 KiB | 104 |  | +3.4% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchType/plain/100KiB | 779 µs | 12 KiB | 159.5 |  | +2.8% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchType/plain/10MiB | 759 µs | 11.9 KiB | 148.5 |  | -0.0% ns/op, allocs -3 | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 779 µs | 11.9 KiB | 162 |  | -0.1% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchType/breakpoint/10MiB | 773 µs | 11.9 KiB | 152 |  | +4.3% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 816 µs | 14.3 KiB | 191 |  | +5.6% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 785 µs | 14.4 KiB | 180 |  | +4.2% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 842 µs | 14.5 KiB | 191.5 |  | +8.9% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 799 µs | 14.4 KiB | 181 |  | +5.9% ns/op, allocs +1 | ✅ within (scale 0.95x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 71.9 µs | 6.33 KiB | 55.5 | dispatch-ns/op: 5172, hits/frame: 1, late-ns/op: 25.41, late-paints/op: 0, p95-ns: 89100, paint-ns/op: 52250, paints/op: 1, publish-ns/op: 14510, rects/frame: 5, texts/frame: 72 | -4.8% ns/op, allocs +27 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 56.5 µs | 3.86 KiB | 23.5 | dispatch-ns/op: 6453, hits/frame: 1, late-ns/op: 23.38, late-paints/op: 0, p95-ns: 72330, paint-ns/op: 35440, paints/op: 1, publish-ns/op: 14450, rects/frame: 5, texts/frame: 72 | +15.7% ns/op, allocs +1 | ✅ within (scale 0.79x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 797 µs | 11.8 KiB | 163.5 | dispatch-ns/op: 9194, hits/frame: 57, late-ns/op: 241600, late-paints/op: 1, p95-ns: 593500, paint-ns/op: 419500, paints/op: 1.014, publish-ns/op: 126000, rects/frame: 40, texts/frame: 81 | +5.5% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 771 µs | 11.7 KiB | 152 | dispatch-ns/op: 8758, hits/frame: 57, late-ns/op: 234800, late-paints/op: 1, p95-ns: 576400, paint-ns/op: 404200, paints/op: 1.011, publish-ns/op: 123200, rects/frame: 40, texts/frame: 81 | +3.9% ns/op, allocs +1 | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 824 µs | 20.9 KiB | 288.5 | dispatch-ns/op: 9227, hits/frame: 71, late-ns/op: 306400, late-paints/op: 1, p95-ns: 578100, paint-ns/op: 359100, paints/op: 1.01, publish-ns/op: 149300, rects/frame: 39.5, texts/frame: 73 | +7.5% ns/op, allocs +3 | ✅ within |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 798 µs | 19.4 KiB | 269 | dispatch-ns/op: 8362, hits/frame: 71, late-ns/op: 300900, late-paints/op: 1, p95-ns: 552200, paint-ns/op: 340400, paints/op: 1.006, publish-ns/op: 146300, rects/frame: 40, texts/frame: 73 | +5.6% ns/op, allocs +1 | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 843 µs | 24.5 KiB | 320.5 | dispatch-ns/op: 8376, hits/frame: 71, late-ns/op: 307500, late-paints/op: 1, p95-ns: 543600, paint-ns/op: 353700, paints/op: 1.007, publish-ns/op: 147800, rects/frame: 39, texts/frame: 73 | +7.5% ns/op, allocs +3 | ✅ within |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 833 µs | 23.1 KiB | 302 | dispatch-ns/op: 8811, hits/frame: 71, late-ns/op: 307900, late-paints/op: 1, p95-ns: 553800, paint-ns/op: 343400, paints/op: 1.007, publish-ns/op: 147100, rects/frame: 39, texts/frame: 73 | +7.9% ns/op, allocs +3 | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchAgentStream/delta/10turns | 391 µs | 41.9 KiB | 232 |  | +5.2% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/400turns | 460 µs | 103 KiB | 465 |  | +5.3% ns/op, allocs = | ✅ within (scale 1.18x vs 10turns <= 1.5x) |

This report never fails the build; overruns are findings to fix or to justify in the PR.

