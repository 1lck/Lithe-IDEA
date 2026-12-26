# 依赖性能对照

Head: `1698d581ac53abef141c04698b64b8204a905f1d` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@cf3b7a33ed402112bcc1533b898d8e36097705e5` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · m4-mbp / darwin/arm64 / Apple M4

全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。
内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。

base: [editor.txt](base-editor.txt) [workbench.txt](base-workbench.txt) [special.txt](base-special.txt) [encoding.txt](base-encoding.txt) [modules.txt](base-modules.txt) [terminal.txt](base-terminal.txt) [checks.jsonl](base-checks.jsonl.txt) [history-1.txt](base-history-1.txt) [history-2.txt](base-history-2.txt) [history-3.txt](base-history-3.txt) [history-4.txt](base-history-4.txt) [history-5.txt](base-history-5.txt) [history-6.txt](base-history-6.txt)
head: [editor.txt](head-editor.txt) [workbench.txt](head-workbench.txt) [special.txt](head-special.txt) [encoding.txt](head-encoding.txt) [modules.txt](head-modules.txt) [terminal.txt](head-terminal.txt) [checks.jsonl](head-checks.jsonl.txt) [history-1.txt](head-history-1.txt) [history-2.txt](head-history-2.txt) [history-3.txt](head-history-3.txt) [history-4.txt](head-history-4.txt) [history-5.txt](head-history-5.txt) [history-6.txt](head-history-6.txt)

[编辑器 compare](editor-compare.md) · [工作台 compare](workbench-compare.md)

- release: 未提供，未验证累计变化
- fixed: 未提供，未验证累计变化

**确定性失败 2，需复核 96**

- FAIL base: BenchmarkWriteScrollback
- FAIL base: BenchmarkWriteScrollbackWide
- base: BenchmarkEditorRopeBuild/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPacedFrames/open-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPaint/mixed/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewType/longline/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewType/minimap/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/100KiB p99-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/resize-wrap/10MiB p99-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/100KiB p99-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/fold/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchStartup/welcome 分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/20000files 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/20000rows 新增超预算；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/1000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/warm/20000files 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/20000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/0lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/4000lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/10turns 分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/400turns 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/10MiB allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/100KiB 新增超预算；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointBelow/100KiB 分配峰值增加；需复核；耗时改善
- base: BenchmarkWorkbenchType/breakpointBelow/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/100KiB 分配峰值增加；需复核；耗时改善
- base: BenchmarkWorkbenchTypeLayers/workbench/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/10MiB 新增超预算；需复核
- base: BenchmarkOpenProjectWithSyntheticBuildBackend allocs/op 增长；需复核
- base: BenchmarkProjectTreeFirstExpand500 allocs/op 增长；需复核
- base: BenchmarkProjectTreeResize1000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/5000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Projection/10000 分配峰值增加；需复核
- base: BenchmarkLargeDocumentWindow/wheel/10MiB 分配峰值增加；需复核
- base: BenchmarkChromeEditorScroll/default allocs/op 增长；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/write/gbk/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitStatus/2000files 明显变慢；需复核
- base: BenchmarkCoreCommand/GitDiff/2000lines 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitHistoryPage/100 明显变慢；需复核
- base: BenchmarkCoreCommand/GitCommitFiles 明显变慢；B/op 增长；需复核
- base: BenchmarkCoreCommand/GitReferences/100 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitGraph/5000 分配峰值增加；需复核
- base: BenchmarkCoreCommand/ListDirectories/2000files 分配峰值增加；需复核
- base: BenchmarkCoreCommand/ProjectTreeRows/20000 分配峰值增加；需复核
- base: BenchmarkCoreCommand/MarkdownEditPlan 明显变慢；需复核
- base: BenchmarkCoreCommand/MarkdownOutline/500 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/HoverDoc 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/MergeCompletions/4000 明显变慢；需复核
- base: BenchmarkCoreToggleLineComment/100KiB 明显变慢；需复核
- base: BenchmarkCoreToggleLineComment/1MiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/8MiB 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/ascii/4096/text 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/ascii/4096/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/text 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/utf8/4096/text 明显变慢；分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/utf8/4096/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/utf8/32768/text 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/utf8/32768/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/gbk/4096/bytes 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/gbk/32768/bytes 明显变慢；需复核
- base: BenchmarkRankNamesMarketplace1000 明显变慢；分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/warm 明显变慢；分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/rebuild 分配峰值增加；需复核
- base: BenchmarkWorkspaceSearchIndex/warm 分配峰值增加；需复核
- base: BenchmarkWorkspaceSearchIndex/rebuild 明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkTokenizeJava 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkHighlighterKeystroke 明显变慢；需复核
- base: BenchmarkSettingsInstalledIconReopen 明显变慢；需复核
- base: BenchmarkSettingsPagePaint/fonts 明显变慢；需复核
- base: BenchmarkSettingsPagePaint/keymap 明显变慢；需复核
- base: BenchmarkSettingsPagePaint/plugins 明显变慢；需复核
- base: BenchmarkPluginNativeView/Open/inside/2000rows 分配峰值增加；需复核
- base: BenchmarkPluginNativeView/Scroll/inside/2000rows 分配峰值增加；需复核
- base: BenchmarkPluginNativeView/Key/process/2000rows 明显变慢；需复核
- base: BenchmarkWritePlainText B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWriteColoredText 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWriteCJKText 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWriteFullScreenRedraw 明显变慢；需复核
- base: BenchmarkWriteFullScreenRedrawStamped 明显变慢；需复核
- base: BenchmarkRow 明显变慢；需复核
- base: BenchmarkDecodeImage/png/1024 明显变慢；需复核
- base: BenchmarkLinksScrollbackOneMatch 明显变慢；需复核
- base: BenchmarkLinksResultLimit 明显变慢；需复核
- base: BenchmarkResizeHistory 分配峰值增加；需复核

## base → head

`72b4e945bfe163a8bce5e24b488489eb7fabd7c2` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@4938dd35fc926ebc2534c4b6292bcc0f7af05913` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · m4-mbp / darwin/arm64 / Apple M4

查看历史 TestVcsFileHistoryLoadsPaginatesAndClears，独立测试进程峰值 RSS (B), 6 → 6：145186816 → 145047552 (-139264, -0.096%)

确定性测试均通过：TestWheelFollowsFrameTime, TestWheelStopsAtBounds, TestWheelMotionDoesNotAllocate, TestLogViewportPrefetchesAheadOfFastScroll, TestChromeTooltipSteadyPaint, TestFindDoesNotAllocateDuringPaint

