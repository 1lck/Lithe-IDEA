36 of 36 benchmarks have a base result
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 12535108 ns/op, 19% above the median 10496580 of the last 1 runs
REGRESSION BenchmarkWorkbenchOpenProject/tree/1000files: 1968 allocs/op, was 1733
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 15478272 ns/op, 25% above the median 12368006 of the last 1 runs
REGRESSION BenchmarkWorkbenchOpenProject/tree/20000files: 2040 allocs/op, was 1800
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/1000rows: 8771899 ns/op, 16% above the median 7531621 of the last 1 runs
REGRESSION BenchmarkWorkbenchTreeExpand/folder100/20000rows: 3697 allocs/op, was 3686
REGRESSION BenchmarkWorkbenchTreeSelect/click/1000rows: 1163 allocs/op, was 1131
REGRESSION BenchmarkWorkbenchTreeScroll/wheel/1000rows: 127 allocs/op, was 123
REGRESSION BenchmarkWorkbenchSearch/cold/1000files: 594 allocs/op, was 593
REGRESSION BenchmarkWorkbenchSearch/warm/20000files: 697 allocs/op, was 694
REGRESSION BenchmarkWorkbenchSearch/cold/20000files: 754 allocs/op, was 724
REGRESSION BenchmarkWorkbenchOutputAppend/line/0lines: 137 allocs/op, was 136
REGRESSION BenchmarkWorkbenchOutputAppend/64KiB/0lines: 2959 allocs/op, was 2955
REGRESSION BenchmarkWorkbenchOutputScroll/wheel/4000lines: 130 allocs/op, was 129
REGRESSION BenchmarkWorkbenchType/breakpoint/100KiB: 219 allocs/op, was 215
REGRESSION BenchmarkWorkbenchType/breakpointBelow/100KiB: 248 allocs/op, was 243
REGRESSION BenchmarkWorkbenchType/breakpointEnd/100KiB: 248 allocs/op, was 243
REGRESSION BenchmarkWorkbenchTypeLayers/console/100KiB: 318 allocs/op, was 316
REGRESSION BenchmarkWorkbenchTypeLayers/console/10MiB: 310 allocs/op, was 308
REGRESSION BenchmarkWorkbenchTypeLayers/output/100KiB: 351 allocs/op, was 348
REGRESSION BenchmarkWorkbenchTypeLayers/output/10MiB: 341 allocs/op, was 340
REGRESSION BenchmarkWorkbenchAgentStream/delta/10turns: 296 allocs/op, was 294
REGRESSION BenchmarkWorkbenchAgentStream/delta/400turns: 11489662 ns/op, 23% above the median 9331846 of the last 1 runs
# Workbench performance report

- Machine: linux/amd64, AMD EPYC 7763 64-Core Processor
- Reference machine: m4-mbp (physical), Apple M4
- Time budgets: not judged: CPU differs from the reference machine
- Large size: 10MiB
- Samples: 6 per benchmark
- Base machine: linux/amd64, AMD EPYC 7763 64-Core Processor

Summary: 36 results, 27 within budget, 2 over budget, 0 without budget, 7 not judged

