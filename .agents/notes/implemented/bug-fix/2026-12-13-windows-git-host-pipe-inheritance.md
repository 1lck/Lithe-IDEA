# Agent 笔记：Windows 上 Git 已退出却被判为清理超时

状态：已实现

## 先说结论

Windows 0.8.33 启动后约 2 秒，后台 Git 读取（`git.status`、`git.watchContext` 等）会同时报 `Git process cleanup did not complete within its deadline`，Git 自己给出的退出码也被丢掉（[#3067](https://github.com/1lck/Lithe-IDEA/issues/3067)）。原因是 Git 输出管道的写端在一个很短的时间窗里可以被继承：同一进程里别的代码恰好在这时启动程序，就会把写端带走。只要那个程序还活着，管道就收不到 EOF（End Of File，读端得知“写端已全部关闭”的信号）。

现在 Core 的 `git-host` 在 Windows 上换了判定“输出读完”的条件：Git 和它启动的所有子进程都已结束、管道里已有的数据也读完了，就算完成，不再要求所有写端都关闭。桌面端同时把启动和文件监听触发的状态读取失败改记为后台失败，不再记成“用户操作失败”。开发者需要记住：Windows 上只要用了可继承句柄，就要假设别人随时可能把它带走；完成判定只能建立在“我们自己的进程树已经结束”上。

## 问题

### 现象

- 报告者用的是 Windows 11 x86_64 和 Git 2.54.0。4 次启动里有 3 次，启动约 2 秒后两条后台 Core 请求同时失败，`duration_ms` 稳定在 2028～2086。`exit_code` 为 0 或 1（`check-ignore` 没有匹配时本来就返回 1）。
- 波及的命令有 `rev-parse --absolute-git-dir`、`rev-parse --show-toplevel`、`check-ignore --stdin -z` 和 `status --porcelain=v2`。启动时读到的工作区状态被丢掉，要手动刷新才恢复。
- 窗口把这次后台读取记成了 `User operation git_status failed`。
- 0.8.31 和 0.8.32 没有这个现象。

### 原因

0.8.32 固定的 Core 是 `0dfed6ae`，0.8.33 是 `4977930`。这之间的 Core #327 让 Windows 上的 `git-host` 不再通过 `std::process::Command` 启动 Git，改为自己调 `CreateProcessW`、自建命名管道：

- `OverlappedPipeReader::new_pair` 把子进程要用的写端建成可继承，直到 `spawn` 在 `CreateProcessW` 之后才关闭父进程这一份。
- `PROC_THREAD_ATTRIBUTE_HANDLE_LIST`（只让列出的句柄被这一个子进程继承的白名单）只约束了我们自己启动的 Git。同一时刻，其他线程用 `std::process::Command` 启动程序时，调用的是不带白名单的 `CreateProcessW(bInheritHandles=TRUE)`，会继承当前进程所有可继承句柄，包括 Git 管道的写端。
- #327 之前，git-host 也走 `std::process::Command`，与这些启动共用 Rust 标准库内部的 `CREATE_PROCESS_LOCK`，所以不会互相带走句柄。改成直接调用后，这把锁就保护不到 git-host 了，而它是私有的，我们没法去拿。
- Core 里 `workspace` 的 WSL 和容器探测、`lsp-transport` 等都用 `std::process::Command`，启动阶段和后台 Git 读取高度重叠。被继承的写端在那个程序退出前一直开着；根进程退出后过了 `PIPE_DRAIN_TIMEOUT`（2 秒），运行就被判为 `Failure::Cleanup`，Core 再把它转成 `process_failed`。

上述原因是根据代码、版本差异和日志时序推断的。确定性的回归测试模拟了“写端被外部持有”这个结果，但截至本文，还没有在报告者的 Windows 机器上抓到具体是哪个外部进程持有了句柄。

## 决策

### Core：Windows 上“输出读完”的条件

`rust/crates/git-host/src/lib.rs` 的运行循环里，根进程已退出、管道还没有 EOF 时，先等一个轮询间隔（正常退出在这段时间内就能读到 EOF，不会多出查询），然后调用 `Spawned::tree_ended`：

1. 查询 Git 的 Job Object（Windows 把一组进程绑在一起管理的内核对象；它不允许成员脱离，所以 Git 启动的所有子孙进程都在里面）是否已经没有存活进程。
2. 如果 Job 已空，说明能写这条管道的进程都已结束。管道写入是同步的，它们写出的字节都已经进了管道缓冲区。于是把管道读到没有新数据为止，再用 `release_held_pipes` 把这两条流当作已结束，返回 Git 的退出码和完整输出。
3. 这种情况记一条 debug 事件 `vcs.host.held_pipe_skipped`，带 `streams`（stdout、stderr 或 both）和 `wait`（从 Git 退出到判定完成的耗时）。它说明泄漏发生过并且已被容忍，不是失败。

顺序必须是“先确认 Job 已空，再读完缓冲区”。反过来的话，最后一次写入可能正好落在“读完”和“确认 Job 已空”之间，被漏掉。

以下情况保持原有行为：

- Job 里还有进程，例如 Git 的 helper 还持有管道并可能继续写：照旧等到截止时间，判 `Failure::Cleanup`，并结束整棵进程树。
- Job 查询本身失败：本次运行不再查询，退回截止时间逻辑，并以 `vcs.host.cleanup_failed`（`stage=tree_query`）记录。
- Unix：`tree_ended` 总是返回 `false`。进程组可以被 `setsid` 脱离，组空了也不能断定没有写者；Unix 管道是 close-on-exec，不会被其他启动带走。

### 正确做法

- 判定子进程输出是否完整，依据是“自己的进程树是否已经结束”。在 Windows 上，进程树就是禁止脱离的 Job。
- 需要可继承句柄时，假设它在可继承期间可能被任何并发启动带走，并保证这种情况不会让结果出错。

### 不要这样做

- 不要把 `PIPE_DRAIN_TIMEOUT` 调大，也不要在 `Failure::Cleanup` 时直接相信退出码、照样解析输出。前者每次泄漏还是要等满超时；后者在 Git 的 helper 真还在写时，会把截断的输出当成完整结果，违反[Git 执行与项目控制台](../architecture/2026-09-12-git-execution-and-project-console.md)的约束。
- 不要用“根进程已退出”代替“Job 已空”。helper 可能比 Git 本身活得久，并且还在写同一条管道。

### 桌面端：失败按触发来源记录

`desktop/internal/workbench/git.go` 的 `readGit` 新增 `userAsked` 参数：

- `loadGit` 触发的读取（打开项目后的第一次读取、文件监听、单飞补读）失败时，记 `app.background.operation_failed`。
- `reloadGit` 触发的读取（用户点刷新、Git 写操作后的重读）失败时，仍记 `app.notification.operation_failed`。

Git 视图的错误状态和通知不变。不做自动重试：根因修复后这类失败不应再出现，重试反而会掩盖以后的同类回归。

## 考虑过的备选方案

### 回退 Core #327，恢复用 `std::process::Command` 启动

改动最小，而且 0.8.32 已经验证过。没有采用，因为会丢掉 #327 带来的 Windows 启动开销改进，而且只能防住 Rust 标准库的并发启动，防不住 Go 运行时、Viva 和第三方 DLL 发起的启动。它保留为应急回退方案。

### 缩短可继承时间窗，或让 Core 的所有启动点共用一把锁

能直接减少泄漏。没有采用：时间窗只能缩小，不能消除；标准库的锁是私有的，没法共用；其他运行时和 DLL 也覆盖不到。泄漏总会发生，所以完成判定本身必须能容忍它。

### 桌面端对后台读取失败自动重试

用户不用手动刷新。没有采用，原因见上文。

## 后果

- 收益：写端被外部持有时，Git 读取在根进程退出后约一个轮询间隔内正常结束，不再等满 2 秒后失败；退出码和输出完整保留。启动时的后台读取失败不再被记成用户操作失败。
- 收益：`vcs.host.held_pipe_skipped` 让现场可以观察泄漏是否仍在发生、发生得多频繁。
- 代价：根进程退出后、EOF 还没到时，每轮循环多一次 `QueryInformationJobObject` 查询。只在退出超过一个轮询间隔仍无 EOF 时才会查询，正常路径不受影响。
- 代价：外部进程继承到的管道句柄会一直留在它那里，直到它退出；只多占一个句柄，不影响正确性。

## 验证

Core（`rust/crates/platform-tests/tests/platform/process_tree.rs`，在 Core 检出中按它的 CONTRIBUTING 运行）：

- `output_pipes_held_outside_the_tree_do_not_fail_a_finished_child`（Windows）：fixture 写出输出（含超过管道缓冲区的 1 MiB），把自己的 stdout/stderr 句柄复制进一个外部进程后退出。要求没有失败、退出码为 0、输出一字节不少，并在 1 秒内完成。修复前应在约 2 秒后得到 `Failure::Cleanup`。
- `a_helper_that_keeps_the_output_open_after_the_child_exits_fails_cleanup_and_ends`（所有主机）：fixture 留下继承管道的子进程后退出，要求仍然得到 `Failure::Cleanup`，并且子进程被结束。
- `runs_finish_while_another_thread_starts_programs`（Windows，`#[ignore]`）：另一个线程持续用 `std::process::Command` 启动程序，同时连续运行 200 次快速退出的 fixture，要求全部成功。这个用例依赖时序，只在需要时运行（`cargo test -p lithe-platform-tests -- --ignored runs_finish_while`），用于在真机上对比修复前后。

桌面端（`desktop/internal/workbench`）：

- `TestGitStatusFailureNamesWhoAskedForTheRead`：`loadGit` 的读取失败只记一次后台失败；`reloadGit` 的读取失败只记一次用户操作失败。修改前，前者失败。

```bash
scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run 'TestGitStatus'
node scripts/desktop/validate-pins.mjs
./scripts/agent-notes/verify-agent-notes.sh
```

Windows 实机验收：安装用新 Core 打出的包，打开约 4000 个受版本控制文件的普通仓库，连续冷启动至少 10 次。`vcs/git.log` 和 `app/core.log` 里不应出现 `Git process cleanup did not complete within its deadline`；详细诊断打开时，可以用 `vcs.host.held_pipe_skipped` 的出现次数确认泄漏发生过并已被容忍。

## 适用范围

- `desktop/internal/workbench/git.go`
- `desktop/internal/workbench/git_order_test.go`
- `scripts/desktop/build-desktop-core.sh`
- Core 仓库的 `rust/crates/git-host/src/lib.rs`、`rust/crates/git-host/src/failure_log.rs`、`rust/logging/events/vcs.json`、`rust/crates/platform-tests/src/bin/lithe-platform-fixture.rs` 和 `rust/crates/platform-tests/tests/platform/process_tree.rs`，以 [Lithe-core-rust](https://github.com/Lithe-IDEA/Lithe-core-rust) 当前固定的修订为准。
