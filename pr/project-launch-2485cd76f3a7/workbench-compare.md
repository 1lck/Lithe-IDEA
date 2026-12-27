36 of 36 benchmarks have a base result
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/1000rows: 7396472 ns/op, 229% above the median 2246860 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/1000rows: 755 allocs/op, was 714
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/1000rows: 395142 ns/op, 22% above the median 324532 of the last 1 runs
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 696 allocs/op, was 676
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2730972 ns/op, 18% above the median 2311260 of the last 1 runs
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2907 allocs/op, was 2899
REGRESSION BenchmarkWorkbenchOutputScroll/wheel/4000lines: 105 allocs/op, was 103
REGRESSION BenchmarkWorkbenchType/plain/100KiB: 204 allocs/op, was 203
REGRESSION BenchmarkWorkbenchType/plain/10MiB: 157 allocs/op, was 155
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 161 allocs/op, was 160
REGRESSION BenchmarkWorkbenchType/breakpointEnd/100KiB: 203 allocs/op, was 201
REGRESSION BenchmarkWorkbenchType/breakpointEnd/10MiB: 186 allocs/op, was 184
REGRESSION BenchmarkWorkbenchTypeLayers/window/100KiB: 58 allocs/op, was 48
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/100KiB: 1242707 ns/op, 34% above the median 928973 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/100KiB: 220 allocs/op, was 182
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/10MiB: 998764 ns/op, 16% above the median 861789 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/10MiB: 158 allocs/op, was 152
REGRESSION BenchmarkWorkbenchTypeLayers/console/100KiB: 300 allocs/op, was 283
REGRESSION BenchmarkWorkbenchTypeLayers/console/10MiB: 1030776 ns/op, 19% above the median 866506 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/output/100KiB: 1254038 ns/op, 38% above the median 905865 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/output/100KiB: 340 allocs/op, was 323
REGRESSION BenchmarkWorkbenchAgentStream/delta/10turns: 294 allocs/op, was 293
REGRESSION BenchmarkWorkbenchAgentStream/delta/400turns: 2953 allocs/op, was 2949
# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 36 results, 18 within budget, 18 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 7.57 ms | 2.27 MiB | 1377 |  | -10.4% ns/op, allocs -3 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 11.7 ms | 4.77 MiB | 1605 |  | -48.0% ns/op, allocs -170 | ⚠️ over: time 11.7 ms > 10 ms (+17%) |
| BenchmarkWorkbenchOpenProject/tree/20000files | 15.6 ms | 4.9 MiB | 1638 |  | -18.4% ns/op, allocs -3 | ⚠️ over: time 15.6 ms > 10 ms (+56%) (scale 1.34x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 7.4 ms | 153 KiB | 734 |  | +229.2% ns/op, allocs +37 | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 3.45 ms | 361 KiB | 1611 |  | -2.2% ns/op, allocs +2 | ✅ within (scale 0.47x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 2.99 ms | 153 KiB | 782 |  | -31.5% ns/op, allocs -62 | ⚠️ over: time 2.99 ms > 2 ms (+49%) |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 2.96 ms | 331 KiB | 1535 |  | +10.8% ns/op, allocs +44 | ⚠️ over: time 2.96 ms > 2 ms (+48%) (scale 0.99x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 395 µs | 13.3 KiB | 89 |  | +21.8% ns/op, allocs -7 | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 373 µs | 34.5 KiB | 176.5 |  | +3.2% ns/op, allocs +7 | ✅ within (scale 0.94x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 13 ms | 46.7 KiB | 410.5 |  | -4.8% ns/op, allocs +33 | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 22.1 ms | 37.8 KiB | 353 |  | +8.0% ns/op, allocs +5 | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 59.2 ms | 107 KiB | 622 |  | -10.6% ns/op, allocs -9 | ⚠️ over: time 59.2 ms > 50 ms (+18%); scale 4.56x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 258 ms | 114 KiB | 636 |  | -15.6% ns/op, allocs -2 | ✅ within (scale 11.68x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 322 µs | 6.7 KiB | 109.5 | MB/s: 0.235 | -26.5% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 342 µs | 9.62 KiB | 134 | MB/s: 0.215 | -19.5% ns/op, allocs +1 | ✅ within (scale 1.06x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 2.77 ms | 1.03 MiB | 2912 | MB/s: 23.66 | -1.2% ns/op, allocs -5 | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 2.73 ms | 1.05 MiB | 2903 | MB/s: 24.02 | +18.2% ns/op, allocs +19 | ✅ within (scale 0.99x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 303 µs | 6.68 KiB | 102 |  | +14.5% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchType/plain/100KiB | 1.29 ms | 16.4 KiB | 198 |  | +2.5% ns/op, allocs +20 | ⚠️ over: time 1.29 ms > 1 ms (+29%) |
| BenchmarkWorkbenchType/plain/10MiB | 1.01 ms | 73.8 KiB | 147.5 |  | -5.9% ns/op, allocs +1 | ⚠️ over: time 1.01 ms > 1 ms (+1%) (scale 0.78x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 1.03 ms | 14.1 KiB | 186 |  | +0.2% ns/op, allocs -3 | ⚠️ over: time 1.03 ms > 1 ms (+3%) |
| BenchmarkWorkbenchType/breakpoint/10MiB | 958 µs | 54.1 KiB | 148.5 |  | -0.9% ns/op, allocs -1 | ✅ within (scale 0.93x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 1.07 ms | 14 KiB | 184 |  | +0.5% ns/op, allocs -6 | ⚠️ over: time 1.07 ms > 1 ms (+7%) |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 1.08 ms | 61.9 KiB | 172 |  | +5.2% ns/op, allocs -2 | ⚠️ over: time 1.08 ms > 1 ms (+8%) (scale 1.01x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 1.08 ms | 14.4 KiB | 188 |  | +0.9% ns/op, allocs -4 | ⚠️ over: time 1.08 ms > 1 ms (+8%) |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 1.11 ms | 62.2 KiB | 178.5 |  | -23.1% ns/op, allocs +2 | ⚠️ over: time 1.11 ms > 1 ms (+11%) (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 79.7 µs | 6.66 KiB | 57.5 | dispatch-ns/op: 6687, hits/frame: 1, late-ns/op: 42.72, late-paints/op: 0, p95-ns: 154000, paint-ns/op: 55450, paints/op: 1, publish-ns/op: 17510, rects/frame: 5, texts/frame: 72 | -40.3% ns/op, allocs +14 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 69.3 µs | 3.86 KiB | 23 | dispatch-ns/op: 8193, hits/frame: 1, late-ns/op: 37.36, late-paints/op: 0, p95-ns: 139600, paint-ns/op: 41620, paints/op: 1, publish-ns/op: 19260, rects/frame: 5, texts/frame: 72 | +9.3% ns/op, allocs = | ✅ within (scale 0.87x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 1.24 ms | 16.9 KiB | 203 | dispatch-ns/op: 23910, hits/frame: 57, late-ns/op: 394900, late-paints/op: 0.9913, p95-ns: 1404000, paint-ns/op: 643600, paints/op: 1.019, publish-ns/op: 173500, rects/frame: 40, texts/frame: 81 | +33.8% ns/op, allocs +33 | ⚠️ over: time 1.24 ms > 1 ms (+24%) |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 999 µs | 56.1 KiB | 149.5 | dispatch-ns/op: 17860, hits/frame: 57, late-ns/op: 317300, late-paints/op: 1, p95-ns: 1082000, paint-ns/op: 514400, paints/op: 1.016, publish-ns/op: 150000, rects/frame: 40, texts/frame: 81 | +15.9% ns/op, allocs +3 | ✅ within (scale 0.80x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 1.01 ms | 21.2 KiB | 293 | dispatch-ns/op: 15780, hits/frame: 71, late-ns/op: 375400, late-paints/op: 1, p95-ns: 964200, paint-ns/op: 440200, paints/op: 1.014, publish-ns/op: 174700, rects/frame: 39, texts/frame: 73 | +11.7% ns/op, allocs +14 | ⚠️ over: time 1.01 ms > 1 ms (+1%) |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 1.03 ms | 61.6 KiB | 274 | dispatch-ns/op: 17200, hits/frame: 71, late-ns/op: 393100, late-paints/op: 0.998, p95-ns: 997800, paint-ns/op: 439900, paints/op: 1.011, publish-ns/op: 178800, rects/frame: 39, texts/frame: 73 | +19.0% ns/op, allocs +6 | ⚠️ over: time 1.03 ms > 1 ms (+3%) (scale 1.03x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 1.25 ms | 25.9 KiB | 334 | dispatch-ns/op: 20380, hits/frame: 71, late-ns/op: 463200, late-paints/op: 1, p95-ns: 1174000, paint-ns/op: 509300, paints/op: 1.012, publish-ns/op: 188900, rects/frame: 39, texts/frame: 73 | +38.4% ns/op, allocs +22 | ⚠️ over: time 1.25 ms > 1 ms (+25%) |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 1.1 ms | 23.5 KiB | 302.5 | dispatch-ns/op: 17690, hits/frame: 71, late-ns/op: 402500, late-paints/op: 1, p95-ns: 942800, paint-ns/op: 443500, paints/op: 1.007, publish-ns/op: 177300, rects/frame: 39, texts/frame: 73 | +5.8% ns/op, allocs +2 | ⚠️ over: time 1.1 ms > 1 ms (+10%) (scale 0.88x vs 100KiB <= 2x) |
| BenchmarkWorkbenchAgentStream/delta/10turns | 620 µs | 113 KiB | 292 |  | +4.3% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/400turns | 5.12 ms | 4.91 MiB | 2942 |  | +2.8% ns/op, allocs +3 | ⚠️ over: time 5.12 ms > 1 ms (+412%); B/op 4.91 MiB > 128 KiB (+3831%); scale 8.27x vs 10turns > 1.5x |

This report never fails the build; overruns are findings to fix or to justify in the PR.