| Benchmark | ns/op | B/op | allocs/op | extra metrics | vs base | Budget |
| --- | ---: | ---: | ---: | --- | --- | --- |
| BenchmarkWorkbenchStartup/welcome | 2.6 ms (not judged: CPU differs from the reference machine) | 2.27 MiB | 1340 |  | -4.6% ns/op, allocs +7 | — not judged |
| BenchmarkWorkbenchOpenProject/tree/1000files | 12.5 ms (not judged: CPU differs from the reference machine) | 4.53 MiB | 1732 |  | +19.4% ns/op, allocs +117 | — not judged |
| BenchmarkWorkbenchOpenProject/tree/20000files | 15.5 ms (not judged: CPU differs from the reference machine) | 4.69 MiB | 1829 |  | +25.1% ns/op, allocs +151 | ✅ within (scale 1.23x vs 1000files <= 1.5x) |
| BenchmarkWorkbenchTreeExpand/folder100/1000rows | 8.77 ms (not judged: CPU differs from the reference machine) | 280 KiB | 1441 |  | +16.5% ns/op, allocs +30 | — not judged |
| BenchmarkWorkbenchTreeExpand/folder100/20000rows | 7.92 ms (not judged: CPU differs from the reference machine) | 705 KiB | 3217 |  | -6.2% ns/op, allocs -368 | ✅ within (scale 0.90x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeSelect/click/1000rows | 4.91 ms (not judged: CPU differs from the reference machine) | 271 KiB | 1118 |  | +0.7% ns/op, allocs +18 | — not judged |
| BenchmarkWorkbenchTreeSelect/click/20000rows | 5.3 ms (not judged: CPU differs from the reference machine) | 569 KiB | 2452 |  | -0.0% ns/op, allocs -66 | ✅ within (scale 1.08x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchTreeScroll/wheel/1000rows | 686 µs (not judged: CPU differs from the reference machine) | 16.8 KiB | 122 |  | -0.0% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchTreeScroll/wheel/20000rows | 714 µs (not judged: CPU differs from the reference machine) | 55.3 KiB | 281.5 |  | -1.1% ns/op, allocs -5 | ✅ within (scale 1.04x vs 1000rows <= 1.5x) |
| BenchmarkWorkbenchSearch/warm/1000files | 7.1 ms (not judged: CPU differs from the reference machine) | 50.5 KiB | 456.5 |  | +1.1% ns/op, allocs -1 | — not judged |
| BenchmarkWorkbenchSearch/cold/1000files | 16.4 ms (not judged: CPU differs from the reference machine) | 70.7 KiB | 590.5 |  | -0.6% ns/op, allocs +10 | — not judged |
| BenchmarkWorkbenchSearch/warm/20000files | 31.8 ms (not judged: CPU differs from the reference machine) | 109 KiB | 692.5 |  | +0.4% ns/op, allocs +3 | ⚠️ over: scale 4.48x vs 1000files > 4x |
| BenchmarkWorkbenchSearch/cold/20000files | 221 ms (not judged: CPU differs from the reference machine) | 113 KiB | 695.5 |  | +0.9% ns/op, allocs +23 | ✅ within (scale 13.49x vs 1000files <= 25x) |
| BenchmarkWorkbenchOutputAppend/line/0lines | 679 µs (not judged: CPU differs from the reference machine) | 11.3 KiB | 136 | MB/s: 0.11 | +2.8% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchOutputAppend/line/4000lines | 709 µs (not judged: CPU differs from the reference machine) | 12.1 KiB | 162 | MB/s: 0.1 | +2.0% ns/op, allocs +1 | ✅ within (scale 1.04x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputAppend/64KiB/0lines | 4.66 ms (not judged: CPU differs from the reference machine) | 1.05 MiB | 2956 | MB/s: 14.07 | +0.7% ns/op, allocs +2 | — not judged |
| BenchmarkWorkbenchOutputAppend/64KiB/4000lines | 4.62 ms (not judged: CPU differs from the reference machine) | 1.05 MiB | 2914 | MB/s: 14.2 | +1.2% ns/op, allocs -23 | ✅ within (scale 0.99x vs 0lines <= 1.5x) |
| BenchmarkWorkbenchOutputScroll/wheel/4000lines | 620 µs (not judged: CPU differs from the reference machine) | 8.25 KiB | 126 |  | +2.8% ns/op, allocs -2 | ✅ within |
| BenchmarkWorkbenchType/plain/100KiB | 1.87 ms (not judged: CPU differs from the reference machine) | 16 KiB | 212 |  | +0.5% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchType/plain/10MiB | 1.87 ms (not judged: CPU differs from the reference machine) | 12.9 KiB | 183 |  | +2.7% ns/op, allocs +1 | ✅ within (scale 1.00x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpoint/100KiB | 1.92 ms (not judged: CPU differs from the reference machine) | 16.1 KiB | 213.5 |  | +1.8% ns/op, allocs -1 | ✅ within |
| BenchmarkWorkbenchType/breakpoint/10MiB | 1.89 ms (not judged: CPU differs from the reference machine) | 12.9 KiB | 184 |  | +4.0% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointBelow/100KiB | 1.96 ms (not judged: CPU differs from the reference machine) | 18.8 KiB | 243 |  | +1.7% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchType/breakpointBelow/10MiB | 1.95 ms (not judged: CPU differs from the reference machine) | 15.5 KiB | 212 |  | +1.2% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchType/breakpointEnd/100KiB | 1.99 ms (not judged: CPU differs from the reference machine) | 18.9 KiB | 242 |  | +2.7% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchType/breakpointEnd/10MiB | 1.97 ms (not judged: CPU differs from the reference machine) | 15.5 KiB | 212 |  | +4.1% ns/op, allocs = | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/window/100KiB | 231 µs (not judged: CPU differs from the reference machine) | 9.66 KiB | 84.5 | dispatch-ns/op: 14550, hits/frame: 1, late-ns/op: 125.6, late-paints/op: 0, p95-ns: 359200, paint-ns/op: 175100, paints/op: 1, publish-ns/op: 41210, rects/frame: 5, texts/frame: 72 | -0.6% ns/op, allocs -3 | ✅ within |
| BenchmarkWorkbenchTypeLayers/window/10MiB | 83.7 µs (not judged: CPU differs from the reference machine) | 4.35 KiB | 33.5 | dispatch-ns/op: 8810, hits/frame: 1, late-ns/op: 43.04, late-paints/op: 0, p95-ns: 134500, paint-ns/op: 49470, paints/op: 1, publish-ns/op: 25100, rects/frame: 5, texts/frame: 72 | -3.8% ns/op, allocs -1 | ✅ within (scale 0.36x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/workbench/100KiB | 1.93 ms (not judged: CPU differs from the reference machine) | 15.9 KiB | 213 | dispatch-ns/op: 36360, hits/frame: 61, late-ns/op: 655100, late-paints/op: 1, p95-ns: 1349000, paint-ns/op: 942900, paints/op: 1.004, publish-ns/op: 293700, rects/frame: 40, texts/frame: 82 | +1.5% ns/op, allocs = | ✅ within |
| BenchmarkWorkbenchTypeLayers/workbench/10MiB | 1.86 ms (not judged: CPU differs from the reference machine) | 12.6 KiB | 182 | dispatch-ns/op: 36770, hits/frame: 61, late-ns/op: 638800, late-paints/op: 1, p95-ns: 1306000, paint-ns/op: 895300, paints/op: 1, publish-ns/op: 283700, rects/frame: 40, texts/frame: 82 | +1.1% ns/op, allocs = | ✅ within (scale 0.96x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/console/100KiB | 2.04 ms (not judged: CPU differs from the reference machine) | 21.2 KiB | 318 | dispatch-ns/op: 31410, hits/frame: 75, late-ns/op: 806400, late-paints/op: 1, p95-ns: 1332000, paint-ns/op: 855100, paints/op: 1, publish-ns/op: 346100, rects/frame: 39, texts/frame: 74 | -0.0% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchTypeLayers/console/10MiB | 2.05 ms (not judged: CPU differs from the reference machine) | 22.2 KiB | 310 | dispatch-ns/op: 34220, hits/frame: 75, late-ns/op: 819300, late-paints/op: 1, p95-ns: 1327000, paint-ns/op: 851500, paints/op: 1.01, publish-ns/op: 349400, rects/frame: 39, texts/frame: 74 | +2.8% ns/op, allocs +4 | ✅ within (scale 1.01x vs 100KiB <= 2x) |
| BenchmarkWorkbenchTypeLayers/output/100KiB | 2.19 ms (not judged: CPU differs from the reference machine) | 26.1 KiB | 350 | dispatch-ns/op: 33400, hits/frame: 75, late-ns/op: 830100, late-paints/op: 1, p95-ns: 1347000, paint-ns/op: 870600, paints/op: 1, publish-ns/op: 345400, rects/frame: 39, texts/frame: 74 | +1.5% ns/op, allocs +2 | ✅ within |
| BenchmarkWorkbenchTypeLayers/output/10MiB | 2.15 ms (not judged: CPU differs from the reference machine) | 27.2 KiB | 341 | dispatch-ns/op: 34430, hits/frame: 75, late-ns/op: 824600, late-paints/op: 1, p95-ns: 1307000, paint-ns/op: 843500, paints/op: 1, publish-ns/op: 343300, rects/frame: 39, texts/frame: 74 | +1.5% ns/op, allocs +1 | ✅ within (scale 0.99x vs 100KiB <= 2x) |
| BenchmarkWorkbenchAgentStream/delta/10turns | 1.48 ms (not judged: CPU differs from the reference machine) | 117 KiB | 294 |  | +0.6% ns/op, allocs +1 | ✅ within |
| BenchmarkWorkbenchAgentStream/delta/400turns | 11.5 ms (not judged: CPU differs from the reference machine) | 5.01 MiB | 2951 |  | +23.1% ns/op, allocs +4 | ⚠️ over: B/op 5.01 MiB > 128 KiB (+3905%); scale 7.78x vs 10turns > 1.5x |

This report never fails the build; overruns are findings to fix or to justify in the PR.

