# Agent 笔记：Git 历史分页与进程结束分开判断

状态：已实现

## 先说结论

一次 Git 历史请求只取一页。Core 会保留读取位置和进程，供下一次翻页使用。排查 [#3600](https://github.com/1lck/Lithe-IDEA/issues/3600) 这类告警时，先看分页请求的结果，再看进程为何结束。

## 问题

游标闲置两分钟后，Core 主动结束进程。Windows 上退出码可能为 1，与 Git 自行失败相同。另一种情况发生在读页中。即使标准输出已经关闭，主进程仍可能运行，后代也可能占着标准错误的管道。此时无期限等待会使取消失效。

## 决策

Core 在等数据、进程退出和读线程结束时检查同一页的期限。保留最先观察到的错误，再用独立的有限时间清理进程树和管道。已交付的页面不再受旧请求的期限影响。

关闭管道后立即检查进程是否已经退出。仍需等待时从 0.1 毫秒开始逐次加倍，最长等 10 毫秒再检查。每次等待都受剩余期限限制。这样快速退出的进程无需多等一个完整的轮询间隔。

桌面端在上下文结束时通知 Core 取消。收到取消或超时响应后，若上下文已结束，就返回上下文的错误。因此工作台到期时，Core 可以记录取消，桌面端仍返回 `context.DeadlineExceeded`。

## 考虑过的备选方案

延长空闲时间只会推迟误报。忽略所有退出码 1 会漏掉 Git 自行失败。只在请求返回后检查取消也解决不了等待期间的阻塞。

## 后果

命令计时包含两页之间的等待时间。开启详细诊断后，按操作、仓库和时间核对 `git.historyPage` 与 `git log`，同时看关闭原因和退出状态。清理消耗少量额外时间，清理失败另记告警。

## 验证

运行 `TestGitHistoryCancellationAfterOutput`，核对显式取消和上下文到期的返回值、请求记录与命令记录。打开大仓库的历史后停在第一页，等待空闲回收。首屏应保持可用，翻页应接上原来的提交。再切仓和刷新，检查日志没有把主动关闭记成 Git 失败。

用 `BenchmarkCoreCommand/GitHistoryPage/100` 对比读页和关闭游标的总耗时。这个基准每轮读完第一页就关闭游标。出现退化时分开测量这两步。

## 适用范围

- `desktop/internal/core/client.go`
- `desktop/internal/core/gitlog_test.go`
- `desktop/internal/workbench/git_log_cursors.go`
- `scripts/desktop/build-desktop-core.sh`
- [Core 的历史会话](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/crates/git/src/history.rs)