### editor (189)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|6 → 6|12976.5 → 13017 (+40.5, 0.312%)|114234 → 114234 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 7900.025 → 7868.64 (-31.385, -0.397%)|ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBuild/go/10MiB|6 → 6|868415.5 → 1268033.5 (+399618, 46.017%)|11315251 → 11315250.5 (-0.5, 0%)|5897 → 5897 (0, 0%)|5897 → 5897|MB/s: 12077.65 → 8273.155 (-3804.495, -31.5%)|ns≤15828640|within → within|明显变慢；需复核|
|BenchmarkEditorRopeTypePair/go/100KiB|6 → 6|269.95 → 307.45 (+37.5, 13.891%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/10MiB|6 → 6|438.75 → 419.4 (-19.35, -4.41%)|2976 → 2976 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/100KiB|6 → 6|321.6 → 286.4 (-35.2, -10.945%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/10MiB|6 → 6|432.75 → 404.75 (-28, -6.47%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/100KiB|6 → 6|27.805 → 27.005 (-0.8, -2.877%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/10MiB|6 → 6|60.505 → 55.45 (-5.055, -8.355%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|over; scale 2.18x vs 100KiB > 2x → over; scale 2.05x vs 100KiB > 2x|已有超预算|
|BenchmarkEditorRopeViewportLines/go/100KiB|6 → 6|29242.5 → 27606 (-1636.5, -5.596%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeViewportLines/go/10MiB|6 → 6|44038.5 → 42250 (-1788.5, -4.061%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/100KiB|6 → 6|6731.5 → 6035 (-696.5, -10.347%)|106496 → 106496 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 15258.97 → 16971.725 (+1712.755, 11.225%)|ns≤61200|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/10MiB|6 → 6|782860.5 → 792186.5 (+9326, 1.191%)|10493952 → 10493952 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 13394.225 → 13236.555 (-157.67, -1.177%)|ns≤5252880|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/100KiB|6 → 6|89857 → 84917 (-4940, -5.498%)|17990 → 17994.5 (+4.5, 0.025%)|54 → 54 (0, 0%)|54 → 54||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/1MiB|6 → 6|86345.5 → 82807.5 (-3538, -4.097%)|18447 → 18444.5 (-2.5, -0.014%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/100KiB|6 → 6|80425 → 79299.5 (-1125.5, -1.399%)|17145.5 → 17142.5 (-3, -0.017%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/1MiB|6 → 6|82778.5 → 78199.5 (-4579, -5.532%)|17605.5 → 17604 (-1.5, -0.009%)|62 → 62 (0, 0%)|62 → 62||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|6 → 6|84176.5 → 78012 (-6164.5, -7.323%)|11016.5 → 11017.5 (+1, 0.009%)|170 → 170 (0, 0%)|170 → 170||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/1MiB|6 → 6|80007.5 → 78071.5 (-1936, -2.42%)|11449 → 11447 (-2, -0.017%)|174 → 174 (0, 0%)|174 → 174||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/100KiB|6 → 6|95295 → 90430 (-4865, -5.105%)|92300.5 → 92301.5 (+1, 0.001%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/10MiB|6 → 6|97817 → 93150.5 (-4666.5, -4.771%)|111597.5 → 111596.5 (-1, -0.001%)|84 → 84 (0, 0%)|84 → 84||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/100KiB|6 → 6|101554.5 → 98980.5 (-2574, -2.535%)|111857.5 → 111860 (+2.5, 0.002%)|83 → 83 (0, 0%)|83 → 83||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|6 → 6|91302.5 → 88316.5 (-2986, -3.27%)|95583.5 → 95582 (-1.5, -0.002%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|6 → 6|92234.5 → 86116.5 (-6118, -6.633%)|110935 → 110933.5 (-1.5, -0.001%)|224 → 224 (0, 0%)|224 → 224||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/10MiB|6 → 6|78818.5 → 75789 (-3029.5, -3.844%)|101893.5 → 101896 (+2.5, 0.002%)|166 → 166 (0, 0%)|166 → 166||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/100KiB|6 → 6|1022.5 → 998.65 (-23.85, -2.333%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|6 → 6|1084.5 → 1062 (-22.5, -2.075%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|6 → 6|1050.5 → 1041 (-9.5, -0.904%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|6 → 6|1018 → 975.1 (-42.9, -4.214%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|6 → 6|952.2 → 915.4 (-36.8, -3.865%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|6 → 6|945.35 → 920.35 (-25, -2.645%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|6 → 6|2719 → 2557.5 (-161.5, -5.94%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|6 → 6|2905 → 2607.5 (-297.5, -10.241%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|6 → 6|2564.5 → 2775 (+210.5, 8.208%)|2529 → 2528.5 (-0.5, -0.02%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|6 → 6|2703.5 → 2473 (-230.5, -8.526%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|6 → 6|2596 → 2413 (-183, -7.049%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|6 → 6|2687.5 → 2526.5 (-161, -5.991%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|6 → 6|39297 → 37873 (-1424, -3.624%)|3089 → 3089 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|6 → 6|44014.5 → 41756 (-2258.5, -5.131%)|3561 → 3560 (-1, -0.028%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/100KiB|6 → 6|43756 → 44513.5 (+757.5, 1.731%)|3109.5 → 3107 (-2.5, -0.08%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/10MiB|6 → 6|35372.5 → 36778 (+1405.5, 3.973%)|3553 → 3552 (-1, -0.028%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB|6 → 6|39315.5 → 41188.5 (+1873, 4.764%)|4848 → 4848 (0, 0%)|114 → 114 (0, 0%)|114 → 114||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB|6 → 6|33555 → 35677 (+2122, 6.324%)|4648 → 4648 (0, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/go/100KiB|6 → 6|1169070.5 → 1263058 (+93987.5, 8.04%)|122737.5 → 122728 (-9.5, -0.008%)|599 → 599 (0, 0%)|599 → 599|MB/s: 87.61 → 81.095 (-6.515, -7.436%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/java/100KiB|6 → 6|1148707.5 → 1173287 (+24579.5, 2.14%)|104712 → 104712 (0, 0%)|573 → 573 (0, 0%)|573 → 573|MB/s: 89.17 → 87.29 (-1.88, -2.108%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/markdown/100KiB|6 → 6|626455.5 → 681399 (+54943.5, 8.771%)|98856 → 98845.5 (-10.5, -0.011%)|1213 → 1213 (0, 0%)|1213 → 1213|MB/s: 163.62 → 150.43 (-13.19, -8.061%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/go|6 → 6|47977 → 50265 (+2288, 4.769%)|80199 → 80200 (+1, 0.001%)|92 → 92 (0, 0%)|92 → 92||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/java|6 → 6|51016.5 → 53182.5 (+2166, 4.246%)|86361 → 86359 (-2, -0.002%)|93 → 93 (0, 0%)|93 → 93||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/markdown|6 → 6|67439 → 49973 (-17466, -25.899%)|76687 → 76688.5 (+1.5, 0.002%)|100 → 100 (0, 0%)|100 → 100||ns≤20000000|within → within|耗时改善|
|BenchmarkEditorSyntaxSemanticBuild/go/100KiB|6 → 6|68595 → 43492 (-25103, -36.596%)|36272 → 36272 (0, 0%)|157 → 157 (0, 0%)|157 → 157||ns≤253600|within → within|耗时改善|
|BenchmarkEditorSyntaxSemanticBuild/go/10MiB|6 → 6|5966455.5 → 5985145.5 (+18690, 0.313%)|3543920 → 3543920 (0, 0%)|13853 → 13853 (0, 0%)|13853 → 13853||ns≤15828640|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|6 → 6|106417 → 97336.5 (-9080.5, -8.533%)|622976 → 622976 (0, 0%)|16 → 16 (0, 0%)|16 → 16||ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/idle|6 → 6|12441.5 → 11309 (-1132.5, -9.103%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 96375 → 67416.5 (-28958.5, -30.048%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.236 → 0.234 (-0.002, -0.806%); worst-cpu-ns: 96375 → 63937.5 (-32437.5, -33.658%); worst-ns: 116708.5 → 75395.5 (-41313, -35.398%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/busy|6 → 6|13789.5 → 11714 (-2075.5, -15.051%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 89146.5 → 77604 (-11542.5, -12.948%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.233 → 0.234 (+0, 0.172%); worst-cpu-ns: 48000 → 42291.5 (-5708.5, -11.893%); worst-ns: 176499.5 → 317667 (+141167.5, 79.982%)|—|none → none|耗时改善|
|BenchmarkEditorViewMinimapEdit/type/100KiB|6 → 6|320902 → 301791.5 (-19110.5, -5.955%)|3350.5 → 3319.5 (-31, -0.925%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 373.5 → 373.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/10MiB|6 → 6|324629.5 → 297487.5 (-27142, -8.361%)|4057.5 → 4023.5 (-34, -0.838%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|6 → 6|319478 → 315487 (-3991, -1.249%)|3367 → 3353 (-14, -0.416%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 372.5 → 372.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|6 → 6|327782.5 → 305529.5 (-22253, -6.789%)|4013 → 4042 (+29, 0.723%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/100KiB|6 → 6|15770 → 14186 (-1584, -10.044%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|6 → 6|14939.5 → 13203 (-1736.5, -11.624%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|6 → 6|243332437.5 → 242517354 (-815083.5, -0.335%)|1173536 → 1175384 (+1848, 0.157%)|3028 → 3030.5 (+2.5, 0.083%)|3035 → 3042|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2167211.5 → 2184088.5 (+16877, 0.779%); paint-max-ns: 437916.5 → 410479.5 (-27437, -6.265%); wake-max-ns: 2024732.5 → 2026090 (+1357.5, 0.067%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/10MiB|6 → 6|242621291.5 → 242963667 (+342375.5, 0.141%)|3465336 → 3462864 (-2472, -0.071%)|3715.5 → 3712.5 (-3, -0.081%)|3724 → 3722|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2127084.5 → 2171568 (+44483.5, 2.091%); paint-max-ns: 331437.5 → 252333 (-79104.5, -23.867%); wake-max-ns: 2018297.5 → 2030587.5 (+12290, 0.609%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|6 → 6|993392625 → 993002583.5 (-390041.5, -0.039%)|3559168 → 3537312 (-21856, -0.614%)|10037.5 → 10020.5 (-17, -0.169%)|10060 → 10068|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2187734.5 → 2214294 (+26559.5, 1.214%); paint-max-ns: 265375 → 277020.5 (+11645.5, 4.388%); wake-max-ns: 2032202 → 2038500.5 (+6298.5, 0.31%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|6 → 6|993513312 → 992427270.5 (-1086041.5, -0.109%)|2600552 → 2594792 (-5760, -0.221%)|1226.5 → 1230 (+3.5, 0.285%)|1263 → 1254|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2197040 → 2273214 (+76174, 3.467%); paint-max-ns: 257625 → 299083 (+41458, 16.092%); wake-max-ns: 2030300.5 → 2043414.5 (+13114, 0.646%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/100KiB|6 → 6|12577.5 → 10668 (-1909.5, -15.182%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/plain/10MiB|6 → 6|11460 → 9413.5 (-2046.5, -17.858%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/large-fold/100KiB|6 → 6|22880.5 → 18477 (-4403.5, -19.246%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/large-fold/10MiB|6 → 6|22746 → 20059 (-2687, -11.813%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/100KiB|6 → 6|14894 → 14035.5 (-858.5, -5.764%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/10MiB|6 → 6|13397.5 → 11444 (-1953.5, -14.581%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/100KiB|6 → 6|20146 → 17196.5 (-2949.5, -14.641%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/10MiB|6 → 6|17277.5 → 15219 (-2058.5, -11.914%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/100KiB|6 → 6|18006.5 → 15712.5 (-2294, -12.74%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/10MiB|6 → 6|13448 → 11550.5 (-1897.5, -14.11%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/100KiB|6 → 6|15589 → 14389 (-1200, -7.698%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/10MiB|6 → 6|23471.5 → 11754.5 (-11717, -49.92%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|over; scale 1.51x vs 100KiB > 1.5x → within|回到预算内；耗时改善|
|BenchmarkEditorViewPaint/minimap/100KiB|6 → 6|22317.5 → 14639 (-7678.5, -34.406%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/minimap/10MiB|6 → 6|13412.5 → 11830.5 (-1582, -11.795%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/100KiB|6 → 6|4388 → 4051 (-337, -7.68%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/10MiB|6 → 6|8815 → 4076 (-4739, -53.761%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|over; scale 2.01x vs 100KiB > 1.5x → within|回到预算内；耗时改善|
|BenchmarkEditorViewPaint/longline-wrap/100KiB|6 → 6|59407 → 29273 (-30134, -50.725%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|6 → 6|36116.5 → 33165 (-2951.5, -8.172%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/100KiB|6 → 6|18420.5 → 19260.5 (+840, 4.56%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|6 → 6|15393 → 16182 (+789, 5.126%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/100KiB|6 → 6|19625.5 → 20374.5 (+749, 3.816%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/10MiB|6 → 6|20679.5 → 26399 (+5719.5, 27.658%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/selection/100KiB|6 → 6|28153 → 15803 (-12350, -43.867%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/10MiB|6 → 6|12726 → 12884.5 (+158.5, 1.245%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/100KiB|6 → 6|20253 → 20878 (+625, 3.086%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/10MiB|6 → 6|17266.5 → 19449 (+2182.5, 12.64%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/100KiB|6 → 6|16151 → 18347 (+2196, 13.597%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/10MiB|6 → 6|12540.5 → 14247 (+1706.5, 13.608%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/100KiB|6 → 6|19470 → 16903.5 (-2566.5, -13.182%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/10MiB|6 → 6|14263 → 13284 (-979, -6.864%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/100KiB|6 → 6|47050 → 36413.5 (-10636.5, -22.607%)|2868 → 2848 (-20, -0.697%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewType/go/10MiB|6 → 6|32926 → 34225 (+1299, 3.945%)|3286.5 → 3301 (+14.5, 0.441%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/100KiB|6 → 6|6834 → 8182 (+1348, 19.725%)|1890.5 → 1900 (+9.5, 0.503%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/longline/10MiB|6 → 6|7363.5 → 8037 (+673.5, 9.146%)|2340.5 → 2345 (+4.5, 0.192%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/100KiB|6 → 6|42569 → 43947 (+1378, 3.237%)|2328.5 → 2327 (-1.5, -0.064%)|8 → 8 (0, 0%)|8 → 8||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/10MiB|6 → 6|49750.5 → 56281.5 (+6531, 13.128%)|2940 → 2945 (+5, 0.17%)|13 → 13 (0, 0%)|13 → 13||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/100KiB|6 → 6|318457.5 → 389811 (+71353.5, 22.406%)|3298.5 → 3418 (+119.5, 3.623%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/10MiB|6 → 6|304372.5 → 381495.5 (+77123, 25.338%)|3986.5 → 3868 (-118.5, -2.973%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/longline-wrap-minimap/100KiB|6 → 6|491443.5 → 502688.5 (+11245, 2.288%)|3698 → 3732 (+34, 0.919%)|20 → 20 (0, 0%)|20 → 20||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/10MiB|6 → 6|476094 → 507197.5 (+31103.5, 6.533%)|4805 → 4846.5 (+41.5, 0.864%)|31 → 31 (0, 0%)|31 → 31||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/100KiB|6 → 6|39302 → 41489.5 (+2187.5, 5.566%)|2858 → 2866.5 (+8.5, 0.297%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/10MiB|6 → 6|33082 → 33757 (+675, 2.04%)|3292.5 → 3299 (+6.5, 0.197%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/100KiB|6 → 6|28883.5 → 29647.5 (+764, 2.645%)|2852 → 2852.5 (+0.5, 0.018%)|7 → 7 (0, 0%)|7 → 7||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/10MiB|6 → 6|30449 → 28724.5 (-1724.5, -5.664%)|3285.5 → 3281.5 (-4, -0.122%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/100KiB|6 → 6|30820.5 → 29927.5 (-893, -2.897%)|2835.5 → 2838 (+2.5, 0.088%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/10MiB|6 → 6|27583 → 27005.5 (-577.5, -2.094%)|3275.5 → 3282 (+6.5, 0.198%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/100KiB|6 → 6|36257.5 → 35440 (-817.5, -2.255%)|11 → 12 (+1, 9.091%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/10MiB|6 → 6|28702.5 → 28078 (-624.5, -2.176%)|9 → 9 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/100KiB|6 → 6|16326.5 → 15625.5 (-701, -4.294%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/10MiB|6 → 6|14340.5 → 13876 (-464.5, -3.239%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/100KiB|6 → 6|16215.5 → 15886.5 (-329, -2.029%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/10MiB|6 → 6|15449 → 15259.5 (-189.5, -1.227%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/100KiB|6 → 6|15132 → 15190.5 (+58.5, 0.387%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/10MiB|6 → 6|13225 → 12350 (-875, -6.616%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/100KiB|6 → 6|19376.5 → 19053.5 (-323, -1.667%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/10MiB|6 → 6|20615.5 → 20768.5 (+153, 0.742%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|6 → 6|999214.5 → 996419.5 (-2795, -0.28%)|1144895.5 → 1144889 (-6.5, -0.001%)|666 → 666 (0, 0%)|666 → 666||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/10MiB|6 → 6|1139366 → 1009489 (-129877, -11.399%)|1151061 → 1151016 (-45, -0.004%)|727 → 727 (0, 0%)|727 → 727||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/100KiB|6 → 6|98863.5 → 91843.5 (-7020, -7.101%)|123612 → 123613.5 (+1.5, 0.001%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/10MiB|6 → 6|99579.5 → 92013.5 (-7566, -7.598%)|123483.5 → 123484 (+0.5, 0%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/100KiB|6 → 6|123176 → 93070.5 (-30105.5, -24.441%)|123604 → 123594.5 (-9.5, -0.008%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/java/10MiB|6 → 6|120621 → 93897 (-26724, -22.155%)|123477.5 → 123473.5 (-4, -0.003%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/json/100KiB|6 → 6|99407 → 77495.5 (-21911.5, -22.042%)|122496.5 → 122491.5 (-5, -0.004%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/json/10MiB|6 → 6|100353 → 77699.5 (-22653.5, -22.574%)|122362.5 → 122364 (+1.5, 0.001%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/markdown/100KiB|6 → 6|125915 → 97395 (-28520, -22.65%)|128166 → 128158 (-8, -0.006%)|521 → 521 (0, 0%)|521 → 521||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/markdown/10MiB|6 → 6|126491.5 → 98032.5 (-28459, -22.499%)|128042 → 128033 (-9, -0.007%)|520 → 520 (0, 0%)|520 → 520||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/log/100KiB|6 → 6|143256 → 110521 (-32735, -22.851%)|123149 → 123136 (-13, -0.011%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/log/10MiB|6 → 6|143482.5 → 111784 (-31698.5, -22.092%)|123146.5 → 123133.5 (-13, -0.011%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/mixed/100KiB|6 → 6|129898 → 101139.5 (-28758.5, -22.139%)|125408.5 → 125391 (-17.5, -0.014%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/mixed/10MiB|6 → 6|130903 → 102585.5 (-28317.5, -21.632%)|125413 → 125397 (-16, -0.013%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/go/100KiB|6 → 6|138970 → 119335 (-19635, -14.129%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 737.18 → 858.315 (+121.135, 16.432%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/10MiB|6 → 6|6389235 → 5735140 (-654095, -10.237%)|11503975 → 11503975.5 (+0.5, 0%)|5907 → 5907 (0, 0%)|5907 → 5907|MB/s: 1641.165 → 1828.335 (+187.17, 11.405%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/100KiB|6 → 6|110504 → 109849.5 (-654.5, -0.592%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 926.85 → 932.37 (+5.52, 0.596%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/10MiB|6 → 6|5280627.5 → 5264185.5 (-16442, -0.311%)|11495446 → 11495445 (-1, 0%)|5904 → 5904 (0, 0%)|5904 → 5904|MB/s: 1985.71 → 1991.945 (+6.235, 0.314%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 → 6|127462.5 → 128201 (+738.5, 0.579%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 803.695 → 799.065 (-4.63, -0.576%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/10MiB|6 → 6|13441848.5 → 13892721.5 (+450873, 3.354%)|11307898.5 → 11307899 (+0.5, 0%)|5836 → 5836 (0, 0%)|5836 → 5836|MB/s: 780.09 → 754.775 (-25.315, -3.245%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/100KiB|6 → 6|82409.5 → 82439 (+29.5, 0.036%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1243.815 → 1243.365 (-0.45, -0.036%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/10MiB|6 → 6|4019731 → 3988457 (-31274, -0.778%)|11434455 → 11434465.5 (+10.5, 0%)|5993 → 5993 (0, 0%)|5993 → 5993|MB/s: 2608.6 → 2629.035 (+20.435, 0.783%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/100KiB|6 → 6|42306 → 42705 (+399, 0.943%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 2421.935 → 2399.295 (-22.64, -0.935%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/10MiB|6 → 6|2820190.5 → 2782117.5 (-38073, -1.35%)|11380102.5 → 11380103.5 (+1, 0%)|6007 → 6007 (0, 0%)|6007 → 6007|MB/s: 3718.16 → 3769.015 (+50.855, 1.368%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/100KiB|6 → 6|69582 → 69346.5 (-235.5, -0.338%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1472.35 → 1477.35 (+5, 0.34%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/10MiB|6 → 6|4006907.5 → 4002990.5 (-3917, -0.098%)|11402405 → 11402404 (-1, 0%)|6005 → 6005 (0, 0%)|6005 → 6005|MB/s: 2616.97 → 2619.51 (+2.54, 0.097%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/100KiB|6 → 6|60252.5 → 60819.5 (+567, 0.941%)|255 → 256 (+1, 0.392%)|15 → 15 (0, 0%)|15 → 15||ns≤1153600|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/10MiB|6 → 6|18028 → 18331.5 (+303.5, 1.683%)|151 → 151.5 (+0.5, 0.331%)|9 → 9 (0, 0%)|9 → 9||ns≤16728640|within → within|阈值内/可能波动|
|BenchmarkEditorViewMemory/go/100KiB|6 → 6|1554683 → 1511077.5 (-43605.5, -2.805%)|243929.5 → 243925 (-4.5, -0.002%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77872 → 77872 (0, 0%); retained/text-byte: 0.76 → 0.76 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/go/10MiB|6 → 6|7929564.5 → 7699800 (-229764.5, -2.898%)|11633592 → 11633579.5 (-12.5, 0%)|6460 → 6460 (0, 0%)|6460 → 6460|retained-B: 923192 → 923192 (0, 0%); retained/text-byte: 0.088 → 0.088 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/100KiB|6 → 6|1484454.5 → 1459910.5 (-24544, -1.653%)|242839 → 242839.5 (+0.5, 0%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77792 → 77792 (0, 0%); retained/text-byte: 0.759 → 0.759 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/10MiB|6 → 6|15477643.5 → 15646404.5 (+168761, 1.09%)|11436376.5 → 11436376 (-0.5, 0%)|6389 → 6389 (0, 0%)|6389 → 6389|retained-B: 727088 → 727088 (0, 0%); retained/text-byte: 0.069 → 0.069 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/100KiB|6 → 6|1463517.5 → 1450189.5 (-13328, -0.911%)|248601 → 248599.5 (-1.5, -0.001%)|630 → 630 (0, 0%)|630 → 630|retained-B: 80256 → 80256 (0, 0%); retained/text-byte: 0.783 → 0.783 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/10MiB|6 → 6|6065241 → 5271079.5 (-794161.5, -13.094%)|11568601 → 11568608 (+7, 0%)|6552 → 6552 (0, 0%)|6552 → 6552|retained-B: 855872 → 855872 (0, 0%); retained/text-byte: 0.082 → 0.082 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/100KiB|6 → 6|1468492 → 1280978 (-187514, -12.769%)|245816.5 → 245817.5 (+1, 0%)|626 → 626 (0, 0%)|626 → 626|retained-B: 78624 → 78624 (0, 0%); retained/text-byte: 0.767 → 0.767 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/10MiB|6 → 6|6099443.5 → 4948568.5 (-1150875, -18.869%)|11533877.5 → 11533863.5 (-14, 0%)|6561 → 6561 (0, 0%)|6561 → 6561|retained-B: 822320 → 822320 (0, 0%); retained/text-byte: 0.078 → 0.078 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB|6 → 6|8291633 → 10593884 (+2302251, 27.766%)|931287 → 931286.5 (-0.5, 0%)|2792 → 2792 (0, 0%)|2792 → 2792|edit-delta-B/doc: 188796 → 188792 (-4, -0.002%); retained-B: 367479 → 367097.5 (-381.5, -0.104%); retained/text-byte: 3.588 → 3.584 (-0.004, -0.111%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB|6 → 6|73918111 → 72048111 (-1870000, -2.53%)|3669440 → 3669440 (0, 0%)|2810 → 2810 (0, 0%)|2810 → 2810|edit-delta-B/doc: 1479032 → 1479032 (0, 0%); retained-B: 1683789 → 1683789 (0, 0%); retained/text-byte: 16.44 → 16.44 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB|6 → 6|3353332 → 2542563 (-810769, -24.178%)|2895213.5 → 2895208 (-5.5, 0%)|1230 → 1230 (0, 0%)|1230 → 1230|edit-delta-B/doc: 920859.5 → 920858 (-1.5, 0%); retained-B: 997221 → 997213.5 (-7.5, -0.001%); retained/text-byte: 9.736 → 9.736 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB|6 → 6|5918856 → 6481999 (+563143, 9.514%)|5703642.5 → 5703643.5 (+1, 0%)|1263 → 1263 (0, 0%)|1263 → 1263|edit-delta-B/doc: 2235693 → 2235691 (-2, 0%); retained-B: 2369427 → 2369428.5 (+1.5, 0%); retained/text-byte: 23.13 → 23.13 (0, 0%)|retained-B≤2250752|over; retained-B 2.26 MiB > 2.15 MiB (+5%) → over; retained-B 2.26 MiB > 2.15 MiB (+5%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB|6 → 6|2680610 → 3181012.5 (+500402.5, 18.667%)|1583163.5 → 1583184 (+20.5, 0.001%)|953 → 953 (0, 0%)|953 → 953|edit-delta-B/doc: 353533 → 353546.5 (+13.5, 0.004%); retained-B: 534717.5 → 534502.5 (-215, -0.04%); retained/text-byte: 5.22 → 5.218 (-0.002, -0.038%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB|6 → 6|4977558.5 → 5667817.5 (+690259, 13.867%)|4373979 → 4373997.5 (+18.5, 0%)|984 → 984 (0, 0%)|984 → 984|edit-delta-B/doc: 1662364 → 1662375.5 (+11.5, 0.001%); retained-B: 1899875 → 1899633 (-242, -0.013%); retained/text-byte: 18.55 → 18.55 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB|6 → 6|2843114 → 2859897.5 (+16783.5, 0.59%)|1575937 → 1575927.5 (-9.5, -0.001%)|936 → 936 (0, 0%)|936 → 936|edit-delta-B/doc: 463970.5 → 463967.5 (-3, -0.001%); retained-B: 540329 → 540323 (-6, -0.001%); retained/text-byte: 5.275 → 5.275 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB|6 → 6|5328012.5 → 5300606.5 (-27406, -0.514%)|4380319 → 4380326 (+7, 0%)|969 → 969 (0, 0%)|969 → 969|edit-delta-B/doc: 1777535.5 → 1777541.5 (+6, 0%); retained-B: 1911269.5 → 1911276 (+6.5, 0%); retained/text-byte: 18.66 → 18.66 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB|6 → 6|4198500.5 → 4101431 (-97069.5, -2.312%)|2722793 → 2722789.5 (-3.5, 0%)|2286 → 2286 (0, 0%)|2286 → 2286|after-close-B: 35.67 → 30.505 (-5.165, -14.48%); edit-delta-B/doc: 232870 → 232870 (0, 0%); retained-B: 381941 → 381940 (-1, 0%); retained/text-byte: 3.729 → 3.729 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB|6 → 6|7562760 → 7663590 (+100830, 1.333%)|11012916.5 → 11012917 (+0.5, 0%)|2349 → 2349 (0, 0%)|2349 → 2349|after-close-B: 56.89 → 58.465 (+1.575, 2.769%); edit-delta-B/doc: 1533350 → 1533350 (0, 0%); retained-B: 2597217.5 → 2597217 (-0.5, 0%); retained/text-byte: 25.36 → 25.36 (0, 0%)|retained-B≤2250752|over; retained-B 2.48 MiB > 2.15 MiB (+15%) → over; retained-B 2.48 MiB > 2.15 MiB (+15%)|已有超预算|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|6 → 6|15739693.5 → 16111558 (+371864.5, 2.363%)|12451910 → 12451930.5 (+20.5, 0%)|9714 → 9714 (0, 0%)|9714 → 9714|edit-delta-B/doc: 220013 → 220013 (0, 0%); retained-B: 10888372 → 10888115 (-257, -0.002%); retained/text-byte: 1.038 → 1.038 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|6 → 6|79568965.5 → 83869743 (+4300777.5, 5.405%)|15190069 → 15190072 (+3, 0%)|9732 → 9732 (0, 0%)|9733 → 9732|edit-delta-B/doc: 1510856 → 1510856 (0, 0%); retained-B: 9487933 → 9487933 (0, 0%); retained/text-byte: 0.905 → 0.905 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|6 → 6|106038844 → 107631886 (+1593042, 1.502%)|270094440 → 270094472 (+32, 0%)|53683 → 53683.5 (+0.5, 0.001%)|53683 → 53684|edit-delta-B/doc: 44646560 → 44646560 (0, 0%); retained-B: 45568572 → 45568600 (+28, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|6 → 6|106576562 → 110715469 (+4138907, 3.884%)|272902864 → 272902864 (0, 0%)|53716 → 53716 (0, 0%)|53717 → 53716|edit-delta-B/doc: 45961396 → 45961392 (-4, 0%); retained-B: 46940740 → 46940736 (-4, 0%); retained/text-byte: 4.477 → 4.477 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|6 → 6|58502906.5 → 59349656 (+846749.5, 1.447%)|140887170 → 140887188 (+18, 0%)|30112 → 30112 (0, 0%)|30112 → 30113|edit-delta-B/doc: 33491408 → 33491408 (0, 0%); retained-B: 42283500 → 42283528 (+28, 0%); retained/text-byte: 4.032 → 4.032 (0, 0%)|retained-B≤17825792|over; retained-B 40.3 MiB > 17 MiB (+137%) → over; retained-B 40.3 MiB > 17 MiB (+137%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB|6 → 6|60534489.5 → 62297750 (+1763260.5, 2.913%)|143677804 → 143677766 (-38, 0%)|30143 → 30142.5 (-0.5, -0.002%)|30143 → 30143|edit-delta-B/doc: 34800144 → 34800144 (0, 0%); retained-B: 43649610 → 43649568 (-42, 0%); retained/text-byte: 4.163 → 4.163 (0, 0%)|retained-B≤17825792|over; retained-B 41.6 MiB > 17 MiB (+145%) → over; retained-B 41.6 MiB > 17 MiB (+145%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB|6 → 6|58812573 → 60389322.5 (+1576749.5, 2.681%)|140874934 → 140874946 (+12, 0%)|30087 → 30087 (0, 0%)|30087 → 30087|edit-delta-B/doc: 44644416 → 44644416 (0, 0%); retained-B: 45565852 → 45565866 (+14, 0%); retained/text-byte: 4.345 → 4.345 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|6 → 6|62657927.5 → 63722890.5 (+1064963, 1.7%)|143679128 → 143679106 (-22, 0%)|30120 → 30119 (-1, -0.003%)|30120 → 30120|edit-delta-B/doc: 45957888 → 45957888 (0, 0%); retained-B: 46936670 → 46936656 (-14, 0%); retained/text-byte: 4.476 → 4.476 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|6 → 6|94669826.5 → 96381333 (+1711506.5, 1.808%)|228764282 → 228764279.5 (-2.5, 0%)|54805 → 54805 (0, 0%)|54818 → 54806|after-close-B: 768 → 805.3 (+37.3, 4.857%); edit-delta-B/doc: 22323525 → 22323525 (0, 0%); retained-B: 30242853 → 30242859.5 (+6.5, 0%); retained/text-byte: 2.884 → 2.884 (0, 0%)|retained-B≤17825792|over; retained-B 28.8 MiB > 17 MiB (+70%) → over; retained-B 28.8 MiB > 17 MiB (+70%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|6 → 6|98445354 → 97335826.5 (-1109527.5, -1.127%)|237052562.5 → 237053482.5 (+920, 0%)|54856 → 54862 (+6, 0.011%)|54868 → 54881|after-close-B: 805.3 → 805.3 (0, 0%); edit-delta-B/doc: 23624005 → 23624006 (+1, 0%); retained-B: 32458124 → 32458126 (+2, 0%); retained/text-byte: 3.095 → 3.095 (0, 0%)|retained-B≤17825792|over; retained-B 31 MiB > 17 MiB (+82%) → over; retained-B 31 MiB > 17 MiB (+82%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewReload/go/100KiB|6 → 6|149.15 → 147.4 (-1.75, -1.173%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewReload/go/10MiB|6 → 6|184 → 181.4 (-2.6, -1.413%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|6 → 6|326971 → 323238.5 (-3732.5, -1.142%)|203477.5 → 204016 (+538.5, 0.265%)|629.5 → 630.5 (+1, 0.159%)|633 → 631|frames: 1 → 1 (0, 0%); gc-pause-max-ns: 75292 → 84500.5 (+9208.5, 12.23%); max-cpu-ns: 814375 → 780916.5 (-33458.5, -4.108%); mutex-wait-ns: 993180 → 1005336 (+12156, 1.224%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 762666.5 → 727104 (-35562.5, -4.663%); worst-ns: 897583 → 819812.5 (-77770.5, -8.664%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/10MiB|6 → 6|21180980 → 20402302.5 (-778677.5, -3.676%)|2637539 → 2637090.5 (-448.5, -0.017%)|2192 → 2192.5 (+0.5, 0.023%)|2200 → 2195|frames: 1142.5 → 1142 (-0.5, -0.044%); gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 250292 → 317770.5 (+67478.5, 26.96%); mutex-wait-ns: 53332 → 233504 (+180172, 337.831%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 189417 → 317645.5 (+128228.5, 67.696%); worst-ns: 315437.5 → 356521 (+41083.5, 13.024%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|6 → 6|358042.5 → 378771.5 (+20729, 5.79%)|204052 → 197909.5 (-6142.5, -3.01%)|629.5 → 623 (-6.5, -1.033%)|633 → 625|p99-ns: 369749.5 → 532812.5 (+163063, 44.101%); worst-ns: 541021 → 784604 (+243583, 45.023%)|—|none → none|p99-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|6 → 6|2928122 → 2995386.5 (+67264.5, 2.297%)|285914.5 → 283458 (-2456.5, -0.859%)|616.5 → 614 (-2.5, -0.406%)|618 → 615|p99-ns: 301395.5 → 327958 (+26562.5, 8.813%); worst-ns: 301395.5 → 327958 (+26562.5, 8.813%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|6 → 6|171287.5 → 173092.5 (+1805, 1.054%)|643.5 → 637.5 (-6, -0.932%)|30 → 30 (0, 0%)|30 → 30|p99-ns: 332729 → 351208.5 (+18479.5, 5.554%); worst-ns: 489000 → 476104 (-12896, -2.637%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|6 → 6|42195 → 45841.5 (+3646.5, 8.642%)|622 → 617 (-5, -0.804%)|29 → 29 (0, 0%)|29 → 29|p99-ns: 53187 → 103146 (+49959, 93.931%); worst-ns: 122771 → 146458.5 (+23687.5, 19.294%)|—|none → none|p99-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|6 → 6|48261 → 54758.5 (+6497.5, 13.463%)|5055 → 4711.5 (-343.5, -6.795%)|55 → 38.5 (-16.5, -30%)|81 → 45|p99-ns: 102437.5 → 132771 (+30333.5, 29.612%); worst-ns: 261937 → 381271 (+119334, 45.558%)|—|none → none|p99-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 → 6|69642 → 54999 (-14643, -21.026%)|7774 → 7627 (-147, -1.891%)|71 → 71.5 (+0.5, 0.704%)|73 → 72|p99-ns: 251666.5 → 158854 (-92812.5, -36.879%); worst-ns: 513104 → 453396 (-59708, -11.637%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump/100KiB|6 → 6|86088 → 60115.5 (-25972.5, -30.17%)|3420 → 2600.5 (-819.5, -23.962%)|18 → 15 (-3, -16.667%)|18 → 15|p99-ns: 189875.5 → 152875 (-37000.5, -19.487%); worst-ns: 413146 → 356000 (-57146, -13.832%)|—|none → none|耗时改善|
|BenchmarkEditorViewWorstFrame/jump/10MiB|6 → 6|46055 → 43495 (-2560, -5.559%)|3217.5 → 3141.5 (-76, -2.362%)|13 → 13 (0, 0%)|13 → 13|p99-ns: 115229 → 101771 (-13458, -11.679%); worst-ns: 398521 → 465583.5 (+67062.5, 16.828%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/100KiB|6 → 6|36496.5 → 36415 (-81.5, -0.223%)|3647.5 → 3639.5 (-8, -0.219%)|25.5 → 25 (-0.5, -1.961%)|27 → 26|p99-ns: 93875 → 91062.5 (-2812.5, -2.996%); worst-ns: 161146 → 168333.5 (+7187.5, 4.46%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/10MiB|6 → 6|33231.5 → 32708 (-523.5, -1.575%)|3635.5 → 3638.5 (+3, 0.083%)|25.5 → 25.5 (0, 0%)|27 → 28|p99-ns: 90125 → 86708 (-3417, -3.791%); worst-ns: 183208.5 → 163063 (-20145.5, -10.996%)|—|none → none|分配峰值增加；需复核|

### workbench (36)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWorkbenchStartup/welcome|6 → 6|6807402.5 → 5852416 (-954986.5, -14.029%)|2382647.5 → 2381448 (-1199.5, -0.05%)|1367 → 1353.5 (-13.5, -0.988%)|1486 → 1493||ns≤50000000|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 → 6|10299761 → 9840852.5 (-458908.5, -4.456%)|4793769.5 → 4781445 (-12324.5, -0.257%)|1521 → 1510.5 (-10.5, -0.69%)|1669 → 1645||ns≤10000000; scale≤1.5|over; time 10.3 ms > 10 ms (+3%) → within|回到预算内|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 → 6|10574123 → 10328301.5 (-245821.5, -2.325%)|4828719 → 4813902 (-14817, -0.307%)|1530 → 1481.5 (-48.5, -3.17%)|1563 → 1687||ns≤10000000; scale≤1.5|over; time 10.6 ms > 10 ms (+6%) → over; time 10.3 ms > 10 ms (+3%)|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|6 → 6|1758916.5 → 1751425.5 (-7491, -0.426%)|145785 → 145852 (+67, 0.046%)|691.5 → 690.5 (-1, -0.145%)|697 → 693||ns≤16600000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|6 → 6|2080032 → 1680871 (-399161, -19.19%)|277582.5 → 244995 (-32587.5, -11.74%)|1228.5 → 1098 (-130.5, -10.623%)|1437 → 1361||ns≤16600000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 → 6|1871020.5 → 1633443.5 (-237577, -12.698%)|124540.5 → 118753 (-5787.5, -4.647%)|740.5 → 747.5 (+7, 0.945%)|828 → 876||ns≤2000000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 → 6|1877614.5 → 2096984.5 (+219370, 11.683%)|244355.5 → 253620.5 (+9265, 3.792%)|1232 → 1266.5 (+34.5, 2.8%)|1236 → 1284||ns≤2000000; scale≤1.5|within → over; time 2.1 ms > 2 ms (+5%)|新增超预算；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 → 6|329419 → 348255.5 (+18836.5, 5.718%)|13683.5 → 13433.5 (-250, -1.827%)|90 → 89 (-1, -1.111%)|100 → 96||ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 → 6|315899 → 320900 (+5001, 1.583%)|32657.5 → 33689 (+1031.5, 3.159%)|166.5 → 171 (+4.5, 2.703%)|238 → 181||ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/1000files|6 → 6|11044708.5 → 11170674.5 (+125966, 1.141%)|39060 → 36137.5 (-2922.5, -7.482%)|344.5 → 326 (-18.5, -5.37%)|465 → 406||ns≤50000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/1000files|6 → 6|17310924 → 18374752.5 (+1063828.5, 6.145%)|37259.5 → 38052.5 (+793, 2.128%)|339.5 → 349.5 (+10, 2.946%)|446 → 894||ns≤1000000000; scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/20000files|6 → 6|53873526 → 54401635.5 (+528109.5, 0.98%)|108759 → 109934 (+1175, 1.08%)|629 → 635 (+6, 0.954%)|638 → 642||ns≤50000000; scale≤4|over; time 53.9 ms > 50 ms (+8%); scale 4.88x vs 1000files > 4x → over; time 54.4 ms > 50 ms (+9%); scale 4.87x vs 1000files > 4x|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/cold/20000files|6 → 6|209768166.5 → 200745969.5 (-9022197, -4.301%)|112648 → 113194 (+546, 0.485%)|653 → 656.5 (+3.5, 0.536%)|655 → 662||ns≤1000000000; scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|6 → 6|279659.5 → 300836 (+21176.5, 7.572%)|7038.5 → 7100 (+61.5, 0.874%)|110 → 110.5 (+0.5, 0.455%)|111 → 111|MB/s: 0.265 → 0.25 (-0.015, -5.66%)|ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/line/4000lines|6 → 6|270096.5 → 277886 (+7789.5, 2.884%)|9649.5 → 10172.5 (+523, 5.42%)|133 → 136 (+3, 2.256%)|137 → 137|MB/s: 0.27 → 0.27 (0, 0%)|ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 → 6|2314580.5 → 2403835 (+89254.5, 3.856%)|1072913.5 → 1073503 (+589.5, 0.055%)|2880.5 → 2882.5 (+2, 0.069%)|2883 → 2911|MB/s: 28.335 → 27.285 (-1.05, -3.706%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|6 → 6|2287729.5 → 2321795.5 (+34066, 1.489%)|1091386 → 1090166 (-1220, -0.112%)|2879.5 → 2868 (-11.5, -0.399%)|2896 → 2925|MB/s: 28.665 → 28.25 (-0.415, -1.448%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|6 → 6|249736.5 → 254380.5 (+4644, 1.86%)|6722.5 → 7144 (+421.5, 6.27%)|101 → 103.5 (+2.5, 2.475%)|104 → 104||ns≤1000000; B≤65536|within → within|阈值内/可能波动|
|BenchmarkWorkbenchAgentStream/delta/10turns|6 → 6|783875.5 → 861997 (+78121.5, 9.966%)|46590.5 → 47943.5 (+1353, 2.904%)|308.5 → 317.5 (+9, 2.917%)|317 → 318||ns≤1000000; B≤131072; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/400turns|6 → 6|925575.5 → 970570.5 (+44995, 4.861%)|108794.5 → 110457 (+1662.5, 1.528%)|543 → 552 (+9, 1.657%)|553 → 554||ns≤1000000; B≤131072; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/100KiB|6 → 6|959950 → 985659 (+25709, 2.678%)|15592 → 16395.5 (+803.5, 5.153%)|196 → 204 (+8, 4.082%)|208 → 221||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/10MiB|6 → 6|930728 → 978593 (+47865, 5.143%)|12649 → 13130.5 (+481.5, 3.807%)|160.5 → 163 (+2.5, 1.558%)|163 → 165||ns≤1000000; B≤131072; scale≤2|within → within|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/100KiB|6 → 6|960275.5 → 1021216.5 (+60941, 6.346%)|15637.5 → 17242 (+1604.5, 10.261%)|201 → 211.5 (+10.5, 5.224%)|203 → 246||ns≤1000000; B≤131072; scale≤2|within → over; time 1.02 ms > 1 ms (+2%)|新增超预算；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/10MiB|6 → 6|936266.5 → 875060 (-61206.5, -6.537%)|12710 → 12668.5 (-41.5, -0.327%)|162 → 160 (-2, -1.235%)|163 → 165||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|6 → 6|985974 → 820813.5 (-165160.5, -16.751%)|15994 → 15723.5 (-270.5, -1.691%)|204.5 → 194.5 (-10, -4.89%)|205 → 209||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核；耗时改善|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|6 → 6|978291 → 780882.5 (-197408.5, -20.179%)|15037 → 14683 (-354, -2.354%)|184 → 182 (-2, -1.087%)|185 → 193||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 → 6|993814.5 → 829722.5 (-164092, -16.511%)|16175 → 14928 (-1247, -7.709%)|205.5 → 195 (-10.5, -5.109%)|207 → 226||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核；耗时改善|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 → 6|971923 → 794674.5 (-177248.5, -18.237%)|15562.5 → 14734.5 (-828, -5.32%)|184.5 → 182 (-2.5, -1.355%)|185 → 182||ns≤1000000; B≤131072; scale≤2|within → within|耗时改善|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 → 6|80535.5 → 74119 (-6416.5, -7.967%)|6588.5 → 6312 (-276.5, -4.197%)|55.5 → 53.5 (-2, -3.604%)|58 → 58|dispatch-ns/op: 6564 → 5804 (-760, -11.578%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 38.59 → 33.365 (-5.225, -13.54%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 148646 → 102354.5 (-46291.5, -31.142%); paint-ns/op: 57144 → 53367 (-3777, -6.61%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 16619.5 → 15277.5 (-1342, -8.075%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 → 6|61006.5 → 58033 (-2973.5, -4.874%)|3945.5 → 3952 (+6.5, 0.165%)|23 → 24 (+1, 4.348%)|24 → 24|dispatch-ns/op: 7391.5 → 6379.5 (-1012, -13.691%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 28.645 → 28.82 (+0.175, 0.611%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 112917 → 103562.5 (-9354.5, -8.284%); paint-ns/op: 37670 → 36058.5 (-1611.5, -4.278%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 15820.5 → 15471 (-349.5, -2.209%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|6 → 6|967320.5 → 808886 (-158434.5, -16.379%)|15510.5 → 12417 (-3093.5, -19.945%)|200 → 169 (-31, -15.5%)|221 → 183|dispatch-ns/op: 16320.5 → 8314.5 (-8006, -49.055%); hits/frame: 56 → 56 (0, 0%); late-ns/op: 294665.5 → 245943.5 (-48722, -16.535%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1049896.5 → 601208.5 (-448688, -42.736%); paint-ns/op: 508894 → 425012 (-83882, -16.483%); paints/op: 1.017 → 1.014 (-0.003, -0.344%); publish-ns/op: 147133 → 129488.5 (-17644.5, -11.992%); rects/frame: 40 → 40.5 (+0.5, 1.25%); texts/frame: 80 → 80 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|耗时改善|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|6 → 6|924335.5 → 874203.5 (-50132, -5.424%)|12464 → 12318.5 (-145.5, -1.167%)|161 → 158 (-3, -1.863%)|162 → 163|dispatch-ns/op: 16216.5 → 12929.5 (-3287, -20.269%); hits/frame: 56 → 56 (0, 0%); late-ns/op: 290750.5 → 271604 (-19146.5, -6.585%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 926708.5 → 837250.5 (-89458, -9.653%); paint-ns/op: 477633 → 452406.5 (-25226.5, -5.282%); paints/op: 1.008 → 1.011 (+0.003, 0.298%); publish-ns/op: 140880.5 → 137057.5 (-3823, -2.714%); rects/frame: 41 → 40.5 (-0.5, -1.22%); texts/frame: 80 → 80 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 → 6|957276.5 → 971498.5 (+14222, 1.486%)|23572.5 → 23609.5 (+37, 0.157%)|309.5 → 310 (+0.5, 0.162%)|322 → 312|dispatch-ns/op: 15142 → 16119 (+977, 6.452%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 354470.5 → 359319.5 (+4849, 1.368%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 917083.5 → 929854 (+12770.5, 1.393%); paint-ns/op: 416115 → 425161.5 (+9046.5, 2.174%); paints/op: 1.008 → 1.01 (+0.002, 0.248%); publish-ns/op: 171269.5 → 171632 (+362.5, 0.212%); rects/frame: 38.5 → 38.5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 → 6|914483 → 948937 (+34454, 3.768%)|19963.5 → 20082.5 (+119, 0.596%)|272 → 272 (0, 0%)|274 → 273|dispatch-ns/op: 15578 → 15876.5 (+298.5, 1.916%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 344633.5 → 359913 (+15279.5, 4.434%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 839396 → 860041.5 (+20645.5, 2.46%); paint-ns/op: 387597 → 400990 (+13393, 3.455%); paints/op: 1.004 → 1.004 (0, 0%); publish-ns/op: 167160 → 172196 (+5036, 3.013%); rects/frame: 38.5 → 38 (-0.5, -1.299%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 → 6|1015658.5 → 1044329.5 (+28671, 2.823%)|27207 → 27328 (+121, 0.445%)|339.5 → 340.5 (+1, 0.295%)|343 → 343|dispatch-ns/op: 15315.5 → 16097 (+781.5, 5.103%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 365462 → 373989.5 (+8527.5, 2.333%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 893896.5 → 950416 (+56519.5, 6.323%); paint-ns/op: 417178 → 430802.5 (+13624.5, 3.266%); paints/op: 1.009 → 1.009 (0, 0%); publish-ns/op: 170479.5 → 174360.5 (+3881, 2.277%); rects/frame: 38 → 38 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|over; time 1.02 ms > 1 ms (+2%) → over; time 1.04 ms > 1 ms (+4%)|已有超预算|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 → 6|985020.5 → 1026000 (+40979.5, 4.16%)|23906.5 → 24052 (+145.5, 0.609%)|304 → 304 (0, 0%)|305 → 305|dispatch-ns/op: 15320 → 16734 (+1414, 9.23%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 362079.5 → 378452 (+16372.5, 4.522%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 813354.5 → 886333.5 (+72979, 8.973%); paint-ns/op: 391715.5 → 413818 (+22102.5, 5.642%); paints/op: 1.004 → 1.005 (+0.001, 0.1%); publish-ns/op: 166823 → 172955.5 (+6132.5, 3.676%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.03 ms > 1 ms (+3%)|新增超预算；需复核|

### special (26)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 → 6|10958616 → 12144531 (+1185915, 10.822%)|5247609 → 5265640.5 (+18031.5, 0.344%)|3193.5 → 3253 (+59.5, 1.863%)|6808 → 6081||—|none → none|allocs/op 增长；需复核|
|BenchmarkProjectTreeFirstExpand500|6 → 6|6084645.5 → 6663362.5 (+578717, 9.511%)|15768903.5 → 15740242 (-28661.5, -0.182%)|3919 → 3962.5 (+43.5, 1.11%)|4030 → 3969||—|none → none|allocs/op 增长；需复核|
|BenchmarkProjectTreeResize1000|6 → 6|409449.5 → 389505.5 (-19944, -4.871%)|9325.5 → 9105.5 (-220, -2.359%)|79.5 → 78 (-1.5, -1.887%)|80 → 81||—|none → none|分配峰值增加；需复核|
|BenchmarkGitPanels/CommitPaint/1000changes|6 → 6|302686 → 301171 (-1515, -0.501%)|6824 → 6824 (0, 0%)|122 → 122 (0, 0%)|122 → 122||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitScroll/1000changes|6 → 6|369471 → 347065.5 (-22405.5, -6.064%)|10936.5 → 10940 (+3.5, 0.032%)|129.5 → 130 (+0.5, 0.386%)|130 → 130||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffPaint/5000lines|6 → 6|498916 → 474018 (-24898, -4.99%)|7400 → 7400 (0, 0%)|146 → 146 (0, 0%)|146 → 146||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffScroll/5000lines|6 → 6|556245 → 530476 (-25769, -4.633%)|7720 → 7720 (0, 0%)|148 → 148 (0, 0%)|148 → 148||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/1000|6 → 6|6206468 → 5960940.5 (-245527.5, -3.956%)|2488097.5 → 2483076 (-5021.5, -0.202%)|12061.5 → 12061 (-0.5, -0.004%)|12063 → 12062||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/1000|6 → 6|6642806 → 6297007 (-345799, -5.206%)|2844933 → 2845598.5 (+665.5, 0.023%)|12250.5 → 12251 (+0.5, 0.004%)|12255 → 12253|publish-ns/op: 10776 → 9697.5 (-1078.5, -10.008%)|—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/5000|6 → 6|29246893 → 28068065 (-1178828, -4.031%)|13219543.5 → 13451545 (+232001.5, 1.755%)|55725.5 → 55728.5 (+3, 0.005%)|55731 → 55730||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/5000|6 → 6|29675803.5 → 28477026 (-1198777.5, -4.04%)|14439175.5 → 14555167.5 (+115992, 0.803%)|55813.5 → 55815.5 (+2, 0.004%)|55820 → 55821|publish-ns/op: 10378 → 10117 (-261, -2.515%)|—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/10000|6 → 6|58120547 → 55363427 (-2757120, -4.744%)|30443133 → 29613400 (-829733, -2.726%)|110353.5 → 110350 (-3.5, -0.003%)|110360 → 110365||—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/10000|6 → 6|60201260.5 → 57906646 (-2294614.5, -3.812%)|32033462 → 33694268 (+1660806, 5.185%)|110474.5 → 110485.5 (+11, 0.01%)|110491 → 110489|publish-ns/op: 13573 → 14615 (+1042, 7.677%)|—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=|6 → 6|24.83 → 25.165 (+0.335, 1.349%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=topic09|6 → 6|24.28 → 25.02 (+0.74, 3.048%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Selection10k|6 → 6|242 → 235.7 (-6.3, -2.603%)|272 → 272 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|6 → 6|364359 → 366669 (+2310, 0.634%)|5669.5 → 5492 (-177.5, -3.131%)|84 → 83 (-1, -1.19%)|85 → 85||—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/wheel/10MiB|6 → 6|613103 → 377403 (-235700, -38.444%)|5927.5 → 3260 (-2667.5, -45.002%)|100 → 59.5 (-40.5, -40.5%)|122 → 123|p99-ns: 1020541.5 → 609541.5 (-411000, -40.273%); worst-ns: 1157562.5 → 806250 (-351312.5, -30.349%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentWindow/fling/10MiB|6 → 6|1241441.5 → 1222252.5 (-19189, -1.546%)|11433.5 → 11436 (+2.5, 0.022%)|173 → 173 (0, 0%)|173 → 173|p99-ns: 2285312 → 2000458.5 (-284853.5, -12.465%); worst-ns: 2461354.5 → 2343166.5 (-118188, -4.802%)|—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/selection/5actions|6 → 6|790880 → 788460 (-2420, -0.306%)|66723 → 66740 (+17, 0.025%)|256 → 256 (0, 0%)|257 → 257||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashInput/6headings|6 → 6|789243.5 → 774910 (-14333.5, -1.816%)|19916.5 → 19950 (+33.5, 0.168%)|279.5 → 279 (-0.5, -0.179%)|280 → 280||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashPaint/13items|6 → 6|269914.5 → 273276.5 (+3362, 1.246%)|2949 → 2950 (+1, 0.034%)|74 → 74 (0, 0%)|74 → 74||—|none → none|阈值内/可能波动|
|BenchmarkPluginProcessView/Paint/1000rows|6 → 6|192700 → 195189.5 (+2489.5, 1.292%)|2120 → 2120 (0, 0%)|44 → 44 (0, 0%)|44 → 44||—|none → none|阈值内/可能波动|
|BenchmarkChromeEditorScroll/default|6 → 6|593305 → 616739 (+23434, 3.95%)|10854.5 → 11101.5 (+247, 2.276%)|93 → 94 (+1, 1.075%)|99 → 95||—|none → none|allocs/op 增长；需复核|
|BenchmarkChromeEditorScroll/rebound|6 → 6|618212 → 612841.5 (-5370.5, -0.869%)|11240 → 11013 (-227, -2.02%)|95 → 93.5 (-1.5, -1.579%)|123 → 96||—|none → none|阈值内/可能波动|
|BenchmarkChromeTooltips|6 → 6|41.165 → 41.77 (+0.605, 1.47%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|

### encoding (9)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|6 → 6|252937104.5 → 269416375 (+16479270.5, 6.515%)|395315536 → 394615512 (-700024, -0.177%)|40161 → 40160.5 (-0.5, -0.001%)|40259 → 40252|MB/s: 245.535 → 230.515 (-15.02, -6.117%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|6 → 6|268152229.5 → 298059000 (+29906770.5, 11.153%)|410532540 → 410551088 (+18548, 0.005%)|47073 → 47211 (+138, 0.293%)|47305 → 47375|MB/s: 231.62 → 208.485 (-23.135, -9.988%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|6 → 6|904681312.5 → 1116679895.5 (+211998583, 23.434%)|354145208 → 354155584 (+10376, 0.003%)|1443.5 → 1446.5 (+3, 0.208%)|1514 → 1472|MB/s: 68.65 → 55.675 (-12.975, -18.9%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|6 → 6|304825042 → 367236333 (+62411291, 20.474%)|537169680 → 535066128 (-2103552, -0.392%)|41327.5 → 41319.5 (-8, -0.019%)|41376 → 41352|MB/s: 374.675 → 310.97 (-63.705, -17.003%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|6 → 6|319233666 → 363689708 (+44456042, 13.926%)|553512480 → 551111216 (-2401264, -0.434%)|48465 → 48442.5 (-22.5, -0.046%)|48983 → 48600|MB/s: 357.725 → 314.015 (-43.71, -12.219%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|6 → 6|348814479.5 → 404807124.5 (+55992645, 16.052%)|478744096 → 478732936 (-11160, -0.002%)|1451 → 1450 (-1, -0.069%)|1493 → 1464|MB/s: 327.405 → 282.115 (-45.29, -13.833%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|6 → 6|64247646 → 70751166.5 (+6503520.5, 10.123%)|85073032 → 85073032 (0, 0%)|38736 → 38736 (0, 0%)|38758 → 38748|MB/s: 1044.54 → 949.15 (-95.39, -9.132%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|6 → 6|80114625 → 89159250 (+9044625, 11.29%)|96075352 → 96082844 (+7492, 0.008%)|45413.5 → 45450.5 (+37, 0.081%)|45595 → 45623|MB/s: 837.67 → 752.7 (-84.97, -10.144%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|6 → 6|33790479 → 36278375.5 (+2487896.5, 7.363%)|9093744 → 9093744 (0, 0%)|118 → 118 (0, 0%)|118 → 118|MB/s: 1986.045 → 1849.85 (-136.195, -6.858%)|—|none → none|阈值内/可能波动|

### modules (61)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkDocBlockPaint|6 → 6|11131.5 → 11686.5 (+555, 4.986%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDocBlockScroll|6 → 6|11195 → 11996.5 (+801.5, 7.159%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkTableScroll|6 → 6|224492 → 232022.5 (+7530.5, 3.354%)|8741 → 8777.5 (+36.5, 0.418%)|231 → 231 (0, 0%)|231 → 231||—|none → none|阈值内/可能波动|
|BenchmarkTableKeyDown|6 → 6|424880 → 446075 (+21195, 4.988%)|21617.5 → 21623.5 (+6, 0.028%)|610 → 609 (-1, -0.164%)|610 → 610||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitStatus/2000files|6 → 6|28819677 → 36813149 (+7993472, 27.736%)|106918.5 → 106663 (-255.5, -0.239%)|193 → 190.5 (-2.5, -1.295%)|214 → 203||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/GitDiff/2000lines|6 → 6|20558279.5 → 21909043.5 (+1350764, 6.57%)|2027732.5 → 2028402.5 (+670, 0.033%)|12784.5 → 12791 (+6.5, 0.051%)|12817 → 12829||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitHistoryPage/100|6 → 6|10426095 → 13583104.5 (+3157009.5, 30.28%)|119131.5 → 118440 (-691.5, -0.58%)|490 → 468 (-22, -4.49%)|499 → 489||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/GitCommitFiles|6 → 6|15010259.5 → 17605290 (+2595030.5, 17.288%)|1954 → 2494.5 (+540.5, 27.661%)|20 → 21.5 (+1.5, 7.5%)|25 → 25||—|none → none|明显变慢；B/op 增长；需复核|
|BenchmarkCoreCommand/GitReferences/100|6 → 6|74133514 → 98107576.5 (+23974062.5, 32.339%)|70896 → 71602.5 (+706.5, 0.997%)|246 → 249.5 (+3.5, 1.423%)|282 → 305||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitBlame/2000lines|6 → 6|53095651 → 56908713 (+3813062, 7.181%)|796913 → 797944 (+1031, 0.129%)|39.5 → 44.5 (+5, 12.658%)|58 → 56||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitGraph/5000|6 → 6|27137000 → 26527312.5 (-609687.5, -2.247%)|12878201.5 → 12673927.5 (-204274, -1.586%)|49614.5 → 49604.5 (-10, -0.02%)|49657 → 49670||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/ListDirectories/2000files|6 → 6|16417298.5 → 15572518 (-844780.5, -5.146%)|878204.5 → 877285.5 (-919, -0.105%)|4235.5 → 4232 (-3.5, -0.083%)|4246 → 4251||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/ReadFile/2000lines|6 → 6|265004.5 → 272616 (+7611.5, 2.872%)|95719.5 → 95747.5 (+28, 0.029%)|23 → 23 (0, 0%)|23 → 23||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ProjectTreeRows/20000|6 → 6|11272043 → 11992525 (+720482, 6.392%)|6143305 → 6363261 (+219956, 3.58%)|126 → 124 (-2, -1.587%)|130 → 135||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/MarkdownEditPlan|6 → 6|11138.5 → 13563 (+2424.5, 21.767%)|1662 → 1662 (0, 0%)|20 → 20 (0, 0%)|20 → 20||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/MarkdownOutline/500|6 → 6|3077413.5 → 4651539 (+1574125.5, 51.151%)|601857 → 600421.5 (-1435.5, -0.239%)|531 → 531 (0, 0%)|533 → 534||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/HoverDoc|6 → 6|295131 → 729339 (+434208, 147.124%)|93434 → 93504.5 (+70.5, 0.075%)|284 → 285 (+1, 0.352%)|285 → 286||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/MergeCompletions/4000|6 → 6|419409.5 → 620376 (+200966.5, 47.917%)|230855.5 → 228447.5 (-2408, -1.043%)|38 → 38 (0, 0%)|38 → 38||—|none → none|明显变慢；需复核|
|BenchmarkCoreToggleLineComment/100KiB|6 → 6|315838 → 419685 (+103847, 32.88%)|242601.5 → 242410 (-191.5, -0.079%)|15 → 15 (0, 0%)|15 → 15|MB/s: 324.255 → 244.035 (-80.22, -24.74%)|—|none → none|明显变慢；需复核|
|BenchmarkCoreToggleLineComment/1MiB|6 → 6|3332886 → 4258594.5 (+925708.5, 27.775%)|3113642.5 → 3189188.5 (+75546, 2.426%)|24 → 25.5 (+1.5, 6.25%)|25 → 28|MB/s: 314.625 → 246.24 (-68.385, -21.735%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/8MiB|6 → 6|28311346.5 → 33467351 (+5156004.5, 18.212%)|30136343.5 → 29122624 (-1013719.5, -3.364%)|32 → 30.5 (-1.5, -4.688%)|33 → 32|MB/s: 296.3 → 250.65 (-45.65, -15.407%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/text|6 → 6|3911361.5 → 5127401.5 (+1216040, 31.09%)|1930839 → 1929342.5 (-1496.5, -0.078%)|1547 → 1543 (-4, -0.259%)|1551 → 1545|MB/s: 67.035 → 51.135 (-15.9, -23.719%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|6 → 6|4586362 → 5888995.5 (+1302633.5, 28.402%)|2644908.5 → 2642278.5 (-2630, -0.099%)|1694.5 → 1683.5 (-11, -0.649%)|1696 → 1688|MB/s: 57.165 → 44.53 (-12.635, -22.103%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/text|6 → 6|3422772 → 4362351.5 (+939579.5, 27.451%)|2007530 → 2001012.5 (-6517.5, -0.325%)|249.5 → 245.5 (-4, -1.603%)|251 → 248|MB/s: 76.605 → 60.12 (-16.485, -21.519%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|6 → 6|3898955.5 → 5477799 (+1578843.5, 40.494%)|2677287 → 2671731 (-5556, -0.208%)|273 → 269.5 (-3.5, -1.282%)|274 → 272|MB/s: 67.245 → 47.885 (-19.36, -28.79%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/utf8/4096/text|6 → 6|4151997 → 5354265 (+1202268, 28.956%)|1936553.5 → 1935494 (-1059.5, -0.055%)|1527 → 1525.5 (-1.5, -0.098%)|1528 → 1530|MB/s: 63.15 → 48.995 (-14.155, -22.415%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|6 → 6|4715224 → 6246735.5 (+1531511.5, 32.48%)|2656056.5 → 2654322.5 (-1734, -0.065%)|1668.5 → 1665.5 (-3, -0.18%)|1672 → 1667|MB/s: 55.605 → 42.02 (-13.585, -24.431%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/utf8/32768/text|6 → 6|3699805 → 5049132.5 (+1349327.5, 36.47%)|2003906 → 2001460.5 (-2445.5, -0.122%)|248 → 246.5 (-1.5, -0.605%)|251 → 250|MB/s: 70.87 → 51.93 (-18.94, -26.725%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|6 → 6|4267999 → 6179951.5 (+1911952.5, 44.797%)|2672962 → 2666586 (-6376, -0.239%)|271.5 → 269.5 (-2, -0.737%)|274 → 272|MB/s: 61.435 → 42.45 (-18.985, -30.903%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|6 → 6|4950640.5 → 7384725.5 (+2434085, 49.167%)|2661576 → 2659388 (-2188, -0.082%)|1680.5 → 1672 (-8.5, -0.506%)|1686 → 1676|MB/s: 52.96 → 35.51 (-17.45, -32.949%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|6 → 6|4292869 → 6169829.5 (+1876960.5, 43.723%)|2676798.5 → 2676375.5 (-423, -0.016%)|271 → 270.5 (-0.5, -0.185%)|273 → 273|MB/s: 61.07 → 42.49 (-18.58, -30.424%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 → 6|5310661 → 8066349.5 (+2755688.5, 51.89%)|2702086.5 → 2701305 (-781.5, -0.029%)|1684 → 1680.5 (-3.5, -0.208%)|1689 → 1686|MB/s: 49.375 → 32.705 (-16.67, -33.762%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 → 6|4667414.5 → 6794768 (+2127353.5, 45.579%)|2664030.5 → 2671511.5 (+7481, 0.281%)|265.5 → 266.5 (+1, 0.377%)|272 → 270|MB/s: 56.18 → 38.615 (-17.565, -31.266%)|—|none → none|明显变慢；需复核|
|BenchmarkRankNamesMarketplace1000|6 → 6|2904528 → 3692659 (+788131, 27.135%)|379828 → 379896 (+68, 0.018%)|31 → 31 (0, 0%)|32 → 33||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/warm|6 → 6|16196440 → 21013545 (+4817105, 29.742%)|41188 → 41612 (+424, 1.029%)|138 → 141 (+3, 2.174%)|140 → 145||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/rebuild|6 → 6|30089165.5 → 33192803.5 (+3103638, 10.315%)|42711 → 43283.5 (+572.5, 1.34%)|156 → 161 (+5, 3.205%)|162 → 169||—|none → none|分配峰值增加；需复核|
|BenchmarkWorkspaceSearchIndex/warm|6 → 6|6238540.5 → 7161552.5 (+923012, 14.795%)|141350 → 141483 (+133, 0.094%)|349 → 350.5 (+1.5, 0.43%)|350 → 354||—|none → none|分配峰值增加；需复核|
|BenchmarkWorkspaceSearchIndex/rebuild|6 → 6|49161091.5 → 60655541.5 (+11494450, 23.381%)|143284.5 → 144190 (+905.5, 0.632%)|375 → 385 (+10, 2.667%)|379 → 408||—|none → none|明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkTokenizeJava|6 → 6|779131.5 → 999582 (+220450.5, 28.294%)|11107 → 12656 (+1549, 13.946%)|129 → 147.5 (+18.5, 14.341%)|131 → 168|ns/line: 8032.5 → 10305 (+2272.5, 28.291%)|—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkHighlighterLine|6 → 6|19.88 → 28.74 (+8.86, 44.567%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterTypeLetter|6 → 6|258825 → 269841 (+11016, 4.256%)|5050 → 5062 (+12, 0.238%)|58 → 58 (0, 0%)|58 → 58||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterKeystroke|6 → 6|1618.5 → 2005.5 (+387, 23.911%)|1824 → 1824 (0, 0%)|6 → 6 (0, 0%)|6 → 6||—|none → none|明显变慢；需复核|
|BenchmarkSettingsInstalledIconReopen|6 → 6|695706.5 → 917155 (+221448.5, 31.831%)|2920483 → 2921738 (+1255, 0.043%)|128 → 128 (0, 0%)|128 → 128|icon-reads/op: 0 → 0 (0, n/a)|—|none → none|明显变慢；需复核|
|BenchmarkSettingsPagePaint/general|6 → 6|97474 → 104308.5 (+6834.5, 7.012%)|767.5 → 797.5 (+30, 3.909%)|6 → 6 (0, 0%)|6 → 6||—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/editor|6 → 6|129076.5 → 134927 (+5850.5, 4.533%)|1226 → 1264 (+38, 3.1%)|7 → 7 (0, 0%)|7 → 7||—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/fonts|6 → 6|165428 → 190262 (+24834, 15.012%)|10582.5 → 10714.5 (+132, 1.247%)|144 → 144 (0, 0%)|144 → 144||—|none → none|明显变慢；需复核|
|BenchmarkSettingsPagePaint/keymap|6 → 6|227055 → 291804 (+64749, 28.517%)|24293 → 24294 (+1, 0.004%)|234 → 234 (0, 0%)|234 → 234||—|none → none|明显变慢；需复核|
|BenchmarkSettingsPagePaint/plugins|6 → 6|241374 → 295584.5 (+54210.5, 22.459%)|48030.5 → 48041 (+10.5, 0.022%)|68 → 68 (0, 0%)|68 → 68||—|none → none|明显变慢；需复核|
|BenchmarkAIWindowPagePaint/sessions|6 → 6|808065 → 892545 (+84480, 10.455%)|523800 → 523800 (0, 0%)|6146 → 6146 (0, 0%)|6146 → 6146||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/library|6 → 6|215681 → 222539.5 (+6858.5, 3.18%)|5112 → 5112 (0, 0%)|48 → 48 (0, 0%)|48 → 48||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/usage|6 → 6|482581 → 525613 (+43032, 8.917%)|21016 → 21016 (0, 0%)|393 → 393 (0, 0%)|393 → 393||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/agents|6 → 6|225862 → 235880 (+10018, 4.435%)|27336 → 27336 (0, 0%)|121 → 121 (0, 0%)|121 → 121||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/providers|6 → 6|181755 → 186287 (+4532, 2.493%)|6500 → 6500 (0, 0%)|78 → 78 (0, 0%)|78 → 78||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/inside/2000rows|6 → 6|3170160.5 → 3413172.5 (+243012, 7.666%)|305133.5 → 305267.5 (+134, 0.044%)|860 → 860 (0, 0%)|861 → 862||—|none → none|分配峰值增加；需复核|
|BenchmarkPluginNativeView/Paint/inside/2000rows|6 → 6|101866 → 104822 (+2956, 2.902%)|20485.5 → 20488.5 (+3, 0.015%)|455 → 455 (0, 0%)|455 → 455||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|6 → 6|183192 → 202764.5 (+19572.5, 10.684%)|35426.5 → 36320 (+893.5, 2.522%)|813.5 → 834 (+20.5, 2.52%)|853 → 887||—|none → none|分配峰值增加；需复核|
|BenchmarkPluginNativeView/Key/inside/2000rows|6 → 6|164525.5 → 171678 (+7152.5, 4.347%)|260776 → 260772 (-4, -0.002%)|484 → 484 (0, 0%)|485 → 485||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/process/2000rows|6 → 6|15550317 → 16684636.5 (+1134319.5, 7.295%)|635334 → 635538 (+204, 0.032%)|1482 → 1482.5 (+0.5, 0.034%)|1492 → 1488||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/process/2000rows|6 → 6|116221 → 110950 (-5271, -4.535%)|22543.5 → 22543 (-0.5, -0.002%)|460 → 460 (0, 0%)|460 → 460||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/process/2000rows|6 → 6|295113 → 268631.5 (-26481.5, -8.973%)|60990.5 → 59721 (-1269.5, -2.081%)|1017.5 → 991.5 (-26, -2.555%)|1036 → 1008||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Key/process/2000rows|6 → 6|405344.5 → 652361 (+247016.5, 60.94%)|295586.5 → 295609.5 (+23, 0.008%)|935 → 935 (0, 0%)|935 → 935||—|none → none|明显变慢；需复核|

### terminal (30)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWritePlainText|6 → 6|185568 → 212397 (+26829, 14.458%)|969.5 → 1207.5 (+238, 24.549%)|7 → 9 (+2, 28.571%)|7 → 10|cpu-MB/s: 549.8 → 481.35 (-68.45, -12.45%); cpu-ns/op: 185521.5 → 211976 (+26454.5, 14.26%)|—|none → none|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteColoredText|6 → 6|552805 → 675314.5 (+122509.5, 22.161%)|2659 → 3330.5 (+671.5, 25.254%)|22 → 28 (+6, 27.273%)|26 → 36|cpu-MB/s: 216.95 → 178.25 (-38.7, -17.838%); cpu-ns/op: 553215 → 673412.5 (+120197.5, 21.727%)|—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteCJKText|6 → 6|792421.5 → 1007578 (+215156.5, 27.152%)|4407.5 → 5544 (+1136.5, 25.786%)|33 → 41.5 (+8.5, 25.758%)|33 → 45|cpu-MB/s: 248.35 → 196.6 (-51.75, -20.838%); cpu-ns/op: 793303.5 → 1002270 (+208966.5, 26.341%)|—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteScrollback|6 → 6|1163866.5 → 1580138 (+416271.5, 35.766%)|3658 → 4929 (+1271, 34.746%)|77.5 → 104.5 (+27, 34.839%)|87 → 114|cpu-MB/s: 110.65 → 83.4 (-27.25, -24.627%); cpu-ns/op: 1165089.5 → 1545555 (+380465.5, 32.655%)|—|none → none|FAIL 分配次数大幅回归；明显变慢；B/op, allocs/op 增长；分配峰值增加|
|BenchmarkWriteScrollbackWide|6 → 6|4508336 → 5446508.5 (+938172.5, 20.81%)|26214 → 33961.5 (+7747.5, 29.555%)|198 → 256.5 (+58.5, 29.545%)|208 → 294|cpu-MB/s: 536.1 → 444.75 (-91.35, -17.04%); cpu-ns/op: 4514191.5 → 5441408 (+927216.5, 20.54%)|—|none → none|FAIL 分配次数大幅回归；明显变慢；B/op, allocs/op 增长；分配峰值增加|
|BenchmarkWriteFullScreenRedraw|6 → 6|9477 → 10902.5 (+1425.5, 15.042%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 265.5 → 231.6 (-33.9, -12.768%); cpu-ns/op: 9469.5 → 10855.5 (+1386, 14.636%)|—|none → none|明显变慢；需复核|
|BenchmarkWriteFullScreenRedrawStamped|6 → 6|9333.5 → 10842.5 (+1509, 16.168%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 269.1 → 232.6 (-36.5, -13.564%); cpu-ns/op: 9341.5 → 10809.5 (+1468, 15.715%)|—|none → none|明显变慢；需复核|
|BenchmarkRow|6 → 6|514.8 → 628.4 (+113.6, 22.067%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|明显变慢；需复核|
|BenchmarkOSC52ClipboardWrite|6 → 6|101.75 → 121.6 (+19.85, 19.509%)|16 → 16 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/live|6 → 6|59.77 → 63.595 (+3.825, 6.4%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/scrolled|6 → 6|56.565 → 58.345 (+1.78, 3.147%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/1024|6 → 6|9073498 → 16388023 (+7314525, 80.614%)|8450405 → 8450412 (+7, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.375 → 1.315 (-1.06, -44.632%)|—|none → none|明显变慢；需复核|
|BenchmarkDecodeImage/png/2048|6 → 6|36122486.5 → 36112448 (-10038.5, -0.028%)|33622880 → 33622880 (0, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.285 → 2.285 (0, 0%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/1024|6 → 6|13169316 → 14171256.5 (+1001940.5, 7.608%)|5803040 → 5803045 (+5, 0%)|12 → 12 (0, 0%)|12 → 12|MB/s: 26.055 → 24.22 (-1.835, -7.043%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/2048|6 → 6|52436604.5 → 56584442.5 (+4147838, 7.91%)|23104560 → 23104560 (0, 0%)|13 → 13 (0, 0%)|13 → 13|MB/s: 26.145 → 24.23 (-1.915, -7.325%)|—|none → none|阈值内/可能波动|
|BenchmarkImagesUnused|6 → 6|1.795 → 1.825 (+0.03, 1.671%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkEncodeKittyKey|6 → 6|50.055 → 53.54 (+3.485, 6.962%)|32 → 32 (0, 0%)|3 → 3 (0, 0%)|3 → 3||—|none → none|阈值内/可能波动|
|BenchmarkLinksAtScrollback|6 → 6|75.785 → 72.57 (-3.215, -4.242%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollback|6 → 6|1920600.5 → 2135130.5 (+214530, 11.17%)|4480247 → 4480308.5 (+61.5, 0.001%)|5000 → 5000 (0, 0%)|5000 → 5000||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollbackOneMatch|6 → 6|1915154.5 → 3239164 (+1324009.5, 69.133%)|4480318 → 4480440 (+122, 0.003%)|5001 → 5001 (0, 0%)|5001 → 5001||—|none → none|明显变慢；需复核|
|BenchmarkLinksResultLimit|6 → 6|5347 → 6809.5 (+1462.5, 27.352%)|1024 → 1024 (0, 0%)|16 → 16 (0, 0%)|16 → 16||—|none → none|明显变慢；需复核|
|BenchmarkLinksOSC8Scrollback|6 → 6|815.1 → 767.5 (-47.6, -5.84%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkAppendMouse|6 → 6|15.875 → 17.59 (+1.715, 10.803%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkFillHistory|6 → 6|2595026 → 2390308.5 (-204717.5, -7.889%)|2660613.5 → 2660612 (-1.5, 0%)|20166 → 20166 (0, 0%)|20166 → 20166||—|none → none|阈值内/可能波动|
|BenchmarkResizeHistory|6 → 6|2301499.5 → 2275193 (-26306.5, -1.143%)|2652977 → 2651224 (-1753, -0.066%)|15300.5 → 15289.5 (-11, -0.072%)|15322 → 15425||—|none → none|分配峰值增加；需复核|
|BenchmarkSearchScrollback|6 → 6|1342510 → 1302590.5 (-39919.5, -2.973%)|277 → 277 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkSelectedText|6 → 6|13138 → 13178 (+40, 0.304%)|4864 → 4864 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/default|6 → 6|80.33 → 82.9 (+2.57, 3.199%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/custom|6 → 6|61.37 → 70.11 (+8.74, 14.241%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWidth|6 → 6|54.675 → 58.65 (+3.975, 7.27%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|


[基线版本及校验值](base-revision.json.txt) · [修订版及校验值](head-revision.json.txt) · [编辑器预算](editor-budgets.json.txt) · [工作台预算](workbench-budgets.json.txt)

### 同版本完整复测

[第二轮完整报告](second-performance.md)

### 交替复测数据

[repeat-results.json.txt](repeat-results.json.txt) · [repeat-base-editor.txt](repeat-base-editor.txt) · [repeat-base-encoding.txt](repeat-base-encoding.txt) · [repeat-base-modules.txt](repeat-base-modules.txt) · [repeat-base-special.txt](repeat-base-special.txt) · [repeat-base-terminal.txt](repeat-base-terminal.txt) · [repeat-base-workbench.txt](repeat-base-workbench.txt) · [repeat-fixed-iterations-base.txt](repeat-fixed-iterations-base.txt) · [repeat-fixed-iterations-head.txt](repeat-fixed-iterations-head.txt) · [repeat-fixed-iterations-summary.txt](repeat-fixed-iterations-summary.txt) · [repeat-fixed-project-base.txt](repeat-fixed-project-base.txt) · [repeat-fixed-project-head.txt](repeat-fixed-project-head.txt) · [repeat-fixed-project-summary.txt](repeat-fixed-project-summary.txt) · [repeat-fixed-wb-base.txt](repeat-fixed-wb-base.txt) · [repeat-fixed-wb-head.txt](repeat-fixed-wb-head.txt) · [repeat-fixed-wb-summary.txt](repeat-fixed-wb-summary.txt) · [repeat-head-editor.txt](repeat-head-editor.txt) · [repeat-head-encoding.txt](repeat-head-encoding.txt) · [repeat-head-modules.txt](repeat-head-modules.txt) · [repeat-head-special.txt](repeat-head-special.txt) · [repeat-head-terminal.txt](repeat-head-terminal.txt) · [repeat-head-workbench.txt](repeat-head-workbench.txt) · [repeat-order.txt](repeat-order.txt) · [repeat-tally.txt](repeat-tally.txt)

[复查说明](repeat-review.md)
