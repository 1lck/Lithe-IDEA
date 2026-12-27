36 of 36 benchmarks have a base result
REGRESSION BenchmarkWorkbenchStartup/welcome: 1563 allocs/op, was 1492
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 1603 allocs/op, was 1587
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 1975 allocs/op, was 1428
REGRESSION BenchmarkWorkbenchTreeSelect/click/1000rows: 921 allocs/op, was 800
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/1000rows: 97 allocs/op, was 94
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/20000rows: 204 allocs/op, was 160
REGRESSION BenchmarkWorkbenchSearch/warm/1000files: 858 allocs/op, was 462
REGRESSION BenchmarkWorkbenchSearch/cold/1000files: 1108 allocs/op, was 461
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 650 allocs/op, was 636
REGRESSION BenchmarkWorkbenchOutputAppend/line/4000lines: 136 allocs/op, was 135
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/0lines: 2911 allocs/op, was 2905
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2897 allocs/op, was 2872
REGRESSION BenchmarkWorkbenchType/plain/100KiB: 163 allocs/op, was 161
REGRESSION BenchmarkWorkbenchType/plain/10MiB: 157 allocs/op, was 152
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 154 allocs/op, was 145
REGRESSION BenchmarkWorkbenchTypeLayers/window/100KiB: 61 allocs/op, was 59
REGRESSION BenchmarkWorkbenchTypeLayers/console/100KiB: 291 allocs/op, was 289
REGRESSION BenchmarkWorkbenchTypeLayers/output/10MiB: 310 allocs/op, was 309
# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 36 results, 34 within budget, 2 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 6.15 ms | 2.27 MiB | 1383 |  | -2.2% ns/op, allocs +6 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 6.58 ms | 4.53 MiB | 1415 |  | -2.2% ns/op, allocs +32 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/20000files | 7.32 ms | 4.58 MiB | 1446 |  | +8.9% ns/op, allocs +59 | ✅ within (scale 1.11x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 1.42 ms | 143 KiB | 686 |  | -0.3% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 1.43 ms | 226 KiB | 1042 |  | +0.2% ns/op, allocs +3 | ✅ within (scale 1.01x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 1.63 ms | 133 KiB | 811.5 |  | +5.3% ns/op, allocs +59 | ✅ within |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 1.58 ms | 214 KiB | 1136 |  | -3.2% ns/op, allocs +7 | ✅ within (scale 0.97x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 280 µs | 13.1 KiB | 88 |  | -7.6% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 284 µs | 29.6 KiB | 157.5 |  | -4.5% ns/op, allocs = | ✅ within (scale 1.01x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 5.47 ms | 36.3 KiB | 323 |  | -42.1% ns/op, allocs -4 | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 16.2 ms | 46.4 KiB | 423 |  | +0.3% ns/op, allocs +78 | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 51.4 ms | 107 KiB | 622 |  | +0.6% ns/op, allocs -6 | ⚠️ over: time 51.4 ms > 50 ms (+3%); scale 9.41x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 185 ms | 110 KiB | 632 |  | +1.3% ns/op, allocs +6 | ✅ within (scale 11.44x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 236 µs | 6.33 KiB | 107 | MB/s: 0.31 | +1.6% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 248 µs | 9.87 KiB | 136 | MB/s: 0.3 | +2.3% ns/op, allocs +1 | ✅ within (scale 1.05x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 2.09 ms | 1.03 MiB | 2905 | MB/s: 31.33 | +7.0% ns/op, allocs +20 | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 2.1 ms | 1.04 MiB | 2883 | MB/s: 31.23 | +4.9% ns/op, allocs +14 | ✅ within (scale 1.00x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 241 µs | 6.63 KiB | 101.5 |  | +4.4% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchType/plain/100KiB | 785 µs | 11.8 KiB | 156.5 |  | +2.7% ns/op, allocs +3 | ✅ within |
| BenchmarkWorkbenchType/plain/10MiB | 756 µs | 44.7 KiB | 148.5 |  | +1.0% ns/op, allocs +7 | ✅ within (scale 0.96x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 801 µs | 11.2 KiB | 158 |  | +4.3% ns/op, allocs -5 | ✅ within |
| BenchmarkWorkbenchType/breakpoint/10MiB | 759 µs | 45.4 KiB | 152.5 |  | +1.7% ns/op, allocs +9 | ✅ within (scale 0.95x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 816 µs | 13.4 KiB | 183 |  | +3.7% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 777 µs | 47.3 KiB | 172 |  | +0.6% ns/op, allocs -1 | ✅ within (scale 0.95x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 797 µs | 13.9 KiB | 184.5 |  | -4.9% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 779 µs | 47.9 KiB | 176.5 |  | -3.9% ns/op, allocs -5 | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 72.1 µs | 6.06 KiB | 53 | dispatch-ns/op: 4532, hits/frame: 1, late-ns/op: 23.87, late-paints/op: 0, p95-ns: 85670, paint-ns/op: 53380, paints/op: 1, publish-ns/op: 14070, rects/frame: 5, texts/frame: 72 | -2.2% ns/op, allocs +4 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 53.2 µs | 3.84 KiB | 23 | dispatch-ns/op: 5417, hits/frame: 1, late-ns/op: 23.18, late-paints/op: 0, p95-ns: 63830, paint-ns/op: 33870, paints/op: 1, publish-ns/op: 13750, rects/frame: 5, texts/frame: 72 | -4.9% ns/op, allocs = | ✅ within (scale 0.74x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 795 µs | 11.6 KiB | 162.5 | dispatch-ns/op: 8181, hits/frame: 57, late-ns/op: 240100, late-paints/op: 1, p95-ns: 643800, paint-ns/op: 419400, paints/op: 1.016, publish-ns/op: 126200, rects/frame: 40, texts/frame: 81 | +3.3% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 763 µs | 11.8 KiB | 152 | dispatch-ns/op: 8104, hits/frame: 57, late-ns/op: 232700, late-paints/op: 1, p95-ns: 559300, paint-ns/op: 400500, paints/op: 1.01, publish-ns/op: 121500, rects/frame: 40.5, texts/frame: 81 | +1.3% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 792 µs | 21 KiB | 289 | dispatch-ns/op: 7572, hits/frame: 71, late-ns/op: 295500, late-paints/op: 1, p95-ns: 515900, paint-ns/op: 344900, paints/op: 1.01, publish-ns/op: 144200, rects/frame: 39, texts/frame: 73 | +1.9% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 775 µs | 20.1 KiB | 273 | dispatch-ns/op: 7436, hits/frame: 71, late-ns/op: 292800, late-paints/op: 1, p95-ns: 502000, paint-ns/op: 331800, paints/op: 1.007, publish-ns/op: 142500, rects/frame: 39, texts/frame: 73 | -4.6% ns/op, allocs +4 | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 812 µs | 24.5 KiB | 321 | dispatch-ns/op: 7342, hits/frame: 71, late-ns/op: 297700, late-paints/op: 1, p95-ns: 514200, paint-ns/op: 343100, paints/op: 1.007, publish-ns/op: 143400, rects/frame: 40, texts/frame: 73 | -3.3% ns/op, allocs -5 | ✅ within |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 797 µs | 23 KiB | 301.5 | dispatch-ns/op: 7098, hits/frame: 71, late-ns/op: 295500, late-paints/op: 1, p95-ns: 498100, paint-ns/op: 331200, paints/op: 1.007, publish-ns/op: 142400, rects/frame: 39.5, texts/frame: 73 | +1.2% ns/op, allocs -4 | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchAgentStream/delta/10turns | 497 µs | 113 KiB | 292 |  | +1.7% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/400turns | 3.93 ms | 5.14 MiB | 2945 |  | -2.8% ns/op, allocs -2 | ⚠️ over: time 3.93 ms > 1 ms (+293%); B/op 5.14 MiB > 128 KiB (+4011%); scale 7.92x vs 10turns > 1.5x |

This report never fails the build; overruns are findings to fix or to justify in the PR.

