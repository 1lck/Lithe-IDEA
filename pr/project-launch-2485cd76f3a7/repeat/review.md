# 交替复测记录

基线 f1300cb38 与分支 2485cd76f，Apple M4，Go 1.27.5，Rust 1.100.0，Core release。原始对照见[完整报告](../report.md)。每组先跑分支再跑基线，两端均保留六轮。按首次触发复核的基准函数筛选，表内数值为中位数。

|场景|首轮判定|复测 ns/op 基线 → 分支|复测 allocs/op 基线 → 分支|复测结论|
|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|明显变慢；需复核|13723 → 23829|69 → 69|明显变慢；需复核|
|BenchmarkEditorRopeBuild/go/10MiB|明显变慢；需复核|969245.5 → 2277870|5897 → 5897|明显变慢；需复核|
|BenchmarkEditorRopeTypePair/go/100KiB|明显变慢；需复核|241.95 → 685.45|6 → 6|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|明显变慢；需复核|91165.5 → 147188.5|81 → 81|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|明显变慢；需复核|86835.5 → 142175.5|224 → 224|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|新增超预算；明显变慢；需复核|1116 → 1455.5|0 → 0|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|明显变慢；需复核|1064.5 → 1494|0 → 0|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|明显变慢；需复核|1016.5 → 1311.5|0 → 0|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|明显变慢；需复核|956.8 → 1353.5|0 → 0|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|明显变慢；需复核|956.4000000000001 → 1458|0 → 0|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|明显变慢；需复核|2812 → 4163|6 → 6|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|明显变慢；需复核|2968 → 4854|10 → 10|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|明显变慢；需复核|2576.5 → 4202.5|6 → 6|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|明显变慢；需复核|2757 → 4616.5|10 → 10|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|明显变慢；需复核|2655 → 3699|6 → 6|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|明显变慢；需复核|2776 → 3321.5|10 → 10|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|明显变慢；需复核|39136.5 → 50590.5|19 → 19|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|新增超预算；明显变慢；需复核|44599 → 54297.5|23 → 23|明显变慢；需复核|
|BenchmarkEditorSyntaxCandidates/java/100KiB|明显变慢；需复核|80624 → 140078.5|58 → 58|明显变慢；需复核|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|明显变慢；需复核|80211.5 → 112578|170 → 170|明显变慢；需复核|
|BenchmarkEditorSyntaxFullPass/java/100KiB|明显变慢；需复核|1233143 → 1660149|573 → 573|明显变慢；需复核|
|BenchmarkEditorSyntaxFirstUse/java|明显变慢；需复核|50532 → 95936|93 → 93|明显变慢；需复核|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|明显变慢；需复核|89978 → 108240|16 → 16|明显变慢；需复核|
|BenchmarkEditorViewPageMove/go/10MiB|新增超预算；明显变慢；需复核|15638 → 15396|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|明显变慢；需复核|1037659 → 1035819.5|666 → 666|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/100KiB|明显变慢；需复核|11116.5 → 12212|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/10MiB|明显变慢；需复核|9709.5 → 10815.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/100KiB|分配次数大幅回归|19071.5 → 21890|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/10MiB|明显变慢；需复核|21959 → 23566|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/100KiB|明显变慢；需复核|14846 → 16192.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/10MiB|新增超预算；明显变慢；需复核|12117.5 → 14832.5|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/longline/100KiB|明显变慢；需复核|4285.5 → 5421|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|新增超预算；需复核|32998 → 37425.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|明显变慢；需复核|15539.5 → 21497|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/mixed/100KiB|明显变慢；需复核|19792 → 29356|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/selection/100KiB|明显变慢；需复核|15162 → 26374|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/selection/10MiB|明显变慢；需复核|12427 → 22619|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/markers/100KiB|明显变慢；需复核|20581 → 37872|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/markers/10MiB|明显变慢；需复核|17078 → 20194|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewPaint/gutter/100KiB|明显变慢；需复核|16705.5 → 16905.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/10MiB|明显变慢；需复核|13713 → 13937.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewType/go/100KiB|明显变慢；需复核|37087 → 37242.5|6 → 6|阈值内/可能波动|
|BenchmarkEditorViewType/go/10MiB|明显变慢；需复核|30487.5 → 30323|10 → 10|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|明显变慢；需复核|314456 → 466018.5|6 → 6|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|明显变慢；需复核|317735 → 425191.5|10 → 10|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|明显变慢；需复核|13841 → 17428.5|0 → 0|明显变慢；需复核|
|BenchmarkEditorViewScroll/go/100KiB|明显变慢；需复核|15436.5 → 15258.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/10MiB|明显变慢；需复核|12460 → 12371.5|0 → 0|阈值内/可能波动|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|分配峰值增加；需复核|15621058 → 17274779|9714 → 9714|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|已有超预算；分配峰值增加；需复核|102181750 → 115043854|53683 → 53683|已有超预算|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|已有超预算；分配峰值增加；需复核|106284270.5 → 117758542|53716 → 53716|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|已有超预算；分配峰值增加；需复核|95012041.5 → 106936281.5|54868 → 54868|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewWrapSettle/100KiB|明显变慢；需复核|313354.5 → 370580.5|632 → 632|明显变慢；worst-ns 增长；需复核|
|BenchmarkEditorViewWrapSettle/10MiB|分配峰值增加；需复核|7396502 → 9126184.5|2207.5 → 2206.5|明显变慢；worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|分配峰值增加；需复核|386252 → 459049|627 → 626.5|明显变慢；p99-ns, worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|明显变慢；分配峰值增加；需复核|3019099.5 → 3517340.5|615.5 → 616|明显变慢；p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|allocs/op 增长；分配峰值增加；需复核；耗时改善|55210.5 → 59407|70.5 → 45.5|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|allocs/op 增长；分配峰值增加；需复核；耗时改善|51138 → 57110|71 → 71|p99-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump/100KiB|allocs/op 增长；分配峰值增加；需复核|52016 → 58219.5|15 → 16|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/fold/100KiB|分配峰值增加；需复核|36252 → 37991|28.5 → 26.5|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|分配峰值增加；需复核|243288999.5 → 243363521|3029.5 → 3028|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|分配峰值增加；需复核|993056188 → 993318292|10008 → 10027.5|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|分配峰值增加；需复核|993196271 → 992794374.5|1226.5 → 1232.5|阈值内/可能波动|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|1694090 → 1574691.5|690 → 690.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|明显变慢；需复核|318665.5 → 312581|87 → 95.5|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/20000files|分配峰值增加；需复核|315027208.5 → 198092198|656 → 631|分配峰值增加；需复核；耗时改善|
|BenchmarkWorkbenchSearch/warm/1000files|同组场景|25034291.5 → 12651812.5|325 → 414|FAIL 分配次数大幅回归；分配峰值增加；耗时改善|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|明显变慢；分配峰值增加；需复核|2216285.5 → 2267518.5|2892 → 2896|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|allocs/op 增长；分配峰值增加；需复核|256564.5 → 247834|103 → 104|阈值内/可能波动|
|BenchmarkWorkbenchAgentStream/delta/10turns|分配峰值增加；需复核|533822 → 525008.5|292 → 292|阈值内/可能波动|
|BenchmarkWorkbenchAgentStream/delta/400turns|已有超预算；分配峰值增加；需复核|4425883.5 → 4242740|2945.5 → 2947|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/100KiB|已有超预算；分配峰值增加；需复核|895947.5 → 841269.5|176 → 164.5|阈值内/可能波动|
|BenchmarkWorkbenchType/plain/10MiB|已有超预算；分配峰值增加；需复核|826506 → 824299|149 → 153|allocs/op 增长；需复核|
|BenchmarkWorkbenchType/breakpoint/10MiB|分配峰值增加；需复核|839027 → 833209|154 → 154|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|已有超预算；分配峰值增加；需复核|917430 → 919782|194.5 → 194|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|已有超预算；分配峰值增加；需复核|877860 → 1054943.5|182 → 182|新增超预算；明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/100KiB|B/op, allocs/op 增长；分配峰值增加；需复核；耗时改善|71309 → 71409.5|56 → 55.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|新增超预算；明显变慢；B/op, allocs/op, publish-ns/op 增长；分配峰值增加；需复核|876611 → 999589.5|178.5 → 181.5|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|明显变慢；allocs/op, p95-ns 增长；分配峰值增加；需复核|847203.5 → 926547.5|153.5 → 154|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/100KiB|新增超预算；B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核|863107.5 → 867529|290 → 290.5|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/10MiB|新增超预算；明显变慢；allocs/op, p95-ns, publish-ns/op 增长；需复核|845132.5 → 867623.5|268 → 269|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/output/100KiB|新增超预算；明显变慢；B/op, allocs/op, p95-ns, publish-ns/op 增长；分配峰值增加；需复核|931373 → 894422|325.5 → 323|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashInput/6headings|明显变慢；需复核|822673.5 → 767706|276.5 → 277|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashPaint/13items|明显变慢；需复核|284191.5 → 283061.5|73 → 73|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|分配峰值增加；需复核|379974 → 367861.5|80 → 80|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/1000|分配峰值增加；需复核|6505067.5 → 6050182.5|12064.5 → 12064.5|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/5000|分配峰值增加；需复核|30633268 → 28814616.5|55831.5 → 55829.5|阈值内/可能波动|
|BenchmarkOpenProjectWithSyntheticBuildBackend|明显变慢；allocs/op 增长；分配峰值增加；需复核|16871325 → 9325460.5|3127.5 → 2909|分配峰值增加；需复核；耗时改善|
|BenchmarkLargeDocumentWindow/wheel/10MiB|B/op, allocs/op 增长；需复核；耗时改善|608526.5 → 568057|97 → 97.5|分配峰值增加；需复核|
|BenchmarkLargeDocumentWindow/fling/10MiB|allocs/op 增长；分配峰值增加；需复核；耗时改善|1504295 → 1125995.5|168.5 → 171|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|分配峰值增加；需复核|219700333.5 → 331688854|41562 → 41659.5|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|分配峰值增加；需复核|63912458.5 → 60479500.5|38736 → 38736|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|分配峰值增加；需复核|245608667 → 331124354|49086.5 → 49094|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|分配峰值增加；需复核|76757979.5 → 74024395|45807 → 45821|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|allocs/op 增长；需复核|271320875 → 322158542|1781 → 1757|明显变慢；需复核|
|BenchmarkTableKeyDown|分配峰值增加；需复核；耗时改善|486057.5 → 469265.5|609 → 609|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|分配峰值增加；需复核|4481902 → 5590231|1697 → 1700.5|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/text|分配峰值增加；需复核|3216125.5 → 4660553.5|250 → 248|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|分配峰值增加；需复核|4055981.5 → 5497391.5|278.5 → 277|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|分配峰值增加；需复核|4238213.5 → 4816716.5|276 → 274|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|分配峰值增加；需复核|4510245.5 → 4586648.5|274 → 274|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|分配峰值增加；需复核|4740327.5 → 5329474.5|269 → 269.5|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/rebuild|allocs/op 增长；需复核|33427535.5 → 32567725|157 → 161|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitDiff/2000lines|分配峰值增加；需复核|25101283.5 → 24056059.5|12796.5 → 12800|阈值内/可能波动|
|BenchmarkCoreCommand/GitHistoryPage/100|分配峰值增加；需复核|16256248 → 19018982|460 → 477|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitReferences/100|分配峰值增加；需复核|102136777.5 → 108002593.5|250.5 → 253.5|阈值内/可能波动|
|BenchmarkSettingsPagePaint/keymap|allocs/op 增长；分配峰值增加；需复核；耗时改善|229385 → 247644|232 → 240|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|分配峰值增加；需复核|161896.5 → 457454.5|770.5 → 1039|FAIL 分配次数大幅回归；明显变慢；B/op, allocs/op 增长；分配峰值增加|
|BenchmarkPluginNativeControls/Table/process|分配峰值增加；需复核；耗时改善|132773 → 143309.5|342 → 341|阈值内/可能波动|
