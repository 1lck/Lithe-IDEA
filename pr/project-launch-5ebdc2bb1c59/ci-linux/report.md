# 依赖性能对照

Head: `5ebdc2bb1c592eb781d20fcda3dfd2bc2fa1b556` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@272c3e71bfbd5281c6c474302d6801b3de515a00` (release) · go version go1.27.5 linux/amd64, rustc 1.100.0 (0ef1bc386 2026-11-09) · github-hosted-ubuntu-22.04 / linux/amd64 / AMD EPYC 7763 64-Core Processor

全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。
内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。

base: [editor.txt](base/editor.txt) [workbench.txt](base/workbench.txt) [special.txt](base/special.txt) [encoding.txt](base/encoding.txt) [modules.txt](base/modules.txt) [agentManager.txt](base/agentManager.txt) [terminal.txt](base/terminal.txt) [checks.jsonl](base/checks.jsonl) [history-1.txt](base/history-1.txt) [history-2.txt](base/history-2.txt) [history-3.txt](base/history-3.txt) [history-4.txt](base/history-4.txt) [history-5.txt](base/history-5.txt) [history-6.txt](base/history-6.txt)
head: [editor.txt](head/editor.txt) [workbench.txt](head/workbench.txt) [special.txt](head/special.txt) [encoding.txt](head/encoding.txt) [modules.txt](head/modules.txt) [agentManager.txt](head/agentManager.txt) [terminal.txt](head/terminal.txt) [checks.jsonl](head/checks.jsonl) [history-1.txt](head/history-1.txt) [history-2.txt](head/history-2.txt) [history-3.txt](head/history-3.txt) [history-4.txt](head/history-4.txt) [history-5.txt](head/history-5.txt) [history-6.txt](head/history-6.txt)

[编辑器 compare](editor-compare.md) · [工作台 compare](workbench-compare.md)

- release: 未提供，未验证累计变化
- fixed: 未提供，未验证累计变化

**确定性失败 0，需复核 64**

- base: BenchmarkEditorViewPacedFrames/open-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/100KiB 分配峰值增加；需复核
- base: BenchmarkEditorViewPacedFrames/scroll/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/json/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB 已有超预算；分配峰值增加；需复核
- base: BenchmarkEditorViewWrapSettle/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/open-wrap/10MiB 分配峰值增加；需复核
- base: BenchmarkEditorViewWorstFrame/jump-wrap/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/1000files 明显变慢；B/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchOpenProject/tree/20000files 明显变慢；B/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/1000rows 明显变慢；需复核
- base: BenchmarkWorkbenchTreeExpand/folder100/20000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeSelect/click/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchTreeScroll/wheel/1000rows 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/1000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/warm/20000files 已有超预算；分配峰值增加；需复核
- base: BenchmarkWorkbenchSearch/cold/20000files 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/line/0lines B/op 增长；分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputAppend/64KiB/0lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchOutputScroll/wheel/4000lines 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpoint/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointBelow/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchType/breakpointEnd/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/console/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/console/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/100KiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchTypeLayers/output/10MiB 分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/10turns 分配峰值增加；需复核
- base: BenchmarkWorkbenchAgentStream/delta/400turns 已有超预算；明显变慢；需复核
- base: BenchmarkOpenProjectWithSyntheticBuildBackend 明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkProjectTreeFirstExpand500 明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/5000 分配峰值增加；需复核
- base: BenchmarkGitLogAppend100/Page/10000 分配峰值增加；需复核
- base: BenchmarkMarkdownEditing/selection/5actions 分配峰值增加；需复核
- base: BenchmarkChromeEditorScroll/default B/op 增长；需复核
- base: BenchmarkChromeEditorScroll/rebound B/op 增长；分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/write/gbk/64MiB 明显变慢；需复核
- base: BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB 分配峰值增加；需复核
- base: BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitStatus/2000files 明显变慢；allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitDiff/2000lines 分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitHistoryPage/100 allocs/op 增长；分配峰值增加；需复核
- base: BenchmarkCoreCommand/GitBlame/2000lines 分配峰值增加；需复核
- base: BenchmarkCoreCommand/ProjectTreeRows/20000 分配峰值增加；需复核
- base: BenchmarkCoreCommand/HoverDoc 明显变慢；需复核
- base: BenchmarkCoreCommand/MergeCompletions/4000 分配峰值增加；需复核
- base: BenchmarkCoreToggleLineComment/8MiB 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/text 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/ascii/32768/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/utf8/4096/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes 分配峰值增加；需复核
- base: BenchmarkOutputEncodingBridge/gbk/32768/bytes 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/warm 分配峰值增加；需复核
- base: BenchmarkEverywhereSearchIndex/rebuild 分配峰值增加；需复核
- base: BenchmarkWorkspaceSearchIndex/warm 分配峰值增加；需复核
- base: BenchmarkSettingsPagePaint/keymap allocs/op 增长；分配峰值增加；需复核；耗时改善
- base: BenchmarkPluginNativeView/Scroll/process/2000rows 分配峰值增加；需复核
- base: BenchmarkWriteCJKText 分配峰值增加；需复核
- base: BenchmarkResizeHistory 分配峰值增加；需复核

## base → head

`f1300cb388ba8ab3d4d4fbd72951c0cc697e8fb8` · Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · 终端模块 Viva `github.com/Lithe-IDEA/viva@v0.7.2-0.20261226091543-5c199150ab9d` · Limn `github.com/ekesti/limn@v0.9.0` · Core `https://github.com/Lithe-IDEA/Lithe-core-rust.git@071597c429225f3bd34c4babaff03a6f17357c30` (release) · go version go1.27.5 linux/amd64, rustc 1.100.0 (0ef1bc386 2026-11-09) · github-hosted-ubuntu-22.04 / linux/amd64 / AMD EPYC 7763 64-Core Processor

查看历史 TestVcsFileHistoryLoadsPaginatesAndClears，独立测试进程峰值 RSS (B), 6 → 6：110606336 → 113979392 (+3373056, 3.05%)

确定性测试均通过：TestWheelFollowsFrameTime, TestWheelStopsAtBounds, TestWheelMotionDoesNotAllocate, TestLogViewportPrefetchesAheadOfFastScroll, TestChromeTooltipSteadyPaint, TestFindDoesNotAllocateDuringPaint

