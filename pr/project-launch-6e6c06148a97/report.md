# 依赖性能对照

Head: `6e6c06148a9732d4619316001d79ede5623982b5` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@272c3e71bfbd5281c6c474302d6801b3de515a00` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · macOS-arm64-M4 / darwin/arm64 / Apple M4

全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。
内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。

base: [editor.txt](base/editor.txt) [workbench.txt](base/workbench.txt) [special.txt](base/special.txt) [encoding.txt](base/encoding.txt) [modules.txt](base/modules.txt) [agentManager.txt](base/agentManager.txt) [terminal.txt](base/terminal.txt) [checks.jsonl](base/checks.jsonl) [history-1.txt](base/history-1.txt) [history-2.txt](base/history-2.txt) [history-3.txt](base/history-3.txt) [history-4.txt](base/history-4.txt) [history-5.txt](base/history-5.txt) [history-6.txt](base/history-6.txt)
head: [editor.txt](head/editor.txt) [workbench.txt](head/workbench.txt) [special.txt](head/special.txt) [encoding.txt](head/encoding.txt) [modules.txt](head/modules.txt) [agentManager.txt](head/agentManager.txt) [terminal.txt](head/terminal.txt) [checks.jsonl](head/checks.jsonl) [history-1.txt](head/history-1.txt) [history-2.txt](head/history-2.txt) [history-3.txt](head/history-3.txt) [history-4.txt](head/history-4.txt) [history-5.txt](head/history-5.txt) [history-6.txt](head/history-6.txt)

[编辑器 compare](editor-compare.md) · [工作台 compare](workbench-compare.md)

- release: 未提供，未验证累计变化
- fixed: 未提供，未验证累计变化

**确定性失败 2，需复核 117**

- FAIL base: BenchmarkWorkbenchTreeScroll/wheel/1000rows
- FAIL base: BenchmarkWorkbenchTypeLayers/window/100KiB
- base: BenchmarkEditorViewPacedFrames/open-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewWrapSettle/10MiB 明显变慢；worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/100KiB worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/10MiB p99-ns, worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/resize-wrap/100KiB p99-ns, worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/resize-wrap/10MiB p99-ns, worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/100KiB p99-ns, worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/10MiB B/op, allocs/op, p99-ns, worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/jump/100KiB 明显变慢；B/op, p99-ns, worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/fold/100KiB worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/fold/10MiB worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchStartup/welcome 分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/1000files 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/20000files allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/20000rows allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/20000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/20000rows allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/1000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/20000files 明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/line/4000lines B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/0lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/4000lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputScroll/wheel/4000lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointBelow/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointBelow/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/window/10MiB 明显变慢；p95-ns 增长；需复核
- base: BenchmarkWorkbenchTypeLayers/workbench/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/console/100KiB p95-ns 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/console/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/10turns 分配峰值增加；需复核
- base: BenchmarkOpenProjectWithSyntheticBuildBackend 明显变慢；分配峰值增加；需复核
- base: BenchmarkProjectTreeResize1000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/5000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/10000 publish-ns/op 增长；需复核
- base: BenchmarkLargeDocumentWindow/wheel/10MiB p99-ns, worst-ns 增长；需复核
- base: BenchmarkLargeDocumentWindow/fling/10MiB p99-ns, worst-ns 增长；需复核
- base: BenchmarkMarkdownEditing/selection/5actions 明显变慢；需复核
- base: BenchmarkPluginProcessView/Paint/1000rows 明显变慢；需复核
- base: BenchmarkChromeEditorScroll/default 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkChromeEditorScroll/rebound 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/read/gbk/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/write/gbk/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkTableScroll 明显变慢；需复核
- base: BenchmarkTableKeyDown 明显变慢；需复核
- base: BenchmarkCoreCommand/GitStatus/2000files 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitDiff/2000lines 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitHistoryPage/100 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitReferences/100 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitBlame/2000lines 明显变慢；需复核
- base: BenchmarkCoreCommand/GitGraph/5000 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/ListDirectories/2000files 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/ReadFile/2000lines 明显变慢；需复核
- base: BenchmarkCoreCommand/ProjectTreeRows/20000 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/MarkdownEditPlan 明显变慢；需复核
- base: BenchmarkCoreCommand/MarkdownOutline/500 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/ClassifyNavigationTarget 明显变慢；需复核
- base: BenchmarkCoreCommand/HoverDoc 明显变慢；需复核
- base: BenchmarkCoreCommand/MergeCompletions/4000 明显变慢；需复核
- base: BenchmarkCoreToggleLineComment/100KiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/1MiB 明显变慢；需复核
- base: BenchmarkCoreToggleLineComment/8MiB 明显变慢；需复核
- base: BenchmarkOutputEncodingBridge/ascii/4096/text 明显变慢；分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/4096/bytes 明显变慢；分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/utf8/4096/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/utf8/32768/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/gbk/4096/bytes 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/warm 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/rebuild 明显变慢；需复核
- base: BenchmarkWorkspaceSearchIndex/rebuild 分配峰值增加；需复核
- base: BenchmarkTokenizeJava allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkHighlighterKeystroke 明显变慢；需复核
- base: BenchmarkSettingsInstalledIconReopen 明显变慢；需复核
- base: BenchmarkSettingsPagePaint/fonts 明显变慢；需复核
- base: BenchmarkSettingsPagePaint/keymap 明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkSettingsPagePaint/plugins 明显变慢；需复核
- base: BenchmarkPluginNativeView/Open/inside/2000rows 明显变慢；分配峰值增加；需复核
- base: BenchmarkPluginNativeView/Paint/inside/2000rows 明显变慢；需复核
- base: BenchmarkPluginNativeView/Scroll/inside/2000rows 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkPluginNativeView/Key/inside/2000rows 明显变慢；需复核
- base: BenchmarkPluginNativeView/Open/process/2000rows 明显变慢；分配峰值增加；需复核
- base: BenchmarkPluginNativeView/Paint/process/2000rows 明显变慢；需复核
- base: BenchmarkPluginNativeControls/Tree/inside 明显变慢；需复核
- base: BenchmarkAIWindowPagePaint/sessions 明显变慢；需复核
- base: BenchmarkAIWindowPagePaint/usage 明显变慢；需复核
- base: BenchmarkAIWindowPagePaint/providers 明显变慢；需复核
- base: BenchmarkWriteColoredText B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWriteCJKText 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWriteScrollback 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWriteScrollbackWide B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkDecodeImage/png/1024 明显变慢；需复核
- base: BenchmarkEncodeKittyKey 明显变慢；需复核
- base: BenchmarkLinksAtScrollback 明显变慢；需复核
- base: BenchmarkLinksScrollback 明显变慢；分配峰值增加；需复核
- base: BenchmarkLinksScrollbackOneMatch 明显变慢；需复核
- base: BenchmarkLinksOSC8Scrollback 明显变慢；需复核
- base: BenchmarkResizeHistory 明显变慢；分配峰值增加；需复核
- base: BenchmarkSelectedText 明显变慢；需复核

## base → head

`c7c36edd2b21ab6ca7903bf5719e7d7ff8d7ecdc` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@071597c429225f3bd34c4babaff03a6f17357c30` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · macOS-arm64-M4 / darwin/arm64 / Apple M4

查看历史 TestVcsFileHistoryLoadsPaginatesAndClears，独立测试进程峰值 RSS (B), 6 → 6：146038784 → 146366464 (+327680, 0.224%)

确定性测试均通过：TestWheelFollowsFrameTime, TestWheelStopsAtBounds, TestWheelMotionDoesNotAllocate, TestLogViewportPrefetchesAheadOfFastScroll, TestChromeTooltipSteadyPaint, TestFindDoesNotAllocateDuringPaint

