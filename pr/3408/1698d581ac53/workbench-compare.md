36 of 36 benchmarks have a base result
REGRESSION BenchmarkWorkbenchStartup/welcome: 1493 allocs/op, was 1486
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 1687 allocs/op, was 1563
REGRESSION BenchmarkWorkbenchTreeSelect/click/1000rows: 876 allocs/op, was 828
REGRESSION BenchmarkWorkbenchTreeSelect/click/20000rows: 1284 allocs/op, was 1236
REGRESSION BenchmarkWorkbenchSearch/cold/1000files: 894 allocs/op, was 446
REGRESSION BenchmarkWorkbenchSearch/warm/20000files: 642 allocs/op, was 638
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 662 allocs/op, was 655
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/0lines: 2911 allocs/op, was 2883
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/4000lines: 2925 allocs/op, was 2896
REGRESSION BenchmarkWorkbenchAgentStream/delta/10turns: 318 allocs/op, was 317
REGRESSION BenchmarkWorkbenchAgentStream/delta/400turns: 554 allocs/op, was 553
REGRESSION BenchmarkWorkbenchType/plain/100KiB: 221 allocs/op, was 208
REGRESSION BenchmarkWorkbenchType/plain/10MiB: 165 allocs/op, was 163
REGRESSION BenchmarkWorkbenchType/breakpoint/100KiB: 246 allocs/op, was 203
REGRESSION BenchmarkWorkbenchType/breakpoint/10MiB: 165 allocs/op, was 163
REGRESSION BenchmarkWorkbenchType/breakpointBelow/100KiB: 209 allocs/op, was 205
REGRESSION BenchmarkWorkbenchType/breakpointBelow/10MiB: 193 allocs/op, was 185
REGRESSION BenchmarkWorkbenchType/breakpointEnd/100KiB: 226 allocs/op, was 207
REGRESSION BenchmarkWorkbenchTypeLayers/workbench/10MiB: 163 allocs/op, was 162
# Workbench performance report

- Machine: darwin/arm64, Apple M4
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: judged (the CPU matches the reference machine)
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: darwin/arm64, Apple M4

