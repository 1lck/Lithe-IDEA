# Agent 笔记：工具输出的虚拟滚动与文本选择

状态：已实现

## 先说结论

Agent 工具卡是用来读日志的，不是用来选择列表选项的。工具输出复用控制台的 Viva 只读文本视图：展开先看末尾，往上滚动看前文，可拖选复制片段，也可一次复制整段。

## 问题

[#2982](https://github.com/1lck/Lithe-IDEA/pull/2982) 把工具输出做成对话虚拟列表内的第二个 `ui.List`。当时固定的 Viva 把内外列表的行记到同一段测量范围，可能让外层按错误行高定位；内层行又是可点击选项，不属于外层文本选区。新列表还默认从首行打开，隐藏了用户以前能直接看到的末尾结果。

## 决策

`module/agent-manager/internal/agentchat/agents_chat_view.go` 用 `ui/textview` 显示输出，让它负责绘制可见文本、滚动和字符级选择。默认跟随末尾；用户向前阅读时由滚动容器解除跟随，不在每次收到输出时强制跳回末尾。对话的外层列表不变。

权限卡的命令也使用只读文本视图，但用户需要先看命令开头，不能像日志一样跟随末尾。按请求区分滚动位置，只让命令本身滚动。窄侧栏中标题和按钮都会换行，固定 120 点的预览会把拒绝按钮挤出短窗口；改为按页面高度限制完整行数，代价是短窗口一次能读的行数更少。

## 考虑过的备选方案

- 保留嵌套 `ui.List`，再修列表行高。即使修正行高，输出仍会被当作选项，不能自然选择多个字符或跨行文本。
- 用普通滚动容器包整段文本。它能选择文字，但必须声明和布局全部内容，不适合长输出。

## 后果

控制台和 Agent 共用文本选取、换行和绘制行为。长输出只绘制可见范围；输出或宽度变化时仍需更新换行索引。分行和选区随对话条目回收，不改变 Core 截断或分发输出的契约。本改动不修复 Viva 通用的嵌套列表测高问题。

## 验证

在桌面工作台运行 `TestAgentToolOutputVirtualScrollAndCopy`，检查首次展开、滚轮到首尾、拖选后快捷键复制以及按钮复制整段。用 `TestAgentToolCallsSuppressEllipsisTooltips` 和 `TestAgentHistoryRowsSuppressEllipsisTooltips` 检查局部悬浮行为。

运行 `TestAgentPermissionCardLongCommandKeepsOptionsVisible`，检查侧栏、短窗口与编辑器标签页内的长命令可以往返滚动，允许和拒绝按钮不移位，点击只发送一次正确的答复。

## 适用范围

`module/agent-manager/internal/agentchat/agents.go`、`module/agent-manager/internal/agentchat/agents_chat_view.go`、`module/agent-manager/internal/agentchat/agents_view.go`、`module/agent-manager/internal/agentchat/agents_diff_test.go` 与 `module/agent-manager/internal/agentchat/agents_permission_long_command_test.go`。
