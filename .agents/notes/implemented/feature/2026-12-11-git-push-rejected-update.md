# Agent 笔记：推送被拒后先更新再推送

状态：已实现

## 先说结论

远程分支有本地没有的提交时，推送会被拒绝。现在 Lithe 会询问用户用合并（merge）还是变基（rebase）把远程提交并入本地，并入后自动重新推送；遇到冲突就停下来，等用户解决并点击“继续并推送”后再推送。
判断“能不能更新、问不问、提供哪些策略”的规则全部在 Rust Core，桌面端只负责按 Core 的答案弹窗、调用和显示结果。
新增的“推送被拒时自动更新”偏好默认关闭；打开后，工作区干净时不再询问。

## 问题

Issue #2759：远程有新提交时推送直接报错，用户要自己拉取、合并，再回来推送。用户希望 Lithe 像 IDEA 一样：拉取并按选择的方式合并或变基；有冲突时引导合并文件；没有冲突就直接推送。

难点有四个：

1. **拒绝原因不能靠读 Git 的提示文字判断。** 提示文字会随 Git 版本变化；“远程有新提交”和“服务器钩子拒绝”“保护分支”看起来都只是“推送失败”，但只有前者能靠更新解决。
2. **推送目标不一定是上游分支。** 推送窗口可以推到另一个远程分支，直接执行 `git pull` 会去合并配置的上游，而不是被拒的那个分支。
3. **冲突让流程中断。** 合并或变基停在冲突上后，必须等用户解决完才能推送，不能悄悄放弃这次推送，也不能在用户中止后还推送。
4. **多仓库推送里有子模块。** 父仓库的提交记录了子模块的提交号（commit id），如果对子模块变基，这些提交号就失效了，父仓库随后的推送会出错。

## 决策

### 拒绝原因由 Core 分类

Core 用 `git push --porcelain`（Git 为程序提供的固定格式推送报告）读取每个引用的结果，并以 `LC_ALL=C` 运行，保证文字不被本地化。推送失败时返回错误码 `git_push_rejected` 和结构化的 `pushRejection`：

- `reason`：`fetchFirst`、`nonFastForward`（远程有新提交）、`staleInfo`（带租约的强制推送发现远程变了）、`remoteRejected`（钩子或保护分支）、`other`。
- `updatable`：只有被推送的分支本身是 `fetchFirst` 或 `nonFastForward` 时为真。标签被拒、远程拒绝都不能靠更新解决。
- `detail`：远程给出的原话，例如钩子输出，原样显示给用户，不翻译。

桌面端只根据这些字段决定显示什么，例如 `pushFailureReason` 把原因翻译成用户语言。

正确做法：`core.PushRejectionOf(err)` 读出 `Updatable` 再决定是否提供更新。
不要这样做：在 Go 里用 `strings.Contains(err.Error(), "fetch first")` 判断。

### 是否询问、提供哪些策略由 Core 的更新计划决定

`git.updatePlan` 新增 `pushRejected` 阶段，输入是拉取预检（pull preflight，读取分支、上游、配置的策略和工作区是否有修改）、分支是否已检出、是否必须保留本地提交，以及用户偏好。它返回三种答案之一：

- `blocked{notCheckedOut}`：被拒的分支没有检出，无法就地更新，提示用户检出后再推送。
- `confirmPushUpdate{strategies, defaultStrategy, autoStash}`：弹窗询问。
- `pushUpdate{strategy}`：直接更新并推送。

默认策略取 Git 配置（`branch.<name>.rebase`、`pull.rebase`），没有配置就用合并，因为合并不改写本地提交。即使开启偏好，下面两种情况仍然询问：工作区有未提交的修改（需要用户同意暂存），或者配置要求变基但本地提交被其他仓库引用、只能合并。

偏好本身是 Lithe 的行为开关，不是 Git 的配置项，所以存在 Lithe 设置里；策略仍然读取 Git 的真实配置，符合“设置必须反映工具的真实配置”的规则。

### 更新和重推由 Core 一次完成

`git.write` 新增 `pushUpdate` 操作，按顺序：

1. 只拉取被拒的那个远程分支，并带 `--no-tags --no-prune --no-prune-tags`：除了这一个跟踪引用，不跟随远程标签，也不按 `fetch.prune`、`fetch.pruneTags` 删掉本地引用。
2. 用 `merge --no-edit --no-overwrite-ignore`（Git 只在快进时遵守这个选项；提交标题写成 `Merge remote-tracking branch '<远程>/<分支>'`）或 `rebase`，并入对应的远程跟踪引用 `refs/remotes/<远程>/<分支>`。
3. 没有冲突、也没有未合并的文件，才重新推送。

合并和变基的对象是跟踪引用而不是提交号，所以冲突标记显示 `>>>>>>> refs/remotes/origin/main`，用户能看出对方是哪里。工作区有修改时传 `--autostash`，让 Git 在更新前暂存、更新后恢复；桌面端在此之前先保存一份本地历史快照，防止恢复出问题时丢失修改。

