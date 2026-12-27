# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark

Summary: 34 results, 30 within budget, 4 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 5.92 ms | 2.27 MiB | 1372 |  | — | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 6.52 ms | 4.38 MiB | 1366 |  | — | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/20000files | 6.83 ms | 4.41 MiB | 1390 |  | — | ✅ within (scale 1.05x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 1.38 ms | 143 KiB | 687.5 |  | — | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 1.43 ms | 226 KiB | 1035 |  | — | ✅ within (scale 1.03x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 1.65 ms | 130 KiB | 783 |  | — | ✅ within |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 1.55 ms | 211 KiB | 1123 |  | — | ✅ within (scale 0.94x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 286 µs | 14 KiB | 92.5 |  | — | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 283 µs | 29.3 KiB | 155 |  | — | ✅ within (scale 0.99x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 9.78 ms | 36 KiB | 327.5 |  | — | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 17 ms | 41.3 KiB | 380.5 |  | — | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 51.4 ms | 107 KiB | 619 |  | — | ⚠️ over: time 51.4 ms > 50 ms (+3%); scale 5.26x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 185 ms | 109 KiB | 641 |  | — | ✅ within (scale 10.87x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 236 µs | 7.86 KiB | 110 | MB/s: 0.315 | — | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 243 µs | 9.87 KiB | 136 | MB/s: 0.3 | — | ✅ within (scale 1.03x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 2 ms | 1.04 MiB | 2906 | MB/s: 32.81 | — | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 1.98 ms | 1.05 MiB | 2892 | MB/s: 33.06 | — | ✅ within (scale 0.99x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 233 µs | 7 KiB | 104 |  | — | ✅ within |
| BenchmarkWorkbenchType/plain/100KiB | 762 µs | 11.8 KiB | 157 |  | — | ✅ within |
| BenchmarkWorkbenchType/plain/10MiB | 748 µs | 11.9 KiB | 151 |  | — | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 768 µs | 12 KiB | 164 |  | — | ✅ within |
| BenchmarkWorkbenchType/breakpoint/10MiB | 749 µs | 11.9 KiB | 152 |  | — | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 789 µs | 14.4 KiB | 191 |  | — | ✅ within |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 773 µs | 14.4 KiB | 180 |  | — | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 799 µs | 14.4 KiB | 191 |  | — | ✅ within |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 776 µs | 14.3 KiB | 180 |  | — | ✅ within (scale 0.97x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 75.5 µs | 4.44 KiB | 35 | dispatch-ns/op: 4381, hits/frame: 1, late-ns/op: 22.21, late-paints/op: 0, p95-ns: 87350, paint-ns/op: 58110, paints/op: 1, publish-ns/op: 13720, rects/frame: 5, texts/frame: 72 | — | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 56.3 µs | 3.84 KiB | 24 | dispatch-ns/op: 6192, hits/frame: 1, late-ns/op: 21.59, late-paints/op: 0, p95-ns: 71350, paint-ns/op: 35230, paints/op: 1, publish-ns/op: 14370, rects/frame: 5, texts/frame: 72 | — | ✅ within (scale 0.75x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 1.82 ms | 25 KiB | 245 | dispatch-ns/op: 34770, hits/frame: 55, late-ns/op: 522200, late-paints/op: 0.9377, p95-ns: 2114000, paint-ns/op: 1022000, paints/op: 1.025, publish-ns/op: 238900, rects/frame: 40.5, texts/frame: 80 | — | ⚠️ over: time 1.82 ms > 1 ms (+82%) |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 1.62 ms | 12.7 KiB | 171 | dispatch-ns/op: 28770, hits/frame: 55, late-ns/op: 440500, late-paints/op: 1, p95-ns: 1620000, paint-ns/op: 839300, paints/op: 1.017, publish-ns/op: 244600, rects/frame: 41, texts/frame: 80 | — | ⚠️ over: time 1.62 ms > 1 ms (+62%) (scale 0.89x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 1.06 ms | 21.1 KiB | 286 | dispatch-ns/op: 16510, hits/frame: 69, late-ns/op: 349300, late-paints/op: 0.885, p95-ns: 1449000, paint-ns/op: 503300, paints/op: 1.007, publish-ns/op: 192300, rects/frame: 39, texts/frame: 72 | — | ⚠️ over: time 1.06 ms > 1 ms (+6%) |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 771 µs | 19.5 KiB | 269 | dispatch-ns/op: 6745, hits/frame: 69, late-ns/op: 290500, late-paints/op: 1, p95-ns: 500700, paint-ns/op: 331700, paints/op: 1.006, publish-ns/op: 141800, rects/frame: 39, texts/frame: 72 | — | ✅ within (scale 0.73x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 809 µs | 24.4 KiB | 320.5 | dispatch-ns/op: 6613, hits/frame: 69, late-ns/op: 295200, late-paints/op: 1, p95-ns: 512600, paint-ns/op: 343400, paints/op: 1.008, publish-ns/op: 142500, rects/frame: 39, texts/frame: 72 | — | ✅ within |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 794 µs | 22.9 KiB | 301 | dispatch-ns/op: 6788, hits/frame: 69, late-ns/op: 293100, late-paints/op: 1, p95-ns: 502500, paint-ns/op: 332500, paints/op: 1.007, publish-ns/op: 142100, rects/frame: 39, texts/frame: 72 | — | ✅ within (scale 0.98x vs 100KiB <= 2x) |

This report never fails the build; overruns are findings to fix or to justify in the PR.

