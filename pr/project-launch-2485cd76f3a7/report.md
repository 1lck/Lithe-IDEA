# 依赖性能对照

Head: `2485cd76f3a7d082d3c9e148d1ada9cfb8ab4113` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@272c3e71bfbd5281c6c474302d6801b3de515a00` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · macOS-arm64-M4 / darwin/arm64 / Apple M4

全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。
内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。

base: [editor.txt](base/editor.txt) [workbench.txt](base/workbench.txt) [special.txt](base/special.txt) [encoding.txt](base/encoding.txt) [modules.txt](base/modules.txt) [agentManager.txt](base/agentManager.txt) [terminal.txt](base/terminal.txt) [checks.jsonl](base/checks.jsonl) [history-1.txt](base/history-1.txt) [history-2.txt](base/history-2.txt) [history-3.txt](base/history-3.txt) [history-4.txt](base/history-4.txt) [history-5.txt](base/history-5.txt) [history-6.txt](base/history-6.txt)
head: [editor.txt](head/editor.txt) [workbench.txt](head/workbench.txt) [special.txt](head/special.txt) [encoding.txt](head/encoding.txt) [modules.txt](head/modules.txt) [agentManager.txt](head/agentManager.txt) [terminal.txt](head/terminal.txt) [checks.jsonl](head/checks.jsonl) [history-1.txt](head/history-1.txt) [history-2.txt](head/history-2.txt) [history-3.txt](head/history-3.txt) [history-4.txt](head/history-4.txt) [history-5.txt](head/history-5.txt) [history-6.txt](head/history-6.txt)

[编辑器 compare](editor-compare.md) · [工作台 compare](workbench-compare.md)

- release: 未提供，未验证累计变化
- fixed: 未提供，未验证累计变化

**确定性失败 1，需复核 107**

- FAIL base: BenchmarkEditorViewPaint/large-fold/100KiB
- base: BenchmarkEditorRopeBuild/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorRopeBuild/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorRopeTypePair/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxCandidates/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxCandidates/markdown/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportCold/java/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportCold/markdown/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportWarm/go/10MiB 新增超预算；明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportWarm/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportWarm/java/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportWarm/markdown/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxViewportWarm/markdown/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/java/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/markdown/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/markdown/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeCatchUp/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeCatchUp/go/10MiB 新增超预算；明显变慢；需复核
- base: BenchmarkEditorSyntaxFullPass/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxFirstUse/java 明显变慢；需复核
- base: BenchmarkEditorSyntaxSemanticBuild/longline/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewMinimapEdit/enter/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewMinimapEdit/enter/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewMinimapEdit/caret/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPacedFrames/open-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPaint/plain/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/plain/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/large-fold/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/minimap/10MiB 新增超预算；明显变慢；需复核
- base: BenchmarkEditorViewPaint/longline/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/longline-wrap/10MiB 新增超预算；需复核
- base: BenchmarkEditorViewPaint/cjk/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/mixed/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/selection/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/selection/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/markers/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/markers/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/gutter/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPaint/gutter/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewType/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewType/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPageMove/go/10MiB 新增超预算；明显变慢；需复核
- base: BenchmarkEditorViewScroll/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewScroll/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPaste/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewWrapSettle/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewWrapSettle/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/10MiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/100KiB allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkEditorViewWorstFrame/jump-wrap/10MiB allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkEditorViewWorstFrame/jump/100KiB allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/fold/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/1000rows 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/1000rows 明显变慢；需复核
- base: BenchmarkWorkbenchSearch/cold/20000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/4000lines 明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputScroll/wheel/4000lines allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/100KiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/100KiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/window/100KiB B/op, allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkWorkbenchTypeLayers/workbench/100KiB 新增超预算；明显变慢；B/op, allocs/op, publish-ns/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/workbench/10MiB 明显变慢；allocs/op, p95-ns 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/console/100KiB 新增超预算；B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/console/10MiB 新增超预算；明显变慢；allocs/op, p95-ns, publish-ns/op 增长；需复核
- base: BenchmarkWorkbenchTypeLayers/output/100KiB 新增超预算；明显变慢；B/op, allocs/op, p95-ns, publish-ns/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/10turns 分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/400turns 已有超预算；分配峰值增加；需复核
- base: BenchmarkOpenProjectWithSyntheticBuildBackend 明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Projection/1000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/5000 分配峰值增加；需复核
- base: BenchmarkGitLogSteady/Paint10kRefs50kCommits 分配峰值增加；需复核
- base: BenchmarkLargeDocumentWindow/wheel/10MiB B/op, allocs/op 增长；需复核；耗时改善
- base: BenchmarkLargeDocumentWindow/fling/10MiB allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkMarkdownEditing/slashInput/6headings 明显变慢；需复核
- base: BenchmarkMarkdownEditing/slashPaint/13items 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB allocs/op 增长；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkTableKeyDown 分配峰值增加；需复核；耗时改善
- base: BenchmarkCoreCommand/GitDiff/2000lines 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitHistoryPage/100 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitReferences/100 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/4096/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/text 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/utf8/32768/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/gbk/32768/bytes 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/rebuild allocs/op 增长；需复核
- base: BenchmarkSettingsPagePaint/keymap allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkPluginNativeView/Scroll/inside/2000rows 分配峰值增加；需复核
- base: BenchmarkPluginNativeControls/Table/process 分配峰值增加；需复核；耗时改善

## base → head

`f1300cb388ba8ab3d4d4fbd72951c0cc697e8fb8` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@071597c429225f3bd34c4babaff03a6f17357c30` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · macOS-arm64-M4 / darwin/arm64 / Apple M4

查看历史 TestVcsFileHistoryLoadsPaginatesAndClears，独立测试进程峰值 RSS (B), 6 → 6：145571840 → 146333696 (+761856, 0.523%)

确定性测试均通过：TestWheelFollowsFrameTime, TestWheelStopsAtBounds, TestWheelMotionDoesNotAllocate, TestLogViewportPrefetchesAheadOfFastScroll, TestChromeTooltipSteadyPaint, TestFindDoesNotAllocateDuringPaint

