# Agent 笔记：本地历史按观察顺序写入

状态：已实现

## 先说结论

桌面端按工作台收到事件的顺序写本地历史。同一段文本可能既是上一次写入的结果，也是下一次写入前的旧内容。查看是谁写了这段文本，要核对修改后的快照。

## 问题

外部程序写入 `other`，随后 Lithe 的 Git 操作把它替换为 `lithe`。两次重新加载各自启动后台写入。如果第二次抢先记录旧内容 `other`，Rust Core 会把随后到达的相同文本当作重复快照跳过。于是历史里可能只留下用户替换 `other` 的记录。[Issue #2657](https://github.com/1lck/Lithe-IDEA/issues/2657)

## 决策

每个项目按入队顺序执行本地历史的记录和重命名任务。一个事件的快照全部处理完，再启动下一个任务。每个任务保留发起操作的身份和设置，开始执行时单独计时。Core 继续负责快照规划和相邻内容去重。

## 考虑过的备选方案

延长测试等待只能等到已经安排的写入完成。它无法恢复被去重的快照。取消 Core 去重则会给正常的连续操作留下重复条目，仍可能打乱历史顺序。

## 后果

历史可以保留外部修改和用户操作各自的写入者。慢写入会推迟同一项目的后续历史任务，窗口线程仍可处理输入。关闭项目时会等已登记的写入完成。

## 验证

`scripts/desktop/desktop-go.sh test ./internal/workbench -run '^TestLocalHistory(WritesFinishInObservationOrder|TellsAnOperationsWriteFromAnotherPrograms)$' -count=12`。第一个用例暂停第一笔写入，检查后一笔是否等待。第二个用例实际改写文件，检查两次重新加载后的文本和写入者。

## 适用范围

`desktop/internal/workbench/local_history.go` 的后台记录和重命名任务，以及由 `desktop/internal/workbench/document_host_writes.go` 交给它们的磁盘变化。
