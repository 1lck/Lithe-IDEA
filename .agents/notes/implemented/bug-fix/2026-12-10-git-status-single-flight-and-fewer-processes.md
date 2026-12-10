# Agent 笔记：Git 状态读取单飞，并减少每次读取启动的 Git 进程

状态：已实现

## 先说结论

Windows 上，Agent 改完文件、提交或推送后，提交页的变更列表要等几秒才显示最新状态，点刷新按钮也一样慢（[#2864](https://github.com/1lck/Lithe-IDEA/issues/2864)）。原因有两层：一是同一项目可以同时跑好几次状态读取，新读取开始后旧读取的结果直接丢掉，旧读取的 Git 进程却照样跑完；二是一次读取要串行启动好几个 Git 进程，而 Windows 上每启动一个进程都很贵。

现在桌面端的状态读取是单飞的（single-flight，同一项目同一时间只有一个读取在跑，期间的自动请求合并成它之后的一次补读）；用户刷新和 Lithe 自己的 Git 写操作会取消在跑的读取、立即重读。Core 的 `git.status` 从 4 个 Git 进程减到 2 个，`git.operationState` 不再额外扫描一遍工作区。

开发者以后需要注意：`loadGit` 只表示“可能有变化”，有读取在跑时不会立即开始新读取；需要立即看到写后状态时用 `reloadGit`。

## 问题

### 现象

报告者在 0.8.31 上用 Agent 编辑、提交、推送。0.8.31 已包含 [#2797](https://github.com/1lck/Lithe-IDEA/issues/2797) 的修复，工作区文件变化会触发读取，所以问题不是“不刷新”，而是“刷新太慢”：从改动发生到列表更新要数秒，手动刷新也一样。

### 原因一：读取会重叠，结果被丢弃，进程不会停

- `readGit`（`desktop/internal/workbench/git.go`）每次开始都把项目的读取编号（generation）加一。`setGit` 只接受编号最新的结果，旧结果直接丢掉。这条规则来自 [Git 状态的旧请求不能覆盖新结果](2026-11-15-git-status-request-order.md)。
- 丢掉的只是结果。旧读取的 Git 进程没有被取消，会一直跑完。
- 工作区变化的 2 秒间隔从上一次读取**开始**算，不等上一次读取完成。元数据变化（Agent 执行 `git add`、`git commit`）只防抖 150ms，不受间隔限制。
- 后果：一旦单次读取比两次触发的间隔长，每个结果到达时都已经过期，被丢掉。列表要等写入完全停下、最后一次读取跑完才更新。点刷新按钮也只是再开一个读取，它会作废正在跑、本来快出结果的那次读取，重新从头等一整轮。

### 原因二：一次读取串行启动多个 Git 进程

Core 的 `git.status` 原来依次运行：

1. `rev-parse --show-toplevel`，确定仓库根；
2. `branch --show-current`，读当前分支；
3. `status --porcelain=v2 -z --untracked-files=normal`，读变更；
4. 有整体未跟踪的目录时，再运行 `ls-files --others`；
5. `rev-list --left-right --count @{upstream}...HEAD`，算领先和落后的提交数。

状态发布以后的连带读取里，`git.operationState` 为了找冲突路径，又跑了一遍完整的 `git status --porcelain`，这又是一次工作区扫描。

Linux 上启动一个 Git 进程约 1ms，所以感觉不到。Windows 上，git-host 每启动一个进程都要做这些事：扫描 PATH、以挂起状态创建进程、建 Job Object、给全系统线程拍快照找到主线程再恢复它、按 10ms 间隔轮询输出。PATH 里找到的 `Git\cmd\git.exe` 只是启动器，还会再拉起 `mingw64\bin\git.exe`。所以进程数量直接决定一次读取的耗时。

### 本次不处理的部分

下面几项同样会让 Windows 刷新变慢，但范围更大，各自单独建了 Issue：

- 每次发布状态都会重新做一遍嵌套仓库发现（`workspace.repositories`）：没有深度和目录数上限，每层还要起一个 `git check-ignore`（[#2889](https://github.com/1lck/Lithe-IDEA/issues/2889)）。
- git-host 在 Windows 上每个进程的固定开销：全系统线程快照、10ms 轮询（[#2890](https://github.com/1lck/Lithe-IDEA/issues/2890)）。
- 状态读取设置了 `GIT_OPTIONAL_LOCKS=0`，git 不会把刷新后的索引写回，stat 过期的条目每次都要重新哈希；3000 个文件的仓库本机实测约 8.8ms 对 3.2ms（[#2891](https://github.com/1lck/Lithe-IDEA/issues/2891)）。
- `git push` 只写 `.git/refs/remotes/...`，不在元数据监听范围内，推送后分支的领先计数不会自动更新（[#2892](https://github.com/1lck/Lithe-IDEA/issues/2892)）。

## 决策

### 一、桌面端：状态读取单飞

#### 两类请求

| 请求 | 入口 | 有读取在跑时 |
| --- | --- | --- |
| 自动读取：只知道“可能有变化” | `loadGit`：工作区和元数据监听、窗口激活、文件树和插件写文件之后、打开项目 | 不开新读取，只记下“需要补读”（`gitReadFlight.pending`）。在跑的读取照常发布结果；它结束时如果需要补读，立刻开始一次 |
| 重读：用户要求，或 Lithe 自己改了仓库 | `reloadGit`、`reloadGitWithStatus`：用户点刷新、Lithe 执行 Git 写操作之后 | 取消在跑的读取（取消它的 context，Core 结束对应的 Git 进程），立即开始新读取 |
| 安全模式 | `loadGit` 在 `p.safeMode()` 时（`applyProjectTrust` 撤销信任） | 同重读：取消在跑的读取，同步显示安全模式，不启动 Git |

- 任何读取一开始，就清掉 `pending`：它晚于此前所有请求开始，覆盖了它们。
- 在跑的自动读取发布的结果，不会比界面当前显示的更旧：它开始于界面上那次结果之后。分支或同步在这期间发布了更新的状态时，读取编号照旧会把它挡掉。所以列表只会向前更新，不会倒退。
- 读取编号的规则不变。分支、删除分支和同步在写入后自行取号并读取（`branch.go`、`branch_delete.go`、`gitsync.go`），不参与单飞。它们发布后，在跑的 `readGit` 结果仍会因编号过期被丢掉；丢掉时照样结束单飞并执行补读。

#### 状态与完成钩子

- `project.gitRead`（`gitReadFlight`）记录在跑读取的编号、它的取消函数和 `pending`，只在窗口线程读写，不需要锁。
- `readGit` 的结果应用到界面时，最后执行 `gitReadFinished`（`defer` 写在最前面，所以最后运行）：补读在本次结果发布之后才取号，不会把它挡掉。
- `gitReadFinished` 只在这次读取仍是记录中的在跑读取时生效；被取消的旧读取晚到时编号对不上，什么也不做。生效时依次：清掉记录；记下读取**完成**的时间 `p.observe.readAt`；有 `pending` 就补读一次；调用 `scheduleGitObservation`，让等待中的工作区变化继续往下走。
- 回滚完成等待（`finishGitStatusRead`）不改。被重读取消的读取，会在 `finishGitStatusRead` 里等取代它的读取完成，回滚用那次结果。

#### 工作区读取的节奏

- 工作区变化的 2 秒间隔改为从上一次读取**完成**算起。
- 有读取在跑时，`scheduleGitObservation` 不开始“等工作区安静”的计时，留着 `worktree` 标记，由完成钩子重新调度。
- 元数据变化仍然不受间隔限制：它经过 `loadGit` 变成 `pending`，在跑的读取一结束就补读。
- 后果：一次读取要 D 秒时，持续写入期间每 D+2 秒读一次，同一时间最多一个读取，每次读取都能发布。单次改动的延迟不变：工作区静默 200ms 后读，前提是上一次读取至少在 2 秒前已经完成。

#### 正确做法

- 新的监听入口、或者“文件可能变了”的地方：调用 `loadGit`、`observeWorktreeChange` 或 `refreshIndexingForChangedFiles`，由单飞和节奏决定什么时候读。
- Lithe 自己执行 Git 写操作后，需要列表反映写后状态：调用 `reloadGit` 或 `checkoutWritten`。

#### 不要这样做

- 不要在监听回调里调用 `reloadGit`。持续不断的事件会一次次取消在跑的读取，又回到永远读不完的状态。
- 不要为了“马上看到”绕过 `readGit`，直接调用 `kernel.GitStatus` 再 `setGit`。这会跳过单飞，读取又会重叠。

### 二、Core：减少每次读取启动的 Git 进程

在 Lithe-core-rust 中修改（`fix/issue-2864-git-status-processes`）。响应结构不变，不涉及契约和 fixture。

#### `git.status`（`rust/crates/git/src/status.rs`）

- `status` 加上 `--branch --ahead-behind`，由 `branch_headers` 从头部记录取值：
  - `# branch.head` 给出分支；
  - `# branch.ab +A -B` 给出领先 A、落后 B，没有这一行（无上游、上游已删除、未出生分支）时为 0/0；
  - 只读开头的头部记录，遇到第一条变更记录就停：重命名的原路径是单独一条记录，`# branch.head release` 这样的文件名会被当成头部。
- `# branch.head` 为 `(detached)` 时含义不唯一：HEAD 分离和名为 `(detached)` 的分支都打印这个值；分离在某个标签上时，Git 还会打印与标签同名的分支的领先、落后计数。所以只在这时再运行一次 `branch --show-current`：有分支名就用它并保留计数，没有就返回原来的 `"detached"` 和 0/0。
- 删除 `branch --show-current` 和 `tracking_counts` 里的 `rev-list`。`--ahead-behind` 显式写上，不受用户 `status.aheadBehind` 配置影响。Core 要求 Git 2.31 以上，这个参数从 2.17 起就有。
- `parse_status` 本来就跳过 `#` 开头的记录，解析变更的逻辑不用改。
- 保留 `rev-parse --show-toplevel`：它负责判断“不是仓库”并给出仓库根。
- 结果：没有整体未跟踪目录时，从 4 个进程降到 2 个；有时从 5 个降到 3 个。HEAD 分离时多一个 `branch --show-current`，仍少一个。

#### `git.operationState`（`rust/crates/git/src/preflight.rs`）

- 把完整的 `git status --porcelain` 换成 `git ls-files --unmerged -z --full-name -- :/`：它只读索引，不扫描工作区。每个冲突路径对应 1～3 条暂存阶段记录，现有的排序加去重正好合并它们。
- `:/` 不能省：从子目录调用时，不带 `:/` 一条也列不出来。
- 加全局选项 `--no-literal-pathspecs`：继承了 `GIT_LITERAL_PATHSPECS=1` 时，Git 把 `:/` 当成文件名，冲突一条也列不出来，命令仍然成功。
- 顺带修正一个缺陷：不带 `-z` 的 `status --porcelain` 会给含空格的路径加引号，原来返回的冲突路径是 `"other/a b.txt"`（带引号）。现在返回原始路径。
- `operation_state` 的内部调用方（`commits.rs`、`patch_exchange.rs`、`preflight.rs` 的 `resolve_operation`、`rebase_session.rs`、`rewrite.rs`）只用 `kind` 和冲突路径是否为空，没有去引号的处理。

### 本机测量（Linux，Lithe 仓库，5315 个已跟踪文件，每条命令 20 次平均）

| 读取 | 原来 | 现在 |
| --- | --- | --- |
| `git.status` | 4 个进程，约 10.1ms（`rev-parse` 1.2、`branch` 1.4、`status` 6.2、`rev-list` 1.3） | 2 个进程，约 7.9ms（`rev-parse` 1.2、带头部的 `status` 6.7） |
| `git.operationState` 的冲突路径 | `status --porcelain` 约 6.5ms，一次工作区扫描 | `ls-files --unmerged` 约 1.7ms，只读索引 |

Windows 上每个进程的固定开销大得多，节省的比例更高；本机没有 Windows 环境，Windows 耗时待在打包后的应用上测量。

## 考虑过的备选方案

### 只取消被取代的读取，不做单飞

它改动最小，也能让 Git 进程不再堆积。但持续触发时，每次读取都会被下一次取消，仍然一个结果都发布不出来，饿死的问题还在。所以只在重读时取消。

### 所有读取全部串行，包括用户点刷新

它最简单。但 2026-11-15 的 Note 已否决过：用户点刷新后，要先等一次可能已经过时的读取跑完。现在只让自动读取单飞，重读仍然立即开始，并取消旧读取。

### 重读不取消旧读取，只让它的结果过期

和原来一样，旧读取的 Git 进程继续和新读取抢 CPU 和磁盘，Windows 上点刷新照样慢。取消读取是安全的：状态读取只读，取消后的错误被读取编号挡掉，已有的“用户取消”日志豁免覆盖它。

### 加大工作区间隔或防抖

它能少读几次，但单次读取照样慢，手动刷新也照样慢，治标不治本。

### 在 Core 里缓存状态结果，或依赖 fsmonitor

缓存需要一套可靠的失效规则，和监听事件重复。fsmonitor（Git 的文件系统监视守护进程）取决于用户仓库的配置，和安全模式不运行仓库程序的规则冲突。两者都不在本次范围内。

## 后果

- 收益：持续写入时每次读取都能发布，列表跟着更新；点刷新会立即开始，并停掉过时读取的 Git 进程；每次刷新少启动 3 个 Git 进程，少一次工作区扫描。
- 代价：`loadGit` 的调用方（文件树的重命名、复制、粘贴，插件写文件，远程文件操作，日志刷新，打开项目）在有读取在跑时，写后状态最多晚一个在跑读取的剩余时间；界面不会倒退。持续写入时读取周期从“每 2 秒开一个、但都被丢掉”变成 D+2 秒。
- 测试：`TestGitStatusLatestRequestWins` 等用两次 `loadGit` 制造并发读取的测试，第二次改为 `reloadGit`，因为自动读取不再重叠。`TestFileGitMenuDiffRollbackRejectsSupersededStatus/newer-diff` 依赖“被取代的读取在用户重新加载 Diff 之后才结束”，这只会在分支或同步发布状态时发生（重读会立即取消旧读取），所以改用同样的发布方式。
- Core 改动基于 Core #313 之前的提交 `84072fe5`：#313 改了本地排除规划的契约和夹具，桌面端还没有接入（[#2893](https://github.com/1lck/Lithe-IDEA/issues/2893)），固定修订越过 #313 时 `TestGitLocalExcludePlanMatchesCoreFixture` 会失败。本次的 Core PR 合入后，桌面端要等 #2893 接入后才能把固定修订升到 Core main。
- 回退：桌面端和 Core 两部分可以分别回退。桌面端回退不影响 Core；Core 回退只需把固定修订改回去。

## 验证

桌面端（`desktop/internal/workbench`）：

- `TestGitStatusObservationReadsWaitForTheRunningRead`：在跑读取期间多次 `loadGit`，在跑读取的结果照常发布，之后只多一次补读。修改前失败（结果被丢弃）。
- `TestGitStatusReloadStopsTheRunningRead`、`TestGitStatusSafeModeStopsTheRunningRead`：重读和进入安全模式会取消在跑读取的 context。修改前失败。
- `TestGitStatusReadsAWorkingTreeChangeReportedDuringARead`：读取期间报告的工作区变化，在读取结束后被读到，不会丢。修改前后都通过。

Core（`rust/crates/core/src/tests/git_workspace_commit.rs`）：

- `git_status_reads_the_branch_and_tracking_counts_with_the_status`：只启动 `rev-parse` 和 `status`。修改前失败。
- `git_operation_state_lists_conflicts_from_the_index`：从仓库根和子目录取冲突路径，含空格和中文文件名，且不运行 `status`；`ls-files` 带 `--no-literal-pathspecs`。修改前失败。
- `git_status_reports_the_branch_and_tracking_counts_of_each_checkout_state`：未出生分支、无上游、同步、领先、落后、分离 HEAD、中文分支名、上游已删除，原有状态修改前后都通过；评审后补的三个状态（分离在与分支同名的标签上、名为 `(detached)` 的分支、原路径像头部记录的重命名）在评审修复前失败。

```bash
scripts/desktop/desktop-go.sh test ./internal/workbench -run '^(TestGitStatus|TestWorktree|TestFileGitMenuDiffRollback|TestRollbackStatus)'
scripts/desktop/desktop-go.sh test ./internal/core/... ./internal/workbench/...
./scripts/desktop/verify/verify-runtime-bundle-immutability.sh
./scripts/agent-notes/verify-agent-notes.sh
```

Core 的测试在 Core 检出中按它的 CONTRIBUTING 运行，例如 `cargo test --manifest-path rust/Cargo.toml -p lithe-core --lib git_`。无头测试只证明单飞、取消和节奏的接线；Windows 上的实际耗时需要在打包后的应用上测量。

## 适用范围

- `desktop/internal/workbench/git.go`
- `desktop/internal/workbench/git_observation.go`
- `desktop/internal/workbench/app.go`
- `desktop/internal/workbench/git_order_test.go`
- `desktop/internal/workbench/git_worktree_observation_test.go`
- `desktop/internal/workbench/git_rollback_status_test.go`
- `scripts/desktop/build-desktop-core.sh`
- Core 仓库的 `rust/crates/git/src/status.rs`、`rust/crates/git/src/preflight.rs` 和 `rust/crates/core/src/tests/git_workspace_commit.rs`，以 [Lithe-core-rust](https://github.com/Lithe-IDEA/Lithe-core-rust) 当前固定的修订为准。