### editor (189)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|6 → 6|10245 → 12373.5 (+2128.5, 20.776%)|114234 → 114234 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 9997.9 → 8282.395 (-1715.505, -17.159%)|ns≤253600|within → within|明显变慢；需复核|
|BenchmarkEditorRopeBuild/go/10MiB|6 → 6|854897 → 1025544.5 (+170647.5, 19.961%)|11315252 → 11315253.5 (+1.5, 0%)|5897 → 5897 (0, 0%)|5897 → 5897|MB/s: 12266.92 → 10224.99 (-2041.93, -16.646%)|ns≤15828640|within → within|明显变慢；需复核|
|BenchmarkEditorRopeTypePair/go/100KiB|6 → 6|230.85 → 289.2 (+58.35, 25.276%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤2000; B≤8192; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorRopeTypePair/go/10MiB|6 → 6|336.45 → 372.75 (+36.3, 10.789%)|2976 → 2976 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/100KiB|6 → 6|291.85 → 311.9 (+20.05, 6.87%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/10MiB|6 → 6|364.95 → 410.75 (+45.8, 12.55%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/100KiB|6 → 6|26.72 → 28.235 (+1.515, 5.67%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/10MiB|6 → 6|56.11 → 57.32 (+1.21, 2.156%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|over; scale 2.10x vs 100KiB > 2x → over; scale 2.03x vs 100KiB > 2x|已有超预算|
|BenchmarkEditorRopeViewportLines/go/100KiB|6 → 6|28334.5 → 28966 (+631.5, 2.229%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeViewportLines/go/10MiB|6 → 6|42908.5 → 43839 (+930.5, 2.169%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/100KiB|6 → 6|4372.5 → 4850 (+477.5, 10.921%)|106496 → 106496 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 23426.49 → 21141.065 (-2285.425, -9.756%)|ns≤61200|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/10MiB|6 → 6|576344 → 607452.5 (+31108.5, 5.398%)|10493952 → 10493952 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 18193.835 → 17262.85 (-930.985, -5.117%)|ns≤5252880|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/100KiB|6 → 6|85761.5 → 89191.5 (+3430, 3.999%)|18007.5 → 18007 (-0.5, -0.003%)|54 → 54 (0, 0%)|54 → 54||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/1MiB|6 → 6|85274.5 → 88483.5 (+3209, 3.763%)|18451 → 18450.5 (-0.5, -0.003%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/100KiB|6 → 6|79672 → 104436 (+24764, 31.082%)|17161 → 17159.5 (-1.5, -0.009%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxCandidates/java/1MiB|6 → 6|80054.5 → 89118 (+9063.5, 11.322%)|17615 → 17620.5 (+5.5, 0.031%)|62 → 62 (0, 0%)|62 → 62||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|6 → 6|78331.5 → 94887 (+16555.5, 21.135%)|11022 → 11023.5 (+1.5, 0.014%)|170 → 170 (0, 0%)|170 → 170||ns≤10000000; B≤3145728|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxCandidates/markdown/1MiB|6 → 6|78207.5 → 84268.5 (+6061, 7.75%)|11451 → 11451.5 (+0.5, 0.004%)|174 → 174 (0, 0%)|174 → 174||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/100KiB|6 → 6|83499.5 → 92173 (+8673.5, 10.387%)|92332.5 → 92336 (+3.5, 0.004%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/10MiB|6 → 6|89320.5 → 97169 (+7848.5, 8.787%)|111605 → 111605 (0, 0%)|84 → 84 (0, 0%)|84 → 84||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/100KiB|6 → 6|95701.5 → 103307 (+7605.5, 7.947%)|111876.5 → 111876.5 (0, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|6 → 6|88098 → 188884.5 (+100786.5, 114.403%)|95588.5 → 95586.5 (-2, -0.002%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|6 → 6|84498 → 164245.5 (+79747.5, 94.378%)|110941.5 → 110941.5 (0, 0%)|224 → 224 (0, 0%)|224 → 224||ns≤8300000; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportCold/markdown/10MiB|6 → 6|75341 → 85312 (+9971, 13.234%)|101899 → 101900.5 (+1.5, 0.001%)|166 → 166 (0, 0%)|166 → 166||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/100KiB|6 → 6|1019.5 → 1104 (+84.5, 8.288%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|6 → 6|1094 → 1836.5 (+742.5, 67.87%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → over; scale 1.66x vs 100KiB > 1.5x|新增超预算；明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|6 → 6|1049.5 → 1564.5 (+515, 49.071%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|6 → 6|1004 → 1299 (+295, 29.382%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|6 → 6|944 → 1191.5 (+247.5, 26.218%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|6 → 6|951.25 → 1236.5 (+285.25, 29.987%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|6 → 6|2623 → 4363.5 (+1740.5, 66.355%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|6 → 6|2744.5 → 3772.5 (+1028, 37.457%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|6 → 6|2436 → 3137 (+701, 28.777%)|2528.5 → 2529 (+0.5, 0.02%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|6 → 6|2597.5 → 3205 (+607.5, 23.388%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|6 → 6|2462 → 3077.5 (+615.5, 25%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|6 → 6|2578.5 → 3285 (+706.5, 27.4%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|6 → 6|37302 → 60064.5 (+22762.5, 61.022%)|3089 → 3090 (+1, 0.032%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|6 → 6|46098.5 → 94421.5 (+48323, 104.826%)|3564.5 → 3574.5 (+10, 0.281%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → over; scale 1.57x vs 100KiB > 1.5x|新增超预算；明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/java/100KiB|6 → 6|44577.5 → 55550.5 (+10973, 24.616%)|3108.5 → 3113 (+4.5, 0.145%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/10MiB|6 → 6|36494 → 44834.5 (+8340.5, 22.854%)|3553.5 → 3557 (+3.5, 0.098%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB|6 → 6|44333.5 → 43683.5 (-650, -1.466%)|4848 → 4848 (0, 0%)|114 → 114 (0, 0%)|114 → 114||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB|6 → 6|41541.5 → 36885 (-4656.5, -11.209%)|4648.5 → 4648.5 (0, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/go/100KiB|6 → 6|1474295.5 → 1306437 (-167858.5, -11.386%)|122728 → 122728 (0, 0%)|599 → 599 (0, 0%)|599 → 599|MB/s: 69.72 → 78.4 (+8.68, 12.45%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/java/100KiB|6 → 6|1279612.5 → 1504139.5 (+224527, 17.546%)|104712 → 104712 (0, 0%)|573 → 573 (0, 0%)|573 → 573|MB/s: 80.075 → 68.105 (-11.97, -14.948%)|ns≤5120000|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxFullPass/markdown/100KiB|6 → 6|773075.5 → 695685.5 (-77390, -10.011%)|98842 → 98845 (+3, 0.003%)|1213 → 1213 (0, 0%)|1213 → 1213|MB/s: 132.625 → 147.35 (+14.725, 11.103%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/go|6 → 6|48919.5 → 52223 (+3303.5, 6.753%)|80207 → 80204.5 (-2.5, -0.003%)|92 → 92 (0, 0%)|92 → 92||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/java|6 → 6|51678 → 61231.5 (+9553.5, 18.487%)|86367 → 86365 (-2, -0.002%)|93 → 93 (0, 0%)|93 → 93||ns≤20000000|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxFirstUse/markdown|6 → 6|49802.5 → 55376 (+5573.5, 11.191%)|76694 → 76693.5 (-0.5, -0.001%)|100 → 100 (0, 0%)|100 → 100||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/100KiB|6 → 6|43246.5 → 43721.5 (+475, 1.098%)|36272 → 36272 (0, 0%)|157 → 157 (0, 0%)|157 → 157||ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/10MiB|6 → 6|5965425 → 5975393.5 (+9968.5, 0.167%)|3543920 → 3543920 (0, 0%)|13853 → 13853 (0, 0%)|13853 → 13853||ns≤15828640|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|6 → 6|93508 → 108774.5 (+15266.5, 16.326%)|622976 → 622976 (0, 0%)|16 → 16 (0, 0%)|16 → 16||ns≤253600|within → within|明显变慢；需复核|
|BenchmarkEditorViewFrameJitter/idle|6 → 6|12588.5 → 12944 (+355.5, 2.824%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 81020.5 → 82958 (+1937.5, 2.391%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.231 → 0.232 (+0.001, 0.519%); worst-cpu-ns: 51896 → 32833 (-19063, -36.733%); worst-ns: 409771 → 171813 (-237958, -58.071%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/busy|6 → 6|23981 → 16879 (-7102, -29.615%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 84792 → 69583 (-15209, -17.937%); mutex-wait-ns: 332 → 832 (+500, 150.602%); over-25ms: 0 → 0 (0, n/a); over-5ms: 1 → 0 (-1, -100%); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.245 → 0.232 (-0.013, -5.423%); worst-cpu-ns: 49979 → 44271 (-5708, -11.421%); worst-ns: 6547750 → 554146 (-5993604, -91.537%)|—|none → none|耗时改善|
|BenchmarkEditorViewMinimapEdit/type/100KiB|6 → 6|523123 → 331008.5 (-192114.5, -36.725%)|3461.5 → 3401 (-60.5, -1.748%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 373.5 → 373.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewMinimapEdit/type/10MiB|6 → 6|353240.5 → 392293 (+39052.5, 11.055%)|4015 → 3948.5 (-66.5, -1.656%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|6 → 6|382114 → 592411.5 (+210297.5, 55.035%)|3452 → 3449.5 (-2.5, -0.072%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 372.5 → 372.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|6 → 6|335493.5 → 823868.5 (+488375, 145.569%)|4041 → 4202.5 (+161.5, 3.997%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/caret/100KiB|6 → 6|15386 → 16513.5 (+1127.5, 7.328%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|6 → 6|14450 → 29238.5 (+14788.5, 102.343%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|6 → 6|243220041.5 → 242881312.5 (-338729, -0.139%)|1178360 → 1177304 (-1056, -0.09%)|3032 → 3031.5 (-0.5, -0.016%)|3044 → 3047|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2147007.5 → 2187836 (+40828.5, 1.902%); paint-max-ns: 446292 → 588104 (+141812, 31.776%); wake-max-ns: 2008257 → 2027671.5 (+19414.5, 0.967%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/10MiB|6 → 6|243524271.5 → 243353708 (-170563.5, -0.07%)|3476304 → 3474232 (-2072, -0.06%)|3732.5 → 3729 (-3.5, -0.094%)|3738 → 3733|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2343004 → 2660337 (+317333, 13.544%); paint-max-ns: 372125 → 412312.5 (+40187.5, 10.799%); wake-max-ns: 2022674 → 2521650 (+498976, 24.669%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|6 → 6|993437749.5 → 993402479 (-35270.5, -0.004%)|3541424 → 3546496 (+5072, 0.143%)|10013 → 9997 (-16, -0.16%)|10061 → 10066|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2697473 → 5413748 (+2716275, 100.697%); paint-max-ns: 393770.5 → 611416.5 (+217646, 55.272%); wake-max-ns: 2628077 → 5009936.5 (+2381859.5, 90.631%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|6 → 6|993158416 → 993413958.5 (+255542.5, 0.026%)|2602104 → 2602600 (+496, 0.019%)|1231.5 → 1232.5 (+1, 0.081%)|1251 → 1260|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 3761841 → 6931613 (+3169772, 84.261%); paint-max-ns: 331562.5 → 432791.5 (+101229, 30.531%); wake-max-ns: 3690695.5 → 6881092.5 (+3190397, 86.444%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPaint/plain/100KiB|6 → 6|11595 → 13709.5 (+2114.5, 18.236%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/plain/10MiB|6 → 6|10321.5 → 13668.5 (+3347, 32.427%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/large-fold/100KiB|6 → 6|26705 → 39642.5 (+12937.5, 48.446%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|FAIL 零分配回归|
|BenchmarkEditorViewPaint/large-fold/10MiB|6 → 6|21726.5 → 34251 (+12524.5, 57.646%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/go/100KiB|6 → 6|16311 → 19223.5 (+2912.5, 17.856%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/go/10MiB|6 → 6|16083 → 14119.5 (-1963.5, -12.209%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/100KiB|6 → 6|23726 → 20004.5 (-3721.5, -15.685%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/10MiB|6 → 6|23291 → 21958.5 (-1332.5, -5.721%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/100KiB|6 → 6|18246 → 17917 (-329, -1.803%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/10MiB|6 → 6|13516 → 13265 (-251, -1.857%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/100KiB|6 → 6|16061.5 → 16427 (+365.5, 2.276%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/10MiB|6 → 6|20538 → 13080.5 (-7457.5, -36.311%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/minimap/100KiB|6 → 6|23408 → 18790.5 (-4617.5, -19.726%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/10MiB|6 → 6|17191 → 33439.5 (+16248.5, 94.517%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → over; scale 1.78x vs 100KiB > 1.5x|新增超预算；明显变慢；需复核|
|BenchmarkEditorViewPaint/longline/100KiB|6 → 6|6677.5 → 9259 (+2581.5, 38.66%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/longline/10MiB|6 → 6|4997.5 → 4896.5 (-101, -2.021%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/100KiB|6 → 6|33371.5 → 33541 (+169.5, 0.508%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|6 → 6|46848.5 → 57291.5 (+10443, 22.291%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → over; scale 1.71x vs 100KiB > 1.5x|新增超预算；需复核|
|BenchmarkEditorViewPaint/cjk/100KiB|6 → 6|19905.5 → 22193.5 (+2288, 11.494%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|6 → 6|16425.5 → 19695.5 (+3270, 19.908%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/mixed/100KiB|6 → 6|21580 → 37687 (+16107, 74.639%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/mixed/10MiB|6 → 6|22962 → 31471.5 (+8509.5, 37.059%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/100KiB|6 → 6|16038 → 20775.5 (+4737.5, 29.539%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/selection/10MiB|6 → 6|12796 → 18012 (+5216, 40.763%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/markers/100KiB|6 → 6|22436.5 → 29726.5 (+7290, 32.492%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/markers/10MiB|6 → 6|18882 → 34445.5 (+15563.5, 82.425%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/colors/100KiB|6 → 6|27481 → 20735.5 (-6745.5, -24.546%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPaint/colors/10MiB|6 → 6|21362 → 20545.5 (-816.5, -3.822%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/100KiB|6 → 6|17665 → 37548.5 (+19883.5, 112.559%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaint/gutter/10MiB|6 → 6|14456.5 → 32519 (+18062.5, 124.944%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/go/100KiB|6 → 6|42911.5 → 99492.5 (+56581, 131.855%)|2856 → 2949 (+93, 3.256%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/go/10MiB|6 → 6|32487 → 49437.5 (+16950.5, 52.176%)|3286 → 3300.5 (+14.5, 0.441%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/longline/100KiB|6 → 6|7745.5 → 8488 (+742.5, 9.586%)|1896 → 1898 (+2, 0.105%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/10MiB|6 → 6|10950 → 8268.5 (-2681.5, -24.489%)|2360.5 → 2345.5 (-15, -0.635%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewType/longline-wrap/100KiB|6 → 6|56051 → 40455 (-15596, -27.825%)|2343 → 2330 (-13, -0.555%)|8 → 8 (0, 0%)|8 → 8||ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewType/longline-wrap/10MiB|6 → 6|62828 → 49303.5 (-13524.5, -21.526%)|2952 → 2936 (-16, -0.542%)|13 → 13 (0, 0%)|13 → 13||ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewType/minimap/100KiB|6 → 6|545132 → 313490 (-231642, -42.493%)|3331.5 → 3312 (-19.5, -0.585%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewType/minimap/10MiB|6 → 6|462324.5 → 510094 (+47769.5, 10.332%)|3950.5 → 3999.5 (+49, 1.24%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/100KiB|6 → 6|701152 → 768965.5 (+67813.5, 9.672%)|3865.5 → 3794 (-71.5, -1.85%)|20 → 20 (0, 0%)|20 → 20||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/10MiB|6 → 6|1044880.5 → 512413.5 (-532467, -50.96%)|4921.5 → 4838.5 (-83, -1.686%)|31 → 31 (0, 0%)|31 → 31||ns≤1000000; B≤65536; scale≤2|over; time 1.04 ms > 1 ms (+4%) → within|回到预算内；耗时改善|
|BenchmarkEditorViewType/colors/100KiB|6 → 6|52210 → 44460 (-7750, -14.844%)|2879 → 2874.5 (-4.5, -0.156%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/10MiB|6 → 6|40687 → 37451.5 (-3235.5, -7.952%)|3320 → 3308.5 (-11.5, -0.346%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/100KiB|6 → 6|36344.5 → 32412.5 (-3932, -10.819%)|2853 → 2855.5 (+2.5, 0.088%)|7 → 7 (0, 0%)|7 → 7||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/10MiB|6 → 6|37866 → 32365.5 (-5500.5, -14.526%)|3306 → 3294 (-12, -0.363%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/100KiB|6 → 6|39470 → 34690 (-4780, -12.11%)|2857 → 2844 (-13, -0.455%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/10MiB|6 → 6|32872.5 → 29085 (-3787.5, -11.522%)|3290 → 3279 (-11, -0.334%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/100KiB|6 → 6|41326.5 → 38980.5 (-2346, -5.677%)|12 → 12.5 (+0.5, 4.167%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/10MiB|6 → 6|35127.5 → 30392.5 (-4735, -13.479%)|10.5 → 10 (-0.5, -4.762%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/100KiB|6 → 6|28725.5 → 15742 (-12983.5, -45.199%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewCaretMove/go/10MiB|6 → 6|31933 → 14974 (-16959, -53.108%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPageMove/go/100KiB|6 → 6|28739.5 → 17990.5 (-10749, -37.401%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|耗时改善|
|BenchmarkEditorViewPageMove/go/10MiB|6 → 6|17197.5 → 30931.5 (+13734, 79.86%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → over; scale 1.72x vs 100KiB > 1.5x|新增超预算；明显变慢；需复核|
|BenchmarkEditorViewScroll/go/100KiB|6 → 6|18534 → 30614 (+12080, 65.178%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewScroll/go/10MiB|6 → 6|13401 → 18037.5 (+4636.5, 34.598%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewScroll/large-fold/100KiB|6 → 6|20600.5 → 22954 (+2353.5, 11.424%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/10MiB|6 → 6|22620 → 24062.5 (+1442.5, 6.377%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|6 → 6|1131986 → 1363382 (+231396, 20.442%)|1144960.5 → 1145062.5 (+102, 0.009%)|666 → 666 (0, 0%)|666 → 666||ns≤16000000; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewPaste/go/10MiB|6 → 6|1314477 → 1220611 (-93866, -7.141%)|1151157 → 1151086 (-71, -0.006%)|727 → 727 (0, 0%)|727 → 727||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/100KiB|6 → 6|172843 → 122913 (-49930, -28.887%)|123633 → 123625 (-8, -0.006%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/go/10MiB|6 → 6|114672 → 120738.5 (+6066.5, 5.29%)|123490 → 123494.5 (+4.5, 0.004%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/100KiB|6 → 6|127032 → 99899 (-27133, -21.359%)|123612.5 → 123607 (-5.5, -0.004%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/java/10MiB|6 → 6|166374.5 → 127950.5 (-38424, -23.095%)|123483.5 → 123479.5 (-4, -0.003%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/100KiB|6 → 6|119778 → 104252 (-15526, -12.962%)|122499.5 → 122500 (+0.5, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/10MiB|6 → 6|92833.5 → 101034 (+8200.5, 8.834%)|122371 → 122368 (-3, -0.002%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/100KiB|6 → 6|112598 → 124451.5 (+11853.5, 10.527%)|128172 → 128169 (-3, -0.002%)|521 → 521 (0, 0%)|521 → 521||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/10MiB|6 → 6|140420 → 121976.5 (-18443.5, -13.135%)|128046.5 → 128046 (-0.5, 0%)|520 → 520 (0, 0%)|520 → 520||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/100KiB|6 → 6|238073.5 → 266403 (+28329.5, 11.899%)|123163.5 → 123161.5 (-2, -0.002%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/10MiB|6 → 6|309576 → 152437.5 (-157138.5, -50.759%)|123172.5 → 123149 (-23.5, -0.019%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/mixed/100KiB|6 → 6|300509 → 117703.5 (-182805.5, -60.832%)|125450 → 125405.5 (-44.5, -0.035%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewOpen/mixed/10MiB|6 → 6|125676.5 → 105755.5 (-19921, -15.851%)|125410 → 125404 (-6, -0.005%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/go/100KiB|6 → 6|144978.5 → 121596.5 (-23382, -16.128%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 706.525 → 842.44 (+135.915, 19.237%)|ns≤1512000|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/go/10MiB|6 → 6|6560370 → 5912876 (-647494, -9.87%)|11503987.5 → 11504003.5 (+16, 0%)|5907 → 5907 (0, 0%)|5907 → 5907|MB/s: 1598.585 → 1774.93 (+176.345, 11.031%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/100KiB|6 → 6|200350 → 114663.5 (-85686.5, -42.768%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 515.06 → 893.235 (+378.175, 73.423%)|ns≤1512000|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/java/10MiB|6 → 6|7829347.5 → 5275951.5 (-2553396, -32.613%)|11495469 → 11495452.5 (-16.5, 0%)|5904 → 5904 (0, 0%)|5904 → 5904|MB/s: 1351.52 → 1987.475 (+635.955, 47.055%)|ns≤53428800|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 → 6|175502 → 132920.5 (-42581.5, -24.263%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 583.71 → 770.695 (+186.985, 32.034%)|ns≤1512000|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/json/10MiB|6 → 6|19268124.5 → 13976809 (-5291315.5, -27.461%)|11307905 → 11307906 (+1, 0%)|5836 → 5836 (0, 0%)|5836 → 5836|MB/s: 544.255 → 750.235 (+205.98, 37.846%)|ns≤53428800|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/markdown/100KiB|6 → 6|115013 → 84380 (-30633, -26.634%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 894.29 → 1214.77 (+320.48, 35.836%)|ns≤1512000|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/markdown/10MiB|6 → 6|4984159.5 → 3882401 (-1101758.5, -22.105%)|11434461.5 → 11434468 (+6.5, 0%)|5993 → 5993 (0, 0%)|5993 → 5993|MB/s: 2104.63 → 2701.065 (+596.435, 28.339%)|ns≤53428800|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/log/100KiB|6 → 6|69067.5 → 43747.5 (-25320, -36.66%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1486.49 → 2342.32 (+855.83, 57.574%)|ns≤1512000|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/log/10MiB|6 → 6|4794820.5 → 2687159.5 (-2107661, -43.957%)|11380106.5 → 11380111.5 (+5, 0%)|6007 → 6007 (0, 0%)|6007 → 6007|MB/s: 2190.485 → 3902.435 (+1711.95, 78.154%)|ns≤53428800|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/mixed/100KiB|6 → 6|138941.5 → 72360 (-66581.5, -47.921%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 737.775 → 1416.205 (+678.43, 91.956%)|ns≤1512000|within → within|耗时改善|
|BenchmarkEditorViewPrepareReload/mixed/10MiB|6 → 6|7577163 → 6970836.5 (-606326.5, -8.002%)|11402413 → 11402420.5 (+7.5, 0%)|6005 → 6005 (0, 0%)|6005 → 6005|MB/s: 1383.875 → 1506.71 (+122.835, 8.876%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/100KiB|6 → 6|109748 → 121714 (+11966, 10.903%)|256 → 256 (0, 0%)|15 → 15 (0, 0%)|15 → 15||ns≤1153600|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/10MiB|6 → 6|26721 → 19731 (-6990, -26.159%)|152 → 152 (0, 0%)|9 → 9 (0, 0%)|9 → 9||ns≤16728640|within → within|耗时改善|
|BenchmarkEditorViewMemory/go/100KiB|6 → 6|3972544 → 2100086 (-1872458, -47.135%)|244841 → 244829.5 (-11.5, -0.005%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77872 → 77872 (0, 0%); retained/text-byte: 0.76 → 0.76 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/go/10MiB|6 → 6|13979294 → 9355055.5 (-4624238.5, -33.079%)|11634610 → 11634488.5 (-121.5, -0.001%)|6460 → 6460 (0, 0%)|6461 → 6461|retained-B: 923248 → 923136 (-112, -0.012%); retained/text-byte: 0.088 → 0.088 (0, -0.011%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/100KiB|6 → 6|6430030 → 1955509.5 (-4474520.5, -69.588%)|243771.5 → 243751.5 (-20, -0.008%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77792 → 77792 (0, 0%); retained/text-byte: 0.759 → 0.759 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/10MiB|6 → 6|40834971.5 → 19371814.5 (-21463157, -52.561%)|11437423 → 11437322 (-101, -0.001%)|6389.5 → 6389 (-0.5, -0.008%)|6391 → 6389|retained-B: 727144 → 727088 (-56, -0.008%); retained/text-byte: 0.069 → 0.069 (0, -0.007%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/100KiB|6 → 6|7951323.5 → 2089128 (-5862195.5, -73.726%)|249564 → 249501 (-63, -0.025%)|630 → 630 (0, 0%)|631 → 630|retained-B: 80256 → 80256 (0, 0%); retained/text-byte: 0.783 → 0.783 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/10MiB|6 → 6|13884650.5 → 8259344 (-5625306.5, -40.515%)|11569614.5 → 11569550.5 (-64, -0.001%)|6552 → 6552 (0, 0%)|6553 → 6553|retained-B: 855984 → 856040 (+56, 0.007%); retained/text-byte: 0.082 → 0.082 (+0, 0.006%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/100KiB|6 → 6|3992033 → 2496154.5 (-1495878.5, -37.472%)|246745.5 → 246718.5 (-27, -0.011%)|626 → 626 (0, 0%)|626 → 626|retained-B: 78624 → 78624 (0, 0%); retained/text-byte: 0.767 → 0.767 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/10MiB|6 → 6|7911238.5 → 7006581.5 (-904657, -11.435%)|11534821.5 → 11534811 (-10.5, 0%)|6561 → 6561 (0, 0%)|6561 → 6561|retained-B: 822320 → 822320 (0, 0%); retained/text-byte: 0.078 → 0.078 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB|6 → 6|9995222.5 → 9998320 (+3097.5, 0.031%)|932205.5 → 932203.5 (-2, 0%)|2792 → 2792 (0, 0%)|2793 → 2792|edit-delta-B/doc: 188805.5 → 188799 (-6.5, -0.003%); retained-B: 366592.5 → 366630 (+37.5, 0.01%); retained/text-byte: 3.58 → 3.58 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB|6 → 6|93584299 → 88564083 (-5020216, -5.364%)|3670373 → 3670336 (-37, -0.001%)|2810 → 2810 (0, 0%)|2811 → 2810|edit-delta-B/doc: 1479032 → 1479032 (0, 0%); retained-B: 1683789 → 1683789 (0, 0%); retained/text-byte: 16.44 → 16.44 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB|6 → 6|6722353.5 → 6141714 (-580639.5, -8.637%)|2896182 → 2896120.5 (-61.5, -0.002%)|1230.5 → 1230 (-0.5, -0.041%)|1231 → 1230|edit-delta-B/doc: 920881 → 920862 (-19, -0.002%); retained-B: 997237.5 → 997235 (-2.5, 0%); retained/text-byte: 9.736 → 9.736 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB|6 → 6|9521810 → 9397427.5 (-124382.5, -1.306%)|5704558.5 → 5704557.5 (-1, 0%)|1263 → 1263 (0, 0%)|1263 → 1263|edit-delta-B/doc: 2235700 → 2235695.5 (-4.5, 0%); retained-B: 2369458 → 2369448.5 (-9.5, 0%); retained/text-byte: 23.13 → 23.13 (0, 0%)|retained-B≤2250752|over; retained-B 2.26 MiB > 2.15 MiB (+5%) → over; retained-B 2.26 MiB > 2.15 MiB (+5%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB|6 → 6|5721492.5 → 4545426.5 (-1176066, -20.555%)|1584194.5 → 1584113 (-81.5, -0.005%)|953 → 953 (0, 0%)|953 → 953|edit-delta-B/doc: 353599 → 353560.5 (-38.5, -0.011%); retained-B: 533400.5 → 534143 (+742.5, 0.139%); retained/text-byte: 5.208 → 5.215 (+0.007, 0.134%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB|6 → 6|6877584.5 → 5025937 (-1851647.5, -26.923%)|4374931.5 → 4374883 (-48.5, -0.001%)|984 → 984 (0, 0%)|985 → 984|edit-delta-B/doc: 1662393 → 1662367 (-26, -0.002%); retained-B: 1899235 → 1900006.5 (+771.5, 0.041%); retained/text-byte: 18.54 → 18.55 (+0.01, 0.054%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB|6 → 6|7147966.5 → 3094881 (-4053085.5, -56.703%)|1576992.5 → 1576848 (-144.5, -0.009%)|936 → 936 (0, 0%)|936 → 936|edit-delta-B/doc: 464039 → 463974 (-65, -0.014%); retained-B: 540436.5 → 540336.5 (-100, -0.019%); retained/text-byte: 5.276 → 5.275 (-0.001, -0.019%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB|6 → 6|12475462 → 5591088 (-6884374, -55.183%)|4381519.5 → 4381262.5 (-257, -0.006%)|970 → 969 (-1, -0.103%)|971 → 969|edit-delta-B/doc: 1777680 → 1777565 (-115, -0.006%); retained-B: 1911480 → 1911305.5 (-174.5, -0.009%); retained/text-byte: 18.66 → 18.66 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB|6 → 6|6388066 → 4251144.5 (-2136921.5, -33.452%)|2723698 → 2723700.5 (+2.5, 0%)|2286 → 2286 (0, 0%)|2286 → 2286|after-close-B: 60.755 → 45.31 (-15.445, -25.422%); edit-delta-B/doc: 232871 → 232872 (+1, 0%); retained-B: 381948.5 → 381943 (-5.5, -0.001%); retained/text-byte: 3.729 → 3.729 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB|6 → 6|10365837.5 → 9102712 (-1263125.5, -12.185%)|11013819 → 11013822 (+3, 0%)|2349 → 2349 (0, 0%)|2349 → 2349|after-close-B: 81.905 → 60.86 (-21.045, -25.694%); edit-delta-B/doc: 1533351.5 → 1533351 (-0.5, 0%); retained-B: 2597226.5 → 2597221.5 (-5, 0%); retained/text-byte: 25.36 → 25.36 (0, 0%)|retained-B≤2250752|over; retained-B 2.48 MiB > 2.15 MiB (+15%) → over; retained-B 2.48 MiB > 2.15 MiB (+15%)|已有超预算|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|6 → 6|20768685.5 → 24483261.5 (+3714576, 17.885%)|12452794 → 12452834 (+40, 0%)|9714 → 9714 (0, 0%)|9714 → 9715|edit-delta-B/doc: 220078 → 220068.5 (-9.5, -0.004%); retained-B: 10588565.5 → 10676031 (+87465.5, 0.826%); retained/text-byte: 1.01 → 1.018 (+0.008, 0.792%)|retained-B≤17825792|within → within|分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|6 → 6|99205104.5 → 107675239.5 (+8470135, 8.538%)|15190949 → 15190980 (+31, 0%)|9732 → 9732 (0, 0%)|9733 → 9733|edit-delta-B/doc: 1510856 → 1511240 (+384, 0.025%); retained-B: 9487896 → 7739284 (-1748612, -18.43%); retained/text-byte: 0.905 → 0.738 (-0.167, -18.424%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|6 → 6|120654261 → 109582927 (-11071334, -9.176%)|270095352 → 270095344 (-8, 0%)|53683 → 53683 (0, 0%)|53683 → 53684|edit-delta-B/doc: 44646560 → 44646560 (0, 0%); retained-B: 45568600 → 45568600 (0, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|6 → 6|124953854 → 119054562.5 (-5899291.5, -4.721%)|272903720 → 272903972 (+252, 0%)|53716 → 53716 (0, 0%)|53716 → 53719|edit-delta-B/doc: 45961392 → 45961400 (+8, 0%); retained-B: 46940736 → 46940980 (+244, 0.001%); retained/text-byte: 4.477 → 4.477 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|6 → 6|108353500 → 60421432 (-47932068, -44.237%)|140890060 → 140888260 (-1800, -0.001%)|30114 → 30112 (-2, -0.007%)|30117 → 30113|edit-delta-B/doc: 33492396 → 33491408 (-988, -0.003%); retained-B: 39661820 → 42283634 (+2621814, 6.61%); retained/text-byte: 3.782 → 4.032 (+0.25, 6.61%)|retained-B≤17825792|over; retained-B 37.8 MiB > 17 MiB (+122%) → over; retained-B 40.3 MiB > 17 MiB (+137%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB|6 → 6|139245500 → 68803694.5 (-70441805.5, -50.588%)|143681000 → 143679266.5 (-1733.5, -0.001%)|30148.5 → 30143 (-5.5, -0.018%)|30151 → 30143|edit-delta-B/doc: 34801208 → 34800443 (-765, -0.002%); retained-B: 41027600 → 42775659 (+1748059, 4.261%); retained/text-byte: 3.913 → 4.079 (+0.166, 4.242%)|retained-B≤17825792|over; retained-B 39.1 MiB > 17 MiB (+130%) → over; retained-B 40.8 MiB > 17 MiB (+140%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB|6 → 6|155319271 → 78139451 (-77179820, -49.691%)|140878080 → 140876480 (-1600, -0.001%)|30090.5 → 30087 (-3.5, -0.012%)|30094 → 30088|edit-delta-B/doc: 44645544 → 44644736 (-808, -0.002%); retained-B: 45567612 → 45566354.5 (-1257.5, -0.003%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|6 → 6|71701991.5 → 73772000 (+2070008.5, 2.887%)|143680605 → 143680605 (0, 0%)|30120 → 30120 (0, 0%)|30120 → 30120|edit-delta-B/doc: 45958187 → 45958187 (0, 0%); retained-B: 46937147 → 46937168 (+21, 0%); retained/text-byte: 4.476 → 4.476 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|6 → 6|144934020.5 → 205562073 (+60628052.5, 41.831%)|228765232 → 228765120 (-112, 0%)|54805.5 → 54805 (-0.5, -0.001%)|54825 → 54806|after-close-B: 1180 → 1348 (+168, 14.237%); edit-delta-B/doc: 22323525 → 22323534.5 (+9.5, 0%); retained-B: 30242982.5 → 30243010.5 (+28, 0%); retained/text-byte: 2.884 → 2.884 (0, 0%)|retained-B≤17825792|over; retained-B 28.8 MiB > 17 MiB (+70%) → over; retained-B 28.8 MiB > 17 MiB (+70%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|6 → 6|104426802 → 212378073 (+107951271, 103.375%)|237055268 → 237052920 (-2348, -0.001%)|54868 → 54853.5 (-14.5, -0.026%)|54887 → 54889|after-close-B: 1152 → 1980 (+828, 71.875%); edit-delta-B/doc: 23624005 → 23624033.5 (+28.5, 0%); retained-B: 32458251 → 32458488 (+237, 0.001%); retained/text-byte: 3.095 → 3.095 (0, 0%)|retained-B≤17825792|over; retained-B 31 MiB > 17 MiB (+82%) → over; retained-B 31 MiB > 17 MiB (+82%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewReload/go/100KiB|6 → 6|174.8 → 295.05 (+120.25, 68.793%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewReload/go/10MiB|6 → 6|315.25 → 224.3 (-90.95, -28.85%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|耗时改善|
|BenchmarkEditorViewWrapSettle/100KiB|6 → 6|420598.5 → 600423.5 (+179825, 42.755%)|203322 → 197514.5 (-5807.5, -2.856%)|631 → 626.5 (-4.5, -0.713%)|633 → 633|frames: 1 → 1 (0, 0%); gc-pause-max-ns: 77957.5 → 131271.5 (+53314, 68.389%); max-cpu-ns: 816646 → 825521 (+8875, 1.087%); mutex-wait-ns: 1894332 → 2314172 (+419840, 22.163%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 1 (+1, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 757958.5 → 648583 (-109375.5, -14.43%); worst-ns: 1377354 → 1365271 (-12083, -0.877%)|—|none → none|明显变慢；需复核|
|BenchmarkEditorViewWrapSettle/10MiB|6 → 6|17587318.5 → 12696087 (-4891231.5, -27.811%)|2635135 → 2634521 (-614, -0.023%)|2207.5 → 2207 (-0.5, -0.023%)|2214 → 2215|frames: 346.65 → 316.1 (-30.55, -8.813%); gc-pause-max-ns: 103562.5 → 153124.5 (+49562, 47.857%); max-cpu-ns: 502750.5 → 462937.5 (-39813, -7.919%); mutex-wait-ns: 212996 → 313836 (+100840, 47.344%); over-25ms: 0 → 0 (0, n/a); over-5ms: 6 → 0.5 (-5.5, -91.667%); sched-wait-over-1ms: 4 → 2 (-2, -50%); sched-wait-over-5ms: 0.5 → 0.5 (0, 0%); worst-cpu-ns: 85541 → 103229.5 (+17688.5, 20.678%); worst-ns: 19573396 → 5653937 (-13919459, -71.114%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|6 → 6|523717.5 → 536372 (+12654.5, 2.416%)|199889 → 195716 (-4173, -2.088%)|627 → 624 (-3, -0.478%)|630 → 632|p99-ns: 1091396 → 755145.5 (-336250.5, -30.809%); worst-ns: 1760500 → 1048812.5 (-711687.5, -40.425%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|6 → 6|3788843 → 4630651.5 (+841808.5, 22.218%)|284089.5 → 282045 (-2044.5, -0.72%)|614.5 → 612 (-2.5, -0.407%)|616 → 620|p99-ns: 767896 → 479354 (-288542, -37.576%); worst-ns: 767896 → 479354 (-288542, -37.576%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|6 → 6|252779 → 271555 (+18776, 7.428%)|640 → 637.5 (-2.5, -0.391%)|29 → 29 (0, 0%)|29 → 29|p99-ns: 689687.5 → 704562.5 (+14875, 2.157%); worst-ns: 2116083.5 → 2350125 (+234041.5, 11.06%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|6 → 6|70300.5 → 76142.5 (+5842, 8.31%)|596 → 592 (-4, -0.671%)|28.5 → 29 (+0.5, 1.754%)|29 → 29|p99-ns: 226979 → 264292 (+37313, 16.439%); worst-ns: 5079666.5 → 3246833.5 (-1832833, -36.082%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|6 → 6|127712.5 → 74171 (-53541.5, -41.923%)|4724.5 → 4660 (-64.5, -1.365%)|21.5 → 24 (+2.5, 11.628%)|28 → 29|p99-ns: 944854 → 212417 (-732437, -77.519%); worst-ns: 37821833 → 1016354 (-36805479, -97.313%)|—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 → 6|129052.5 → 79432.5 (-49620, -38.449%)|8259.5 → 7738.5 (-521, -6.308%)|42.5 → 61 (+18.5, 43.529%)|53 → 64|p99-ns: 1067500 → 329729.5 (-737770.5, -69.112%); worst-ns: 8764771 → 1675854 (-7088917, -80.88%)|—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkEditorViewWorstFrame/jump/100KiB|6 → 6|106041.5 → 90447.5 (-15594, -14.706%)|3291.5 → 3376 (+84.5, 2.567%)|9.5 → 16.5 (+7, 73.684%)|15 → 17|p99-ns: 1115812.5 → 381687.5 (-734125, -65.793%); worst-ns: 7853958 → 983208 (-6870750, -87.481%)|—|none → none|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump/10MiB|6 → 6|61902.5 → 66180 (+4277.5, 6.91%)|3294 → 3263 (-31, -0.941%)|11 → 10.5 (-0.5, -4.545%)|12 → 11|p99-ns: 224771 → 235708 (+10937, 4.866%); worst-ns: 1209083.5 → 2016500.5 (+807417, 66.779%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/100KiB|6 → 6|52126 → 48420.5 (-3705.5, -7.109%)|3583 → 3624 (+41, 1.144%)|23.5 → 24 (+0.5, 2.128%)|24 → 25|p99-ns: 195646 → 150854 (-44792, -22.894%); worst-ns: 4206541.5 → 1658854 (-2547687.5, -60.565%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/fold/10MiB|6 → 6|60221.5 → 64930.5 (+4709, 7.819%)|3571 → 3600.5 (+29.5, 0.826%)|23 → 24 (+1, 4.348%)|25 → 25|p99-ns: 318000 → 340250 (+22250, 6.997%); worst-ns: 3082146 → 4166395.5 (+1084249.5, 35.178%)|—|none → none|阈值内/可能波动|

### workbench (36)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWorkbenchStartup/welcome|6 → 6|8445856 → 7567948.5 (-877907.5, -10.395%)|2382891.5 → 2381378.5 (-1513, -0.063%)|1379 → 1376.5 (-2.5, -0.181%)|1787 → 1710||ns≤50000000|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 → 6|22497581.5 → 11695678.5 (-10801903, -48.014%)|5141452.5 → 4997529 (-143923.5, -2.799%)|1774.5 → 1605 (-169.5, -9.552%)|1920 → 1729||ns≤10000000; scale≤1.5|over; time 22.5 ms > 10 ms (+125%) → over; time 11.7 ms > 10 ms (+17%)|已有超预算；耗时改善|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 → 6|19146188.5 → 15621456 (-3524732.5, -18.41%)|4835930.5 → 5134183.5 (+298253, 6.167%)|1640 → 1637.5 (-2.5, -0.152%)|2510 → 1926||ns≤10000000; scale≤1.5|over; time 19.1 ms > 10 ms (+91%) → over; time 15.6 ms > 10 ms (+56%)|已有超预算|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|6 → 6|2246859.5 → 7396471.5 (+5149612, 229.192%)|147851 → 156272 (+8421, 5.696%)|697.5 → 734 (+36.5, 5.233%)|714 → 755||ns≤16600000; scale≤1.5|within → within|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|6 → 6|3527448 → 3450716 (-76732, -2.175%)|383014 → 369654.5 (-13359.5, -3.488%)|1609 → 1610.5 (+1.5, 0.093%)|7451 → 1875||ns≤16600000; scale≤1.5|over; scale 1.57x vs 1000rows > 1.5x → within|回到预算内|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 → 6|4367599 → 2989844.5 (-1377754.5, -31.545%)|181851.5 → 156617.5 (-25234, -13.876%)|843.5 → 782 (-61.5, -7.291%)|991 → 954||ns≤2000000; scale≤1.5|over; time 4.37 ms > 2 ms (+118%) → over; time 2.99 ms > 2 ms (+49%)|已有超预算；耗时改善|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 → 6|2673677 → 2962896 (+289219, 10.817%)|331079 → 339018.5 (+7939.5, 2.398%)|1491 → 1534.5 (+43.5, 2.918%)|1880 → 1695||ns≤2000000; scale≤1.5|over; time 2.67 ms > 2 ms (+34%) → over; time 2.96 ms > 2 ms (+48%)|已有超预算|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 → 6|324531.5 → 395142 (+70610.5, 21.758%)|14886 → 13639 (-1247, -8.377%)|96 → 89 (-7, -7.292%)|112 → 109||ns≤1000000; B≤65536; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 → 6|361693.5 → 373283.5 (+11590, 3.204%)|33589.5 → 35316.5 (+1727, 5.141%)|169.5 → 176.5 (+7, 4.13%)|213 → 187||ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/1000files|6 → 6|13637230 → 12980572 (-656658, -4.815%)|44316 → 47777.5 (+3461.5, 7.811%)|377.5 → 410.5 (+33, 8.742%)|603 → 492||ns≤50000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/1000files|6 → 6|20426692 → 22070702 (+1644010, 8.048%)|38676.5 → 38685 (+8.5, 0.022%)|348 → 353 (+5, 1.437%)|542 → 449||ns≤1000000000; scale≤25|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/20000files|6 → 6|66198995 → 59165078.5 (-7033916.5, -10.625%)|111914 → 109511 (-2403, -2.147%)|631 → 622 (-9, -1.426%)|637 → 636||ns≤50000000; scale≤4|over; time 66.2 ms > 50 ms (+32%); scale 4.85x vs 1000files > 4x → over; time 59.2 ms > 50 ms (+18%); scale 4.56x vs 1000files > 4x|已有超预算|
|BenchmarkWorkbenchSearch/cold/20000files|6 → 6|305418125 → 257858562.5 (-47559562.5, -15.572%)|115836 → 117160 (+1324, 1.143%)|637.5 → 636 (-1.5, -0.235%)|676 → 696||ns≤1000000000; scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|6 → 6|437970 → 322106.5 (-115863.5, -26.455%)|9089.5 → 6860 (-2229.5, -24.528%)|108 → 109.5 (+1.5, 1.389%)|120 → 115|MB/s: 0.17 → 0.235 (+0.065, 38.235%)|ns≤1000000; B≤65536; scale≤1.5|within → within|耗时改善|
|BenchmarkWorkbenchOutputAppend/line/4000lines|6 → 6|424130.5 → 341571.5 (-82559, -19.465%)|9861.5 → 9848.5 (-13, -0.132%)|133 → 134 (+1, 0.752%)|138 → 134|MB/s: 0.17 → 0.215 (+0.045, 26.471%)|ns≤1000000; B≤65536; scale≤1.5|within → within|耗时改善|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 → 6|2806055.5 → 2772193.5 (-33862, -1.207%)|1091212.5 → 1075284.5 (-15928, -1.46%)|2916 → 2911.5 (-4.5, -0.154%)|2945 → 2931|MB/s: 23.39 → 23.66 (+0.27, 1.154%)|ns≤8300000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|6 → 6|2311260 → 2730972 (+419712, 18.159%)|1096430.5 → 1100608.5 (+4178, 0.381%)|2884.5 → 2903 (+18.5, 0.641%)|2899 → 2907|MB/s: 28.38 → 24.025 (-4.355, -15.345%)|ns≤8300000; scale≤1.5|within → within|明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|6 → 6|264671 → 303140 (+38469, 14.535%)|6685 → 6841 (+156, 2.334%)|100 → 102 (+2, 2%)|103 → 105||ns≤1000000; B≤65536|within → within|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/100KiB|6 → 6|1259128 → 1290177 (+31049, 2.466%)|14210.5 → 16758.5 (+2548, 17.93%)|178 → 198 (+20, 11.236%)|203 → 204||ns≤1000000; B≤131072; scale≤2|over; time 1.26 ms > 1 ms (+26%) → over; time 1.29 ms > 1 ms (+29%)|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/10MiB|6 → 6|1073718.5 → 1010624.5 (-63094, -5.876%)|65475.5 → 75551 (+10075.5, 15.388%)|146.5 → 147.5 (+1, 0.683%)|155 → 157||ns≤1000000; B≤131072; scale≤2|over; time 1.07 ms > 1 ms (+7%) → over; time 1.01 ms > 1 ms (+1%)|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/100KiB|6 → 6|1024010.5 → 1026512 (+2501.5, 0.244%)|14814 → 14466.5 (-347.5, -2.346%)|189 → 186 (-3, -1.587%)|220 → 201||ns≤1000000; B≤131072; scale≤2|over; time 1.02 ms > 1 ms (+2%) → over; time 1.03 ms > 1 ms (+3%)|已有超预算|
|BenchmarkWorkbenchType/breakpoint/10MiB|6 → 6|966895 → 958485.5 (-8409.5, -0.87%)|55458 → 55426 (-32, -0.058%)|149 → 148.5 (-0.5, -0.336%)|160 → 161||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|6 → 6|1067215 → 1072616.5 (+5401.5, 0.506%)|14730 → 14336 (-394, -2.675%)|189.5 → 184 (-5.5, -2.902%)|196 → 192||ns≤1000000; B≤131072; scale≤2|over; time 1.07 ms > 1 ms (+7%) → over; time 1.07 ms > 1 ms (+7%)|已有超预算|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|6 → 6|1026709 → 1079674.5 (+52965.5, 5.159%)|61462 → 63391 (+1929, 3.139%)|174 → 172 (-2, -1.149%)|184 → 183||ns≤1000000; B≤131072; scale≤2|over; time 1.03 ms > 1 ms (+3%) → over; time 1.08 ms > 1 ms (+8%)|已有超预算|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 → 6|1066712.5 → 1075849.5 (+9137, 0.857%)|15642 → 14711.5 (-930.5, -5.949%)|191.5 → 188 (-3.5, -1.828%)|201 → 203||ns≤1000000; B≤131072; scale≤2|over; time 1.07 ms > 1 ms (+7%) → over; time 1.08 ms > 1 ms (+8%)|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 → 6|1438412 → 1105541 (-332871, -23.142%)|102935 → 63665 (-39270, -38.15%)|177 → 178.5 (+1.5, 0.847%)|184 → 186||ns≤1000000; B≤131072; scale≤2|over; time 1.44 ms > 1 ms (+44%) → over; time 1.11 ms > 1 ms (+11%)|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 → 6|133599.5 → 79722 (-53877.5, -40.328%)|5778.5 → 6819 (+1040.5, 18.006%)|44 → 57.5 (+13.5, 30.682%)|48 → 58|dispatch-ns/op: 12488 → 6686.5 (-5801.5, -46.457%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 79.225 → 42.72 (-36.505, -46.078%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 207771 → 154020.5 (-53750.5, -25.87%); paint-ns/op: 89221.5 → 55445 (-33776.5, -37.857%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 32064 → 17505.5 (-14558.5, -45.405%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|B/op, allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 → 6|63407.5 → 69280 (+5872.5, 9.262%)|4002 → 3953 (-49, -1.224%)|23 → 23 (0, 0%)|23 → 23|dispatch-ns/op: 7470 → 8192.5 (+722.5, 9.672%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 32 → 37.365 (+5.365, 16.766%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 121312.5 → 139646 (+18333.5, 15.113%); paint-ns/op: 38518.5 → 41619 (+3100.5, 8.049%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 17272 → 19256.5 (+1984.5, 11.49%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|6 → 6|928973 → 1242707 (+313734, 33.772%)|13292 → 17284.5 (+3992.5, 30.037%)|170 → 203 (+33, 19.412%)|182 → 220|dispatch-ns/op: 14507 → 23914 (+9407, 64.845%); hits/frame: 55 → 57 (+2, 3.636%); late-ns/op: 288417 → 394945.5 (+106528.5, 36.936%); late-paints/op: 1 → 0.991 (-0.009, -0.865%); p95-ns: 943500 → 1403958.5 (+460458.5, 48.803%); paint-ns/op: 484669.5 → 643596.5 (+158927, 32.791%); paints/op: 1.019 → 1.019 (0, 0%); publish-ns/op: 141880 → 173540 (+31660, 22.315%); rects/frame: 41 → 40 (-1, -2.439%); texts/frame: 80 → 81 (+1, 1.25%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.24 ms > 1 ms (+24%)|新增超预算；明显变慢；B/op, allocs/op, publish-ns/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|6 → 6|861789 → 998764 (+136975, 15.894%)|69853 → 57482.5 (-12370.5, -17.709%)|146.5 → 149.5 (+3, 2.048%)|152 → 158|dispatch-ns/op: 12995 → 17864.5 (+4869.5, 37.472%); hits/frame: 55 → 57 (+2, 3.636%); late-ns/op: 262391 → 317251.5 (+54860.5, 20.908%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 851208.5 → 1082437.5 (+231229, 27.165%); paint-ns/op: 454172 → 514408.5 (+60236.5, 13.263%); paints/op: 1.014 → 1.016 (+0.002, 0.247%); publish-ns/op: 132683 → 149969.5 (+17286.5, 13.028%); rects/frame: 40 → 40 (0, 0%); texts/frame: 80 → 81 (+1, 1.25%)|ns≤1000000; B≤131072; scale≤2|within → within|明显变慢；allocs/op, p95-ns 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 → 6|900014.5 → 1005238.5 (+105224, 11.691%)|20011.5 → 21752.5 (+1741, 8.7%)|279 → 293 (+14, 5.018%)|283 → 300|dispatch-ns/op: 12332 → 15784.5 (+3452.5, 27.996%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 337609 → 375385 (+37776, 11.189%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 784500 → 964208.5 (+179708.5, 22.907%); paint-ns/op: 390985.5 → 440156.5 (+49171, 12.576%); paints/op: 1.008 → 1.014 (+0.006, 0.595%); publish-ns/op: 158803 → 174706 (+15903, 10.014%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.01 ms > 1 ms (+1%)|新增超预算；B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 → 6|866505.5 → 1030775.5 (+164270, 18.958%)|19950.5 → 63102 (+43151.5, 216.293%)|268 → 274 (+6, 2.239%)|276 → 275|dispatch-ns/op: 12349 → 17197.5 (+4848.5, 39.262%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 324842.5 → 393070 (+68227.5, 21.003%); late-paints/op: 1 → 0.998 (-0.002, -0.205%); p95-ns: 737187.5 → 997791.5 (+260604, 35.351%); paint-ns/op: 374172.5 → 439902 (+65729.5, 17.567%); paints/op: 1.008 → 1.011 (+0.003, 0.248%); publish-ns/op: 154937 → 178807 (+23870, 15.406%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.03 ms > 1 ms (+3%)|新增超预算；明显变慢；allocs/op, p95-ns, publish-ns/op 增长；需复核|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 → 6|905865 → 1254038.5 (+348173.5, 38.435%)|23990 → 26472.5 (+2482.5, 10.348%)|312.5 → 334 (+21.5, 6.88%)|323 → 340|dispatch-ns/op: 10761 → 20380 (+9619, 89.388%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 326120 → 463195 (+137075, 42.032%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 701875 → 1174437 (+472562, 67.329%); paint-ns/op: 382207.5 → 509319.5 (+127112, 33.257%); paints/op: 1.012 → 1.012 (+0, 0.049%); publish-ns/op: 154315 → 188948 (+34633, 22.443%); rects/frame: 39 → 39 (0, 0%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.25 ms > 1 ms (+25%)|新增超预算；明显变慢；B/op, allocs/op, p95-ns, publish-ns/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 → 6|1037820.5 → 1097928.5 (+60108, 5.792%)|24168.5 → 24065 (-103.5, -0.428%)|301 → 302.5 (+1.5, 0.498%)|307 → 307|dispatch-ns/op: 16471.5 → 17692 (+1220.5, 7.41%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 380306.5 → 402518.5 (+22212, 5.841%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 947645.5 → 942833.5 (-4812, -0.508%); paint-ns/op: 422622 → 443523 (+20901, 4.946%); paints/op: 1.004 → 1.007 (+0.003, 0.349%); publish-ns/op: 166479.5 → 177272 (+10792.5, 6.483%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|over; time 1.04 ms > 1 ms (+4%) → over; time 1.1 ms > 1 ms (+10%)|已有超预算|
|BenchmarkWorkbenchAgentStream/delta/10turns|6 → 6|593874.5 → 619625 (+25750.5, 4.336%)|115022 → 115324.5 (+302.5, 0.263%)|292 → 292 (0, 0%)|293 → 294||ns≤1000000; B≤131072; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/400turns|6 → 6|4983498.5 → 5123950.5 (+140452, 2.818%)|5224500.5 → 5151793.5 (-72707, -1.392%)|2939 → 2941.5 (+2.5, 0.085%)|2949 → 2953||ns≤1000000; B≤131072; scale≤1.5|over; time 4.98 ms > 1 ms (+398%); B/op 4.98 MiB > 128 KiB (+3886%); scale 8.39x vs 10turns > 1.5x → over; time 5.12 ms > 1 ms (+412%); B/op 4.91 MiB > 128 KiB (+3831%); scale 8.27x vs 10turns > 1.5x|已有超预算；分配峰值增加；需复核|

### special (34)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 → 6|9001289 → 11327262 (+2325973, 25.84%)|5067568 → 5214775.5 (+147207.5, 2.905%)|2839 → 3001 (+162, 5.706%)|6073 → 15876||—|none → none|明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkProjectTreeFirstExpand500|6 → 6|9873274 → 9089394 (-783880, -7.939%)|17097758 → 15566396.5 (-1531361.5, -8.957%)|3931.5 → 3941 (+9.5, 0.242%)|4044 → 3991||—|none → none|阈值内/可能波动|
|BenchmarkProjectTreeResize1000|6 → 6|574231.5 → 518124.5 (-56107, -9.771%)|8646 → 9014.5 (+368.5, 4.262%)|76.5 → 79 (+2.5, 3.268%)|82 → 81||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitPaint/1000changes|6 → 6|520576 → 423204 (-97372, -18.705%)|7056 → 7056 (0, 0%)|131 → 131 (0, 0%)|131 → 131||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitScroll/1000changes|6 → 6|600604.5 → 459058 (-141546.5, -23.567%)|11172 → 11172 (0, 0%)|139 → 139 (0, 0%)|139 → 139||—|none → none|耗时改善|
|BenchmarkGitPanels/DiffPaint/5000lines|6 → 6|886618.5 → 659945.5 (-226673, -25.566%)|7616 → 7616 (0, 0%)|155 → 155 (0, 0%)|155 → 155||—|none → none|耗时改善|
|BenchmarkGitPanels/DiffScroll/5000lines|6 → 6|1095795.5 → 695913.5 (-399882, -36.492%)|8112 → 8112 (0, 0%)|157 → 157 (0, 0%)|157 → 157||—|none → none|耗时改善|
|BenchmarkVcsChangeLists/Paint/1000changes|6 → 6|613292 → 379190 (-234102, -38.171%)|4432 → 4440 (+8, 0.181%)|79 → 79 (0, 0%)|79 → 79||—|none → none|耗时改善|
|BenchmarkVcsChangeLists/Scroll/1000changes|6 → 6|521842 → 500027 (-21815, -4.18%)|11692 → 11700 (+8, 0.068%)|91 → 91 (0, 0%)|91 → 91||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/1000|6 → 6|8198693 → 7451865.5 (-746827.5, -9.109%)|2510799.5 → 2487966 (-22833.5, -0.909%)|12063.5 → 12062.5 (-1, -0.008%)|12064 → 12065||—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/1000|6 → 6|11314670 → 7710583.5 (-3604086.5, -31.853%)|2886467.5 → 2864021.5 (-22446, -0.778%)|12255 → 12254 (-1, -0.008%)|12257 → 12255|publish-ns/op: 20116.5 → 12690.5 (-7426, -36.915%)|—|none → none|耗时改善|
|BenchmarkGitLogAppend100/Projection/5000|6 → 6|58898585 → 34864350.5 (-24034234.5, -40.806%)|14208179 → 13994759.5 (-213419.5, -1.502%)|55741.5 → 55737 (-4.5, -0.008%)|55755 → 55740||—|none → none|耗时改善|
|BenchmarkGitLogAppend100/Page/5000|6 → 6|38410507 → 35109354.5 (-3301152.5, -8.594%)|15214076 → 15214061 (-15, 0%)|55825.5 → 55825.5 (0, 0%)|55832 → 55836|publish-ns/op: 14142.5 → 17368 (+3225.5, 22.807%)|—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/10000|6 → 6|86671792 → 69667750 (-17004042, -19.619%)|31278362 → 31280149 (+1787, 0.006%)|110362.5 → 110365.5 (+3, 0.003%)|110367 → 110366||—|none → none|耗时改善|
|BenchmarkGitLogAppend100/Page/10000|6 → 6|88905216 → 70400666.5 (-18504549.5, -20.814%)|33700776.5 → 33698634 (-2142.5, -0.006%)|110493.5 → 110488.5 (-5, -0.005%)|110495 → 110493|publish-ns/op: 21715 → 14888.5 (-6826.5, -31.437%)|—|none → none|耗时改善|
|BenchmarkGitLogSteady/Rows10k/query=|6 → 6|29.025 → 28.34 (-0.685, -2.36%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=topic09|6 → 6|29.585 → 28.625 (-0.96, -3.245%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Selection10k|6 → 6|322.4 → 300.95 (-21.45, -6.653%)|272 → 272 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|6 → 6|583613.5 → 515957 (-67656.5, -11.593%)|5101.5 → 5108 (+6.5, 0.127%)|80 → 80 (0, 0%)|80 → 86||—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentWindow/wheel/10MiB|6 → 6|831007.5 → 599905 (-231102.5, -27.81%)|3032.5 → 3432 (+399.5, 13.174%)|57 → 62 (+5, 8.772%)|108 → 106|p99-ns: 2040062.5 → 1958250 (-81812.5, -4.01%); worst-ns: 3985708.5 → 2681604 (-1304104.5, -32.72%)|—|none → none|B/op, allocs/op 增长；需复核；耗时改善|
|BenchmarkLargeDocumentWindow/fling/10MiB|6 → 6|2321625.5 → 1646446.5 (-675179, -29.082%)|10939 → 11355.5 (+416.5, 3.807%)|161.5 → 169.5 (+8, 4.954%)|165 → 171|p99-ns: 7560271 → 3079333.5 (-4480937.5, -59.27%); worst-ns: 7560271 → 3684208 (-3876063, -51.269%)|—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkMarkdownEditing/selection/5actions|6 → 6|1961970 → 1287986.5 (-673983.5, -34.352%)|66228.5 → 67510.5 (+1282, 1.936%)|250.5 → 258 (+7.5, 2.994%)|266 → 263||—|none → none|耗时改善|
|BenchmarkMarkdownEditing/slashInput/6headings|6 → 6|793371 → 961527.5 (+168156.5, 21.195%)|19896 → 19878.5 (-17.5, -0.088%)|277 → 276 (-1, -0.361%)|277 → 277||—|none → none|明显变慢；需复核|
|BenchmarkMarkdownEditing/slashPaint/13items|6 → 6|277117.5 → 334373 (+57255.5, 20.661%)|2926 → 2940 (+14, 0.478%)|73 → 73 (0, 0%)|73 → 73||—|none → none|明显变慢；需复核|
|BenchmarkPluginProcessView/Paint/1000rows|6 → 6|191810.5 → 207382 (+15571.5, 8.118%)|2112 → 2120 (+8, 0.379%)|43 → 43 (0, 0%)|43 → 43||—|none → none|阈值内/可能波动|
|BenchmarkProjectPanels/Build/Paint/1000rows|— → 6|366255|13184|183|187||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Build/Scroll/1000rows|— → 6|515626|172197|199|199||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Paint/1000rows|— → 6|347240|27304|56|60||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Scroll/1000rows|— → 6|504466.5|40463|59.5|60||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Paint/1000rows|— → 6|346278.5|2016|40|40||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Scroll/1000rows|— → 6|675427|53040|46|46||—|none|新增场景，无基线|
|BenchmarkChromeEditorScroll/default|6 → 6|705378.5 → 644348 (-61030.5, -8.652%)|7870 → 7540.5 (-329.5, -4.187%)|97 → 94.5 (-2.5, -2.577%)|115 → 113||—|none → none|阈值内/可能波动|
|BenchmarkChromeEditorScroll/rebound|6 → 6|939279.5 → 718846 (-220433.5, -23.468%)|9376 → 7945 (-1431, -15.262%)|111 → 98 (-13, -11.712%)|139 → 107||—|none → none|阈值内/可能波动|
|BenchmarkChromeTooltips|6 → 6|42.955 → 44.35 (+1.395, 3.248%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|

### encoding (9)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|6 → 6|206922729.5 → 191773062.5 (-15149667, -7.321%)|421329416 → 425508872 (+4179456, 0.992%)|40440.5 → 40452 (+11.5, 0.028%)|40577 → 40570|MB/s: 300.375 → 323.845 (+23.47, 7.814%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|6 → 6|225336937 → 213928375 (-11408562, -5.063%)|441771976 → 433790640 (-7981336, -1.807%)|47908 → 47678 (-230, -0.48%)|48808 → 48141|MB/s: 275.63 → 290.38 (+14.75, 5.351%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|6 → 6|706836000 → 693919813 (-12916187, -1.827%)|395935968 → 381613472 (-14322496, -3.617%)|1682.5 → 1608 (-74.5, -4.428%)|1766 → 1762|MB/s: 87.88 → 89.525 (+1.645, 1.872%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|6 → 6|220579395.5 → 229711687.5 (+9132292, 4.14%)|565240452 → 571966116 (+6725664, 1.19%)|41553 → 41621 (+68, 0.164%)|41638 → 41694|MB/s: 517.94 → 497.16 (-20.78, -4.012%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|6 → 6|234446208.5 → 226000979 (-8445229.5, -3.602%)|580973612 → 588317520 (+7343908, 1.264%)|49224.5 → 49167.5 (-57, -0.116%)|49370 → 49606|MB/s: 487.55 → 505.325 (+17.775, 3.646%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|6 → 6|230709396 → 236545604.5 (+5836208.5, 2.53%)|508590128 → 522937304 (+14347176, 2.821%)|1714.5 → 1770.5 (+56, 3.266%)|1881 → 1878|MB/s: 495 → 483.015 (-11.985, -2.421%)|—|none → none|allocs/op 增长；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|6 → 6|60597479 → 60982729.5 (+385250.5, 0.636%)|85076392 → 85082632 (+6240, 0.007%)|38736 → 38749 (+13, 0.034%)|38746 → 38759|MB/s: 1107.455 → 1100.465 (-6.99, -0.631%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|6 → 6|72760583.5 → 78577084 (+5816500.5, 7.994%)|95184104 → 96329388 (+1145284, 1.203%)|45922 → 45835 (-87, -0.189%)|45942 → 46009|MB/s: 922.325 → 856.05 (-66.275, -7.186%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|6 → 6|33933229 → 34975874.5 (+1042645.5, 3.073%)|9096432 → 6706560 (-2389872, -26.273%)|118 → 99 (-19, -16.102%)|118 → 118|MB/s: 1977.68 → 1918.745 (-58.935, -2.98%)|—|none → none|阈值内/可能波动|

### modules (63)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkDocBlockPaint|6 → 6|12626.5 → 11632.5 (-994, -7.872%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDocBlockScroll|6 → 6|12642 → 11548 (-1094, -8.654%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkTableScroll|6 → 6|288382 → 232095.5 (-56286.5, -19.518%)|9058 → 8793.5 (-264.5, -2.92%)|231 → 231 (0, 0%)|231 → 231||—|none → none|耗时改善|
|BenchmarkTableKeyDown|6 → 6|734623 → 461824.5 (-272798.5, -37.134%)|21471.5 → 21651 (+179.5, 0.836%)|606 → 609 (+3, 0.495%)|608 → 609||—|none → none|分配峰值增加；需复核；耗时改善|
|BenchmarkCoreCommand/GitStatus/2000files|6 → 6|41296445.5 → 36362240.5 (-4934205, -11.948%)|107857 → 107793 (-64, -0.059%)|196 → 197.5 (+1.5, 0.765%)|246 → 234||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitDiff/2000lines|6 → 6|24536988 → 24025769 (-511219, -2.083%)|2030864.5 → 2032959.5 (+2095, 0.103%)|12800 → 12822 (+22, 0.172%)|12829 → 12850||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitHistoryPage/100|6 → 6|13627817.5 → 12306130.5 (-1321687, -9.698%)|118592.5 → 118924.5 (+332, 0.28%)|464 → 474 (+10, 2.155%)|482 → 483||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitCommitFiles|6 → 6|17586747.5 → 17424839.5 (-161908, -0.921%)|2253.5 → 2648 (+394.5, 17.506%)|20.5 → 22 (+1.5, 7.317%)|30 → 29||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitReferences/100|6 → 6|119329604.5 → 104544094 (-14785510.5, -12.39%)|74152 → 73274.5 (-877.5, -1.183%)|253 → 252.5 (-0.5, -0.198%)|313 → 314||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitBlame/2000lines|6 → 6|75703743 → 59453891 (-16249852, -21.465%)|798634 → 798156 (-478, -0.06%)|40 → 39 (-1, -2.5%)|71 → 71||—|none → none|耗时改善|
|BenchmarkCoreCommand/GitGraph/5000|6 → 6|32494732.5 → 25922737 (-6571995.5, -20.225%)|12996807 → 13286531 (+289724, 2.229%)|49613 → 49615.5 (+2.5, 0.005%)|49672 → 49654||—|none → none|耗时改善|
|BenchmarkCoreCommand/ListDirectories/2000files|6 → 6|18082014 → 15914235 (-2167779, -11.989%)|879372.5 → 878286 (-1086.5, -0.124%)|4235.5 → 4232.5 (-3, -0.071%)|4246 → 4243||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ReadFile/2000lines|6 → 6|363316 → 270295.5 (-93020.5, -25.603%)|95830.5 → 95819.5 (-11, -0.011%)|23 → 23 (0, 0%)|23 → 23||—|none → none|耗时改善|
|BenchmarkCoreCommand/ProjectTreeRows/20000|6 → 6|20404380 → 10622950.5 (-9781429.5, -47.938%)|6129569 → 6423053 (+293484, 4.788%)|122 → 125.5 (+3.5, 2.869%)|137 → 132||—|none → none|耗时改善|
|BenchmarkCoreCommand/MarkdownEditPlan|6 → 6|20602.5 → 11009.5 (-9593, -46.562%)|1672.5 → 1673.5 (+1, 0.06%)|20 → 20 (0, 0%)|20 → 20||—|none → none|耗时改善|
|BenchmarkCoreCommand/MarkdownOutline/500|6 → 6|3422100.5 → 2947008 (-475092.5, -13.883%)|601979.5 → 602499 (+519.5, 0.086%)|531.5 → 531 (-0.5, -0.094%)|534 → 533||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ClassifyNavigationTarget|6 → 6|9293.5 → 8862 (-431.5, -4.643%)|1674 → 1673 (-1, -0.06%)|18 → 18 (0, 0%)|18 → 18||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/HoverDoc|6 → 6|300178.5 → 286755.5 (-13423, -4.472%)|93530.5 → 93494 (-36.5, -0.039%)|284 → 284 (0, 0%)|285 → 284||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/MergeCompletions/4000|6 → 6|444584 → 403077 (-41507, -9.336%)|230786 → 229462 (-1324, -0.574%)|38 → 38 (0, 0%)|38 → 38||—|none → none|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/100KiB|6 → 6|316890 → 311950 (-4940, -1.559%)|243612.5 → 243744 (+131.5, 0.054%)|15 → 15 (0, 0%)|15 → 15|MB/s: 323.175 → 328.29 (+5.115, 1.583%)|—|none → none|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/1MiB|6 → 6|3870838 → 3136551.5 (-734286.5, -18.97%)|2870408.5 → 2730675 (-139733.5, -4.868%)|22 → 20 (-2, -9.091%)|27 → 22|MB/s: 273.35 → 334.315 (+60.965, 22.303%)|—|none → none|耗时改善|
|BenchmarkCoreToggleLineComment/8MiB|6 → 6|32335985.5 → 27126513 (-5209472.5, -16.11%)|28675992.5 → 25412293 (-3263699.5, -11.381%)|29 → 27 (-2, -6.897%)|35 → 32|MB/s: 260.095 → 309.24 (+49.145, 18.895%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/text|6 → 6|3928149 → 3768860 (-159289, -4.055%)|1935579.5 → 1935403.5 (-176, -0.009%)|1556 → 1553.5 (-2.5, -0.161%)|1562 → 1558|MB/s: 66.76 → 69.57 (+2.81, 4.209%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|6 → 6|4613457.5 → 4489633.5 (-123824, -2.684%)|2650690.5 → 2650009 (-681.5, -0.026%)|1698 → 1696.5 (-1.5, -0.088%)|1703 → 1706|MB/s: 56.835 → 58.4 (+1.565, 2.754%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/text|6 → 6|3416372.5 → 3350499 (-65873.5, -1.928%)|2008997 → 2011592.5 (+2595.5, 0.129%)|249 → 249.5 (+0.5, 0.201%)|251 → 253|MB/s: 76.745 → 78.255 (+1.51, 1.968%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|6 → 6|4079468 → 3897117.5 (-182350.5, -4.47%)|2685744.5 → 2692539.5 (+6795, 0.253%)|274.5 → 278 (+3.5, 1.275%)|277 → 278|MB/s: 64.275 → 67.28 (+3.005, 4.675%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/utf8/4096/text|6 → 6|4364978 → 4185073 (-179905, -4.122%)|1941451.5 → 1941071 (-380.5, -0.02%)|1534 → 1533 (-1, -0.065%)|1539 → 1538|MB/s: 60.07 → 62.65 (+2.58, 4.295%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|6 → 6|5487110 → 4747706.5 (-739403.5, -13.475%)|2664673 → 2662167.5 (-2505.5, -0.094%)|1681.5 → 1675.5 (-6, -0.357%)|1684 → 1679|MB/s: 47.79 → 55.225 (+7.435, 15.558%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/text|6 → 6|4059657 → 3686814.5 (-372842.5, -9.184%)|2007534.5 → 2008953.5 (+1419, 0.071%)|248.5 → 249 (+0.5, 0.201%)|251 → 251|MB/s: 64.585 → 71.115 (+6.53, 10.111%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|6 → 6|4584434.5 → 4197042 (-387392.5, -8.45%)|2691111.5 → 2690708 (-403.5, -0.015%)|277 → 278.5 (+1.5, 0.542%)|279 → 281|MB/s: 57.2 → 62.475 (+5.275, 9.222%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|6 → 6|5465637 → 4774177 (-691460, -12.651%)|2668719 → 2667071.5 (-1647.5, -0.062%)|1687 → 1684 (-3, -0.178%)|1695 → 1689|MB/s: 47.965 → 54.91 (+6.945, 14.479%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|6 → 6|4672562.5 → 4226954 (-445608.5, -9.537%)|2692714 → 2686852.5 (-5861.5, -0.218%)|275 → 274.5 (-0.5, -0.182%)|276 → 277|MB/s: 56.12 → 62.02 (+5.9, 10.513%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 → 6|5538650 → 5200274 (-338376, -6.109%)|2708355 → 2706626 (-1729, -0.064%)|1694 → 1689 (-5, -0.295%)|1697 → 1692|MB/s: 47.345 → 50.42 (+3.075, 6.495%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 → 6|4812298.5 → 4622067.5 (-190231, -3.953%)|2678532.5 → 2678775.5 (+243, 0.009%)|269 → 271 (+2, 0.743%)|270 → 274|MB/s: 54.49 → 56.735 (+2.245, 4.12%)|—|none → none|分配峰值增加；需复核|
|BenchmarkRankNamesMarketplace1000|6 → 6|3042163.5 → 2939516 (-102647.5, -3.374%)|382526 → 378352 (-4174, -1.091%)|31.5 → 31 (-0.5, -1.587%)|32 → 32||—|none → none|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/warm|6 → 6|20086013.5 → 20665095.5 (+579082, 2.883%)|41389.5 → 41656.5 (+267, 0.645%)|138.5 → 140 (+1.5, 1.083%)|141 → 141||—|none → none|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/rebuild|6 → 6|33459095 → 32773306 (-685789, -2.05%)|42206.5 → 43534 (+1327.5, 3.145%)|148.5 → 160 (+11.5, 7.744%)|166 → 162||—|none → none|allocs/op 增长；需复核|
|BenchmarkWorkspaceSearchIndex/warm|6 → 6|6040872 → 5967923.5 (-72948.5, -1.208%)|141511.5 → 141420.5 (-91, -0.064%)|348.5 → 347 (-1.5, -0.43%)|353 → 350||—|none → none|阈值内/可能波动|
|BenchmarkWorkspaceSearchIndex/rebuild|6 → 6|51175552 → 48711117 (-2464435, -4.816%)|144862 → 143923 (-939, -0.648%)|385 → 376 (-9, -2.338%)|404 → 399||—|none → none|阈值内/可能波动|
|BenchmarkTokenizeJava|6 → 6|981849 → 826711.5 (-155137.5, -15.801%)|12572.5 → 11468 (-1104.5, -8.785%)|147.5 → 133.5 (-14, -9.492%)|175 → 136|ns/line: 10122.5 → 8523 (-1599.5, -15.801%)|—|none → none|耗时改善|
|BenchmarkHighlighterLine|6 → 6|38.965 → 20.815 (-18.15, -46.58%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterTypeLetter|6 → 6|666067.5 → 272471.5 (-393596, -59.093%)|5301 → 5061.5 (-239.5, -4.518%)|58 → 58 (0, 0%)|58 → 58||—|none → none|耗时改善|
|BenchmarkHighlighterKeystroke|6 → 6|1986 → 1531.5 (-454.5, -22.885%)|1824 → 1824 (0, 0%)|6 → 6 (0, 0%)|6 → 6||—|none → none|耗时改善|
|BenchmarkSettingsInstalledIconReopen|6 → 6|1683219.5 → 514894 (-1168325.5, -69.41%)|2926584 → 1408557.5 (-1518026.5, -51.87%)|129 → 124 (-5, -3.876%)|129 → 124|icon-reads/op: 0 → 0 (0, n/a)|—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/general|6 → 6|206673.5 → 57488 (-149185.5, -72.184%)|1073.5 → 471.5 (-602, -56.078%)|6 → 6 (0, 0%)|6 → 6||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/editor|6 → 6|778604 → 89812.5 (-688791.5, -88.465%)|2977 → 750 (-2227, -74.807%)|7 → 7 (0, 0%)|7 → 7||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/fonts|6 → 6|1183831 → 132159.5 (-1051671.5, -88.836%)|13597.5 → 10014 (-3583.5, -26.354%)|144 → 144 (0, 0%)|144 → 144||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/keymap|6 → 6|290348.5 → 195891 (-94457.5, -32.532%)|24262.5 → 24404 (+141.5, 0.583%)|232 → 240 (+8, 3.448%)|232 → 240||—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkSettingsPagePaint/plugins|6 → 6|283162 → 186124.5 (-97037.5, -34.269%)|48038 → 48020.5 (-17.5, -0.036%)|68 → 68 (0, 0%)|68 → 68||—|none → none|耗时改善|
|BenchmarkProjectStructure/Paint/1000modules|— → 6|84595|344|6|6||—|none|新增场景，无基线|
|BenchmarkProjectStructure/Scroll/1000modules|— → 6|230210|13385|18|18||—|none|新增场景，无基线|
|BenchmarkPluginNativeView/Open/inside/2000rows|6 → 6|3040716 → 3082683.5 (+41967.5, 1.38%)|305412.5 → 305516.5 (+104, 0.034%)|863 → 863 (0, 0%)|865 → 865||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/inside/2000rows|6 → 6|103673 → 95722.5 (-7950.5, -7.669%)|20495.5 → 20493.5 (-2, -0.01%)|455 → 455 (0, 0%)|455 → 455||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|6 → 6|175034.5 → 168970.5 (-6064, -3.464%)|34378.5 → 33991 (-387.5, -1.127%)|789.5 → 780.5 (-9, -1.14%)|816 → 817||—|none → none|分配峰值增加；需复核|
|BenchmarkPluginNativeView/Key/inside/2000rows|6 → 6|149519.5 → 143183.5 (-6336, -4.238%)|260912 → 260908 (-4, -0.002%)|484 → 484 (0, 0%)|485 → 485||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/process/2000rows|6 → 6|15313612.5 → 13708587 (-1605025.5, -10.481%)|571209 → 571195 (-14, -0.002%)|1513 → 1510 (-3, -0.198%)|1518 → 1516||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/process/2000rows|6 → 6|430188 → 105520.5 (-324667.5, -75.471%)|22557 → 22547.5 (-9.5, -0.042%)|460 → 460 (0, 0%)|460 → 460||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Scroll/process/2000rows|6 → 6|885692.5 → 277850.5 (-607842, -68.629%)|60378.5 → 61359.5 (+981, 1.625%)|1049.5 → 1018.5 (-31, -2.954%)|1085 → 1024||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Key/process/2000rows|6 → 6|479803 → 356947 (-122856, -25.606%)|295733.5 → 295699.5 (-34, -0.011%)|936 → 936 (0, 0%)|936 → 936||—|none → none|耗时改善|
|BenchmarkPluginNativeControls/Tree/inside|6 → 6|113394.5 → 69973 (-43421.5, -38.292%)|71585.5 → 71598.5 (+13, 0.018%)|169 → 169 (0, 0%)|169 → 169||—|none → none|耗时改善|
|BenchmarkPluginNativeControls/Tree/process|6 → 6|198794.5 → 117854 (-80940.5, -40.716%)|74062 → 74169.5 (+107.5, 0.145%)|183 → 183 (0, 0%)|184 → 183||—|none → none|耗时改善|
|BenchmarkPluginNativeControls/Table/inside|6 → 6|138797.5 → 82226.5 (-56571, -40.758%)|93063 → 93095 (+32, 0.034%)|360 → 360 (0, 0%)|360 → 360||—|none → none|耗时改善|
|BenchmarkPluginNativeControls/Table/process|6 → 6|163764 → 134570 (-29194, -17.827%)|94905 → 94915.5 (+10.5, 0.011%)|341 → 342 (+1, 0.293%)|341 → 342||—|none → none|分配峰值增加；需复核；耗时改善|

### agentManager (5)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkAIWindowPagePaint/sessions|6 → 6|1533384.5 → 884463.5 (-648921, -42.32%)|547096.5 → 547096 (-0.5, 0%)|6242 → 6242 (0, 0%)|6242 → 6242||—|none → none|耗时改善|
|BenchmarkAIWindowPagePaint/library|6 → 6|310748 → 207915.5 (-102832.5, -33.092%)|5048 → 5048 (0, 0%)|48 → 48 (0, 0%)|48 → 48||—|none → none|耗时改善|
|BenchmarkAIWindowPagePaint/usage|6 → 6|583712 → 426508.5 (-157203.5, -26.932%)|21016 → 21016 (0, 0%)|393 → 393 (0, 0%)|393 → 393||—|none → none|耗时改善|
|BenchmarkAIWindowPagePaint/agents|6 → 6|315035 → 208847.5 (-106187.5, -33.707%)|27336 → 27336 (0, 0%)|121 → 121 (0, 0%)|121 → 121||—|none → none|耗时改善|
|BenchmarkAIWindowPagePaint/providers|6 → 6|346925.5 → 166765.5 (-180160, -51.93%)|6500 → 6500 (0, 0%)|78 → 78 (0, 0%)|78 → 78||—|none → none|耗时改善|

### terminal (30)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWritePlainText|6 → 6|339866.5 → 191039.5 (-148827, -43.79%)|1470 → 983.5 (-486.5, -33.095%)|11.5 → 7 (-4.5, -39.13%)|16 → 8|cpu-MB/s: 379.6 → 542.85 (+163.25, 43.006%); cpu-ns/op: 270016 → 187897.5 (-82118.5, -30.412%)|—|none → none|耗时改善|
|BenchmarkWriteColoredText|6 → 6|881844.5 → 575946.5 (-305898, -34.688%)|4057 → 2810.5 (-1246.5, -30.725%)|34.5 → 24 (-10.5, -30.435%)|40 → 24|cpu-MB/s: 157.25 → 211.9 (+54.65, 34.754%); cpu-ns/op: 762995 → 566343 (-196652, -25.774%)|—|none → none|耗时改善|
|BenchmarkWriteCJKText|6 → 6|1258776.5 → 855540 (-403236.5, -32.034%)|6595 → 4672 (-1923, -29.158%)|49 → 35 (-14, -28.571%)|57 → 36|cpu-MB/s: 178.6 → 234.8 (+56.2, 31.467%); cpu-ns/op: 1103373.5 → 838997 (-264376.5, -23.961%)|—|none → none|耗时改善|
|BenchmarkWriteScrollback|6 → 6|1521009 → 1221220 (-299789, -19.71%)|4640.5 → 3845 (-795.5, -17.143%)|98.5 → 81.5 (-17, -17.259%)|108 → 94|cpu-MB/s: 89.865 → 107.55 (+17.685, 19.68%); cpu-ns/op: 1434219.5 → 1198711.5 (-235508, -16.421%)|—|none → none|耗时改善|
|BenchmarkWriteScrollbackWide|6 → 6|6386576 → 4575588 (-1810988, -28.356%)|37850.5 → 26472 (-11378.5, -30.062%)|285.5 → 200 (-85.5, -29.947%)|303 → 200|cpu-MB/s: 400.75 → 537.15 (+136.4, 34.036%); cpu-ns/op: 6042223.5 → 4504983 (-1537240.5, -25.442%)|—|none → none|耗时改善|
|BenchmarkWriteFullScreenRedraw|6 → 6|13283.5 → 9803 (-3480.5, -26.202%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 208.15 → 261.4 (+53.25, 25.583%); cpu-ns/op: 12078 → 9617 (-2461, -20.376%)|—|none → none|耗时改善|
|BenchmarkWriteFullScreenRedrawStamped|6 → 6|11455.5 → 9903.5 (-1552, -13.548%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 227.95 → 258.4 (+30.45, 13.358%); cpu-ns/op: 11029 → 9730.5 (-1298.5, -11.774%)|—|none → none|阈值内/可能波动|
|BenchmarkRow|6 → 6|683.75 → 530.85 (-152.9, -22.362%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|耗时改善|
|BenchmarkOSC52ClipboardWrite|6 → 6|128.4 → 104.4 (-24, -18.692%)|16 → 16 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|耗时改善|
|BenchmarkLogicalLineNumbersLargeScrollback/live|6 → 6|67.665 → 55.245 (-12.42, -18.355%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/scrolled|6 → 6|69.97 → 57.85 (-12.12, -17.322%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/1024|6 → 6|11075170.5 → 9357636 (-1717534.5, -15.508%)|8450420.5 → 8450413 (-7.5, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 1.95 → 2.305 (+0.355, 18.205%)|—|none → none|耗时改善|
|BenchmarkDecodeImage/png/2048|6 → 6|46236658 → 36996028 (-9240630, -19.986%)|33622933 → 33622880 (-53, 0%)|23 → 23 (0, 0%)|25 → 23|MB/s: 1.79 → 2.23 (+0.44, 24.581%)|—|none → none|耗时改善|
|BenchmarkDecodeImage/jpeg/1024|6 → 6|17266345 → 13390332 (-3876013, -22.448%)|5803051.5 → 5803043 (-8.5, 0%)|12 → 12 (0, 0%)|12 → 12|MB/s: 19.885 → 25.63 (+5.745, 28.891%)|—|none → none|耗时改善|
|BenchmarkDecodeImage/jpeg/2048|6 → 6|63348021 → 52507250 (-10840771, -17.113%)|23104574 → 23104560 (-14, 0%)|13 → 13 (0, 0%)|13 → 13|MB/s: 21.655 → 26.105 (+4.45, 20.55%)|—|none → none|耗时改善|
|BenchmarkImagesUnused|6 → 6|2.056 → 1.858 (-0.198, -9.63%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkEncodeKittyKey|6 → 6|72.415 → 53.24 (-19.175, -26.479%)|32 → 32 (0, 0%)|3 → 3 (0, 0%)|3 → 3||—|none → none|阈值内/可能波动|
|BenchmarkLinksAtScrollback|6 → 6|96.22 → 77.11 (-19.11, -19.861%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollback|6 → 6|3198280 → 1815283 (-1382997, -43.242%)|4480442.5 → 4480243 (-199.5, -0.004%)|5000 → 5000 (0, 0%)|5001 → 5000||—|none → none|耗时改善|
|BenchmarkLinksScrollbackOneMatch|6 → 6|3831001.5 → 1794479 (-2036522.5, -53.159%)|4480535 → 4480305.5 (-229.5, -0.005%)|5001 → 5001 (0, 0%)|5002 → 5001||—|none → none|耗时改善|
|BenchmarkLinksResultLimit|6 → 6|7203.5 → 5839.5 (-1364, -18.935%)|1024 → 1024 (0, 0%)|16 → 16 (0, 0%)|16 → 16||—|none → none|耗时改善|
|BenchmarkLinksOSC8Scrollback|6 → 6|1012.15 → 816 (-196.15, -19.38%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|耗时改善|
|BenchmarkAppendMouse|6 → 6|31.165 → 16.935 (-14.23, -45.66%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkFillHistory|6 → 6|4648881 → 2564386 (-2084495, -44.839%)|2660639 → 2660614 (-25, -0.001%)|20166 → 20166 (0, 0%)|20166 → 20166||—|none → none|耗时改善|
|BenchmarkResizeHistory|6 → 6|3531921.5 → 2402537 (-1129384.5, -31.976%)|2672674 → 2653249.5 (-19424.5, -0.727%)|15433 → 15285 (-148, -0.959%)|15557 → 15288||—|none → none|耗时改善|
|BenchmarkSearchScrollback|6 → 6|1517346 → 1373425 (-143921, -9.485%)|278 → 277.5 (-0.5, -0.18%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkSelectedText|6 → 6|16692 → 14322 (-2370, -14.198%)|4864 → 4864 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/default|6 → 6|98.41 → 85.795 (-12.615, -12.819%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/custom|6 → 6|77.145 → 66.055 (-11.09, -14.376%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWidth|6 → 6|72.735 → 60.86 (-11.875, -16.326%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
