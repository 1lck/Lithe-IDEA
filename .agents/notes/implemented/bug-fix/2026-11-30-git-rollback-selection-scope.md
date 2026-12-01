# Agent 笔记：Commit 工具栏回滚必须按用户选择限定范围

状态：已实现

## 先说结论

Commit 工具栏的回滚按钮不能默认拿走当前 ChangeList 的全部文件。弹窗列出的路径就是确认后会交给 Core 回滚的路径：有已暂存文件时先使用这些文件；没有已暂存文件时使用 Commit 行选择；两者都没有时才使用当前 ChangeList 的全部文件。开发者以后修改 Commit 行、暂存框或回滚入口时，必须保持这个顺序，否则用户可能误回滚未选择的文件。

## 问题

工具栏入口原来直接把当前更改列表的全部文件传给回滚确认窗口。用户即使只点击了一个文件，确认窗口仍显示并回滚所有文件。Commit 行原来也只有多选标记，没有记录普通点击选中的行，导致单个文件无法成为工具栏操作对象。

## 决策

- Commit 行选择使用 Core 的 `workspace.rowSelection.reduce`：普通点击选择该行，Ctrl/Cmd 点击切换批量标记，Shift 点击扩展范围。宿主保存 Core 返回的选中行、标记、目标和锚点，不自行推断另一套规则。
- 工具栏回滚范围按“已暂存文件、行选择、当前 ChangeList 全部”的顺序确定，并且只保留仍属于当前 ChangeList 的路径。右键单个文件的回滚入口继续只传该文件。
- 行选择只影响批量移动和工具栏回滚这类明确使用选择的操作；提交复选框仍表示真实 Git 暂存状态，不能用行高亮替代。
- 当前 ChangeList 切换、隐藏更改列表或批量移动后清空选择，避免旧列表的路径影响新列表。
- 项目 checkout 中的回滚成功后，只从选择中移除实际回滚的路径并保留其他已选行；linked worktree 的回滚不能清除当前 checkout 的选择。通过符号链接打开项目时，Worktrees 返回的 canonical current worktree 也视为项目 checkout。

正确示例：未暂存时点击 `alpha.txt` 后点工具栏回滚，确认窗口只列 `alpha.txt`；如果 `beta.txt` 已暂存，则确认窗口列 `beta.txt`。错误示例：因为用户点击了一行，就忽略已暂存文件；或因为没有多选标记，就直接回滚整个列表。

## 考虑过的备选方案

- 只修正确认窗口文案：不能避免误回滚，用户仍会在确认后失去未选择文件的修改。
- 让普通点击不产生选择：单个文件无法作为工具栏操作对象，也不符合 Core 行选择契约和项目树已有行为。
- 让行选择永远覆盖暂存状态：与既有回滚设计不符；提交复选框已经表达用户明确纳入提交或回滚范围的意图。

## 后果

用户可以用普通点击或 Ctrl/Shift 多选限定回滚范围，误回滚风险降低。代价是 Commit 行现在同时保存选中行和批量标记，调用方必须使用 Core 返回的目标，不能把两者混为一个集合。确认窗口本身仍是固定列表，尚不能在窗口里临时增减候选文件；该完整交互仍按既有回滚确认设计继续补齐。

## 验证

- `TestRollbackToolbarTargetsTheSelectedChange` 使用真实 Git 仓库验证工具栏只打开选中文件的回滚。
- `TestChangeListRowSelectionFollowsCore` 验证普通点击、Ctrl/Cmd 和 Shift 的 Core 归约结果。
- `TestRollbackChangesFollowTheChangeSelection` 验证无选择回退整个列表、单行选择、多选目标、已暂存优先和过期选择。
- `TestWorktreeChangesShowTheDiffAndRollBackInTheirCheckout` 验证 linked worktree 回滚不改变当前 checkout 的 Commit 选择；`TestOwnCheckoutRootAcceptsTheCanonicalCurrentWorktree` 验证符号链接项目的 canonical current worktree 识别。
- 定向命令：`scripts/desktop/desktop-go.sh test ./internal/workbench -run '^(TestRollbackToolbarTargetsTheSelectedChange|TestChangeListRowSelectionFollowsCore|TestRollbackChangesFollowTheChangeSelection)$' -count=1`。

## 适用范围

- `desktop/internal/workbench/changelists.go`
- `desktop/internal/workbench/changelists_select.go`
- `desktop/internal/workbench/changelists_settings.go`
- `desktop/internal/workbench/commit_view.go`
- `desktop/internal/workbench/gitreview_actions.go`
- `desktop/internal/workbench/gitreview_test.go`
- `desktop/internal/workbench/filetree_test.go`
