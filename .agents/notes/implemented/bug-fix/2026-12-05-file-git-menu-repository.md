# Agent 笔记：项目树的文件 Git 菜单按所属仓库执行

状态：已实现

## 先说结论

打开一个包含两个 Git 仓库的普通文件夹时，项目树和编辑器的文件菜单按文件实际所在的仓库提供 Git 操作。通过 A 中指向 B 的目录符号链接打开文件时，分支、Diff 和暂存都使用 B。工作区有无关子目录无法读取时，只要 Git 状态和文件解析确认是自身仓库，项目树与标签页仍显示原有 Git 操作及回滚确认。若文件本身就是符号链接，Git 操作针对跟踪该链接的仓库。

## 问题

[#2569](https://github.com/1lck/Lithe-IDEA/issues/2569) 的外层文件夹自身不属于 Git 仓库。Git 日志已经能列出下面的两个仓库，但项目树的文件菜单在检查外层 Git 状态后提前返回。这个入口来自 [#2551](https://github.com/1lck/Lithe-IDEA/pull/2551)。后来 [#2573](https://github.com/1lck/Lithe-IDEA/pull/2573) 为分支比较接入了文件归属，入口仍要求外层存在 Git 仓库。

在 macOS 上，工作区路径可以保留 `/var`，而 Core 报告的同一仓库根使用 `/private/var`。只用绝对路径前缀匹配会漏掉已经发现的仓库。内部目录符号链接还可以把文件指向另一个已发现的仓库，按路径前缀会错选链接所在的仓库。按两个点的字符串前缀拒绝相对路径会漏掉合法的 `..notes.go`；外层有 Git 仓库时，这个文件可能被错交给外层。

工作区仓库扫描读取无关子目录失败时，自身仓库的 Git 状态仍可读取。如果菜单只接受扫描列表，项目树与标签页都会失去原有 Git 动作和回滚入口。

## 决策

- 菜单打开后，在文件所在的主机上后台调用 Core 的 `git.resolveFileContext`。Core 解析父目录的符号链接，保留末级文件名，并返回实际仓库根和仓库内相对路径。其他仓库必须在当前受信任工作区的发现记录中。自身仓库有 Git 状态但尚未发现时，后台用 Core 的 `git.repositoryRoot` 在同一主机与会话确认自身仓库的规范根，再匹配文件归属。系统路径别名和工作区根链接因此使用同一个已确认仓库。
- 菜单绘制使用当前菜单打开期间已取得的结果。切换文件或工作区、撤回信任和关闭菜单都会使该次查询失效。重新打开菜单会重新解析路径。
- 文件历史切换到该仓库后按仓库内路径筛选。分支菜单使用该仓库已加载的引用。暂存和 Diff 使用实际仓库根。
- 只有旧文件菜单原本可以处理的工作区自身仓库路径继续显示回滚，并使用原有确认流程。首次可以通过文件菜单打开的 Diff 保留分块暂存，隐藏分块回滚。提交面板和 Worktrees 等既有入口沿用各自的回滚流程。

例如，Git 日志显示 A 时，右键 `A/linked-B/B.txt` 仍会显示 B 的独有分支，并对 B 的 `B.txt` 暂存。若父目录链接指向未发现的工作区外仓库，文件菜单没有 Git 操作。

## 考虑过的备选方案

- 只判断工作区是否发现任意 Git 仓库会让菜单可见，同时会沿用日志当前选中的仓库状态。两库存在同名文件时会串库。
- 用发现列表和项目树路径的最长前缀推断归属，只能覆盖路径拼写与磁盘目录对应的情况。A 指向 B 的目录链接让两处菜单均错用 A，回归夹具复现了这个问题。

## 后果

菜单首次打开时需要一次有界的后台查询，其他菜单项可以立即使用。Git 状态和分支引用继续复用已有的工作区数据。菜单关闭后释放该文件的解析结果，重新打开可识别已换目标的目录链接。

## 验证

- `./scripts/desktop/desktop-go.sh test -run '^(TestGitRelativePathRejectsOutsideTheRepository|Test.*FileGitMenu.*|TestNestedFileGitMenuUsesTheFilesRepository|TestNestedRepositoryFileCompareWithBranchUsesItsOwnRepository)$' ./internal/workbench`
- 真实 Git 夹具验证同级、嵌套和目录链接菜单不增加回滚入口。在规范目录、系统路径别名和显式目录链接下，无关子目录不可读时两处文件菜单仍能为自身仓库打开原有确认。未发现的嵌套仓库和撤回信任后的工作区均无 Git 子菜单。既有的 Worktrees、Commit 和 Diff 分块回滚用例继续验证原流程。
- `./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh`
- `./scripts/agent-notes/verify-agent-notes.sh`

## 适用范围

- `desktop/internal/workbench/file_git_menu.go`
- `desktop/internal/workbench/file_git_menu_context.go`
- `desktop/internal/workbench/nested_repos.go`
- `desktop/internal/workbench/git_gutter.go`
- `desktop/internal/workbench/difftab.go`
- `desktop/internal/workbench/file_git_menu_test.go`
- `shared/platform-feature-matrix/features/git-explorer-context-actions.json`