### editor (189)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|6 → 6|9278.5 → 9613 (+334.5, 3.605%)|114234 → 114234 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 11039.395 → 10654.765 (-384.63, -3.484%)|ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBuild/go/10MiB|6 → 6|753545 → 706639 (-46906, -6.225%)|11315253 → 11315250 (-3, 0%)|5897 → 5897 (0, 0%)|5897 → 5897|MB/s: 13915.495 → 14839.045 (+923.55, 6.637%)|ns≤15828640|within → within|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/100KiB|6 → 6|209.95 → 210.75 (+0.8, 0.381%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/10MiB|6 → 6|296.7 → 289 (-7.7, -2.595%)|2976 → 2976 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/100KiB|6 → 6|277.05 → 278.6 (+1.55, 0.559%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/10MiB|6 → 6|356.85 → 390.45 (+33.6, 9.416%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/100KiB|6 → 6|25.605 → 26.16 (+0.555, 2.168%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/10MiB|6 → 6|51.265 → 52.33 (+1.065, 2.077%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|over; scale 2.00x vs 100KiB > 2x → over; scale 2.00x vs 100KiB > 2x|已有超预算|
|BenchmarkEditorRopeViewportLines/go/100KiB|6 → 6|26937 → 27217.5 (+280.5, 1.041%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeViewportLines/go/10MiB|6 → 6|41002 → 41612.5 (+610.5, 1.489%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/100KiB|6 → 6|3869 → 4053 (+184, 4.756%)|106496 → 106496 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 26473.67 → 25269.78 (-1203.89, -4.547%)|ns≤61200|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/10MiB|6 → 6|435543.5 → 425179.5 (-10364, -2.38%)|10493952 → 10493952 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 24076.05 → 24663.45 (+587.4, 2.44%)|ns≤5252880|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/100KiB|6 → 6|78859 → 78351.5 (-507.5, -0.644%)|18009 → 18006.5 (-2.5, -0.014%)|54 → 54 (0, 0%)|54 → 54||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/1MiB|6 → 6|78768 → 78137 (-631, -0.801%)|18449.5 → 18450 (+0.5, 0.003%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/100KiB|6 → 6|73639 → 73597 (-42, -0.057%)|17149.5 → 17154 (+4.5, 0.026%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/1MiB|6 → 6|74115.5 → 79294 (+5178.5, 6.987%)|17607.5 → 17609 (+1.5, 0.009%)|62 → 62 (0, 0%)|62 → 62||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|6 → 6|74170 → 73862.5 (-307.5, -0.415%)|11022 → 11021 (-1, -0.009%)|170 → 170 (0, 0%)|170 → 170||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/1MiB|6 → 6|74266.5 → 73896.5 (-370, -0.498%)|11450.5 → 11450 (-0.5, -0.004%)|174 → 174 (0, 0%)|174 → 174||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/100KiB|6 → 6|77618.5 → 76152 (-1466.5, -1.889%)|92323 → 92325 (+2, 0.002%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/10MiB|6 → 6|84162 → 83097 (-1065, -1.265%)|111606 → 111603.5 (-2.5, -0.002%)|84 → 84 (0, 0%)|84 → 84||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/100KiB|6 → 6|88632.5 → 89526 (+893.5, 1.008%)|111871.5 → 111874 (+2.5, 0.002%)|83 → 83 (0, 0%)|83 → 83||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|6 → 6|81981 → 81296.5 (-684.5, -0.835%)|95588 → 95588.5 (+0.5, 0.001%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|6 → 6|78872 → 78264 (-608, -0.771%)|110943.5 → 110942 (-1.5, -0.001%)|224 → 224 (0, 0%)|224 → 224||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/10MiB|6 → 6|70075 → 69022 (-1053, -1.503%)|101899.5 → 101899.5 (0, 0%)|166 → 166 (0, 0%)|166 → 166||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/100KiB|6 → 6|957.1 → 966.7 (+9.6, 1.003%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|6 → 6|1046 → 1047 (+1, 0.096%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|6 → 6|1003.5 → 1004.35 (+0.85, 0.085%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|6 → 6|956.15 → 974.05 (+17.9, 1.872%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|6 → 6|903.05 → 905.3 (+2.25, 0.249%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|6 → 6|893.55 → 901.6 (+8.05, 0.901%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|6 → 6|2478.5 → 2480.5 (+2, 0.081%)|2528.5 → 2529 (+0.5, 0.02%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|6 → 6|2633.5 → 2630 (-3.5, -0.133%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|6 → 6|2337.5 → 2414 (+76.5, 3.273%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|6 → 6|2412.5 → 2463 (+50.5, 2.093%)|2960 → 2961 (+1, 0.034%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|6 → 6|2352.5 → 2332 (-20.5, -0.871%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|6 → 6|3096 → 2492.5 (-603.5, -19.493%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|6 → 6|36884 → 35265 (-1619, -4.389%)|3089 → 3089 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|6 → 6|40879 → 40909.5 (+30.5, 0.075%)|3560 → 3560 (0, 0%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/100KiB|6 → 6|40107.5 → 40051.5 (-56, -0.14%)|3107 → 3107 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/10MiB|6 → 6|32250 → 32539 (+289, 0.896%)|3552 → 3552 (0, 0%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB|6 → 6|36995.5 → 37325 (+329.5, 0.891%)|4848 → 4848 (0, 0%)|114 → 114 (0, 0%)|114 → 114||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB|6 → 6|32440 → 32247.5 (-192.5, -0.593%)|4649 → 4649 (0, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/go/100KiB|6 → 6|1117944 → 1125304 (+7360, 0.658%)|122728 → 122728 (0, 0%)|599 → 599 (0, 0%)|599 → 599|MB/s: 91.62 → 91.02 (-0.6, -0.655%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/java/100KiB|6 → 6|1065279.5 → 1064464 (-815.5, -0.077%)|104712 → 104712 (0, 0%)|573 → 573 (0, 0%)|573 → 573|MB/s: 96.14 → 96.22 (+0.08, 0.083%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/markdown/100KiB|6 → 6|596386 → 601189.5 (+4803.5, 0.805%)|98859.5 → 98849 (-10.5, -0.011%)|1213 → 1213 (0, 0%)|1213 → 1213|MB/s: 171.87 → 170.5 (-1.37, -0.797%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/go|6 → 6|42862.5 → 43938.5 (+1076, 2.51%)|80203 → 80202 (-1, -0.001%)|92 → 92 (0, 0%)|92 → 92||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/java|6 → 6|45391 → 45462 (+71, 0.156%)|86365.5 → 86366 (+0.5, 0.001%)|93 → 93 (0, 0%)|93 → 93||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/markdown|6 → 6|43222.5 → 41512.5 (-1710, -3.956%)|76692.5 → 76691 (-1.5, -0.002%)|100 → 100 (0, 0%)|100 → 100||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/100KiB|6 → 6|39514.5 → 37484 (-2030.5, -5.139%)|36272 → 36272 (0, 0%)|157 → 157 (0, 0%)|157 → 157||ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/10MiB|6 → 6|5311848 → 5333926 (+22078, 0.416%)|3543920 → 3543920 (0, 0%)|13853 → 13853 (0, 0%)|13853 → 13853||ns≤15828640|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|6 → 6|81234 → 80925 (-309, -0.38%)|622976 → 622976 (0, 0%)|16 → 16 (0, 0%)|16 → 16||ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/idle|6 → 6|11048 → 11025.5 (-22.5, -0.204%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 42416.5 → 38583 (-3833.5, -9.038%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.234 → 0.234 (+0, 0%); worst-cpu-ns: 42416.5 → 34062.5 (-8354, -19.695%); worst-ns: 51687.5 → 41750 (-9937.5, -19.226%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/busy|6 → 6|14127 → 14167.5 (+40.5, 0.287%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 72458 → 68437.5 (-4020.5, -5.549%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.229 → 0.236 (+0.007, 3.19%); worst-cpu-ns: 49187.5 → 40958.5 (-8229, -16.73%); worst-ns: 193937.5 → 684625.5 (+490688, 253.013%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/100KiB|6 → 6|287066.5 → 292061.5 (+4995, 1.74%)|3280 → 3291 (+11, 0.335%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 373.5 → 373.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/10MiB|6 → 6|284375 → 282712 (-1663, -0.585%)|3968 → 3971 (+3, 0.076%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|6 → 6|287425.5 → 286597 (-828.5, -0.288%)|3279 → 3275 (-4, -0.122%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 372.5 → 372.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|6 → 6|296312 → 284552 (-11760, -3.969%)|4011.5 → 3976.5 (-35, -0.872%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/100KiB|6 → 6|13782 → 13756.5 (-25.5, -0.185%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|6 → 6|12825.5 → 12831.5 (+6, 0.047%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|6 → 6|243261438 → 242892208.5 (-369229.5, -0.152%)|1177024 → 1182288 (+5264, 0.447%)|3035 → 3038.5 (+3.5, 0.115%)|3045 → 3046|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2221008.5 → 1357505 (-863503.5, -38.879%); paint-max-ns: 988979 → 1070333.5 (+81354.5, 8.226%); wake-max-ns: 1966964 → 1016775 (-950189, -48.307%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/10MiB|6 → 6|243469082.5 → 242787021 (-682061.5, -0.28%)|3478816 → 3479104 (+288, 0.008%)|3731.5 → 3733.5 (+2, 0.054%)|3742 → 3737|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2184924.5 → 1299463.5 (-885461, -40.526%); paint-max-ns: 409583 → 489479 (+79896, 19.507%); wake-max-ns: 2008833.5 → 1022690 (-986143.5, -49.09%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|6 → 6|993805354 → 992986791.5 (-818562.5, -0.082%)|3539320 → 3540168 (+848, 0.024%)|10008.5 → 10021 (+12.5, 0.125%)|10023 → 10028|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2332734.5 → 1580386.5 (-752348, -32.252%); paint-max-ns: 547250 → 618104.5 (+70854.5, 12.947%); wake-max-ns: 2029025 → 1035927 (-993098, -48.945%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|6 → 6|993444375 → 992623312.5 (-821062.5, -0.083%)|2598560 → 2592352 (-6208, -0.239%)|1227 → 1224 (-3, -0.244%)|1235 → 1228|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2340360.5 → 1484665 (-855695.5, -36.563%); paint-max-ns: 589520.5 → 539396 (-50124.5, -8.503%); wake-max-ns: 2033540 → 1037594 (-995946, -48.976%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/100KiB|6 → 6|10414.5 → 10526.5 (+112, 1.075%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/10MiB|6 → 6|9156 → 9213 (+57, 0.623%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/100KiB|6 → 6|17898.5 → 18066 (+167.5, 0.936%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/10MiB|6 → 6|20190 → 19401.5 (-788.5, -3.905%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/100KiB|6 → 6|13819 → 13941.5 (+122.5, 0.886%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/10MiB|6 → 6|11040 → 11280 (+240, 2.174%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/100KiB|6 → 6|16725 → 17042.5 (+317.5, 1.898%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/10MiB|6 → 6|14708 → 15000 (+292, 1.985%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/100KiB|6 → 6|14862 → 15303.5 (+441.5, 2.971%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/10MiB|6 → 6|11092.5 → 11312.5 (+220, 1.983%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/100KiB|6 → 6|13678 → 13957.5 (+279.5, 2.043%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/10MiB|6 → 6|11239.5 → 11433 (+193.5, 1.722%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/100KiB|6 → 6|13776.5 → 13810.5 (+34, 0.247%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/10MiB|6 → 6|11225.5 → 11156 (-69.5, -0.619%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/100KiB|6 → 6|3936.5 → 3925 (-11.5, -0.292%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/10MiB|6 → 6|3971 → 3940.5 (-30.5, -0.768%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/100KiB|6 → 6|27454.5 → 27226.5 (-228, -0.83%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|6 → 6|31180 → 31067 (-113, -0.362%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/100KiB|6 → 6|17405.5 → 17376.5 (-29, -0.167%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|6 → 6|14451 → 14443.5 (-7.5, -0.052%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/100KiB|6 → 6|18400.5 → 18468.5 (+68, 0.37%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/10MiB|6 → 6|19469.5 → 19438 (-31.5, -0.162%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/100KiB|6 → 6|13883 → 13887.5 (+4.5, 0.032%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/10MiB|6 → 6|11222.5 → 11278 (+55.5, 0.495%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/100KiB|6 → 6|18997 → 19069.5 (+72.5, 0.382%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/10MiB|6 → 6|15651.5 → 15728.5 (+77, 0.492%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/100KiB|6 → 6|14482 → 14508 (+26, 0.18%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/10MiB|6 → 6|11545 → 11553 (+8, 0.069%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/100KiB|6 → 6|15629 → 15658 (+29, 0.186%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/10MiB|6 → 6|12862.5 → 12840 (-22.5, -0.175%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/100KiB|6 → 6|34766.5 → 34278.5 (-488, -1.404%)|2853 → 2856 (+3, 0.105%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/10MiB|6 → 6|29646.5 → 27820 (-1826.5, -6.161%)|3287 → 3274.5 (-12.5, -0.38%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/100KiB|6 → 6|6368.5 → 6270 (-98.5, -1.547%)|1889 → 1889 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/10MiB|6 → 6|6971.5 → 6891 (-80.5, -1.155%)|2342 → 2340.5 (-1.5, -0.064%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/100KiB|6 → 6|37390 → 37232 (-158, -0.423%)|2320 → 2327.5 (+7.5, 0.323%)|8 → 8 (0, 0%)|8 → 8||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/10MiB|6 → 6|44368 → 43977.5 (-390.5, -0.88%)|2947 → 2946.5 (-0.5, -0.017%)|13 → 13 (0, 0%)|13 → 13||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/100KiB|6 → 6|288506.5 → 284583 (-3923.5, -1.36%)|3223 → 3216 (-7, -0.217%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/10MiB|6 → 6|279379 → 277932 (-1447, -0.518%)|3906.5 → 3896.5 (-10, -0.256%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/100KiB|6 → 6|400918.5 → 396251.5 (-4667, -1.164%)|3675.5 → 3714.5 (+39, 1.061%)|20 → 20 (0, 0%)|20 → 20||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/10MiB|6 → 6|411976.5 → 408582.5 (-3394, -0.824%)|4680.5 → 4675 (-5.5, -0.118%)|31 → 31 (0, 0%)|31 → 31||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/100KiB|6 → 6|36466.5 → 36058.5 (-408, -1.119%)|2860.5 → 2858.5 (-2, -0.07%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/10MiB|6 → 6|31135.5 → 30447 (-688.5, -2.211%)|3297 → 3291.5 (-5.5, -0.167%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/100KiB|6 → 6|26887.5 → 26623 (-264.5, -0.984%)|2841.5 → 2841.5 (0, 0%)|7 → 7 (0, 0%)|7 → 7||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/10MiB|6 → 6|27482 → 27474.5 (-7.5, -0.027%)|3284 → 3285 (+1, 0.03%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/100KiB|6 → 6|28652 → 28504.5 (-147.5, -0.515%)|2829.5 → 2831.5 (+2, 0.071%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/10MiB|6 → 6|25789 → 25698.5 (-90.5, -0.351%)|3278 → 3277 (-1, -0.031%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/100KiB|6 → 6|34482 → 34416 (-66, -0.191%)|11 → 11 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/10MiB|6 → 6|27435 → 27405 (-30, -0.109%)|9 → 9 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/100KiB|6 → 6|14585 → 14634.5 (+49.5, 0.339%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/10MiB|6 → 6|13025 → 13041.5 (+16.5, 0.127%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/100KiB|6 → 6|14730.5 → 14711 (-19.5, -0.132%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/10MiB|6 → 6|14552 → 14307 (-245, -1.684%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/100KiB|6 → 6|14261 → 14045 (-216, -1.515%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/10MiB|6 → 6|11653 → 11478.5 (-174.5, -1.497%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/100KiB|6 → 6|18181 → 17931 (-250, -1.375%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/10MiB|6 → 6|19549 → 19290 (-259, -1.325%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|6 → 6|918299.5 → 896148 (-22151.5, -2.412%)|1144862.5 → 1144850 (-12.5, -0.001%)|666 → 666 (0, 0%)|666 → 666||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/10MiB|6 → 6|939167 → 925048.5 (-14118.5, -1.503%)|1150988 → 1150981.5 (-6.5, -0.001%)|727 → 727 (0, 0%)|727 → 727||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/100KiB|6 → 6|85819 → 83004 (-2815, -3.28%)|123612 → 123609.5 (-2.5, -0.002%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/10MiB|6 → 6|89462.5 → 83236 (-6226.5, -6.96%)|123485.5 → 123479.5 (-6, -0.005%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/100KiB|6 → 6|88648 → 84893.5 (-3754.5, -4.235%)|123601.5 → 123598 (-3.5, -0.003%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/10MiB|6 → 6|87819.5 → 85178.5 (-2641, -3.007%)|123471.5 → 123470 (-1.5, -0.001%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/100KiB|6 → 6|73022.5 → 70087.5 (-2935, -4.019%)|122495.5 → 122497.5 (+2, 0.002%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/10MiB|6 → 6|72910 → 70304.5 (-2605.5, -3.574%)|122369 → 122366 (-3, -0.002%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/100KiB|6 → 6|94590 → 89382.5 (-5207.5, -5.505%)|128163 → 128160 (-3, -0.002%)|521 → 521 (0, 0%)|521 → 521||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/10MiB|6 → 6|95232.5 → 89241 (-5991.5, -6.291%)|128033.5 → 128028 (-5.5, -0.004%)|520 → 520 (0, 0%)|520 → 520||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/100KiB|6 → 6|108860.5 → 101943 (-6917.5, -6.354%)|123142 → 123134 (-8, -0.006%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/10MiB|6 → 6|108750 → 102640 (-6110, -5.618%)|123137 → 123133 (-4, -0.003%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/mixed/100KiB|6 → 6|96208 → 92742 (-3466, -3.603%)|125392.5 → 125394 (+1.5, 0.001%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/mixed/10MiB|6 → 6|98201 → 92938 (-5263, -5.359%)|125393 → 125393.5 (+0.5, 0%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/100KiB|6 → 6|111122.5 → 108769.5 (-2353, -2.117%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 921.765 → 941.71 (+19.945, 2.164%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/10MiB|6 → 6|5143127.5 → 5039330.5 (-103797, -2.018%)|11504014.5 → 11503981 (-33.5, 0%)|5907 → 5907 (0, 0%)|5907 → 5907|MB/s: 2038.795 → 2080.84 (+42.045, 2.062%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/100KiB|6 → 6|104393 → 103126.5 (-1266.5, -1.213%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 981.1 → 993.175 (+12.075, 1.231%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/10MiB|6 → 6|4787301.5 → 4686551.5 (-100750, -2.105%)|11495463 → 11495462.5 (-0.5, 0%)|5904 → 5904 (0, 0%)|5904 → 5904|MB/s: 2190.34 → 2237.425 (+47.085, 2.15%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 → 6|125506.5 → 123476.5 (-2030, -1.617%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 816.225 → 829.64 (+13.415, 1.644%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/10MiB|6 → 6|12968863.5 → 12646038.5 (-322825, -2.489%)|11307904 → 11307898 (-6, 0%)|5836 → 5836 (0, 0%)|5836 → 5836|MB/s: 808.54 → 829.18 (+20.64, 2.553%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/100KiB|6 → 6|78674 → 76978 (-1696, -2.156%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1302.87 → 1331.58 (+28.71, 2.204%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/10MiB|6 → 6|3489923.5 → 3472193 (-17730.5, -0.508%)|11434477 → 11434457 (-20, 0%)|5993 → 5993 (0, 0%)|5993 → 5993|MB/s: 3004.595 → 3019.985 (+15.39, 0.512%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/100KiB|6 → 6|40643 → 39453 (-1190, -2.928%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 2520.96 → 2597.05 (+76.09, 3.018%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/10MiB|6 → 6|2375629.5 → 2283177 (-92452.5, -3.892%)|11380111.5 → 11380123 (+11.5, 0%)|6007 → 6007 (0, 0%)|6007 → 6007|MB/s: 4413.925 → 4592.655 (+178.73, 4.049%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/100KiB|6 → 6|67671.5 → 65070.5 (-2601, -3.844%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1513.925 → 1574.44 (+60.515, 3.997%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/10MiB|6 → 6|3620915.5 → 3435045.5 (-185870, -5.133%)|11402408.5 → 11402446.5 (+38, 0%)|6005 → 6005 (0, 0%)|6005 → 6005|MB/s: 2895.955 → 3052.61 (+156.655, 5.409%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/100KiB|6 → 6|60412.5 → 58705.5 (-1707, -2.826%)|256 → 255.5 (-0.5, -0.195%)|15 → 15 (0, 0%)|15 → 15||ns≤1153600|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/10MiB|6 → 6|17666 → 17408 (-258, -1.46%)|152 → 152 (0, 0%)|9 → 9 (0, 0%)|9 → 9||ns≤16728640|within → within|阈值内/可能波动|
|BenchmarkEditorViewMemory/go/100KiB|6 → 6|1400864 → 1382250 (-18614, -1.329%)|244831.5 → 244834.5 (+3, 0.001%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77872 → 77872 (0, 0%); retained/text-byte: 0.76 → 0.76 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/go/10MiB|6 → 6|6546595 → 6683769 (+137174, 2.095%)|11634468.5 → 11634467.5 (-1, 0%)|6460 → 6460 (0, 0%)|6460 → 6460|retained-B: 923136 → 923136 (0, 0%); retained/text-byte: 0.088 → 0.088 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/100KiB|6 → 6|1387051 → 1383826 (-3225, -0.233%)|243744 → 243747 (+3, 0.001%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77792 → 77792 (0, 0%); retained/text-byte: 0.759 → 0.759 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/10MiB|6 → 6|14169066.5 → 14162496.5 (-6570, -0.046%)|11437285 → 11437282 (-3, 0%)|6389 → 6389 (0, 0%)|6389 → 6389|retained-B: 727088 → 727088 (0, 0%); retained/text-byte: 0.069 → 0.069 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/100KiB|6 → 6|1383713.5 → 1329953 (-53760.5, -3.885%)|249502.5 → 249505 (+2.5, 0.001%)|630 → 630 (0, 0%)|630 → 630|retained-B: 80256 → 80256 (0, 0%); retained/text-byte: 0.783 → 0.783 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/10MiB|6 → 6|4947090.5 → 4991619 (+44528.5, 0.9%)|11569504 → 11569517.5 (+13.5, 0%)|6552 → 6552 (0, 0%)|6552 → 6552|retained-B: 855872 → 855928 (+56, 0.007%); retained/text-byte: 0.082 → 0.082 (+0, 0.006%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/100KiB|6 → 6|1382256.5 → 1369896 (-12360.5, -0.894%)|246720.5 → 246723.5 (+3, 0.001%)|626 → 626 (0, 0%)|626 → 626|retained-B: 78624 → 78624 (0, 0%); retained/text-byte: 0.767 → 0.767 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/10MiB|6 → 6|4973819.5 → 5367301.5 (+393482, 7.911%)|11534770 → 11534779.5 (+9.5, 0%)|6561 → 6561 (0, 0%)|6561 → 6561|retained-B: 822320 → 822320 (0, 0%); retained/text-byte: 0.078 → 0.078 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB|6 → 6|7573168 → 7557708.5 (-15459.5, -0.204%)|932206 → 932216 (+10, 0.001%)|2792 → 2792 (0, 0%)|2792 → 2792|edit-delta-B/doc: 188801 → 188801 (0, 0%); retained-B: 367602 → 367602 (0, 0%); retained/text-byte: 3.589 → 3.589 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB|6 → 6|69722340 → 71437340.5 (+1715000.5, 2.46%)|3670336 → 3670391.5 (+55.5, 0.002%)|2810 → 2810 (0, 0%)|2811 → 2811|edit-delta-B/doc: 1479032 → 1479032 (0, 0%); retained-B: 1683789 → 1683808 (+19, 0.001%); retained/text-byte: 16.44 → 16.44 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB|6 → 6|2585788 → 2873519 (+287731, 11.127%)|2896120 → 2896117 (-3, 0%)|1230 → 1230 (0, 0%)|1230 → 1230|edit-delta-B/doc: 920864.5 → 920863.5 (-1, 0%); retained-B: 997224 → 997227.5 (+3.5, 0%); retained/text-byte: 9.736 → 9.736 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB|6 → 6|4941501.5 → 5295381 (+353879.5, 7.161%)|5704550.5 → 5704563.5 (+13, 0%)|1263 → 1263 (0, 0%)|1263 → 1263|edit-delta-B/doc: 2235694 → 2235698 (+4, 0%); retained-B: 2369427.5 → 2369444 (+16.5, 0.001%); retained/text-byte: 23.13 → 23.13 (0, 0%)|retained-B≤2250752|over; retained-B 2.26 MiB > 2.15 MiB (+5%) → over; retained-B 2.26 MiB > 2.15 MiB (+5%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB|6 → 6|2400512.5 → 2518649 (+118136.5, 4.921%)|1584059 → 1584066.5 (+7.5, 0%)|953 → 953 (0, 0%)|953 → 953|edit-delta-B/doc: 353534 → 353537 (+3, 0.001%); retained-B: 534803.5 → 534745 (-58.5, -0.011%); retained/text-byte: 5.221 → 5.221 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB|6 → 6|4202359 → 4573501 (+371142, 8.832%)|4374862.5 → 4374887.5 (+25, 0.001%)|984 → 984 (0, 0%)|984 → 984|edit-delta-B/doc: 1662356.5 → 1662366.5 (+10, 0.001%); retained-B: 1900179 → 1900023.5 (-155.5, -0.008%); retained/text-byte: 18.55 → 18.55 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB|6 → 6|2317386 → 2585900 (+268514, 11.587%)|1576826.5 → 1576836.5 (+10, 0.001%)|936 → 936 (0, 0%)|936 → 936|edit-delta-B/doc: 463965 → 463971.5 (+6.5, 0.001%); retained-B: 540321.5 → 540333 (+11.5, 0.002%); retained/text-byte: 5.275 → 5.275 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB|6 → 6|4452252 → 4712429.5 (+260177.5, 5.844%)|4381212 → 4381223.5 (+11.5, 0%)|969 → 969 (0, 0%)|969 → 969|edit-delta-B/doc: 1777532.5 → 1777534.5 (+2, 0%); retained-B: 1911266 → 1911274.5 (+8.5, 0%); retained/text-byte: 18.66 → 18.66 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB|6 → 6|3455134.5 → 3779880 (+324745.5, 9.399%)|2723700 → 2723701.5 (+1.5, 0%)|2286 → 2286 (0, 0%)|2286 → 2286|after-close-B: 36.88 → 44.75 (+7.87, 21.339%); edit-delta-B/doc: 232871 → 232871 (0, 0%); retained-B: 381940 → 381943 (+3, 0.001%); retained/text-byte: 3.729 → 3.729 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB|6 → 6|5939279 → 6509526 (+570247, 9.601%)|11013833 → 11013837 (+4, 0%)|2349 → 2349 (0, 0%)|2349 → 2349|after-close-B: 55.89 → 71.23 (+15.34, 27.447%); edit-delta-B/doc: 1533351 → 1533351 (0, 0%); retained-B: 2597215.5 → 2597219 (+3.5, 0%); retained/text-byte: 25.36 → 25.36 (0, 0%)|retained-B≤2250752|over; retained-B 2.48 MiB > 2.15 MiB (+15%) → over; retained-B 2.48 MiB > 2.15 MiB (+15%)|已有超预算|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|6 → 6|13979099 → 14782215 (+803116, 5.745%)|12452800.5 → 12452828 (+27.5, 0%)|9714 → 9714 (0, 0%)|9714 → 9714|edit-delta-B/doc: 219997 → 220002 (+5, 0.002%); retained-B: 10960206 → 10938347.5 (-21858.5, -0.199%); retained/text-byte: 1.045 → 1.043 (-0.002, -0.191%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|6 → 6|74895743 → 76820187.5 (+1924444.5, 2.569%)|15190962 → 15190997 (+35, 0%)|9732 → 9732 (0, 0%)|9732 → 9733|edit-delta-B/doc: 1510856 → 1510856 (0, 0%); retained-B: 9487933 → 9487952 (+19, 0%); retained/text-byte: 0.905 → 0.905 (0, 0%)|retained-B≤17825792|within → within|分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|6 → 6|91121000 → 95051882 (+3930882, 4.314%)|270095317 → 270095325 (+8, 0%)|53683 → 53683 (0, 0%)|53683 → 53683|edit-delta-B/doc: 44646560 → 44646560 (0, 0%); retained-B: 45568197 → 45568197 (0, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|6 → 6|93868278 → 96014111 (+2145833, 2.286%)|272903754.5 → 272903735.5 (-19, 0%)|53716 → 53716 (0, 0%)|53716 → 53716|edit-delta-B/doc: 45961392 → 45961392 (0, 0%); retained-B: 46940354.5 → 46940370.5 (+16, 0%); retained/text-byte: 4.477 → 4.477 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|6 → 6|50004703.5 → 51073031 (+1068327.5, 2.136%)|140887877 → 140888028 (+151, 0%)|30112 → 30112 (0, 0%)|30112 → 30113|edit-delta-B/doc: 33491312 → 33491408 (+96, 0%); retained-B: 42545699 → 42283472 (-262227, -0.616%); retained/text-byte: 4.057 → 4.032 (-0.025, -0.616%)|retained-B≤17825792|over; retained-B 40.6 MiB > 17 MiB (+139%) → over; retained-B 40.3 MiB > 17 MiB (+137%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB|6 → 6|52208000 → 53042922 (+834922, 1.599%)|143678662 → 143678680 (+18, 0%)|30142.5 → 30143 (+0.5, 0.002%)|30143 → 30143|edit-delta-B/doc: 34800144 → 34800144 (0, 0%); retained-B: 43649582 → 43649582 (0, 0%); retained/text-byte: 4.163 → 4.163 (0, 0%)|retained-B≤17825792|over; retained-B 41.6 MiB > 17 MiB (+145%) → over; retained-B 41.6 MiB > 17 MiB (+145%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB|6 → 6|50844005 → 52316890.5 (+1472885.5, 2.897%)|140875802 → 140875812 (+10, 0%)|30087 → 30087 (0, 0%)|30087 → 30087|edit-delta-B/doc: 44644416 → 44644416 (0, 0%); retained-B: 45565824 → 45565824 (0, 0%); retained/text-byte: 4.345 → 4.345 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|6 → 6|53232270.5 → 54862312.5 (+1630042, 3.062%)|143680024 → 143680002 (-22, 0%)|30119.5 → 30119.5 (0, 0%)|30120 → 30120|edit-delta-B/doc: 45957888 → 45957888 (0, 0%); retained-B: 46936670 → 46936656 (-14, 0%); retained/text-byte: 4.476 → 4.476 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|6 → 6|82176805.5 → 89528910 (+7352104.5, 8.947%)|228762405 → 228764226.5 (+1821.5, 0.001%)|54787 → 54793.5 (+6.5, 0.012%)|54805 → 54805|after-close-B: 805.3 → 805.3 (0, 0%); edit-delta-B/doc: 22323525 → 22323525 (0, 0%); retained-B: 30242849.5 → 30242854 (+4.5, 0%); retained/text-byte: 2.884 → 2.884 (0, 0%)|retained-B≤17825792|over; retained-B 28.8 MiB > 17 MiB (+70%) → over; retained-B 28.8 MiB > 17 MiB (+70%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|6 → 6|85411410 → 90479570 (+5068160, 5.934%)|237053423.5 → 237053439.5 (+16, 0%)|54855.5 → 54856 (+0.5, 0.001%)|54857 → 54880|after-close-B: 805.3 → 768 (-37.3, -4.632%); edit-delta-B/doc: 23624005 → 23624005 (0, 0%); retained-B: 32458119 → 32458124.5 (+5.5, 0%); retained/text-byte: 3.095 → 3.095 (0, 0%)|retained-B≤17825792|over; retained-B 31 MiB > 17 MiB (+82%) → over; retained-B 31 MiB > 17 MiB (+82%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewReload/go/100KiB|6 → 6|143.95 → 146.1 (+2.15, 1.494%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewReload/go/10MiB|6 → 6|178.05 → 182.8 (+4.75, 2.668%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|6 → 6|279336 → 303913.5 (+24577.5, 8.799%)|206743 → 206176.5 (-566.5, -0.274%)|633.5 → 633 (-0.5, -0.079%)|634 → 633|frames: 1 → 1 (0, 0%); gc-pause-max-ns: 202562.5 → 55333.5 (-147229, -72.683%); max-cpu-ns: 456500 → 488416.5 (+31916.5, 6.992%); mutex-wait-ns: 705032 → 857500 (+152468, 21.626%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 456500 → 488416.5 (+31916.5, 6.992%); worst-ns: 527250 → 579270.5 (+52020.5, 9.866%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/10MiB|6 → 6|7145166 → 8666447.5 (+1521281.5, 21.291%)|2632785.5 → 2633532.5 (+747, 0.028%)|2205 → 2206.5 (+1.5, 0.068%)|2210 → 2210|frames: 384.6 → 367.2 (-17.4, -4.524%); gc-pause-max-ns: 73084 → 103479 (+30395, 41.589%); max-cpu-ns: 195937 → 345396 (+149459, 76.279%); mutex-wait-ns: 178328 → 426492 (+248164, 139.162%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0.5 (+0.5, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 195478.5 → 34771 (-160707.5, -82.212%); worst-ns: 198416.5 → 2442333.5 (+2243917, 1130.912%)|—|none → none|明显变慢；worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|6 → 6|342061 → 351660.5 (+9599.5, 2.806%)|203519.5 → 202707 (-812.5, -0.399%)|627 → 627 (0, 0%)|627 → 628|p99-ns: 294396 → 349979 (+55583, 18.88%); worst-ns: 514834 → 606645.5 (+91811.5, 17.833%)|—|none → none|worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|6 → 6|2800421.5 → 2942663 (+142241.5, 5.079%)|285299.5 → 284870.5 (-429, -0.15%)|616 → 615.5 (-0.5, -0.081%)|617 → 617|p99-ns: 188146 → 289333.5 (+101187.5, 53.781%); worst-ns: 188146 → 289333.5 (+101187.5, 53.781%)|—|none → none|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|6 → 6|165313.5 → 169283.5 (+3970, 2.401%)|638 → 639 (+1, 0.157%)|30 → 30 (0, 0%)|30 → 30|p99-ns: 216062.5 → 269166.5 (+53104, 24.578%); worst-ns: 254708.5 → 653208 (+398499.5, 156.453%)|—|none → none|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|6 → 6|44919.5 → 42878 (-2041.5, -4.545%)|621 → 620 (-1, -0.161%)|30 → 29 (-1, -3.333%)|30 → 29|p99-ns: 52228.5 → 90187.5 (+37959, 72.679%); worst-ns: 61229 → 317000 (+255771, 417.729%)|—|none → none|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|6 → 6|46262.5 → 49286.5 (+3024, 6.537%)|5327.5 → 4657 (-670.5, -12.586%)|79 → 34.5 (-44.5, -56.329%)|80 → 45|p99-ns: 61125.5 → 143813 (+82687.5, 135.275%); worst-ns: 80125 → 663187.5 (+583062.5, 727.691%)|—|none → none|p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 → 6|44303.5 → 50529.5 (+6226, 14.053%)|7073 → 7438.5 (+365.5, 5.168%)|71 → 76 (+5, 7.042%)|73 → 76|p99-ns: 59812.5 → 190291.5 (+130479, 218.147%); worst-ns: 209979.5 → 1084521 (+874541.5, 416.489%)|—|none → none|B/op, allocs/op, p99-ns, worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump/100KiB|6 → 6|42301 → 68632 (+26331, 62.247%)|2096.5 → 2570.5 (+474, 22.609%)|15 → 14.5 (-0.5, -3.333%)|15 → 17|p99-ns: 52208 → 356062.5 (+303854.5, 582.008%); worst-ns: 66666 → 5147500 (+5080834, 7621.327%)|—|none → none|明显变慢；B/op, p99-ns, worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump/10MiB|6 → 6|33041 → 32330.5 (-710.5, -2.15%)|2803 → 2803.5 (+0.5, 0.018%)|14 → 13 (-1, -7.143%)|14 → 14|p99-ns: 42062.5 → 41875.5 (-187, -0.445%); worst-ns: 63604.5 → 73354.5 (+9750, 15.329%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/100KiB|6 → 6|39369 → 37256 (-2113, -5.367%)|4197.5 → 4032.5 (-165, -3.931%)|40 → 34.5 (-5.5, -13.75%)|40 → 38|p99-ns: 53291.5 → 55708.5 (+2417, 4.535%); worst-ns: 92250 → 153104 (+60854, 65.966%)|—|none → none|worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/fold/10MiB|6 → 6|29711 → 28848.5 (-862.5, -2.903%)|3830 → 3828.5 (-1.5, -0.039%)|30 → 30 (0, 0%)|30 → 31|p99-ns: 46917 → 46708.5 (-208.5, -0.444%); worst-ns: 86729.5 → 174791.5 (+88062, 101.536%)|—|none → none|worst-ns 增长；分配峰值增加；需复核|

### workbench (36)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWorkbenchStartup/welcome|6 → 6|6338583 → 5780897.5 (-557685.5, -8.798%)|2381313.5 → 2384365 (+3051.5, 0.128%)|1375.5 → 1392.5 (+17, 1.236%)|1481 → 1624||ns≤50000000|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 → 6|6715454 → 8442383 (+1726929, 25.716%)|4584905.5 → 4844411.5 (+259506, 5.66%)|1369.5 → 1493 (+123.5, 9.018%)|1493 → 1793||ns≤10000000; scale≤1.5|within → within|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 → 6|7201427 → 7779764 (+578337, 8.031%)|4608933.5 → 4812714 (+203780.5, 4.421%)|1407.5 → 1434.5 (+27, 1.918%)|1431 → 1470||ns≤10000000; scale≤1.5|within → within|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|6 → 6|1375808.5 → 1425792.5 (+49984, 3.633%)|146108.5 → 146463 (+354.5, 0.243%)|685.5 → 687 (+1.5, 0.219%)|687 → 690||ns≤16600000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|6 → 6|1409159.5 → 1540430.5 (+131271, 9.316%)|230308.5 → 237317 (+7008.5, 3.043%)|1030.5 → 1061 (+30.5, 2.96%)|1037 → 1228||ns≤16600000; scale≤1.5|within → within|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 → 6|1556650.5 → 1665162 (+108511.5, 6.971%)|124341.5 → 123364.5 (-977, -0.786%)|750.5 → 741.5 (-9, -1.199%)|775 → 912||ns≤2000000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 → 6|1553652 → 1608826 (+55174, 3.551%)|216671 → 221138.5 (+4467.5, 2.062%)|1124 → 1147.5 (+23.5, 2.091%)|1199 → 1486||ns≤2000000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 → 6|278897.5 → 294523.5 (+15626, 5.603%)|13355 → 17151.5 (+3796.5, 28.428%)|87 → 109 (+22, 25.287%)|110 → 110||ns≤1000000; B≤65536; scale≤1.5|within → within|FAIL 分配次数大幅回归；B/op, allocs/op 增长|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 → 6|280600.5 → 285537.5 (+4937, 1.759%)|29774 → 30384 (+610, 2.049%)|154 → 156.5 (+2.5, 1.623%)|157 → 178||ns≤1000000; B≤65536; scale≤1.5|within → within|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/1000files|6 → 6|9545882.5 → 9503199 (-42683.5, -0.447%)|36755 → 37149 (+394, 1.072%)|323.5 → 325 (+1.5, 0.464%)|504 → 397||ns≤50000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/1000files|6 → 6|15907890 → 17396936 (+1489046, 9.36%)|43206.5 → 43221.5 (+15, 0.035%)|391 → 387.5 (-3.5, -0.895%)|504 → 732||ns≤1000000000; scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/20000files|6 → 6|51264890.5 → 51451277 (+186386.5, 0.364%)|109640 → 110841.5 (+1201.5, 1.096%)|627 → 619.5 (-7.5, -1.196%)|649 → 635||ns≤50000000; scale≤4|over; time 51.3 ms > 50 ms (+3%); scale 5.37x vs 1000files > 4x → over; time 51.5 ms > 50 ms (+3%); scale 5.41x vs 1000files > 4x|已有超预算|
|BenchmarkWorkbenchSearch/cold/20000files|6 → 6|181588458 → 211049844 (+29461386, 16.224%)|112996 → 111508 (-1488, -1.317%)|633 → 616.5 (-16.5, -2.607%)|639 → 651||ns≤1000000000; scale≤25|within → within|明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|6 → 6|224677 → 236855.5 (+12178.5, 5.42%)|7937.5 → 6953.5 (-984, -12.397%)|109 → 110 (+1, 0.917%)|110 → 110|MB/s: 0.33 → 0.31 (-0.02, -6.061%)|ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/line/4000lines|6 → 6|240255 → 250782 (+10527, 4.382%)|9642 → 10179 (+537, 5.569%)|132.5 → 136 (+3.5, 2.642%)|135 → 136|MB/s: 0.31 → 0.295 (-0.015, -4.839%)|ns≤1000000; B≤65536; scale≤1.5|within → within|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 → 6|1992943 → 2095102 (+102159, 5.126%)|1086215.5 → 1075321 (-10894.5, -1.003%)|2902.5 → 2907 (+4.5, 0.155%)|2905 → 2910|MB/s: 32.91 → 31.305 (-1.605, -4.877%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|6 → 6|1962880.5 → 2090321 (+127440.5, 6.493%)|1097069.5 → 1096611.5 (-458, -0.042%)|2889.5 → 2894 (+4.5, 0.156%)|2891 → 2898|MB/s: 33.415 → 31.375 (-2.04, -6.105%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|6 → 6|230137 → 238034.5 (+7897.5, 3.432%)|7137.5 → 7223.5 (+86, 1.205%)|103 → 104 (+1, 0.971%)|103 → 104||ns≤1000000; B≤65536|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/100KiB|6 → 6|758175.5 → 779243 (+21067.5, 2.779%)|12179.5 → 12249.5 (+70, 0.575%)|158 → 159.5 (+1.5, 0.949%)|159 → 162||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/10MiB|6 → 6|758676 → 758564.5 (-111.5, -0.015%)|12084.5 → 12139 (+54.5, 0.451%)|151 → 148.5 (-2.5, -1.656%)|151 → 151||ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpoint/100KiB|6 → 6|779726 → 779228.5 (-497.5, -0.064%)|12264 → 12161.5 (-102.5, -0.836%)|163.5 → 162 (-1.5, -0.917%)|167 → 165||ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpoint/10MiB|6 → 6|741248.5 → 773461 (+32212.5, 4.346%)|12156.5 → 12179.5 (+23, 0.189%)|152 → 152 (0, 0%)|152 → 153||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|6 → 6|772974 → 816101 (+43127, 5.579%)|14736 → 14656.5 (-79.5, -0.539%)|190 → 191 (+1, 0.526%)|191 → 193||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|6 → 6|753322 → 785025 (+31703, 4.208%)|14797.5 → 14756.5 (-41, -0.277%)|180 → 180 (0, 0%)|180 → 200||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 → 6|773451.5 → 842333.5 (+68882, 8.906%)|14797 → 14853 (+56, 0.378%)|190 → 191.5 (+1.5, 0.789%)|190 → 221||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 → 6|754295 → 798889 (+44594, 5.912%)|14783 → 14749.5 (-33.5, -0.227%)|180 → 181 (+1, 0.556%)|180 → 181||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 → 6|75573.5 → 71935.5 (-3638, -4.814%)|3958.5 → 6485.5 (+2527, 63.837%)|28.5 → 55.5 (+27, 94.737%)|29 → 59|dispatch-ns/op: 3730.5 → 5172 (+1441.5, 38.641%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 26.2 → 25.405 (-0.795, -3.034%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 84583.5 → 89104.5 (+4521, 5.345%); paint-ns/op: 58557 → 52248.5 (-6308.5, -10.773%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 13049 → 14508.5 (+1459.5, 11.185%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|FAIL 分配次数大幅回归；B/op, allocs/op 增长；分配峰值增加|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 → 6|48815 → 56493 (+7678, 15.729%)|3896.5 → 3950 (+53.5, 1.373%)|23 → 23.5 (+0.5, 2.174%)|24 → 24|dispatch-ns/op: 4734.5 → 6453 (+1718.5, 36.297%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 24.14 → 23.375 (-0.765, -3.169%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 54979.5 → 72333 (+17353.5, 31.564%); paint-ns/op: 31144.5 → 35440.5 (+4296, 13.794%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 12827.5 → 14452.5 (+1625, 12.668%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|明显变慢；p95-ns 增长；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|6 → 6|755537 → 796841 (+41304, 5.467%)|12032.5 → 12059.5 (+27, 0.224%)|162 → 163.5 (+1.5, 0.926%)|164 → 165|dispatch-ns/op: 7745 → 9194 (+1449, 18.709%); hits/frame: 55 → 57 (+2, 3.636%); late-ns/op: 225800.5 → 241638.5 (+15838, 7.014%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 547187.5 → 593521 (+46333.5, 8.468%); paint-ns/op: 402909 → 419540 (+16631, 4.128%); paints/op: 1.011 → 1.014 (+0.003, 0.247%); publish-ns/op: 118185.5 → 126004.5 (+7819, 6.616%); rects/frame: 40 → 40 (0, 0%); texts/frame: 80 → 81 (+1, 1.25%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|6 → 6|742472 → 771142 (+28670, 3.861%)|12020 → 11996 (-24, -0.2%)|151 → 152 (+1, 0.662%)|152 → 152|dispatch-ns/op: 7897 → 8757.5 (+860.5, 10.897%); hits/frame: 55 → 57 (+2, 3.636%); late-ns/op: 224398.5 → 234757 (+10358.5, 4.616%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 535854.5 → 576437.5 (+40583, 7.574%); paint-ns/op: 393508.5 → 404168 (+10659.5, 2.709%); paints/op: 1.013 → 1.011 (-0.002, -0.148%); publish-ns/op: 117053.5 → 123239.5 (+6186, 5.285%); rects/frame: 40.5 → 40 (-0.5, -1.235%); texts/frame: 80 → 81 (+1, 1.25%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 → 6|766411 → 823783 (+57372, 7.486%)|21428 → 21445.5 (+17.5, 0.082%)|286 → 288.5 (+2.5, 0.874%)|286 → 291|dispatch-ns/op: 7003 → 9226.5 (+2223.5, 31.751%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 283426 → 306428.5 (+23002.5, 8.116%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 498896 → 578104 (+79208, 15.877%); paint-ns/op: 337194 → 359056 (+21862, 6.484%); paints/op: 1.008 → 1.01 (+0.002, 0.149%); publish-ns/op: 138465 → 149322 (+10857, 7.841%); rects/frame: 38.5 → 39.5 (+1, 2.597%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|p95-ns 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 → 6|755722.5 → 797860.5 (+42138, 5.576%)|20062.5 → 19895 (-167.5, -0.835%)|268 → 269 (+1, 0.373%)|275 → 278|dispatch-ns/op: 7222.5 → 8361.5 (+1139, 15.77%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 283801.5 → 300879 (+17077.5, 6.017%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 486938 → 552166 (+65228, 13.396%); paint-ns/op: 325735.5 → 340409 (+14673.5, 4.505%); paints/op: 1.003 → 1.006 (+0.003, 0.249%); publish-ns/op: 138657.5 → 146257.5 (+7600, 5.481%); rects/frame: 38 → 40 (+2, 5.263%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 → 6|784358.5 → 843212.5 (+58854, 7.503%)|24951.5 → 25076 (+124.5, 0.499%)|318 → 320.5 (+2.5, 0.786%)|319 → 324|dispatch-ns/op: 6866 → 8375.5 (+1509.5, 21.985%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 285141.5 → 307517 (+22375.5, 7.847%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 495958 → 543562 (+47604, 9.598%); paint-ns/op: 333665.5 → 353652 (+19986.5, 5.99%); paints/op: 1.008 → 1.007 (-0.002, -0.149%); publish-ns/op: 137886 → 147765 (+9879, 7.165%); rects/frame: 39 → 39 (0, 0%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 → 6|771839.5 → 832595 (+60755.5, 7.872%)|23577 → 23691 (+114, 0.484%)|299 → 302 (+3, 1.003%)|308 → 309|dispatch-ns/op: 6991 → 8810.5 (+1819.5, 26.026%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 284502 → 307919 (+23417, 8.231%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 482187 → 553791.5 (+71604.5, 14.85%); paint-ns/op: 323635.5 → 343432.5 (+19797, 6.117%); paints/op: 1.007 → 1.007 (0, 0%); publish-ns/op: 136784.5 → 147134.5 (+10350, 7.567%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/10turns|6 → 6|371998 → 391250 (+19252, 5.175%)|42923.5 → 42883 (-40.5, -0.094%)|231.5 → 232 (+0.5, 0.216%)|232 → 233||ns≤1000000; B≤131072; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/400turns|6 → 6|436641.5 → 459951 (+23309.5, 5.338%)|105288.5 → 105467 (+178.5, 0.17%)|465 → 465 (0, 0%)|466 → 466||ns≤1000000; B≤131072; scale≤1.5|within → within|阈值内/可能波动|

### special (34)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 → 6|7116552.5 → 8487648.5 (+1371096, 19.266%)|4990220 → 5127488.5 (+137268.5, 2.751%)|2871 → 2904.5 (+33.5, 1.167%)|3704 → 5114||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkProjectTreeFirstExpand500|6 → 6|5156034.5 → 5786737.5 (+630703, 12.232%)|17491162.5 → 15669855 (-1821307.5, -10.413%)|4037.5 → 3992.5 (-45, -1.115%)|4052 → 4000||—|none → none|阈值内/可能波动|
|BenchmarkProjectTreeResize1000|6 → 6|352223 → 368302 (+16079, 4.565%)|8959 → 9023.5 (+64.5, 0.72%)|79 → 79 (0, 0%)|79 → 80||—|none → none|分配峰值增加；需复核|
|BenchmarkGitPanels/CommitPaint/1000changes|6 → 6|263325.5 → 270592.5 (+7267, 2.76%)|7056 → 7056 (0, 0%)|131 → 131 (0, 0%)|131 → 131||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitScroll/1000changes|6 → 6|314540 → 318354.5 (+3814.5, 1.213%)|11172 → 11172 (0, 0%)|139 → 139 (0, 0%)|139 → 139||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffPaint/5000lines|6 → 6|421496.5 → 430783 (+9286.5, 2.203%)|7616 → 7616 (0, 0%)|155 → 155 (0, 0%)|155 → 155||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffScroll/5000lines|6 → 6|460680.5 → 476622 (+15941.5, 3.46%)|8112 → 8112 (0, 0%)|157 → 157 (0, 0%)|157 → 157||—|none → none|阈值内/可能波动|
|BenchmarkVcsChangeLists/Paint/1000changes|6 → 6|261479 → 269970.5 (+8491.5, 3.247%)|4432 → 4440 (+8, 0.181%)|79 → 79 (0, 0%)|79 → 79||—|none → none|阈值内/可能波动|
|BenchmarkVcsChangeLists/Scroll/1000changes|6 → 6|309836 → 321505.5 (+11669.5, 3.766%)|11689.5 → 11700 (+10.5, 0.09%)|91 → 91 (0, 0%)|91 → 91||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/1000|6 → 6|5369297.5 → 5464967 (+95669.5, 1.782%)|2515148 → 2512211 (-2937, -0.117%)|12063 → 12062.5 (-0.5, -0.004%)|12065 → 12065||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/1000|6 → 6|6022020.5 → 5728944 (-293076.5, -4.867%)|2890610 → 2868108.5 (-22501.5, -0.778%)|12255 → 12253 (-2, -0.016%)|12256 → 12254|publish-ns/op: 4716 → 3476.5 (-1239.5, -26.283%)|—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/5000|6 → 6|25821562 → 25893461 (+71899, 0.278%)|13656659 → 13657239 (+580, 0.004%)|55732.5 → 55733.5 (+1, 0.002%)|55742 → 55737||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/5000|6 → 6|26122266 → 26629731.5 (+507465.5, 1.943%)|14875539 → 15078623 (+203084, 1.365%)|55819.5 → 55823 (+3.5, 0.006%)|55826 → 55830|publish-ns/op: 5510 → 7065 (+1555, 28.221%)|—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/10000|6 → 6|51072302 → 53128927 (+2056625, 4.027%)|31280174 → 30448456 (-831718, -2.659%)|110366 → 110358.5 (-7.5, -0.007%)|110366 → 110366||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/10000|6 → 6|52435833 → 53554593.5 (+1118760.5, 2.134%)|32868870 → 33699796 (+830926, 2.528%)|110484 → 110489 (+5, 0.005%)|110492 → 110490|publish-ns/op: 6557 → 7609 (+1052, 16.044%)|—|none → none|publish-ns/op 增长；需复核|
|BenchmarkGitLogSteady/Rows10k/query=|6 → 6|23.875 → 24.31 (+0.435, 1.822%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=topic09|6 → 6|23.87 → 24.055 (+0.185, 0.775%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Selection10k|6 → 6|224.45 → 231.25 (+6.8, 3.03%)|272 → 272 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|6 → 6|330324 → 340964 (+10640, 3.221%)|5388 → 5103.5 (-284.5, -5.28%)|81.5 → 80 (-1.5, -1.84%)|83 → 83||—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/wheel/10MiB|6 → 6|476164 → 618203.5 (+142039.5, 29.83%)|5677.5 → 5462.5 (-215, -3.787%)|98 → 104 (+6, 6.122%)|119 → 114|p99-ns: 641500 → 1753729.5 (+1112229.5, 173.38%); worst-ns: 870520.5 → 4038812 (+3168291.5, 363.954%)|—|none → none|p99-ns, worst-ns 增长；需复核|
|BenchmarkLargeDocumentWindow/fling/10MiB|6 → 6|1056898 → 1149871.5 (+92973.5, 8.797%)|11383 → 11410.5 (+27.5, 0.242%)|171 → 171 (0, 0%)|171 → 171|p99-ns: 1845875.5 → 2145771 (+299895.5, 16.247%); worst-ns: 1978708.5 → 3048729.5 (+1070021, 54.077%)|—|none → none|p99-ns, worst-ns 增长；需复核|
|BenchmarkMarkdownEditing/selection/5actions|6 → 6|706102.5 → 854837 (+148734.5, 21.064%)|66531.5 → 65303.5 (-1228, -1.846%)|252 → 245 (-7, -2.778%)|253 → 245||—|none → none|明显变慢；需复核|
|BenchmarkMarkdownEditing/slashInput/6headings|6 → 6|739841 → 1016507.5 (+276666.5, 37.395%)|19810.5 → 19945.5 (+135, 0.681%)|277 → 276 (-1, -0.361%)|277 → 277||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashPaint/13items|6 → 6|259337 → 284192 (+24855, 9.584%)|2923.5 → 2933 (+9.5, 0.325%)|73 → 73 (0, 0%)|73 → 73||—|none → none|阈值内/可能波动|
|BenchmarkPluginProcessView/Paint/1000rows|6 → 6|174810.5 → 214502.5 (+39692, 22.706%)|2112 → 2120 (+8, 0.379%)|43 → 43 (0, 0%)|43 → 43||—|none → none|明显变慢；需复核|
|BenchmarkProjectPanels/Build/Paint/1000rows|— → 6|338260.5|13184|183|186||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Build/Scroll/1000rows|— → 6|493436.5|172040|199|199||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Paint/1000rows|— → 6|312617.5|27304|56|60||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Scroll/1000rows|— → 6|457166|40476|60|60||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Paint/1000rows|— → 6|315893.5|2016|40|43||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Scroll/1000rows|— → 6|601627|53040|46|46||—|none|新增场景，无基线|
|BenchmarkChromeEditorScroll/default|6 → 6|453629.5 → 536112 (+82482.5, 18.183%)|6439 → 6857 (+418, 6.492%)|84 → 87 (+3, 3.571%)|89 → 100||—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkChromeEditorScroll/rebound|6 → 6|477919 → 722600.5 (+244681.5, 51.197%)|6613.5 → 8194.5 (+1581, 23.906%)|85.5 → 100 (+14.5, 16.959%)|91 → 126||—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkChromeTooltips|6 → 6|39.08 → 55.455 (+16.375, 41.901%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|

### encoding (9)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|6 → 6|174228895.5 → 237847166.5 (+63618271, 36.514%)|428297032 → 423396672 (-4900360, -1.144%)|40479.5 → 40438.5 (-41, -0.101%)|41447 → 40578|MB/s: 356.47 → 261.135 (-95.335, -26.744%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|6 → 6|177454834 → 265133166.5 (+87678332.5, 49.409%)|429995348 → 438395516 (+8400168, 1.954%)|47578.5 → 45248.5 (-2330, -4.897%)|47633 → 46828|MB/s: 350.05 → 238.315 (-111.735, -31.92%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|6 → 6|532188000 → 1221779583.5 (+689591583.5, 129.577%)|382779136 → 389962604 (+7183468, 1.877%)|1659.5 → 1648.5 (-11, -0.663%)|1751 → 1673|MB/s: 116.71 → 50.99 (-65.72, -56.311%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|6 → 6|176676479 → 538490521 (+361814042, 204.789%)|573670648 → 570870684 (-2799964, -0.488%)|41614 → 41654 (+40, 0.096%)|41719 → 42000|MB/s: 646.595 → 212.315 (-434.28, -67.164%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|6 → 6|182660916.5 → 202730937.5 (+20070021, 10.988%)|585274168 → 588461736 (+3187568, 0.545%)|49038.5 → 49323.5 (+285, 0.581%)|49106 → 49447|MB/s: 625.255 → 563.3 (-61.955, -9.909%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|6 → 6|176445416.5 → 210571895.5 (+34126479, 19.341%)|526397320 → 509800904 (-16596416, -3.153%)|1785 → 1735 (-50, -2.801%)|1857 → 1848|MB/s: 647.225 → 543.005 (-104.22, -16.103%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|6 → 6|51189042 → 57092979.5 (+5903937.5, 11.534%)|85076392 → 85076392 (0, 0%)|38736 → 38736 (0, 0%)|38739 → 38750|MB/s: 1311.005 → 1175.45 (-135.555, -10.34%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|6 → 6|62172188 → 68683146 (+6510958, 10.472%)|95172952 → 96352912 (+1179960, 1.24%)|45761 → 45969 (+208, 0.455%)|45816 → 46007|MB/s: 1079.44 → 977.275 (-102.165, -9.465%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|6 → 6|30594416.5 → 32125499.5 (+1531083, 5.004%)|6706560 → 7900944 (+1194384, 17.809%)|99 → 101.5 (+2.5, 2.525%)|102 → 118|MB/s: 2193.57 → 2088.96 (-104.61, -4.769%)|—|none → none|分配峰值增加；需复核|

### modules (63)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkDocBlockPaint|6 → 6|10810 → 12079.5 (+1269.5, 11.744%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDocBlockScroll|6 → 6|10839 → 11834 (+995, 9.18%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkTableScroll|6 → 6|211642 → 279582.5 (+67940.5, 32.102%)|8685.5 → 8833.5 (+148, 1.704%)|231 → 231 (0, 0%)|231 → 231||—|none → none|明显变慢；需复核|
|BenchmarkTableKeyDown|6 → 6|411553.5 → 515964.5 (+104411, 25.37%)|21597.5 → 21648.5 (+51, 0.236%)|610 → 608 (-2, -0.328%)|610 → 610||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/GitStatus/2000files|6 → 6|15934032 → 35007451.5 (+19073419.5, 119.702%)|106308.5 → 107258 (+949.5, 0.893%)|186.5 → 193.5 (+7, 3.753%)|214 → 247||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitDiff/2000lines|6 → 6|16240488 → 21983588.5 (+5743100.5, 35.363%)|2030755 → 2030379 (-376, -0.019%)|12801 → 12795 (-6, -0.047%)|12812 → 12848||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitHistoryPage/100|6 → 6|10584306 → 16392393 (+5808087, 54.875%)|119161 → 119310 (+149, 0.125%)|472 → 476 (+4, 0.847%)|480 → 490||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitCommitFiles|6 → 6|16955550 → 14251258.5 (-2704291.5, -15.949%)|2373.5 → 2121.5 (-252, -10.617%)|21.5 → 20 (-1.5, -6.977%)|27 → 24||—|none → none|耗时改善|
|BenchmarkCoreCommand/GitReferences/100|6 → 6|57087708 → 76167916.5 (+19080208.5, 33.423%)|71013 → 72052 (+1039, 1.463%)|246.5 → 248 (+1.5, 0.609%)|284 → 285||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitBlame/2000lines|6 → 6|52432822.5 → 63105089 (+10672266.5, 20.354%)|798454 → 798360 (-94, -0.012%)|42 → 39 (-3, -7.143%)|63 → 61||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/GitGraph/5000|6 → 6|24537961 → 30867916.5 (+6329955.5, 25.797%)|12926028.5 → 13259414.5 (+333386, 2.579%)|49609.5 → 49616 (+6.5, 0.013%)|49661 → 49673||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/ListDirectories/2000files|6 → 6|13250557.5 → 24449551 (+11198993.5, 84.517%)|878595 → 879429.5 (+834.5, 0.095%)|4234 → 4235.5 (+1.5, 0.035%)|4241 → 4264||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/ReadFile/2000lines|6 → 6|249766 → 371919.5 (+122153.5, 48.907%)|95821.5 → 95835.5 (+14, 0.015%)|23 → 23 (0, 0%)|23 → 23||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/ProjectTreeRows/20000|6 → 6|10056291.5 → 14293155 (+4236863.5, 42.131%)|6187202.5 → 5835392 (-351810.5, -5.686%)|121 → 116 (-5, -4.132%)|131 → 139||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/MarkdownEditPlan|6 → 6|10466 → 17030 (+6564, 62.717%)|1673.5 → 1673.5 (0, 0%)|20 → 20 (0, 0%)|20 → 20||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/MarkdownOutline/500|6 → 6|2741635.5 → 3901527.5 (+1159892, 42.307%)|602230 → 601197.5 (-1032.5, -0.171%)|531 → 531.5 (+0.5, 0.094%)|533 → 534||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/ClassifyNavigationTarget|6 → 6|8490 → 11131.5 (+2641.5, 31.113%)|1673 → 1674 (+1, 0.06%)|18 → 18 (0, 0%)|18 → 18||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/HoverDoc|6 → 6|275274 → 329031 (+53757, 19.529%)|93510.5 → 93521 (+10.5, 0.011%)|284 → 284 (0, 0%)|285 → 285||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/MergeCompletions/4000|6 → 6|393391 → 506064 (+112673, 28.641%)|229954 → 228690 (-1264, -0.55%)|37.5 → 37.5 (0, 0%)|38 → 38||—|none → none|明显变慢；需复核|
|BenchmarkCoreToggleLineComment/100KiB|6 → 6|287870 → 810582.5 (+522712.5, 181.579%)|247822.5 → 242296 (-5526.5, -2.23%)|15 → 15 (0, 0%)|15 → 16|MB/s: 355.795 → 127.26 (-228.535, -64.232%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/1MiB|6 → 6|2940384 → 4424734.5 (+1484350.5, 50.482%)|3551291.5 → 3018155.5 (-533136, -15.012%)|26.5 → 24 (-2.5, -9.434%)|30 → 29|MB/s: 356.62 → 237.07 (-119.55, -33.523%)|—|none → none|明显变慢；需复核|
|BenchmarkCoreToggleLineComment/8MiB|6 → 6|25400049.5 → 35041274.5 (+9641225, 37.958%)|28956835 → 25525127.5 (-3431707.5, -11.851%)|31 → 27 (-4, -12.903%)|35 → 32|MB/s: 330.265 → 239.43 (-90.835, -27.504%)|—|none → none|明显变慢；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/text|6 → 6|3427264.5 → 5612817.5 (+2185553, 63.77%)|1933905.5 → 1934132 (+226.5, 0.012%)|1548.5 → 1552 (+3.5, 0.226%)|1553 → 1557|MB/s: 76.505 → 46.715 (-29.79, -38.939%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|6 → 6|4084053.5 → 4816734.5 (+732681, 17.94%)|2647942.5 → 2650186 (+2243.5, 0.085%)|1690.5 → 1698 (+7.5, 0.444%)|1696 → 1707|MB/s: 64.2 → 54.445 (-9.755, -15.195%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/text|6 → 6|3125130.5 → 3076552.5 (-48578, -1.554%)|2012970 → 2011396.5 (-1573.5, -0.078%)|250.5 → 250 (-0.5, -0.2%)|256 → 252|MB/s: 83.9 → 85.225 (+1.325, 1.579%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|6 → 6|3579693 → 3619096 (+39403, 1.101%)|2691777.5 → 2685885 (-5892.5, -0.219%)|277.5 → 275 (-2.5, -0.901%)|281 → 280|MB/s: 73.245 → 72.445 (-0.8, -1.092%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/text|6 → 6|3776308.5 → 3808576.5 (+32268, 0.854%)|1938918.5 → 1939203.5 (+285, 0.015%)|1527.5 → 1528.5 (+1, 0.065%)|1536 → 1534|MB/s: 69.435 → 68.845 (-0.59, -0.85%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|6 → 6|4298464 → 4600652 (+302188, 7.03%)|2658168 → 2662207 (+4039, 0.152%)|1665.5 → 1675 (+9.5, 0.57%)|1670 → 1678|MB/s: 61 → 57.015 (-3.985, -6.533%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/utf8/32768/text|6 → 6|3419423 → 3548080.5 (+128657.5, 3.763%)|2011105 → 2009802 (-1303, -0.065%)|251.5 → 250 (-1.5, -0.596%)|253 → 252|MB/s: 76.68 → 73.9 (-2.78, -3.625%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|6 → 6|3830733 → 4103120 (+272387, 7.111%)|2691347.5 → 2697839.5 (+6492, 0.241%)|278 → 279.5 (+1.5, 0.54%)|279 → 281|MB/s: 68.445 → 63.905 (-4.54, -6.633%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|6 → 6|4287686 → 4743409.5 (+455723.5, 10.629%)|2662869 → 2667180 (+4311, 0.162%)|1670.5 → 1685 (+14.5, 0.868%)|1673 → 1689|MB/s: 61.14 → 55.27 (-5.87, -9.601%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|6 → 6|3841781 → 3877238 (+35457, 0.923%)|2692266 → 2688937.5 (-3328.5, -0.124%)|276 → 275 (-1, -0.362%)|280 → 278|MB/s: 68.24 → 67.615 (-0.625, -0.916%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 → 6|4636613.5 → 4758219.5 (+121606, 2.623%)|2703231.5 → 2704332.5 (+1101, 0.041%)|1679.5 → 1680 (+0.5, 0.03%)|1687 → 1689|MB/s: 56.555 → 55.105 (-1.45, -2.564%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 → 6|4163564 → 4326345.5 (+162781.5, 3.91%)|2685528 → 2684571 (-957, -0.036%)|274 → 272.5 (-1.5, -0.547%)|277 → 275|MB/s: 62.975 → 60.62 (-2.355, -3.74%)|—|none → none|阈值内/可能波动|
|BenchmarkRankNamesMarketplace1000|6 → 6|2665799.5 → 2720515 (+54715.5, 2.052%)|382228.5 → 377059.5 (-5169, -1.352%)|31.5 → 30.5 (-1, -3.175%)|33 → 31||—|none → none|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/warm|6 → 6|12748521 → 16539904 (+3791383, 29.74%)|41098.5 → 41638.5 (+540, 1.314%)|136.5 → 139.5 (+3, 2.198%)|140 → 142||—|none → none|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/rebuild|6 → 6|19377779 → 30199768.5 (+10821989.5, 55.847%)|42660 → 43047 (+387, 0.907%)|154.5 → 156 (+1.5, 0.971%)|164 → 164||—|none → none|明显变慢；需复核|
|BenchmarkWorkspaceSearchIndex/warm|6 → 6|5515516.5 → 5558486.5 (+42970, 0.779%)|141490 → 141335 (-155, -0.11%)|348.5 → 347 (-1.5, -0.43%)|351 → 350||—|none → none|阈值内/可能波动|
|BenchmarkWorkspaceSearchIndex/rebuild|6 → 6|41578229 → 43938783 (+2360554, 5.677%)|144195 → 144195 (0, 0%)|379 → 379 (0, 0%)|397 → 399||—|none → none|分配峰值增加；需复核|
|BenchmarkTokenizeJava|6 → 6|732153 → 764640.5 (+32487.5, 4.437%)|10597 → 10806.5 (+209.5, 1.977%)|125.5 → 127.5 (+2, 1.594%)|127 → 133|ns/line: 7548 → 7883 (+335, 4.438%)|—|none → none|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkHighlighterLine|6 → 6|19.125 → 19.695 (+0.57, 2.98%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterTypeLetter|6 → 6|247936 → 254666.5 (+6730.5, 2.715%)|5033 → 5041 (+8, 0.159%)|58 → 58 (0, 0%)|58 → 58||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterKeystroke|6 → 6|1266 → 1769 (+503, 39.731%)|1824 → 1824 (0, 0%)|6 → 6 (0, 0%)|6 → 6||—|none → none|明显变慢；需复核|
|BenchmarkSettingsInstalledIconReopen|6 → 6|594314 → 1017070.5 (+422756.5, 71.134%)|2919882 → 1409392.5 (-1510489.5, -51.731%)|128 → 124 (-4, -3.125%)|128 → 124|icon-reads/op: 0 → 0 (0, n/a)|—|none → none|明显变慢；需复核|
|BenchmarkSettingsPagePaint/general|6 → 6|86992 → 58937 (-28055, -32.25%)|749 → 472.5 (-276.5, -36.916%)|6 → 6 (0, 0%)|6 → 6||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/editor|6 → 6|116712.5 → 110758 (-5954.5, -5.102%)|1169 → 784 (-385, -32.934%)|7 → 7 (0, 0%)|7 → 7||—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/fonts|6 → 6|155970 → 236755 (+80785, 51.795%)|10534.5 → 10090 (-444.5, -4.219%)|144 → 144 (0, 0%)|144 → 144||—|none → none|明显变慢；需复核|
|BenchmarkSettingsPagePaint/keymap|6 → 6|213094 → 374127.5 (+161033.5, 75.569%)|24260 → 24406.5 (+146.5, 0.604%)|232 → 240 (+8, 3.448%)|232 → 241||—|none → none|明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkSettingsPagePaint/plugins|6 → 6|206284.5 → 336420 (+130135.5, 63.085%)|48025 → 48036 (+11, 0.023%)|68 → 68 (0, 0%)|68 → 68||—|none → none|明显变慢；需复核|
|BenchmarkProjectStructure/Paint/1000modules|— → 6|90291.5|344|6|6||—|none|新增场景，无基线|
|BenchmarkProjectStructure/Scroll/1000modules|— → 6|354794|13385|18|18||—|none|新增场景，无基线|
|BenchmarkPluginNativeView/Open/inside/2000rows|6 → 6|2668502.5 → 4220321 (+1551818.5, 58.153%)|305304.5 → 306133 (+828.5, 0.271%)|862.5 → 864 (+1.5, 0.174%)|865 → 869||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkPluginNativeView/Paint/inside/2000rows|6 → 6|85251 → 106700.5 (+21449.5, 25.16%)|20486.5 → 20489.5 (+3, 0.015%)|455 → 455 (0, 0%)|455 → 455||—|none → none|明显变慢；需复核|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|6 → 6|142744 → 210175 (+67431, 47.239%)|32438 → 37160.5 (+4722.5, 14.559%)|745.5 → 852.5 (+107, 14.353%)|754 → 1072||—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkPluginNativeView/Key/inside/2000rows|6 → 6|116639.5 → 338275 (+221635.5, 190.018%)|260867 → 260944 (+77, 0.03%)|484 → 484 (0, 0%)|485 → 485||—|none → none|明显变慢；需复核|
|BenchmarkPluginNativeView/Open/process/2000rows|6 → 6|10904743.5 → 24602997 (+13698253.5, 125.617%)|570354.5 → 572120.5 (+1766, 0.31%)|1505.5 → 1516 (+10.5, 0.697%)|1518 → 1538||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkPluginNativeView/Paint/process/2000rows|6 → 6|95781.5 → 219826 (+124044.5, 129.508%)|22547 → 22553.5 (+6.5, 0.029%)|460 → 460 (0, 0%)|460 → 460||—|none → none|明显变慢；需复核|
|BenchmarkPluginNativeView/Scroll/process/2000rows|6 → 6|253024 → 237017.5 (-16006.5, -6.326%)|61062.5 → 51424 (-9638.5, -15.785%)|1012.5 → 883 (-129.5, -12.79%)|1016 → 973||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Key/process/2000rows|6 → 6|306114 → 338103 (+31989, 10.45%)|295692 → 295695 (+3, 0.001%)|936 → 936 (0, 0%)|936 → 936||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Tree/inside|6 → 6|61720 → 75663.5 (+13943.5, 22.592%)|71627 → 71607 (-20, -0.028%)|169 → 169 (0, 0%)|169 → 169||—|none → none|明显变慢；需复核|
|BenchmarkPluginNativeControls/Tree/process|6 → 6|107125 → 111962.5 (+4837.5, 4.516%)|74195.5 → 74141.5 (-54, -0.073%)|184 → 183 (-1, -0.543%)|184 → 184||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Table/inside|6 → 6|72573 → 77099 (+4526, 6.236%)|93080 → 93085.5 (+5.5, 0.006%)|360 → 360 (0, 0%)|360 → 360||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Table/process|6 → 6|122451 → 127343 (+4892, 3.995%)|94937 → 94917 (-20, -0.021%)|342 → 341.5 (-0.5, -0.146%)|342 → 342||—|none → none|阈值内/可能波动|

### agentManager (5)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkAIWindowPagePaint/sessions|6 → 6|681267.5 → 808295.5 (+127028, 18.646%)|547097 → 547096 (-1, 0%)|6242 → 6242 (0, 0%)|6242 → 6242||—|none → none|明显变慢；需复核|
|BenchmarkAIWindowPagePaint/library|6 → 6|178440 → 203361 (+24921, 13.966%)|5112 → 5112 (0, 0%)|48 → 48 (0, 0%)|48 → 48||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/usage|6 → 6|367670.5 → 430036.5 (+62366, 16.962%)|21016 → 21016 (0, 0%)|393 → 393 (0, 0%)|393 → 393||—|none → none|明显变慢；需复核|
|BenchmarkAIWindowPagePaint/agents|6 → 6|179502 → 197663 (+18161, 10.117%)|27336 → 27336 (0, 0%)|121 → 121 (0, 0%)|121 → 121||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/providers|6 → 6|146370.5 → 178486 (+32115.5, 21.941%)|6500 → 6500 (0, 0%)|78 → 78 (0, 0%)|78 → 78||—|none → none|明显变慢；需复核|

### terminal (30)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWritePlainText|6 → 6|175112 → 188115.5 (+13003.5, 7.426%)|915 → 954.5 (+39.5, 4.317%)|7 → 7 (0, 0%)|8 → 7|cpu-MB/s: 582.2 → 544.6 (-37.6, -6.458%); cpu-ns/op: 175204 → 187395.5 (+12191.5, 6.958%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteColoredText|6 → 6|532173.5 → 611196.5 (+79023, 14.849%)|2583 → 3011.5 (+428.5, 16.589%)|22 → 25.5 (+3.5, 15.909%)|22 → 28|cpu-MB/s: 225.35 → 198.6 (-26.75, -11.87%); cpu-ns/op: 532495 → 604213.5 (+71718.5, 13.468%)|—|none → none|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteCJKText|6 → 6|758159.5 → 883808 (+125648.5, 16.573%)|4198.5 → 4906.5 (+708, 16.863%)|31 → 36.5 (+5.5, 17.742%)|31 → 39|cpu-MB/s: 259.7 → 228 (-31.7, -12.206%); cpu-ns/op: 758667 → 864002 (+105335, 13.884%)|—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteScrollback|6 → 6|1109490.5 → 1301818 (+192327.5, 17.335%)|3472 → 4011 (+539, 15.524%)|73.5 → 85 (+11.5, 15.646%)|75 → 95|cpu-MB/s: 116.05 → 101.85 (-14.2, -12.236%); cpu-ns/op: 1110548 → 1265663.5 (+155115.5, 13.967%)|—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteScrollbackWide|6 → 6|4183429 → 4705458.5 (+522029.5, 12.479%)|24563 → 26472 (+1909, 7.772%)|185 → 200 (+15, 8.108%)|192 → 227|cpu-MB/s: 577.55 → 530.7 (-46.85, -8.112%); cpu-ns/op: 4190120 → 4560146 (+370026, 8.831%)|—|none → none|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWriteFullScreenRedraw|6 → 6|8842 → 10026.5 (+1184.5, 13.396%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 284.1 → 255 (-29.1, -10.243%); cpu-ns/op: 8848.5 → 9859.5 (+1011, 11.426%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteFullScreenRedrawStamped|6 → 6|8789 → 10060 (+1271, 14.461%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 285.85 → 257.4 (-28.45, -9.953%); cpu-ns/op: 8795 → 9766 (+971, 11.04%)|—|none → none|阈值内/可能波动|
|BenchmarkRow|6 → 6|492.65 → 524.25 (+31.6, 6.414%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkOSC52ClipboardWrite|6 → 6|95.44 → 96.685 (+1.245, 1.304%)|16 → 16 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/live|6 → 6|55.75 → 50.405 (-5.345, -9.587%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/scrolled|6 → 6|53.14 → 53.395 (+0.255, 0.48%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/1024|6 → 6|8334342 → 10906124.5 (+2571782.5, 30.858%)|8450404 → 8450426 (+22, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.59 → 1.975 (-0.615, -23.745%)|—|none → none|明显变慢；需复核|
|BenchmarkDecodeImage/png/2048|6 → 6|33542548.5 → 34616035 (+1073486.5, 3.2%)|33622880 → 33622880 (0, 0%)|23 → 23 (0, 0%)|24 → 23|MB/s: 2.46 → 2.385 (-0.075, -3.049%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/1024|6 → 6|12214297.5 → 12673999 (+459701.5, 3.764%)|5803045 → 5803040 (-5, 0%)|12 → 12 (0, 0%)|12 → 12|MB/s: 28.1 → 27.075 (-1.025, -3.648%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/2048|6 → 6|47958383 → 50028156 (+2069773, 4.316%)|23104560 → 23104582 (+22, 0%)|13 → 13 (0, 0%)|13 → 13|MB/s: 28.585 → 27.4 (-1.185, -4.146%)|—|none → none|阈值内/可能波动|
|BenchmarkImagesUnused|6 → 6|1.668 → 1.994 (+0.325, 19.514%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkEncodeKittyKey|6 → 6|45.17 → 95.675 (+50.505, 111.811%)|32 → 32 (0, 0%)|3 → 3 (0, 0%)|3 → 3||—|none → none|明显变慢；需复核|
|BenchmarkLinksAtScrollback|6 → 6|73.71 → 157.7 (+83.99, 113.947%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|明显变慢；需复核|
|BenchmarkLinksScrollback|6 → 6|1466921 → 4982650 (+3515729, 239.667%)|4480229.5 → 4480651.5 (+422, 0.009%)|5000 → 5000 (0, 0%)|5000 → 5001||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkLinksScrollbackOneMatch|6 → 6|1491083 → 2660713 (+1169630, 78.442%)|4480290.5 → 4480409.5 (+119, 0.003%)|5001 → 5001 (0, 0%)|5001 → 5001||—|none → none|明显变慢；需复核|
|BenchmarkLinksResultLimit|6 → 6|5331.5 → 6037.5 (+706, 13.242%)|1024 → 1024 (0, 0%)|16 → 16 (0, 0%)|16 → 16||—|none → none|阈值内/可能波动|
|BenchmarkLinksOSC8Scrollback|6 → 6|729.6 → 936.45 (+206.85, 28.351%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|明显变慢；需复核|
|BenchmarkAppendMouse|6 → 6|15.58 → 17.01 (+1.43, 9.178%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkFillHistory|6 → 6|2625251 → 2904522.5 (+279271.5, 10.638%)|2660616 → 2660618 (+2, 0%)|20166 → 20166 (0, 0%)|20166 → 20166||—|none → none|阈值内/可能波动|
|BenchmarkResizeHistory|6 → 6|2092334.5 → 2920556.5 (+828222, 39.584%)|2649349.5 → 2660208 (+10858.5, 0.41%)|15278.5 → 15325.5 (+47, 0.308%)|15308 → 15636||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkSearchScrollback|6 → 6|1245306.5 → 1373628 (+128321.5, 10.304%)|277 → 278 (+1, 0.361%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkSelectedText|6 → 6|13303.5 → 15786 (+2482.5, 18.661%)|4864 → 4864 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|明显变慢；需复核|
|BenchmarkWordBounds/default|6 → 6|81.05 → 98.27 (+17.22, 21.246%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/custom|6 → 6|60.64 → 64.15 (+3.51, 5.788%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWidth|6 → 6|55.655 → 56.415 (+0.76, 1.366%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
