# Agent 笔记：终端查找栏随终端实例独立测试

状态：已实现

## 先说结论

每个终端都有自己的查找输入框和命中位置。终端界面包持有查找栏，工作台把按键、菜单和关闭后的焦点送到对应终端。改查找栏的布局或输入框时，可以单独运行这个包的测试。

## 问题

Go 按包编译。原来只改查找栏的布局，也要编译工作台及其测试才能验证输入框。查找栏通常由快捷键打开，也可以通过右键菜单打开；菜单会延后执行操作，选区必须在点击当时读取。

## 决策

查找栏持有 Viva 输入控件和本次绘制的命中信息，直接使用现有终端视图查找或切换命中。工作台传入本帧的文案和颜色。关闭查找栏时，控件通知工作台。工作台持有显示状态，清除该终端的选区并处理输入焦点。

工作台从当前终端读取选区，继续使用原有的单行和长度规则预填输入框。再次打开时保留已输入的查询词。查找栏子包不依赖工作台，也不接管 shell 和编辑器分组。

## 考虑过的备选方案

把整个终端一起移动，会同时牵涉远程会话、插件终端和编辑器分屏。先移动查找栏就能验证一次真实的局部编译。直接把工作台传给查找栏会造成包循环依赖，关闭后恢复焦点只需要一个回调。

## 后果

控件测试可独立编译。快捷键、菜单和焦点跨越包边界，仍要在工作台验证。此次试点的结果不能替代其他领域的构建测量。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench/terminalui`
- `./scripts/desktop/desktop-go.sh test -tags dev -run TestTerminalFind ./internal/workbench`

## 适用范围

- `desktop/internal/workbench/terminalui/`
- `desktop/internal/workbench/terminal_find.go`
- `desktop/internal/workbench/terminal_menu.go`
