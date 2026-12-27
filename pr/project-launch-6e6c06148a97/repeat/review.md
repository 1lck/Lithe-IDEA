# 交替复测记录

基线 c7c36edd2 与分支 6e6c06148，Apple M4，Go 1.27.5，Rust 1.100.0，Core release。原始对照见[完整报告](../report.md)。每组先跑分支再跑基线，两端均保留六轮。按首次触发复核的基准函数筛选，表内数值为中位数。

|场景|首轮判定|复测 ns/op 基线 → 分支|复测 allocs/op 基线 → 分支|复测结论|
|---|---|---|---|---|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|分配峰值增加；需复核|80729486 → 83552903|9732 → 9732|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|已有超预算；分配峰值增加；需复核|58059895.5 → 55586151.5|30112 → 30112.5|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|已有超预算；分配峰值增加；需复核|129606698 → 90074840|54868.5 → 54843.5|已有超预算|
|BenchmarkEditorViewWrapSettle/10MiB|明显变慢；worst-ns 增长；需复核|8925130 → 8428259.5|2207 → 2207|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|worst-ns 增长；分配峰值增加；需复核|447013.5 → 365652.5|630.5 → 629|耗时改善|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|p99-ns, worst-ns 增长；需复核|4000491.5 → 3150905|608.5 → 616.5|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|p99-ns, worst-ns 增长；需复核|177757 → 174139.5|29 → 29|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|p99-ns, worst-ns 增长；需复核|43570 → 44105.5|29 → 29|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|p99-ns, worst-ns 增长；需复核|91406 → 51759.5|23.5 → 32|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|B/op, allocs/op, p99-ns, worst-ns 增长；分配峰值增加；需复核|90200 → 48206|49.5 → 72|FAIL 分配次数大幅回归；allocs/op 增长；分配峰值增加；耗时改善|
|BenchmarkEditorViewWorstFrame/jump/100KiB|明显变慢；B/op, p99-ns, worst-ns 增长；分配峰值增加；需复核|106698.5 → 48154|8 → 15|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkEditorViewWorstFrame/fold/100KiB|worst-ns 增长；需复核|41801 → 34242.5|24.5 → 29|B/op, allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkEditorViewWorstFrame/fold/10MiB|worst-ns 增长；分配峰值增加；需复核|30462 → 29634.5|26 → 27|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|分配峰值增加；需复核|242754562 → 242692187.5|3032.5 → 3048|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|分配峰值增加；需复核|992866645.5 → 992787771|10045.5 → 10027|分配峰值增加；需复核|
|BenchmarkWorkbenchStartup/welcome|分配峰值增加；需复核|7468125 → 6501728.5|1383 → 1388|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/1000files|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|9952868 → 7289611.5|1609.5 → 1430|耗时改善|
|BenchmarkWorkbenchOpenProject/tree/20000files|allocs/op 增长；分配峰值增加；需复核|8541540 → 8787533|1476.5 → 1488.5|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|分配峰值增加；需复核|1569498 → 1677810|688 → 688|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|allocs/op 增长；分配峰值增加；需复核|1622181.5 → 1599125.5|1093.5 → 1083|阈值内/可能波动|
|BenchmarkWorkbenchTreeSelect/click/1000rows|分配峰值增加；需复核|1709400 → 4356786|741 → 822|新增超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|分配峰值增加；需复核|1822964 → 2411503.5|1214 → 1371.5|新增超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|分配次数大幅回归|314532.5 → 333860|90.5 → 101|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|allocs/op 增长；分配峰值增加；需复核|299873 → 331417.5|159.5 → 171.5|B/op, allocs/op 增长；需复核|
|BenchmarkWorkbenchSearch/cold/1000files|分配峰值增加；需复核|22553689.5 → 22107204.5|339 → 398.5|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/20000files|明显变慢；分配峰值增加；需复核|318826542 → 231071146|648 → 651|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/4000lines|B/op, allocs/op 增长；分配峰值增加；需复核|1021853 → 1108263.5|137 → 134|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|分配峰值增加；需复核|2322592.5 → 3917052|2885.5 → 2883|明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|分配峰值增加；需复核|2249898.5 → 2189955|2867.5 → 2882.5|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|分配峰值增加；需复核|257640 → 245545|103 → 104|阈值内/可能波动|
|BenchmarkWorkbenchAgentStream/delta/10turns|分配峰值增加；需复核|666700 → 477557.5|231.5 → 232|阈值内/可能波动|
|BenchmarkWorkbenchType/plain/100KiB|分配峰值增加；需复核|1015818.5 → 1812429.5|233.5 → 220.5|已有超预算；明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/10MiB|分配峰值增加；需复核|754659 → 833940.5|144 → 149.5|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|分配峰值增加；需复核|801406 → 878194|191.5 → 190.5|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|分配峰值增加；需复核|802141.5 → 880439|173 → 172.5|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|分配峰值增加；需复核|814624.5 → 909523|187 → 197.5|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|分配峰值增加；需复核|774988 → 1513324|173 → 173.5|新增超预算；明显变慢；B/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/100KiB|分配次数大幅回归|66065.5 → 72403|51 → 53.5|p95-ns 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/10MiB|明显变慢；p95-ns 增长；需复核|52651 → 65717|23.5 → 20.5|明显变慢；p95-ns, publish-ns/op 增长；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|分配峰值增加；需复核|1196313 → 2153916.5|251 → 233|已有超预算；明显变慢；p95-ns, publish-ns/op 增长；需复核|
|BenchmarkWorkbenchTypeLayers/console/100KiB|p95-ns 增长；分配峰值增加；需复核|1196963 → 1064039.5|352.5 → 330.5|已有超预算|
|BenchmarkWorkbenchTypeLayers/console/10MiB|分配峰值增加；需复核|1451221.5 → 982446.5|262 → 272.5|回到预算内；耗时改善|
|BenchmarkWorkbenchTypeLayers/output/100KiB|分配峰值增加；需复核|1441122.5 → 1273151|366 → 341|已有超预算|
|BenchmarkWorkbenchTypeLayers/output/10MiB|分配峰值增加；需复核|1018529 → 1036130|304.5 → 303|已有超预算|
|BenchmarkMarkdownEditing/selection/5actions|明显变慢；需复核|866108.5 → 727524|253 → 252|耗时改善|
|BenchmarkGitLogAppend100/Page/5000|分配峰值增加；需复核|26310250.5 → 26727318|55822 → 55824.5|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/10000|publish-ns/op 增长；需复核|53870057 → 53102073|110490.5 → 110491|阈值内/可能波动|
|BenchmarkChromeEditorScroll/default|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|465599 → 470013|85 → 85|阈值内/可能波动|
|BenchmarkChromeEditorScroll/rebound|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|459979.5 → 469710.5|85 → 85|阈值内/可能波动|
|BenchmarkProjectTreeResize1000|分配峰值增加；需复核|356728 → 648046|79 → 78.5|明显变慢；分配峰值增加；需复核|
|BenchmarkOpenProjectWithSyntheticBuildBackend|明显变慢；分配峰值增加；需复核|7586776.5 → 11348176|2912 → 2987.5|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentWindow/wheel/10MiB|p99-ns, worst-ns 增长；需复核|565455.5 → 502399.5|80.5 → 98|分配峰值增加；需复核|
|BenchmarkLargeDocumentWindow/fling/10MiB|p99-ns, worst-ns 增长；需复核|1190080 → 1068357.5|171 → 171|阈值内/可能波动|
|BenchmarkPluginProcessView/Paint/1000rows|明显变慢；需复核|177115.5 → 183839.5|43 → 43|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|明显变慢；需复核|195513812.5 → 180484562.5|40386.5 → 40417|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|明显变慢；分配峰值增加；需复核|250387062.5 → 228833021|41494.5 → 41546|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|分配峰值增加；需复核|58860521 → 56754041.5|38736 → 38736|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|明显变慢；需复核|249024896 → 198969188|47800.5 → 47790.5|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|分配峰值增加；需复核|225367146 → 207743020.5|49206 → 49219.5|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|分配峰值增加；需复核|76710333 → 68749958|45930 → 45913|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|明显变慢；需复核|678357666.5 → 638000437|1683.5 → 1693|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|明显变慢；需复核|221160416.5 → 248028250|1783.5 → 1746.5|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|分配峰值增加；需复核|32751563 → 32430979|99 → 99|阈值内/可能波动|
|BenchmarkTableScroll|明显变慢；需复核|217497 → 245406.5|231 → 231|阈值内/可能波动|
|BenchmarkTableKeyDown|明显变慢；需复核|460353.5 → 482562|609 → 609|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/100KiB|明显变慢；分配峰值增加；需复核|318562.5 → 283870|15 → 15|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/1MiB|明显变慢；需复核|3126775.5 → 2936212|22.5 → 29|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/8MiB|明显变慢；需复核|26855130 → 24984694.5|28 → 27|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/text|明显变慢；分配峰值增加；需复核|6013835 → 3416513|1555 → 1548.5|耗时改善|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|明显变慢；分配峰值增加；需复核|4473771 → 4023348|1699 → 1689|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|分配峰值增加；需复核|5235741 → 4349029|1678 → 1671|耗时改善|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|分配峰值增加；需复核|3920765.5 → 3819850.5|278 → 278|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|分配峰值增加；需复核|4495343 → 4321387|1677 → 1677|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|分配峰值增加；需复核|5419020 → 4714319.5|1696.5 → 1683|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/warm|分配峰值增加；需复核|16247471.5 → 11928541.5|138 → 137|耗时改善|
|BenchmarkEverywhereSearchIndex/rebuild|明显变慢；需复核|29033768.5 → 23453207|157.5 → 159|耗时改善|
|BenchmarkWorkspaceSearchIndex/rebuild|分配峰值增加；需复核|45146854.5 → 47161854|379 → 376|阈值内/可能波动|
|BenchmarkCoreCommand/GitStatus/2000files|明显变慢；分配峰值增加；需复核|33962639 → 28084437.5|193 → 193.5|耗时改善|
|BenchmarkCoreCommand/GitDiff/2000lines|分配峰值增加；需复核|21287035 → 17737122.5|12802.5 → 12804|分配峰值增加；需复核；耗时改善|
|BenchmarkCoreCommand/GitHistoryPage/100|明显变慢；分配峰值增加；需复核|26346038.5 → 10218807.5|482.5 → 472.5|耗时改善|
|BenchmarkCoreCommand/GitReferences/100|分配峰值增加；需复核|85671500 → 50393236.5|250 → 246|耗时改善|
|BenchmarkCoreCommand/GitBlame/2000lines|明显变慢；需复核|55843932.5 → 54028625|37 → 38|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitGraph/5000|明显变慢；分配峰值增加；需复核|25387727 → 23747655|49612 → 49614.5|阈值内/可能波动|
|BenchmarkCoreCommand/ListDirectories/2000files|明显变慢；分配峰值增加；需复核|14448175.5 → 13029146.5|4233 → 4232|阈值内/可能波动|
|BenchmarkCoreCommand/ReadFile/2000lines|明显变慢；需复核|255078 → 245492|23 → 23|阈值内/可能波动|
|BenchmarkCoreCommand/ProjectTreeRows/20000|明显变慢；分配峰值增加；需复核|10033369 → 9661828.5|121 → 118|阈值内/可能波动|
|BenchmarkCoreCommand/MarkdownOutline/500|明显变慢；分配峰值增加；需复核|2688586 → 2646066.5|532 → 532|阈值内/可能波动|
|BenchmarkCoreCommand/MarkdownEditPlan|明显变慢；需复核|10382 → 10244|20 → 20|阈值内/可能波动|
|BenchmarkCoreCommand/ClassifyNavigationTarget|明显变慢；需复核|7998 → 8323|18 → 18|阈值内/可能波动|
|BenchmarkCoreCommand/HoverDoc|明显变慢；需复核|286090 → 262575.5|284 → 284|阈值内/可能波动|
|BenchmarkCoreCommand/MergeCompletions/4000|明显变慢；需复核|411953.5 → 377218.5|37 → 37.5|阈值内/可能波动|
|BenchmarkSettingsPagePaint/fonts|明显变慢；需复核|199851.5 → 209406|144 → 144|阈值内/可能波动|
|BenchmarkSettingsPagePaint/keymap|明显变慢；allocs/op 增长；分配峰值增加；需复核|583340.5 → 409958.5|232 → 240|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkSettingsPagePaint/plugins|明显变慢；需复核|240974 → 189169|68 → 68|耗时改善|
|BenchmarkSettingsInstalledIconReopen|明显变慢；需复核|692783 → 512590|128 → 124|耗时改善|
|BenchmarkPluginNativeView/Open/inside/2000rows|明显变慢；分配峰值增加；需复核|2981769.5 → 3157836.5|864 → 863|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/process/2000rows|明显变慢；分配峰值增加；需复核|14540770 → 16555432|1511.5 → 1513.5|分配峰值增加；需复核|
|BenchmarkPluginNativeView/Paint/inside/2000rows|明显变慢；需复核|95123 → 94280|455 → 455|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/process/2000rows|明显变慢；需复核|213394.5 → 103000|460 → 460|耗时改善|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|175362 → 146445.5|800 → 751|耗时改善|
|BenchmarkPluginNativeView/Key/inside/2000rows|明显变慢；需复核|144008.5 → 130957.5|484 → 484|阈值内/可能波动|
|BenchmarkPluginNativeControls/Tree/inside|明显变慢；需复核|67732.5 → 67113.5|169 → 169|阈值内/可能波动|
|BenchmarkTokenizeJava|allocs/op 增长；分配峰值增加；需复核|810190 → 775936.5|130.5 → 129|分配峰值增加；需复核|
|BenchmarkHighlighterKeystroke|明显变慢；需复核|1527 → 1499.5|6 → 6|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/sessions|明显变慢；需复核|716550 → 818861|6242 → 6242|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/usage|明显变慢；需复核|379703.5 → 399083.5|393 → 393|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/providers|明显变慢；需复核|150552 → 156661|78 → 78|阈值内/可能波动|
|BenchmarkWriteColoredText|B/op, allocs/op 增长；分配峰值增加；需复核|548875 → 585255|22 → 23|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteCJKText|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|785103.5 → 789983|32 → 32.5|分配峰值增加；需复核|
|BenchmarkWriteScrollback|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|1171506.5 → 1147570|77.5 → 75|阈值内/可能波动|
|BenchmarkWriteScrollbackWide|B/op, allocs/op 增长；分配峰值增加；需复核|4429575 → 4395071|196 → 196|分配峰值增加；需复核|
|BenchmarkEncodeKittyKey|明显变慢；需复核|46.144999999999996 → 49.34|3 → 3|阈值内/可能波动|
|BenchmarkSelectedText|明显变慢；需复核|12934.5 → 12932|1 → 1|阈值内/可能波动|
|BenchmarkResizeHistory|明显变慢；分配峰值增加；需复核|2147360 → 2021902|15277 → 15292|阈值内/可能波动|
|BenchmarkLinksAtScrollback|明显变慢；需复核|75.005 → 72.07499999999999|0 → 0|阈值内/可能波动|
|BenchmarkLinksScrollback|明显变慢；分配峰值增加；需复核|1653748 → 1633554.5|5000 → 5000|阈值内/可能波动|
|BenchmarkLinksScrollbackOneMatch|明显变慢；需复核|1625194 → 3139641|5001 → 5001|明显变慢；需复核|
|BenchmarkLinksOSC8Scrollback|明显变慢；需复核|737.25 → 1176|0 → 0|明显变慢；需复核|
|BenchmarkDecodeImage/png/1024|明显变慢；需复核|9919275.5 → 10404143.5|23 → 23|阈值内/可能波动|
