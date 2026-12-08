# Agent 笔记：Viva 输入框与数字框的 Changed() 不得包进 ui.C.After

状态：已实现

## 先说结论

Viva 的 `ui.C.After`（底层 `Canvas.AfterPaint`，只在点击或指针事件期间排队回调的延迟队列）在普通重绘帧中会静默丢弃回调。文本框（`ui.TextField`）、多行文本域（`ui.TextArea`）的输入以及数字框（`inputnumber.InputNumber`）的键盘步进都在普通重绘帧里通过 `.Changed()` 上报变化，在这些 `.Changed()` 分支里调用 `c.After(...)` 会导致回调完全不执行。今后凡是响应 `TextField.Changed()`、`TextArea.Changed()` 或 `InputNumber.Changed()` 的状态更新，必须在 `.Changed()` 分支内直接执行（必要时调用 `canvas.RequestFrame()` 触发下一次重绘），不得包进 `c.After`。

## 问题

2026-12-07 报告「运行/调试配置」弹窗在点击一次「应用」之后无法继续修改环境变量：新增环境变量行并点击「应用」能保存，但之后修改已有环境变量的值时，「应用」按钮保持置灰，点击「确定」也会丢失修改。

排查发现根本原因在 Viva 的事件通道模型与控件 `.Changed()` 时机不匹配：

1. `Canvas.AfterPaint` 只在 `canvas.eventPass || canvas.hasPointer`（即当前处于点击事件通道或指针事件通道）时才会把函数加入 `afterPaint` 队列；在普通重绘帧（如键盘字符输入、IME 提交、方向键步进）中调用 `c.After(...)` 会被静默忽略，没有任何报错或日志。
2. 新建配置首次保存前，因 `f.id == ""` 或点击「+ 添加设置」按钮（点击处于点击事件通道，其 `c.After` 生效）让表单处于待保存状态，所以第一次「应用」正常；保存一次后 `f.id` 已赋值且 `f.dirty` 清零，此后用户在输入框键入字符属于普通重绘帧，`runConfigFormEdited` 被 `c.After(...)` 丢弃，`f.dirty` 始终为 `false`。
3. 全仓库扫描 `TextField`、`TextArea`、`InputNumber` 的 `Changed()` 与 `c.After` 组合，确认同类问题共分布在六处：
   - 运行/调试配置弹窗（`desktop/internal/workbench/runconfig_form_view.go`、`runconfig_shell_view.go`、`runconfig_dialog_view.go`）：环境变量名/值、普通表单字段、多行脚本文本、自定义解释器以及文件夹重命名输入框；
   - Agent 上下文工作区文件选择器（`desktop/internal/workbench/agents_context.go`）：搜索词输入不再触发 `Core FindWorkspaceFiles`；
   - Agent 历史记录搜索框（`desktop/internal/workbench/agents_history_view.go`）：在活跃搜索状态下通过退格等键盘输入清空搜索词时不再重载全部会话；
   - 远程开发 Dev Container 页面（`desktop/internal/workbench/remote_devcontainer.go`）：手动修改目录路径后不会清除之前读取的配置状态；
   - 远程连接侧栏搜索框（`desktop/internal/workbench/remote_shell_view.go`）：键入关键字不会触发连接与容器过滤；
   - AI 管理窗口用量页（`desktop/internal/aiwindow/usage_controls_view.go`）：近 N 小时数字框使用上下方向键步进时不更新统计范围。

## 决策

在响应 `ui.TextField.Changed()`、`ui.TextArea.Changed()` 或 `inputnumber.InputNumber.Changed()` 时：

