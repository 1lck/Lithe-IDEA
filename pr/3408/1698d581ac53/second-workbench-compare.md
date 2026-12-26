36 of 36 benchmarks have a base result
REGRESSION BenchmarkWorkbenchStartup/welcome: 7344168 ns/op, 24% above the median 5943712 of the last 1 runs
REGRESSION BenchmarkWorkbenchStartup/welcome: 1655 allocs/op, was 1475
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 13271806 ns/op, 36% above the median 9733830 of the last 1 runs
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 1895 allocs/op, was 1557
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 14108296 ns/op, 31% above the median 10739922 of the last 1 runs
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 1837 allocs/op, was 1566
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/1000rows: 2300926 ns/op, 16% above the median 1978230 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/1000rows: 705 allocs/op, was 699
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/20000rows: 2245446 ns/op, 20% above the median 1866496 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/20000rows: 2806 allocs/op, was 1188
REGRESSION BenchmarkWorkbenchTreeSelect/click/1000rows: 3001457 ns/op, 60% above the median 1870562 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeSelect/click/1000rows: 895 allocs/op, was 812
REGRESSION BenchmarkWorkbenchTreeSelect/click/20000rows: 2931223 ns/op, 58% above the median 1857086 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeSelect/click/20000rows: 1769 allocs/op, was 1624
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/1000rows: 390670 ns/op, 26% above the median 309138 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/20000rows: 404599 ns/op, 29% above the median 312872 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/20000rows: 213 allocs/op, was 166
REGRESSION BenchmarkWorkbenchSearch/cold/1000files: 26678090 ns/op, 46% above the median 18308487 of the last 1 runs
REGRESSION BenchmarkWorkbenchSearch/cold/1000files: 806 allocs/op, was 351
REGRESSION BenchmarkWorkbenchSearch/warm/20000files: 63650693 ns/op, 19% above the median 53684026 of the last 1 runs
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 309456062 ns/op, 48% above the median 209447500 of the last 1 runs
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 659 allocs/op, was 656
REGRESSION BenchmarkWorkbenchOutputAppend/line/4000lines: 329495 ns/op, 16% above the median 283810 of the last 1 runs
REGRESSION BenchmarkWorkbenchOutputAppend/line/4000lines: 138 allocs/op, was 136
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/0lines: 2911 allocs/op, was 2884
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2815151 ns/op, 18% above the median 2378060 of the last 1 runs
REGRESSION BenchmarkWorkbenchAgentStream/delta/10turns: 1005577 ns/op, 18% above the median 852056 of the last 1 runs
REGRESSION BenchmarkWorkbenchAgentStream/delta/10turns: 321 allocs/op, was 309
REGRESSION BenchmarkWorkbenchAgentStream/delta/400turns: 1167876 ns/op, 20% above the median 977177 of the last 1 runs
REGRESSION BenchmarkWorkbenchAgentStream/delta/400turns: 556 allocs/op, was 553
REGRESSION BenchmarkWorkbenchType/plain/10MiB: 163 allocs/op, was 160
REGRESSION BenchmarkWorkbenchType/breakpoint/100KiB: 1102250 ns/op, 18% above the median 936474 of the last 1 runs
REGRESSION BenchmarkWorkbenchType/breakpoint/100KiB: 252 allocs/op, was 205
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 1334558 ns/op, 45% above the median 917302 of the last 1 runs
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 183 allocs/op, was 163
REGRESSION BenchmarkWorkbenchType/breakpointBelow/100KiB: 1241860 ns/op, 29% above the median 966333 of the last 1 runs
REGRESSION BenchmarkWorkbenchType/breakpointBelow/100KiB: 206 allocs/op, was 203
REGRESSION BenchmarkWorkbenchType/breakpointEnd/100KiB: 1162252 ns/op, 18% above the median 985287 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/window/100KiB: 58 allocs/op, was 57
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/100KiB: 202 allocs/op, was 181
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/10MiB: 913036 ns/op, 15% above the median 793035 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/console/100KiB: 920816 ns/op, 16% above the median 794912 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/console/100KiB: 311 allocs/op, was 310
REGRESSION BenchmarkWorkbenchTypeLayers/output/100KiB: 1055809 ns/op, 26% above the median 834862 of the last 1 runs
REGRESSION BenchmarkWorkbenchTypeLayers/output/100KiB: 352 allocs/op, was 336
# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 36 results, 21 within budget, 15 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 7.34 ms | 2.27 MiB | 1352 |  | +23.6% ns/op, allocs -7 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 13.3 ms | 4.74 MiB | 1552 |  | +36.3% ns/op, allocs +66 | ⚠️ over: time 13.3 ms > 10 ms (+33%) |
| BenchmarkWorkbenchOpenProject/tree/20000files | 14.1 ms | 4.8 MiB | 1740 |  | +31.4% ns/op, allocs +229 | ⚠️ over: time 14.1 ms > 10 ms (+41%) (scale 1.06x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 2.3 ms | 145 KiB | 701 |  | +16.3% ns/op, allocs +6 | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 2.25 ms | 284 KiB | 1289 |  | +20.3% ns/op, allocs +123 | ✅ within (scale 0.98x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 3 ms | 149 KiB | 784.5 |  | +60.5% ns/op, allocs +26 | ⚠️ over: time 3 ms > 2 ms (+50%) |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 2.93 ms | 326 KiB | 1553 |  | +57.8% ns/op, allocs +319 | ⚠️ over: time 2.93 ms > 2 ms (+47%) (scale 0.98x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 391 µs | 13.5 KiB | 89.5 |  | +26.4% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 405 µs | 36.1 KiB | 185.5 |  | +29.3% ns/op, allocs +22 | ✅ within (scale 1.04x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 13.4 ms | 35.5 KiB | 327.5 |  | +2.1% ns/op, allocs -74 | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 26.7 ms | 45.9 KiB | 435.5 |  | +45.7% ns/op, allocs +98 | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 63.7 ms | 106 KiB | 629.5 |  | +18.6% ns/op, allocs -4 | ⚠️ over: time 63.7 ms > 50 ms (+27%); scale 4.74x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 309 ms | 112 KiB | 655 |  | +47.7% ns/op, allocs +4 | ✅ within (scale 11.60x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 317 µs | 6.71 KiB | 109 | MB/s: 0.23 | +12.6% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 329 µs | 10.1 KiB | 136.5 | MB/s: 0.22 | +16.1% ns/op, allocs +4 | ✅ within (scale 1.04x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 2.73 ms | 1.02 MiB | 2885 | MB/s: 24.02 | +12.1% ns/op, allocs +7 | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 2.82 ms | 1.04 MiB | 2868 | MB/s: 23.3 | +18.4% ns/op, allocs -26 | ✅ within (scale 1.03x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 325 µs | 6.57 KiB | 101 |  | +14.5% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/10turns | 1.01 ms | 45.6 KiB | 309.5 |  | +18.0% ns/op, allocs +2 | ⚠️ over: time 1.01 ms > 1 ms (+1%) |
| BenchmarkWorkbenchAgentStream/delta/400turns | 1.17 ms | 109 KiB | 555 |  | +19.5% ns/op, allocs +9 | ⚠️ over: time 1.17 ms > 1 ms (+17%) (scale 1.16x vs 10turns <= 1.5x) |
| BenchmarkWorkbenchType/plain/100KiB | 1.07 ms | 11.5 KiB | 157.5 |  | +12.4% ns/op, allocs -18 | ⚠️ over: time 1.07 ms > 1 ms (+7%) |
| BenchmarkWorkbenchType/plain/10MiB | 958 µs | 57.4 KiB | 147 |  | +3.9% ns/op, allocs -7 | ✅ within (scale 0.89x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 1.1 ms | 18.1 KiB | 224.5 |  | +17.7% ns/op, allocs +27 | ⚠️ over: time 1.1 ms > 1 ms (+10%) |
| BenchmarkWorkbenchType/breakpoint/10MiB | 1.33 ms | 72.7 KiB | 162 |  | +45.5% ns/op, allocs +2 | ⚠️ over: time 1.33 ms > 1 ms (+33%) (scale 1.21x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 1.24 ms | 15.5 KiB | 201 |  | +28.5% ns/op, allocs +1 | ⚠️ over: time 1.24 ms > 1 ms (+24%) |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 962 µs | 58.2 KiB | 174.5 |  | +0.3% ns/op, allocs -10 | ✅ within (scale 0.77x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 1.16 ms | 14.6 KiB | 191.5 |  | +18.0% ns/op, allocs -12 | ⚠️ over: time 1.16 ms > 1 ms (+16%) |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 1.02 ms | 64.4 KiB | 175 |  | +6.0% ns/op, allocs -10 | ⚠️ over: time 1.02 ms > 1 ms (+2%) (scale 0.88x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 80.8 µs | 6.42 KiB | 55.5 | dispatch-ns/op: 6963, hits/frame: 1, late-ns/op: 37.5, late-paints/op: 0, p95-ns: 157400, paint-ns/op: 56630, paints/op: 1, publish-ns/op: 17090, rects/frame: 5, texts/frame: 72 | +1.1% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 61.3 µs | 3.86 KiB | 23 | dispatch-ns/op: 7394, hits/frame: 1, late-ns/op: 30.77, late-paints/op: 0, p95-ns: 111100, paint-ns/op: 38110, paints/op: 1, publish-ns/op: 15590, rects/frame: 5, texts/frame: 72 | +0.8% ns/op, allocs = | ✅ within (scale 0.76x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 935 µs | 14.9 KiB | 197.5 | dispatch-ns/op: 14400, hits/frame: 56, late-ns/op: 285900, late-paints/op: 1, p95-ns: 1006000, paint-ns/op: 493800, paints/op: 1.014, publish-ns/op: 141100, rects/frame: 40.5, texts/frame: 80 | +12.6% ns/op, allocs +21 | ✅ within |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 913 µs | 12.2 KiB | 160 | dispatch-ns/op: 15580, hits/frame: 56, late-ns/op: 284400, late-paints/op: 1, p95-ns: 926800, paint-ns/op: 473900, paints/op: 1.012, publish-ns/op: 137900, rects/frame: 40, texts/frame: 80 | +15.1% ns/op, allocs +5 | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 921 µs | 22.7 KiB | 307 | dispatch-ns/op: 14440, hits/frame: 69, late-ns/op: 341000, late-paints/op: 1, p95-ns: 832500, paint-ns/op: 400200, paints/op: 1.008, publish-ns/op: 163400, rects/frame: 39, texts/frame: 72 | +15.8% ns/op, allocs +19 | ✅ within |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 910 µs | 19.5 KiB | 272 | dispatch-ns/op: 15840, hits/frame: 69, late-ns/op: 344400, late-paints/op: 1, p95-ns: 799000, paint-ns/op: 385400, paints/op: 1.008, publish-ns/op: 165100, rects/frame: 39, texts/frame: 72 | +5.7% ns/op, allocs +2 | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 1.06 ms | 26.8 KiB | 341.5 | dispatch-ns/op: 16870, hits/frame: 69, late-ns/op: 379600, late-paints/op: 1, p95-ns: 936100, paint-ns/op: 432200, paints/op: 1.009, publish-ns/op: 173400, rects/frame: 38.5, texts/frame: 72 | +26.5% ns/op, allocs +21 | ⚠️ over: time 1.06 ms > 1 ms (+6%) |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 1.02 ms | 23.5 KiB | 304 | dispatch-ns/op: 17280, hits/frame: 69, late-ns/op: 374700, late-paints/op: 1, p95-ns: 813500, paint-ns/op: 405200, paints/op: 1.006, publish-ns/op: 170100, rects/frame: 38, texts/frame: 72 | +4.3% ns/op, allocs -3 | ⚠️ over: time 1.02 ms > 1 ms (+2%) (scale 0.96x vs 100KiB <= 2x) |

This report never fails the build; overruns are findings to fix or to justify in the PR.

