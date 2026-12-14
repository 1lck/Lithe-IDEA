# Agent 笔记：调试变量的延迟对象、Set Value 和刷新

状态：已实现

## 先说结论

调试变量面板只按调试适配器协议（DAP，宿主和调试适配器之间的通用协议）和 Core 给的数据做判断，不认任何语言的类型名或某个适配器的返回习惯。没有子项数量的对象不带分页参数。标记为延迟（`presentationHint.lazy`，第一次请求才计算的值）的行，按协议把返回的唯一变量当作它的值。Set Value 一律交给适配器的 `setVariable`；只有用户选择“按表达式赋值”，才用 Core 给的下标写法求值一次。写入进行中刷新会等它结束，刷新后选中行、行内草稿和已加载页都会保留。

## 问题

[#3042](https://github.com/1lck/Lithe-IDEA/issues/3042) 中，`Object[]` 里的 `Integer`、`String`、`StringBuilder` 展开时报 `Only Array type is supported.`，也无法改值。原因可以追到 [#1799](https://github.com/1lck/Lithe-IDEA/pull/1799) 迁移到 Viva 时新建的 `desktop/internal/workbench/debug_variables.go`。它对每次 `variables` 请求都带分页参数，有的适配器只对数组接受这些参数。Core 当时也没有透传延迟标记，延迟对象只能显示摘要，展开不到真实字段。

修复过程中出现过两类容易复发的做法：

- 按类型名选择写法。例如按 `String[]`、`int[]` 决定写文本还是写表达式。类型字符串由适配器决定，换一种语言或打开限定名就会失效，`"C:\temp"` 可能被当成源码求值，反斜杠变成制表符。
- 按某个适配器的返回习惯判断延迟值。例如要求返回行的名称为空。协议没有这样的约定，其他适配器的结果会被错误处理。

另外，求值成功后整棵变量树会重新加载。如果写入的响应晚于这次刷新，响应会更新已经丢弃的行，新行也能再次提交同一次写入。

## 决策

- 分页参数只用于作用域和报告了子项数量的变量（`loadDebugContainer`）。没有数量的对象一次取回，桌面端每次只生成 100 行，后续页从缓存中取。
- 延迟行第一次展开时发一次不带过滤和分页的请求。DAP 规定延迟变量的 `variablesReference` 指向“通过另一次 `variables` 请求提供值的变量”，VS Code 的 `evaluateLazy` 也只认恰好一个结果。所以返回唯一一个变量、它本身不再延迟且引用不同时，行保留自己的名称和所在容器，换成该变量的值、类型和引用。返回多个变量时按普通子项显示，这是对不合规适配器的容错。
- Set Value 把输入原样交给 `setVariable`，由适配器解释文本，宿主不看类型名。Core 为简单下标给出写法（`editSuggestion`）时，菜单另有“按表达式赋值”。用户选择后，编辑框的提交按钮提示完整表达式，回车在当前栈帧求值一次，然后刷新变量。Set Value 被适配器拒绝时，“按表达式赋值”在变量树上方的错误提示下单独显示。在 220 像素宽的面板中，作用域和数组的两级缩进已经占用部分行宽，再把两个按钮放在行内会挤掉草稿和提交按钮。点按钮只切换写法、保留已输入的文字，回车才执行。任何失败都不会自动换另一种写法重试，因为求值可能已经改变了被调试程序。
- 输入与当前显示值相同时，关闭编辑器，不发请求。VS Code 的变量视图也这样处理（`variablesView.ts` 的 `variable.value !== value`）。
- 求值后刷新变量和 VS Code 一致（`debugSession.ts` 的 `addReplExpression` 之后调用 `updateViews()`），因为表达式可能改到任何变量。刷新按原路径重开已展开的行、重放已加载的页，不展开延迟行。选中行和行内草稿按名称路径挂回新行，选中行沿用原来的树行标识，键盘焦点不丢。
- 写入进行中，刷新只做标记（`refreshAfterWrites`），等这一停顿内的写入全部返回后再执行。切换栈帧或停顿结束会清空待处理的响应，旧写入不会改动新的上下文。

### 正确做法

- 需要按值的语义选择行为时，使用 DAP 字段或 Core 契约里的声明。缺少声明时，让用户显式选择，或先在 Core 和插件契约中增加通用声明。
- 新增会改动调试对象的操作时，记入 `writes`，用 `finishDebugWrite` 收尾，不要自己调用 `refreshDebugLocals`。

### 不要这样做

- 不要按类型名、语言名或适配器名决定写法，包括把名单换成封闭枚举。
- 不要按某个适配器的返回习惯（名称为空、类型为空等）判断延迟值。
- 不要在写入完成回调里直接修改刷新后已经不在树里的行。

## 考虑过的备选方案

### 按数组元素类型自动选择写法

用户只需一种操作，回车就能写入对象或变量。但类型名由适配器决定，各语言写法不同，名单永远补不全，判断错了也不会报错。只有适配器或插件声明值的写法时才可以自动选择，现有 DAP 和 Core 契约都没有这个声明。

### 先 `setVariable`，失败后自动改用表达式

可以少一次选择。但表达式可能有副作用，失败后的自动重试会让一次输入执行两种操作。改为由用户主动选择“按表达式赋值”，保留已输入的文字。

### 刷新只恢复第一页或可见页

可以减少请求。合成适配器测得刷新 250 项容器的三页、一处嵌套展开和另一数组共 6 次 `variables` 请求，用时约 10 毫秒，与修复前相同。只恢复部分页会让用户刚翻到的内容消失，所以保留完整重放。

### 写入完成后用代际编号丢弃旧响应

旧响应不会落到旧行，但写入结果要等下一次刷新才可见，新行也无法知道写入仍在进行，可能被重复提交。推迟刷新可以同时解决这两点。

## 后果

- 收益：宿主不含语言或适配器特判，换适配器不用改宿主。延迟值、按表达式赋值、并发写入和刷新都有回归测试。
- 代价：对象数组、列表这类元素，适配器拒绝 `setVariable` 时，用户要多选一次“按表达式赋值”。写入一直没有响应时，刷新会一直等待，切换栈帧或继续运行即可解除。
- 重新评估：DAP 或 Core 契约增加值写法的声明、插件开始声明这类语义，或接入的适配器对延迟值返回多个变量时。

## 验证

在 Lithe 仓库根目录运行以下命令。延迟值、类型名无关的写入、显式表达式、同值提交、写入与刷新并发、切帧后的旧响应、刷新保留选中行和草稿各有用例。

```sh
./scripts/desktop/desktop-go.sh test -tags dev -count=1 -timeout=300s ./internal/workbench \
  -run '^TestDebug(DeferredObject|DeferredValueIgnoresName|NestedReloadAndLazyFallback|LargeUncountedObject|SetValueIgnoresTypeNames|RefusedSetValueOffersExpression|RefusedSetValueNarrowPane|ArrayValueText|StringArrayExpressions|ClearStringArrayElement|ObjectArrayEdit|DirectIndexedEdit|UnchangedValueSkipsWrite|PendingWriteSurvivesEditorReset|WriteOutlivesRefresh|WriteAnsweredAfterFrameSwitch|RefreshRestoresSecondPage|RefreshKeepsSelectionAndDraft)$'
```

`TestDebugRefreshKeepsSelectionAndDraft` 会记录每次刷新的 `variables` 请求数和耗时。请求数不是 6 时用例失败。

界面截图使用 `desktop/internal/workbench/debug_variables_visual_test.go`，设置 `LITHE_VISUAL_OUTPUT_DIR` 并加 `vivahead,lithevisual` 标签运行。

## 适用范围

- `desktop/internal/workbench/debug_variables.go`
- `desktop/internal/workbench/debug_watch.go`
- `desktop/internal/workbench/debug_menus.go`
- `desktop/internal/workbench/debug_sections_view.go`
- `desktop/internal/workbench/debug_state_test.go`
- `desktop/internal/workbench/debug_adapter_test.go`
- `desktop/internal/workbench/debug_variables_visual_test.go`
- `desktop/internal/core/debug.go`
