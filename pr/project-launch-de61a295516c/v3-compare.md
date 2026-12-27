34 of 34 benchmarks have a base result
REGRESSION BenchmarkWorkbenchStartup/welcome: 1790 allocs/op, was 1455
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 7554998 ns/op, 16% above the median 6520968 of the last 1 runs
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 1654 allocs/op, was 1463
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 1474 allocs/op, was 1435
REGRESSION BenchmarkWorkbenchTreeSelect/click/20000rows: 1486 allocs/op, was 1133
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/1000rows: 112 allocs/op, was 109
REGRESSION BenchmarkWorkbenchSearch/warm/20000files: 644 allocs/op, was 632
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 678 allocs/op, was 657
REGRESSION BenchmarkWorkbenchOutputAppend/line/0lines: 113 allocs/op, was 110
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/0lines: 2908 allocs/op, was 2907
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2894 allocs/op, was 2893
REGRESSION BenchmarkWorkbenchType/plain/100KiB: 160 allocs/op, was 158
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 156 allocs/op, was 152
REGRESSION BenchmarkWorkbenchTypeLayers/window/100KiB: 57 allocs/op, was 55
perfhistory: 14 regressions
exit status 1
perfhistory found regressions; this is a report, not a gate
# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 34 results, 33 within budget, 1 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 6.43 ms | 2.27 MiB | 1381 |  | +8.5% ns/op, allocs +9 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 7.55 ms | 4.55 MiB | 1422 |  | +15.9% ns/op, allocs +56 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/20000files | 7.7 ms | 4.57 MiB | 1430 |  | +12.8% ns/op, allocs +40 | ✅ within (scale 1.02x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 1.41 ms | 143 KiB | 686 |  | +2.2% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 1.43 ms | 226 KiB | 1035 |  | +0.1% ns/op, allocs -1 | ✅ within (scale 1.01x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 1.66 ms | 120 KiB | 736.5 |  | +0.9% ns/op, allocs -47 | ✅ within |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 1.66 ms | 224 KiB | 1168 |  | +7.1% ns/op, allocs +45 | ✅ within (scale 1.00x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 288 µs | 14.9 KiB | 99 |  | +0.9% ns/op, allocs +7 | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 281 µs | 29.2 KiB | 154.5 |  | -0.6% ns/op, allocs -1 | ✅ within (scale 0.97x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 9.41 ms | 35 KiB | 316 |  | -3.7% ns/op, allocs -12 | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 17.7 ms | 37.6 KiB | 348.5 |  | +4.1% ns/op, allocs -32 | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 48.4 ms | 106 KiB | 622.5 |  | -5.9% ns/op, allocs +4 | ⚠️ over: scale 5.14x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 186 ms | 107 KiB | 647 |  | +0.7% ns/op, allocs +6 | ✅ within (scale 10.51x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 242 µs | 6.83 KiB | 110 | MB/s: 0.31 | +2.6% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 251 µs | 9.43 KiB | 133 | MB/s: 0.295 | +3.3% ns/op, allocs -3 | ✅ within (scale 1.04x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 1.97 ms | 1.02 MiB | 2892 | MB/s: 33.38 | -1.7% ns/op, allocs -14 | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 1.99 ms | 1.04 MiB | 2872 | MB/s: 33.05 | +0.1% ns/op, allocs -20 | ✅ within (scale 1.01x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 236 µs | 7.01 KiB | 104 |  | +1.5% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchType/plain/100KiB | 774 µs | 11 KiB | 151 |  | +1.7% ns/op, allocs -6 | ✅ within |
| BenchmarkWorkbenchType/plain/10MiB | 750 µs | 11.9 KiB | 151 |  | +0.2% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 767 µs | 11.9 KiB | 163 |  | -0.2% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchType/breakpoint/10MiB | 750 µs | 11.9 KiB | 152 |  | +0.1% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 784 µs | 14.3 KiB | 190.5 |  | -0.6% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 768 µs | 14.4 KiB | 180 |  | -0.7% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 783 µs | 14.3 KiB | 190 |  | -2.0% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 770 µs | 14.4 KiB | 180 |  | -0.8% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 76.2 µs | 3.88 KiB | 29 | dispatch-ns/op: 3664, hits/frame: 1, late-ns/op: 27.29, late-paints/op: 0, p95-ns: 85630, paint-ns/op: 59390, paints/op: 1, publish-ns/op: 13090, rects/frame: 5, texts/frame: 72 | +0.9% ns/op, allocs -6 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 54.6 µs | 3.85 KiB | 23 | dispatch-ns/op: 5824, hits/frame: 1, late-ns/op: 21.97, late-paints/op: 0, p95-ns: 65710, paint-ns/op: 34740, paints/op: 1, publish-ns/op: 13790, rects/frame: 5, texts/frame: 72 | -3.0% ns/op, allocs -1 | ✅ within (scale 0.72x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 774 µs | 11.8 KiB | 163 | dispatch-ns/op: 8179, hits/frame: 57, late-ns/op: 234300, late-paints/op: 1, p95-ns: 564600, paint-ns/op: 409100, paints/op: 1.017, publish-ns/op: 122900, rects/frame: 40, texts/frame: 81 | -57.4% ns/op, allocs -82 | ✅ within |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 765 µs | 11.8 KiB | 151 | dispatch-ns/op: 8364, hits/frame: 57, late-ns/op: 233800, late-paints/op: 1, p95-ns: 562900, paint-ns/op: 401300, paints/op: 1.01, publish-ns/op: 121900, rects/frame: 41, texts/frame: 81 | -52.7% ns/op, allocs -20 | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 794 µs | 20.9 KiB | 288.5 | dispatch-ns/op: 7199, hits/frame: 71, late-ns/op: 296300, late-paints/op: 1, p95-ns: 526400, paint-ns/op: 345600, paints/op: 1.007, publish-ns/op: 144300, rects/frame: 39, texts/frame: 73 | -25.2% ns/op, allocs +3 | ✅ within |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 768 µs | 19.5 KiB | 269 | dispatch-ns/op: 6960, hits/frame: 71, late-ns/op: 290000, late-paints/op: 1, p95-ns: 497000, paint-ns/op: 328800, paints/op: 1.006, publish-ns/op: 141900, rects/frame: 39.5, texts/frame: 73 | -0.4% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 810 µs | 24.4 KiB | 320 | dispatch-ns/op: 6539, hits/frame: 71, late-ns/op: 299000, late-paints/op: 1, p95-ns: 498500, paint-ns/op: 340000, paints/op: 1.008, publish-ns/op: 142100, rects/frame: 39, texts/frame: 73 | +0.1% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 787 µs | 22.9 KiB | 301 | dispatch-ns/op: 6796, hits/frame: 71, late-ns/op: 292400, late-paints/op: 1, p95-ns: 485700, paint-ns/op: 327300, paints/op: 1.003, publish-ns/op: 140900, rects/frame: 39.5, texts/frame: 73 | -0.9% ns/op, allocs = | ✅ within (scale 0.97x vs 100KiB <= 2x) |

This report never fails the build; overruns are findings to fix or to justify in the PR.