1. 直接执行不修改当前正在声明的列表骨架的状态变更与后台触发（如置 `dirty`、触发异步搜索、清理旧读取状态、更新模型参数）。
2. 如该变更会影响同一帧已经声明或稍后依赖新状态绘制的兄弟组件（例如弹窗底部的「应用」按钮、配置树标题、条件显隐字段或错误提示），同时调用 `canvas.RequestFrame()` 请求下一帧重绘。由于 `Changed()` 只在值发生变化的当帧返回 `true`，下一帧即收敛，不会造成空闲重绘。
3. 按钮 `Clicked()`、菜单选择与拖放 `Dropped()` 本身在点击或指针事件通道中触发，且常涉及弹窗开关或增删当前正在声明的列表行，继续使用 `c.After(...)`。

### 正确做法

```go
if ui.TextField(k.Part("value"), &variable.value, valueLabel, valueLabel).Disabled(!ready).Changed() {
	a.markRunConfigFormEdited(c, p, f) // 直接更新 dirty 并发起后台刷新，同时 RequestFrame()
}
```

### 不要这样做

```go
if ui.TextField(k.Part("value"), &variable.value, valueLabel, valueLabel).Disabled(!ready).Changed() {
	c.After(func() { a.runConfigFormEdited(p, f) }) // 普通输入帧中会被静默丢弃
}
```

## 考虑过的备选方案

1. **修改 Viva 让 `Canvas.AfterPaint` 在普通重绘帧也排队执行**：被否决。Viva 文档和实现明确约定普通重绘帧应保持只读，`AfterPaint` 在普通绘制中忽略是为了防止只读绘制阶段意外调度副作用或造成重绘死循环；只有 `Clicked`/`Pointer` 等用户动作通道才应允许延迟提交会改变声明结构的回调。
2. **仅在运行配置弹窗的 `apply` 按钮前比较表单快照替代 `dirty`**：被否决。这只能掩盖「应用」按钮和保存问题，无法修复输入框触发的 `refreshRunConfigForm`（自动解释器联动、条件字段显隐）、文件夹实时重命名，也无法覆盖 Agent 文件搜索、Dev Container 目录清理和用量小时数键盘步进等同类缺陷。

## 后果

- **收益**：六处交互在键盘输入、粘贴和方向键步进时都能稳定触发业务逻辑，并用 `headless` 真实输入（`driver.Type` / `driver.Key`）建立了修复前必败、修复后通过的回归测试。
- **代价与约束**：`Changed()` 内直接调用的处理函数不得同步增删正在当前父容器内迭代声明的列表切片（如需调整列表结构，应保持放在按钮/拖放等事件通道中，或在安全边界后通过下一帧状态应用）。

## 验证

- 无头竞态回归测试（Workbench 与 AI 窗口）：
  - `./scripts/desktop/desktop-go.sh test -race -count=1 -run 'TestRunConfigDialogTextFieldEditsAfterApplyMarkDirtyAndSave|TestRunConfigDialogFolderRenameByTypingUpdatesFolderAndMarksDirty|TestRunConfigInterpreterListsTheTerminalShells|TestAgentWorkspaceFilePickerTypingTriggersSearch|TestAgentHistoryClearingSearchByKeyboardReloadsAllSessions|TestRemoteDevcontainerTypingFolderForgetsPreviousRead|TestRemoteConnectionsTypingSearchFiltersRows' ./internal/workbench`
  - `./scripts/desktop/desktop-go.sh test -race -count=1 -run 'TestUsageHoursInputNumberKeyboardStepUpdatesRange' ./internal/aiwindow`
- 笔记格式与链接校验：`./scripts/agent-notes/verify-agent-notes.sh`

## 适用范围

- `desktop/internal/workbench/runconfig_form_view.go`
- `desktop/internal/workbench/runconfig_shell_view.go`
- `desktop/internal/workbench/runconfig_dialog_view.go`
- `desktop/internal/workbench/agents_context.go`
- `desktop/internal/workbench/agents_history_view.go`
- `desktop/internal/workbench/remote_devcontainer.go`
- `desktop/internal/workbench/remote_shell_view.go`
- `desktop/internal/aiwindow/usage_controls_view.go`
