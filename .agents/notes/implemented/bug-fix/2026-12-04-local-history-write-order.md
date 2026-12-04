# Agent 笔记：本地历史按观察顺序写入

状态：已实现

## 先说结论

桌面端按工作台收到事件的顺序写本地历史。同一段文本可能既是上一次写入的结果，也是下一次写入前的旧内容。查看是谁写了这段文本，要核对修改后的快照。

## 问题

外部程序写入 `other`，随后 Lithe 的 Git 操作把它替换为 `lithe`。两次重新加载各自启动后台写入。如果第二次抢先记录旧内容 `other`，Rust Core 会把随后到达的相同文本当作重复快照跳过。于是历史里可能只留下用户替换 `other` 的记录。[Issue #2657](https://github.com/1lck/Lithe-IDEA/issues/2657)

## 决策

写入顺序按快照存储目录登记。工作台记录、重命名、Git 或删除前的批量快照，以及设置窗口的清空操作共用这个顺序。清空成功时，更早提交的快照已删除，更晚提交的写入仍能保存。取消排队中的清空会立即返回，后续写入仍要等前一笔结束。Core 继续负责快照规划和相邻内容去重。

## 考虑过的备选方案

延长测试等待只能等到已经安排的写入完成。它无法恢复被去重的快照。取消 Core 去重则会给正常的连续操作留下重复条目，仍可能打乱历史顺序。

## 后果

历史可以保留外部修改和用户操作各自的写入者。慢写入会推迟同一项目的后续历史任务，窗口线程仍可处理输入。关闭项目时会等已登记的写入完成。

删除前的批量快照轮到写盘时才开始计算 20 秒限时。排队时取消整个删除操作会保留文件。

## 验证

`scripts/desktop/desktop-go.sh test ./internal/workbench -run '^TestLocalHistory(WritesFinishInObservationOrder|TellsAnOperationsWriteFromAnotherPrograms|ClearKeepsOnlyWritesRequestedAfterIt)$' -count=12`。第一个用例暂停第一笔写入，检查后一笔是否等待。第二个用例实际改写文件，检查两次重新加载后的文本和写入者。第三个用例在旧写入暂停时先取消一次清空，再确认一次清空，并核对最终只保留新写入。

`TestLocalHistoryBatchHasItsFullTimeoutAfterWaiting` 用虚拟时钟让删除前快照排队 21 秒，再放行并读取磁盘快照。`TestLocalHistoryCancelledDeletionKeepsTheFile` 检查取消排队中的永久删除后文件仍存在。

## 适用范围

`desktop/internal/workbench/` 下的 `local_history.go`、`local_history_settings.go` 和 `local_history_snapshot.go`，以及由 `document_host_writes.go` 交给本地历史的磁盘变化。
