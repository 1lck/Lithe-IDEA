# 交替复测记录

基线 f1300cb38 与分支 5ebdc2bb1，Apple M4，Go 1.27.5，Rust 1.100.0，Core release。原始对照见[完整报告](../report.md)。每组先跑分支再跑基线，两端均保留六轮。按首次触发复核的基准函数筛选，表内数值为中位数。

|场景|首轮判定|复测 ns/op 基线 → 分支|复测 allocs/op 基线 → 分支|复测结论|
|---|---|---|---|---|
|BenchmarkEditorViewPrepareReload/json/100KiB|明显变慢；需复核|123439 → 122670|69 → 69|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|分配峰值增加；需复核|284921.5 → 276428|633 → 631|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|分配峰值增加；需复核|52636 → 52820.5|76 → 75.5|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|分配峰值增加；需复核|243589918 → 243530458.5|3039 → 3053.5|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|分配峰值增加；需复核|993502312.5 → 993527854.5|1224 → 1220.5|阈值内/可能波动|
|BenchmarkWorkbenchStartup/welcome|分配峰值增加；需复核|6119884 → 6301743.5|1393.5 → 1378.5|阈值内/可能波动|
|BenchmarkWorkbenchOpenProject/tree/1000files|分配峰值增加；需复核|7105872.5 → 6440932.5|1408.5 → 1379|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|allocs/op 增长；分配峰值增加；需复核|7027802 → 7718948|1387.5 → 1437.5|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/1000rows|分配峰值增加；需复核|1554123.5 → 1565734|737.5 → 742|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|分配峰值增加；需复核|280777 → 280567|91 → 88.5|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|分配峰值增加；需复核|280974.5 → 282712|156 → 157.5|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/cold/1000files|分配峰值增加；需复核|16571143 → 16032686|345.5 → 349|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/20000files|分配峰值增加；需复核|184186156 → 185036979|626.5 → 632.5|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/1000files|分配峰值增加；需复核|9471071.5 → 10198466|319.5 → 346|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/4000lines|分配峰值增加；需复核|242092.5 → 249130.5|134 → 133.5|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|分配峰值增加；需复核|2038898 → 2093006.5|2880 → 2882|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|分配峰值增加；需复核|1959093 → 2112759|2890 → 2871.5|阈值内/可能波动|
|BenchmarkWorkbenchType/plain/100KiB|分配峰值增加；需复核|765338 → 774131.5|160 → 159|阈值内/可能波动|
|BenchmarkWorkbenchType/plain/10MiB|分配峰值增加；需复核|749473.5 → 756555|151 → 151|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpoint/10MiB|B/op, allocs/op 增长；分配峰值增加；需复核|748808.5 → 757473|152 → 152|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|B/op 增长；需复核|766169 → 780270|180 → 180|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/window/100KiB|分配峰值增加；需复核|70464 → 70139|52.5 → 54.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|p95-ns 增长；需复核|771120 → 776727.5|165 → 165|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/100KiB|分配峰值增加；需复核|776161 → 789773|287.5 → 288.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|分配峰值增加；需复核|785180 → 795727.5|307 → 305.5|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/5000|分配峰值增加；需复核|25883687.5 → 26101185|55739.5 → 55744|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/10000|分配峰值增加；需复核|52981796.5 → 52963786.5|110489.5 → 110491.5|阈值内/可能波动|
|BenchmarkChromeEditorScroll/default|allocs/op 增长；需复核|453550 → 463066.5|84 → 85|阈值内/可能波动|
|BenchmarkProjectTreeFirstExpand500|分配峰值增加；需复核|5271180.5 → 5192530.5|4011.5 → 3989|阈值内/可能波动|
|BenchmarkOpenProjectWithSyntheticBuildBackend|allocs/op 增长；分配峰值增加；需复核|7384174.5 → 7808276|2831.5 → 2879.5|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|分配峰值增加；需复核|51349708.5 → 52071792|38746 → 38738.5|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|分配峰值增加；需复核|62505291.5 → 63149833|45675.5 → 45643.5|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|分配峰值增加；需复核；耗时改善|178526167 → 179081354.5|1802 → 1773.5|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/100KiB|分配峰值增加；需复核|286375.5 → 285810|15 → 15|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/1MiB|B/op, allocs/op 增长；分配峰值增加；需复核|2889504 → 2880217.5|29.5 → 31.5|分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/8MiB|分配峰值增加；需复核|25204044 → 25115841|30 → 28|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|分配峰值增加；需复核|4615431.5 → 4601502|1678.5 → 1682.5|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/warm|分配峰值增加；需复核；耗时改善|10686636 → 12235350|137 → 137|分配峰值增加；需复核|
|BenchmarkWorkspaceSearchIndex/rebuild|分配峰值增加；需复核|42183533.5 → 41775804|378.5 → 376|阈值内/可能波动|
|BenchmarkCoreCommand/GitHistoryPage/100|allocs/op 增长；分配峰值增加；需复核；耗时改善|10137410.5 → 9683746|481.5 → 481.5|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitCommitFiles|B/op 增长；分配峰值增加；需复核|11849830.5 → 16100750|20.5 → 22.5|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitBlame/2000lines|allocs/op 增长；需复核|53037833 → 53178495|38.5 → 45|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitGraph/5000|分配峰值增加；需复核|23721375 → 23410773|49611 → 49609.5|阈值内/可能波动|
|BenchmarkSettingsPagePaint/keymap|allocs/op 增长；分配峰值增加；需复核；耗时改善|213090.5 → 180009|232 → 240|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkPluginNativeControls/Tree/process|分配峰值增加；需复核|108064.5 → 108659|185 → 185|阈值内/可能波动|
|BenchmarkWritePlainText|分配峰值增加；需复核|175187 → 174657.5|7 → 7|阈值内/可能波动|
|BenchmarkWriteScrollbackWide|分配峰值增加；需复核|4176411.5 → 4156613|192 → 192|阈值内/可能波动|
