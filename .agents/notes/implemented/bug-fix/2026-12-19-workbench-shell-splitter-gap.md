# Agent 笔记：工作台主分隔间隙不绘制分隔线

状态：已实现

## 先说结论

工作台工具窗口和编辑器之间的 8pt 缝隙只承载拖动命中与调整光标，不再画一条 1pt 分隔线。修复在 `desktop/internal/workbench/shell_view.go` 的 `shellSplitter`：给 Viva `ui.Splitter` 加 `.Opacity(0)`，隐藏 Viva 默认绘制的线和悬停/按住高亮，同时保留间隙尺寸、命中、光标与键盘路由。

## 问题

Viva 的 `base/splitter.go` 在 `PaintSplitter` 里无条件在分隔槽正中画 `theme.Border` 1pt 线，悬停改成 3pt `Ring`、按住改成 3pt `Primary`。旧 macOS 工作台的 sidebar/editor、右栏和上下区域主分隔条都传 `showsIdleDivider: false`，仓库的[可调整 UI 边界](../architecture/2026-09-13-resizable-ui-performance-boundaries.md)也要求分隔条不增亮、只靠光标识别边界。迁移到 `ui.Splitter` 后，编辑器左/右/下三边出现可见边框（顶部只是普通 8pt 空隙，因此不对称），悬停时线还会变粗变亮。

## 决策

`shellSplitter` 的返回盒子加 `.Opacity(0)`。Viva 的 `Box.Opacity` 会把元素和绘制时传入的主题颜色一起淡化，因此 `PaintSplitter` 的常态线、焦点环以及悬停/按住高亮都变透明；元素仍参与布局、覆盖命中区域、接受指针拖动和键盘调整，调整光标也保留。

只处理工作台外壳的 `shellSplitter`（左列、右列、底部、列内上下、底部左右）。工具窗口内部的 Splitter（例如 Git 日志列、提交详情、构建/测试内部划分）继续保留原设计的分隔线。

## 考虑过的备选方案

- 把 `theme.Border` 改成透明或更暗：会影响所有使用 Viva 边框的控件，同时仍无法去掉线和悬停增亮。
- 修改 Viva fork 的 `Splitter`：可以增加关闭绘制的 API，但本次先用现有 `Opacity` 完成外壳修复；需要持久 API 时再在 fork 增加选项。
- 把外壳 Splitter 隐藏或替换为普通盒子：会丢失命中、拖动、键盘调整和可访问性标签。

## 后果

工作台间隙恢复圆角岛屿之间的纯间隙，与旧设计与既有约束一致。Viva 仍会生成透明的绘制命令，但不会改变像素；改动不涉及 Core、插件或设置。后续如果工作台外壳更换布局实现，仍须保持外壳分隔条不画线、不增亮。

## 验证

- 无头像素回归：`TestVisualWorkbenchSplittersShowNoDividerLine`（`desktop/internal/workbench/visual_capture_test.go`）在修复前失败（槽中心像素为 `theme.Border` RGB 57,59,64，间隙底色 RGB 40,41,44），修复后通过。
- 交互与布局回归：`TestSplitterKeyboard*`、`TestWorkbenchDefaultLayout`、`TestLayoutMemory*`、`TestVisualWorkbenchGradientStaysBehindPanels` 通过。
- 浅色和深色主题无头截图通过 `TestVisualSplitterKeyboardResize` 生成，编辑器与面板间无分隔线。

## 适用范围

`desktop/internal/workbench/shell_view.go`、`desktop/internal/workbench/visual_capture_test.go`、`shared/platform-feature-matrix/features/workbench-islands-appearance.json`。
