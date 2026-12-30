# Agent 笔记：省略文字的全文悬浮提示

状态：已实现

## 先说结论

鼠标停在以“…”结尾的文字上会显示完整内容。截断检测和提示由 Viva 负责；Lithe 自己提前缩短文字时，要把原文传进去。新增窗口必须在 `PageConfig` 里打开 `EllipsisTooltips`，否则没有提示，也没有报错。

## 问题

标签、下拉框、日志单元格和自绘列表各有自己的截短方式。只看末尾有没有“…”，会把用户自己输入的省略号当成截断，也找不回中间被省掉的内容。给文字加一层鼠标目标，又会抢走原来的点击。

## 决策

- Viva 按真实排版结果登记被截断的文字。提示区域不接收点击，不影响行选择和按钮。
- 主窗口、设置窗口、日志窗口和插件窗口都打开了开关。插件视图跟随所在窗口。
- 提示朝内容一侧打开，不压住相邻的行：左侧工具窗口朝右，右侧朝左，底部工具窗口和状态栏朝上，设置和日志窗口的侧栏朝右，其他位置朝下。放不下时翻到对侧。
- 方向在区域的容器上用 `EllipsisTooltipOn` 设置一次，不在每个标签上设置，这样工具窗口换位置后仍然正确。

不要为了悬停给文字加透明按钮，它会抢走行的点击和焦点。

## 考虑过的备选方案

- **每个页面逐个加 Tooltip。** 会漏掉共享控件和自绘文字。
- **看到“…”就登记提示。** 分不清原文和截断，也拿不到原文。
- **在 Lithe 里复制 Viva 的悬停逻辑。** 会多出一套命中和生命周期规则。
- **Viva 默认开启。** 上游没有接受，因为会改变所有使用 Viva 的应用。

## 后果

- 窄下拉框放不下的值现在以“…”结尾，测试按省略后的文字断言。
- 每帧多保存可见截短文字的提示信息，数量只和可见区域有关。
- 状态栏的方向测试只能防止提示朝下打开，不能证明方向设置本身生效。
- 两个平台的原生验收没有记录。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/workbench/... ./internal/settingswindow/... ./internal/logwindow/... -run Ellipsis`

## 适用范围

- `desktop/internal/workbench/root.go`
- `desktop/internal/workbench/shell_view.go`
- `desktop/internal/workbench/chrome_view.go`
- `desktop/internal/settingswindow/window.go`
- `desktop/internal/settingswindow/window_view.go`
- `desktop/internal/logwindow/window.go`
