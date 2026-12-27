# 重点场景复测

同机交替，每轮按场景轮换两端顺序。奇数轮先基线，偶数轮先分支，每侧各六轮，200 ms。版本与[首轮报告](../report.md)相同。

|场景|样本|ns/op 基线 → 分支|allocs/op 基线 → 分支|判定|
|---|---|---|---|---|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 × 2|134214.5 → 135466.5|69 → 69|阈值内/可能波动|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 × 2|17100357.5 → 17515623.5|2129 → 2155|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 × 2|7495447 → 8110959|1427 → 1483.5|allocs/op 增长；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 × 2|284469 → 290202|153.5 → 147.5|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/cold/1000files|6 × 2|16005013.5 → 16785890|377 → 445|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/20000files|6 × 2|181023719 → 181831385|628.5 → 634.5|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/1000files|6 × 2|9357841.5 → 9470129.5|328.5 → 317|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/20000files|6 × 2|50987781 → 51485093.5|620.5 → 624|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 × 2|1975437 → 2112864|2907.5 → 2907|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 × 2|72303 → 71410.5|51.5 → 51|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 × 2|53829 → 53965|23 → 23|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 × 2|775215.5 → 792919.5|283 → 285.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 × 2|764370.5 → 776738|271.5 → 275|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 × 2|802691.5 → 814909.5|319 → 321|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 × 2|785877.5 → 798882|299.5 → 305.5|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/1000|6 × 2|5523694 → 5545734|12079 → 12077.5|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/5000|6 × 2|26021916.5 → 25991479|55729 → 55738|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/10000|6 × 2|51675370 → 52007406.5|110359 → 110366|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/1000|6 × 2|5693255.5 → 5717335|12257.5 → 12257.5|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/5000|6 × 2|26211447.5 → 26297434.5|55826.5 → 55829|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/10000|6 × 2|51705203 → 52019213.5|110491 → 110487.5|阈值内/可能波动|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 × 2|17940833.5 → 20256214.5|3827.5 → 4032|分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/1MiB|6 × 2|2907252 → 2904242.5|27.5 → 30.5|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 × 2|4606132.5 → 4588282|1672 → 1673|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 × 2|4175734 → 4161488|267.5 → 270|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/warm|6 × 2|11230900 → 12723210|137 → 137|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitHistoryPage/100|6 × 2|10010212 → 10003014.5|480 → 489.5|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitCommitFiles|6 × 2|11438103.5 → 14003808.5|25 → 24.5|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitBlame/2000lines|6 × 2|53618078 → 54178729.5|66 → 60|分配峰值增加；需复核|
|BenchmarkSettingsPagePaint/keymap|6 × 2|214441.5 → 179941.5|232 → 240|allocs/op 增长；分配峰值增加；需复核；耗时改善|
