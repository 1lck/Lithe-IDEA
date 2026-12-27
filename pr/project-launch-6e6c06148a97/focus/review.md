# 重点场景复测

同机交替，每轮按场景轮换两端顺序。奇数轮先基线，偶数轮先分支，每侧各六轮，200 ms。版本与[首轮报告](../report.md)相同。

|场景|样本|ns/op 基线 → 分支|allocs/op 基线 → 分支|判定|
|---|---|---|---|---|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 × 2|51120.5 → 50558|72 → 71|阈值内/可能波动|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 × 2|1668442.5 → 1637829.5|745 → 750.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 × 2|1933327 → 1743242|1455.5 → 1322|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 × 2|295830.5 → 290686|88 → 88|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 × 2|298381.5 → 290828.5|160.5 → 158.5|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 × 2|859082 → 873749|190.5 → 189.5|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 × 2|849436.5 → 806166.5|179 → 177.5|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 × 2|77710 → 71433.5|53 → 56|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 × 2|57682 → 55588|23 → 23|阈值内/可能波动|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 × 2|94431951.5 → 83140701.5|8694.5 → 8952.5|分配峰值增加；需复核|
|BenchmarkLinksScrollbackOneMatch|6 × 2|1619737 → 1638144.5|5001 → 5001|阈值内/可能波动|
|BenchmarkLinksOSC8Scrollback|6 × 2|763.7 → 764.55|0 → 0|阈值内/可能波动|
