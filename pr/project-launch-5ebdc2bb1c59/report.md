# 依赖性能对照

Head: `5ebdc2bb1c592eb781d20fcda3dfd2bc2fa1b556` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@272c3e71bfbd5281c6c474302d6801b3de515a00` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · macOS-arm64-M4 / darwin/arm64 / Apple M4

全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。
内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。

base: [editor.txt](base/editor.txt) [workbench.txt](base/workbench.txt) [special.txt](base/special.txt) [encoding.txt](base/encoding.txt) [modules.txt](base/modules.txt) [agentManager.txt](base/agentManager.txt) [terminal.txt](base/terminal.txt) [checks.jsonl](base/checks.jsonl) [history-1.txt](base/history-1.txt) [history-2.txt](base/history-2.txt) [history-3.txt](base/history-3.txt) [history-4.txt](base/history-4.txt) [history-5.txt](base/history-5.txt) [history-6.txt](base/history-6.txt)
head: [editor.txt](head/editor.txt) [workbench.txt](head/workbench.txt) [special.txt](head/special.txt) [encoding.txt](head/encoding.txt) [modules.txt](head/modules.txt) [agentManager.txt](head/agentManager.txt) [terminal.txt](head/terminal.txt) [checks.jsonl](head/checks.jsonl) [history-1.txt](head/history-1.txt) [history-2.txt](head/history-2.txt) [history-3.txt](head/history-3.txt) [history-4.txt](head/history-4.txt) [history-5.txt](head/history-5.txt) [history-6.txt](head/history-6.txt)

[编辑器 compare](editor-compare.md) · [工作台 compare](workbench-compare.md)

- release: 未提供，未验证累计变化
- fixed: 未提供，未验证累计变化

**确定性失败 0，需复核 47**

- base: BenchmarkEditorViewPacedFrames/open-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPrepareReload/json/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewWrapSettle/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchStartup/welcome 分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/1000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/20000files allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/20000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/warm/1000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/1000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/20000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/line/4000lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/0lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/4000lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/10MiB B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/10MiB B/op 增长；需复核
- base: BenchmarkWorkbenchTypeLayers/window/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/workbench/100KiB p95-ns 增长；需复核
- base: BenchmarkWorkbenchTypeLayers/console/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/10MiB 分配峰值增加；需复核
- base: BenchmarkOpenProjectWithSyntheticBuildBackend allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkProjectTreeFirstExpand500 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Projection/5000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/10000 分配峰值增加；需复核
- base: BenchmarkChromeEditorScroll/default allocs/op 增长；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB 分配峰值增加；需复核；耗时改善
- base: BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitHistoryPage/100 allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkCoreCommand/GitCommitFiles B/op 增长；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitBlame/2000lines allocs/op 增长；需复核
- base: BenchmarkCoreCommand/GitGraph/5000 分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/100KiB 分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/1MiB B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/8MiB 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/gbk/4096/bytes 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/warm 分配峰值增加；需复核；耗时改善
- base: BenchmarkWorkspaceSearchIndex/rebuild 分配峰值增加；需复核
- base: BenchmarkSettingsPagePaint/keymap allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkPluginNativeControls/Tree/process 分配峰值增加；需复核
- base: BenchmarkWritePlainText 分配峰值增加；需复核
- base: BenchmarkWriteScrollbackWide 分配峰值增加；需复核

## base → head

`f1300cb388ba8ab3d4d4fbd72951c0cc697e8fb8` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@071597c429225f3bd34c4babaff03a6f17357c30` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · macOS-arm64-M4 / darwin/arm64 / Apple M4

查看历史 TestVcsFileHistoryLoadsPaginatesAndClears，独立测试进程峰值 RSS (B), 6 → 6：144801792 → 146210816 (+1409024, 0.973%)

确定性测试均通过：TestWheelFollowsFrameTime, TestWheelStopsAtBounds, TestWheelMotionDoesNotAllocate, TestLogViewportPrefetchesAheadOfFastScroll, TestChromeTooltipSteadyPaint, TestFindDoesNotAllocateDuringPaint

