# 重点场景复测

同机交替，每轮按场景轮换两端顺序。奇数轮先基线，偶数轮先分支，每侧各六轮，200 ms。版本与[首轮报告](../report.md)相同。

|场景|样本|ns/op 基线 → 分支|allocs/op 基线 → 分支|判定|
|---|---|---|---|---|
|BenchmarkWorkbenchSearch/cold/1000files|6 × 2|15585638.5 → 15637318|337 → 334|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/20000files|6 × 2|179915833.5 → 181275875|630 → 629|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/1000files|6 × 2|9407366.5 → 9442460.5|319 → 318.5|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/20000files|6 × 2|50774135.5 → 50926239.5|627.5 → 634|已有超预算；分配峰值增加；需复核|
|BenchmarkProjectTreeFirstExpand500|6 × 2|5197721 → 4996933|3991.5 → 3943.5|阈值内/可能波动|
|BenchmarkCoreCommand/GitDiff/2000lines|6 × 2|15362979.5 → 14244713.5|12810 → 12814.5|分配峰值增加；需复核|
