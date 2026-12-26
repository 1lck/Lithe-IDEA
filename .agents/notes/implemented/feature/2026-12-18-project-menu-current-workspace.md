# Agent 笔记：项目菜单的当前工作区与最近项目

状态：已实现

## 先说结论

标题栏项目菜单的第一段改名为“当前工作区 / Current Workspace”，列出当前窗口这个 Lithe 实例里打开的所有项目标签（包括单文件文档标签），点击即可切换；它不跨窗口。最近项目不再重复显示本窗口已经打开的项目，只用于切换其它窗口或重新打开已关闭项目。只有当前活动标签行提供关闭 X；其它打开标签不显示 X；最近项目行的 X 仍只移除记录。

## 问题

Issue #3186 反馈多项目场景下，点击任意窗口的项目菜单只看到当前活动项目，看不到同一窗口标签栏中已经打开的其它项目；同时“打开的项目 / Open Projects”这个名字容易被理解为所有窗口的全局列表。讨论结论是一个窗口是一个独立实例，当前工作区只服务本窗口，跨窗口仍走最近项目。

## 决策

- **当前工作区只列本窗口的 `sessions.list`。** 对每个 `project != nil` 的标签绘制一行项目名、路径、Git 分支与远程位置；单文件标签显示文件名与文件路径，并使用 `document:<slot>` 键，避免父目录相同的多个单文件标签键冲突。
- **点击非活动标签切换。** 行点击命中后关闭菜单，在 `ui.After` 中记录 `workspace.tab.show` 并调用 `sessions.activate(target)` 显示目标标签；同时清空 `restoreActive`，与标签栏切换一致，避免启动恢复流程把焦点抢回。当前活动标签行点击只关闭菜单。
- **活动标签行与 X。** 当前活动项目行带选中背景与关闭 X（`workspace.close`，关闭项目）；非活动打开标签行没有 X，只作为切换项；需要关闭非活动标签时使用标签栏上的 X。这样同一个“当前工作区”区段内不会出现两个含义不同的 X。
- **最近项目排除本窗口所有已打开项目。** `menuRecents` 使用 `recentProjectIsOpen` 检查 `sessions.list` 的所有标签；单文件标签的父目录不算已打开项目，因此该目录仍可留在最近项目。最近项目继续包含其它窗口打开的项目和已经关闭的项目。
- **最近项目行的 X。** 继续移除最近记录，不打开、不删除目录、不关闭菜单（见[项目菜单独立移除最近记录](../bug-fix/2026-11-20-project-menu-remove-recent.md)）。
- **i18n。** 区段标题使用共享词条 `desktop.title.currentWorkspace`（`Current Workspace` / `当前工作区`），不硬编码界面文字。
- **不做跨窗口全局列表。** 当前工作区不读取其它窗口的打开状态；在其它窗口打开的项目仍通过最近项目访问。重复打开同一项目的窗口去重属于单独需求，不在本次实现。

正确做法：在 `chrome_view.go` 的 `projectMenu` 里从 `a.sessions.list` 取当前窗口标签；判断某个最近项目是否已打开时调用 `recentProjectIsOpen`，不要只比较 `a.project`。

不要这样做：不要从最近项目缓存推导当前工作区（会包含已关闭窗口和已删目录）；不要把最近项目过滤成只排除当前活动项目，否则同窗口其它标签会在两个区段重复出现；不要在项目菜单里为单文件标签使用父目录作为标题或键。

## 考虑过的备选方案

- **把“打开的项目”扩展成跨所有窗口的全局列表。** 每个窗口是独立进程，加载其它进程的标签并切换需要新的窗口间协议；Issue 讨论明确不采用，跨窗口继续使用最近项目。
- **保留旧标题只增加其它标签。** “打开的项目”仍会让用户误以为是全局列表，因此改名为当前工作区。
- **非活动标签也在菜单里放关闭 X。** 可在菜单里直接关闭后台标签，但会与最近项目 X 的“移除记录”以及活动项目 X 的“关闭项目”并排，容易误操作；标签栏已经提供每个标签的关闭按钮，菜单里只保留活动项目的关闭 X。
- **把单文件文档排除出当前工作区。** 单文件标签就在窗口标签栏里，排除后菜单会少掉用户可见的打开内容；因此列出文件名并支持切换，但不把它当成最近项目里的项目目录。

## 后果

- 用户在任意窗口打开项目菜单，可以看到并切换本窗口所有打开的项目标签与单文件文档。
- 最近项目列表更干净：本窗口已打开项目不再重复出现；关闭项目后它才会回到最近项目。
- 单文件标签显示为文件名而非父目录名；其父目录出现为最近项目时不会被视为已打开项目。
- 跨窗口切换仍需通过最近项目，没有全局“所有窗口”视图。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/workbench -run 'TestProjectMenuListsEveryOpenTabAndSwitches|TestProjectMenuRecentsExcludeEveryProjectOpenInWindow|TestProjectMenuListsStandaloneDocumentInCurrentWorkspace|TestProjectMenuRemovesRecentRecordWithoutOpeningOrDeleting' -count=1 -timeout=300s`：覆盖当前工作区列出并切换所有标签、最近项目排除所有本窗口打开项目、单文件文档行与最近项目行为，以及原移除记录/关闭活动项目 X 回归。
- `scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/workbench -run 'TestVisualProjectMenu(CurrentWorkspace|Remove)' -count=1 -timeout=300s`：生成明暗主题、中英文真实渲染截图（`LITHE_VISUAL_OUTPUT_DIR` 指定输出目录），核验当前工作区两行、活动行 X、非活动行无 X、最近项目只显示另一窗口项目及移除 X。
- 真实 Windows 窗口验收中确认窗口标题使用同一窗口标签集合；项目菜单的鼠标命中与切换由 Viva 无头测试覆盖，未在真实窗口逐项点击中英文菜单。

## 适用范围

- `desktop/internal/workbench/chrome_view.go`
- `desktop/internal/workbench/chrome.go`
- `desktop/internal/workbench/recent_remote.go`
- `desktop/internal/workbench/project_menu_test.go`
- `desktop/internal/workbench/project_menu_visual_test.go`
- `shared/i18n/messages.json`
- `shared/platform-feature-matrix/features/workspace-open-switch.json`
