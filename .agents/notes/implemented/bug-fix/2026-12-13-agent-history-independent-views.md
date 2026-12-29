# Agent 笔记：并排查看会话历史时只改变当前列表

状态：已实现

## 先说结论

用户可以在工具窗口和多个编辑器标签页里同时查看历史。每个列表保留自己的搜索词、筛选和阅读位置。归档和删除会改变实际数据，所以操作完成后各列表按自己的查询重新加载。

## 问题

只拆开显示开关，两个历史面板仍会共用搜索、菜单和阅读器。在一边打开记录时，另一边的阅读内容就会被替换。关闭并重新打开标签页后，之前的后台读取也可能晚到。

## 决策

编辑器按需创建历史面板，关闭时释放。读取结果必须仍属于发出请求的面板及同一轮查询。编辑器打开记录时使用记录标签页，保留工具窗口当前阅读器。通知或恢复明确要回到对话时，仅收起目标对话的历史面板。

删除确认由整个窗口持有，避免两个列表同时发起移动。确认时重新向 Rust Core 核验文件集合，并核对系统文件身份。只有完整、独占且未变化的文件可以移到废纸篓。若一个日志包含其他会话，请使用归档。

## 考虑过的备选方案

让两个面板复用一份列表可以减少内存，但会让第二个查询替换第一个查询的结果。在列表里直接移除第一条路径也更简单，但一条会话可能跨多个文件，文件也可能记录多条会话。

## 后果

并排搜索和查看记录不会互相打断。每个打开的历史面板都要保留当页结果和有限的预览缓存。文件移动需要再次读取文件核验，多个文件不能一起原子移动，所以部分成功时必须提示并刷新。

## 验证

在仓库根目录运行以下回归，检查两个面板分别输入搜索词、打开阅读器、关闭标签页以及归档和取消删除。删除用例仅使用测试目录和替代的移动函数。

```sh
./scripts/desktop/desktop-go.sh test ./internal/workbench -run '^TestAgentHistory' -count=1 -timeout 3m
```

## 适用范围

- `module/agent-manager/internal/agentchat/agents_history.go`
- `module/agent-manager/internal/agentchat/agents_history_view.go`
- `module/agent-manager/internal/agentchat/agents_history_actions.go`
- `module/agent-manager/internal/agentchat/agents_tab_view.go`