### editor (189)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|6 → 6|9397 → 8900 (-497, -5.289%)|114233.5 → 114234 (+0.5, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 10899.8 → 11509.15 (+609.35, 5.59%)|ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBuild/go/10MiB|6 → 6|683593 → 720208 (+36615, 5.356%)|11315253 → 11315251 (-2, 0%)|5897 → 5897 (0, 0%)|5897 → 5897|MB/s: 15339.2 → 14559.385 (-779.815, -5.084%)|ns≤15828640|within → within|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/100KiB|6 → 6|200.55 → 214.05 (+13.5, 6.731%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/10MiB|6 → 6|291.45 → 301.9 (+10.45, 3.586%)|2976 → 2976 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤2000; B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/100KiB|6 → 6|258 → 283.35 (+25.35, 9.826%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/10MiB|6 → 6|341.35 → 365.4 (+24.05, 7.046%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/100KiB|6 → 6|24.825 → 26.1 (+1.275, 5.136%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/10MiB|6 → 6|50.255 → 52.72 (+2.465, 4.905%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|over; scale 2.02x vs 100KiB > 2x → over; scale 2.02x vs 100KiB > 2x|已有超预算|
|BenchmarkEditorRopeViewportLines/go/100KiB|6 → 6|25135 → 27381.5 (+2246.5, 8.938%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeViewportLines/go/10MiB|6 → 6|38066.5 → 41494.5 (+3428, 9.005%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/100KiB|6 → 6|3878.5 → 3860 (-18.5, -0.477%)|106496 → 106496 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 26409.085 → 26537.285 (+128.2, 0.485%)|ns≤61200|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/10MiB|6 → 6|429116 → 438774.5 (+9658.5, 2.251%)|10493952 → 10493952 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 24443.74 → 23898.435 (-545.305, -2.231%)|ns≤5252880|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/100KiB|6 → 6|76784 → 78783.5 (+1999.5, 2.604%)|18009 → 18003.5 (-5.5, -0.031%)|54 → 54 (0, 0%)|54 → 54||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/1MiB|6 → 6|76801.5 → 78504 (+1702.5, 2.217%)|18450 → 18450 (0, 0%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/100KiB|6 → 6|72091.5 → 74178 (+2086.5, 2.894%)|17155 → 17155 (0, 0%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/1MiB|6 → 6|71987.5 → 74435 (+2447.5, 3.4%)|17608.5 → 17609 (+0.5, 0.003%)|62 → 62 (0, 0%)|62 → 62||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|6 → 6|72628.5 → 73651.5 (+1023, 1.409%)|11022.5 → 11020.5 (-2, -0.018%)|170 → 170 (0, 0%)|170 → 170||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/1MiB|6 → 6|73095.5 → 73931 (+835.5, 1.143%)|11452 → 11449.5 (-2.5, -0.022%)|174 → 174 (0, 0%)|174 → 174||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/100KiB|6 → 6|75301 → 82285 (+6984, 9.275%)|92325 → 92330 (+5, 0.005%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/10MiB|6 → 6|82303.5 → 86664 (+4360.5, 5.298%)|111604 → 111602.5 (-1.5, -0.001%)|84 → 84 (0, 0%)|84 → 84||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/100KiB|6 → 6|86617.5 → 92186 (+5568.5, 6.429%)|111875.5 → 111875 (-0.5, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|6 → 6|79893 → 82593 (+2700, 3.38%)|95586.5 → 95589.5 (+3, 0.003%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|6 → 6|77268 → 78302 (+1034, 1.338%)|110942 → 110941 (-1, -0.001%)|224 → 224 (0, 0%)|224 → 224||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/10MiB|6 → 6|68625.5 → 69892 (+1266.5, 1.846%)|101898.5 → 101899 (+0.5, 0%)|166 → 166 (0, 0%)|166 → 166||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/100KiB|6 → 6|966.8 → 988.35 (+21.55, 2.229%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|6 → 6|1031 → 1039 (+8, 0.776%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|6 → 6|986.75 → 1000.35 (+13.6, 1.378%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|6 → 6|944.4 → 962.45 (+18.05, 1.911%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|6 → 6|897.5 → 895.35 (-2.15, -0.24%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|6 → 6|892.1 → 885.45 (-6.65, -0.745%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|6 → 6|2411.5 → 2484.5 (+73, 3.027%)|2528 → 2529 (+1, 0.04%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|6 → 6|2555 → 2622 (+67, 2.622%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|6 → 6|2254 → 2327.5 (+73.5, 3.261%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|6 → 6|2400.5 → 2435 (+34.5, 1.437%)|2960 → 2960 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|6 → 6|2308 → 2371.5 (+63.5, 2.751%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|6 → 6|2396 → 2451.5 (+55.5, 2.316%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|6 → 6|34950 → 35353 (+403, 1.153%)|3089 → 3089 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|6 → 6|39795.5 → 40541.5 (+746, 1.875%)|3559 → 3560 (+1, 0.028%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/100KiB|6 → 6|39349.5 → 40296 (+946.5, 2.405%)|3106 → 3107 (+1, 0.032%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/10MiB|6 → 6|31819.5 → 32449.5 (+630, 1.98%)|3552 → 3552 (0, 0%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB|6 → 6|36371.5 → 36644 (+272.5, 0.749%)|4848 → 4848 (0, 0%)|114 → 114 (0, 0%)|114 → 114||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB|6 → 6|31930.5 → 32057 (+126.5, 0.396%)|4649 → 4649 (0, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/go/100KiB|6 → 6|1101217 → 1117614.5 (+16397.5, 1.489%)|122728 → 122728 (0, 0%)|599 → 599 (0, 0%)|599 → 599|MB/s: 93.01 → 91.65 (-1.36, -1.462%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/java/100KiB|6 → 6|1045444.5 → 1061820.5 (+16376, 1.566%)|104712 → 104712 (0, 0%)|573 → 573 (0, 0%)|573 → 573|MB/s: 97.97 → 96.455 (-1.515, -1.546%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/markdown/100KiB|6 → 6|590024.5 → 592755.5 (+2731, 0.463%)|98848 → 98849 (+1, 0.001%)|1213 → 1213 (0, 0%)|1213 → 1213|MB/s: 173.725 → 172.925 (-0.8, -0.46%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/go|6 → 6|41958.5 → 42299.5 (+341, 0.813%)|80204.5 → 80204.5 (0, 0%)|92 → 92 (0, 0%)|92 → 92||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/java|6 → 6|44249.5 → 45325 (+1075.5, 2.431%)|86364 → 86365.5 (+1.5, 0.002%)|93 → 93 (0, 0%)|93 → 93||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/markdown|6 → 6|41249 → 41681.5 (+432.5, 1.049%)|76692 → 76692 (0, 0%)|100 → 100 (0, 0%)|100 → 100||ns≤20000000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/100KiB|6 → 6|36874.5 → 38130 (+1255.5, 3.405%)|36272 → 36272 (0, 0%)|157 → 157 (0, 0%)|157 → 157||ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/10MiB|6 → 6|5235704.5 → 5264813 (+29108.5, 0.556%)|3543920 → 3543920 (0, 0%)|13853 → 13853 (0, 0%)|13853 → 13853||ns≤15828640|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|6 → 6|79314.5 → 81879 (+2564.5, 3.233%)|622976 → 622976 (0, 0%)|16 → 16 (0, 0%)|16 → 16||ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/idle|6 → 6|10950 → 10964.5 (+14.5, 0.132%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 30375 → 38750 (+8375, 27.572%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.234 → 0.234 (0, -0.043%); worst-cpu-ns: 28041.5 → 38750 (+10708.5, 38.188%); worst-ns: 37145.5 → 46249.5 (+9104, 24.509%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/busy|6 → 6|13925.5 → 13788 (-137.5, -0.987%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 76187.5 → 73354.5 (-2833, -3.718%); mutex-wait-ns: 0 → 8664 (+8664, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.235 → 0.232 (-0.003, -1.277%); worst-cpu-ns: 68875 → 44812.5 (-24062.5, -34.936%); worst-ns: 620416.5 → 172979.5 (-447437, -72.119%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/100KiB|6 → 6|283837 → 284681 (+844, 0.297%)|3260 → 3272.5 (+12.5, 0.383%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 373.5 → 373.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/10MiB|6 → 6|281200 → 285113 (+3913, 1.392%)|3958.5 → 3976 (+17.5, 0.442%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|6 → 6|283545 → 286516.5 (+2971.5, 1.048%)|3266 → 3278.5 (+12.5, 0.383%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 372.5 → 372.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|6 → 6|283642.5 → 287326 (+3683.5, 1.299%)|3969.5 → 3990 (+20.5, 0.516%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/100KiB|6 → 6|13714.5 → 13786 (+71.5, 0.521%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|6 → 6|12624 → 12743.5 (+119.5, 0.947%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|6 → 6|243629625.5 → 242983292 (-646333.5, -0.265%)|1171700 → 1176096 (+4396, 0.375%)|3013 → 3037.5 (+24.5, 0.813%)|3042 → 3045|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2194399.5 → 2246150.5 (+51751, 2.358%); paint-max-ns: 1012063 → 1145458.5 (+133395.5, 13.181%); wake-max-ns: 1902068 → 2012918 (+110850, 5.828%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/10MiB|6 → 6|243552854 → 243550000.5 (-2853.5, -0.001%)|3476680 → 3481704 (+5024, 0.145%)|3729.5 → 3733 (+3.5, 0.094%)|3749 → 3744|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2273694 → 2219901.5 (-53792.5, -2.366%); paint-max-ns: 537812.5 → 555729 (+17916.5, 3.331%); wake-max-ns: 2005917 → 2027111 (+21194, 1.057%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|6 → 6|993668020.5 → 992998062.5 (-669958, -0.067%)|3542432 → 3537472 (-4960, -0.14%)|10025 → 9999 (-26, -0.259%)|10034 → 10031|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2292902 → 2326599.5 (+33697.5, 1.47%); paint-max-ns: 590208.5 → 634020.5 (+43812, 7.423%); wake-max-ns: 2039577 → 2039764 (+187, 0.009%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|6 → 6|993524396 → 992622229 (-902167, -0.091%)|2596160 → 2591168 (-4992, -0.192%)|1222.5 → 1224 (+1.5, 0.123%)|1227 → 1260|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2264235 → 2303620 (+39385, 1.739%); paint-max-ns: 521312.5 → 525041.5 (+3729, 0.715%); wake-max-ns: 2038580 → 2043064 (+4484, 0.22%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPaint/plain/100KiB|6 → 6|10298.5 → 10359 (+60.5, 0.587%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/10MiB|6 → 6|9056 → 9125.5 (+69.5, 0.767%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/100KiB|6 → 6|17596.5 → 17769.5 (+173, 0.983%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/10MiB|6 → 6|19033.5 → 19164 (+130.5, 0.686%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/100KiB|6 → 6|13743.5 → 13790 (+46.5, 0.338%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/10MiB|6 → 6|11038.5 → 11134 (+95.5, 0.865%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/100KiB|6 → 6|16678.5 → 16798.5 (+120, 0.719%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/10MiB|6 → 6|14713 → 14839.5 (+126.5, 0.86%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/100KiB|6 → 6|14896 → 15176 (+280, 1.88%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/10MiB|6 → 6|11081 → 11155.5 (+74.5, 0.672%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/100KiB|6 → 6|13593 → 13643.5 (+50.5, 0.372%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/10MiB|6 → 6|11188.5 → 11296 (+107.5, 0.961%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/100KiB|6 → 6|13798.5 → 13831.5 (+33, 0.239%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/10MiB|6 → 6|11186 → 11280.5 (+94.5, 0.845%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/100KiB|6 → 6|3921.5 → 3940.5 (+19, 0.485%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/10MiB|6 → 6|3929 → 3956 (+27, 0.687%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/100KiB|6 → 6|27281.5 → 27269.5 (-12, -0.044%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|6 → 6|30950 → 31090 (+140, 0.452%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/100KiB|6 → 6|17429 → 17429 (0, 0%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|6 → 6|14448 → 14539 (+91, 0.63%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/100KiB|6 → 6|18427 → 18426 (-1, -0.005%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/10MiB|6 → 6|19431.5 → 19562 (+130.5, 0.672%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/100KiB|6 → 6|13918 → 13963.5 (+45.5, 0.327%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/10MiB|6 → 6|11246 → 11374 (+128, 1.138%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/100KiB|6 → 6|19017.5 → 19158 (+140.5, 0.739%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/10MiB|6 → 6|15682 → 15756 (+74, 0.472%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/100KiB|6 → 6|14521 → 14561 (+40, 0.275%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/10MiB|6 → 6|11574.5 → 11654 (+79.5, 0.687%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/100KiB|6 → 6|15674.5 → 15714.5 (+40, 0.255%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/10MiB|6 → 6|12910 → 12954 (+44, 0.341%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/100KiB|6 → 6|34252 → 34396.5 (+144.5, 0.422%)|2851 → 2856 (+5, 0.175%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/10MiB|6 → 6|27779 → 28013.5 (+234.5, 0.844%)|3279.5 → 3274 (-5.5, -0.168%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/100KiB|6 → 6|6266 → 6309 (+43, 0.686%)|1888.5 → 1888 (-0.5, -0.026%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/10MiB|6 → 6|6910.5 → 6965 (+54.5, 0.789%)|2339.5 → 2339.5 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/100KiB|6 → 6|37416 → 37405 (-11, -0.029%)|2325 → 2311 (-14, -0.602%)|8 → 8 (0, 0%)|8 → 8||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/10MiB|6 → 6|44318 → 44213.5 (-104.5, -0.236%)|2948 → 2946.5 (-1.5, -0.051%)|13 → 13 (0, 0%)|13 → 13||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/100KiB|6 → 6|280148.5 → 282981 (+2832.5, 1.011%)|3208 → 3221 (+13, 0.405%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/10MiB|6 → 6|275439 → 277711 (+2272, 0.825%)|3890 → 3897.5 (+7.5, 0.193%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/100KiB|6 → 6|397533.5 → 398385.5 (+852, 0.214%)|3716.5 → 3715 (-1.5, -0.04%)|20 → 20 (0, 0%)|20 → 20||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/10MiB|6 → 6|410363.5 → 410336 (-27.5, -0.007%)|4677.5 → 4678 (+0.5, 0.011%)|31 → 31 (0, 0%)|31 → 31||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/100KiB|6 → 6|36104.5 → 36288.5 (+184, 0.51%)|2853 → 2862 (+9, 0.315%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/10MiB|6 → 6|30440 → 30511.5 (+71.5, 0.235%)|3289 → 3292 (+3, 0.091%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/100KiB|6 → 6|26709.5 → 26857 (+147.5, 0.552%)|2845.5 → 2843.5 (-2, -0.07%)|7 → 7 (0, 0%)|7 → 7||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/10MiB|6 → 6|27607.5 → 27519.5 (-88, -0.319%)|3284 → 3282.5 (-1.5, -0.046%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/100KiB|6 → 6|28582.5 → 28789.5 (+207, 0.724%)|2833 → 2832.5 (-0.5, -0.018%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/10MiB|6 → 6|25761.5 → 25863.5 (+102, 0.396%)|3273.5 → 3276.5 (+3, 0.092%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/100KiB|6 → 6|34360.5 → 34765 (+404.5, 1.177%)|11 → 11 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/10MiB|6 → 6|27381 → 27435.5 (+54.5, 0.199%)|9 → 9 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/100KiB|6 → 6|14594 → 14689.5 (+95.5, 0.654%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/10MiB|6 → 6|13018.5 → 13104 (+85.5, 0.657%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/100KiB|6 → 6|14734.5 → 14800.5 (+66, 0.448%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/10MiB|6 → 6|14382.5 → 14410 (+27.5, 0.191%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/100KiB|6 → 6|14148 → 14203 (+55, 0.389%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/10MiB|6 → 6|11524.5 → 11559.5 (+35, 0.304%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/100KiB|6 → 6|17955 → 18062 (+107, 0.596%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/10MiB|6 → 6|19258.5 → 19277 (+18.5, 0.096%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|6 → 6|890558.5 → 905168 (+14609.5, 1.64%)|1144850.5 → 1144855.5 (+5, 0%)|666 → 666 (0, 0%)|666 → 666||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/10MiB|6 → 6|920727.5 → 936349.5 (+15622, 1.697%)|1150982 → 1150984 (+2, 0%)|727 → 727 (0, 0%)|727 → 727||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/100KiB|6 → 6|83930.5 → 84183 (+252.5, 0.301%)|123610.5 → 123610.5 (0, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/10MiB|6 → 6|84130 → 84233 (+103, 0.122%)|123478.5 → 123481.5 (+3, 0.002%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/100KiB|6 → 6|85473 → 86185 (+712, 0.833%)|123599 → 123602.5 (+3.5, 0.003%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/10MiB|6 → 6|86283.5 → 86334.5 (+51, 0.059%)|123470 → 123471 (+1, 0.001%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/100KiB|6 → 6|70860 → 71121.5 (+261.5, 0.369%)|122495.5 → 122495 (-0.5, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/10MiB|6 → 6|71423.5 → 71349 (-74.5, -0.104%)|122365.5 → 122367 (+1.5, 0.001%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/100KiB|6 → 6|89837.5 → 90006 (+168.5, 0.188%)|128161 → 128159.5 (-1.5, -0.001%)|521 → 521 (0, 0%)|521 → 521||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/10MiB|6 → 6|90392 → 90379 (-13, -0.014%)|128027 → 128026.5 (-0.5, 0%)|520 → 520 (0, 0%)|520 → 520||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/100KiB|6 → 6|102853.5 → 103272 (+418.5, 0.407%)|123136 → 123134.5 (-1.5, -0.001%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/10MiB|6 → 6|104004 → 103822.5 (-181.5, -0.175%)|123136 → 123137 (+1, 0.001%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/mixed/100KiB|6 → 6|93850 → 93916 (+66, 0.07%)|125389 → 125392.5 (+3.5, 0.003%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/mixed/10MiB|6 → 6|94253 → 94350 (+97, 0.103%)|125391.5 → 125393 (+1.5, 0.001%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/100KiB|6 → 6|107041 → 109472 (+2431, 2.271%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 956.89 → 935.64 (-21.25, -2.221%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/10MiB|6 → 6|5073863 → 5088302 (+14439, 0.285%)|11504016 → 11503978.5 (-37.5, 0%)|5907 → 5907 (0, 0%)|5907 → 5907|MB/s: 2066.625 → 2060.76 (-5.865, -0.284%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/100KiB|6 → 6|102048 → 103357 (+1309, 1.283%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 1003.645 → 990.935 (-12.71, -1.266%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/10MiB|6 → 6|4693574 → 4728124.5 (+34550.5, 0.736%)|11495492.5 → 11495457.5 (-35, 0%)|5904 → 5904 (0, 0%)|5904 → 5904|MB/s: 2234.08 → 2217.75 (-16.33, -0.731%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 → 6|123880.5 → 195957 (+72076.5, 58.182%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 826.94 → 522.775 (-304.165, -36.782%)|ns≤1512000|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/json/10MiB|6 → 6|12756976 → 12800062.5 (+43086.5, 0.338%)|11307904 → 11307904 (0, 0%)|5836 → 5836 (0, 0%)|5836 → 5836|MB/s: 821.97 → 819.205 (-2.765, -0.336%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/100KiB|6 → 6|80765.5 → 78408.5 (-2357, -2.918%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1269.18 → 1307.295 (+38.115, 3.003%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/10MiB|6 → 6|3576202.5 → 3464320 (-111882.5, -3.129%)|11434457.5 → 11434464 (+6.5, 0%)|5993 → 5993 (0, 0%)|5993 → 5993|MB/s: 2932.12 → 3026.805 (+94.685, 3.229%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/100KiB|6 → 6|39467 → 39918 (+451, 1.143%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 2596.08 → 2566.75 (-29.33, -1.13%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/10MiB|6 → 6|2314897 → 2298488.5 (-16408.5, -0.709%)|11380110 → 11380106 (-4, 0%)|6007 → 6007 (0, 0%)|6007 → 6007|MB/s: 4529.93 → 4562.07 (+32.14, 0.71%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/100KiB|6 → 6|64193 → 65260 (+1067, 1.662%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1595.965 → 1569.85 (-26.115, -1.636%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/10MiB|6 → 6|3441893.5 → 3488715 (+46821.5, 1.36%)|11402412 → 11402471.5 (+59.5, 0.001%)|6005 → 6005 (0, 0%)|6005 → 6005|MB/s: 3046.54 → 3005.65 (-40.89, -1.342%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/100KiB|6 → 6|58804.5 → 58484.5 (-320, -0.544%)|256 → 255 (-1, -0.391%)|15 → 15 (0, 0%)|15 → 15||ns≤1153600|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/10MiB|6 → 6|17365.5 → 17421.5 (+56, 0.322%)|152 → 151 (-1, -0.658%)|9 → 9 (0, 0%)|9 → 9||ns≤16728640|within → within|阈值内/可能波动|
|BenchmarkEditorViewMemory/go/100KiB|6 → 6|1403445.5 → 1388470.5 (-14975, -1.067%)|244837 → 244835.5 (-1.5, -0.001%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77872 → 77872 (0, 0%); retained/text-byte: 0.76 → 0.76 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/go/10MiB|6 → 6|6600547.5 → 6694410 (+93862.5, 1.422%)|11634478 → 11634465.5 (-12.5, 0%)|6460 → 6460 (0, 0%)|6460 → 6460|retained-B: 923192 → 923136 (-56, -0.006%); retained/text-byte: 0.088 → 0.088 (0, -0.006%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/100KiB|6 → 6|1383299.5 → 1458110 (+74810.5, 5.408%)|243747 → 243750.5 (+3.5, 0.001%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77792 → 77792 (0, 0%); retained/text-byte: 0.759 → 0.759 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/10MiB|6 → 6|14214293 → 14448747 (+234454, 1.649%)|11437281.5 → 11437278.5 (-3, 0%)|6389 → 6389 (0, 0%)|6389 → 6389|retained-B: 727088 → 727088 (0, 0%); retained/text-byte: 0.069 → 0.069 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/100KiB|6 → 6|1361907 → 1373050 (+11143, 0.818%)|249508.5 → 249507.5 (-1, 0%)|630 → 630 (0, 0%)|630 → 630|retained-B: 80256 → 80256 (0, 0%); retained/text-byte: 0.783 → 0.783 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/10MiB|6 → 6|4963898.5 → 5023000 (+59101.5, 1.191%)|11569493.5 → 11569501 (+7.5, 0%)|6552 → 6552 (0, 0%)|6552 → 6552|retained-B: 855872 → 855872 (0, 0%); retained/text-byte: 0.082 → 0.082 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/100KiB|6 → 6|1348683 → 1382492 (+33809, 2.507%)|246721.5 → 246724 (+2.5, 0.001%)|626 → 626 (0, 0%)|626 → 626|retained-B: 78624 → 78624 (0, 0%); retained/text-byte: 0.767 → 0.767 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/10MiB|6 → 6|5009302.5 → 5031710.5 (+22408, 0.447%)|11534776 → 11534769.5 (-6.5, 0%)|6561 → 6561 (0, 0%)|6561 → 6561|retained-B: 822320 → 822320 (0, 0%); retained/text-byte: 0.078 → 0.078 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB|6 → 6|7592234.5 → 7637027 (+44792.5, 0.59%)|932195.5 → 932207.5 (+12, 0.001%)|2792 → 2792 (0, 0%)|2792 → 2792|edit-delta-B/doc: 188799 → 188797.5 (-1.5, -0.001%); retained-B: 367600.5 → 367604 (+3.5, 0.001%); retained/text-byte: 3.589 → 3.589 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB|6 → 6|70010750 → 70086632 (+75882, 0.108%)|3670354.5 → 3670373 (+18.5, 0.001%)|2810 → 2810 (0, 0%)|2810 → 2810|edit-delta-B/doc: 1479032 → 1479032 (0, 0%); retained-B: 1683789 → 1683808 (+19, 0.001%); retained/text-byte: 16.44 → 16.44 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB|6 → 6|2614302.5 → 2593344.5 (-20958, -0.802%)|2896122 → 2896122 (0, 0%)|1230 → 1230 (0, 0%)|1230 → 1230|edit-delta-B/doc: 920863.5 → 920865.5 (+2, 0%); retained-B: 997224 → 997224.5 (+0.5, 0%); retained/text-byte: 9.736 → 9.736 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB|6 → 6|5013384.5 → 4992666 (-20718.5, -0.413%)|5704571 → 5704561.5 (-9.5, 0%)|1263 → 1263 (0, 0%)|1263 → 1263|edit-delta-B/doc: 2235699.5 → 2235693.5 (-6, 0%); retained-B: 2369446.5 → 2369436.5 (-10, 0%); retained/text-byte: 23.13 → 23.13 (0, 0%)|retained-B≤2250752|over; retained-B 2.26 MiB > 2.15 MiB (+5%) → over; retained-B 2.26 MiB > 2.15 MiB (+5%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB|6 → 6|2305225 → 2436496 (+131271, 5.694%)|1584065 → 1584065 (0, 0%)|953 → 953 (0, 0%)|953 → 953|edit-delta-B/doc: 353533.5 → 353535 (+1.5, 0%); retained-B: 534817 → 534775 (-42, -0.008%); retained/text-byte: 5.222 → 5.221 (-0.001, -0.01%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB|6 → 6|4203690.5 → 4233293.5 (+29603, 0.704%)|4374876.5 → 4374880 (+3.5, 0%)|984 → 984 (0, 0%)|984 → 984|edit-delta-B/doc: 1662361 → 1662363 (+2, 0%); retained-B: 1900189 → 1900154.5 (-34.5, -0.002%); retained/text-byte: 18.55 → 18.55 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB|6 → 6|2365760 → 2315753.5 (-50006.5, -2.114%)|1576832 → 1576834 (+2, 0%)|936 → 936 (0, 0%)|936 → 936|edit-delta-B/doc: 463966.5 → 463967 (+0.5, 0%); retained-B: 540325 → 540331.5 (+6.5, 0.001%); retained/text-byte: 5.275 → 5.275 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB|6 → 6|4495226 → 4501648 (+6422, 0.143%)|4381216.5 → 4381219 (+2.5, 0%)|969 → 969 (0, 0%)|969 → 969|edit-delta-B/doc: 1777534 → 1777529 (-5, 0%); retained-B: 1911263 → 1911268.5 (+5.5, 0%); retained/text-byte: 18.66 → 18.66 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB|6 → 6|3381043 → 3423579.5 (+42536.5, 1.258%)|2723697.5 → 2723705 (+7.5, 0%)|2286 → 2286 (0, 0%)|2286 → 2286|after-close-B: 40.57 → 43.635 (+3.065, 7.555%); edit-delta-B/doc: 232870 → 232871 (+1, 0%); retained-B: 381942 → 381941 (-1, 0%); retained/text-byte: 3.729 → 3.729 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB|6 → 6|6068761 → 6005827 (-62934, -1.037%)|11013836.5 → 11013844 (+7.5, 0%)|2349 → 2349 (0, 0%)|2349 → 2349|after-close-B: 66.945 → 67.485 (+0.54, 0.807%); edit-delta-B/doc: 1533351.5 → 1533350.5 (-1, 0%); retained-B: 2597219 → 2597219 (0, 0%); retained/text-byte: 25.36 → 25.36 (0, 0%)|retained-B≤2250752|over; retained-B 2.48 MiB > 2.15 MiB (+15%) → over; retained-B 2.48 MiB > 2.15 MiB (+15%)|已有超预算|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|6 → 6|14025006.5 → 14087936.5 (+62930, 0.449%)|12452810.5 → 12452807 (-3.5, 0%)|9714 → 9714 (0, 0%)|9714 → 9714|edit-delta-B/doc: 219999 → 220004 (+5, 0.002%); retained-B: 10982056.5 → 10959974.5 (-22082, -0.201%); retained/text-byte: 1.047 → 1.045 (-0.002, -0.191%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|6 → 6|75342569.5 → 75115479 (-227090.5, -0.301%)|15190959.5 → 15190965 (+5.5, 0%)|9732 → 9732 (0, 0%)|9732 → 9732|edit-delta-B/doc: 1510856 → 1510856 (0, 0%); retained-B: 9487933 → 9487933 (0, 0%); retained/text-byte: 0.905 → 0.905 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|6 → 6|96161347.5 → 91942916.5 (-4218431, -4.387%)|270095306.5 → 270095286.5 (-20, 0%)|53683 → 53683 (0, 0%)|53684 → 53684|edit-delta-B/doc: 44646560 → 44646560 (0, 0%); retained-B: 45568181 → 45568200 (+19, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|6 → 6|96066354.5 → 95407305.5 (-659049, -0.686%)|272903753 → 272903751.5 (-1.5, 0%)|53716 → 53716 (0, 0%)|53716 → 53716|edit-delta-B/doc: 45961392 → 45961410.5 (+18.5, 0%); retained-B: 46940370.5 → 46940389 (+18.5, 0%); retained/text-byte: 4.477 → 4.477 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|6 → 6|50713593.5 → 51506718.5 (+793125, 1.564%)|140888028 → 140888052 (+24, 0%)|30112 → 30112 (0, 0%)|30112 → 30112|edit-delta-B/doc: 33491408 → 33491408 (0, 0%); retained-B: 42283472 → 42283500 (+28, 0%); retained/text-byte: 4.032 → 4.032 (0, 0%)|retained-B≤17825792|over; retained-B 40.3 MiB > 17 MiB (+137%) → over; retained-B 40.3 MiB > 17 MiB (+137%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB|6 → 6|53488948 → 53156646 (-332302, -0.621%)|143678650 → 143678674 (+24, 0%)|30142 → 30143 (+1, 0.003%)|30144 → 30143|edit-delta-B/doc: 34800144 → 34800144 (0, 0%); retained-B: 43649568 → 43649596 (+28, 0%); retained/text-byte: 4.163 → 4.163 (0, 0%)|retained-B≤17825792|over; retained-B 41.6 MiB > 17 MiB (+145%) → over; retained-B 41.6 MiB > 17 MiB (+145%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB|6 → 6|51396187.5 → 51790020.5 (+393833, 0.766%)|140875800 → 140875820 (+20, 0%)|30087 → 30087 (0, 0%)|30087 → 30087|edit-delta-B/doc: 44644416 → 44644416 (0, 0%); retained-B: 45565824 → 45565838 (+14, 0%); retained/text-byte: 4.345 → 4.345 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|6 → 6|53795823 → 54793875 (+998052, 1.855%)|143680016 → 143680006 (-10, 0%)|30120 → 30119.5 (-0.5, -0.002%)|30120 → 30120|edit-delta-B/doc: 45957888 → 45957888 (0, 0%); retained-B: 46936684 → 46936670 (-14, 0%); retained/text-byte: 4.476 → 4.476 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|6 → 6|83790034.5 → 83366659.5 (-423375, -0.505%)|228763295.5 → 228763261 (-34.5, 0%)|54792.5 → 54792 (-0.5, -0.001%)|54805 → 54793|after-close-B: 786.65 → 786.65 (0, 0%); edit-delta-B/doc: 22323525 → 22323525 (0, 0%); retained-B: 30242849.5 → 30242843 (-6.5, 0%); retained/text-byte: 2.884 → 2.884 (0, 0%)|retained-B≤17825792|over; retained-B 28.8 MiB > 17 MiB (+70%) → over; retained-B 28.8 MiB > 17 MiB (+70%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|6 → 6|86962965 → 87501701.5 (+538736.5, 0.62%)|237053447.5 → 237051578 (-1869.5, -0.001%)|54856 → 54843 (-13, -0.024%)|54868 → 54855|after-close-B: 805.3 → 768 (-37.3, -4.632%); edit-delta-B/doc: 23624005 → 23624005 (0, 0%); retained-B: 32458130.5 → 32458107.5 (-23, 0%); retained/text-byte: 3.095 → 3.095 (0, 0%)|retained-B≤17825792|over; retained-B 31 MiB > 17 MiB (+82%) → over; retained-B 31 MiB > 17 MiB (+82%)|已有超预算|
|BenchmarkEditorViewReload/go/100KiB|6 → 6|143.75 → 141.95 (-1.8, -1.252%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewReload/go/10MiB|6 → 6|176.9 → 176.15 (-0.75, -0.424%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|6 → 6|279423.5 → 285230 (+5806.5, 2.078%)|206479.5 → 207147.5 (+668, 0.324%)|632.5 → 635 (+2.5, 0.395%)|635 → 636|frames: 1 → 1 (0, 0%); gc-pause-max-ns: 55145.5 → 108500 (+53354.5, 96.752%); max-cpu-ns: 376395.5 → 410062.5 (+33667, 8.945%); mutex-wait-ns: 656508 → 691308 (+34800, 5.301%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 373062 → 387833.5 (+14771.5, 3.96%); worst-ns: 457979 → 520271 (+62292, 13.601%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWrapSettle/10MiB|6 → 6|7199130.5 → 7045719.5 (-153411, -2.131%)|2633017.5 → 2632588.5 (-429, -0.016%)|2206.5 → 2206 (-0.5, -0.023%)|2210 → 2208|frames: 383.35 → 369.55 (-13.8, -3.6%); gc-pause-max-ns: 80249.5 → 89833 (+9583.5, 11.942%); max-cpu-ns: 211583.5 → 202187 (-9396.5, -4.441%); mutex-wait-ns: 225336 → 241992 (+16656, 7.392%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 191812.5 → 200041.5 (+8229, 4.29%); worst-ns: 246708.5 → 220313 (-26395.5, -10.699%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|6 → 6|343820 → 346975.5 (+3155.5, 0.918%)|203315 → 203126 (-189, -0.093%)|627 → 626 (-1, -0.159%)|627 → 627|p99-ns: 327416.5 → 325375 (-2041.5, -0.624%); worst-ns: 565646 → 542124.5 (-23521.5, -4.158%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|6 → 6|2809999.5 → 2804023.5 (-5976, -0.213%)|284845 → 284820 (-25, -0.009%)|616 → 616 (0, 0%)|617 → 617|p99-ns: 178083 → 198875 (+20792, 11.675%); worst-ns: 178083 → 198875 (+20792, 11.675%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|6 → 6|162046 → 166994.5 (+4948.5, 3.054%)|638 → 638 (0, 0%)|30 → 30 (0, 0%)|30 → 30|p99-ns: 215375.5 → 222187.5 (+6812, 3.163%); worst-ns: 282562.5 → 275375 (-7187.5, -2.544%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|6 → 6|44210 → 44784.5 (+574.5, 1.299%)|622 → 621.5 (-0.5, -0.08%)|29 → 29 (0, 0%)|30 → 29|p99-ns: 51542 → 51521.5 (-20.5, -0.04%); worst-ns: 125625 → 120853.5 (-4771.5, -3.798%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|6 → 6|52940 → 53730 (+790, 1.492%)|5318.5 → 5319.5 (+1, 0.019%)|72.5 → 75 (+2.5, 3.448%)|76 → 77|p99-ns: 74083.5 → 76604 (+2520.5, 3.402%); worst-ns: 219666.5 → 238521 (+18854.5, 8.583%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 → 6|48213.5 → 49498 (+1284.5, 2.664%)|7338 → 7379 (+41, 0.559%)|70.5 → 71 (+0.5, 0.709%)|71 → 71|p99-ns: 96625 → 94250 (-2375, -2.458%); worst-ns: 296542 → 324333.5 (+27791.5, 9.372%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump/100KiB|6 → 6|46512 → 46132.5 (-379.5, -0.816%)|2141.5 → 2156 (+14.5, 0.677%)|15 → 15 (0, 0%)|15 → 15|p99-ns: 68187.5 → 70229.5 (+2042, 2.995%); worst-ns: 161125 → 178291.5 (+17166.5, 10.654%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump/10MiB|6 → 6|33736 → 33990 (+254, 0.753%)|2822 → 2814.5 (-7.5, -0.266%)|13 → 13 (0, 0%)|13 → 13|p99-ns: 45062.5 → 44708.5 (-354, -0.786%); worst-ns: 141000 → 146812.5 (+5812.5, 4.122%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/100KiB|6 → 6|35819 → 35768.5 (-50.5, -0.141%)|3881 → 3788.5 (-92.5, -2.383%)|30 → 29 (-1, -3.333%)|32 → 32|p99-ns: 54875.5 → 53854 (-1021.5, -1.861%); worst-ns: 134083.5 → 137145.5 (+3062, 2.284%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/10MiB|6 → 6|29758.5 → 29748 (-10.5, -0.035%)|3826 → 3824.5 (-1.5, -0.039%)|30 → 30 (0, 0%)|30 → 30|p99-ns: 47416.5 → 48125.5 (+709, 1.495%); worst-ns: 124708 → 122416.5 (-2291.5, -1.837%)|—|none → none|阈值内/可能波动|

### workbench (36)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWorkbenchStartup/welcome|6 → 6|6290562 → 6154793 (-135769, -2.158%)|2381165.5 → 2382191.5 (+1026, 0.043%)|1376.5 → 1382.5 (+6, 0.436%)|1492 → 1563||ns≤50000000|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 → 6|6733115.5 → 6583600.5 (-149515, -2.221%)|4597271.5 → 4752791 (+155519.5, 3.383%)|1383 → 1414.5 (+31.5, 2.278%)|1587 → 1603||ns≤10000000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 → 6|6723421 → 7320146.5 (+596725.5, 8.875%)|4595036.5 → 4797517.5 (+202481, 4.407%)|1387 → 1445.5 (+58.5, 4.218%)|1428 → 1975||ns≤10000000; scale≤1.5|within → within|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|6 → 6|1419707 → 1415029 (-4678, -0.33%)|146810 → 146507.5 (-302.5, -0.206%)|688 → 686 (-2, -0.291%)|709 → 687||ns≤16600000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|6 → 6|1425857 → 1428181 (+2324, 0.163%)|231342.5 → 231646.5 (+304, 0.131%)|1039 → 1041.5 (+2.5, 0.241%)|9136 → 4943||ns≤16600000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 → 6|1545564.5 → 1628207 (+82642.5, 5.347%)|124562 → 136470 (+11908, 9.56%)|753 → 811.5 (+58.5, 7.769%)|800 → 921||ns≤2000000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 → 6|1632680.5 → 1579699.5 (-52981, -3.245%)|228179 → 218962 (-9217, -4.039%)|1129 → 1135.5 (+6.5, 0.576%)|1501 → 1152||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 → 6|303407.5 → 280287 (-23120.5, -7.62%)|13439.5 → 13455.5 (+16, 0.119%)|88 → 88 (0, 0%)|94 → 97||ns≤1000000; B≤65536; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 → 6|297756.5 → 284300 (-13456.5, -4.519%)|30466.5 → 30314 (-152.5, -0.501%)|157.5 → 157.5 (0, 0%)|160 → 204||ns≤1000000; B≤65536; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/1000files|6 → 6|9439521.5 → 5466847 (-3972674.5, -42.086%)|37588 → 37192.5 (-395.5, -1.052%)|327 → 323 (-4, -1.223%)|462 → 858||ns≤50000000; scale≤4|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/cold/1000files|6 → 6|16120253 → 16165005 (+44752, 0.278%)|38255.5 → 47522.5 (+9267, 24.224%)|345.5 → 423 (+77.5, 22.431%)|461 → 1108||ns≤1000000000; scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/20000files|6 → 6|51131026 → 51421630 (+290604, 0.568%)|110792 → 110017 (-775, -0.7%)|628 → 622 (-6, -0.955%)|642 → 627||ns≤50000000; scale≤4|over; time 51.1 ms > 50 ms (+2%); scale 5.42x vs 1000files > 4x → over; time 51.4 ms > 50 ms (+3%); scale 9.41x vs 1000files > 4x|已有超预算|
|BenchmarkWorkbenchSearch/cold/20000files|6 → 6|182584229.5 → 184962833 (+2378603.5, 1.303%)|109764 → 112892 (+3128, 2.85%)|626.5 → 632 (+5.5, 0.878%)|636 → 650||ns≤1000000000; scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|6 → 6|232584.5 → 236208.5 (+3624, 1.558%)|7633 → 6486.5 (-1146.5, -15.02%)|106.5 → 107 (+0.5, 0.469%)|110 → 108|MB/s: 0.32 → 0.31 (-0.01, -3.125%)|ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/line/4000lines|6 → 6|242515 → 248095.5 (+5580.5, 2.301%)|10073.5 → 10102.5 (+29, 0.288%)|135 → 136 (+1, 0.741%)|135 → 136|MB/s: 0.305 → 0.3 (-0.005, -1.639%)|ns≤1000000; B≤65536; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 → 6|1957385 → 2094002.5 (+136617.5, 6.98%)|1080339 → 1076703 (-3636, -0.337%)|2884.5 → 2904.5 (+20, 0.693%)|2905 → 2911|MB/s: 33.505 → 31.325 (-2.18, -6.506%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|6 → 6|2002036 → 2099906 (+97870, 4.889%)|1094715.5 → 1095348 (+632.5, 0.058%)|2869.5 → 2883 (+13.5, 0.47%)|2872 → 2897|MB/s: 32.755 → 31.235 (-1.52, -4.641%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|6 → 6|231006.5 → 241266.5 (+10260, 4.441%)|7120 → 6784.5 (-335.5, -4.712%)|103 → 101.5 (-1.5, -1.456%)|103 → 102||ns≤1000000; B≤65536|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/plain/100KiB|6 → 6|764875 → 785317.5 (+20442.5, 2.673%)|11416.5 → 12128 (+711.5, 6.232%)|153.5 → 156.5 (+3, 1.954%)|161 → 163||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/10MiB|6 → 6|748589 → 756326.5 (+7737.5, 1.034%)|44911.5 → 45814.5 (+903, 2.011%)|141.5 → 148.5 (+7, 4.947%)|152 → 157||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/100KiB|6 → 6|768186.5 → 801162.5 (+32976, 4.293%)|12164 → 11419 (-745, -6.125%)|162.5 → 158 (-4.5, -2.769%)|168 → 165||ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpoint/10MiB|6 → 6|746090 → 758672.5 (+12582.5, 1.686%)|44226 → 46457.5 (+2231.5, 5.046%)|144 → 152.5 (+8.5, 5.903%)|145 → 154||ns≤1000000; B≤131072; scale≤2|within → within|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|6 → 6|786776 → 816124 (+29348, 3.73%)|13867.5 → 13716.5 (-151, -1.089%)|184.5 → 183 (-1.5, -0.813%)|193 → 184||ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|6 → 6|773041 → 777479 (+4438, 0.574%)|49382.5 → 48449.5 (-933, -1.889%)|173 → 172 (-1, -0.578%)|181 → 181||ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 → 6|837985 → 796932 (-41053, -4.899%)|13854.5 → 14284.5 (+430, 3.104%)|183.5 → 184.5 (+1, 0.545%)|193 → 193||ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 → 6|810323 → 778992.5 (-31330.5, -3.866%)|14772 → 49089.5 (+34317.5, 232.315%)|181 → 176.5 (-4.5, -2.486%)|181 → 181||ns≤1000000; B≤131072; scale≤2|within → within|B/op 增长；需复核|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 → 6|73739.5 → 72108 (-1631.5, -2.213%)|6086.5 → 6201 (+114.5, 1.881%)|49.5 → 53 (+3.5, 7.071%)|59 → 61|dispatch-ns/op: 5508 → 4531.5 (-976.5, -17.729%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 25.995 → 23.87 (-2.125, -8.175%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 95229 → 85666.5 (-9562.5, -10.042%); paint-ns/op: 53258.5 → 53381 (+122.5, 0.23%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 14908.5 → 14070 (-838.5, -5.624%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 → 6|55974 → 53218 (-2756, -4.924%)|3941.5 → 3932 (-9.5, -0.241%)|23 → 23 (0, 0%)|24 → 23|dispatch-ns/op: 6121.5 → 5417 (-704.5, -11.509%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 22.67 → 23.18 (+0.51, 2.25%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 71000 → 63833.5 (-7166.5, -10.094%); paint-ns/op: 35319 → 33869.5 (-1449.5, -4.104%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 14462 → 13752.5 (-709.5, -4.906%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|6 → 6|769061 → 794526 (+25465, 3.311%)|12226 → 11923.5 (-302.5, -2.474%)|164.5 → 162.5 (-2, -1.216%)|167 → 167|dispatch-ns/op: 7934.5 → 8180.5 (+246, 3.1%); hits/frame: 55 → 57 (+2, 3.636%); late-ns/op: 230178 → 240091.5 (+9913.5, 4.307%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 557895.5 → 643791.5 (+85896, 15.396%); paint-ns/op: 409274.5 → 419381 (+10106.5, 2.469%); paints/op: 1.013 → 1.016 (+0.003, 0.296%); publish-ns/op: 120771 → 126243 (+5472, 4.531%); rects/frame: 41 → 40 (-1, -2.439%); texts/frame: 80 → 81 (+1, 1.25%)|ns≤1000000; B≤131072; scale≤2|within → within|p95-ns 增长；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|6 → 6|753265 → 763061.5 (+9796.5, 1.301%)|12080 → 12101 (+21, 0.174%)|152 → 152 (0, 0%)|154 → 153|dispatch-ns/op: 8583.5 → 8104 (-479.5, -5.586%); hits/frame: 55 → 57 (+2, 3.636%); late-ns/op: 227609 → 232731.5 (+5122.5, 2.251%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 556125 → 559271 (+3146, 0.566%); paint-ns/op: 398616 → 400465.5 (+1849.5, 0.464%); paints/op: 1.01 → 1.01 (0, 0%); publish-ns/op: 118806.5 → 121470 (+2663.5, 2.242%); rects/frame: 40.5 → 40.5 (0, 0%); texts/frame: 80 → 81 (+1, 1.25%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 → 6|776637.5 → 791777.5 (+15140, 1.949%)|21450 → 21529.5 (+79.5, 0.371%)|287.5 → 289 (+1.5, 0.522%)|289 → 291|dispatch-ns/op: 7054.5 → 7572 (+517.5, 7.336%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 286943.5 → 295549.5 (+8606, 2.999%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 512125.5 → 515916.5 (+3791, 0.74%); paint-ns/op: 340473 → 344864.5 (+4391.5, 1.29%); paints/op: 1.01 → 1.01 (0, 0%); publish-ns/op: 141628 → 144204 (+2576, 1.819%); rects/frame: 38.5 → 39 (+0.5, 1.299%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 → 6|812723 → 774981.5 (-37741.5, -4.644%)|19899 → 20618 (+719, 3.613%)|269 → 273 (+4, 1.487%)|278 → 278|dispatch-ns/op: 9093.5 → 7436 (-1657.5, -18.227%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 307731.5 → 292763 (-14968.5, -4.864%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 598125 → 502000.5 (-96124.5, -16.071%); paint-ns/op: 347309.5 → 331780.5 (-15529, -4.471%); paints/op: 1.007 → 1.007 (0, 0%); publish-ns/op: 148466.5 → 142482 (-5984.5, -4.031%); rects/frame: 39 → 39 (0, 0%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 → 6|839896 → 812397 (-27499, -3.274%)|25710 → 25075 (-635, -2.47%)|326 → 321 (-5, -1.534%)|332 → 322|dispatch-ns/op: 8777.5 → 7342 (-1435.5, -16.354%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 303651.5 → 297705 (-5946.5, -1.958%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 649000 → 514187.5 (-134812.5, -20.772%); paint-ns/op: 355759.5 → 343054 (-12705.5, -3.571%); paints/op: 1.01 → 1.007 (-0.004, -0.346%); publish-ns/op: 146064 → 143407 (-2657, -1.819%); rects/frame: 38.5 → 40 (+1.5, 3.896%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 → 6|787752 → 797068.5 (+9316.5, 1.183%)|24336 → 23522 (-814, -3.345%)|305 → 301.5 (-3.5, -1.148%)|309 → 310|dispatch-ns/op: 7324 → 7097.5 (-226.5, -3.093%); hits/frame: 68 → 71 (+3, 4.412%); late-ns/op: 289542.5 → 295525 (+5982.5, 2.066%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 496021 → 498083.5 (+2062.5, 0.416%); paint-ns/op: 328490 → 331247 (+2757, 0.839%); paints/op: 1.008 → 1.007 (-0.002, -0.149%); publish-ns/op: 140277 → 142403 (+2126, 1.516%); rects/frame: 38.5 → 39.5 (+1, 2.597%); texts/frame: 72 → 73 (+1, 1.389%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/10turns|6 → 6|488595.5 → 496713 (+8117.5, 1.661%)|116243 → 115834 (-409, -0.352%)|292 → 292 (0, 0%)|294 → 294||ns≤1000000; B≤131072; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchAgentStream/delta/400turns|6 → 6|4048449 → 3933132 (-115317, -2.848%)|5523558.5 → 5388342.5 (-135216, -2.448%)|2946.5 → 2945 (-1.5, -0.051%)|2952 → 2949||ns≤1000000; B≤131072; scale≤1.5|over; time 4.05 ms > 1 ms (+305%); B/op 5.27 MiB > 128 KiB (+4114%); scale 8.29x vs 10turns > 1.5x → over; time 3.93 ms > 1 ms (+293%); B/op 5.14 MiB > 128 KiB (+4011%); scale 7.92x vs 10turns > 1.5x|已有超预算|

### special (34)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 → 6|7578440 → 7607671 (+29231, 0.386%)|5021385 → 5043189.5 (+21804.5, 0.434%)|2849.5 → 2939.5 (+90, 3.158%)|4424 → 4534||—|none → none|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkProjectTreeFirstExpand500|6 → 6|5440725.5 → 5157557.5 (-283168, -5.205%)|17448330.5 → 15828822 (-1619508.5, -9.282%)|3983 → 3967 (-16, -0.402%)|4022 → 4049||—|none → none|分配峰值增加；需复核|
|BenchmarkProjectTreeResize1000|6 → 6|352156 → 353629 (+1473, 0.418%)|9012.5 → 9002 (-10.5, -0.117%)|79 → 79 (0, 0%)|79 → 79||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitPaint/1000changes|6 → 6|269605.5 → 263757.5 (-5848, -2.169%)|7056 → 7056 (0, 0%)|131 → 131 (0, 0%)|131 → 131||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitScroll/1000changes|6 → 6|321838.5 → 314694.5 (-7144, -2.22%)|11172 → 11172 (0, 0%)|139 → 139 (0, 0%)|139 → 139||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffPaint/5000lines|6 → 6|434297 → 423972.5 (-10324.5, -2.377%)|7616 → 7616 (0, 0%)|155 → 155 (0, 0%)|155 → 155||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffScroll/5000lines|6 → 6|487853.5 → 463412 (-24441.5, -5.01%)|8112 → 8112 (0, 0%)|157 → 157 (0, 0%)|157 → 157||—|none → none|阈值内/可能波动|
|BenchmarkVcsChangeLists/Paint/1000changes|6 → 6|276388.5 → 267225.5 (-9163, -3.315%)|4432 → 4440 (+8, 0.181%)|79 → 79 (0, 0%)|79 → 79||—|none → none|阈值内/可能波动|
|BenchmarkVcsChangeLists/Scroll/1000changes|6 → 6|326741 → 315915.5 (-10825.5, -3.313%)|11692 → 11700 (+8, 0.068%)|91 → 91 (0, 0%)|91 → 91||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/1000|6 → 6|5744132 → 5452958.5 (-291173.5, -5.069%)|2529389 → 2496334 (-33055, -1.307%)|12064 → 12062 (-2, -0.017%)|12066 → 12064||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/1000|6 → 6|5978957 → 5707195 (-271762, -4.545%)|2889208 → 2882547.5 (-6660.5, -0.231%)|12254.5 → 12253 (-1.5, -0.012%)|12257 → 12256|publish-ns/op: 6369 → 3192.5 (-3176.5, -49.874%)|—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/5000|6 → 6|26908242.5 → 25918966 (-989276.5, -3.676%)|13656813 → 13857623 (+200810, 1.47%)|55733 → 55732 (-1, -0.002%)|55736 → 55737||—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/5000|6 → 6|27391880 → 26383661.5 (-1008218.5, -3.681%)|15280822 → 15483385 (+202563, 1.326%)|55824.5 → 55826.5 (+2, 0.004%)|55830 → 55828|publish-ns/op: 8026 → 5693 (-2333, -29.068%)|—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/10000|6 → 6|53999698 → 51059437.5 (-2940260.5, -5.445%)|31278834 → 31279504 (+670, 0.002%)|110364 → 110365 (+1, 0.001%)|110366 → 110366||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/10000|6 → 6|54741916 → 53094088.5 (-1647827.5, -3.01%)|33699854 → 33700466 (+612, 0.002%)|110490 → 110490 (0, 0%)|110490 → 110491|publish-ns/op: 7500 → 5963.5 (-1536.5, -20.487%)|—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogSteady/Rows10k/query=|6 → 6|24.385 → 23.82 (-0.565, -2.317%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=topic09|6 → 6|24.24 → 23.66 (-0.58, -2.393%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Selection10k|6 → 6|233.8 → 224.75 (-9.05, -3.871%)|272 → 272 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|6 → 6|347844 → 334099 (-13745, -3.951%)|5096 → 5103 (+7, 0.137%)|80 → 80 (0, 0%)|84 → 83||—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/wheel/10MiB|6 → 6|549024 → 491204.5 (-57819.5, -10.531%)|5735.5 → 5705.5 (-30, -0.523%)|98 → 98 (0, 0%)|120 → 119|p99-ns: 817354 → 640604 (-176750, -21.625%); worst-ns: 1058062.5 → 720479 (-337583.5, -31.906%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/fling/10MiB|6 → 6|1089399 → 1062788.5 (-26610.5, -2.443%)|11408 → 11410.5 (+2.5, 0.022%)|171 → 171 (0, 0%)|171 → 171|p99-ns: 1813208.5 → 1812479 (-729.5, -0.04%); worst-ns: 1995770.5 → 1944437.5 (-51333, -2.572%)|—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/selection/5actions|6 → 6|733826 → 715691.5 (-18134.5, -2.471%)|65320 → 66575 (+1255, 1.921%)|245 → 252 (+7, 2.857%)|253 → 253||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashInput/6headings|6 → 6|719056 → 749178 (+30122, 4.189%)|19933.5 → 19845 (-88.5, -0.444%)|277 → 276 (-1, -0.361%)|277 → 277||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashPaint/13items|6 → 6|259791.5 → 264252.5 (+4461, 1.717%)|2925 → 2933 (+8, 0.274%)|73 → 73 (0, 0%)|73 → 73||—|none → none|阈值内/可能波动|
|BenchmarkPluginProcessView/Paint/1000rows|6 → 6|174735 → 178903.5 (+4168.5, 2.386%)|2112 → 2120 (+8, 0.379%)|43 → 43 (0, 0%)|43 → 43||—|none → none|阈值内/可能波动|
|BenchmarkProjectPanels/Build/Paint/1000rows|— → 6|299674|13184|183|186||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Build/Scroll/1000rows|— → 6|405351.5|172303|199|199||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Paint/1000rows|— → 6|291583|27304|56|60||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Scroll/1000rows|— → 6|392395|40476|60|60||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Paint/1000rows|— → 6|286715|2016|40|43||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Scroll/1000rows|— → 6|540449|53040|46|46||—|none|新增场景，无基线|
|BenchmarkChromeEditorScroll/default|6 → 6|456724 → 464230 (+7506, 1.643%)|6456 → 6495.5 (+39.5, 0.612%)|84 → 85 (+1, 1.19%)|86 → 85||—|none → none|allocs/op 增长；需复核|
|BenchmarkChromeEditorScroll/rebound|6 → 6|486601.5 → 463522 (-23079.5, -4.743%)|6640 → 6504.5 (-135.5, -2.041%)|86 → 85 (-1, -1.163%)|88 → 85||—|none → none|阈值内/可能波动|
|BenchmarkChromeTooltips|6 → 6|38.855 → 38.985 (+0.13, 0.335%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|

### encoding (9)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|6 → 6|349637687.5 → 164039479 (-185598208.5, -53.083%)|430833004 → 418492984 (-12340020, -2.864%)|40749.5 → 40377.5 (-372, -0.913%)|43179 → 40526|MB/s: 178.135 → 378.59 (+200.455, 112.53%)|—|none → none|耗时改善|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|6 → 6|206053521 → 177108437 (-28945084, -14.047%)|439776120 → 434591632 (-5184488, -1.179%)|47614.5 → 47496 (-118.5, -0.249%)|47687 → 47611|MB/s: 301.4 → 350.655 (+49.255, 16.342%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|6 → 6|644923146 → 533214583.5 (-111708562.5, -17.321%)|394753880 → 382828512 (-11925368, -3.021%)|1704.5 → 1650 (-54.5, -3.197%)|1748 → 1716|MB/s: 96.39 → 116.47 (+20.08, 20.832%)|—|none → none|耗时改善|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|6 → 6|204161792 → 163845562.5 (-40316229.5, -19.747%)|567906744 → 565221412 (-2685332, -0.473%)|41541 → 41490 (-51, -0.123%)|42138 → 41559|MB/s: 559.95 → 697 (+137.05, 24.475%)|—|none → none|耗时改善|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|6 → 6|216867645 → 181253521.5 (-35614123.5, -16.422%)|592877168 → 589142428 (-3734740, -0.63%)|49120.5 → 48955 (-165.5, -0.337%)|51542 → 49024|MB/s: 526.67 → 630.05 (+103.38, 19.629%)|—|none → none|耗时改善|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|6 → 6|221378104.5 → 179794875 (-41583229.5, -18.784%)|521718960 → 507430176 (-14288784, -2.739%)|1771.5 → 1705.5 (-66, -3.726%)|1845 → 1849|MB/s: 515.86 → 635.165 (+119.305, 23.127%)|—|none → none|分配峰值增加；需复核；耗时改善|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|6 → 6|57398187.5 → 52416688 (-4981499.5, -8.679%)|85076392 → 85077352 (+960, 0.001%)|38736 → 38736 (0, 0%)|38747 → 38762|MB/s: 1169.2 → 1280.3 (+111.1, 9.502%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|6 → 6|70584583.5 → 64694895.5 (-5889688, -8.344%)|95164548 → 96328928 (+1164380, 1.224%)|45742 → 45714.5 (-27.5, -0.06%)|45824 → 45899|MB/s: 950.775 → 1037.36 (+86.585, 9.107%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|6 → 6|32853271 → 31412271 (-1441000, -4.386%)|9093440 → 6706560 (-2386880, -26.248%)|110 → 99 (-11, -10%)|118 → 109|MB/s: 2042.69 → 2136.4 (+93.71, 4.588%)|—|none → none|阈值内/可能波动|

### modules (63)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkDocBlockPaint|6 → 6|11355.5 → 10848 (-507.5, -4.469%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDocBlockScroll|6 → 6|11375 → 10856.5 (-518.5, -4.558%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkTableScroll|6 → 6|229716.5 → 210615 (-19101.5, -8.315%)|8773 → 8681.5 (-91.5, -1.043%)|231 → 231 (0, 0%)|231 → 231||—|none → none|阈值内/可能波动|
|BenchmarkTableKeyDown|6 → 6|454418 → 411421 (-42997, -9.462%)|21644.5 → 21596 (-48.5, -0.224%)|609 → 610 (+1, 0.164%)|610 → 610||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitStatus/2000files|6 → 6|34179549.5 → 26707535.5 (-7472014, -21.861%)|107643.5 → 107243.5 (-400, -0.372%)|196 → 191.5 (-4.5, -2.296%)|250 → 207||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitDiff/2000lines|6 → 6|23778266 → 12765341 (-11012925, -46.315%)|2031932.5 → 2029440.5 (-2492, -0.123%)|12812.5 → 12787.5 (-25, -0.195%)|12857 → 12815||—|none → none|耗时改善|
|BenchmarkCoreCommand/GitHistoryPage/100|6 → 6|12216751 → 10048670.5 (-2168080.5, -17.747%)|118902 → 119781 (+879, 0.739%)|481 → 488 (+7, 1.455%)|489 → 495||—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkCoreCommand/GitCommitFiles|6 → 6|17011971 → 13194758 (-3817213, -22.438%)|1865 → 2167.5 (+302.5, 16.22%)|20 → 21 (+1, 5%)|22 → 24||—|none → none|B/op 增长；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitReferences/100|6 → 6|94179166.5 → 44497591.5 (-49681575, -52.752%)|72365.5 → 71195.5 (-1170, -1.617%)|248.5 → 244.5 (-4, -1.61%)|289 → 289||—|none → none|耗时改善|
|BenchmarkCoreCommand/GitBlame/2000lines|6 → 6|57301510.5 → 53463833.5 (-3837677, -6.697%)|798086 → 798256 (+170, 0.021%)|38 → 41 (+3, 7.895%)|61 → 61||—|none → none|allocs/op 增长；需复核|
|BenchmarkCoreCommand/GitGraph/5000|6 → 6|24209560.5 → 23962729.5 (-246831, -1.02%)|13153240.5 → 13151273.5 (-1967, -0.015%)|49615.5 → 49612 (-3.5, -0.007%)|49657 → 49660||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/ListDirectories/2000files|6 → 6|13489720.5 → 12873545 (-616175.5, -4.568%)|878859 → 878146.5 (-712.5, -0.081%)|4235 → 4232.5 (-2.5, -0.059%)|4243 → 4239||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ReadFile/2000lines|6 → 6|255670 → 243745 (-11925, -4.664%)|95817.5 → 95813 (-4.5, -0.005%)|23 → 23 (0, 0%)|23 → 23||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ProjectTreeRows/20000|6 → 6|14020378.5 → 9632328 (-4388050.5, -31.298%)|6083416.5 → 6291527 (+208110.5, 3.421%)|118.5 → 121.5 (+3, 2.532%)|141 → 136||—|none → none|耗时改善|
|BenchmarkCoreCommand/MarkdownEditPlan|6 → 6|16280.5 → 10386 (-5894.5, -36.206%)|1671 → 1672.5 (+1.5, 0.09%)|20 → 20 (0, 0%)|20 → 20||—|none → none|耗时改善|
|BenchmarkCoreCommand/MarkdownOutline/500|6 → 6|2778288.5 → 2659354.5 (-118934, -4.281%)|602293 → 601741 (-552, -0.092%)|531 → 532 (+1, 0.188%)|533 → 533||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ClassifyNavigationTarget|6 → 6|8439 → 8478.5 (+39.5, 0.468%)|1674 → 1672.5 (-1.5, -0.09%)|18 → 18 (0, 0%)|18 → 18||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/HoverDoc|6 → 6|265383.5 → 262626.5 (-2757, -1.039%)|93515.5 → 93505.5 (-10, -0.011%)|284 → 284 (0, 0%)|285 → 284||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/MergeCompletions/4000|6 → 6|771811 → 373938 (-397873, -51.551%)|230003 → 228392 (-1611, -0.7%)|37.5 → 37 (-0.5, -1.333%)|38 → 38||—|none → none|耗时改善|
|BenchmarkCoreToggleLineComment/100KiB|6 → 6|311510.5 → 282127 (-29383.5, -9.433%)|240666.5 → 249926 (+9259.5, 3.847%)|15 → 15 (0, 0%)|15 → 16|MB/s: 328.755 → 362.995 (+34.24, 10.415%)|—|none → none|分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/1MiB|6 → 6|3184238 → 2909153.5 (-275084.5, -8.639%)|2787883 → 3880169.5 (+1092286.5, 39.18%)|20.5 → 29 (+8.5, 41.463%)|26 → 31|MB/s: 329.35 → 360.445 (+31.095, 9.441%)|—|none → none|B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/8MiB|6 → 6|25101172 → 24844592.5 (-256579.5, -1.022%)|27775105.5 → 28826259.5 (+1051154, 3.785%)|29.5 → 31 (+1.5, 5.085%)|32 → 34|MB/s: 334.19 → 337.64 (+3.45, 1.032%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/text|6 → 6|3427477 → 3404888.5 (-22588.5, -0.659%)|1933298.5 → 1933206.5 (-92, -0.005%)|1546 → 1546 (0, 0%)|1552 → 1550|MB/s: 76.495 → 77.005 (+0.51, 0.667%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|6 → 6|4002898 → 4010965 (+8067, 0.202%)|2646810.5 → 2646983.5 (+173, 0.007%)|1688 → 1688 (0, 0%)|1699 → 1691|MB/s: 65.5 → 65.37 (-0.13, -0.198%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/32768/text|6 → 6|3168900.5 → 3051996 (-116904.5, -3.689%)|2014047.5 → 2011168 (-2879.5, -0.143%)|251.5 → 250 (-1.5, -0.596%)|253 → 252|MB/s: 82.74 → 85.91 (+3.17, 3.831%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|6 → 6|3684072.5 → 3590192.5 (-93880, -2.548%)|2695361.5 → 2695679 (+317.5, 0.012%)|279 → 278.5 (-0.5, -0.179%)|282 → 281|MB/s: 71.17 → 73.03 (+1.86, 2.613%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/text|6 → 6|3927774 → 3777286 (-150488, -3.831%)|1940511 → 1938423 (-2088, -0.108%)|1531.5 → 1526.5 (-5, -0.326%)|1533 → 1533|MB/s: 66.755 → 69.415 (+2.66, 3.985%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|6 → 6|4256004.5 → 4275472 (+19467.5, 0.457%)|2658198 → 2658089.5 (-108.5, -0.004%)|1666.5 → 1666 (-0.5, -0.03%)|1668 → 1668|MB/s: 61.605 → 61.33 (-0.275, -0.446%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/text|6 → 6|3366791 → 3372942.5 (+6151.5, 0.183%)|2010719 → 2009097 (-1622, -0.081%)|250 → 249.5 (-0.5, -0.2%)|252 → 250|MB/s: 77.88 → 77.74 (-0.14, -0.18%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|6 → 6|4101475.5 → 3790806 (-310669.5, -7.575%)|2690296.5 → 2690195.5 (-101, -0.004%)|276.5 → 277 (+0.5, 0.181%)|280 → 279|MB/s: 63.93 → 69.165 (+5.235, 8.189%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|6 → 6|4299330 → 4294793.5 (-4536.5, -0.106%)|2663701 → 2663127.5 (-573.5, -0.022%)|1673 → 1672 (-1, -0.06%)|1681 → 1673|MB/s: 60.975 → 61.04 (+0.065, 0.107%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|6 → 6|3813958.5 → 3797993.5 (-15965, -0.419%)|2687834.5 → 2689904.5 (+2070, 0.077%)|275 → 276 (+1, 0.364%)|277 → 277|MB/s: 68.74 → 69.025 (+0.285, 0.415%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 → 6|4613641 → 4644945 (+31304, 0.679%)|2704413 → 2703134.5 (-1278.5, -0.047%)|1681 → 1678 (-3, -0.178%)|1682 → 1687|MB/s: 56.835 → 56.45 (-0.385, -0.677%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 → 6|4390258 → 4179659 (-210599, -4.797%)|2683202 → 2679111 (-4091, -0.152%)|272.5 → 271.5 (-1, -0.367%)|276 → 273|MB/s: 59.765 → 62.735 (+2.97, 4.969%)|—|none → none|阈值内/可能波动|
|BenchmarkRankNamesMarketplace1000|6 → 6|3577426 → 2649880.5 (-927545.5, -25.928%)|386084.5 → 377083.5 (-9001, -2.331%)|32 → 31 (-1, -3.125%)|33 → 32||—|none → none|耗时改善|
|BenchmarkEverywhereSearchIndex/warm|6 → 6|17215067 → 12004938 (-5210129, -30.265%)|41406.5 → 41350.5 (-56, -0.135%)|138.5 → 138 (-0.5, -0.361%)|141 → 142||—|none → none|分配峰值增加；需复核；耗时改善|
|BenchmarkEverywhereSearchIndex/rebuild|6 → 6|30185071.5 → 18757982.5 (-11427089, -37.857%)|43190.5 → 42468 (-722.5, -1.673%)|157.5 → 153 (-4.5, -2.857%)|160 → 154||—|none → none|耗时改善|
|BenchmarkWorkspaceSearchIndex/warm|6 → 6|5653276 → 5586298.5 (-66977.5, -1.185%)|141309 → 141374 (+65, 0.046%)|347 → 347 (0, 0%)|351 → 349||—|none → none|阈值内/可能波动|
|BenchmarkWorkspaceSearchIndex/rebuild|6 → 6|44297858.5 → 42309321 (-1988537.5, -4.489%)|143891 → 144179 (+288, 0.2%)|376 → 379 (+3, 0.798%)|378 → 381||—|none → none|分配峰值增加；需复核|
|BenchmarkTokenizeJava|6 → 6|725875 → 739347 (+13472, 1.856%)|10444.5 → 10720.5 (+276, 2.643%)|124 → 126 (+2, 1.613%)|131 → 128|ns/line: 7483 → 7622 (+139, 1.858%)|—|none → none|阈值内/可能波动|
|BenchmarkHighlighterLine|6 → 6|20.055 → 19.19 (-0.865, -4.313%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterTypeLetter|6 → 6|354572 → 250694 (-103878, -29.297%)|5094 → 5035.5 (-58.5, -1.148%)|58 → 58 (0, 0%)|58 → 58||—|none → none|耗时改善|
|BenchmarkHighlighterKeystroke|6 → 6|1342.5 → 1272 (-70.5, -5.251%)|1824 → 1824 (0, 0%)|6 → 6 (0, 0%)|6 → 6||—|none → none|阈值内/可能波动|
|BenchmarkSettingsInstalledIconReopen|6 → 6|643569.5 → 379740 (-263829.5, -40.995%)|2920226.5 → 1408285.5 (-1511941, -51.775%)|128 → 124 (-4, -3.125%)|128 → 124|icon-reads/op: 0 → 0 (0, n/a)|—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/general|6 → 6|89555 → 50284.5 (-39270.5, -43.851%)|759.5 → 466 (-293.5, -38.644%)|6 → 6 (0, 0%)|6 → 6||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/editor|6 → 6|122408.5 → 81061 (-41347.5, -33.778%)|1193 → 738.5 (-454.5, -38.097%)|7 → 7 (0, 0%)|7 → 7||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/fonts|6 → 6|163039.5 → 118425 (-44614.5, -27.364%)|10577.5 → 9973 (-604.5, -5.715%)|144 → 144 (0, 0%)|144 → 144||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/keymap|6 → 6|228350 → 179654.5 (-48695.5, -21.325%)|24261 → 24404 (+143, 0.589%)|232 → 240 (+8, 3.448%)|232 → 240||—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkSettingsPagePaint/plugins|6 → 6|204177.5 → 167432.5 (-36745, -17.997%)|48024.5 → 48017.5 (-7, -0.015%)|68 → 68 (0, 0%)|68 → 68||—|none → none|耗时改善|
|BenchmarkProjectStructure/Paint/1000modules|— → 6|79152|344|6|6||—|none|新增场景，无基线|
|BenchmarkProjectStructure/Scroll/1000modules|— → 6|210921.5|13385|18|18||—|none|新增场景，无基线|
|BenchmarkPluginNativeView/Open/inside/2000rows|6 → 6|3271398 → 3676435 (+405037, 12.381%)|305771 → 305918.5 (+147.5, 0.048%)|863 → 864 (+1, 0.116%)|866 → 866||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/inside/2000rows|6 → 6|123430.5 → 85865 (-37565.5, -30.435%)|20495 → 20487 (-8, -0.039%)|455 → 455 (0, 0%)|455 → 455||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|6 → 6|232606 → 141475 (-91131, -39.178%)|37279 → 32340 (-4939, -13.249%)|855.5 → 743 (-112.5, -13.15%)|929 → 753||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Key/inside/2000rows|6 → 6|136594.5 → 120998.5 (-15596, -11.418%)|260893.5 → 260892 (-1.5, -0.001%)|484 → 484 (0, 0%)|485 → 485||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/process/2000rows|6 → 6|18424439 → 11341471.5 (-7082967.5, -38.443%)|571608.5 → 570877.5 (-731, -0.128%)|1516 → 1508 (-8, -0.528%)|1520 → 1514||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Paint/process/2000rows|6 → 6|99997 → 96726.5 (-3270.5, -3.271%)|22547.5 → 22547 (-0.5, -0.002%)|460 → 460 (0, 0%)|460 → 460||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/process/2000rows|6 → 6|246043.5 → 248036 (+1992.5, 0.81%)|60104 → 60810 (+706, 1.175%)|998 → 1007 (+9, 0.902%)|1010 → 1009||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Key/process/2000rows|6 → 6|323307 → 314959.5 (-8347.5, -2.582%)|295696.5 → 295705 (+8.5, 0.003%)|936 → 936 (0, 0%)|936 → 936||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Tree/inside|6 → 6|65392.5 → 61925 (-3467.5, -5.303%)|71614 → 71621.5 (+7.5, 0.01%)|169 → 169 (0, 0%)|169 → 169||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Tree/process|6 → 6|110257.5 → 104857.5 (-5400, -4.898%)|74095.5 → 74193 (+97.5, 0.132%)|183 → 184 (+1, 0.546%)|183 → 184||—|none → none|分配峰值增加；需复核|
|BenchmarkPluginNativeControls/Table/inside|6 → 6|76243.5 → 72753.5 (-3490, -4.577%)|93084 → 93079 (-5, -0.005%)|360 → 360 (0, 0%)|360 → 360||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Table/process|6 → 6|250956.5 → 121198.5 (-129758, -51.705%)|94895 → 94918.5 (+23.5, 0.025%)|341 → 342 (+1, 0.293%)|342 → 342||—|none → none|耗时改善|

### agentManager (5)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkAIWindowPagePaint/sessions|6 → 6|1156939.5 → 688805 (-468134.5, -40.463%)|547097 → 547096.5 (-0.5, 0%)|6242 → 6242 (0, 0%)|6242 → 6242||—|none → none|耗时改善|
|BenchmarkAIWindowPagePaint/library|6 → 6|277378 → 177819 (-99559, -35.893%)|5048 → 5048 (0, 0%)|48 → 48 (0, 0%)|48 → 48||—|none → none|耗时改善|
|BenchmarkAIWindowPagePaint/usage|6 → 6|395976 → 367603 (-28373, -7.165%)|21016 → 21016 (0, 0%)|393 → 393 (0, 0%)|393 → 393||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/agents|6 → 6|188927.5 → 179006 (-9921.5, -5.251%)|27336 → 27336 (0, 0%)|121 → 121 (0, 0%)|121 → 121||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/providers|6 → 6|153285.5 → 146572.5 (-6713, -4.379%)|6500 → 6500 (0, 0%)|78 → 78 (0, 0%)|78 → 78||—|none → none|阈值内/可能波动|

### terminal (30)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWritePlainText|6 → 6|181048.5 → 175206.5 (-5842, -3.227%)|941.5 → 918 (-23.5, -2.496%)|7 → 7 (0, 0%)|7 → 8|cpu-MB/s: 563.3 → 581.85 (+18.55, 3.293%); cpu-ns/op: 181079 → 175295 (-5784, -3.194%)|—|none → none|分配峰值增加；需复核|
|BenchmarkWriteColoredText|6 → 6|538866.5 → 531467.5 (-7399, -1.373%)|2609 → 2571 (-38, -1.456%)|22 → 22 (0, 0%)|23 → 22|cpu-MB/s: 222.75 → 225.65 (+2.9, 1.302%); cpu-ns/op: 538755.5 → 531796.5 (-6959, -1.292%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteCJKText|6 → 6|787283 → 756529.5 (-30753.5, -3.906%)|4364 → 4198.5 (-165.5, -3.792%)|32.5 → 31 (-1.5, -4.615%)|33 → 32|cpu-MB/s: 250.3 → 260.25 (+9.95, 3.975%); cpu-ns/op: 787041 → 756855 (-30186, -3.835%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteScrollback|6 → 6|1137963 → 1104602 (-33361, -2.932%)|3596.5 → 3448 (-148.5, -4.129%)|76 → 73 (-3, -3.947%)|77 → 77|cpu-MB/s: 113.3 → 116.6 (+3.3, 2.913%); cpu-ns/op: 1137734 → 1105261.5 (-32472.5, -2.854%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteScrollbackWide|6 → 6|4274840 → 4184797 (-90043, -2.106%)|25454 → 25454 (0, 0%)|192 → 192 (0, 0%)|196 → 256|cpu-MB/s: 565.05 → 577.3 (+12.25, 2.168%); cpu-ns/op: 4282865 → 4192134.5 (-90730.5, -2.118%)|—|none → none|分配峰值增加；需复核|
|BenchmarkWriteFullScreenRedraw|6 → 6|9279 → 8914.5 (-364.5, -3.928%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 271.05 → 281.9 (+10.85, 4.003%); cpu-ns/op: 9276 → 8918 (-358, -3.859%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteFullScreenRedrawStamped|6 → 6|9148.5 → 8945 (-203.5, -2.224%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 274.7 → 280.95 (+6.25, 2.275%); cpu-ns/op: 9151.5 → 8949 (-202.5, -2.213%)|—|none → none|阈值内/可能波动|
|BenchmarkRow|6 → 6|511.45 → 494.3 (-17.15, -3.353%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkOSC52ClipboardWrite|6 → 6|100.8 → 93.52 (-7.28, -7.222%)|16 → 16 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/live|6 → 6|55.215 → 51.61 (-3.605, -6.529%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/scrolled|6 → 6|54.295 → 52.94 (-1.355, -2.496%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/1024|6 → 6|8854706.5 → 8402875 (-451831.5, -5.103%)|8450425 → 8450404 (-21, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.435 → 2.57 (+0.135, 5.544%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/2048|6 → 6|34669361 → 33556993.5 (-1112367.5, -3.209%)|33622880 → 33622880 (0, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.375 → 2.46 (+0.085, 3.579%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/1024|6 → 6|12698206 → 12174184.5 (-524021.5, -4.127%)|5803040 → 5803042.5 (+2.5, 0%)|12 → 12 (0, 0%)|12 → 12|MB/s: 27.025 → 28.185 (+1.16, 4.292%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/2048|6 → 6|50659938.5 → 48020637.5 (-2639301, -5.21%)|23104571 → 23104561.5 (-9.5, 0%)|13 → 13 (0, 0%)|13 → 13|MB/s: 27.06 → 28.55 (+1.49, 5.506%)|—|none → none|阈值内/可能波动|
|BenchmarkImagesUnused|6 → 6|1.833 → 1.739 (-0.095, -5.154%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkEncodeKittyKey|6 → 6|48.53 → 46.33 (-2.2, -4.533%)|32 → 32 (0, 0%)|3 → 3 (0, 0%)|3 → 3||—|none → none|阈值内/可能波动|
|BenchmarkLinksAtScrollback|6 → 6|79.315 → 69.055 (-10.26, -12.936%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollback|6 → 6|1562186 → 1498299 (-63887, -4.09%)|4480218 → 4480213 (-5, 0%)|5000 → 5000 (0, 0%)|5000 → 5000||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollbackOneMatch|6 → 6|1664203 → 1509289.5 (-154913.5, -9.309%)|4480289.5 → 4480274 (-15.5, 0%)|5001 → 5001 (0, 0%)|5001 → 5001||—|none → none|阈值内/可能波动|
|BenchmarkLinksResultLimit|6 → 6|5234 → 5398.5 (+164.5, 3.143%)|1024 → 1024 (0, 0%)|16 → 16 (0, 0%)|16 → 16||—|none → none|阈值内/可能波动|
|BenchmarkLinksOSC8Scrollback|6 → 6|750.15 → 727.75 (-22.4, -2.986%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkAppendMouse|6 → 6|15.58 → 15.65 (+0.07, 0.449%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkFillHistory|6 → 6|2314142 → 2168302 (-145840, -6.302%)|2660614.5 → 2660621.5 (+7, 0%)|20166 → 20166 (0, 0%)|20166 → 20166||—|none → none|阈值内/可能波动|
|BenchmarkResizeHistory|6 → 6|2132760.5 → 2007370.5 (-125390, -5.879%)|2651462 → 2649309.5 (-2152.5, -0.081%)|15306 → 15292 (-14, -0.091%)|15308 → 15296||—|none → none|阈值内/可能波动|
|BenchmarkSearchScrollback|6 → 6|1264931.5 → 1229976.5 (-34955, -2.763%)|277 → 277 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkSelectedText|6 → 6|13064.5 → 12750 (-314.5, -2.407%)|4864 → 4864 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/default|6 → 6|79.745 → 78.355 (-1.39, -1.743%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/custom|6 → 6|61.39 → 60.275 (-1.115, -1.816%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWidth|6 → 6|57.03 → 52.405 (-4.625, -8.11%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
