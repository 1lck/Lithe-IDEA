# Agent 笔记：项目树的文件 Git 菜单按所属仓库执行

状态：已实现

## 先说结论

打开一个包含两个 Git 仓库的普通文件夹时，项目树和编辑器的文件菜单按文件实际所在的仓库提供 Git 操作。通过 A 中指向 B 的目录符号链接打开文件时，分支、Diff 和暂存都使用 B。工作区有无关子目录无法读取时，只要 Git 状态和文件解析确认是自身仓库，项目树与标签页仍显示原有 Git 操作及回滚确认。若文件本身就是符号链接，Git 操作针对跟踪该链接的仓库。 用目录链接打开仓库时，Commit 和文件菜单复用同一个工作区 Diff。树中改名后，旧 Diff 重读旧路径，新名编辑器的草稿由新名标签保管。

## 问题

[#2569](https://github.com/1lck/Lithe-IDEA/issues/2569) 的外层文件夹自身不属于 Git 仓库。Git 日志已经能列出下面的两个仓库，但项目树的文件菜单在检查外层 Git 状态后提前返回。这个入口来自 [#2551](https://github.com/1lck/Lithe-IDEA/pull/2551)。后来 [#2573](https://github.com/1lck/Lithe-IDEA/pull/2573) 为分支比较接入了文件归属，入口仍要求外层存在 Git 仓库。

在 macOS 上，工作区路径可以保留 `/var`，而 Core 报告的同一仓库根使用 `/private/var`。只用绝对路径前缀匹配会漏掉已经发现的仓库。内部目录符号链接还可以把文件指向另一个已发现的仓库，按路径前缀会错选链接所在的仓库。按两个点的字符串前缀拒绝相对路径会漏掉合法的 `..notes.go`；外层有 Git 仓库时，这个文件可能被错交给外层。

工作区仓库扫描读取无关子目录失败时，自身仓库的 Git 状态仍可读取。如果菜单只接受扫描列表，项目树与标签页都会失去原有 Git 动作和回滚入口。

评审复现了两处工作区 Diff 退化。经目录链接重新打开已从 Commit 面板打开的 Diff，同一标签会失去回滚按钮和原来的文件顺序。用目录链接打开仓库根且仓库扫描失败时，文件菜单可以打开 Diff，却没有上一文件和下一文件。原有菜单从 Diff 返回编辑器时会选回按项目别名打开的文档，改用规范根后可能另开一个文档。 后续复审让 Diff 保持在原文件，关闭编辑器并经同一树路径重开，验证返回按钮会漏过新文档 ID。 仓库根链接同时暴露了两个问题。改名保留了原编辑器 ID，旧 Diff 因此跟到了新路径。Commit 和文件菜单各用一种根路径拼法，打开了两个标签，整文件回滚也漏掉了菜单打开的标签。

[#2766](https://github.com/1lck/Lithe-IDEA/issues/2766) 的文件历史沿用了手动 Paths 的子串筛选。因此选中 config.go 时也显示 config.go.bak 和其他目录的同名文件。Git 的显示路径还可能包含引号和转义，某个显示值可能恰好等于另一条字面路径。

## 决策

- Commit 面板的子仓库文件行已经有仓库 ID，按该 ID 和 Git 相对路径选中。项目自身的 ChangeList 只识别相对路径，不能把子仓库的选择交给它，否则两边的同名文件会被一起选中。子仓库的差异沿用文件菜单的仓库与会话校验、导航和回滚限制，暂存沿用该行复选框的写入路径。折叠仓库或刷新移除该文件时清空选择。仓库不可用、会话失效或撤销信任时，已打开的菜单只保留禁用的“暂不可用”。

- 菜单打开后，在文件所在的主机上后台调用 Core 的 `git.resolveFileContext`（`forMenu: true`，附带当前进行中与排队中的 `pendingStaging`）。Core 解析父目录的符号链接、保留末级文件名，并在实际仓库内一次返回单文件变更条目（含折叠未跟踪目录内的文件、忽略文件分类、已暂存重命名恢复及乐观暂存叠加）与标准动作可用性。其他仓库必须在当前受信任工作区的发现记录中。自身仓库有 Git 状态但尚未发现时，后台用 Core 的 `git.repositoryRoot` 在同一主机与会话确认自身仓库的规范根，再匹配文件归属。系统路径别名和工作区根链接因此使用同一个已确认仓库。
- 菜单绘制只读取当前菜单打开期间已取得的结果，不在绘制阶段发起刷新或变更状态。切换文件或工作区、撤回信任和关闭菜单都会使该次查询失效；项目状态、嵌套仓库状态或暂存队列修订号在窗口线程推进时原地刷新已打开的菜单。重新打开菜单会重新解析路径。
- 项目树与编辑器的文件菜单使用 `git.resolveFileContext` 返回的仓库和字面相对路径打开历史。精确投影在仓库根读取 `git.commitFiles`，按 Git 的大小写和原始字符与记录的 `literalPath` 比较。提交详情从选中提交的来源读取文件，保留原来的显示路径选择和比较。详情时钟把选中的显示路径应用为忽略大小写的子串查询，清除文件菜单的精确模式并保留当前仓库范围和引用。详情只要选中一条显示路径即可使用时钟。
- 手动应用 Paths 会使用输入值重新搜索，包括重复应用预填值。清除和跳到隐藏提交会清空筛选，跨仓库和进入合并范围会释放精确路径。同库刷新和选择分支继续保留精确限定。投影使用既有分页、有界文件缓存和取消机制。分支菜单使用该仓库已加载的引用。暂存和 Diff 使用实际仓库根。文件菜单与提交面板共用暂存队列。经仓库根链接打开时，文件菜单写入已解析的仓库，提交面板立即以项目保留的根路径更新该文件的勾选状态。
- 只有旧文件菜单原本可以处理的工作区自身仓库路径继续显示整文件回滚，并使用原有确认流程。受限入口新建 Diff 时允许分块暂存，隐藏分块回滚。它重选已有可回滚的 Diff 时保留原入口的权限和文件顺序。提交面板和 Worktrees 等入口按自己的范围打开 Diff。
- 仓库身份已经由文件菜单确认。Diff 用这个身份读取初次和切换时的改动列表，共用现有缓存。Git 请求始终使用 Core 确认的实际根。切换文件前再确认仓库和会话仍有效。
- 原有自身仓库入口按项目别名打开过编辑器时，Diff 返回与可写侧共用该文档。绑定只指向当前文件和仍打开的真实标签。在同一受信任项目和会话内通过原路径重新打开文件时，仍显示该文件的 Diff 会接回新文档并刷新可写侧。已存在的脏缓冲区优先保留。文件切换会重新查找，关闭且尚未重开时按当前文件正常打开。在此基础上，[#2748](https://github.com/1lck/Lithe-IDEA/issues/2748) 已补充通用目录别名绑定：当 Diff 尚无 `fileMenuDocument` 且规范路径未打开真实标签或脏缓冲区时，在后台对同名真实编辑器标签与 Diff 目标文件调用 Core `git.resolveFileContext` 比对所有权，使内部目录符号链接、嵌套仓库目录链接以及 Commit / Stash 等入口也能返回原标签并共用可写侧，同时在硬链接、链接改指其他目录、树重命名、关闭及信任/会话失效时保持隔离或立即脱离。被 Git 跟踪的末级文件链接注解正文和已暂存重命名回滚分别见 [#2749](https://github.com/1lck/Lithe-IDEA/issues/2749)（已合入）和 [#2750](https://github.com/1lck/Lithe-IDEA/issues/2750)。

- 工作区 Diff 按 Core 在当前受信任项目和会话确认的两种根路径拼法复用和刷新。保留这个对应关系，Commit 接手文件导航后仍可使用它。匹配继续检查 Git 相对文件路径与比较来源。打开文件、输入和保存照编辑文档的路径执行，Git 读写照当前入口选定的仓库根执行。
- 普通未暂存文件整文件回滚成功后，Diff 复用此次刷新已经发起的 Core 状态读取。主 checkout 取项目状态，linked worktree 取其 Changes 状态。只有当前会话、同一 checkout 的完整结果确认目标已无改动时才直接显示空态。暂存、未暂存、重命名源和覆盖目标的未跟踪目录汇总都保留为改动。临时索引的空分块读取可能只返回元数据分隔符，所以已确认干净的文件可直接显示空态。两次独立 Diff 读取之间可能发生索引删除或两端写入，单次状态观察提供索引和工作区的同一份记录。项目状态代次或 Worktrees Changes 条目已被替换时，回滚回调使用同一 checkout、同一受信任会话在此次回滚后接受的状态。较新请求仍在途时，最多等这一次已有读取。旧代次、状态错误和已撤销的信任不能证明空态。状态缺失、失败、仍有改动以及部分回滚继续走原有 Diff 读取。
- 文件菜单绑定记录编辑器 ID、路径和会话。树移动完成后，旧 Diff 先脱离被移动的编辑器，再用原 Git 路径重读。这样旧标签的输入、保存和打开文件动作都用旧文件。两个入口重选同一个 Diff 时，正在编辑的脏缓冲区随标签保留。

例如，Git 日志显示 A 时，右键 `A/linked-B/B.txt` 仍会显示 B 的独有分支，并对 B 的 `B.txt` 暂存。若父目录链接指向未发现的工作区外仓库，文件菜单没有 Git 操作。

## 考虑过的备选方案

- 只判断工作区是否发现任意 Git 仓库会让菜单可见，同时会沿用日志当前选中的仓库状态。两库存在同名文件时会串库。
- 用发现列表和项目树路径的最长前缀推断归属，只能覆盖路径拼写与磁盘目录对应的情况。A 指向 B 的目录链接让两处菜单均错用 A，回归夹具复现了这个问题。

- 打开 Diff 后再覆写回滚权限，会把已有 Commit 标签也改成受限，并清除 Commit 的可见文件顺序。若仅在点击“打开文件”时回找别名文档，可写侧仍会编辑另一份无标签缓冲区。把右侧与返回目标绑定到同一份编辑文档后，编辑器的撤销和保存继续使用其现有流程。

- 仅用 Git 公用目录作复用条件会把 linked worktree 的独立工作区和索引混在一起。菜单解析已能确认两个根路径是否属于此 checkout，复用该结果也省去了窗口线程上的文件系统查询。

## 后果

菜单首次打开时需要一次有界的后台查询，其他菜单项可以立即使用。分支引用继续复用已有的工作区数据；单文件菜单状态、汇总未跟踪目录判定与动作可用性统一由本次 Core `git.resolveFileContext`（`forMenu: true`）返回，并在状态或暂存队列修订号推进时原地刷新已打开的菜单。菜单关闭后释放该文件的解析结果，重新打开可识别已换目标的目录链接。 打开的 Diff 仅保留已经确认的两种根路径，信任或会话失效时停止使用这个对应关系。改名时受影响的 Diff 会多进行一次旧路径读取。

## 验证

- `TestCommitNestedFileActions` 在两个子仓库各修改同名文件，检查单击、回车、双击、右键差异及暂存的仓库归属。
- 子仓库交互测试还检查异常菜单、折叠与刷新清理选择、方向键跨仓库时回滚按钮的禁用与恢复。`TestCommitOwnRowIdentityAcrossStaging` 检查主仓库文件在未暂存、部分暂存和已暂存之间切换时行标识不变。

用 `TestFileGitMenuForwardsPendingStagingAndRefreshesOnRevisionChange` 验证暂存队列或仓库状态变化时，刷新期间保持菜单打开，查询失败后清除旧的暂存或取消暂存动作，下一次成功刷新后才显示新动作。

- `./scripts/desktop/desktop-go.sh test -run '^(TestGitRelativePathRejectsOutsideTheRepository|Test.*FileGitMenu.*|TestNestedFileGitMenuUsesTheFilesRepository|TestNestedRepositoryFileCompareWithBranchUsesItsOwnRepository)$' ./internal/workbench`
- 真实 Git 夹具验证同级、嵌套和目录链接菜单不增加回滚入口。在规范目录、系统路径别名和显式目录链接下，无关子目录不可读时两处文件菜单仍能为自身仓库打开原有确认。未发现的嵌套仓库和撤回信任后的工作区均无 Git 子菜单。既有的 Worktrees、Commit 和 Diff 分块回滚用例继续验证原流程。
- `./scripts/desktop/desktop-go.sh test -count=1 -run '^TestFileGitMenuDiff' ./internal/workbench` 核对复用、回滚、按仓导航、别名分屏返回与磁盘文件内容。定向测试在修前复现回滚按钮丢失、切换列表缺失，以及返回后多一份编辑文档。 同一 Diff 留在原文件的夹具覆盖关闭时保存、同路径重开、返回、两侧输入、撤销、重做和实际读盘，并检查打开别名编辑器时已有规范路径的脏缓冲区仍由 Diff 持有。
- `LITHE_FILE_MENU_DIFF_VISUAL_OUT=<目录> ./scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' -run '^TestVisualFileGitMenuDiffReview$' ./internal/workbench` 用同一夹具输出浅色英文和深色中文的对照图。
- 实际仓库根链接夹具覆盖树改名后的草稿、输入、保存和磁盘字节。按两种入口顺序复用，再保持原页完成整文件回滚和刷新。额外夹具检查独立仓库、linked worktree、索引、信任和会话边界。
- 回滚复验在真实恢复后、状态读取前替换索引条目、移除索引条目、只改工作副本或同时改两端。核对原 Diff、Git 状态、磁盘字节和索引对象。另对照正常回滚、纯暂存、状态读取失败和部分恢复，并确认多标签只复用一次显式状态刷新。
- 在主 checkout 和 linked worktree 的回滚确认后延迟 Core 已取得的干净状态，再写入并暂存新正文并发布较新状态。释放旧结果后检查原 Diff 显示新正文和一处差异，磁盘和索引仍保留新内容。Diff 已先加载新正文时，确认标签没有多读一次。 使用 macOS 实际文件监听器以及受控项目和 Worktrees Changes 刷新重放较新状态仍干净的情况，覆盖两种返回顺序和较新读取失败。原标签在真实干净时显示无差异。
- `TestFileGitMenuStagingSharesCommitQueueThroughRootAlias` 暂停文件菜单发起的暂存，检查提交面板已勾选该文件。随后点击取消勾选，验证两次操作完成后索引为空、工作副本保留改动。
- `./scripts/desktop/desktop-go.sh test -count=1 -run '^TestDiffTabAlias' ./internal/workbench` 覆盖通用目录别名（内部目录链接、嵌套仓库目录链接、Commit/Stash 入口）与硬链接、链接改指、重命名、并发重连及信任/会话边界。
- `./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh`
- `./scripts/agent-notes/verify-agent-notes.sh`

- `TestGitCommitFilesDecodesSharedFixtures` 直接读取固定 Core 的两份 `git.commitFiles` fixture。工作台真实 Git 用例覆盖项目树与编辑器、前缀和同名文件、字面大小写和转义、显示冲突、无身份记录、刷新及分页。详情时钟回归覆盖项目直接打开子目录时的两种 `diff.relative` 配置、同值切换和多仓混排。`TestVisualGitLogFileHistory` 通过项目树和编辑器正文捕获明暗中英文的 Git Log 与 Paths。

## 适用范围

- `desktop/internal/workbench/commit_files_view.go`
- `desktop/internal/workbench/commit_nested_actions_test.go`
- `desktop/internal/core/git.go`
- `desktop/internal/core/git_file_menu_test.go`
- `desktop/internal/workbench/changelists.go`
- `desktop/internal/workbench/commit.go`
- `desktop/internal/workbench/file_git_menu.go`
- `desktop/internal/workbench/file_git_menu_context.go`
- `desktop/internal/workbench/file_git_menu_context_test.go`
- `desktop/internal/workbench/nested_repos.go`
- `desktop/internal/workbench/git_gutter.go`
- `desktop/internal/workbench/difftab.go`
- `desktop/internal/workbench/difftab_edit.go`
- `desktop/internal/workbench/file_git_menu_test.go`
- `desktop/internal/workbench/file_git_menu_diff_test.go`
- `desktop/internal/workbench/difftab_alias_test.go`
- `desktop/internal/workbench/file_git_menu_rollback_diff_test.go`
- `desktop/internal/workbench/git_rollback_status_test.go`
- `desktop/internal/workbench/git_rollback_clean_status_test.go`
- `shared/platform-feature-matrix/features/git-explorer-context-actions.json`