并入前还有三道检查，任何一道不通过都什么也不改：

- 并入会写到本地被忽略的文件（例如 `local.env`）上，就拒绝，并列出这些路径。原因：生成合并提交时 Git 不管 `--no-overwrite-ignore`，照样覆盖被忽略的文件；`rebase` 没有能阻止的选项；autostash 也不保存被忽略的文件。按策略分别判断：
  - 变基先检出远程分支再重放本地提交，所以远程分支跟踪、当前分支没跟踪的路径都算，包括本地提交取消跟踪的文件。
  - 合并只写合并结果新增的路径。Core 用 `merge-tree --write-tree` 算出结果（冲突的路径也在内），不碰工作区。本地提交取消跟踪、远程没改的文件（例如私有的 `.env`）会保留，不拒绝；远程也改了这个文件才拒绝。`merge-tree` 读取 `merge.renames`、`merge.directoryRenames`、`diff.renames` 等配置，但不读 `branch.<分支>.mergeOptions`。配了这个选项（例如 `-Xno-renames`），或者 Git 2.38 之前算不出合并结果时，远程分支跟踪的路径也一并检查：不做重命名检测的合并只会写这些路径。这样可能误拒安全的合并，但不会漏掉合并真正要写的路径。
- 拉取之后再检查一次当前检出的分支和进行中的操作。Lithe 的写锁只约束 Lithe 自己，用户可能在终端里趁拉取时切了分支；不检查的话，远程提交会被并进另一个分支。
- 工作区有已跟踪的修改又没同意暂存，就拒绝。

结果怎么报：

- Git 自己拒绝并入（例如会覆盖未跟踪的文件）：原样返回 Git 的非零退出码和输出。之后探测冲突用的 `git status` 不能把它改写成成功。
- 停在冲突上：返回 `ok:true`、非零退出码和 `pushUpdate{outcome:"conflicts", operation}`，不推送。
- 并入完成，但 Git 恢复 autostash 时冲突：Git 仍以 0 退出，并把修改留在贮藏里。Core 推送前检查未合并的文件，返回 `pushUpdate{outcome:"unresolvedConflicts"}`，并用已有的 `stashRestore` 指出 Git 保留的贮藏（例如 `stash@{0}`），不推送。重试时如果还有未合并的文件，同样不推送。

### 冲突时把推送挂起，继续完成后再推送

桌面端把挂起的推送记在内存里（`p.log.sync.pushUpdate.waiting`），然后打开操作横幅和冲突对话框：

- 横幅说明“继续完成后将推送到 origin/main”，原来的“继续”按钮改为“继续并推送”。
- 冲突对话框新增“标记为已解决”按钮：文件保存，并且当前修订的扫描确认没有冲突标记后才可用，点击才暂存，不自动暂存。
- 用户点“继续”或“跳过”把合并或变基做完后，Core 再次执行 `pushUpdate`。分支已经包含拉取的提交，所以通常只剩推送；远程期间又有新提交时，会再更新一次。
- 用户中止，或者操作在 Lithe 之外结束（例如在终端里完成），挂起的推送就被丢弃。
- 结果是 `unresolvedConflicts` 时不挂起推送：已经没有合并或变基可以“继续”。桌面端提示有冲突、没有推送（有贮藏时写明是哪一条），切到变更视图，通知带“审阅推送”，用户解决并暂存后再推。冲突对话框只服务进行中的操作，这里不打开。

挂起的推送不写入磁盘。重启 Lithe 后，用户手动推送即可，不会出现“很久以前的推送突然自己执行”的情况。

### 多仓库推送

“推送提交”窗口在被拒且可更新的仓库行显示“更新并推送”按钮：

- 父仓库待推送的提交引用了这个仓库的提交时，传 `keepLocalCommits`，Core 只提供合并，并拒绝变基请求。
- 更新时传 `checkSubmodules`，推送前检查子模块提交都已推送。
- 推送成功后重新打开窗口，列出剩下还没推送的仓库，例如父仓库。

多仓库推送先跑完所有仓库，再列出结果。更新会关闭结果窗口，并改写所选仓库的本地历史，所以开启偏好后也要在结果行点一次“更新并推送”；点击之后是否还询问，按偏好执行。

## 考虑过的备选方案

