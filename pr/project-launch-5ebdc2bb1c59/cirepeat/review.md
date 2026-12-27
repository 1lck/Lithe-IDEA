# 交替复测记录

基线 f1300cb38 与分支 5ebdc2bb1，Apple M4，Go 1.27.5，Rust 1.100.0，Core release。首轮判定来自 [GitHub Linux 报告](../ci-linux/report.md)，复测基于本地 macOS 预算和数据。每组先跑分支再跑基线，两端均保留六轮。按首次触发复核的基准函数筛选，表内数值为中位数。

|场景|首轮判定|复测 ns/op 基线 → 分支|复测 allocs/op 基线 → 分支|复测结论|
|---|---|---|---|---|
|BenchmarkEditorViewMemory/json/10MiB|分配峰值增加；需复核|14298791.5 → 13803042|6389 → 6389|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|分配峰值增加；需复核|14329802.5 → 13736054.5|9714 → 9714|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|已有超预算；分配峰值增加；需复核|104088729 → 91574152.5|53683.5 → 53683|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|已有超预算；分配峰值增加；需复核|55198859.5 → 50581635.5|30112.5 → 30112|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|已有超预算；分配峰值增加；需复核|60147604 → 52971917|30120 → 30120|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|已有超预算；分配峰值增加；需复核|93270639 → 82900784.5|54805 → 54792.5|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|已有超预算；分配峰值增加；需复核|94017916.5 → 84962382|54868 → 54843|已有超预算|
|BenchmarkEditorViewWrapSettle/10MiB|分配峰值增加；需复核|7602198.5 → 7115898|2208 → 2207|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|分配峰值增加；需复核|2819231.5 → 2821427.5|616 → 617|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|分配峰值增加；需复核|51398 → 51932.5|71.5 → 76.5|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|分配峰值增加；需复核|243417958.5 → 243684625.5|3055.5 → 3054.5|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|分配峰值增加；需复核|993805291.5 → 993584291.5|10018.5 → 10025.5|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|分配峰值增加；需复核|993441229 → 993473770.5|1225 → 1222|阈值内/可能波动|
|BenchmarkWorkbenchOpenProject/tree/1000files|明显变慢；B/op 增长；分配峰值增加；需复核|6949366 → 6836315|1411 → 1399.5|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|明显变慢；B/op 增长；分配峰值增加；需复核|7572411 → 8142731|1423 → 1444|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|明显变慢；需复核|1521149.5 → 1421739|691.5 → 685.5|阈值内/可能波动|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|分配峰值增加；需复核|1533096 → 1490045|1075.5 → 1063|阈值内/可能波动|
|BenchmarkWorkbenchTreeSelect/click/1000rows|分配峰值增加；需复核|1628339.5 → 1652566|730.5 → 742.5|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|分配峰值增加；需复核|281008.5 → 296039.5|91.5 → 88.5|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/1000files|分配峰值增加；需复核|15918159 → 18576956.5|347.5 → 338.5|明显变慢；需复核|
|BenchmarkWorkbenchSearch/cold/20000files|分配峰值增加；需复核|199099083.5 → 248506666.5|631 → 637|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/20000files|已有超预算；分配峰值增加；需复核|55609958.5 → 125271562|627.5 → 637.5|已有超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|B/op 增长；分配峰值增加；需复核|263822 → 242399|106.5 → 108|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|分配峰值增加；需复核|2042854 → 2243900|2882.5 → 2905.5|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|分配峰值增加；需复核|240280 → 252602.5|100 → 101|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/10turns|分配峰值增加；需复核|527955 → 497696.5|292 → 292|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/400turns|已有超预算；明显变慢；需复核|4192418 → 3985488|2945 → 2944.5|已有超预算|
|BenchmarkWorkbenchType/breakpoint/100KiB|分配峰值增加；需复核|838677 → 799486.5|179.5 → 165|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|分配峰值增加；需复核|874361 → 875475|191.5 → 194|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|分配峰值增加；需复核|876790 → 876075.5|192 → 187|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/100KiB|分配峰值增加；需复核|847287.5 → 830102.5|298.5 → 293|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/10MiB|分配峰值增加；需复核|816931 → 826355.5|269 → 270|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/100KiB|分配峰值增加；需复核|888469 → 918831|329.5 → 333|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|分配峰值增加；需复核|862853.5 → 839755.5|305 → 302|阈值内/可能波动|
|BenchmarkMarkdownEditing/selection/5actions|分配峰值增加；需复核|702246 → 713645|252.5 → 253|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/5000|分配峰值增加；需复核|26378919.5 → 26504794.5|55831 → 55836|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/10000|分配峰值增加；需复核|53645943 → 52509562.5|110488 → 110489|分配峰值增加；需复核|
|BenchmarkChromeEditorScroll/default|B/op 增长；需复核|459513.5 → 464037.5|85 → 85|阈值内/可能波动|
|BenchmarkChromeEditorScroll/rebound|B/op 增长；分配峰值增加；需复核|456482.5 → 464410|84 → 85|阈值内/可能波动|
|BenchmarkProjectTreeFirstExpand500|明显变慢；allocs/op 增长；分配峰值增加；需复核|5349196.5 → 6639466.5|4026.5 → 3929|明显变慢；需复核|
|BenchmarkOpenProjectWithSyntheticBuildBackend|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|7287624.5 → 7925693|2842 → 2940|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|分配峰值增加；需复核|51727083.5 → 54790375|38740.5 → 38736|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|明显变慢；需复核|610514562.5 → 530974167|1681.5 → 1712.5|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|分配峰值增加；需复核|182957437.5 → 183022250|1740.5 → 1696.5|分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/8MiB|分配峰值增加；需复核|24797141 → 25133344|26 → 32|B/op 增长；分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/text|分配峰值增加；需复核|3005889 → 3027456|252 → 250|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|分配峰值增加；需复核|3576677 → 3582540.5|278.5 → 277|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|分配峰值增加；需复核|4321570.5 → 4273994|1665.5 → 1667.5|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|分配峰值增加；需复核|4303283 → 4244486|1671.5 → 1669.5|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|分配峰值增加；需复核|4161699 → 4185566|273 → 273|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/warm|分配峰值增加；需复核|12742708 → 9902140.5|138 → 137.5|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/rebuild|分配峰值增加；需复核|18648232 → 20932141.5|153 → 156|allocs/op 增长；需复核|
|BenchmarkWorkspaceSearchIndex/warm|分配峰值增加；需复核|5569328.5 → 5636152|346 → 347|阈值内/可能波动|
|BenchmarkCoreCommand/GitStatus/2000files|明显变慢；allocs/op 增长；分配峰值增加；需复核|32584229 → 31773062.5|192 → 193|阈值内/可能波动|
|BenchmarkCoreCommand/GitDiff/2000lines|分配峰值增加；需复核|14314839 → 17387226|12792 → 12798|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitHistoryPage/100|allocs/op 增长；分配峰值增加；需复核|9909992.5 → 10212293|467 → 486|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitBlame/2000lines|分配峰值增加；需复核|51996453 → 53935989.5|39.5 → 47.5|阈值内/可能波动|
|BenchmarkCoreCommand/ProjectTreeRows/20000|分配峰值增加；需复核|9573967.5 → 9621461.5|123 → 124|分配峰值增加；需复核|
|BenchmarkCoreCommand/HoverDoc|明显变慢；需复核|262127.5 → 263928|284 → 284|阈值内/可能波动|
|BenchmarkCoreCommand/MergeCompletions/4000|分配峰值增加；需复核|371993.5 → 372088.5|37 → 37.5|阈值内/可能波动|
|BenchmarkSettingsPagePaint/keymap|allocs/op 增长；分配峰值增加；需复核；耗时改善|214040 → 179425|232 → 240|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkPluginNativeView/Scroll/process/2000rows|分配峰值增加；需复核|250512.5 → 255250.5|1007 → 1012|分配峰值增加；需复核|
|BenchmarkWriteCJKText|分配峰值增加；需复核|756931.5 → 763589|31 → 32|阈值内/可能波动|
|BenchmarkResizeHistory|分配峰值增加；需复核|1999492 → 2035167.5|15270 → 15273.5|分配峰值增加；需复核|
