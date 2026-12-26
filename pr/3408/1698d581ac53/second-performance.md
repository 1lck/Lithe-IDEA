# 依赖性能对照

Head: `1698d581ac53abef141c04698b64b8204a905f1d` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@cf3b7a33ed402112bcc1533b898d8e36097705e5` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · m4-mbp / darwin/arm64 / Apple M4

全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。
内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。

base: [editor.txt](second-base-editor.txt) [workbench.txt](second-base-workbench.txt) [special.txt](second-base-special.txt) [encoding.txt](second-base-encoding.txt) [modules.txt](second-base-modules.txt) [terminal.txt](second-base-terminal.txt) [checks.jsonl](second-base-checks.jsonl.txt) [history-1.txt](second-base-history-1.txt) [history-2.txt](second-base-history-2.txt) [history-3.txt](second-base-history-3.txt) [history-4.txt](second-base-history-4.txt) [history-5.txt](second-base-history-5.txt) [history-6.txt](second-base-history-6.txt)
head: [editor.txt](second-head-editor.txt) [workbench.txt](second-head-workbench.txt) [special.txt](second-head-special.txt) [encoding.txt](second-head-encoding.txt) [modules.txt](second-head-modules.txt) [terminal.txt](second-head-terminal.txt) [checks.jsonl](second-head-checks.jsonl.txt) [history-1.txt](second-head-history-1.txt) [history-2.txt](second-head-history-2.txt) [history-3.txt](second-head-history-3.txt) [history-4.txt](second-head-history-4.txt) [history-5.txt](second-head-history-5.txt) [history-6.txt](second-head-history-6.txt)

[编辑器 compare](second-editor-compare.md) · [工作台 compare](second-workbench-compare.md)

- release: 未提供，未验证累计变化
- fixed: 未提供，未验证累计变化

**确定性失败 2，需复核 133**

- FAIL base: BenchmarkWorkbenchTreeSelect/click/20000rows
- FAIL base: BenchmarkWorkbenchSearch/cold/1000files
- base: BenchmarkEditorRopeBuild/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorRopeTypePair/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorRopeTypePair/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorRopeLineStart/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorRopeLineStart/go/10MiB 新增超预算；明显变慢；需复核
- base: BenchmarkEditorRopeBytes/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorRopeBytes/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/java/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/markdown/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeInLine/markdown/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeCatchUp/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeCatchUp/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeCatchUp/java/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxFirstUse/go 明显变慢；需复核
- base: BenchmarkEditorSyntaxFirstUse/java 明显变慢；需复核
- base: BenchmarkEditorSyntaxFirstUse/markdown 明显变慢；需复核
- base: BenchmarkEditorSyntaxSemanticBuild/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxSemanticBuild/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorSyntaxSemanticBuild/longline/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewFrameJitter/idle worst-ns 增长；需复核
- base: BenchmarkEditorViewFrameJitter/busy 明显变慢；worst-ns 增长；需复核
- base: BenchmarkEditorViewMinimapEdit/type/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewMinimapEdit/type/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewMinimapEdit/enter/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewMinimapEdit/enter/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPacedFrames/open-wrap/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewType/colors/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewType/colors/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewType/wrap/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewEnter/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewEnter/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewUndoRedo/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewUndoRedo/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewCaretMove/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewCaretMove/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewOpen/log/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewOpen/mixed/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewOpen/mixed/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/go/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/go/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/java/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/java/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/json/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/markdown/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/markdown/10MiB 明显变慢；需复核
- base: BenchmarkEditorViewPrepareReload/log/100KiB 明显变慢；需复核
- base: BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewWrapSettle/100KiB 明显变慢；worst-ns 增长；需复核
- base: BenchmarkEditorViewWrapSettle/10MiB 明显变慢；worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/100KiB 明显变慢；p99-ns, worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/resize-wrap/100KiB 明显变慢；p99-ns, worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/10MiB 明显变慢；p99-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/jump/100KiB 明显变慢；B/op, p99-ns, worst-ns 增长；分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/jump/10MiB 明显变慢；p99-ns, worst-ns 增长；需复核
- base: BenchmarkEditorViewWorstFrame/fold/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchStartup/welcome 明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/1000files 新增超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/20000files 已有超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/1000rows 明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/20000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/1000rows 新增超预算；明显变慢；B/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/1000rows 明显变慢；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/20000rows 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/warm/20000files 已有超预算；明显变慢；需复核
- base: BenchmarkWorkbenchSearch/cold/20000files 明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/line/4000lines 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/0lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/4000lines 明显变慢；需复核
- base: BenchmarkWorkbenchAgentStream/delta/10turns 新增超预算；明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/400turns 新增超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/plain/100KiB 新增超预算；需复核
- base: BenchmarkWorkbenchType/plain/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/100KiB 新增超预算；明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/10MiB 新增超预算；明显变慢；B/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointBelow/100KiB 新增超预算；明显变慢；分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointBelow/10MiB B/op 增长；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/100KiB 新增超预算；明显变慢；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/10MiB 新增超预算；B/op 增长；需复核
- base: BenchmarkWorkbenchTypeLayers/window/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/workbench/100KiB B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/workbench/10MiB 明显变慢；allocs/op, p95-ns 增长；需复核
- base: BenchmarkWorkbenchTypeLayers/console/100KiB 明显变慢；B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/100KiB 新增超预算；明显变慢；B/op, allocs/op, p95-ns, publish-ns/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/10MiB 新增超预算；需复核
- base: BenchmarkProjectTreeFirstExpand500 分配峰值增加；需复核
- base: BenchmarkProjectTreeResize1000 明显变慢；分配峰值增加；需复核
- base: BenchmarkGitPanels/CommitPaint/1000changes 明显变慢；需复核
- base: BenchmarkGitPanels/CommitScroll/1000changes 明显变慢；需复核
- base: BenchmarkGitPanels/DiffPaint/5000lines 明显变慢；需复核
- base: BenchmarkGitPanels/DiffScroll/5000lines 明显变慢；需复核
- base: BenchmarkGitLogAppend100/Projection/1000 明显变慢；需复核
- base: BenchmarkGitLogAppend100/Page/1000 明显变慢；publish-ns/op 增长；需复核
- base: BenchmarkGitLogAppend100/Projection/5000 明显变慢；需复核
- base: BenchmarkGitLogAppend100/Page/5000 明显变慢；publish-ns/op 增长；需复核
- base: BenchmarkGitLogAppend100/Projection/10000 明显变慢；B/op 增长；分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/10000 明显变慢；B/op, publish-ns/op 增长；分配峰值增加；需复核
- base: BenchmarkLargeDocumentWindow/fling/10MiB worst-ns 增长；需复核
- base: BenchmarkChromeEditorScroll/default 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkChromeEditorScroll/rebound 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/read/gbk/64MiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB 明显变慢；分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkTableScroll 明显变慢；需复核
- base: BenchmarkTableKeyDown 明显变慢；需复核
- base: BenchmarkCoreCommand/GitStatus/2000files 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitHistoryPage/100 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitCommitFiles 明显变慢；需复核
- base: BenchmarkCoreCommand/GitBlame/2000lines 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitGraph/5000 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/ListDirectories/2000files 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/ReadFile/2000lines 明显变慢；需复核
- base: BenchmarkCoreCommand/ProjectTreeRows/20000 明显变慢；需复核
- base: BenchmarkCoreCommand/MarkdownOutline/500 明显变慢；分配峰值增加；需复核
- base: BenchmarkCoreCommand/HoverDoc 明显变慢；需复核
- base: BenchmarkCoreToggleLineComment/1MiB 分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/8MiB 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/text 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/bytes 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/warm 分配峰值增加；需复核
- base: BenchmarkWorkspaceSearchIndex/rebuild 分配峰值增加；需复核
- base: BenchmarkTokenizeJava 分配峰值增加；需复核
- base: BenchmarkSettingsPagePaint/editor 明显变慢；B/op 增长；需复核
- base: BenchmarkPluginNativeView/Open/inside/2000rows 分配峰值增加；需复核

## base → head

`72b4e945bfe163a8bce5e24b488489eb7fabd7c2` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261224143058-f579199ba747` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@4938dd35fc926ebc2534c4b6292bcc0f7af05913` (release) · go version go1.27.5 darwin/arm64, rustc 1.100.0 (0ef1bc386 2026-11-09) · m4-mbp / darwin/arm64 / Apple M4

查看历史 TestVcsFileHistoryLoadsPaginatesAndClears，独立测试进程峰值 RSS (B), 6 → 6：143958016 → 142729216 (-1228800, -0.854%)

确定性测试均通过：TestWheelFollowsFrameTime, TestWheelStopsAtBounds, TestWheelMotionDoesNotAllocate, TestLogViewportPrefetchesAheadOfFastScroll, TestChromeTooltipSteadyPaint, TestFindDoesNotAllocateDuringPaint

### editor (189)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|6 → 6|15056.5 → 13294.5 (-1762, -11.703%)|114234 → 114234 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 6807.285 → 7705.35 (+898.065, 13.193%)|ns≤253600|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBuild/go/10MiB|6 → 6|1099778 → 1521055 (+421277, 38.306%)|11315249.5 → 11315252.5 (+3, 0%)|5897 → 5897 (0, 0%)|5897 → 5897|MB/s: 9534.46 → 6895.885 (-2638.575, -27.674%)|ns≤15828640|within → within|明显变慢；需复核|
|BenchmarkEditorRopeTypePair/go/100KiB|6 → 6|270.85 → 315.4 (+44.55, 16.448%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤2000; B≤8192; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorRopeTypePair/go/10MiB|6 → 6|382.7 → 485 (+102.3, 26.731%)|2976 → 2976 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤2000; B≤8192; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorRopeLineStart/go/100KiB|6 → 6|284.25 → 328.55 (+44.3, 15.585%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorRopeLineStart/go/10MiB|6 → 6|403.6 → 525.4 (+121.8, 30.178%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → over; time 525 ns > 500 ns (+5%)|新增超预算；明显变慢；需复核|
|BenchmarkEditorRopeLineOf/go/100KiB|6 → 6|28.435 → 30.095 (+1.66, 5.838%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/10MiB|6 → 6|58.2 → 65.75 (+7.55, 12.973%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500; allocs≤0; scale≤2|over; scale 2.05x vs 100KiB > 2x → over; scale 2.18x vs 100KiB > 2x|已有超预算|
|BenchmarkEditorRopeViewportLines/go/100KiB|6 → 6|27540 → 30474 (+2934, 10.654%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeViewportLines/go/10MiB|6 → 6|42001 → 47344.5 (+5343.5, 12.722%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000; allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/100KiB|6 → 6|5384 → 8438.5 (+3054.5, 56.733%)|106496 → 106496 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 19027.415 → 12276.95 (-6750.465, -35.478%)|ns≤61200|within → within|明显变慢；需复核|
|BenchmarkEditorRopeBytes/go/10MiB|6 → 6|742486.5 → 1236641 (+494154.5, 66.554%)|10493952 → 10493954 (+2, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 14122.575 → 8479.85 (-5642.725, -39.955%)|ns≤5252880|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxCandidates/go/100KiB|6 → 6|87496 → 94284 (+6788, 7.758%)|17990 → 17991.5 (+1.5, 0.008%)|54 → 54 (0, 0%)|54 → 54||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/1MiB|6 → 6|87171.5 → 96315 (+9143.5, 10.489%)|18442 → 18445.5 (+3.5, 0.019%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/100KiB|6 → 6|80342 → 87062 (+6720, 8.364%)|17144.5 → 17152.5 (+8, 0.047%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/1MiB|6 → 6|80243.5 → 88562.5 (+8319, 10.367%)|17603.5 → 17606 (+2.5, 0.014%)|62 → 62 (0, 0%)|62 → 62||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|6 → 6|81491.5 → 88071 (+6579.5, 8.074%)|11016 → 11016.5 (+0.5, 0.005%)|170 → 170 (0, 0%)|170 → 170||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/1MiB|6 → 6|82239 → 90502.5 (+8263.5, 10.048%)|11446.5 → 11448 (+1.5, 0.013%)|174 → 174 (0, 0%)|174 → 174||ns≤10000000; B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/100KiB|6 → 6|86808.5 → 94643 (+7834.5, 9.025%)|92301 → 92300 (-1, -0.001%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/10MiB|6 → 6|94444 → 99154.5 (+4710.5, 4.988%)|111595 → 111600.5 (+5.5, 0.005%)|84 → 84 (0, 0%)|84 → 84||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/100KiB|6 → 6|97649 → 104306.5 (+6657.5, 6.818%)|111861 → 111860 (-1, -0.001%)|83 → 83 (0, 0%)|83 → 83||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|6 → 6|89098 → 101341 (+12243, 13.741%)|95584 → 95586 (+2, 0.002%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|6 → 6|86171.5 → 90711 (+4539.5, 5.268%)|110934 → 110934 (0, 0%)|224 → 224 (0, 0%)|224 → 224||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/10MiB|6 → 6|78653.5 → 77741.5 (-912, -1.16%)|101897 → 101897 (0, 0%)|166 → 166 (0, 0%)|166 → 166||ns≤8300000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/100KiB|6 → 6|1028 → 1088 (+60, 5.837%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|6 → 6|1097 → 1186.5 (+89.5, 8.159%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|6 → 6|1057 → 1125.5 (+68.5, 6.481%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|6 → 6|1005 → 1067 (+62, 6.169%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|6 → 6|951.6 → 970.7 (+19.1, 2.007%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|6 → 6|946.15 → 1038 (+91.85, 9.708%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|6 → 6|2680 → 3126 (+446, 16.642%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|6 → 6|2825 → 3286.5 (+461.5, 16.336%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|6 → 6|2494 → 2973 (+479, 19.206%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|6 → 6|2656.5 → 3100.5 (+444, 16.714%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|6 → 6|2531.5 → 2937.5 (+406, 16.038%)|2529 → 2529 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|6 → 6|2671 → 3159 (+488, 18.27%)|2961 → 2961 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|6 → 6|38183.5 → 41739.5 (+3556, 9.313%)|3089 → 3089 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|6 → 6|43828 → 50531 (+6703, 15.294%)|3562 → 3561 (-1, -0.028%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/java/100KiB|6 → 6|42781 → 49430.5 (+6649.5, 15.543%)|3108 → 3111.5 (+3.5, 0.113%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/java/10MiB|6 → 6|34474 → 39971 (+5497, 15.945%)|3553 → 3556 (+3, 0.084%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB|6 → 6|39697 → 43445 (+3748, 9.442%)|4848 → 4848 (0, 0%)|114 → 114 (0, 0%)|114 → 114||ns≤2000000; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB|6 → 6|34392 → 39634.5 (+5242.5, 15.243%)|4648 → 4649 (+1, 0.022%)|83 → 83 (0, 0%)|83 → 83||ns≤2000000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxFullPass/go/100KiB|6 → 6|1204446 → 1340533 (+136087, 11.299%)|122728 → 122741 (+13, 0.011%)|599 → 599 (0, 0%)|599 → 599|MB/s: 85.04 → 76.41 (-8.63, -10.148%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/java/100KiB|6 → 6|1146271.5 → 1293129 (+146857.5, 12.812%)|104712 → 104712 (0, 0%)|573 → 573 (0, 0%)|573 → 573|MB/s: 89.355 → 79.205 (-10.15, -11.359%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/markdown/100KiB|6 → 6|630876.5 → 716077.5 (+85201, 13.505%)|98846 → 98840 (-6, -0.006%)|1213 → 1213 (0, 0%)|1213 → 1213|MB/s: 162.5 → 143.145 (-19.355, -11.911%)|ns≤5120000|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/go|6 → 6|46235.5 → 54084.5 (+7849, 16.976%)|80199 → 80200 (+1, 0.001%)|92 → 92 (0, 0%)|92 → 92||ns≤20000000|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxFirstUse/java|6 → 6|49157.5 → 62699.5 (+13542, 27.548%)|86359 → 86362 (+3, 0.003%)|93 → 93 (0, 0%)|93 → 93||ns≤20000000|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxFirstUse/markdown|6 → 6|45544 → 56512.5 (+10968.5, 24.083%)|76689 → 76687.5 (-1.5, -0.002%)|100 → 100 (0, 0%)|100 → 100||ns≤20000000|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxSemanticBuild/go/100KiB|6 → 6|39418.5 → 46352.5 (+6934, 17.591%)|36272 → 36272 (0, 0%)|157 → 157 (0, 0%)|157 → 157||ns≤253600|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxSemanticBuild/go/10MiB|6 → 6|5532016 → 6620646.5 (+1088630.5, 19.679%)|3543920 → 3543920 (0, 0%)|13853 → 13853 (0, 0%)|13853 → 13853||ns≤15828640|within → within|明显变慢；需复核|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|6 → 6|94109.5 → 117707.5 (+23598, 25.075%)|622976 → 622976 (0, 0%)|16 → 16 (0, 0%)|16 → 16||ns≤253600|within → within|明显变慢；需复核|
|BenchmarkEditorViewFrameJitter/idle|6 → 6|12359 → 14042.5 (+1683.5, 13.622%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 73062.5 → 85042 (+11979.5, 16.396%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.233 → 0.234 (+0, 0.193%); worst-cpu-ns: 67271 → 54583 (-12688, -18.861%); worst-ns: 79312.5 → 320875 (+241562.5, 304.571%)|—|none → none|worst-ns 增长；需复核|
|BenchmarkEditorViewFrameJitter/busy|6 → 6|12553.5 → 15260.5 (+2707, 21.564%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 73041.5 → 81583 (+8541.5, 11.694%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.234 → 0.234 (0, 0%); worst-cpu-ns: 64687.5 → 28000 (-36687.5, -56.715%); worst-ns: 85208 → 718396 (+633188, 743.109%)|—|none → none|明显变慢；worst-ns 增长；需复核|
|BenchmarkEditorViewMinimapEdit/type/100KiB|6 → 6|300146 → 394557 (+94411, 31.455%)|3319 → 3359 (+40, 1.205%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 373.5 → 373.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/type/10MiB|6 → 6|297530.5 → 394759 (+97228.5, 32.678%)|4021.5 → 3878.5 (-143, -3.556%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|6 → 6|298722 → 388247.5 (+89525.5, 29.97%)|3316 → 3449.5 (+133.5, 4.026%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 372.5 → 372.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|6 → 6|300276.5 → 391531.5 (+91255, 30.39%)|4036 → 3871 (-165, -4.088%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewMinimapEdit/caret/100KiB|6 → 6|15075 → 17248.5 (+2173.5, 14.418%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|6 → 6|14025.5 → 15919.5 (+1894, 13.504%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|6 → 6|242292916.5 → 243384791.5 (+1091875, 0.451%)|1168844 → 1169032 (+188, 0.016%)|3022.5 → 3030 (+7.5, 0.248%)|3040 → 3036|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2142528 → 2167110 (+24582, 1.147%); paint-max-ns: 407854 → 670708.5 (+262854.5, 64.448%); wake-max-ns: 2027342 → 2014856.5 (-12485.5, -0.616%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/10MiB|6 → 6|242893791.5 → 243284062.5 (+390271, 0.161%)|3465720 → 3457984 (-7736, -0.223%)|3715 → 3678.5 (-36.5, -0.983%)|3725 → 3728|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 2128069.5 → 2097734 (-30335.5, -1.425%); paint-max-ns: 308020.5 → 446312 (+138291.5, 44.897%); wake-max-ns: 2020883.5 → 1991880.5 (-29003, -1.435%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|6 → 6|992423542 → 992336770.5 (-86771.5, -0.009%)|3541368 → 3550220 (+8852, 0.25%)|9998.5 → 9999 (+0.5, 0.005%)|10039 → 10062|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2179817 → 2184249.5 (+4432.5, 0.203%); paint-max-ns: 248208 → 308104 (+59896, 24.131%); wake-max-ns: 2037416.5 → 2027055 (-10361.5, -0.509%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|6 → 6|992605166.5 → 992455812.5 (-149354, -0.015%)|2594240 → 2599856 (+5616, 0.216%)|1224.5 → 1226.5 (+2, 0.163%)|1255 → 1258|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 2142509.5 → 2157892.5 (+15383, 0.718%); paint-max-ns: 215354 → 251375 (+36021, 16.726%); wake-max-ns: 2037376.5 → 2039961.5 (+2585, 0.127%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPaint/plain/100KiB|6 → 6|11059.5 → 11538.5 (+479, 4.331%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/10MiB|6 → 6|9750 → 10222 (+472, 4.841%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/100KiB|6 → 6|19143 → 19600.5 (+457.5, 2.39%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/10MiB|6 → 6|20828 → 21372 (+544, 2.612%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/100KiB|6 → 6|14699 → 15321.5 (+622.5, 4.235%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/10MiB|6 → 6|12001 → 12428 (+427, 3.558%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/100KiB|6 → 6|17763.5 → 18491 (+727.5, 4.095%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/10MiB|6 → 6|15754 → 16004.5 (+250.5, 1.59%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/100KiB|6 → 6|16114 → 16765.5 (+651.5, 4.043%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/10MiB|6 → 6|12115.5 → 12472 (+356.5, 2.943%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/100KiB|6 → 6|15526 → 15207 (-319, -2.055%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/10MiB|6 → 6|12226.5 → 12448.5 (+222, 1.816%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/100KiB|6 → 6|14741.5 → 15379.5 (+638, 4.328%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/10MiB|6 → 6|12061.5 → 12653 (+591.5, 4.904%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/100KiB|6 → 6|4199 → 4181 (-18, -0.429%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/10MiB|6 → 6|4218 → 4317.5 (+99.5, 2.359%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/100KiB|6 → 6|32454 → 30725 (-1729, -5.328%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|6 → 6|37948.5 → 35796 (-2152.5, -5.672%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/100KiB|6 → 6|22359.5 → 20003.5 (-2356, -10.537%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|6 → 6|16038.5 → 16107 (+68.5, 0.427%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/100KiB|6 → 6|20609 → 20752 (+143, 0.694%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/10MiB|6 → 6|21831.5 → 21864 (+32.5, 0.149%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/100KiB|6 → 6|15181.5 → 15471 (+289.5, 1.907%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/10MiB|6 → 6|13446 → 12506 (-940, -6.991%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/100KiB|6 → 6|23029.5 → 20629.5 (-2400, -10.421%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/10MiB|6 → 6|19082 → 16809 (-2273, -11.912%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/100KiB|6 → 6|16094.5 → 15912.5 (-182, -1.131%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/10MiB|6 → 6|12701.5 → 12494 (-207.5, -1.634%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/100KiB|6 → 6|17146.5 → 16569 (-577.5, -3.368%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/10MiB|6 → 6|13951.5 → 13961.5 (+10, 0.072%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/100KiB|6 → 6|37804.5 → 35644 (-2160.5, -5.715%)|2856 → 2845.5 (-10.5, -0.368%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/10MiB|6 → 6|31414.5 → 29068 (-2346.5, -7.469%)|3289 → 3283 (-6, -0.182%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/100KiB|6 → 6|7471 → 6665 (-806, -10.788%)|1894 → 1890.5 (-3.5, -0.185%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/10MiB|6 → 6|8536.5 → 7385 (-1151.5, -13.489%)|2346.5 → 2342 (-4.5, -0.192%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/100KiB|6 → 6|41923.5 → 42261 (+337.5, 0.805%)|2330.5 → 2322 (-8.5, -0.365%)|8 → 8 (0, 0%)|8 → 8||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/10MiB|6 → 6|50460 → 48158 (-2302, -4.562%)|2936.5 → 2937 (+0.5, 0.017%)|13 → 13 (0, 0%)|13 → 13||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/100KiB|6 → 6|299085 → 302300 (+3215, 1.075%)|3268.5 → 3260.5 (-8, -0.245%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/10MiB|6 → 6|297617 → 328968.5 (+31351.5, 10.534%)|3969.5 → 3966.5 (-3, -0.076%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/100KiB|6 → 6|431637 → 425667 (-5970, -1.383%)|3626 → 3636.5 (+10.5, 0.29%)|20 → 20 (0, 0%)|20 → 20||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/10MiB|6 → 6|443796 → 459342.5 (+15546.5, 3.503%)|4756.5 → 4759.5 (+3, 0.063%)|31 → 31 (0, 0%)|31 → 31||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/100KiB|6 → 6|37813.5 → 44855.5 (+7042, 18.623%)|2854 → 2874 (+20, 0.701%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/colors/10MiB|6 → 6|32050.5 → 39961 (+7910.5, 24.681%)|3291 → 3311.5 (+20.5, 0.623%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewType/wrap/100KiB|6 → 6|29391 → 32807 (+3416, 11.623%)|2848 → 2859.5 (+11.5, 0.404%)|7 → 7 (0, 0%)|7 → 7||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/10MiB|6 → 6|29036.5 → 35037.5 (+6001, 20.667%)|3285 → 3296 (+11, 0.335%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewEnter/go/100KiB|6 → 6|29901.5 → 36056 (+6154.5, 20.583%)|2837 → 2839 (+2, 0.07%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewEnter/go/10MiB|6 → 6|27123 → 32614 (+5491, 20.245%)|3282 → 3288 (+6, 0.183%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewUndoRedo/go/100KiB|6 → 6|35484.5 → 41811.5 (+6327, 17.83%)|12 → 13 (+1, 8.333%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewUndoRedo/go/10MiB|6 → 6|28257 → 34507.5 (+6250.5, 22.12%)|9 → 11 (+2, 22.222%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|明显变慢；需复核|
|BenchmarkEditorViewCaretMove/go/100KiB|6 → 6|15460 → 18147 (+2687, 17.38%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewCaretMove/go/10MiB|6 → 6|13820.5 → 16250.5 (+2430, 17.583%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkEditorViewPageMove/go/100KiB|6 → 6|15666.5 → 19544 (+3877.5, 24.75%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/10MiB|6 → 6|15254.5 → 15897.5 (+643, 4.215%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/100KiB|6 → 6|14921 → 16293.5 (+1372.5, 9.198%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/10MiB|6 → 6|12258.5 → 13009 (+750.5, 6.122%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/100KiB|6 → 6|18933.5 → 19140.5 (+207, 1.093%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/10MiB|6 → 6|20235.5 → 21177 (+941.5, 4.653%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|6 → 6|988246.5 → 1045977 (+57730.5, 5.842%)|1144891.5 → 1144920 (+28.5, 0.002%)|666 → 666 (0, 0%)|666 → 666||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/10MiB|6 → 6|1025792.5 → 1073657.5 (+47865, 4.666%)|1151023 → 1151043 (+20, 0.002%)|727 → 727 (0, 0%)|727 → 727||ns≤16000000; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/100KiB|6 → 6|92320.5 → 95372 (+3051.5, 3.305%)|123610.5 → 123613.5 (+3, 0.002%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/10MiB|6 → 6|92105 → 94254 (+2149, 2.333%)|123483.5 → 123484.5 (+1, 0.001%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/100KiB|6 → 6|92878 → 93837 (+959, 1.033%)|123597.5 → 123597 (-0.5, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/10MiB|6 → 6|95273 → 94259 (-1014, -1.064%)|123473 → 123473.5 (+0.5, 0%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/100KiB|6 → 6|80061.5 → 79398 (-663.5, -0.829%)|122497 → 122495 (-2, -0.002%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/10MiB|6 → 6|78681.5 → 81634 (+2952.5, 3.752%)|122366 → 122366 (0, 0%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/100KiB|6 → 6|99134 → 103055 (+3921, 3.955%)|128162 → 128162.5 (+0.5, 0%)|521 → 521 (0, 0%)|521 → 521||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/10MiB|6 → 6|99000 → 99558.5 (+558.5, 0.564%)|128032.5 → 128033 (+0.5, 0%)|520 → 520 (0, 0%)|520 → 520||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/100KiB|6 → 6|110701 → 124635 (+13934, 12.587%)|123139.5 → 123139 (-0.5, 0%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/10MiB|6 → 6|111777 → 156007.5 (+44230.5, 39.57%)|123134.5 → 123149 (+14.5, 0.012%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000; scale≤4|within → within|明显变慢；需复核|
|BenchmarkEditorViewOpen/mixed/100KiB|6 → 6|100967.5 → 140356 (+39388.5, 39.011%)|125395.5 → 125415 (+19.5, 0.016%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|明显变慢；需复核|
|BenchmarkEditorViewOpen/mixed/10MiB|6 → 6|102946 → 138923 (+35977, 34.947%)|125395.5 → 125419 (+23.5, 0.019%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000; scale≤4|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/go/100KiB|6 → 6|121299.5 → 151049 (+29749.5, 24.526%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 844.4 → 678.115 (-166.285, -19.693%)|ns≤1512000|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/go/10MiB|6 → 6|5624025.5 → 6898786 (+1274760.5, 22.666%)|11503974 → 11503975.5 (+1.5, 0%)|5907 → 5907 (0, 0%)|5907 → 5907|MB/s: 1864.46 → 1519.98 (-344.48, -18.476%)|ns≤53428800|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/java/100KiB|6 → 6|109841 → 134004 (+24163, 21.998%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 932.445 → 764.32 (-168.125, -18.031%)|ns≤1512000|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/java/10MiB|6 → 6|5287050 → 6120273.5 (+833223.5, 15.76%)|11495445 → 11495463 (+18, 0%)|5904 → 5904 (0, 0%)|5904 → 5904|MB/s: 1983.335 → 1713.31 (-270.025, -13.615%)|ns≤53428800|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 → 6|131117.5 → 154519 (+23401.5, 17.848%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 781.295 → 663 (-118.295, -15.141%)|ns≤1512000|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/json/10MiB|6 → 6|13901207 → 15628297 (+1727090, 12.424%)|11307906 → 11307908 (+2, 0%)|5836 → 5836 (0, 0%)|5836 → 5836|MB/s: 754.315 → 670.955 (-83.36, -11.051%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/100KiB|6 → 6|87032.5 → 103106.5 (+16074, 18.469%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1178.01 → 994.175 (-183.835, -15.606%)|ns≤1512000|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/markdown/10MiB|6 → 6|4206849 → 5051397.5 (+844548.5, 20.076%)|11434456.5 → 11434455 (-1.5, 0%)|5993 → 5993 (0, 0%)|5993 → 5993|MB/s: 2492.56 → 2076.63 (-415.93, -16.687%)|ns≤53428800|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/log/100KiB|6 → 6|43981.5 → 52247 (+8265.5, 18.793%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 2329.57 → 1963.64 (-365.93, -15.708%)|ns≤1512000|within → within|明显变慢；需复核|
|BenchmarkEditorViewPrepareReload/log/10MiB|6 → 6|2877307 → 3207905.5 (+330598.5, 11.49%)|11380103 → 11380104 (+1, 0%)|6007 → 6007 (0, 0%)|6007 → 6007|MB/s: 3644.325 → 3269.205 (-375.12, -10.293%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/100KiB|6 → 6|72042 → 81808 (+9766, 13.556%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1422.33 → 1252.34 (-169.99, -11.952%)|ns≤1512000|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/10MiB|6 → 6|4184481 → 4553036 (+368555, 8.808%)|11402408.5 → 11402406 (-2.5, 0%)|6005 → 6005 (0, 0%)|6005 → 6005|MB/s: 2505.895 → 2303.21 (-202.685, -8.088%)|ns≤53428800|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/100KiB|6 → 6|62610 → 70376 (+7766, 12.404%)|255 → 255.5 (+0.5, 0.196%)|15 → 15 (0, 0%)|15 → 15||ns≤1153600|within → within|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/10MiB|6 → 6|18512 → 20832 (+2320, 12.532%)|152 → 152 (0, 0%)|9 → 9 (0, 0%)|9 → 9||ns≤16728640|within → within|阈值内/可能波动|
|BenchmarkEditorViewMemory/go/100KiB|6 → 6|1612974.5 → 1712242.5 (+99268, 6.154%)|243928 → 243927 (-1, 0%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77872 → 77872 (0, 0%); retained/text-byte: 0.76 → 0.76 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/go/10MiB|6 → 6|8474639.5 → 9291432.5 (+816793, 9.638%)|11633565 → 11633575.5 (+10.5, 0%)|6460 → 6460 (0, 0%)|6460 → 6460|retained-B: 923136 → 923136 (0, 0%); retained/text-byte: 0.088 → 0.088 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/100KiB|6 → 6|1519080 → 2225754.5 (+706674.5, 46.52%)|242839 → 242840 (+1, 0%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77792 → 77792 (0, 0%); retained/text-byte: 0.759 → 0.759 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/10MiB|6 → 6|16218940 → 20726083 (+4507143, 27.789%)|11436380.5 → 11436392.5 (+12, 0%)|6389 → 6389 (0, 0%)|6389 → 6389|retained-B: 727088 → 727088 (0, 0%); retained/text-byte: 0.069 → 0.069 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/100KiB|6 → 6|1496880 → 2427310.5 (+930430.5, 62.158%)|248600.5 → 248602.5 (+2, 0.001%)|630 → 630 (0, 0%)|630 → 630|retained-B: 80256 → 80256 (0, 0%); retained/text-byte: 0.783 → 0.783 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/10MiB|6 → 6|6351471 → 7867701 (+1516230, 23.872%)|11568590 → 11568601 (+11, 0%)|6552 → 6552 (0, 0%)|6552 → 6552|retained-B: 855872 → 855872 (0, 0%); retained/text-byte: 0.082 → 0.082 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/100KiB|6 → 6|1495912.5 → 2023753.5 (+527841, 35.286%)|245817 → 245814 (-3, -0.001%)|626 → 626 (0, 0%)|626 → 626|retained-B: 78624 → 78624 (0, 0%); retained/text-byte: 0.767 → 0.767 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/10MiB|6 → 6|6345497 → 7280909 (+935412, 14.741%)|11533884 → 11533883 (-1, 0%)|6561 → 6561 (0, 0%)|6561 → 6561|retained-B: 822320 → 822376 (+56, 0.007%); retained/text-byte: 0.078 → 0.078 (+0, 0.006%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB|6 → 6|8560170.5 → 10073806 (+1513635.5, 17.682%)|931288.5 → 931291 (+2.5, 0%)|2792 → 2792 (0, 0%)|2792 → 2792|edit-delta-B/doc: 188794 → 188792 (-2, -0.001%); retained-B: 367096 → 366104.5 (-991.5, -0.27%); retained/text-byte: 3.584 → 3.574 (-0.01, -0.279%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB|6 → 6|77799222 → 93078090 (+15278868, 19.639%)|3669440 → 3669440 (0, 0%)|2810 → 2810 (0, 0%)|2810 → 2810|edit-delta-B/doc: 1479032 → 1479032 (0, 0%); retained-B: 1683789 → 1683789 (0, 0%); retained/text-byte: 16.44 → 16.44 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB|6 → 6|3125154.5 → 3810837 (+685682.5, 21.941%)|2895210 → 2895206.5 (-3.5, 0%)|1230 → 1230 (0, 0%)|1230 → 1230|edit-delta-B/doc: 920859 → 920857 (-2, 0%); retained-B: 997217.5 → 997217.5 (0, 0%); retained/text-byte: 9.736 → 9.736 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB|6 → 6|5993583.5 → 7357973 (+1364389.5, 22.764%)|5703640.5 → 5703638.5 (-2, 0%)|1263 → 1263 (0, 0%)|1263 → 1263|edit-delta-B/doc: 2235688 → 2235691 (+3, 0%); retained-B: 2369425 → 2369431 (+6, 0%); retained/text-byte: 23.13 → 23.13 (0, 0%)|retained-B≤2250752|over; retained-B 2.26 MiB > 2.15 MiB (+5%) → over; retained-B 2.26 MiB > 2.15 MiB (+5%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB|6 → 6|2712028 → 3516805 (+804777, 29.674%)|1583155.5 → 1583174.5 (+19, 0.001%)|953 → 953 (0, 0%)|953 → 953|edit-delta-B/doc: 353532.5 → 353539.5 (+7, 0.002%); retained-B: 534730.5 → 534488 (-242.5, -0.045%); retained/text-byte: 5.221 → 5.218 (-0.003, -0.048%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB|6 → 6|4991261.5 → 6695015.5 (+1703754, 34.135%)|4373973 → 4374025.5 (+52.5, 0.001%)|984 → 984 (0, 0%)|984 → 984|edit-delta-B/doc: 1662364 → 1662389 (+25, 0.002%); retained-B: 1899939 → 1899126 (-813, -0.043%); retained/text-byte: 18.55 → 18.54 (-0.01, -0.054%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB|6 → 6|2744446.5 → 3662115 (+917668.5, 33.437%)|1575923.5 → 1575955 (+31.5, 0.002%)|936 → 936 (0, 0%)|936 → 936|edit-delta-B/doc: 463964 → 463979 (+15, 0.003%); retained-B: 540319.5 → 540341.5 (+22, 0.004%); retained/text-byte: 5.275 → 5.275 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB|6 → 6|5342604 → 5673269.5 (+330665.5, 6.189%)|4380319 → 4380329 (+10, 0%)|969 → 969 (0, 0%)|969 → 969|edit-delta-B/doc: 1777539 → 1777544 (+5, 0%); retained-B: 1911271 → 1911277 (+6, 0%); retained/text-byte: 18.66 → 18.66 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB|6 → 6|4027289 → 5361385 (+1334096, 33.126%)|2722795 → 2722786 (-9, 0%)|2286 → 2286 (0, 0%)|2286 → 2286|after-close-B: 33.37 → 42.75 (+9.38, 28.109%); edit-delta-B/doc: 232871 → 232869 (-2, -0.001%); retained-B: 381941 → 381942.5 (+1.5, 0%); retained/text-byte: 3.729 → 3.729 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB|6 → 6|7590516.5 → 8914778 (+1324261.5, 17.446%)|11012921 → 11012914.5 (-6.5, 0%)|2349 → 2349 (0, 0%)|2349 → 2349|after-close-B: 64.025 → 64.04 (+0.015, 0.023%); edit-delta-B/doc: 1533349 → 1533349 (0, 0%); retained-B: 2597219 → 2597220 (+1, 0%); retained/text-byte: 25.36 → 25.36 (0, 0%)|retained-B≤2250752|over; retained-B 2.48 MiB > 2.15 MiB (+15%) → over; retained-B 2.48 MiB > 2.15 MiB (+15%)|已有超预算|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|6 → 6|16079770 → 17748519 (+1668749, 10.378%)|12451900.5 → 12451901 (+0.5, 0%)|9714 → 9714 (0, 0%)|9714 → 9714|edit-delta-B/doc: 220017 → 220040 (+23, 0.01%); retained-B: 10888355 → 10763452 (-124903, -1.147%); retained/text-byte: 1.038 → 1.026 (-0.012, -1.156%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|6 → 6|84201361 → 95788847.5 (+11587486.5, 13.762%)|15190074.5 → 15190071.5 (-3, 0%)|9732 → 9732 (0, 0%)|9732 → 9732|edit-delta-B/doc: 1510856 → 1510856 (0, 0%); retained-B: 9487933 → 9487914.5 (-18.5, 0%); retained/text-byte: 0.905 → 0.905 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|6 → 6|118182291.5 → 120358000 (+2175708.5, 1.841%)|270094400 → 270094408 (+8, 0%)|53683 → 53683 (0, 0%)|53683 → 53683|edit-delta-B/doc: 44646560 → 44646564 (+4, 0%); retained-B: 45568544 → 45568548 (+4, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|6 → 6|122211396 → 132318635.5 (+10107239.5, 8.27%)|272902832 → 272902852 (+20, 0%)|53716 → 53716 (0, 0%)|53717 → 53716|edit-delta-B/doc: 45961392 → 45961392 (0, 0%); retained-B: 46940736 → 46940768 (+32, 0%); retained/text-byte: 4.477 → 4.477 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|6 → 6|63818552 → 68394895.5 (+4576343.5, 7.171%)|140887156 → 140887858 (+702, 0%)|30112 → 30113 (+1, 0.003%)|30112 → 30113|edit-delta-B/doc: 33491408 → 33491728 (+320, 0.001%); retained-B: 42283486 → 41409541 (-873945, -2.067%); retained/text-byte: 4.032 → 3.949 (-0.083, -2.059%)|retained-B≤17825792|over; retained-B 40.3 MiB > 17 MiB (+137%) → over; retained-B 39.5 MiB > 17 MiB (+132%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB|6 → 6|67237215 → 61553073 (-5684142, -8.454%)|143678346 → 143677772 (-574, 0%)|30143 → 30142.5 (-0.5, -0.002%)|30143 → 30143|edit-delta-B/doc: 34800443 → 34800144 (-299, -0.001%); retained-B: 42775541 → 43649582 (+874041, 2.043%); retained/text-byte: 4.079 → 4.163 (+0.084, 2.059%)|retained-B≤17825792|over; retained-B 40.8 MiB > 17 MiB (+140%) → over; retained-B 41.6 MiB > 17 MiB (+145%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB|6 → 6|64446541.5 → 67586651 (+3140109.5, 4.872%)|140874934 → 140875268.5 (+334.5, 0%)|30087 → 30087 (0, 0%)|30087 → 30088|edit-delta-B/doc: 44644416 → 44644576 (+160, 0%); retained-B: 45565852 → 45566122 (+270, 0.001%); retained/text-byte: 4.345 → 4.346 (+0.001, 0.023%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|6 → 6|65464963.5 → 67926326.5 (+2461363, 3.76%)|143679158 → 143679714.5 (+556.5, 0%)|30120 → 30120 (0, 0%)|30121 → 30120|edit-delta-B/doc: 45957888 → 45958187 (+299, 0.001%); retained-B: 46936712 → 46937147 (+435, 0.001%); retained/text-byte: 4.476 → 4.476 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|6 → 6|99365180.5 → 105486594 (+6121413.5, 6.161%)|228763354.5 → 228763337 (-17.5, 0%)|54799 → 54799 (0, 0%)|54819 → 54805|after-close-B: 997.35 → 1152 (+154.65, 15.506%); edit-delta-B/doc: 22323526 → 22323525 (-1, 0%); retained-B: 30242920 → 30242974.5 (+54.5, 0%); retained/text-byte: 2.884 → 2.884 (0, 0%)|retained-B≤17825792|over; retained-B 28.8 MiB > 17 MiB (+70%) → over; retained-B 28.8 MiB > 17 MiB (+70%)|已有超预算|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|6 → 6|102793385 → 106791458 (+3998073, 3.889%)|237054404 → 237054404 (0, 0%)|54868 → 54868 (0, 0%)|54869 → 54869|after-close-B: 1208 → 1152 (-56, -4.636%); edit-delta-B/doc: 23624005 → 23624006.5 (+1.5, 0%); retained-B: 32458260 → 32458252 (-8, 0%); retained/text-byte: 3.095 → 3.095 (0, 0%)|retained-B≤17825792|over; retained-B 31 MiB > 17 MiB (+82%) → over; retained-B 31 MiB > 17 MiB (+82%)|已有超预算|
|BenchmarkEditorViewReload/go/100KiB|6 → 6|151.35 → 154.95 (+3.6, 2.379%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewReload/go/10MiB|6 → 6|190.2 → 190.75 (+0.55, 0.289%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000; B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|6 → 6|328308 → 404854 (+76546, 23.315%)|203570.5 → 200907 (-2663.5, -1.308%)|630 → 629 (-1, -0.159%)|632 → 632|frames: 1 → 1 (0, 0%); gc-pause-max-ns: 73229 → 102895.5 (+29666.5, 40.512%); max-cpu-ns: 752875 → 836458 (+83583, 11.102%); mutex-wait-ns: 1168004 → 1927160 (+759156, 64.996%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 741771 → 781541.5 (+39770.5, 5.362%); worst-ns: 800708.5 → 928728.5 (+128020, 15.988%)|—|none → none|明显变慢；worst-ns 增长；需复核|
|BenchmarkEditorViewWrapSettle/10MiB|6 → 6|20361550 → 24134535 (+3772985, 18.53%)|2637550 → 2639048 (+1498, 0.057%)|2193 → 2195 (+2, 0.091%)|2201 → 2209|frames: 1142 → 1173.5 (+31.5, 2.758%); gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 348104.5 → 503417 (+155312.5, 44.617%); mutex-wait-ns: 103996 → 137832 (+33836, 32.536%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 348104.5 → 503417 (+155312.5, 44.617%); worst-ns: 374791.5 → 511333.5 (+136542, 36.431%)|—|none → none|明显变慢；worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|6 → 6|378051.5 → 499514 (+121462.5, 32.129%)|198337.5 → 199834.5 (+1497, 0.755%)|623 → 628.5 (+5.5, 0.883%)|624 → 631|p99-ns: 441833 → 800166.5 (+358333.5, 81.102%); worst-ns: 751166 → 888688 (+137522, 18.308%)|—|none → none|明显变慢；p99-ns, worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|6 → 6|3026338.5 → 3440990 (+414651.5, 13.701%)|282564 → 283844.5 (+1280.5, 0.453%)|613.5 → 614 (+0.5, 0.081%)|614 → 617|p99-ns: 351646.5 → 476291.5 (+124645, 35.446%); worst-ns: 351646.5 → 476291.5 (+124645, 35.446%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|6 → 6|168005.5 → 212192 (+44186.5, 26.301%)|638.5 → 642 (+3.5, 0.548%)|30 → 30 (0, 0%)|30 → 30|p99-ns: 279791.5 → 485500 (+205708.5, 73.522%); worst-ns: 477458.5 → 555083 (+77624.5, 16.258%)|—|none → none|明显变慢；p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|6 → 6|45912 → 47140.5 (+1228.5, 2.676%)|614.5 → 611.5 (-3, -0.488%)|29 → 29 (0, 0%)|29 → 29|p99-ns: 103708.5 → 107395.5 (+3687, 3.555%); worst-ns: 139333.5 → 180375 (+41041.5, 29.456%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|6 → 6|54889.5 → 58042 (+3152.5, 5.743%)|4743.5 → 4572.5 (-171, -3.605%)|37 → 27 (-10, -27.027%)|40 → 31|p99-ns: 129312.5 → 139146 (+9833.5, 7.604%); worst-ns: 346416.5 → 354708.5 (+8292, 2.394%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 → 6|54974 → 74674 (+19700, 35.835%)|7588.5 → 7967 (+378.5, 4.988%)|71 → 73.5 (+2.5, 3.521%)|73 → 75|p99-ns: 167541.5 → 253625 (+86083.5, 51.38%); worst-ns: 475208.5 → 546750.5 (+71542, 15.055%)|—|none → none|明显变慢；p99-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump/100KiB|6 → 6|60149 → 85176 (+25027, 41.608%)|2631.5 → 3279 (+647.5, 24.606%)|15.5 → 17 (+1.5, 9.677%)|16 → 19|p99-ns: 149728.5 → 214291.5 (+64563, 43.12%); worst-ns: 321875 → 753000 (+431125, 133.942%)|—|none → none|明显变慢；B/op, p99-ns, worst-ns 增长；分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump/10MiB|6 → 6|41263 → 52733 (+11470, 27.797%)|3151 → 3240 (+89, 2.825%)|13 → 12 (-1, -7.692%)|13 → 13|p99-ns: 98771.5 → 140625.5 (+41854, 42.375%); worst-ns: 346646.5 → 582208 (+235561.5, 67.954%)|—|none → none|明显变慢；p99-ns, worst-ns 增长；需复核|
|BenchmarkEditorViewWorstFrame/fold/100KiB|6 → 6|36345 → 40653 (+4308, 11.853%)|3642.5 → 3625 (-17.5, -0.48%)|25 → 25 (0, 0%)|26 → 26|p99-ns: 90229.5 → 97312 (+7082.5, 7.849%); worst-ns: 192854 → 173604.5 (-19249.5, -9.981%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/10MiB|6 → 6|32482 → 34042.5 (+1560.5, 4.804%)|3661 → 3674.5 (+13.5, 0.369%)|26 → 26.5 (+0.5, 1.923%)|27 → 28|p99-ns: 86354.5 → 94312.5 (+7958, 9.216%); worst-ns: 160500.5 → 164958.5 (+4458, 2.778%)|—|none → none|分配峰值增加；需复核|

### workbench (36)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWorkbenchStartup/welcome|6 → 6|5943711.5 → 7344168 (+1400456.5, 23.562%)|2382001.5 → 2381285 (-716.5, -0.03%)|1358 → 1351.5 (-6.5, -0.479%)|1475 → 1655||ns≤50000000|within → within|明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 → 6|9733829.5 → 13271806 (+3537976.5, 36.347%)|4774134.5 → 4974664 (+200529.5, 4.2%)|1486 → 1552 (+66, 4.441%)|1557 → 1895||ns≤10000000; scale≤1.5|within → over; time 13.3 ms > 10 ms (+33%)|新增超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 → 6|10739921.5 → 14108296 (+3368374.5, 31.363%)|4832052 → 5037167 (+205115, 4.245%)|1510.5 → 1739.5 (+229, 15.161%)|1566 → 1837||ns≤10000000; scale≤1.5|over; time 10.7 ms > 10 ms (+7%) → over; time 14.1 ms > 10 ms (+41%)|已有超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|6 → 6|1978230.5 → 2300926 (+322695.5, 16.312%)|146436 → 148855.5 (+2419.5, 1.652%)|695.5 → 701 (+5.5, 0.791%)|699 → 705||ns≤16600000; scale≤1.5|within → within|明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|6 → 6|1866495.5 → 2245446.5 (+378951, 20.303%)|260550 → 290976 (+30426, 11.678%)|1165.5 → 1288.5 (+123, 10.553%)|1188 → 2806||ns≤16600000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 → 6|1870562 → 3001457 (+1130895, 60.457%)|128119.5 → 152516 (+24396.5, 19.042%)|758.5 → 784.5 (+26, 3.428%)|812 → 895||ns≤2000000; scale≤1.5|within → over; time 3 ms > 2 ms (+50%)|新增超预算；明显变慢；B/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 → 6|1857085.5 → 2931223 (+1074137.5, 57.84%)|242777.5 → 334199.5 (+91422, 37.657%)|1234 → 1552.5 (+318.5, 25.81%)|1624 → 1769||ns≤2000000; scale≤1.5|within → over; time 2.93 ms > 2 ms (+47%)|FAIL 分配次数大幅回归；新增超预算；明显变慢；B/op, allocs/op 增长；分配峰值增加|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 → 6|309137.5 → 390669.5 (+81532, 26.374%)|13524 → 13865.5 (+341.5, 2.525%)|89.5 → 89.5 (0, 0%)|98 → 98||ns≤1000000; B≤65536; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 → 6|312871.5 → 404599 (+91727.5, 29.318%)|32047 → 36961.5 (+4914.5, 15.335%)|164 → 185.5 (+21.5, 13.11%)|166 → 213||ns≤1000000; B≤65536; scale≤1.5|within → within|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/1000files|6 → 6|13146465.5 → 13418295.5 (+271830, 2.068%)|49223 → 36305 (-12918, -26.244%)|401 → 327.5 (-73.5, -18.329%)|637 → 447||ns≤50000000; scale≤4|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/1000files|6 → 6|18308487 → 26678090 (+8369603, 45.714%)|36946.5 → 47008.5 (+10062, 27.234%)|337.5 → 435.5 (+98, 29.037%)|351 → 806||ns≤1000000000; scale≤25|within → within|FAIL 分配次数大幅回归；明显变慢；分配峰值增加|
|BenchmarkWorkbenchSearch/warm/20000files|6 → 6|53684026 → 63650693 (+9966667, 18.565%)|109607 → 108707 (-900, -0.821%)|633.5 → 629.5 (-4, -0.631%)|644 → 640||ns≤50000000; scale≤4|over; time 53.7 ms > 50 ms (+7%); scale 4.08x vs 1000files > 4x → over; time 63.7 ms > 50 ms (+27%); scale 4.74x vs 1000files > 4x|已有超预算；明显变慢；需复核|
|BenchmarkWorkbenchSearch/cold/20000files|6 → 6|209447499.5 → 309456062.5 (+100008563, 47.749%)|111496 → 114856 (+3360, 3.014%)|651 → 655 (+4, 0.614%)|656 → 659||ns≤1000000000; scale≤25|within → within|明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|6 → 6|281036 → 316584.5 (+35548.5, 12.649%)|6804 → 6871 (+67, 0.985%)|108.5 → 109 (+0.5, 0.461%)|113 → 112|MB/s: 0.26 → 0.23 (-0.03, -11.538%)|ns≤1000000; B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/line/4000lines|6 → 6|283810.5 → 329495 (+45684.5, 16.097%)|9634 → 10303.5 (+669.5, 6.949%)|133 → 136.5 (+3.5, 2.632%)|136 → 138|MB/s: 0.26 → 0.22 (-0.04, -15.385%)|ns≤1000000; B≤65536; scale≤1.5|within → within|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 → 6|2436666.5 → 2732462.5 (+295796, 12.139%)|1069313.5 → 1070380 (+1066.5, 0.1%)|2878.5 → 2885 (+6.5, 0.226%)|2884 → 2911|MB/s: 26.92 → 24.015 (-2.905, -10.791%)|ns≤8300000; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|6 → 6|2378060 → 2815151 (+437091, 18.38%)|1092142.5 → 1087672.5 (-4470, -0.409%)|2893 → 2867.5 (-25.5, -0.881%)|2896 → 2870|MB/s: 27.58 → 23.295 (-4.285, -15.537%)|ns≤8300000; scale≤1.5|within → within|明显变慢；需复核|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|6 → 6|283624.5 → 324725 (+41100.5, 14.491%)|6942.5 → 6726 (-216.5, -3.118%)|102 → 101 (-1, -0.98%)|104 → 104||ns≤1000000; B≤65536|within → within|阈值内/可能波动|
|BenchmarkWorkbenchAgentStream/delta/10turns|6 → 6|852056.5 → 1005577 (+153520.5, 18.018%)|46391.5 → 46721.5 (+330, 0.711%)|308 → 309.5 (+1.5, 0.487%)|309 → 321||ns≤1000000; B≤131072; scale≤1.5|within → over; time 1.01 ms > 1 ms (+1%)|新增超预算；明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/400turns|6 → 6|977177 → 1167875.5 (+190698.5, 19.515%)|109583.5 → 111589 (+2005.5, 1.83%)|546.5 → 555 (+8.5, 1.555%)|553 → 556||ns≤1000000; B≤131072; scale≤1.5|within → over; time 1.17 ms > 1 ms (+17%)|新增超预算；明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/100KiB|6 → 6|956577 → 1074795.5 (+118218.5, 12.358%)|14219.5 → 11740 (-2479.5, -17.437%)|175 → 157.5 (-17.5, -10%)|195 → 190||ns≤1000000; B≤131072; scale≤2|within → over; time 1.07 ms > 1 ms (+7%)|新增超预算；需复核|
|BenchmarkWorkbenchType/plain/10MiB|6 → 6|921761 → 958137.5 (+36376.5, 3.946%)|50686.5 → 58822.5 (+8136, 16.052%)|154 → 147 (-7, -4.545%)|160 → 163||ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/100KiB|6 → 6|936473.5 → 1102250.5 (+165777, 17.702%)|15343.5 → 18492 (+3148.5, 20.52%)|198 → 224.5 (+26.5, 13.384%)|205 → 252||ns≤1000000; B≤131072; scale≤2|within → over; time 1.1 ms > 1 ms (+10%)|新增超预算；明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/10MiB|6 → 6|917301.5 → 1334557.5 (+417256, 45.487%)|13000.5 → 74403.5 (+61403, 472.313%)|160 → 162 (+2, 1.25%)|163 → 183||ns≤1000000; B≤131072; scale≤2|within → over; time 1.33 ms > 1 ms (+33%)|新增超预算；明显变慢；B/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|6 → 6|966333 → 1241860 (+275527, 28.513%)|15518 → 15923 (+405, 2.61%)|200 → 201 (+1, 0.5%)|203 → 206||ns≤1000000; B≤131072; scale≤2|within → over; time 1.24 ms > 1 ms (+24%)|新增超预算；明显变慢；分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|6 → 6|958637.5 → 961962 (+3324.5, 0.347%)|15361 → 59604.5 (+44243.5, 288.025%)|184.5 → 174.5 (-10, -5.42%)|185 → 185||ns≤1000000; B≤131072; scale≤2|within → within|B/op 增长；需复核|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 → 6|985287 → 1162252.5 (+176965.5, 17.961%)|15886 → 14936 (-950, -5.98%)|203 → 191.5 (-11.5, -5.665%)|204 → 195||ns≤1000000; B≤131072; scale≤2|within → over; time 1.16 ms > 1 ms (+16%)|新增超预算；明显变慢；需复核|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 → 6|965328 → 1022782 (+57454, 5.952%)|15028 → 65920.5 (+50892.5, 338.651%)|185 → 175 (-10, -5.405%)|185 → 176||ns≤1000000; B≤131072; scale≤2|within → over; time 1.02 ms > 1 ms (+2%)|新增超预算；B/op 增长；需复核|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 → 6|79899 → 80764.5 (+865.5, 1.083%)|6619 → 6571 (-48, -0.725%)|56 → 55.5 (-0.5, -0.893%)|57 → 58|dispatch-ns/op: 6741 → 6963 (+222, 3.293%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 36.28 → 37.5 (+1.22, 3.363%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 150562.5 → 157375 (+6812.5, 4.525%); paint-ns/op: 56582.5 → 56631 (+48.5, 0.086%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 16408.5 → 17094.5 (+686, 4.181%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 → 6|60758 → 61260.5 (+502.5, 0.827%)|3941 → 3956.5 (+15.5, 0.393%)|23 → 23 (0, 0%)|24 → 24|dispatch-ns/op: 7272 → 7393.5 (+121.5, 1.671%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 28.87 → 30.77 (+1.9, 6.581%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 103750.5 → 111062.5 (+7312, 7.048%); paint-ns/op: 37731.5 → 38107 (+375.5, 0.995%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 15530 → 15592 (+62, 0.399%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|6 → 6|830617 → 935497 (+104880, 12.627%)|13054 → 15229 (+2175, 16.662%)|176.5 → 197.5 (+21, 11.898%)|181 → 202|dispatch-ns/op: 9065 → 14403.5 (+5338.5, 58.891%); hits/frame: 56 → 56 (0, 0%); late-ns/op: 253399.5 → 285899 (+32499.5, 12.825%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 760145.5 → 1006479 (+246333.5, 32.406%); paint-ns/op: 435513.5 → 493814.5 (+58301, 13.387%); paints/op: 1.01 → 1.014 (+0.004, 0.396%); publish-ns/op: 131088 → 141107.5 (+10019.5, 7.643%); rects/frame: 40 → 40.5 (+0.5, 1.25%); texts/frame: 80 → 80 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|6 → 6|793035 → 913036 (+120001, 15.132%)|12112 → 12446.5 (+334.5, 2.762%)|155 → 160 (+5, 3.226%)|166 → 162|dispatch-ns/op: 8952 → 15584 (+6632, 74.084%); hits/frame: 56 → 56 (0, 0%); late-ns/op: 245259 → 284403 (+39144, 15.96%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 642854 → 926792 (+283938, 44.168%); paint-ns/op: 411493 → 473874 (+62381, 15.16%); paints/op: 1.007 → 1.012 (+0.005, 0.447%); publish-ns/op: 127723 → 137946.5 (+10223.5, 8.004%); rects/frame: 40.5 → 40 (-0.5, -1.235%); texts/frame: 80 → 80 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|明显变慢；allocs/op, p95-ns 增长；需复核|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 → 6|794912.5 → 920816 (+125903.5, 15.839%)|21407.5 → 23221.5 (+1814, 8.474%)|288 → 307 (+19, 6.597%)|310 → 311|dispatch-ns/op: 7208.5 → 14442 (+7233.5, 100.347%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 296340 → 340989 (+44649, 15.067%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 525729.5 → 832458.5 (+306729, 58.344%); paint-ns/op: 343276 → 400189 (+56913, 16.579%); paints/op: 1.008 → 1.008 (0, -0.05%); publish-ns/op: 147817.5 → 163351 (+15533.5, 10.509%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|明显变慢；B/op, allocs/op, p95-ns 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 → 6|861132.5 → 910469.5 (+49337, 5.729%)|19997 → 20010.5 (+13.5, 0.068%)|270 → 272 (+2, 0.741%)|276 → 273|dispatch-ns/op: 11603 → 15844 (+4241, 36.551%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 325305 → 344407 (+19102, 5.872%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 689833.5 → 799042 (+109208.5, 15.831%); paint-ns/op: 365001.5 → 385432 (+20430.5, 5.597%); paints/op: 1.007 → 1.008 (+0.001, 0.099%); publish-ns/op: 159410.5 → 165088.5 (+5678, 3.562%); rects/frame: 39 → 39 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 → 6|834862 → 1055809 (+220947, 26.465%)|25022.5 → 27435.5 (+2413, 9.643%)|321 → 341.5 (+20.5, 6.386%)|336 → 352|dispatch-ns/op: 8610.5 → 16870.5 (+8260, 95.929%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 305723 → 379630.5 (+73907.5, 24.175%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 551396 → 936062.5 (+384666.5, 69.762%); paint-ns/op: 346483.5 → 432152 (+85668.5, 24.725%); paints/op: 1.008 → 1.009 (+0, 0.05%); publish-ns/op: 150353.5 → 173368 (+23014.5, 15.307%); rects/frame: 38.5 → 38.5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.06 ms > 1 ms (+6%)|新增超预算；明显变慢；B/op, allocs/op, p95-ns, publish-ns/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 → 6|972864 → 1015116.5 (+42252.5, 4.343%)|24067.5 → 24039 (-28.5, -0.118%)|306.5 → 304 (-2.5, -0.816%)|312 → 306|dispatch-ns/op: 11973 → 17278 (+5305, 44.308%); hits/frame: 69 → 69 (0, 0%); late-ns/op: 369485 → 374664.5 (+5179.5, 1.402%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 717687.5 → 813458.5 (+95771, 13.344%); paint-ns/op: 387701 → 405219 (+17518, 4.518%); paints/op: 1.004 → 1.006 (+0.002, 0.249%); publish-ns/op: 157538.5 → 170055 (+12516.5, 7.945%); rects/frame: 38.5 → 38 (-0.5, -1.299%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000; B≤131072; scale≤2|within → over; time 1.02 ms > 1 ms (+2%)|新增超预算；需复核|

### special (26)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 → 6|13372232.5 → 11704089.5 (-1668143, -12.475%)|5317641 → 5233457 (-84184, -1.583%)|3098.5 → 3162 (+63.5, 2.049%)|14855 → 6089||—|none → none|阈值内/可能波动|
|BenchmarkProjectTreeFirstExpand500|6 → 6|8092723 → 6896023.5 (-1196699.5, -14.787%)|15636077 → 15706142.5 (+70065.5, 0.448%)|3959.5 → 3961 (+1.5, 0.038%)|3967 → 3991||—|none → none|分配峰值增加；需复核|
|BenchmarkProjectTreeResize1000|6 → 6|395993 → 468862 (+72869, 18.402%)|9237.5 → 9750 (+512.5, 5.548%)|78.5 → 82 (+3.5, 4.459%)|79 → 83||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkGitPanels/CommitPaint/1000changes|6 → 6|290058.5 → 354835 (+64776.5, 22.332%)|6824 → 6824 (0, 0%)|122 → 122 (0, 0%)|122 → 122||—|none → none|明显变慢；需复核|
|BenchmarkGitPanels/CommitScroll/1000changes|6 → 6|350265.5 → 435649 (+85383.5, 24.377%)|10940 → 10940 (0, 0%)|130 → 130 (0, 0%)|130 → 130||—|none → none|明显变慢；需复核|
|BenchmarkGitPanels/DiffPaint/5000lines|6 → 6|480710.5 → 566513.5 (+85803, 17.849%)|7400 → 7400 (0, 0%)|146 → 146 (0, 0%)|146 → 146||—|none → none|明显变慢；需复核|
|BenchmarkGitPanels/DiffScroll/5000lines|6 → 6|527964.5 → 666589 (+138624.5, 26.256%)|7720 → 7720 (0, 0%)|148 → 148 (0, 0%)|148 → 148||—|none → none|明显变慢；需复核|
|BenchmarkGitLogAppend100/Projection/1000|6 → 6|5954474 → 7061270.5 (+1106796.5, 18.588%)|2491463.5 → 2473962.5 (-17501, -0.702%)|12061.5 → 12060.5 (-1, -0.008%)|12064 → 12063||—|none → none|明显变慢；需复核|
|BenchmarkGitLogAppend100/Page/1000|6 → 6|6351974.5 → 10662734 (+4310759.5, 67.865%)|2853739.5 → 2844487 (-9252.5, -0.324%)|12252 → 12252.5 (+0.5, 0.004%)|12253 → 12253|publish-ns/op: 10315 → 16698 (+6383, 61.881%)|—|none → none|明显变慢；publish-ns/op 增长；需复核|
|BenchmarkGitLogAppend100/Projection/5000|6 → 6|27886203 → 40249350 (+12363147, 44.334%)|13450615 → 13126814 (-323801, -2.407%)|55727 → 55724.5 (-2.5, -0.004%)|55735 → 55733||—|none → none|明显变慢；需复核|
|BenchmarkGitLogAppend100/Page/5000|6 → 6|28647484.5 → 41725025.5 (+13077541, 45.65%)|14902294 → 14509248 (-393046, -2.637%)|55819.5 → 55817 (-2.5, -0.004%)|55823 → 55820|publish-ns/op: 12329 → 26083 (+13754, 111.558%)|—|none → none|明显变慢；publish-ns/op 增长；需复核|
|BenchmarkGitLogAppend100/Projection/10000|6 → 6|55603088.5 → 84091792 (+28488703.5, 51.236%)|29611942 → 31274103.5 (+1662161.5, 5.613%)|110347 → 110361 (+14, 0.013%)|110349 → 110362||—|none → none|明显变慢；B/op 增长；分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Page/10000|6 → 6|58959828 → 71239395.5 (+12279567.5, 20.827%)|31202347 → 33696490 (+2494143, 7.993%)|110468 → 110490 (+22, 0.02%)|110486 → 110493|publish-ns/op: 11203.5 → 15423.5 (+4220, 37.667%)|—|none → none|明显变慢；B/op, publish-ns/op 增长；分配峰值增加；需复核|
|BenchmarkGitLogSteady/Rows10k/query=|6 → 6|25.22 → 28.33 (+3.11, 12.331%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=topic09|6 → 6|26.705 → 28.15 (+1.445, 5.411%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Selection10k|6 → 6|275.55 → 295.95 (+20.4, 7.403%)|272 → 272 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|6 → 6|459360.5 → 417471 (-41889.5, -9.119%)|5512.5 → 5407.5 (-105, -1.905%)|83 → 83 (0, 0%)|86 → 85||—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/wheel/10MiB|6 → 6|464545.5 → 513358 (+48812.5, 10.508%)|3075.5 → 3073 (-2.5, -0.081%)|58.5 → 58 (-0.5, -0.855%)|124 → 124|p99-ns: 1333104.5 → 1329771 (-3333.5, -0.25%); worst-ns: 1481208.5 → 1649791.5 (+168583, 11.381%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/fling/10MiB|6 → 6|1382220.5 → 1470442.5 (+88222, 6.383%)|11450.5 → 11436.5 (-14, -0.122%)|173 → 173 (0, 0%)|173 → 173|p99-ns: 2753271 → 2759812.5 (+6541.5, 0.238%); worst-ns: 2785395.5 → 3211396 (+426000.5, 15.294%)|—|none → none|worst-ns 增长；需复核|
|BenchmarkMarkdownEditing/selection/5actions|6 → 6|968312.5 → 863375 (-104937.5, -10.837%)|67024.5 → 66884 (-140.5, -0.21%)|258 → 257 (-1, -0.388%)|258 → 257||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashInput/6headings|6 → 6|960543 → 821883.5 (-138659.5, -14.436%)|19968.5 → 19860 (-108.5, -0.543%)|279.5 → 279 (-0.5, -0.179%)|280 → 280||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashPaint/13items|6 → 6|334550 → 294996.5 (-39553.5, -11.823%)|2955.5 → 2950 (-5.5, -0.186%)|74 → 74 (0, 0%)|74 → 74||—|none → none|阈值内/可能波动|
|BenchmarkPluginProcessView/Paint/1000rows|6 → 6|232650 → 203650 (-29000, -12.465%)|2120 → 2120 (0, 0%)|44 → 44 (0, 0%)|44 → 44||—|none → none|阈值内/可能波动|
|BenchmarkChromeEditorScroll/default|6 → 6|714627 → 917080.5 (+202453.5, 28.33%)|12279 → 15196.5 (+2917.5, 23.76%)|99 → 112.5 (+13.5, 13.636%)|100 → 123||—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkChromeEditorScroll/rebound|6 → 6|737993.5 → 740090 (+2096.5, 0.284%)|12606 → 12812 (+206, 1.634%)|101 → 102 (+1, 0.99%)|108 → 112||—|none → none|分配峰值增加；需复核|
|BenchmarkChromeTooltips|6 → 6|44.635 → 42.84 (-1.795, -4.022%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|

### encoding (9)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|6 → 6|291061667 → 459988250 (+168926583, 58.038%)|393898496 → 393489848 (-408648, -0.104%)|40139.5 → 40204.5 (+65, 0.162%)|40304 → 41730|MB/s: 213.435 → 135.04 (-78.395, -36.73%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|6 → 6|298941812.5 → 292770229.5 (-6171583, -2.064%)|411766176 → 409545016 (-2221160, -0.539%)|47031.5 → 47116 (+84.5, 0.18%)|47764 → 47571|MB/s: 207.75 → 212.13 (+4.38, 2.108%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|6 → 6|1093028646 → 1076978896 (-16049750, -1.468%)|362422024 → 357715112 (-4706912, -1.299%)|1470 → 1452.5 (-17.5, -1.19%)|1534 → 1497|MB/s: 56.9 → 57.67 (+0.77, 1.353%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|6 → 6|319411208 → 590131750 (+270720542, 84.756%)|536458048 → 540686896 (+4228848, 0.788%)|41302.5 → 41410.5 (+108, 0.261%)|41338 → 41809|MB/s: 357.53 → 193.525 (-164.005, -45.872%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|6 → 6|340751167 → 406687291 (+65936124, 19.35%)|552251044 → 553126716 (+875672, 0.159%)|48477 → 48880 (+403, 0.831%)|48977 → 50705|MB/s: 335.145 → 280.84 (-54.305, -16.203%)|—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|6 → 6|375265437 → 413063229 (+37797792, 10.072%)|483518412 → 476367892 (-7150520, -1.479%)|1480 → 1463.5 (-16.5, -1.115%)|1501 → 1537|MB/s: 304.32 → 276.465 (-27.855, -9.153%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|6 → 6|82250875 → 81413208.5 (-837666.5, -1.018%)|85072936 → 85073416 (+480, 0.001%)|38736 → 38736 (0, 0%)|38760 → 38747|MB/s: 819.11 → 824.315 (+5.205, 0.635%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|6 → 6|88775646 → 100035375 (+11259729, 12.683%)|96056240 → 96075984 (+19744, 0.021%)|45348 → 45436.5 (+88.5, 0.195%)|45585 → 45606|MB/s: 755.955 → 670.905 (-85.05, -11.251%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|6 → 6|37022083.5 → 39709937.5 (+2687854, 7.26%)|6703872 → 6703872 (0, 0%)|99 → 99 (0, 0%)|118 → 118|MB/s: 1812.675 → 1689.985 (-122.69, -6.768%)|—|none → none|阈值内/可能波动|

### modules (61)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkDocBlockPaint|6 → 6|12615.5 → 13512.5 (+897, 7.11%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDocBlockScroll|6 → 6|12605 → 13527.5 (+922.5, 7.319%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkTableScroll|6 → 6|225398.5 → 306307.5 (+80909, 35.896%)|8757.5 → 9009 (+251.5, 2.872%)|231 → 231 (0, 0%)|231 → 231||—|none → none|明显变慢；需复核|
|BenchmarkTableKeyDown|6 → 6|436727.5 → 605674.5 (+168947, 38.685%)|21619.5 → 21467.5 (-152, -0.703%)|610 → 606.5 (-3.5, -0.574%)|610 → 608||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/GitStatus/2000files|6 → 6|22987701 → 40939650 (+17951949, 78.094%)|106727 → 107195 (+468, 0.439%)|191 → 195 (+4, 2.094%)|228 → 233||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitDiff/2000lines|6 → 6|21420741.5 → 24367061 (+2946319.5, 13.755%)|2028868.5 → 2029613.5 (+745, 0.037%)|12795 → 12804.5 (+9.5, 0.074%)|12835 → 12820||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitHistoryPage/100|6 → 6|12794904.5 → 16726507 (+3931602.5, 30.728%)|118527 → 118667.5 (+140.5, 0.119%)|462 → 471 (+9, 1.948%)|474 → 489||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitCommitFiles|6 → 6|17555657.5 → 20731009 (+3175351.5, 18.087%)|2361.5 → 2486 (+124.5, 5.272%)|21.5 → 24 (+2.5, 11.628%)|29 → 29||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/GitReferences/100|6 → 6|111138240 → 116758520.5 (+5620280.5, 5.057%)|72520 → 72636 (+116, 0.16%)|250.5 → 250.5 (0, 0%)|314 → 305||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitBlame/2000lines|6 → 6|57379922 → 69036347.5 (+11656425.5, 20.314%)|798213 → 798048 (-165, -0.021%)|43 → 43 (0, 0%)|62 → 75||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitGraph/5000|6 → 6|25528268 → 31609000 (+6080732, 23.82%)|12472062 → 13225816.5 (+753754.5, 6.044%)|49604 → 49614.5 (+10.5, 0.021%)|49660 → 49678||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/ListDirectories/2000files|6 → 6|15802400 → 20130248.5 (+4327848.5, 27.387%)|877731 → 877506 (-225, -0.026%)|4233 → 4234.5 (+1.5, 0.035%)|4244 → 4245||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/ReadFile/2000lines|6 → 6|258750.5 → 327514 (+68763.5, 26.575%)|95732.5 → 95730 (-2.5, -0.003%)|23 → 23 (0, 0%)|23 → 23||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/ProjectTreeRows/20000|6 → 6|10850704.5 → 13421591 (+2570886.5, 23.693%)|6374952.5 → 6724642.5 (+349690, 5.485%)|123.5 → 128 (+4.5, 3.644%)|139 → 135||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/MarkdownEditPlan|6 → 6|11118 → 12684.5 (+1566.5, 14.09%)|1662.5 → 1662 (-0.5, -0.03%)|20 → 20 (0, 0%)|20 → 20||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/MarkdownOutline/500|6 → 6|2889596 → 3698403 (+808807, 27.99%)|601244.5 → 604004.5 (+2760, 0.459%)|531 → 532 (+1, 0.188%)|533 → 534||—|none → none|明显变慢；分配峰值增加；需复核|
|BenchmarkCoreCommand/HoverDoc|6 → 6|280232.5 → 355949 (+75716.5, 27.019%)|93437.5 → 93426 (-11.5, -0.012%)|284 → 284 (0, 0%)|285 → 284||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/MergeCompletions/4000|6 → 6|404220.5 → 438821.5 (+34601, 8.56%)|229232.5 → 226419 (-2813.5, -1.227%)|37.5 → 37 (-0.5, -1.333%)|38 → 38||—|none → none|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/100KiB|6 → 6|305641.5 → 332394 (+26752.5, 8.753%)|243580 → 242104 (-1476, -0.606%)|15 → 15 (0, 0%)|15 → 15|MB/s: 335.07 → 308.15 (-26.92, -8.034%)|—|none → none|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/1MiB|6 → 6|3286203 → 3613551.5 (+327348.5, 9.961%)|3415229 → 3481387.5 (+66158.5, 1.937%)|29 → 28.5 (-0.5, -1.724%)|30 → 31|MB/s: 319.085 → 290.18 (-28.905, -9.059%)|—|none → none|分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/8MiB|6 → 6|30311623 → 29904406.5 (-407216.5, -1.343%)|27773740.5 → 28955131.5 (+1181391, 4.254%)|30.5 → 30.5 (0, 0%)|33 → 35|MB/s: 276.745 → 281.98 (+5.235, 1.892%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/text|6 → 6|4179563.5 → 3665431 (-514132.5, -12.301%)|1931280.5 → 1930592.5 (-688, -0.036%)|1550 → 1545 (-5, -0.323%)|1553 → 1549|MB/s: 62.73 → 71.535 (+8.805, 14.036%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|6 → 6|4973552 → 4369556.5 (-603995.5, -12.144%)|2644995 → 2643203.5 (-1791.5, -0.068%)|1696 → 1688 (-8, -0.472%)|1699 → 1692|MB/s: 52.715 → 60.005 (+7.29, 13.829%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/32768/text|6 → 6|3705660.5 → 3286116 (-419544.5, -11.322%)|2005889.5 → 2007251 (+1361.5, 0.068%)|248 → 248.5 (+0.5, 0.202%)|249 → 251|MB/s: 70.755 → 79.79 (+9.035, 12.769%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|6 → 6|4369789 → 3825732 (-544057, -12.45%)|2676349.5 → 2679000.5 (+2651, 0.099%)|272.5 → 274 (+1.5, 0.55%)|275 → 276|MB/s: 60.005 → 68.535 (+8.53, 14.215%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/utf8/4096/text|6 → 6|4642179.5 → 4862374.5 (+220195, 4.743%)|1937336.5 → 1935912 (-1424.5, -0.074%)|1528.5 → 1526 (-2.5, -0.164%)|1533 → 1530|MB/s: 56.48 → 54.815 (-1.665, -2.948%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|6 → 6|5283118 → 4746909.5 (-536208.5, -10.149%)|2655749 → 2655849 (+100, 0.004%)|1668 → 1668 (0, 0%)|1672 → 1671|MB/s: 49.63 → 55.27 (+5.64, 11.364%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/text|6 → 6|4160735 → 3650230.5 (-510504.5, -12.27%)|2003885 → 2001791 (-2094, -0.104%)|249 → 247 (-2, -0.803%)|251 → 250|MB/s: 63.015 → 71.83 (+8.815, 13.989%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|6 → 6|4662261 → 4092311 (-569950, -12.225%)|2674647.5 → 2678030.5 (+3383, 0.126%)|273 → 273.5 (+0.5, 0.183%)|278 → 278|MB/s: 56.24 → 64.07 (+7.83, 13.922%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|6 → 6|5306198.5 → 4646774 (-659424.5, -12.427%)|2661631 → 2660873 (-758, -0.028%)|1680 → 1674.5 (-5.5, -0.327%)|1686 → 1679|MB/s: 49.405 → 56.415 (+7.01, 14.189%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|6 → 6|4687899 → 4099217 (-588682, -12.557%)|2677110 → 2674776 (-2334, -0.087%)|271.5 → 272 (+0.5, 0.184%)|273 → 273|MB/s: 55.925 → 63.955 (+8.03, 14.359%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 → 6|5737069 → 5012866.5 (-724202.5, -12.623%)|2702144 → 2701352 (-792, -0.029%)|1682.5 → 1683 (+0.5, 0.03%)|1686 → 1686|MB/s: 45.705 → 52.305 (+6.6, 14.44%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 → 6|5110530.5 → 4489085 (-621445.5, -12.16%)|2671959.5 → 2669559.5 (-2400, -0.09%)|268.5 → 267.5 (-1, -0.372%)|271 → 271|MB/s: 51.31 → 58.415 (+7.105, 13.847%)|—|none → none|阈值内/可能波动|
|BenchmarkRankNamesMarketplace1000|6 → 6|3200632 → 2948219 (-252413, -7.886%)|374123 → 374267 (+144, 0.038%)|31 → 31 (0, 0%)|32 → 32||—|none → none|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/warm|6 → 6|21450165 → 19060984 (-2389181, -11.138%)|41616.5 → 41521 (-95.5, -0.229%)|141 → 140 (-1, -0.709%)|141 → 145||—|none → none|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/rebuild|6 → 6|36400031 → 32619340.5 (-3780690.5, -10.387%)|42585 → 42988 (+403, 0.946%)|155 → 158 (+3, 1.935%)|169 → 169||—|none → none|阈值内/可能波动|
|BenchmarkWorkspaceSearchIndex/warm|6 → 6|6369218.5 → 6335442 (-33776.5, -0.53%)|141351.5 → 141222 (-129.5, -0.092%)|349.5 → 347.5 (-2, -0.572%)|354 → 350||—|none → none|阈值内/可能波动|
|BenchmarkWorkspaceSearchIndex/rebuild|6 → 6|55645474 → 48387275 (-7258199, -13.044%)|144114 → 144120 (+6, 0.004%)|384.5 → 384.5 (0, 0%)|385 → 397||—|none → none|分配峰值增加；需复核|
|BenchmarkTokenizeJava|6 → 6|766110 → 804349 (+38239, 4.991%)|10887 → 11258.5 (+371.5, 3.412%)|128.5 → 131.5 (+3, 2.335%)|129 → 135|ns/line: 7898 → 8292 (+394, 4.989%)|—|none → none|分配峰值增加；需复核|
|BenchmarkHighlighterLine|6 → 6|19.63 → 20.355 (+0.725, 3.693%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterTypeLetter|6 → 6|258553.5 → 263419.5 (+4866, 1.882%)|5041 → 5050 (+9, 0.179%)|58 → 58 (0, 0%)|58 → 58||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterKeystroke|6 → 6|1542.5 → 1515 (-27.5, -1.783%)|1824 → 1824 (0, 0%)|6 → 6 (0, 0%)|6 → 6||—|none → none|阈值内/可能波动|
|BenchmarkSettingsInstalledIconReopen|6 → 6|770265.5 → 845664 (+75398.5, 9.789%)|2920921.5 → 2921250 (+328.5, 0.011%)|128 → 128 (0, 0%)|128 → 128|icon-reads/op: 0 → 0 (0, n/a)|—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/general|6 → 6|90716 → 101167 (+10451, 11.521%)|767.5 → 797 (+29.5, 3.844%)|6 → 6 (0, 0%)|6 → 6||—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/editor|6 → 6|123468.5 → 143018.5 (+19550, 15.834%)|1234.5 → 1315.5 (+81, 6.561%)|7 → 7 (0, 0%)|7 → 7||—|none → none|明显变慢；B/op 增长；需复核|
|BenchmarkSettingsPagePaint/fonts|6 → 6|164884.5 → 188854 (+23969.5, 14.537%)|10592 → 10703.5 (+111.5, 1.053%)|144 → 144 (0, 0%)|144 → 144||—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/keymap|6 → 6|226301 → 257797 (+31496, 13.918%)|24293 → 24293 (0, 0%)|234 → 234 (0, 0%)|234 → 234||—|none → none|阈值内/可能波动|
|BenchmarkSettingsPagePaint/plugins|6 → 6|216378 → 241925.5 (+25547.5, 11.807%)|48028 → 48031 (+3, 0.006%)|68 → 68 (0, 0%)|68 → 68||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/sessions|6 → 6|727863.5 → 833231.5 (+105368, 14.476%)|523800 → 523800 (0, 0%)|6146 → 6146 (0, 0%)|6146 → 6146||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/library|6 → 6|187697 → 211363 (+23666, 12.609%)|5112 → 5112 (0, 0%)|48 → 48 (0, 0%)|48 → 48||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/usage|6 → 6|393703 → 423075.5 (+29372.5, 7.461%)|21016 → 21016 (0, 0%)|393 → 393 (0, 0%)|393 → 393||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/agents|6 → 6|192899 → 205234 (+12335, 6.395%)|27336 → 27336 (0, 0%)|121 → 121 (0, 0%)|121 → 121||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/providers|6 → 6|155368.5 → 162749 (+7380.5, 4.75%)|6500 → 6500 (0, 0%)|78 → 78 (0, 0%)|78 → 78||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/inside/2000rows|6 → 6|2983553 → 2979125 (-4428, -0.148%)|304991.5 → 304908.5 (-83, -0.027%)|860 → 860.5 (+0.5, 0.058%)|861 → 862||—|none → none|分配峰值增加；需复核|
|BenchmarkPluginNativeView/Paint/inside/2000rows|6 → 6|108342.5 → 92605.5 (-15737, -14.525%)|20487.5 → 20480 (-7.5, -0.037%)|455 → 455 (0, 0%)|455 → 455||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|6 → 6|201594.5 → 158626.5 (-42968, -21.314%)|36721 → 33335 (-3386, -9.221%)|842.5 → 766 (-76.5, -9.08%)|881 → 827||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Key/inside/2000rows|6 → 6|158436.5 → 137869 (-20567.5, -12.982%)|260760.5 → 260748 (-12.5, -0.005%)|484 → 484 (0, 0%)|485 → 485||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/process/2000rows|6 → 6|15968051.5 → 14796543 (-1171508.5, -7.337%)|635602 → 635064.5 (-537.5, -0.085%)|1482 → 1479.5 (-2.5, -0.169%)|1486 → 1484||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/process/2000rows|6 → 6|122685 → 98983.5 (-23701.5, -19.319%)|22544 → 22542.5 (-1.5, -0.007%)|460 → 460 (0, 0%)|460 → 460||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Scroll/process/2000rows|6 → 6|317705 → 254331 (-63374, -19.947%)|62684 → 60551 (-2133, -3.403%)|1046.5 → 1004.5 (-42, -4.013%)|1054 → 1008||—|none → none|耗时改善|
|BenchmarkPluginNativeView/Key/process/2000rows|6 → 6|402833 → 341213 (-61620, -15.297%)|295591 → 295582 (-9, -0.003%)|935.5 → 936 (+0.5, 0.053%)|936 → 936||—|none → none|耗时改善|

### terminal (30)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWritePlainText|6 → 6|210514.5 → 179165 (-31349.5, -14.892%)|1098.5 → 943.5 (-155, -14.11%)|8 → 7 (-1, -12.5%)|9 → 7|cpu-MB/s: 496.8 → 568.2 (+71.4, 14.372%); cpu-ns/op: 205325.5 → 179520 (-25805.5, -12.568%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteColoredText|6 → 6|613723 → 540585 (-73138, -11.917%)|2988.5 → 2623 (-365.5, -12.23%)|25.5 → 22 (-3.5, -13.725%)|26 → 23|cpu-MB/s: 200.3 → 221.5 (+21.2, 10.584%); cpu-ns/op: 599172 → 541812 (-57360, -9.573%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteCJKText|6 → 6|914362.5 → 784001.5 (-130361, -14.257%)|5084.5 → 4342.5 (-742, -14.593%)|38 → 32 (-6, -15.789%)|38 → 33|cpu-MB/s: 220.8 → 250.8 (+30, 13.587%); cpu-ns/op: 892229 → 785480.5 (-106748.5, -11.964%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteScrollback|6 → 6|1258279 → 1128989.5 (-129289.5, -10.275%)|3987.5 → 3537.5 (-450, -11.285%)|84.5 → 75 (-9.5, -11.243%)|86 → 76|cpu-MB/s: 104.95 → 113.9 (+8.95, 8.528%); cpu-ns/op: 1228005 → 1131449.5 (-96555.5, -7.863%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteScrollbackWide|6 → 6|4925511 → 4277704 (-647807, -13.152%)|27294.5 → 26472 (-822.5, -3.013%)|206 → 200 (-6, -2.913%)|227 → 204|cpu-MB/s: 503.85 → 563.7 (+59.85, 11.879%); cpu-ns/op: 4802799.5 → 4293066 (-509733.5, -10.613%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteFullScreenRedraw|6 → 6|10333 → 9188 (-1145, -11.081%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 250.1 → 272.95 (+22.85, 9.136%); cpu-ns/op: 10053 → 9209.5 (-843.5, -8.391%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteFullScreenRedrawStamped|6 → 6|10263.5 → 9154 (-1109.5, -10.81%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 250.95 → 274.05 (+23.1, 9.205%); cpu-ns/op: 10018 → 9173 (-845, -8.435%)|—|none → none|阈值内/可能波动|
|BenchmarkRow|6 → 6|563.85 → 505.15 (-58.7, -10.411%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkOSC52ClipboardWrite|6 → 6|109.25 → 98.29 (-10.96, -10.032%)|16 → 16 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/live|6 → 6|66.885 → 55.885 (-11, -16.446%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/scrolled|6 → 6|61.37 → 55.605 (-5.765, -9.394%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/1024|6 → 6|9874794 → 8862294.5 (-1012499.5, -10.253%)|8450411.5 → 8450405 (-6.5, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.185 → 2.43 (+0.245, 11.213%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/2048|6 → 6|39173673.5 → 35287302 (-3886371.5, -9.921%)|33622880 → 33622880 (0, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 2.105 → 2.34 (+0.235, 11.164%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/1024|6 → 6|14266294.5 → 12740186.5 (-1526108, -10.697%)|5803046 → 5803040 (-6, 0%)|12 → 12 (0, 0%)|12 → 12|MB/s: 24.055 → 26.94 (+2.885, 11.993%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/2048|6 → 6|55857041.5 → 50537989.5 (-5319052, -9.523%)|23104560 → 23104560 (0, 0%)|13 → 13 (0, 0%)|13 → 13|MB/s: 24.54 → 27.125 (+2.585, 10.534%)|—|none → none|阈值内/可能波动|
|BenchmarkImagesUnused|6 → 6|1.899 → 1.788 (-0.111, -5.844%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkEncodeKittyKey|6 → 6|53.085 → 47.36 (-5.725, -10.785%)|32 → 32 (0, 0%)|3 → 3 (0, 0%)|3 → 3||—|none → none|阈值内/可能波动|
|BenchmarkLinksAtScrollback|6 → 6|77.585 → 74.375 (-3.21, -4.137%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollback|6 → 6|1804232 → 1708044 (-96188, -5.331%)|4480230 → 4480219.5 (-10.5, 0%)|5000 → 5000 (0, 0%)|5000 → 5000||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollbackOneMatch|6 → 6|1812521.5 → 1728299 (-84222.5, -4.647%)|4480298 → 4480286.5 (-11.5, 0%)|5001 → 5001 (0, 0%)|5001 → 5001||—|none → none|阈值内/可能波动|
|BenchmarkLinksResultLimit|6 → 6|5959 → 5478.5 (-480.5, -8.063%)|1024 → 1024 (0, 0%)|16 → 16 (0, 0%)|16 → 16||—|none → none|阈值内/可能波动|
|BenchmarkLinksOSC8Scrollback|6 → 6|844.55 → 781.1 (-63.45, -7.513%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkAppendMouse|6 → 6|17.52 → 15.72 (-1.8, -10.274%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkFillHistory|6 → 6|2709970.5 → 2452026 (-257944.5, -9.518%)|2660614 → 2660611 (-3, 0%)|20166 → 20166 (0, 0%)|20166 → 20166||—|none → none|阈值内/可能波动|
|BenchmarkResizeHistory|6 → 6|2510110.5 → 2289122 (-220988.5, -8.804%)|2654411.5 → 2651364 (-3047.5, -0.115%)|15292 → 15275 (-17, -0.111%)|15348 → 15322||—|none → none|阈值内/可能波动|
|BenchmarkSearchScrollback|6 → 6|1433586.5 → 1310515 (-123071.5, -8.585%)|278 → 277 (-1, -0.36%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkSelectedText|6 → 6|14233 → 12921.5 (-1311.5, -9.215%)|4864 → 4864 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/default|6 → 6|91.23 → 77.61 (-13.62, -14.929%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/custom|6 → 6|69.835 → 61.635 (-8.2, -11.742%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWidth|6 → 6|62.015 → 54.675 (-7.34, -11.836%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|


[基线版本及校验值](second-base-revision.json.txt) · [修订版及校验值](second-head-revision.json.txt) · [编辑器预算](second-editor-budgets.json.txt) · [工作台预算](second-workbench-budgets.json.txt)

[首轮报告](performance.md) · [复查说明](repeat-review.md)
