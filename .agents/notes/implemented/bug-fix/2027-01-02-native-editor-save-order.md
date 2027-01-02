# Agent 笔记：原生编辑器保存前如何确定写回顺序

状态：已实现

## 先说结论

原生视图收到输入后，可能通过回调再向宿主发送编辑请求。用户按下保存时，工作台先等这批回调结束，再等已登记的文档编辑请求完成，最后从宿主文档取得保存快照。等待期间窗口仍然可以处理编辑请求。

## 问题

编辑器最后一次输入可能仍在插件一侧。只看工作台文档的修改标记，会在修改到达前保存旧内容，甚至直接关闭一个看起来干净的标签。关闭窗口和切走标签也会触发保存。

## 决策

原生视图把保存前后的调用分开。隔离进程明确回复交付结果，进程内视图等回调结束。后端在接收文档写请求时就登记它，并保留等待期间已返回的错误。两次同时登记且内容相同的写入如果都被拒绝，需要分别重试。每次重试只匹配登记前已知的一次拒绝。工作台只接受来自当前编辑器且版本连续的修改。等到已有保存结束，再核对文档、版本和输入法状态。此时如果用户再次按了保存或切走标签，就重新取一次边界。仅由自动保存发起的请求维持自动保存的限制。编辑被拒绝后停止续订定时器，等待新的编辑或用户明确处理。

关闭前的磁盘检查和整个项目的保存都可能跨过多次输入。检查返回时和复核先前检查过的标签时，先查看原生队列，再查看宿主的待写请求与输入法状态。新输入需要再次写回，组合态或外部冲突则保留标签。插件请求关闭时，若原生回调本身还在等待这个请求，返回忙碌以免互相等待。

## 考虑过的备选方案

按文本框变化计数会把搜索和筛选也当成编辑。固定等待几十毫秒无法证明插件已完成写回。阻塞窗口线程又会阻止同一线程执行写回。

## 后果

失败时显示提示，保留未保存状态。等待有超时，关闭视图时释放等待资源。宿主能确认回调及已经接收的请求，无法预测插件在回调返回以后自行安排、尚未发给宿主的异步编辑。内部进程协议的两端要一起升级。

## 验证

在仓库根目录运行 `./scripts/desktop/desktop-go.sh test -race -tags dev ./internal/nativeplugin ./internal/pluginbackend ./internal/pluginview`，再运行 `./scripts/desktop/desktop-go.sh test -race -tags dev -run '^TestNativeCustomEditor' ./internal/workbench`。检查保存前的写入、后续输入、拒绝、超时、关闭和输入法组合态。

## 适用范围

- `desktop/internal/nativeplugin/editor_save.go`
- `desktop/internal/pluginbackend/editor_writes.go`
- `desktop/internal/workbench/custom_editor_save.go`
- `desktop/internal/workbench/custom_editor_save_test.go`
- `desktop/internal/workbench/custom_editor_close_test.go`