- **推送失败后直接执行 `git pull` 再推送**：`pull` 合并的是配置的上游，可能不是被拒的推送目标，而且拉取全部分支更慢。未采用。
- **在 Go 里解析 Git 的错误文字**：依赖语言和 Git 版本，三个平台还要各写一份。未采用，改为 Core 读取 porcelain 报告。
- **合并时把提交号传给 Git，再用 `GITHEAD_<sha>` 环境变量给冲突标记命名**：`git merge` 不读这个变量，标记里仍是提交号。未采用，改为合并跟踪引用。
- **自动强制推送**：会覆盖别人的提交。不考虑。
- **合并时只靠 Git 的 `--no-overwrite-ignore` 保护被忽略的文件**：Git 2.56.1 上实测，这个选项只在快进时生效，生成合并提交时被忽略的文件照样被覆盖；而推送被拒时双方通常都有新提交，几乎都是合并提交。未采用，改为按合并结果检查。
- **合并也按远程分支的全部路径检查**：本地提交取消跟踪、远程没改的文件会被误认为远程新增，安全的合并被拒绝。只在配了 `branch.<分支>.mergeOptions` 或 Git 2.38 之前时，才在合并结果之外加上这一项。
- **解析 `branch.<分支>.mergeOptions`，把其中的 `-X` 选项传给 `merge-tree`**：要按 Git 的规则拆分命令行、识别各种写法，`-s` 指定的其他策略 `merge-tree` 也模拟不了。未采用，改为配了这个选项就同时检查远程分支的路径。
- **autostash 恢复冲突时照样推送，只给警告**：推送的提交本身没问题，但用户的工作区此时处在冲突状态，很容易没注意到修改留在了贮藏里。推送是对外、不可撤回的动作，所以有未合并的文件时一律不推送。
- **冲突时把挂起的推送写入磁盘**：重启后很难判断用户是否还想推送，可能推送已经过时的历史。未采用。
- **偏好写进 Git 配置**：Git 没有对应的配置项，自造一个会成为只有 Lithe 认的影子配置。未采用。

## 后果

收益：

- 常见的“远程有新提交”不需要离开推送流程手动处理。
- 拒绝原因、策略选择和执行规则只有 Core 一份，macOS、Windows、Linux 行为一致。
- 冲突标记显示远程跟踪引用，用户能看出对方来源。
- 远程拒绝（钩子、保护分支）会显示远程的原话，不再只有“推送失败”。

代价：

- 推送失败多了一次 `git.updatePlan` 调用，以及可能的确认弹窗。
- 挂起的推送不跨重启保存。
- 多仓库推送开启偏好后仍需一次点击。
- 已有的“更新分支”流程仍在 Go 中自己判断更新步骤，迁移到 `git.updatePlan` 由 #2931 跟踪。

## 验证

Core 仓库：

```bash
GIT_CONFIG_GLOBAL=/dev/null cargo test -p lithe-core --test git_push
cargo test -p lithe-git push_rejection
cargo test -p lithe-git update_plan
```

本仓库（用 `LITHE_CORE_RUST_DIR` 指向包含本改动的 Core 检出，或使用已升级的 `PINNED_CORE_REVISION`）：

```bash
scripts/desktop/desktop-go.sh test ./internal/core ./internal/workbench ./internal/settingswindow -run 'GitPushRejection|GitDefaultPullStrategy|GitPushUpdate|RejectedPush|AbortingAConflictedUpdate|PushFailureReason|PushCommitsUpdatesARejected|GitPageAutoUpdateRejectedPush|Autostash' -count=1
LITHE_VISUAL_OUTPUT_DIR="$PWD/.artifacts/visual-2759" scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/workbench ./internal/settingswindow -run 'TestVisualPushRejectedUpdate|TestVisualPushCommitsUpdateAction|TestVisualGitAutoUpdateRejectedPushSwitch' -count=1
node scripts/i18n/generate-i18n.mjs --check
node scripts/i18n/verify-app-language-localization.mjs
```

真实 Git 测试覆盖：询问后合并并推送、开启偏好后不询问、合并冲突与变基冲突不推送、解决冲突后继续并推送、中止后丢弃挂起的推送，以及多仓库推送中子模块被拒、只合并后父仓库继续推送。
Core 另有回归测试：Git 拒绝并入时保留非零结果、不覆盖被忽略的文件（合并和变基都测）、合并保留本地取消跟踪的文件（变基和远程也改了该文件的合并仍拒绝）、分支配了 `-Xno-renames` 时按真实落点检查（目录重命名场景）、拉取不碰标签、拉取期间切换分支时拒绝、autostash 恢复冲突时不推送（含重试）。桌面端对应测试是 `TestGitPushUpdateReportsChangesTheAutostashCouldNotRestore` 和 `TestRejectedPushReportsChangesTheAutostashCouldNotRestore`。
无头截图覆盖中英文和明暗主题。macOS 和 Windows 原生窗口尚未验收，功能矩阵的验证状态保持 `pending`。

## 适用范围

- `desktop/internal/core/git_push_update.go`
- `desktop/internal/core/gitcommit.go`
- `desktop/internal/workbench/gitpush_update.go`
- `desktop/internal/workbench/gitpush_update_view.go`
- `desktop/internal/workbench/gitreview_tools.go`
- `desktop/internal/workbench/gitpush_workspace.go`
- `desktop/internal/workbench/git_history.go`
- `desktop/internal/workbench/git_conflicts.go`
- `desktop/internal/settingswindow/version_control_view.go`
- `shared/platform-feature-matrix/features/git-push-rejected-update.json`
