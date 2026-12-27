# 重点场景复测

同机交替，每轮按场景轮换两端顺序。奇数轮先基线，偶数轮先分支，每侧各六轮，200 ms。版本与[首轮报告](../report.md)相同。

|场景|样本|ns/op 基线 → 分支|allocs/op 基线 → 分支|判定|
|---|---|---|---|---|
|BenchmarkEditorSyntaxFirstUse/java|6 × 2|55145.5 → 55608.5|137 → 138|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|6 × 2|308877.5 → 313187.5|640 → 641.5|worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWrapSettle/10MiB|6 × 2|7230910.5 → 6998926.5|2214.5 → 2210|阈值内/可能波动|
|BenchmarkCoreCommand/GitHistoryPage/100|6 × 2|10821923 → 10615871|479 → 479.5|阈值内/可能波动|
