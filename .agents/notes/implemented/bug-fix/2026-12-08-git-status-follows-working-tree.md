# Agent 笔记：Git 状态跟随工作区文件变化实时刷新

状态：已实现

## 先说结论

提交工具窗口的变更列表（Changes）以前只在 Git 元数据变化或 Lithe 自己执行 Git 操作后刷新。在编辑器里保存文件、或者外部程序改文件，都不会写 `.git`，所以列表一直不变，必须手动点刷新（[#2797](https://github.com/1lck/Lithe-IDEA/issues/2797)）。

现在工作区里任何不在 `.git` 下的文件变化都会请求一次 Git 状态读取：前台和后台一样实时。窗口重新激活时还会补读一次，兜住监听漏报。

读取有节奏控制：单次改动在工作区静默 200ms 后立即读；持续或周期性写入时，从上一次读取完成起至少隔 2s 再读。所以构建、运行中的程序写日志，最多每 2s 读一次；Git 元数据变化不受这个间隔限制。

## 问题

`git_observation.go` 只监听 Git 目录、共享 Git 目录和 `refs/heads`，Core 的 `git.classifyMetadataChanges` 把工作区路径归为 `other`，表示“由工作区监听负责”。但工作区监听（项目文件夹的递归监听、Linux 按目录的监听、远程工作区的主机监听）只把变化交给项目树、搜索和索引，没有交给 Git 状态。

编辑器保存完成后也只刷新了当前文件的 gutter（行号旁的差异标记）和 blame，没有刷新状态。窗口激活（`OnActivate`）只处理更新检查和 Agent 记录同步。结果是：改动普通文件后，提交页的文件树永远不会自己更新，三个平台都一样，不只是问题报告里的 Windows。

## 决策

### 变化从哪里进来

所有工作区变化都经过同一个钩子 `refreshIndexingForChangedFiles`：递归监听、Linux 目录监听、远程主机监听和编辑器保存都调用它。它原来只在 `.gitignore` 变化时读一次状态，现在对任何不在 `.git` 下的路径调用 `observeWorktreeChange`。另外三处监听报告丢事件（Resync）时，也请求一次读取，因为丢失的变化可能改变了状态。

窗口激活时，`resumeGitObservation` 给当前显示的项目请求一次读取。监听在网络盘、WSL 路径等卷上可能漏报，激活是用户“回来看”的时刻，这次读取是兜底，不代替实时监听。

### 读取的节奏

工作区变化不直接调用 `loadGit`，而是进入已有的观察调度 `scheduleGitObservation`，同一时间只跑一轮。只有工作区变化时，这一轮等待“工作区安静”再读：

- 从最后一次变化起静默 `gitWorktreeQuiet`（200ms）就读。保存和它随后到达的监听事件（macOS FSEvents 延迟 50ms，Windows 即时）落在同一个窗口里，只读一次。
- 距上一次读取**完成**至少 `gitWorktreeInterval`（2s）。程序每 500ms 写一次日志时，每次写之间都满足静默条件；如果只有静默规则，就会每 500ms 读一次。有读取在跑时不开始等待，读取完成后再调度（2026-12-10 起，见 [Git 状态读取单飞](2026-12-10-git-status-single-flight-and-fewer-processes.md)）。
- 一直不安静的工作区，从开始等待起最多等一个间隔就读，所以不会因为持续写入永远不刷新。

一次状态读取后面还有一串连带读取（`gitStatusPublished`：可见文件的 gutter、嵌套仓库发现和它们的状态、rebase 会话、进行中的操作），所以间隔限制的是整串工作，不只是一个 `git status`。

等待中如果来了 Git 元数据变化（例如在终端里 `git add`），关闭 `hurry` 通道结束等待。这一轮不读，下一轮按元数据原来的 150ms 防抖读取，并把工作区变化一起读掉，所以元数据仍然是原来的实时性。

“等待中到达的变化算不算已读”由窗口线程判断：`loadGit` 在窗口线程启动，而每次变化都在这之前由窗口线程记录，所以启动读取时清掉 `worktree` 标记，就覆盖了此前报告的所有变化。后台等待只需要知道“最后一次变化是什么时候”，这个时间放在原子变量 `worktreeAt` 里。

### 正确做法与反例

正确：新的工作区写入入口（例如以后的批量重构）调用 `refreshIndexingForChangedFiles` 或 `observeWorktreeChange`，由调度决定什么时候读。

不要：在监听回调或保存完成处直接调用 `loadGit`。每批事件都会请求一次完整的 Git 状态读取和连带读取，绕过安静和间隔规则；单飞只保证同一时间只有一个读取，构建期间读取会一个接一个不停地跑。

## 考虑过的备选方案

- **每批事件直接 `loadGit`**：最实时，但没有合并，构建或日志写入时 Git 进程数量不受控制。
- **窗口在后台时推迟到激活再读**（IntelliJ IDEA 在窗口激活时同步文件系统的做法）：省掉后台读取，但 Lithe 放在副屏上时列表不跟随外部编辑。用户要求后台也实时刷新，所以不采用；间隔规则已经限制了后台持续写入的开销。
- **固定窗口防抖（第一次变化后固定等 500ms）**：持续写入时每 500ms 加一次读取的时间就读一次，开销跟写入时长成正比。
- **尾随防抖（VS Code Git 扩展的做法，每次变化重新计时 1s）**：构建期间开销最低，但持续写入的程序会让列表一直不刷新。
- **读取前先用 Core 判断变化路径是否被 Git 忽略**：构建输出目录（`target/`、`node_modules/` 等）的写入可以完全不读。但这需要 Core 新增一条要做 IO 的命令（`git check-ignore`），而现有的 `git.classifyMetadataChanges` 是纯函数；索引状态里的排除目录又混有手动排除（里面可能有已跟踪文件），不能直接拿来过滤。间隔规则已经把最坏情况限制在每 2s 一轮，本次不做。

## 后果

- 保存后大约 200ms 加一次状态读取的时间就能在提交页看到变化；外部程序的改动同样实时，窗口在后台也是。
- 被 Git 忽略的目录里的写入也会触发读取，持续写入时每 2s 一轮。按 develop-lithe 第四节，这是事件驱动的读取，不是轮询，空闲时不运行任何定时器。
- 一次读取刚完成后的 2s 内再出现的改动，最多晚 2s 显示。
- 打开的是仓库子目录时，子目录外的改动仍然只能靠窗口激活补读，因为工作区监听不覆盖仓库根；这个缺口留在 [单仓库 Git 状态监听提案](../../proposed/bug-fix/2026-09-13-single-repository-git-status-observation.md) 中。

## 验证

`desktop/internal/workbench/git_worktree_observation_test.go` 使用真实 Core 和真实临时 Git 仓库，覆盖：

- 外部写文件后由项目文件夹监听上报，列表出现改动；
- 编辑器保存后列表出现改动；
- 窗口在后台时照样刷新，窗口激活时能读到没有任何监听上报的改动；
- 工作区读取在等待时，外部 `git add` 不被拖住；
- 生产节奏下，单次改动在静默后读取；不停写入和每 500ms 写入时两次读取间隔不小于 2s，最后一次改动一定会读到；
- 元数据变化和关闭项目会立即结束等待。

前四个行为测试在修复前全部超时失败。运行：

```bash
scripts/desktop/desktop-go.sh test ./internal/workbench -run '^(TestGitStatus(FollowsAWatchedWorkingTreeChange|FollowsASaveInTheEditor|FollowsTheBackgroundAndReadsOnActivation|DoesNotHoldAMetadataChangeBehindTheWorkingTree)|TestWorktree)'
```

无头测试只证明窗口接线和调度。macOS、Windows 的原生监听、网络盘和 WSL 路径，需要在打包后的应用上按问题报告的步骤手动验证。

## 适用范围

- `desktop/internal/workbench/git_observation.go`
- `desktop/internal/workbench/directory_exclusions.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/workbench/search.go`
- `desktop/internal/workbench/filetree_watch.go`
- `desktop/internal/workbench/remote_watch.go`
