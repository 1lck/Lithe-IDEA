# Agent 笔记：Ctrl+F 查找当前终端，关闭后恢复输入

状态：已实现

## 先说结论

光标在终端网格里时，Ctrl+F（macOS 为 Cmd+F）查找当前终端输出。加按 Shift 仍然打开项目搜索。关闭查找栏后，可以直接在同一终端继续输入。

## 问题

旧版在 Windows 上把终端查找与项目搜索都绑定到 Ctrl+Shift+F。两个动作竞争同一按键。关闭查找栏时，工作台记住的目标可能已经是当前终端，重复写入同一个编号不会把键盘从消失的关闭按钮移回网格。

## 决策

在终端网格上绑定平台的区域查找键，右键菜单显示同一组合键。焦点在网格中时，Viva 优先匹配控件的绑定。用关闭按钮收起查找栏时，标记对应终端，在网格下一次绘制时请求一次焦点。

## 考虑过的备选方案

调整全窗口的项目搜索快捷键会影响编辑器中的使用。只改工作台的焦点编号，无法处理编号相同而实际键盘焦点已经移走的情况。

## 后果

快捷键的优先级跟随焦点。每个终端独自记录这一次焦点请求。回归测试需要模拟窗口级的同键绑定，并检查关闭按钮消失后实际获得焦点的控件。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev -run TestTerminalFindCloseRestoresGridFocus ./internal/workbench`

## 适用范围

- `desktop/internal/workbench/editor_view.go`
- `desktop/internal/workbench/terminal_find.go`
