# Agent 笔记：Git 冲突使用独立处理对话框

状态：已实现

## 先说结论

提交面板只显示冲突数量和“解决冲突…”入口，文件选择与编辑放进独立对话框。
对话框使用已打开的真实文档，因此修改、撤销、保存和外部磁盘变更保护与普通编辑器相同。
暂存区的冲突标记和 Git 尚未合并的文件是两种不同事实，分别显示，不能把其中一项当成另一项。

## 问题

把冲突文件逐行塞进提交面板会挤占变更列表和提交消息区域，也无法提供专注的编辑空间。
用户希望参照 IDEA 的冲突处理方式，在独立页面中选择文件并解决冲突。

固定 Core 的 `git.conflictMarkers` 读取暂存区，只返回文件路径，不返回行号。
工作区文件可能已经保存为解决后的内容，但暂存区仍保留旧标记；未保存的编辑又可能与二者不同。
因此界面不能声称此命令给出了当前编辑内容的冲突位置。

## 决策

### 独立选择与编辑区域

使用 Viva 的共享模态对话框 `ui.Modal`，左侧使用虚拟列表 `ui.List` 并显式调用
`.Scrollbars()`，右侧复用正常文档编辑控件。列表用路径稳定标识行，鼠标激活和键盘提交打开文件，
键盘移动选择本身不触发打开。两个来源页签分别保存列表选择和滚动位置。

参照的公开实现是 IDEA Community 的
[`MultipleFileMergeDialog.kt`](https://github.com/JetBrains/intellij-community/blob/8e093095278601cd22f32f598ffa376e5b8e30c8/platform/vcs-impl/src/com/intellij/openapi/vcs/merge/MultipleFileMergeDialog.kt)，
修订为 `8e093095278601cd22f32f598ffa376e5b8e30c8`。它将多个文件的选择放在独立对话框，
把选择和激活分开，并将实际处理交给编辑动作。本次采用这类交互分工，外观仍由 Viva 共享控件拥有。

每个文档控件每帧只能绘制一次。对话框借用文档时，底层编辑器暂时跳过该文档的绘制，
避免同一输入绑定被两组几何覆盖。关闭对话框保留文档及未保存修改；“保存”沿用普通保存流程，
“在编辑器中打开”关闭对话框并选择原标签。

### 三种内容各自使用真实来源

- 未合并文件列表直接显示 `git.operationState` 的结果。
- 暂存标记列表直接显示 `git.conflictMarkers` 的结果，不在 Go 中合并或去重两个列表。
- 当前编辑内容的定位使用已有 Core 文本查找 `editor.find`，针对不可变快照查找完整冲突区域及残留标记。

例如，文件保存为无标记内容后，编辑器提示消失，而“暂存标记”页签仍可保留此文件，提示重新暂存。
不要根据编辑器提示消失就从暂存列表中删除文件，也不要把一个 Markdown 的 `=======` 标题线当成冲突。

快照在窗口线程上只取不可变引用；完整字节读取和 Core 查找在后台运行。
输入合并为有界延迟查询，新修订和文档关闭取消旧查询，并通过文档身份、修订和请求代数拒绝迟到结果。
冲突提示独立于外部磁盘变更提示，提供数量及循环的上一处、下一处操作。

### VCS 文件归属由 Core 判断

版本控制工具窗口提供“定位当前文件所属工作副本”。所有已发现根和歧义目录一起交给
`vcs.ownerOf` 判断，只选择当前提供者所拥有的最深根。发现结果被截断时拒绝用不完整信息推断，
切换文件、工作副本或发现代数后到达的旧答案不改变当前选择。

## 考虑过的备选方案

- 在操作横幅中展开全部文件：占用提交区域，用户仍需在多个区域间切换，未采用。
- 为对话框建立单独文本副本：会产生两份未保存内容和撤销历史，也绕开已有保存保护，未采用。
- 三栏合并编辑器：当前固定 Core 没有提供三个 Git 阶段的内容与合并动作，不能用当前文件伪造双方及基线。
  本次只暴露已经具备的文本编辑与定位能力。
- 在 Go 中自行解析冲突或按最长路径前缀判断归属：会产生第二套共享规则，未采用；匹配和归属继续调用 Core。

## 后果

提交面板保持紧凑，长列表只创建可见行，对话框和普通编辑器共享保存及撤销行为。
当前内容的匹配仍需要后台完整快照，输入使用延迟合并，超大文件模式不启动这项扫描。
查找达到 Core 的结果上限时数量显示“至少”，不把截断结果当成完整结果。
此对话框不自动暂存文件。暂存需要用户明确操作：所选文件已保存，并且当前修订的扫描确认没有冲突标记后，
“标记为已解决”按钮才可用，点击后只暂存这个文件；用户也可以回到提交面板按现有操作暂存。
操作是否可继续仍以 Core 的真实 Git 状态为准。推送被拒后更新遇到冲突时，横幅的“继续并推送”沿用这里的流程，
见 `.agents/notes/implemented/feature/2026-12-11-git-push-rejected-update.md`。

## 验证

运行以下检查：

```bash
scripts/desktop/desktop-go.sh test ./internal/core ./internal/workbench -run 'Conflict|Vcs|OwnerOf|OperationBanner' -count=1
LITHE_VISUAL_OUTPUT_DIR="$PWD/.artifacts/w1-3/screenshots-final" scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/workbench -run 'TestVisualGitConflictBanners|TestVisualVcsOwnerOf' -count=1
node scripts/i18n/generate-i18n.mjs --check
node scripts/i18n/verify-app-language-localization.mjs
```

真实 Git 测试区分暂存区和工作区，覆盖差异三方标记、Markdown 标题与二进制；
工作台无头测试覆盖首处定位、循环导航、真实输入焦点、保存、关闭保留文档以及迟到扫描和所有权结果。
截图覆盖中英文、明暗主题、溢出列表和窄窗口。无头结果不代表 macOS 和 Windows 原生窗口已经验收，
两端功能矩阵的原生验证状态保留 `pending`。

## 适用范围

- `desktop/internal/core/git_conflict.go`
- `desktop/internal/core/vcs.go`
- `desktop/internal/workbench/git_conflicts.go`
- `desktop/internal/workbench/git_conflicts_view.go`
- `desktop/internal/workbench/vcs_owner.go`
- `shared/platform-feature-matrix/features/git-conflict-navigation.json`