### editor (189)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkEditorRopeBuild/go/100KiB|6 → 6|22027 → 21599.5 (-427.5, -1.941%)|114234 → 114233.5 (-0.5, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 4650.09 → 4742.145 (+92.055, 1.98%)|ns≤253600 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorRopeBuild/go/10MiB|6 → 6|2374029 → 2479514 (+105485, 4.443%)|11315253.5 → 11315251 (-2.5, 0%)|5897 → 5897 (0, 0%)|5897 → 5897|MB/s: 4416.96 → 4229.235 (-187.725, -4.25%)|ns≤15828640 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/100KiB|6 → 6|423.6 → 430.8 (+7.2, 1.7%)|2528 → 2528 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤2000 (CPU 不符，未判); B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeTypePair/go/10MiB|6 → 6|637.75 → 646.85 (+9.1, 1.427%)|2976 → 2976 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤2000 (CPU 不符，未判); B≤8192; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/100KiB|6 → 6|324.25 → 323.4 (-0.85, -0.262%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500 (CPU 不符，未判); allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineStart/go/10MiB|6 → 6|598.3 → 595.85 (-2.45, -0.409%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500 (CPU 不符，未判); allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/100KiB|6 → 6|34.395 → 34.035 (-0.36, -1.047%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500 (CPU 不符，未判); allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeLineOf/go/10MiB|6 → 6|108.6 → 108.1 (-0.5, -0.46%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤500 (CPU 不符，未判); allocs≤0; scale≤2|over; scale 3.16x vs 100KiB > 2x → over; scale 3.18x vs 100KiB > 2x|已有超预算|
|BenchmarkEditorRopeViewportLines/go/100KiB|6 → 6|30801 → 30819 (+18, 0.058%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000 (CPU 不符，未判); allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeViewportLines/go/10MiB|6 → 6|46699.5 → 45500.5 (-1199, -2.567%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤50000 (CPU 不符，未判); allocs≤0; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/100KiB|6 → 6|9148.5 → 8808.5 (-340, -3.716%)|106496 → 106496 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 11196.665 → 11628.485 (+431.82, 3.857%)|ns≤61200 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorRopeBytes/go/10MiB|6 → 6|1363864 → 1266485 (-97379, -7.14%)|10493952 → 10493952 (0, 0%)|1 → 1 (0, 0%)|1 → 1|MB/s: 7688.435 → 8279.45 (+591.015, 7.687%)|ns≤5252880 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/100KiB|6 → 6|165062 → 163564.5 (-1497.5, -0.907%)|17986 → 17985 (-1, -0.006%)|54 → 54 (0, 0%)|54 → 54||ns≤10000000 (CPU 不符，未判); B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/go/1MiB|6 → 6|163305 → 162139.5 (-1165.5, -0.714%)|18440.5 → 18441.5 (+1, 0.005%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000 (CPU 不符，未判); B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/100KiB|6 → 6|151375.5 → 148633 (-2742.5, -1.812%)|17180.5 → 17182.5 (+2, 0.012%)|58 → 58 (0, 0%)|58 → 58||ns≤10000000 (CPU 不符，未判); B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/java/1MiB|6 → 6|149397 → 148598 (-799, -0.535%)|17641 → 17642.5 (+1.5, 0.009%)|62 → 62 (0, 0%)|62 → 62||ns≤10000000 (CPU 不符，未判); B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/100KiB|6 → 6|159329.5 → 156804 (-2525.5, -1.585%)|11017 → 11017 (0, 0%)|170 → 170 (0, 0%)|170 → 170||ns≤10000000 (CPU 不符，未判); B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxCandidates/markdown/1MiB|6 → 6|157891.5 → 157762 (-129.5, -0.082%)|11446.5 → 11446 (-0.5, -0.004%)|174 → 174 (0, 0%)|174 → 174||ns≤10000000 (CPU 不符，未判); B≤3145728|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/100KiB|6 → 6|179804.5 → 174052 (-5752.5, -3.199%)|92288.5 → 92292 (+3.5, 0.004%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000 (CPU 不符，未判); scale≤2|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/go/10MiB|6 → 6|190963.5 → 188641.5 (-2322, -1.216%)|111594.5 → 111596.5 (+2, 0.002%)|84 → 84 (0, 0%)|84 → 84||ns≤8300000 (CPU 不符，未判); scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/100KiB|6 → 6|195037 → 193374.5 (-1662.5, -0.852%)|111855 → 111857 (+2, 0.002%)|83 → 83 (0, 0%)|83 → 83||ns≤8300000 (CPU 不符，未判); scale≤2|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/java/10MiB|6 → 6|184236.5 → 185062 (+825.5, 0.448%)|95582 → 95585 (+3, 0.003%)|81 → 81 (0, 0%)|81 → 81||ns≤8300000 (CPU 不符，未判); scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/100KiB|6 → 6|170985.5 → 172758 (+1772.5, 1.037%)|110931.5 → 110931.5 (0, 0%)|224 → 224 (0, 0%)|224 → 224||ns≤8300000 (CPU 不符，未判); scale≤2|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportCold/markdown/10MiB|6 → 6|151841 → 152496.5 (+655.5, 0.432%)|101894 → 101894 (0, 0%)|166 → 166 (0, 0%)|166 → 166||ns≤8300000 (CPU 不符，未判); scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/100KiB|6 → 6|2166 → 2163.5 (-2.5, -0.115%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/go/10MiB|6 → 6|2250.5 → 2242.5 (-8, -0.355%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/100KiB|6 → 6|2196.5 → 2213.5 (+17, 0.774%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/java/10MiB|6 → 6|2147.5 → 2153.5 (+6, 0.279%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/100KiB|6 → 6|2067.5 → 2067 (-0.5, -0.024%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxViewportWarm/markdown/10MiB|6 → 6|2066.5 → 2063.5 (-3, -0.145%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤100000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/100KiB|6 → 6|5293.5 → 5251.5 (-42, -0.793%)|2530 → 2530 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/go/10MiB|6 → 6|5567 → 5581 (+14, 0.251%)|2962 → 2962 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/100KiB|6 → 6|5081 → 5027.5 (-53.5, -1.053%)|2530 → 2530 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/java/10MiB|6 → 6|5337 → 5370 (+33, 0.618%)|2962 → 2962 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/100KiB|6 → 6|5114.5 → 5088.5 (-26, -0.508%)|2530 → 2530 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤500000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeInLine/markdown/10MiB|6 → 6|5352.5 → 5338.5 (-14, -0.262%)|2962 → 2962 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤500000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/100KiB|6 → 6|75099 → 75560 (+461, 0.614%)|3091 → 3091 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/go/10MiB|6 → 6|84313 → 84666.5 (+353.5, 0.419%)|3586 → 3586 (0, 0%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/100KiB|6 → 6|85702 → 85383.5 (-318.5, -0.372%)|3129 → 3129 (0, 0%)|19 → 19 (0, 0%)|19 → 19||ns≤2000000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/java/10MiB|6 → 6|68785.5 → 68764 (-21.5, -0.031%)|3571 → 3571 (0, 0%)|23 → 23 (0, 0%)|23 → 23||ns≤2000000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/100KiB|6 → 6|78128.5 → 78029.5 (-99, -0.127%)|4848 → 4848 (0, 0%)|114 → 114 (0, 0%)|114 → 114||ns≤2000000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxTypeCatchUp/markdown/10MiB|6 → 6|68531.5 → 68353.5 (-178, -0.26%)|4649 → 4649 (0, 0%)|83 → 83 (0, 0%)|83 → 83||ns≤2000000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/go/100KiB|6 → 6|2511250 → 2524334.5 (+13084.5, 0.521%)|122728 → 122728 (0, 0%)|599 → 599 (0, 0%)|599 → 599|MB/s: 40.785 → 40.575 (-0.21, -0.515%)|ns≤5120000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/java/100KiB|6 → 6|2353463.5 → 2365263 (+11799.5, 0.501%)|104712 → 104712 (0, 0%)|573 → 573 (0, 0%)|573 → 573|MB/s: 43.515 → 43.305 (-0.21, -0.483%)|ns≤5120000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxFullPass/markdown/100KiB|6 → 6|1300516 → 1298017 (-2499, -0.192%)|98840 → 98840 (0, 0%)|1213 → 1213 (0, 0%)|1213 → 1213|MB/s: 78.815 → 78.97 (+0.155, 0.197%)|ns≤5120000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/go|6 → 6|96156 → 95161 (-995, -1.035%)|80200 → 80200 (0, 0%)|92 → 92 (0, 0%)|92 → 92||ns≤20000000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/java|6 → 6|99950.5 → 99136 (-814.5, -0.815%)|86359 → 86360 (+1, 0.001%)|93 → 93 (0, 0%)|93 → 93||ns≤20000000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxFirstUse/markdown|6 → 6|91787 → 92042 (+255, 0.278%)|76686.5 → 76685.5 (-1, -0.001%)|100 → 100 (0, 0%)|100 → 100||ns≤20000000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/100KiB|6 → 6|63009.5 → 62225 (-784.5, -1.245%)|36272 → 36272 (0, 0%)|157 → 157 (0, 0%)|157 → 157||ns≤253600 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/go/10MiB|6 → 6|8179552 → 8246096 (+66544, 0.814%)|3543920 → 3543920 (0, 0%)|13853 → 13853 (0, 0%)|13853 → 13853||ns≤15828640 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorSyntaxSemanticBuild/longline/100KiB|6 → 6|172647.5 → 173432.5 (+785, 0.455%)|622976 → 622976 (0, 0%)|16 → 16 (0, 0%)|16 → 16||ns≤253600 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/idle|6 → 6|27640 → 27605 (-35, -0.127%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 71348.5 → 70718 (-630.5, -0.884%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.218 → 0.219 (+0.001, 0.321%); worst-cpu-ns: 67706.5 → 69114.5 (+1408, 2.08%); worst-ns: 83841.5 → 92844.5 (+9003, 10.738%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewFrameJitter/busy|6 → 6|28901 → 30070 (+1169, 4.045%)|16 → 16 (0, 0%)|0 → 0 (0, n/a)|0 → 0|gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 77740 → 76798.5 (-941.5, -1.211%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); seconds: 0.233 → 0.234 (+0.001, 0.472%); worst-cpu-ns: 74454 → 72616 (-1838, -2.469%); worst-ns: 88842 → 82596 (-6246, -7.03%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/100KiB|6 → 6|477102 → 473904 (-3198, -0.67%)|3394 → 3392 (-2, -0.059%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 373.5 → 373.5 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/type/10MiB|6 → 6|475395 → 479342 (+3947, 0.83%)|4064.5 → 4080 (+15.5, 0.381%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/100KiB|6 → 6|476217.5 → 475430 (-787.5, -0.165%)|3398 → 3401 (+3, 0.088%)|6 → 6 (0, 0%)|6 → 6|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 372.5 → 372.5 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/enter/10MiB|6 → 6|479163.5 → 481749 (+2585.5, 0.54%)|4072 → 4062 (-10, -0.246%)|10 → 10 (0, 0%)|10 → 10|minimap-px/op: 320000 → 320000 (0, 0%); minimap-rows/op: 377.5 → 377.5 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/100KiB|6 → 6|34599 → 34471 (-128, -0.37%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewMinimapEdit/caret/10MiB|6 → 6|30974 → 30852 (-122, -0.394%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0|minimap-px/op: 0 → 0 (0, n/a); minimap-rows/op: 0 → 0 (0, n/a)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/open-wrap/100KiB|6 → 6|242262989.5 → 242282591.5 (+19602, 0.008%)|1169768 → 1169576 (-192, -0.016%)|3029.5 → 3017.5 (-12, -0.396%)|3033 → 3041|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 1212620.5 → 1153369 (-59251.5, -4.886%); paint-max-ns: 730204.5 → 664985.5 (-65219, -8.932%); wake-max-ns: 1029432.5 → 1046229 (+16796.5, 1.632%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/open-wrap/10MiB|6 → 6|241968849 → 242629434.5 (+660585.5, 0.273%)|3463160 → 3470328 (+7168, 0.207%)|3697 → 3715 (+18, 0.487%)|3722 → 3722|dropped: 0 → 0 (0, n/a); frames: 30 → 30 (0, 0%); late-max-ns: 1191280 → 1194147.5 (+2867.5, 0.241%); paint-max-ns: 415619.5 → 415852 (+232.5, 0.056%); wake-max-ns: 1048986 → 1034430.5 (-14555.5, -1.388%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewPacedFrames/scroll/100KiB|6 → 6|992328382.5 → 992412685 (+84302.5, 0.008%)|3512104 → 3521456 (+9352, 0.266%)|10008 → 10011.5 (+3.5, 0.035%)|10049 → 10063|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 1267885.5 → 1210237.5 (-57648, -4.547%); paint-max-ns: 325859 → 354818.5 (+28959.5, 8.887%); wake-max-ns: 1065060 → 1063536 (-1524, -0.143%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPacedFrames/scroll/10MiB|6 → 6|992090302.5 → 992430302.5 (+340000, 0.034%)|2525008 → 2513464 (-11544, -0.457%)|1177 → 1176.5 (-0.5, -0.042%)|1185 → 1204|dropped: 0 → 0 (0, n/a); frames: 120 → 120 (0, 0%); late-max-ns: 1166603.5 → 1168460.5 (+1857, 0.159%); paint-max-ns: 287832 → 281119.5 (-6712.5, -2.332%); wake-max-ns: 1054229 → 1066464.5 (+12235.5, 1.161%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewPaint/plain/100KiB|6 → 6|24563.5 → 24665.5 (+102, 0.415%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/plain/10MiB|6 → 6|21356 → 21453.5 (+97.5, 0.457%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/100KiB|6 → 6|37953 → 38012.5 (+59.5, 0.157%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/large-fold/10MiB|6 → 6|39753 → 39774 (+21, 0.053%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/100KiB|6 → 6|35369.5 → 35278 (-91.5, -0.259%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/go/10MiB|6 → 6|27207 → 27265 (+58, 0.213%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/100KiB|6 → 6|40254 → 40058.5 (-195.5, -0.486%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/indent-guides/10MiB|6 → 6|32736.5 → 32630.5 (-106, -0.324%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/100KiB|6 → 6|37930.5 → 37934 (+3.5, 0.009%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/java/10MiB|6 → 6|27118 → 27097 (-21, -0.077%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/100KiB|6 → 6|35241 → 35186 (-55, -0.156%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/wrap/10MiB|6 → 6|27854 → 27711 (-143, -0.513%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/100KiB|6 → 6|35805.5 → 35743 (-62.5, -0.175%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/minimap/10MiB|6 → 6|28442.5 → 27533 (-909.5, -3.198%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/100KiB|6 → 6|8061.5 → 8094.5 (+33, 0.409%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline/10MiB|6 → 6|8063.5 → 8065 (+1.5, 0.019%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/100KiB|6 → 6|64453 → 64432 (-21, -0.033%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/longline-wrap/10MiB|6 → 6|73314 → 73265 (-49, -0.067%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/100KiB|6 → 6|41736 → 41599 (-137, -0.328%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/cjk/10MiB|6 → 6|34730 → 34750.5 (+20.5, 0.059%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/100KiB|6 → 6|41768 → 41923.5 (+155.5, 0.372%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/mixed/10MiB|6 → 6|44056.5 → 44133.5 (+77, 0.175%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/100KiB|6 → 6|35882.5 → 35807 (-75.5, -0.21%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/selection/10MiB|6 → 6|27610.5 → 27621.5 (+11, 0.04%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/100KiB|6 → 6|44086 → 44179.5 (+93.5, 0.212%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/markers/10MiB|6 → 6|35258 → 35129 (-129, -0.366%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/100KiB|6 → 6|37554 → 37497 (-57, -0.152%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/colors/10MiB|6 → 6|28507 → 28577 (+70, 0.246%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/100KiB|6 → 6|39887 → 39983 (+96, 0.241%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaint/gutter/10MiB|6 → 6|31244.5 → 31478 (+233.5, 0.747%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/100KiB|6 → 6|61834.5 → 62161 (+326.5, 0.528%)|2932.5 → 2931 (-1.5, -0.051%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/go/10MiB|6 → 6|52601.5 → 52562 (-39.5, -0.075%)|3349 → 3349 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/100KiB|6 → 6|13545 → 13504 (-41, -0.303%)|1922.5 → 1922 (-0.5, -0.026%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline/10MiB|6 → 6|15168.5 → 15066 (-102.5, -0.676%)|2375 → 2375.5 (+0.5, 0.021%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/100KiB|6 → 6|87286 → 87320 (+34, 0.039%)|2449 → 2447.5 (-1.5, -0.061%)|8 → 8 (0, 0%)|8 → 8||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap/10MiB|6 → 6|103721.5 → 101948 (-1773.5, -1.71%)|3071.5 → 3074 (+2.5, 0.081%)|13 → 13 (0, 0%)|13 → 13||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/100KiB|6 → 6|471685 → 471434 (-251, -0.053%)|3309.5 → 3309.5 (0, 0%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/minimap/10MiB|6 → 6|467361 → 466248.5 (-1112.5, -0.238%)|3968 → 3957 (-11, -0.277%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/100KiB|6 → 6|704866.5 → 707667 (+2800.5, 0.397%)|3919 → 3923.5 (+4.5, 0.115%)|20 → 20 (0, 0%)|20 → 20||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/longline-wrap-minimap/10MiB|6 → 6|725881 → 724312 (-1569, -0.216%)|4840 → 4840 (0, 0%)|31 → 31 (0, 0%)|31 → 31||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/100KiB|6 → 6|66827.5 → 66941.5 (+114, 0.171%)|2937 → 2936.5 (-0.5, -0.017%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/colors/10MiB|6 → 6|58251.5 → 58172 (-79.5, -0.136%)|3369 → 3367 (-2, -0.059%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/100KiB|6 → 6|56135 → 56151 (+16, 0.029%)|2912 → 2911.5 (-0.5, -0.017%)|7 → 7 (0, 0%)|7 → 7||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewType/wrap/10MiB|6 → 6|55087 → 54927.5 (-159.5, -0.29%)|3365 → 3365 (0, 0%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/100KiB|6 → 6|55271 → 54741 (-530, -0.959%)|2911.5 → 2912 (+0.5, 0.017%)|6 → 6 (0, 0%)|6 → 6||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewEnter/go/10MiB|6 → 6|50531.5 → 50422.5 (-109, -0.216%)|3333.5 → 3331.5 (-2, -0.06%)|10 → 10 (0, 0%)|10 → 10||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/100KiB|6 → 6|61012 → 60791 (-221, -0.362%)|20 → 20 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewUndoRedo/go/10MiB|6 → 6|50413 → 50264 (-149, -0.296%)|17 → 17 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/100KiB|6 → 6|37164.5 → 37083 (-81.5, -0.219%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewCaretMove/go/10MiB|6 → 6|32011 → 32030 (+19, 0.059%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/100KiB|6 → 6|37007 → 36993.5 (-13.5, -0.036%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPageMove/go/10MiB|6 → 6|35320.5 → 35420 (+99.5, 0.282%)|32 → 32 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/100KiB|6 → 6|36711 → 36544 (-167, -0.455%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/go/10MiB|6 → 6|28913.5 → 28955 (+41.5, 0.144%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/100KiB|6 → 6|39819.5 → 39748.5 (-71, -0.178%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewScroll/large-fold/10MiB|6 → 6|41640 → 41651 (+11, 0.026%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤0; allocs≤0; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/100KiB|6 → 6|1184907.5 → 1181944.5 (-2963, -0.25%)|1144992 → 1144992 (0, 0%)|666 → 666 (0, 0%)|666 → 666||ns≤16000000 (CPU 不符，未判); scale≤2|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPaste/go/10MiB|6 → 6|1239303.5 → 1264714 (+25410.5, 2.05%)|1151111 → 1151117 (+6, 0.001%)|727 → 727 (0, 0%)|727 → 727||ns≤16000000 (CPU 不符，未判); scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/100KiB|6 → 6|189708.5 → 189013.5 (-695, -0.366%)|123638 → 123637.5 (-0.5, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewOpen/go/10MiB|6 → 6|186419 → 183913.5 (-2505.5, -1.344%)|123510.5 → 123510 (-0.5, 0%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000 (CPU 不符，未判); scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/100KiB|6 → 6|187884 → 189243 (+1359, 0.723%)|123615 → 123615 (0, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewOpen/java/10MiB|6 → 6|193354.5 → 192374.5 (-980, -0.507%)|123490 → 123493 (+3, 0.002%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000 (CPU 不符，未判); scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/100KiB|6 → 6|161728.5 → 163657 (+1928.5, 1.192%)|122496 → 122496 (0, 0%)|515 → 515 (0, 0%)|515 → 515||ns≤2000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewOpen/json/10MiB|6 → 6|166468 → 168181 (+1713, 1.029%)|122368 → 122368 (0, 0%)|514 → 514 (0, 0%)|514 → 514||ns≤2000000 (CPU 不符，未判); scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/100KiB|6 → 6|197116 → 196937.5 (-178.5, -0.091%)|128189.5 → 128194.5 (+5, 0.004%)|521 → 521 (0, 0%)|521 → 521||ns≤2000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewOpen/markdown/10MiB|6 → 6|206394.5 → 205455.5 (-939, -0.455%)|128064.5 → 128065 (+0.5, 0%)|520 → 520 (0, 0%)|520 → 520||ns≤2000000 (CPU 不符，未判); scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/100KiB|6 → 6|243976 → 243144 (-832, -0.341%)|123177.5 → 123177.5 (0, 0%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewOpen/log/10MiB|6 → 6|248434 → 245731.5 (-2702.5, -1.088%)|123173.5 → 123175 (+1.5, 0.001%)|512 → 512 (0, 0%)|512 → 512||ns≤2000000 (CPU 不符，未判); scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewOpen/mixed/100KiB|6 → 6|217132 → 217226 (+94, 0.043%)|125449 → 125450.5 (+1.5, 0.001%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewOpen/mixed/10MiB|6 → 6|218548 → 221745.5 (+3197.5, 1.463%)|125448 → 125448 (0, 0%)|517 → 517 (0, 0%)|517 → 517||ns≤2000000 (CPU 不符，未判); scale≤4|within → within|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/100KiB|6 → 6|143963 → 144351.5 (+388.5, 0.27%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 711.48 → 709.56 (-1.92, -0.27%)|ns≤1512000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/go/10MiB|6 → 6|7271571 → 7523765.5 (+252194.5, 3.468%)|11503976 → 11503973 (-3, 0%)|5907 → 5907 (0, 0%)|5907 → 5907|MB/s: 1442.145 → 1394.605 (-47.54, -3.296%)|ns≤53428800 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/100KiB|6 → 6|136944.5 → 139049.5 (+2105, 1.537%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 747.9 → 736.575 (-11.325, -1.514%)|ns≤1512000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/java/10MiB|6 → 6|6962075 → 7068312.5 (+106237.5, 1.526%)|11495449 → 11495447.5 (-1.5, 0%)|5904 → 5904 (0, 0%)|5904 → 5904|MB/s: 1506.155 → 1483.545 (-22.61, -1.501%)|ns≤53428800 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/100KiB|6 → 6|349711 → 346851.5 (-2859.5, -0.818%)|114233 → 114233 (0, 0%)|69 → 69 (0, 0%)|69 → 69|MB/s: 292.945 → 295.345 (+2.4, 0.819%)|ns≤1512000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/json/10MiB|6 → 6|38073321 → 37511302.5 (-562018.5, -1.476%)|11307901 → 11307901 (0, 0%)|5836 → 5836 (0, 0%)|5836 → 5836|MB/s: 275.41 → 279.55 (+4.14, 1.503%)|ns≤53428800 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/100KiB|6 → 6|113355.5 → 112417 (-938.5, -0.828%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 904.255 → 911.805 (+7.55, 0.835%)|ns≤1512000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/markdown/10MiB|6 → 6|6403372.5 → 5997293 (-406079.5, -6.342%)|11434454 → 11434453 (-1, 0%)|5993 → 5993 (0, 0%)|5993 → 5993|MB/s: 1644.66 → 1749.115 (+104.455, 6.351%)|ns≤53428800 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/100KiB|6 → 6|61533 → 61044.5 (-488.5, -0.794%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 1665.1 → 1678.43 (+13.33, 0.801%)|ns≤1512000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/log/10MiB|6 → 6|4171233 → 3991742 (-179491, -4.303%)|11380100 → 11380102 (+2, 0%)|6007 → 6007 (0, 0%)|6007 → 6007|MB/s: 2514.325 → 2626.955 (+112.63, 4.48%)|ns≤53428800 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/100KiB|6 → 6|103761 → 102952 (-809, -0.78%)|114361 → 114361 (0, 0%)|70 → 70 (0, 0%)|70 → 70|MB/s: 987.375 → 995.12 (+7.745, 0.784%)|ns≤1512000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewPrepareReload/mixed/10MiB|6 → 6|6165077 → 6127295 (-37782, -0.613%)|11402437 → 11402403 (-34, 0%)|6005 → 6005 (0, 0%)|6005 → 6005|MB/s: 1701.185 → 1711.395 (+10.21, 0.6%)|ns≤53428800 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/100KiB|6 → 6|113796.5 → 114122.5 (+326, 0.286%)|256 → 256 (0, 0%)|15 → 15 (0, 0%)|15 → 15||ns≤1153600 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewRewrap/go/10MiB|6 → 6|39470 → 39689.5 (+219.5, 0.556%)|152 → 152 (0, 0%)|9 → 9 (0, 0%)|9 → 9||ns≤16728640 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkEditorViewMemory/go/100KiB|6 → 6|2814321 → 2848959 (+34638, 1.231%)|243924 → 243924.5 (+0.5, 0%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77872 → 77872 (0, 0%); retained/text-byte: 0.76 → 0.76 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/go/10MiB|6 → 6|13394160.5 → 13054100.5 (-340060, -2.539%)|11633639 → 11633632 (-7, 0%)|6460 → 6460 (0, 0%)|6461 → 6461|retained-B: 923136 → 923192 (+56, 0.006%); retained/text-byte: 0.088 → 0.088 (+0, 0.006%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/100KiB|6 → 6|2979905.5 → 2998366.5 (+18461, 0.62%)|242838.5 → 242841 (+2.5, 0.001%)|623 → 623 (0, 0%)|623 → 623|retained-B: 77792 → 77792 (0, 0%); retained/text-byte: 0.759 → 0.759 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/json/10MiB|6 → 6|40617179 → 39952144.5 (-665034.5, -1.637%)|11436417 → 11436420.5 (+3.5, 0%)|6389 → 6389 (0, 0%)|6389 → 6390|retained-B: 727088 → 727088 (0, 0%); retained/text-byte: 0.069 → 0.069 (0, 0%)|retained-B≤17825792|within → within|分配峰值增加；需复核|
|BenchmarkEditorViewMemory/markdown/100KiB|6 → 6|2810529 → 2827642.5 (+17113.5, 0.609%)|248597 → 248599.5 (+2.5, 0.001%)|630 → 630 (0, 0%)|630 → 630|retained-B: 80256 → 80256 (0, 0%); retained/text-byte: 0.783 → 0.783 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/markdown/10MiB|6 → 6|12118219 → 11456804 (-661415, -5.458%)|11568670 → 11568661 (-9, 0%)|6552 → 6552 (0, 0%)|6553 → 6553|retained-B: 855872 → 855872 (0, 0%); retained/text-byte: 0.082 → 0.082 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/100KiB|6 → 6|2840280.5 → 2855786.5 (+15506, 0.546%)|245811.5 → 245817 (+5.5, 0.002%)|626 → 626 (0, 0%)|626 → 626|retained-B: 78624 → 78624 (0, 0%); retained/text-byte: 0.767 → 0.767 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/mixed/10MiB|6 → 6|11922608 → 11344181.5 (-578426.5, -4.852%)|11533935 → 11533928.5 (-6.5, 0%)|6561 → 6561 (0, 0%)|6561 → 6561|retained-B: 822320 → 822320 (0, 0%); retained/text-byte: 0.078 → 0.078 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-off/100KiB|6 → 6|14642729.5 → 14631108.5 (-11621, -0.079%)|931294.5 → 931287 (-7.5, -0.001%)|2792 → 2792 (0, 0%)|2792 → 2792|edit-delta-B/doc: 188792 → 188792 (0, 0%); retained-B: 364010.5 → 364003 (-7.5, -0.002%); retained/text-byte: 3.554 → 3.554 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-typing-minimap-on/100KiB|6 → 6|112776672.5 → 112249651 (-527021.5, -0.467%)|3669440 → 3669440 (0, 0%)|2810 → 2810 (0, 0%)|2810 → 2810|edit-delta-B/doc: 1479032 → 1479032 (0, 0%); retained-B: 1666408 → 1666408 (0, 0%); retained/text-byte: 16.27 → 16.27 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/100KiB|6 → 6|5336467 → 5328164.5 (-8302.5, -0.156%)|2895206 → 2895209.5 (+3.5, 0%)|1230 → 1230 (0, 0%)|1230 → 1230|edit-delta-B/doc: 920860 → 920859 (-1, 0%); retained-B: 997232.5 → 997235 (+2.5, 0%); retained/text-byte: 9.736 → 9.736 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-on/100KiB|6 → 6|9055625 → 9041263.5 (-14361.5, -0.159%)|5703638 → 5703636 (-2, 0%)|1263 → 1263 (0, 0%)|1263 → 1263|edit-delta-B/doc: 2235690 → 2235692 (+2, 0%); retained-B: 2369452.5 → 2369450 (-2.5, 0%); retained/text-byte: 23.13 → 23.13 (0, 0%)|retained-B≤2250752|over; retained-B 2.26 MiB > 2.15 MiB (+5%) → over; retained-B 2.26 MiB > 2.15 MiB (+5%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/100KiB|6 → 6|4815663 → 4850322 (+34659, 0.72%)|1583228 → 1583240.5 (+12.5, 0.001%)|953 → 953 (0, 0%)|953 → 953|edit-delta-B/doc: 353572 → 353573 (+1, 0%); retained-B: 533686 → 533729.5 (+43.5, 0.008%); retained/text-byte: 5.21 → 5.211 (+0.001, 0.01%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-branch-minimap-on/100KiB|6 → 6|7739432 → 7736619 (-2813, -0.036%)|4374058 → 4374069.5 (+11.5, 0%)|984 → 984 (0, 0%)|984 → 984|edit-delta-B/doc: 1662407 → 1662409 (+2, 0%); retained-B: 1898610 → 1898613 (+3, 0%); retained/text-byte: 18.54 → 18.54 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/100KiB|6 → 6|4885750.5 → 4904088.5 (+18338, 0.375%)|1575993 → 1576003 (+10, 0.001%)|936 → 936 (0, 0%)|936 → 936|edit-delta-B/doc: 464000.5 → 464001 (+0.5, 0%); retained-B: 540368 → 540375 (+7, 0.001%); retained/text-byte: 5.276 → 5.276 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/100KiB|6 → 6|8187450 → 8176485 (-10965, -0.134%)|4380418 → 4380418 (0, 0%)|969 → 969 (0, 0%)|969 → 969|edit-delta-B/doc: 1777588 → 1777588 (0, 0%); retained-B: 1911341 → 1911341 (0, 0%); retained/text-byte: 18.66 → 18.66 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/100KiB|6 → 6|7033010 → 7028905 (-4105, -0.058%)|2722789 → 2722788.5 (-0.5, 0%)|2286 → 2286 (0, 0%)|2286 → 2286|after-close-B: 56.725 → 53.41 (-3.315, -5.844%); edit-delta-B/doc: 232870 → 232870 (0, 0%); retained-B: 381948.5 → 381947.5 (-1, 0%); retained/text-byte: 3.729 → 3.729 (0, 0%)|retained-B≤2250752|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/100KiB|6 → 6|15126588 → 14430709 (-695879, -4.6%)|11012946 → 11012942.5 (-3.5, 0%)|2349 → 2349 (0, 0%)|2349 → 2349|after-close-B: 140.7 → 143.45 (+2.75, 1.955%); edit-delta-B/doc: 1533349 → 1533349 (0, 0%); retained-B: 2597235.5 → 2597235.5 (0, 0%); retained/text-byte: 25.36 → 25.36 (0, 0%)|retained-B≤2250752|over; retained-B 2.48 MiB > 2.15 MiB (+15%) → over; retained-B 2.48 MiB > 2.15 MiB (+15%)|已有超预算|
|BenchmarkEditorViewMemory/history-typing-minimap-off/10MiB|6 → 6|24734139.5 → 25565197.5 (+831058, 3.36%)|12451914 → 12451948 (+34, 0%)|9714 → 9714 (0, 0%)|9714 → 9715|edit-delta-B/doc: 220120 → 220136 (+16, 0.007%); retained-B: 10399148 → 10326292 (-72856, -0.701%); retained/text-byte: 0.992 → 0.985 (-0.007, -0.701%)|retained-B≤17825792|within → within|分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-typing-minimap-on/10MiB|6 → 6|127397478 → 127288183.5 (-109294.5, -0.086%)|15190120 → 15190124 (+4, 0%)|9732.5 → 9732.5 (0, 0%)|9733 → 9733|edit-delta-B/doc: 1511240 → 1511240 (0, 0%); retained-B: 7739200 → 7739200 (0, 0%); retained/text-byte: 0.738 → 0.738 (0, 0%)|retained-B≤17825792|within → within|内存未见明显增长|
|BenchmarkEditorViewMemory/history-replace-minimap-off/10MiB|6 → 6|180301441.5 → 184165981 (+3864539.5, 2.143%)|270094568 → 270094652 (+84, 0%)|53684 → 53685 (+1, 0.002%)|53684 → 53686|edit-delta-B/doc: 44646560 → 44646560 (0, 0%); retained-B: 45568660 → 45568768 (+108, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-replace-minimap-on/10MiB|6 → 6|194131283 → 182862678.5 (-11268604.5, -5.805%)|272902944 → 272902992 (+48, 0%)|53717 → 53717 (0, 0%)|53719 → 53719|edit-delta-B/doc: 45961392 → 45961392 (0, 0%); retained-B: 46941396 → 46940820 (-576, -0.001%); retained/text-byte: 4.477 → 4.477 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算|
|BenchmarkEditorViewMemory/history-branch-minimap-off/10MiB|6 → 6|111199489.5 → 111407102 (+207612.5, 0.187%)|140889168 → 140889156 (-12, 0%)|30114 → 30114 (0, 0%)|30114 → 30116|edit-delta-B/doc: 33492368 → 33492368 (0, 0%); retained-B: 39661540 → 39661540 (0, 0%); retained/text-byte: 3.782 → 3.782 (0, 0%)|retained-B≤17825792|over; retained-B 37.8 MiB > 17 MiB (+122%) → over; retained-B 37.8 MiB > 17 MiB (+122%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-branch-minimap-on/10MiB|6 → 6|115924565 → 113797196.5 (-2127368.5, -1.835%)|143679628 → 143679576 (-52, 0%)|30144 → 30143.5 (-0.5, -0.002%)|30145 → 30145|edit-delta-B/doc: 34801040 → 34801040 (0, 0%); retained-B: 41027544 → 41027516 (-28, 0%); retained/text-byte: 3.913 → 3.913 (0, 0%)|retained-B≤17825792|over; retained-B 39.1 MiB > 17 MiB (+130%) → over; retained-B 39.1 MiB > 17 MiB (+130%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-off/10MiB|6 → 6|112773114 → 111544275 (-1228839, -1.09%)|140877028 → 140876968 (-60, 0%)|30089.5 → 30089 (-0.5, -0.002%)|30090 → 30090|edit-delta-B/doc: 44645376 → 44645376 (0, 0%); retained-B: 45567420 → 45567500 (+80, 0%); retained/text-byte: 4.346 → 4.346 (0, 0%)|retained-B≤17825792|over; retained-B 43.5 MiB > 17 MiB (+156%) → over; retained-B 43.5 MiB > 17 MiB (+156%)|已有超预算|
|BenchmarkEditorViewMemory/history-undo-redo-minimap-on/10MiB|6 → 6|118273000 → 117243706.5 (-1029293.5, -0.87%)|143680988 → 143681060 (+72, 0%)|30121 → 30122 (+1, 0.003%)|30122 → 30123|edit-delta-B/doc: 45958784 → 45958784 (0, 0%); retained-B: 46938192 → 46938184 (-8, 0%); retained/text-byte: 4.476 → 4.476 (0, 0%)|retained-B≤17825792|over; retained-B 44.8 MiB > 17 MiB (+163%) → over; retained-B 44.8 MiB > 17 MiB (+163%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB|6 → 6|168781125.5 → 168227007 (-554118.5, -0.328%)|228764256 → 228764344 (+88, 0%)|54805 → 54806 (+1, 0.002%)|54806 → 54825|after-close-B: 1180 → 1208 (+28, 2.373%); edit-delta-B/doc: 22323525 → 22323525 (0, 0%); retained-B: 30242981 → 30242992 (+11, 0%); retained/text-byte: 2.884 → 2.884 (0, 0%)|retained-B≤17825792|over; retained-B 28.8 MiB > 17 MiB (+70%) → over; retained-B 28.8 MiB > 17 MiB (+70%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewMemory/history-close-multiple-minimap-on/10MiB|6 → 6|170930023 → 171251355 (+321332, 0.188%)|237054456 → 237054516 (+60, 0%)|54868.5 → 54869 (+0.5, 0.001%)|54869 → 54872|after-close-B: 1208 → 1264 (+56, 4.636%); edit-delta-B/doc: 23624005 → 23624005 (0, 0%); retained-B: 32458261 → 32458269 (+8, 0%); retained/text-byte: 3.095 → 3.095 (0, 0%)|retained-B≤17825792|over; retained-B 31 MiB > 17 MiB (+82%) → over; retained-B 31 MiB > 17 MiB (+82%)|已有超预算；分配峰值增加；需复核|
|BenchmarkEditorViewReload/go/100KiB|6 → 6|376.1 → 374.85 (-1.25, -0.332%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewReload/go/10MiB|6 → 6|464.7 → 462.8 (-1.9, -0.409%)|229 → 229 (0, 0%)|0 → 0 (0, n/a)|0 → 0||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤2|within → within|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/100KiB|6 → 6|680653 → 689399 (+8746, 1.285%)|186435 → 186687 (+252, 0.135%)|608.5 → 607.5 (-1, -0.164%)|616 → 613|frames: 1 → 1 (0, 0%); gc-pause-max-ns: 127775 → 274515 (+146740, 114.842%); max-cpu-ns: 1134357 → 1198492 (+64135, 5.654%); mutex-wait-ns: 638448 → 470876 (-167572, -26.247%); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 1126959 → 1198492 (+71533, 6.347%); worst-ns: 1356787 → 1363305 (+6518, 0.48%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWrapSettle/10MiB|6 → 6|36042230.5 → 37157452.5 (+1115222, 3.094%)|2643977 → 2643992 (+15, 0.001%)|2200.5 → 2201 (+0.5, 0.023%)|2201 → 2214|frames: 801.2 → 804.8 (+3.6, 0.449%); gc-pause-max-ns: 0 → 0 (0, n/a); max-cpu-ns: 409099 → 404460.5 (-4638.5, -1.134%); mutex-wait-ns: 0 → 0 (0, n/a); over-25ms: 0 → 0 (0, n/a); over-5ms: 0 → 0 (0, n/a); sched-wait-over-1ms: 0 → 0 (0, n/a); sched-wait-over-5ms: 0 → 0 (0, n/a); worst-cpu-ns: 409099 → 404460.5 (-4638.5, -1.134%); worst-ns: 406719.5 → 424557.5 (+17838, 4.386%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/open-wrap/100KiB|6 → 6|754486 → 757627.5 (+3141.5, 0.416%)|189759 → 188540.5 (-1218.5, -0.642%)|615 → 614 (-1, -0.163%)|616 → 616|p99-ns: 851806 → 799818 (-51988, -6.103%); worst-ns: 1352272.5 → 1251036.5 (-101236, -7.486%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/open-wrap/10MiB|6 → 6|3624005.5 → 3731249 (+107243.5, 2.959%)|273975 → 275784.5 (+1809.5, 0.66%)|602.5 → 604.5 (+2, 0.332%)|603 → 606|p99-ns: 374844.5 → 416447.5 (+41603, 11.099%); worst-ns: 374844.5 → 416447.5 (+41603, 11.099%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/resize-wrap/100KiB|6 → 6|337814 → 332265 (-5549, -1.643%)|669.5 → 679 (+9.5, 1.419%)|30 → 30 (0, 0%)|30 → 30|p99-ns: 443201 → 427082.5 (-16118.5, -3.637%); worst-ns: 566907 → 547989 (-18918, -3.337%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/resize-wrap/10MiB|6 → 6|104960.5 → 104700.5 (-260, -0.248%)|631 → 620.5 (-10.5, -1.664%)|29 → 29 (0, 0%)|30 → 30|p99-ns: 141975.5 → 139467 (-2508.5, -1.767%); worst-ns: 206111 → 161578.5 (-44532.5, -21.606%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump-wrap/100KiB|6 → 6|108030 → 96517 (-11513, -10.657%)|5142.5 → 5203.5 (+61, 1.186%)|42.5 → 50 (+7.5, 17.647%)|54 → 59|p99-ns: 253942.5 → 246447.5 (-7495, -2.951%); worst-ns: 415583 → 394435 (-21148, -5.089%)|—|none → none|分配峰值增加；需复核|
|BenchmarkEditorViewWorstFrame/jump-wrap/10MiB|6 → 6|105980.5 → 102648 (-3332.5, -3.144%)|7858.5 → 7803.5 (-55, -0.7%)|47 → 47 (0, 0%)|51 → 51|p99-ns: 208336.5 → 213216 (+4879.5, 2.342%); worst-ns: 469993.5 → 532927 (+62933.5, 13.39%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump/100KiB|6 → 6|84362.5 → 91472.5 (+7110, 8.428%)|2190 → 2230.5 (+40.5, 1.849%)|14 → 14 (0, 0%)|16 → 16|p99-ns: 189521.5 → 194706 (+5184.5, 2.736%); worst-ns: 262514.5 → 272802.5 (+10288, 3.919%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/jump/10MiB|6 → 6|50190 → 50983.5 (+793.5, 1.581%)|2821 → 2823 (+2, 0.071%)|13.5 → 13.5 (0, 0%)|14 → 14|p99-ns: 72541.5 → 79995.5 (+7454, 10.275%); worst-ns: 150899 → 153218 (+2319, 1.537%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/100KiB|6 → 6|66106 → 66671 (+565, 0.855%)|3637 → 3633.5 (-3.5, -0.096%)|24.5 → 24 (-0.5, -2.041%)|27 → 27|p99-ns: 185531 → 185624 (+93, 0.05%); worst-ns: 257619 → 273351 (+15732, 6.107%)|—|none → none|阈值内/可能波动|
|BenchmarkEditorViewWorstFrame/fold/10MiB|6 → 6|57058 → 55789.5 (-1268.5, -2.223%)|3661 → 3679 (+18, 0.492%)|25.5 → 26 (+0.5, 1.961%)|31 → 29|p99-ns: 105443 → 102047 (-3396, -3.221%); worst-ns: 180104.5 → 202929 (+22824.5, 12.673%)|—|none → none|阈值内/可能波动|

### workbench (36)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWorkbenchStartup/welcome|6 → 6|2728323 → 2602180.5 (-126142.5, -4.623%)|2383534 → 2384289 (+755, 0.032%)|1333.5 → 1340 (+6.5, 0.487%)|1440 → 1433||ns≤50000000 (CPU 不符，未判)|unjudged → unjudged|阈值内/可能波动|
|BenchmarkWorkbenchOpenProject/tree/1000files|6 → 6|10496579.5 → 12535107.5 (+2038528, 19.421%)|1723377.5 → 4745585 (+3022207.5, 175.365%)|1615 → 1732 (+117, 7.245%)|1733 → 1968||ns≤10000000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|明显变慢；B/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOpenProject/tree/20000files|6 → 6|12368006.5 → 15478271.5 (+3110265, 25.148%)|1782539.5 → 4914019.5 (+3131480, 175.675%)|1678.5 → 1829 (+150.5, 8.966%)|1800 → 2040||ns≤10000000 (CPU 不符，未判); scale≤1.5|within → within|明显变慢；B/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/1000rows|6 → 6|7531621 → 8771899 (+1240278, 16.468%)|279694.5 → 286350.5 (+6656, 2.38%)|1411.5 → 1441 (+29.5, 2.09%)|1485 → 1450||ns≤16600000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|明显变慢；需复核|
|BenchmarkWorkbenchTreeExpand/folder100/20000rows|6 → 6|8440218.5 → 7920245.5 (-519973, -6.161%)|807313 → 722395 (-84918, -10.519%)|3584.5 → 3216.5 (-368, -10.266%)|3686 → 3697||ns≤16600000 (CPU 不符，未判); scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/1000rows|6 → 6|4876106.5 → 4909840 (+33733.5, 0.692%)|283702.5 → 277726 (-5976.5, -2.107%)|1100 → 1117.5 (+17.5, 1.591%)|1131 → 1163||ns≤2000000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeSelect/click/20000rows|6 → 6|5296503.5 → 5295464 (-1039.5, -0.02%)|601724.5 → 582371 (-19353.5, -3.216%)|2517 → 2451.5 (-65.5, -2.602%)|2682 → 2567||ns≤2000000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTreeScroll/wheel/1000rows|6 → 6|686132 → 685888 (-244, -0.036%)|16411.5 → 17182.5 (+771, 4.698%)|121 → 122 (+1, 0.826%)|123 → 127||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTreeScroll/wheel/20000rows|6 → 6|722262 → 714421 (-7841, -1.086%)|57741.5 → 56605.5 (-1136, -1.967%)|286 → 281.5 (-4.5, -1.573%)|303 → 303||ns≤1000000 (CPU 不符，未判); B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchSearch/warm/1000files|6 → 6|7024975.5 → 7104827.5 (+79852, 1.137%)|51518.5 → 51675 (+156.5, 0.304%)|457.5 → 456.5 (-1, -0.219%)|461 → 461||ns≤50000000 (CPU 不符，未判); scale≤4|unjudged → unjudged|阈值内/可能波动|
|BenchmarkWorkbenchSearch/cold/1000files|6 → 6|16469077 → 16362887.5 (-106189.5, -0.645%)|71187.5 → 72441.5 (+1254, 1.762%)|581 → 590.5 (+9.5, 1.635%)|593 → 594||ns≤1000000000 (CPU 不符，未判); scale≤25|unjudged → unjudged|分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/warm/20000files|6 → 6|31702317.5 → 31826267 (+123949.5, 0.391%)|113006.5 → 111958 (-1048.5, -0.928%)|689.5 → 692.5 (+3, 0.435%)|694 → 697||ns≤50000000 (CPU 不符，未判); scale≤4|over; scale 4.51x vs 1000files > 4x → over; scale 4.48x vs 1000files > 4x|已有超预算；分配峰值增加；需复核|
|BenchmarkWorkbenchSearch/cold/20000files|6 → 6|218775072.5 → 220780878.5 (+2005806, 0.917%)|115256 → 115628 (+372, 0.323%)|672.5 → 695.5 (+23, 3.42%)|724 → 754||ns≤1000000000 (CPU 不符，未判); scale≤25|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/0lines|6 → 6|661152 → 679496 (+18344, 2.775%)|9921 → 11572 (+1651, 16.641%)|135 → 136 (+1, 0.741%)|136 → 137|MB/s: 0.11 → 0.11 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤1.5|within → within|B/op 增长；分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/line/4000lines|6 → 6|695194 → 708999 (+13805, 1.986%)|12360.5 → 12354.5 (-6, -0.049%)|161 → 162 (+1, 0.621%)|162 → 162|MB/s: 0.11 → 0.1 (-0.01, -9.091%)|ns≤1000000 (CPU 不符，未判); B≤65536; scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputAppend/64KiB/0lines|6 → 6|4624267 → 4658772 (+34505, 0.746%)|1091177.5 → 1102169.5 (+10992, 1.007%)|2954 → 2956 (+2, 0.068%)|2955 → 2959|MB/s: 14.18 → 14.075 (-0.105, -0.74%)|ns≤8300000 (CPU 不符，未判); scale≤1.5|unjudged → unjudged|分配峰值增加；需复核|
|BenchmarkWorkbenchOutputAppend/64KiB/4000lines|6 → 6|4567435.5 → 4620591.5 (+53156, 1.164%)|1100399 → 1097137.5 (-3261.5, -0.296%)|2936.5 → 2913.5 (-23, -0.783%)|2944 → 2942|MB/s: 14.355 → 14.195 (-0.16, -1.115%)|ns≤8300000 (CPU 不符，未判); scale≤1.5|within → within|阈值内/可能波动|
|BenchmarkWorkbenchOutputScroll/wheel/4000lines|6 → 6|603088.5 → 620063 (+16974.5, 2.815%)|8944 → 8448.5 (-495.5, -5.54%)|128 → 126 (-2, -1.563%)|129 → 130||ns≤1000000 (CPU 不符，未判); B≤65536|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/plain/100KiB|6 → 6|1865550.5 → 1874296.5 (+8746, 0.469%)|16441 → 16431 (-10, -0.061%)|212.5 → 212 (-0.5, -0.235%)|214 → 213||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/plain/10MiB|6 → 6|1815406.5 → 1865225.5 (+49819, 2.744%)|13121.5 → 13191.5 (+70, 0.533%)|182.5 → 183 (+0.5, 0.274%)|183 → 183||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpoint/100KiB|6 → 6|1881802.5 → 1915376.5 (+33574, 1.784%)|16575.5 → 16527.5 (-48, -0.29%)|214 → 213.5 (-0.5, -0.234%)|215 → 219||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpoint/10MiB|6 → 6|1820314.5 → 1893005.5 (+72691, 3.993%)|13177 → 13252.5 (+75.5, 0.573%)|184 → 184 (0, 0%)|187 → 184||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointBelow/100KiB|6 → 6|1930914.5 → 1964031.5 (+33117, 1.715%)|19063.5 → 19302 (+238.5, 1.251%)|241 → 243 (+2, 0.83%)|243 → 248||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointBelow/10MiB|6 → 6|1925888 → 1949151.5 (+23263.5, 1.208%)|15825 → 15876.5 (+51.5, 0.325%)|212 → 212 (0, 0%)|231 → 212||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchType/breakpointEnd/100KiB|6 → 6|1933492.5 → 1985001.5 (+51509, 2.664%)|19191 → 19371 (+180, 0.938%)|242 → 242 (0, 0%)|243 → 248||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchType/breakpointEnd/10MiB|6 → 6|1892866.5 → 1970652.5 (+77786, 4.109%)|15775.5 → 15847 (+71.5, 0.453%)|212 → 212 (0, 0%)|226 → 212||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/window/100KiB|6 → 6|232680 → 231394 (-1286, -0.553%)|10181 → 9894.5 (-286.5, -2.814%)|87 → 84.5 (-2.5, -2.874%)|89 → 88|dispatch-ns/op: 14338.5 → 14548 (+209.5, 1.461%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 89.36 → 125.6 (+36.24, 40.555%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 370059.5 → 359189.5 (-10870, -2.937%); paint-ns/op: 175055 → 175058 (+3, 0.002%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 42405.5 → 41210 (-1195.5, -2.819%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/window/10MiB|6 → 6|87014 → 83675 (-3339, -3.837%)|4494.5 → 4455 (-39.5, -0.879%)|34 → 33.5 (-0.5, -1.471%)|34 → 34|dispatch-ns/op: 9238 → 8809.5 (-428.5, -4.638%); hits/frame: 1 → 1 (0, 0%); late-ns/op: 43.435 → 43.04 (-0.395, -0.909%); late-paints/op: 0 → 0 (0, n/a); p95-ns: 136947 → 134547.5 (-2399.5, -1.752%); paint-ns/op: 51134 → 49469 (-1665, -3.256%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 26433.5 → 25100.5 (-1333, -5.043%); rects/frame: 5 → 5 (0, 0%); texts/frame: 72 → 72 (0, 0%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/100KiB|6 → 6|1901410 → 1929939 (+28529, 1.5%)|16251 → 16292.5 (+41.5, 0.255%)|213 → 213 (0, 0%)|214 → 214|dispatch-ns/op: 35305.5 → 36363 (+1057.5, 2.995%); hits/frame: 59 → 61 (+2, 3.39%); late-ns/op: 633096.5 → 655119.5 (+22023, 3.479%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1330188 → 1348707.5 (+18519.5, 1.392%); paint-ns/op: 949815.5 → 942899 (-6916.5, -0.728%); paints/op: 1.008 → 1.004 (-0.004, -0.397%); publish-ns/op: 285292.5 → 293688 (+8395.5, 2.943%); rects/frame: 40.5 → 40 (-0.5, -1.235%); texts/frame: 81 → 82 (+1, 1.235%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/workbench/10MiB|6 → 6|1838471.5 → 1858677.5 (+20206, 1.099%)|12820.5 → 12852 (+31.5, 0.246%)|182 → 182 (0, 0%)|183 → 183|dispatch-ns/op: 35991.5 → 36772 (+780.5, 2.169%); hits/frame: 59 → 61 (+2, 3.39%); late-ns/op: 622633.5 → 638790 (+16156.5, 2.595%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1304509 → 1305992.5 (+1483.5, 0.114%); paint-ns/op: 902212.5 → 895261.5 (-6951, -0.77%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 276625 → 283713.5 (+7088.5, 2.562%); rects/frame: 41 → 40 (-1, -2.439%); texts/frame: 81 → 82 (+1, 1.235%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|阈值内/可能波动|
|BenchmarkWorkbenchTypeLayers/console/100KiB|6 → 6|2038288.5 → 2037698 (-590.5, -0.029%)|21648.5 → 21698 (+49.5, 0.229%)|316 → 318 (+2, 0.633%)|316 → 318|dispatch-ns/op: 33503 → 31412 (-2091, -6.241%); hits/frame: 72 → 75 (+3, 4.167%); late-ns/op: 796026.5 → 806416 (+10389.5, 1.305%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1323896 → 1332231.5 (+8335.5, 0.63%); paint-ns/op: 870795 → 855117 (-15678, -1.8%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 338580 → 346106 (+7526, 2.223%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 73 → 74 (+1, 1.37%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/console/10MiB|6 → 6|1995392.5 → 2050462 (+55069.5, 2.76%)|22485 → 22751.5 (+266.5, 1.185%)|306.5 → 310 (+3.5, 1.142%)|308 → 310|dispatch-ns/op: 34735.5 → 34223 (-512.5, -1.475%); hits/frame: 72 → 75 (+3, 4.167%); late-ns/op: 788301.5 → 819331 (+31029.5, 3.936%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1315174.5 → 1327442.5 (+12268, 0.933%); paint-ns/op: 837275.5 → 851503.5 (+14228, 1.699%); paints/op: 1.004 → 1.01 (+0.006, 0.548%); publish-ns/op: 335827.5 → 349404 (+13576.5, 4.043%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 73 → 74 (+1, 1.37%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/100KiB|6 → 6|2152894 → 2185690.5 (+32796.5, 1.523%)|26629 → 26755.5 (+126.5, 0.475%)|348 → 350 (+2, 0.575%)|348 → 351|dispatch-ns/op: 33619 → 33401.5 (-217.5, -0.647%); hits/frame: 72 → 75 (+3, 4.167%); late-ns/op: 808764 → 830134 (+21370, 2.642%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1325478.5 → 1346588 (+21109.5, 1.593%); paint-ns/op: 865712.5 → 870639.5 (+4927, 0.569%); paints/op: 1 → 1 (0, 0%); publish-ns/op: 335980 → 345401 (+9421, 2.804%); rects/frame: 38 → 39 (+1, 2.632%); texts/frame: 73 → 74 (+1, 1.37%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchTypeLayers/output/10MiB|6 → 6|2122939 → 2153955 (+31016, 1.461%)|27631 → 27802 (+171, 0.619%)|340 → 341 (+1, 0.294%)|340 → 341|dispatch-ns/op: 34737.5 → 34431.5 (-306, -0.881%); hits/frame: 72 → 75 (+3, 4.167%); late-ns/op: 806046 → 824582.5 (+18536.5, 2.3%); late-paints/op: 1 → 1 (0, 0%); p95-ns: 1296064.5 → 1307304.5 (+11240, 0.867%); paint-ns/op: 839817 → 843539 (+3722, 0.443%); paints/op: 1.009 → 1 (-0.009, -0.892%); publish-ns/op: 337920 → 343252 (+5332, 1.578%); rects/frame: 38.5 → 39 (+0.5, 1.299%); texts/frame: 73 → 74 (+1, 1.37%)|ns≤1000000 (CPU 不符，未判); B≤131072; scale≤2|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/10turns|6 → 6|1467054 → 1476553 (+9499, 0.647%)|117170.5 → 119646.5 (+2476, 2.113%)|293.5 → 294 (+0.5, 0.17%)|294 → 296||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤1.5|within → within|分配峰值增加；需复核|
|BenchmarkWorkbenchAgentStream/delta/400turns|6 → 6|9331845.5 → 11489662.5 (+2157817, 23.123%)|5045181 → 5248993.5 (+203812.5, 4.04%)|2946.5 → 2950.5 (+4, 0.136%)|2964 → 2955||ns≤1000000 (CPU 不符，未判); B≤131072; scale≤1.5|over; B/op 4.81 MiB > 128 KiB (+3749%); scale 6.36x vs 10turns > 1.5x → over; B/op 5.01 MiB > 128 KiB (+3905%); scale 7.78x vs 10turns > 1.5x|已有超预算；明显变慢；需复核|

### special (34)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkOpenProjectWithSyntheticBuildBackend|6 → 6|15220927 → 19785689 (+4564762, 29.99%)|5035622.5 → 5754463.5 (+718841, 14.275%)|3924.5 → 4180.5 (+256, 6.523%)|4222 → 4515||—|none → none|明显变慢；B/op, allocs/op 增长；分配峰值增加；需复核|
|BenchmarkProjectTreeFirstExpand500|6 → 6|26015451.5 → 32729787 (+6714335.5, 25.809%)|20363891 → 19438013.5 (-925877.5, -4.547%)|5502.5 → 5815 (+312.5, 5.679%)|5642 → 6047||—|none → none|明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkProjectTreeResize1000|6 → 6|820373.5 → 815716 (-4657.5, -0.568%)|10213.5 → 10172 (-41.5, -0.406%)|97 → 97 (0, 0%)|108 → 108||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitPaint/1000changes|6 → 6|700230 → 692157 (-8073, -1.153%)|8120 → 8120 (0, 0%)|149 → 149 (0, 0%)|149 → 149||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/CommitScroll/1000changes|6 → 6|851100.5 → 828208.5 (-22892, -2.69%)|12228.5 → 12236 (+7.5, 0.061%)|156.5 → 157 (+0.5, 0.319%)|157 → 157||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffPaint/5000lines|6 → 6|1108742 → 1112503.5 (+3761.5, 0.339%)|8680 → 8680 (0, 0%)|173 → 173 (0, 0%)|173 → 173||—|none → none|阈值内/可能波动|
|BenchmarkGitPanels/DiffScroll/5000lines|6 → 6|1217380 → 1210632.5 (-6747.5, -0.554%)|9080 → 9080 (0, 0%)|175 → 175 (0, 0%)|175 → 175||—|none → none|阈值内/可能波动|
|BenchmarkVcsChangeLists/Paint/1000changes|6 → 6|701981.5 → 717084.5 (+15103, 2.151%)|5544 → 5552 (+8, 0.144%)|97 → 97 (0, 0%)|105 → 104||—|none → none|阈值内/可能波动|
|BenchmarkVcsChangeLists/Scroll/1000changes|6 → 6|842541.5 → 856704 (+14162.5, 1.681%)|12804 → 12812 (+8, 0.062%)|109 → 109 (0, 0%)|109 → 109||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/1000|6 → 6|13541922 → 12838313 (-703609, -5.196%)|2481543 → 2495525 (+13982, 0.563%)|12063 → 12062.5 (-0.5, -0.004%)|12069 → 12066||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/1000|6 → 6|13470969 → 13661110 (+190141, 1.411%)|2881055 → 2903434.5 (+22379.5, 0.777%)|12254.5 → 12256 (+1.5, 0.012%)|12264 → 12258|publish-ns/op: 15455.5 → 15794.5 (+339, 2.193%)|—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Projection/5000|6 → 6|66911101 → 66279691 (-631410, -0.944%)|13721811 → 13721518 (-293, -0.002%)|55732.5 → 55731.5 (-1, -0.002%)|55748 → 55743||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/5000|6 → 6|69008701.5 → 70499157 (+1490455.5, 2.16%)|15212594 → 15212586.5 (-7.5, 0%)|55828 → 55828 (0, 0%)|55830 → 55843|publish-ns/op: 19723.5 → 19321.5 (-402, -2.038%)|—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogAppend100/Projection/10000|6 → 6|142577836 → 145337893 (+2760057, 1.936%)|31276168 → 31277508 (+1340, 0.004%)|110364 → 110366 (+2, 0.002%)|110366 → 110366||—|none → none|阈值内/可能波动|
|BenchmarkGitLogAppend100/Page/10000|6 → 6|143419170.5 → 142537322 (-881848.5, -0.615%)|32033608 → 33696964 (+1663356, 5.193%)|110479 → 110493 (+14, 0.013%)|110493 → 110497|publish-ns/op: 19163.5 → 19895 (+731.5, 3.817%)|—|none → none|分配峰值增加；需复核|
|BenchmarkGitLogSteady/Rows10k/query=|6 → 6|45.06 → 49.455 (+4.395, 9.754%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Rows10k/query=topic09|6 → 6|44.99 → 49.42 (+4.43, 9.847%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Selection10k|6 → 6|476.8 → 479.8 (+3, 0.629%)|272 → 272 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkGitLogSteady/Paint10kRefs50kCommits|6 → 6|890783 → 896963 (+6180, 0.694%)|6216 → 6224 (+8, 0.129%)|100 → 100 (0, 0%)|100 → 100||—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/wheel/10MiB|6 → 6|818801 → 834279 (+15478, 1.89%)|4206.5 → 4210.5 (+4, 0.095%)|78 → 78 (0, 0%)|153 → 153|p99-ns: 1229934 → 967341 (-262593, -21.35%); worst-ns: 1347981 → 1361500.5 (+13519.5, 1.003%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentWindow/fling/10MiB|6 → 6|2392976.5 → 2330128 (-62848.5, -2.626%)|13593 → 13618.5 (+25.5, 0.188%)|211 → 211 (0, 0%)|211 → 211|p99-ns: 2724152.5 → 2671164.5 (-52988, -1.945%); worst-ns: 2724152.5 → 2671164.5 (-52988, -1.945%)|—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/selection/5actions|6 → 6|1902241.5 → 1987932.5 (+85691, 4.505%)|72119 → 72274.5 (+155.5, 0.216%)|325 → 326 (+1, 0.308%)|326 → 330||—|none → none|分配峰值增加；需复核|
|BenchmarkMarkdownEditing/slashInput/6headings|6 → 6|1989874.5 → 2040490 (+50615.5, 2.544%)|23357 → 23362.5 (+5.5, 0.024%)|336 → 336 (0, 0%)|337 → 336||—|none → none|阈值内/可能波动|
|BenchmarkMarkdownEditing/slashPaint/13items|6 → 6|654255 → 680050 (+25795, 3.943%)|4126 → 4137.5 (+11.5, 0.279%)|94 → 94 (0, 0%)|94 → 94||—|none → none|阈值内/可能波动|
|BenchmarkPluginProcessView/Paint/1000rows|6 → 6|450592 → 466728 (+16136, 3.581%)|3240 → 3248 (+8, 0.247%)|63 → 63 (0, 0%)|63 → 63||—|none → none|阈值内/可能波动|
|BenchmarkProjectPanels/Build/Paint/1000rows|— → 6|783051|14328|203|211||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Build/Scroll/1000rows|— → 6|1039000|173526.5|219|219||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Paint/1000rows|— → 6|764617|28432|76|86||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Services/Scroll/1000rows|— → 6|980695|41604|80|80||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Paint/1000rows|— → 6|735647|3144|60|68||—|none|新增场景，无基线|
|BenchmarkProjectPanels/Scratches/Scroll/1000rows|— → 6|1318071|54168|66|66||—|none|新增场景，无基线|
|BenchmarkChromeEditorScroll/default|6 → 6|1718105 → 1766148.5 (+48043.5, 2.796%)|20366 → 22197 (+1831, 8.99%)|179 → 179.5 (+0.5, 0.279%)|180 → 180||—|none → none|B/op 增长；需复核|
|BenchmarkChromeEditorScroll/rebound|6 → 6|1707660.5 → 1739959.5 (+32299, 1.891%)|20239.5 → 21930 (+1690.5, 8.352%)|178 → 179 (+1, 0.562%)|179 → 180||—|none → none|B/op 增长；分配峰值增加；需复核|
|BenchmarkChromeTooltips|6 → 6|78.895 → 80.65 (+1.755, 2.224%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|

### encoding (9)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkLargeDocumentEncoding/read/gbk/64MiB|6 → 6|611985857 → 553531752 (-58454105, -9.552%)|397403540 → 396728288 (-675252, -0.17%)|40177.5 → 40211.5 (+34, 0.085%)|40763 → 40281|MB/s: 101.48 → 112.195 (+10.715, 10.559%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/gbk/64MiB|6 → 6|677610822.5 → 712980127.5 (+35369305, 5.22%)|412067084 → 413924848 (+1857764, 0.451%)|48897.5 → 47612.5 (-1285, -2.628%)|49940 → 48417|MB/s: 91.655 → 87.105 (-4.55, -4.964%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/gbk/64MiB|6 → 6|1942549400.5 → 4013051429.5 (+2070502029, 106.587%)|357716992 → 358843088 (+1126096, 0.315%)|1458.5 → 1456 (-2.5, -0.171%)|1519 → 1486|MB/s: 31.97 → 15.475 (-16.495, -51.595%)|—|none → none|明显变慢；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-16le/64MiB|6 → 6|458044236.5 → 469421736 (+11377499.5, 2.484%)|538580068 → 538578376 (-1692, 0%)|41363 → 41347 (-16, -0.039%)|41425 → 41377|MB/s: 249.32 → 243.285 (-6.035, -2.421%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-16le/64MiB|6 → 6|511644012.5 → 521388304 (+9744291.5, 1.905%)|557273516 → 554586140 (-2687376, -0.482%)|51184.5 → 49358 (-1826.5, -3.568%)|51871 → 49849|MB/s: 223.225 → 219.035 (-4.19, -1.877%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/utf-16le/64MiB|6 → 6|753860198 → 676985164.5 (-76875033.5, -10.198%)|482339956 → 478759072 (-3580884, -0.742%)|1502 → 1490 (-12, -0.799%)|1586 → 1596|MB/s: 151.485 → 168.69 (+17.205, 11.358%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/read/utf-8-bom/64MiB|6 → 6|119622833.5 → 116821463 (-2801370.5, -2.342%)|85073320 → 85074904 (+1584, 0.002%)|38735.5 → 38728.5 (-7, -0.018%)|38774 → 38775|MB/s: 561.035 → 574.475 (+13.44, 2.396%)|—|none → none|分配峰值增加；需复核|
|BenchmarkLargeDocumentEncoding/firstFrame/utf-8-bom/64MiB|6 → 6|168650961.5 → 161867580.5 (-6783381, -4.022%)|96114616 → 96409096 (+294480, 0.306%)|46004 → 45605.5 (-398.5, -0.866%)|46715 → 45856|MB/s: 397.95 → 414.595 (+16.645, 4.183%)|—|none → none|阈值内/可能波动|
|BenchmarkLargeDocumentEncoding/write/utf-8-bom/64MiB|6 → 6|57754952.5 → 58756979.5 (+1002027, 1.735%)|7895816 → 9090760 (+1194944, 15.134%)|100.5 → 110.5 (+10, 9.95%)|118 → 118|MB/s: 1162.06 → 1142.155 (-19.905, -1.713%)|—|none → none|阈值内/可能波动|

### modules (63)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkDocBlockPaint|6 → 6|18812.5 → 18782 (-30.5, -0.162%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDocBlockScroll|6 → 6|18866 → 18785 (-81, -0.429%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkTableScroll|6 → 6|522580.5 → 522976.5 (+396, 0.076%)|9950.5 → 9954.5 (+4, 0.04%)|231 → 231 (0, 0%)|232 → 231||—|none → none|阈值内/可能波动|
|BenchmarkTableKeyDown|6 → 6|1024354 → 1061451 (+37097, 3.622%)|21574.5 → 21582 (+7.5, 0.035%)|600 → 600 (0, 0%)|600 → 600||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitStatus/2000files|6 → 6|9883544 → 23368668.5 (+13485124.5, 136.44%)|106028.5 → 106431 (+402.5, 0.38%)|185.5 → 189 (+3.5, 1.887%)|197 → 214||—|none → none|明显变慢；allocs/op 增长；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitDiff/2000lines|6 → 6|19896953.5 → 19865322.5 (-31631, -0.159%)|2028291 → 2029211.5 (+920.5, 0.045%)|12792 → 12800.5 (+8.5, 0.066%)|12825 → 12840||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitHistoryPage/100|6 → 6|8201086.5 → 8434977 (+233890.5, 2.852%)|118262 → 118741.5 (+479.5, 0.405%)|466.5 → 481 (+14.5, 3.108%)|467 → 488||—|none → none|allocs/op 增长；分配峰值增加；需复核|
|BenchmarkCoreCommand/GitCommitFiles|6 → 6|3170017.5 → 3274348 (+104330.5, 3.291%)|1624 → 1607.5 (-16.5, -1.016%)|19 → 19 (0, 0%)|21 → 21||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitReferences/100|6 → 6|26853555.5 → 27530713.5 (+677158, 2.522%)|69281.5 → 69710 (+428.5, 0.618%)|239.5 → 241.5 (+2, 0.835%)|259 → 256||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/GitBlame/2000lines|6 → 6|48049612.5 → 48548431.5 (+498819, 1.038%)|798192.5 → 797115 (-1077.5, -0.135%)|43.5 → 40 (-3.5, -8.046%)|59 → 65||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/GitGraph/5000|6 → 6|63624172 → 64153528.5 (+529356.5, 0.832%)|13283135 → 13688778 (+405643, 3.054%)|49619 → 49619 (0, 0%)|49743 → 49724||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ListDirectories/2000files|6 → 6|20889468.5 → 20627709 (-261759.5, -1.253%)|877578 → 878394.5 (+816.5, 0.093%)|4232.5 → 4234.5 (+2, 0.047%)|4250 → 4248||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ReadFile/2000lines|6 → 6|294422.5 → 322220.5 (+27798, 9.442%)|95673 → 95675 (+2, 0.002%)|23 → 23 (0, 0%)|23 → 23||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ProjectTreeRows/20000|6 → 6|28470162 → 30128442 (+1658280, 5.825%)|6059400.5 → 6260990.5 (+201590, 3.327%)|123.5 → 122.5 (-1, -0.81%)|151 → 161||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreCommand/MarkdownEditPlan|6 → 6|40943 → 42847.5 (+1904.5, 4.652%)|1669 → 1664 (-5, -0.3%)|20 → 20 (0, 0%)|20 → 20||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/MarkdownOutline/500|6 → 6|5870250.5 → 6057491.5 (+187241, 3.19%)|601068.5 → 601190.5 (+122, 0.02%)|531.5 → 532 (+0.5, 0.094%)|536 → 536||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/ClassifyNavigationTarget|6 → 6|33346.5 → 34226 (+879.5, 2.637%)|1665 → 1663 (-2, -0.12%)|18 → 18 (0, 0%)|18 → 18||—|none → none|阈值内/可能波动|
|BenchmarkCoreCommand/HoverDoc|6 → 6|684503.5 → 791203.5 (+106700, 15.588%)|93440 → 93434.5 (-5.5, -0.006%)|284.5 → 284 (-0.5, -0.176%)|285 → 285||—|none → none|明显变慢；需复核|
|BenchmarkCoreCommand/MergeCompletions/4000|6 → 6|1033790 → 1053882 (+20092, 1.944%)|228413.5 → 231057 (+2643.5, 1.157%)|37.5 → 38 (+0.5, 1.333%)|38 → 39||—|none → none|分配峰值增加；需复核|
|BenchmarkCoreToggleLineComment/100KiB|6 → 6|693853.5 → 659269.5 (-34584, -4.984%)|241182 → 243434.5 (+2252.5, 0.934%)|15 → 15 (0, 0%)|15 → 15|MB/s: 147.595 → 155.34 (+7.745, 5.247%)|—|none → none|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/1MiB|6 → 6|8261790.5 → 7797927.5 (-463863, -5.615%)|3291858.5 → 3275272.5 (-16586, -0.504%)|27 → 26.5 (-0.5, -1.852%)|31 → 28|MB/s: 126.925 → 134.475 (+7.55, 5.948%)|—|none → none|阈值内/可能波动|
|BenchmarkCoreToggleLineComment/8MiB|6 → 6|82441333.5 → 82080595.5 (-360738, -0.438%)|30924141 → 30923149 (-992, -0.003%)|33.5 → 32 (-1.5, -4.478%)|37 → 38|MB/s: 101.775 → 102.21 (+0.435, 0.427%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/4096/text|6 → 6|8161440.5 → 7957930 (-203510.5, -2.494%)|1928147 → 1929047 (+900, 0.047%)|1537.5 → 1542 (+4.5, 0.293%)|1545 → 1545|MB/s: 32.125 → 32.95 (+0.825, 2.568%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/4096/bytes|6 → 6|9844078 → 9556596.5 (-287481.5, -2.92%)|2641546.5 → 2641113.5 (-433, -0.016%)|1684.5 → 1682.5 (-2, -0.119%)|1693 → 1686|MB/s: 26.635 → 27.44 (+0.805, 3.022%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/ascii/32768/text|6 → 6|7201831.5 → 7053423 (-148408.5, -2.061%)|2002058.5 → 2004757 (+2698.5, 0.135%)|246.5 → 247 (+0.5, 0.203%)|247 → 249|MB/s: 36.41 → 37.175 (+0.765, 2.101%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/ascii/32768/bytes|6 → 6|8714161.5 → 8354100 (-360061.5, -4.132%)|2680050 → 2680801 (+751, 0.028%)|274 → 273 (-1, -0.365%)|277 → 281|MB/s: 30.085 → 31.385 (+1.3, 4.321%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/utf8/4096/text|6 → 6|8675288 → 8689068 (+13780, 0.159%)|1934737.5 → 1933849.5 (-888, -0.046%)|1522.5 → 1520 (-2.5, -0.164%)|1527 → 1522|MB/s: 30.225 → 30.175 (-0.05, -0.165%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/4096/bytes|6 → 6|10170642.5 → 9829553 (-341089.5, -3.354%)|2652559.5 → 2651868 (-691.5, -0.026%)|1661 → 1659 (-2, -0.12%)|1662 → 1663|MB/s: 25.78 → 26.675 (+0.895, 3.472%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/utf8/32768/text|6 → 6|7495487 → 7684234.5 (+188747.5, 2.518%)|2002604 → 2001686.5 (-917.5, -0.046%)|248 → 246.5 (-1.5, -0.605%)|251 → 247|MB/s: 34.98 → 34.125 (-0.855, -2.444%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/utf8/32768/bytes|6 → 6|8866257.5 → 8742646 (-123611.5, -1.394%)|2680467 → 2680414.5 (-52.5, -0.002%)|274.5 → 273 (-1.5, -0.546%)|277 → 277|MB/s: 29.575 → 29.99 (+0.415, 1.403%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/4096/bytes|6 → 6|10239986.5 → 9953349.5 (-286637, -2.799%)|2658402 → 2659006.5 (+604.5, 0.023%)|1669 → 1670 (+1, 0.06%)|1673 → 1675|MB/s: 25.6 → 26.34 (+0.74, 2.891%)|—|none → none|分配峰值增加；需复核|
|BenchmarkOutputEncodingBridge/mixed-1pct-gbk/32768/bytes|6 → 6|8849286.5 → 8684291 (-164995.5, -1.865%)|2684607 → 2682126 (-2481, -0.092%)|275 → 271 (-4, -1.455%)|278 → 273|MB/s: 29.625 → 30.185 (+0.56, 1.89%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/4096/bytes|6 → 6|10980304 → 10736242.5 (-244061.5, -2.223%)|2699800 → 2698559.5 (-1240.5, -0.046%)|1674.5 → 1674 (-0.5, -0.03%)|1690 → 1679|MB/s: 23.88 → 24.425 (+0.545, 2.282%)|—|none → none|阈值内/可能波动|
|BenchmarkOutputEncodingBridge/gbk/32768/bytes|6 → 6|9597349.5 → 9575844 (-21505.5, -0.224%)|2666921.5 → 2670712.5 (+3791, 0.142%)|264.5 → 265.5 (+1, 0.378%)|270 → 272|MB/s: 27.325 → 27.385 (+0.06, 0.22%)|—|none → none|分配峰值增加；需复核|
|BenchmarkRankNamesMarketplace1000|6 → 6|6709792 → 6680470.5 (-29321.5, -0.437%)|378202 → 374008.5 (-4193.5, -1.109%)|31 → 31 (0, 0%)|32 → 32||—|none → none|阈值内/可能波动|
|BenchmarkEverywhereSearchIndex/warm|6 → 6|12257174 → 11833298 (-423876, -3.458%)|40924 → 41112 (+188, 0.459%)|136.5 → 138 (+1.5, 1.099%)|138 → 141||—|none → none|分配峰值增加；需复核|
|BenchmarkEverywhereSearchIndex/rebuild|6 → 6|28306417.5 → 28340366 (+33948.5, 0.12%)|42487 → 42487 (0, 0%)|156 → 156 (0, 0%)|158 → 166||—|none → none|分配峰值增加；需复核|
|BenchmarkWorkspaceSearchIndex/warm|6 → 6|3676279 → 3691808.5 (+15529.5, 0.422%)|140999 → 141008.5 (+9.5, 0.007%)|345.5 → 346 (+0.5, 0.145%)|347 → 348||—|none → none|分配峰值增加；需复核|
|BenchmarkWorkspaceSearchIndex/rebuild|6 → 6|44843213 → 44971624.5 (+128411.5, 0.286%)|142324.5 → 143225 (+900.5, 0.633%)|364.5 → 376 (+11.5, 3.155%)|379 → 379||—|none → none|阈值内/可能波动|
|BenchmarkTokenizeJava|6 → 6|1719599.5 → 1722652 (+3052.5, 0.178%)|18180 → 18223.5 (+43.5, 0.239%)|210.5 → 210 (-0.5, -0.238%)|213 → 211|ns/line: 17728 → 17759.5 (+31.5, 0.178%)|—|none → none|阈值内/可能波动|
|BenchmarkHighlighterLine|6 → 6|39.625 → 39.725 (+0.1, 0.252%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterTypeLetter|6 → 6|528646.5 → 528685 (+38.5, 0.007%)|5303.5 → 5301 (-2.5, -0.047%)|58 → 58 (0, 0%)|58 → 58||—|none → none|阈值内/可能波动|
|BenchmarkHighlighterKeystroke|6 → 6|1786 → 1783.5 (-2.5, -0.14%)|1824 → 1824 (0, 0%)|6 → 6 (0, 0%)|6 → 6||—|none → none|阈值内/可能波动|
|BenchmarkSettingsInstalledIconReopen|6 → 6|1630450 → 1039333.5 (-591116.5, -36.255%)|2928519.5 → 1411487 (-1517032.5, -51.802%)|129 → 124 (-5, -3.876%)|129 → 124|icon-reads/op: 0 → 0 (0, n/a)|—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/general|6 → 6|230040 → 132991.5 (-97048.5, -42.188%)|1301 → 558 (-743, -57.11%)|6 → 6 (0, 0%)|6 → 6||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/editor|6 → 6|309410.5 → 222055 (-87355.5, -28.233%)|2266 → 1117.5 (-1148.5, -50.684%)|7 → 7 (0, 0%)|7 → 7||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/fonts|6 → 6|439701 → 335520 (-104181, -23.694%)|12069 → 10574 (-1495, -12.387%)|144 → 144 (0, 0%)|144 → 144||—|none → none|耗时改善|
|BenchmarkSettingsPagePaint/keymap|6 → 6|510862.5 → 418806 (-92056.5, -18.02%)|24123 → 24337 (+214, 0.887%)|223 → 232 (+9, 4.036%)|223 → 232||—|none → none|allocs/op 增长；分配峰值增加；需复核；耗时改善|
|BenchmarkSettingsPagePaint/plugins|6 → 6|526881 → 422362 (-104519, -19.837%)|48090 → 48068.5 (-21.5, -0.045%)|68 → 68 (0, 0%)|68 → 68||—|none → none|耗时改善|
|BenchmarkProjectStructure/Paint/1000modules|— → 6|190081|344|6|6||—|none|新增场景，无基线|
|BenchmarkProjectStructure/Scroll/1000modules|— → 6|479110|13387|18|18||—|none|新增场景，无基线|
|BenchmarkPluginNativeView/Open/inside/2000rows|6 → 6|3036955 → 3034262.5 (-2692.5, -0.089%)|309000 → 308823 (-177, -0.057%)|1030.5 → 1030.5 (0, 0%)|1033 → 1032||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/inside/2000rows|6 → 6|331802 → 334722 (+2920, 0.88%)|20583.5 → 20583.5 (0, 0%)|455 → 455 (0, 0%)|455 → 455||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/inside/2000rows|6 → 6|763544 → 769714 (+6170, 0.808%)|46881.5 → 46882 (+0.5, 0.001%)|1072 → 1072 (0, 0%)|1150 → 1150||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Key/inside/2000rows|6 → 6|421409.5 → 416202.5 (-5207, -1.236%)|260899 → 260880 (-19, -0.007%)|484.5 → 484 (-0.5, -0.103%)|523 → 523||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Open/process/2000rows|6 → 6|7886988 → 7784769 (-102219, -1.296%)|574789.5 → 574939 (+149.5, 0.026%)|1666.5 → 1666 (-0.5, -0.03%)|1674 → 1672||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Paint/process/2000rows|6 → 6|351694.5 → 352869 (+1174.5, 0.334%)|22563 → 22561.5 (-1.5, -0.007%)|460 → 460 (0, 0%)|460 → 460||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeView/Scroll/process/2000rows|6 → 6|1013240 → 1026712 (+13472, 1.33%)|65109 → 65132 (+23, 0.035%)|1086.5 → 1086.5 (0, 0%)|1119 → 1121||—|none → none|分配峰值增加；需复核|
|BenchmarkPluginNativeView/Key/process/2000rows|6 → 6|1261301 → 1094918 (-166383, -13.191%)|295694 → 295674.5 (-19.5, -0.007%)|935 → 935 (0, 0%)|955 → 948||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Tree/inside|6 → 6|202257 → 203766 (+1509, 0.746%)|71572 → 71567 (-5, -0.007%)|169 → 169 (0, 0%)|169 → 169||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Tree/process|6 → 6|446573 → 444038.5 (-2534.5, -0.568%)|73998.5 → 73998.5 (0, 0%)|183 → 183 (0, 0%)|183 → 183||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Table/inside|6 → 6|260675.5 → 257513 (-3162.5, -1.213%)|93019.5 → 93016 (-3.5, -0.004%)|360 → 360 (0, 0%)|360 → 360||—|none → none|阈值内/可能波动|
|BenchmarkPluginNativeControls/Table/process|6 → 6|545371.5 → 530461 (-14910.5, -2.734%)|94923.5 → 94879 (-44.5, -0.047%)|342 → 342 (0, 0%)|342 → 342||—|none → none|阈值内/可能波动|

### agentManager (5)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkAIWindowPagePaint/sessions|6 → 6|1743683 → 1732790 (-10893, -0.625%)|547096 → 547097 (+1, 0%)|6242 → 6242 (0, 0%)|6242 → 6242||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/library|6 → 6|496705.5 → 494964.5 (-1741, -0.351%)|5048 → 5048 (0, 0%)|48 → 48 (0, 0%)|48 → 48||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/usage|6 → 6|960400 → 959383.5 (-1016.5, -0.106%)|21016 → 21016 (0, 0%)|393 → 393 (0, 0%)|393 → 393||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/agents|6 → 6|503328.5 → 537708.5 (+34380, 6.831%)|27336 → 27336 (0, 0%)|121 → 121 (0, 0%)|121 → 121||—|none → none|阈值内/可能波动|
|BenchmarkAIWindowPagePaint/providers|6 → 6|420281.5 → 418702 (-1579.5, -0.376%)|6500 → 6500 (0, 0%)|78 → 78 (0, 0%)|78 → 78||—|none → none|阈值内/可能波动|

### terminal (30)

|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|
|---|---|---|---|---|---|---|---|---|---|
|BenchmarkWritePlainText|6 → 6|948605 → 934040.5 (-14564.5, -1.535%)|4983 → 4875 (-108, -2.167%)|40 → 39 (-1, -2.5%)|40 → 39|cpu-MB/s: 107.2 → 109 (+1.8, 1.679%); cpu-ns/op: 951501.5 → 935978.5 (-15523, -1.631%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteColoredText|6 → 6|1295042.5 → 1303554 (+8511.5, 0.657%)|6317 → 6351 (+34, 0.538%)|54 → 54 (0, 0%)|55 → 55|cpu-MB/s: 92.435 → 91.79 (-0.645, -0.698%); cpu-ns/op: 1298254.5 → 1307388 (+9133.5, 0.704%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteCJKText|6 → 6|2033118.5 → 2032944 (-174.5, -0.009%)|12332.5 → 13246 (+913.5, 7.407%)|93 → 100 (+7, 7.527%)|100 → 101|cpu-MB/s: 96.695 → 96.645 (-0.05, -0.052%); cpu-ns/op: 2037345 → 2038385 (+1040, 0.051%)|—|none → none|分配峰值增加；需复核|
|BenchmarkWriteScrollback|6 → 6|2818603 → 2821496 (+2893, 0.103%)|10023 → 10090.5 (+67.5, 0.673%)|213 → 214.5 (+1.5, 0.704%)|219 → 216|cpu-MB/s: 45.59 → 45.555 (-0.035, -0.077%); cpu-ns/op: 2827000 → 2829256.5 (+2256.5, 0.08%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteScrollbackWide|6 → 6|22268716 → 21835299.5 (-433416.5, -1.946%)|147072 → 132364 (-14708, -10.001%)|1111 → 1000 (-111, -9.991%)|1111 → 1111|cpu-MB/s: 107.95 → 110.1 (+2.15, 1.992%); cpu-ns/op: 22418778 → 21974200 (-444578, -1.983%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteFullScreenRedraw|6 → 6|24295.5 → 24309.5 (+14, 0.058%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 103.15 → 103 (-0.15, -0.145%); cpu-ns/op: 24381.5 → 24405 (+23.5, 0.096%)|—|none → none|阈值内/可能波动|
|BenchmarkWriteFullScreenRedrawStamped|6 → 6|24328 → 24295.5 (-32.5, -0.134%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0|cpu-MB/s: 102.95 → 103.15 (+0.2, 0.194%); cpu-ns/op: 24412.5 → 24380 (-32.5, -0.133%)|—|none → none|阈值内/可能波动|
|BenchmarkRow|6 → 6|1106.5 → 1107.5 (+1, 0.09%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkOSC52ClipboardWrite|6 → 6|255.65 → 257.3 (+1.65, 0.645%)|16 → 16 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/live|6 → 6|106.2 → 106.3 (+0.1, 0.094%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLogicalLineNumbersLargeScrollback/scrolled|6 → 6|129.45 → 128.85 (-0.6, -0.463%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/1024|6 → 6|15775925.5 → 16475980 (+700054.5, 4.437%)|8450401.5 → 8450401.5 (0, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 1.37 → 1.31 (-0.06, -4.38%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/png/2048|6 → 6|62606184.5 → 62197351 (-408833.5, -0.653%)|33622880 → 33622880 (0, 0%)|23 → 23 (0, 0%)|23 → 23|MB/s: 1.32 → 1.33 (+0.01, 0.758%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/1024|6 → 6|30488706 → 27471718.5 (-3016987.5, -9.895%)|5803040 → 5803054 (+14, 0%)|12 → 12 (0, 0%)|12 → 12|MB/s: 11.255 → 12.49 (+1.235, 10.973%)|—|none → none|阈值内/可能波动|
|BenchmarkDecodeImage/jpeg/2048|6 → 6|117657618 → 105701918 (-11955700, -10.161%)|23104560 → 23104560 (0, 0%)|13 → 13 (0, 0%)|13 → 13|MB/s: 11.655 → 12.965 (+1.31, 11.24%)|—|none → none|阈值内/可能波动|
|BenchmarkImagesUnused|6 → 6|0.937 → 0.937 (+0, 0.037%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkEncodeKittyKey|6 → 6|100.85 → 100.05 (-0.8, -0.793%)|32 → 32 (0, 0%)|3 → 3 (0, 0%)|3 → 3||—|none → none|阈值内/可能波动|
|BenchmarkLinksAtScrollback|6 → 6|118.8 → 118.95 (+0.15, 0.126%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollback|6 → 6|6076438 → 5837055 (-239383, -3.94%)|4480819.5 → 4480818 (-1.5, 0%)|5000 → 5000 (0, 0%)|5000 → 5000||—|none → none|阈值内/可能波动|
|BenchmarkLinksScrollbackOneMatch|6 → 6|6075924.5 → 5821455.5 (-254469, -4.188%)|4480872 → 4480871.5 (-0.5, 0%)|5001 → 5001 (0, 0%)|5001 → 5001||—|none → none|阈值内/可能波动|
|BenchmarkLinksResultLimit|6 → 6|11212 → 11130 (-82, -0.731%)|1024 → 1024 (0, 0%)|16 → 16 (0, 0%)|16 → 16||—|none → none|阈值内/可能波动|
|BenchmarkLinksOSC8Scrollback|6 → 6|1690 → 1684 (-6, -0.355%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkAppendMouse|6 → 6|31.815 → 31.605 (-0.21, -0.66%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkFillHistory|6 → 6|11270413.5 → 11097626 (-172787.5, -1.533%)|2660610.5 → 2660613 (+2.5, 0%)|20166 → 20166 (0, 0%)|20166 → 20166||—|none → none|阈值内/可能波动|
|BenchmarkResizeHistory|6 → 6|9097241 → 8830650.5 (-266590.5, -2.93%)|2773214 → 2773221 (+7, 0%)|16082 → 16082 (0, 0%)|16082 → 16083||—|none → none|分配峰值增加；需复核|
|BenchmarkSearchScrollback|6 → 6|5278744.5 → 5051027 (-227717.5, -4.314%)|294 → 294 (0, 0%)|2 → 2 (0, 0%)|2 → 2||—|none → none|阈值内/可能波动|
|BenchmarkSelectedText|6 → 6|26409.5 → 26079 (-330.5, -1.251%)|4864 → 4864 (0, 0%)|1 → 1 (0, 0%)|1 → 1||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/default|6 → 6|164.4 → 163.95 (-0.45, -0.274%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWordBounds/custom|6 → 6|131.7 → 131.55 (-0.15, -0.114%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
|BenchmarkWidth|6 → 6|101.55 → 101.45 (-0.1, -0.098%)|0 → 0 (0, n/a)|0 → 0 (0, n/a)|0 → 0||—|none → none|阈值内/可能波动|
