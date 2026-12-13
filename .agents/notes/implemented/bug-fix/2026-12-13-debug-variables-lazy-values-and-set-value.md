# Agent 笔记：调试变量的延迟对象、Set Value 和刷新

状态：已实现

## 先说结论

调试变量面板按适配器给的子项数量决定是否分页。没有数量的对象只发一次无过滤请求，不能带 `start` / `count`。适配器标记为延迟（`presentationHint.lazy`，第一次请求才计算的值）的行，只有返回唯一一行且名称为空时，才把这行当作值的摘要并替换父行。Set Value 按所在数组的声明类型选择写法，写入进行中刷新会等它结束，刷新后选中行、行内草稿和已加载页都会保留。

## 问题

[#3042](https://github.com/1lck/Lithe-IDEA/issues/3042) 中，`Object[]` 里的 `Integer`、`String`、`StringBuilder` 展开时报 `Only Array type is supported.`，也无法改值。原因可以追到 [#1799](https://github.com/1lck/Lithe-IDEA/pull/1799) 迁移到 Viva 时新建的 `desktop/internal/workbench/debug_variables.go`。它对每次 `variables` 请求都带分页参数，Java Debug 只对数组接受这些参数。同一文件也没有保留 Core 透传的延迟标记，所以 Java Debug 的延迟对象只能显示摘要，展开不到真实字段。

修复过程中又发现几处容易复发的边界：

- 延迟行第一次只返回一个具名子项（例如 `Pair { inner }`）时，按“只有一行”判断会把子项当成摘要，父行的值和类型被改掉，子项也看不到。
- Java Debug 打开限定名显示时，数组类型是 `java.lang.String[]`。只认 `String[]` 会把 `"C:\temp"` 当成源码求值，反斜杠变成制表符。
- 求值成功后整棵变量树会重新加载。如果写入的响应晚于这次刷新，响应会更新已经丢弃的行，新行也能再次提交同一次写入。

## 决策

- 分页参数只用于作用域、数组和报告了子项数量的对象（`loadDebugContainer`）。没有数量的对象一次取回，桌面端每次只生成 100 行，后续页从缓存中取。
- 延迟行的第一次请求不带过滤和分页。只有“唯一一行、名称为空、本身不再延迟、引用不同”时才是值的摘要。这和 Java Debug 0.53.2 `VariablesRequestHandler.resolveLazyVariable` 的返回一致：它用空字符串作名称，类型也为空。其他响应都按普通子项显示，父行的名称、值、类型和所在容器保持不变。
- 数组元素的写法看父数组的声明类型，去掉包名后再判断。基本类型数组直接用 `setVariable` 写文本。`String[]` 元素输入单个字符串字面量或清空时，也用 `setVariable`，原文原样交给适配器；变量、拼接、`null` 等输入用 Core 生成的下标赋值表达式。`Object[]` 元素即使运行时是 `String`，也走表达式，因为直接写文本无法构造对象。
- 输入与当前显示值相同时，关闭编辑器，不发请求。VS Code 的变量视图也是这样处理（`variablesView.ts` 的 `variable.value !== value`）。下标行的显示值可能是对象摘要，原样执行会把摘要当作代码。
- 求值后刷新变量和 VS Code 一致（`debugSession.ts` 的 `addReplExpression` 之后调用 `updateViews()`），因为表达式可能改到任何变量。刷新按原路径重开已展开的行、重放已加载的页，不展开延迟行。选中行和行内草稿按名称路径挂回新行，选中行沿用原来的树行标识，键盘焦点不丢。
- 写入进行中，刷新只做标记（`refreshAfterWrites`），等这一停顿内的写入全部返回后再执行。切换栈帧或停顿结束会清空待处理的响应，旧写入不会改动新的上下文。

### 正确做法

- 新适配器的延迟值有不同返回形式时，先采集真实的无过滤响应，再扩充“摘要”的判断条件，同时补“单个具名子项”的回归用例。
- 新增会改动调试对象的操作时，记入 `writes`，用 `finishDebugWrite` 收尾，不要自己调用 `refreshDebugLocals`。

### 不要这样做

- 不要按子项数量判断延迟响应是不是摘要。具名子项会因此消失。
- 不要按元素的运行时类型选择写法。`Object[]` 里的字符串元素需要表达式。
- 不要在写入完成回调里直接修改刷新后已经不在树里的行。

## 考虑过的备选方案

### 刷新只恢复第一页或可见页

可以减少请求。合成适配器测得刷新 250 项容器的三页、一处嵌套展开和另一数组共 6 次 `variables` 请求，用时约 10 毫秒，与修复前相同。只恢复部分页会让用户刚翻到的内容消失，所以保留完整重放。

### 写入完成后用代际编号丢弃旧响应

旧响应不会落到旧行，但写入结果要等下一次刷新才可见，新行也无法知道写入仍在进行，可能被重复提交。推迟刷新可以同时解决这两点。

### 让 Core 判断延迟响应的形状

Core 目前只透传 `lazy`，不知道桌面端的行结构。判断条件只有一处使用，暂不扩充 Core 契约。

## 后果

- 收益：延迟对象、单个具名子项、限定类型数组和并发写入都有回归测试。刷新后用户的选中行和草稿不会丢失。
- 代价：写入一直没有响应时，刷新会一直等待。这与已有的“写入中不可再次提交”一致，切换栈帧或继续运行即可解除。
- 重新评估：接入新的调试适配器、Java Debug 改变延迟值的返回形式，或 Core 开始规定延迟响应格式时。

## 验证

在 Lithe 仓库根目录运行以下命令。延迟对象、限定类型数组、同值提交、写入与刷新并发、切帧后的旧响应、刷新保留选中行和草稿各有一条用例。修复前前四类和最后一类失败。

```sh
./scripts/desktop/desktop-go.sh test -tags dev -count=1 -timeout=300s ./internal/workbench \
  -run '^TestDebug(DeferredObject|DeferredSingleNamedChild|NestedReloadAndLazyFallback|LargeUncountedObject|QualifiedStringArray|ArrayValueText|StringArrayExpressions|ClearStringArrayElement|ObjectArrayEdit|UnchangedValueSkipsWrite|PendingWriteSurvivesEditorReset|WriteOutlivesRefresh|WriteAnsweredAfterFrameSwitch|RefreshRestoresSecondPage|RefreshKeepsSelectionAndDraft)$'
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