Summary: 36 results, 30 within budget, 6 over budget, 0 without budget

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 5.85 ms | 2.27 MiB | 1354 |  | -14.0% ns/op, allocs -14 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/1000files | 9.84 ms | 4.56 MiB | 1511 |  | -4.5% ns/op, allocs -11 | ✅ within |
| BenchmarkWorkbenchOpenProject/tree/20000files | 10.3 ms | 4.59 MiB | 1482 |  | -2.3% ns/op, allocs -49 | ⚠️ over: time 10.3 ms > 10 ms (+3%) (scale 1.05x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 1.75 ms | 142 KiB | 690.5 |  | -0.4% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 1.68 ms | 239 KiB | 1098 |  | -19.2% ns/op, allocs -131 | ✅ within (scale 0.96x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 1.63 ms | 116 KiB | 747.5 |  | -12.7% ns/op, allocs +7 | ✅ within |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 2.1 ms | 248 KiB | 1267 |  | +11.7% ns/op, allocs +35 | ⚠️ over: time 2.1 ms > 2 ms (+5%) (scale 1.28x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 348 µs | 13.1 KiB | 89 |  | +5.7% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 321 µs | 32.9 KiB | 171 |  | +1.6% ns/op, allocs +5 | ✅ within (scale 0.92x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 11.2 ms | 35.3 KiB | 326 |  | +1.1% ns/op, allocs -19 | ✅ within |
| BenchmarkWorkbenchSearch/cold/1000files | 18.4 ms | 37.2 KiB | 349.5 |  | +6.1% ns/op, allocs +10 | ✅ within |
| BenchmarkWorkbenchSearch/warm/20000files | 54.4 ms | 107 KiB | 635 |  | +1.0% ns/op, allocs +6 | ⚠️ over: time 54.4 ms > 50 ms (+9%); scale 4.87x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 201 ms | 111 KiB | 656.5 |  | -4.3% ns/op, allocs +4 | ✅ within (scale 10.93x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 301 µs | 6.93 KiB | 110.5 | MB/s: 0.25 | +7.6% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 278 µs | 9.93 KiB | 136 | MB/s: 0.27 | +2.9% ns/op, allocs +3 | ✅ within (scale 0.92x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 2.4 ms | 1.02 MiB | 2883 | MB/s: 27.29 | +3.9% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 2.32 ms | 1.04 MiB | 2868 | MB/s: 28.25 | +1.5% ns/op, allocs -12 | ✅ within (scale 0.97x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 254 µs | 6.98 KiB | 103.5 |  | +1.9% ns/op, allocs +3 | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/10turns | 862 µs | 46.8 KiB | 317.5 |  | +10.0% ns/op, allocs +9 | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/400turns | 971 µs | 108 KiB | 552 |  | +4.9% ns/op, allocs +9 | ✅ within (scale 1.13x vs 10turns <= 1.5x) |
| BenchmarkWorkbenchType/plain/100KiB | 986 µs | 16 KiB | 204 |  | +2.7% ns/op, allocs +8 | ✅ within |
| BenchmarkWorkbenchType/plain/10MiB | 979 µs | 12.8 KiB | 163 |  | +5.1% ns/op, allocs +3 | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 1.02 ms | 16.8 KiB | 211.5 |  | +6.3% ns/op, allocs +11 | ⚠️ over: time 1.02 ms > 1 ms (+2%) |
| BenchmarkWorkbenchType/breakpoint/10MiB | 875 µs | 12.4 KiB | 160 |  | -6.5% ns/op, allocs -2 | ✅ within (scale 0.86x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 821 µs | 15.4 KiB | 194.5 |  | -16.8% ns/op, allocs -10 | ✅ within |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 781 µs | 14.3 KiB | 182 |  | -20.2% ns/op, allocs -2 | ✅ within (scale 0.95x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 830 µs | 14.6 KiB | 195 |  | -16.5% ns/op, allocs -11 | ✅ within |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 795 µs | 14.4 KiB | 182 |  | -18.2% ns/op, allocs -3 | ✅ within (scale 0.96x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 74.1 µs | 6.16 KiB | 53.5 | dispatch-ns/op: 5804, hits/frame: 1, late-ns/op: 33.36, late-paints/op: 0, p95-ns: 102400, paint-ns/op: 53370, paints/op: 1, publish-ns/op: 15280, rects/frame: 5, texts/frame: 72 | -8.0% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 58 µs | 3.86 KiB | 24 | dispatch-ns/op: 6380, hits/frame: 1, late-ns/op: 28.82, late-paints/op: 0, p95-ns: 103600, paint-ns/op: 36060, paints/op: 1, publish-ns/op: 15470, rects/frame: 5, texts/frame: 72 | -4.9% ns/op, allocs +1 | ✅ within (scale 0.78x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 809 µs | 12.1 KiB | 169 | dispatch-ns/op: 8315, hits/frame: 56, late-ns/op: 245900, late-paints/op: 1, p95-ns: 601200, paint-ns/op: 425000, paints/op: 1.014, publish-ns/op: 129500, rects/frame: 40.5, texts/frame: 80 | -16.4% ns/op, allocs -31 | ✅ within |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 874 µs | 12 KiB | 158 | dispatch-ns/op: 12930, hits/frame: 56, late-ns/op: 271600, late-paints/op: 1, p95-ns: 837300, paint-ns/op: 452400, paints/op: 1.011, publish-ns/op: 137100, rects/frame: 40.5, texts/frame: 80 | -5.4% ns/op, allocs -3 | ✅ within (scale 1.08x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 971 µs | 23.1 KiB | 310 | dispatch-ns/op: 16120, hits/frame: 69, late-ns/op: 359300, late-paints/op: 1, p95-ns: 929900, paint-ns/op: 425200, paints/op: 1.01, publish-ns/op: 171600, rects/frame: 38.5, texts/frame: 72 | +1.5% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 949 µs | 19.6 KiB | 272 | dispatch-ns/op: 15880, hits/frame: 69, late-ns/op: 359900, late-paints/op: 1, p95-ns: 860000, paint-ns/op: 401000, paints/op: 1.004, publish-ns/op: 172200, rects/frame: 38, texts/frame: 72 | +3.8% ns/op, allocs = | ✅ within (scale 0.98x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 1.04 ms | 26.7 KiB | 340.5 | dispatch-ns/op: 16100, hits/frame: 69, late-ns/op: 374000, late-paints/op: 1, p95-ns: 950400, paint-ns/op: 430800, paints/op: 1.009, publish-ns/op: 174400, rects/frame: 38, texts/frame: 72 | +2.8% ns/op, allocs +1 | ⚠️ over: time 1.04 ms > 1 ms (+4%) |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 1.03 ms | 23.5 KiB | 304 | dispatch-ns/op: 16730, hits/frame: 69, late-ns/op: 378500, late-paints/op: 1, p95-ns: 886300, paint-ns/op: 413800, paints/op: 1.005, publish-ns/op: 173000, rects/frame: 39, texts/frame: 72 | +4.2% ns/op, allocs = | ⚠️ over: time 1.03 ms > 1 ms (+3%) (scale 0.98x vs 100KiB <= 2x) |

This report never fails the build; overruns are findings to fix or to justify in the PR.

