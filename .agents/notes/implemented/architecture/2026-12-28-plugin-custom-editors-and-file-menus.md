# Agent 笔记：插件的自定义编辑器与文件菜单

状态：已实现

## 先说结论

插件可以为一类文件提供自己的编辑器，也可以往这些文件的右键菜单里加菜单项。文档仍归 Lithe：插件编辑器只是同一份文档的另一种显示，未保存标记、撤销和保存都不交给插件。安装插件不会改变文件的打开方式，用户选了才换；插件用不了时退回文本编辑器，选择保留。

## 问题

Markdown 这类文件，插件能画出比源码更合适的编辑界面，但过去只能开在工具窗口或独立标签里，不能接管文件本身的标签，也不知道文档何时被改动。同时，插件没有办法把“导出”之类的操作放到用户右键点文件的地方。

## 决策

- 清单的 `ui.customEditors` 声明编辑器和文件规则，`ui.fileMenus` 声明菜单。哪个文件匹配哪一项、按什么顺序、用户的选择记到哪条规则，全部由 Core 回答。宿主只显示结果，不自己写文件名匹配。
- 用户的选择存在设置 `customEditorChoices`。文本编辑器用“没有选择”表示，因此卸载插件后不需要清理设置。
- 插件通过既有的文档服务读写内容，用 `lithe/host/documents/watch` 得知改动。通知只说文档的最新状态，不带正文，也不排队；插件收到后自己取快照。
- 撤销、重做和保存的快捷键先于插件处理，因为它们操作的是宿主的文档。
- 用户在自定义编辑器里从右向左选择文字，宿主隐藏的文本视图可能仍把光标停在文首。插件可把编辑前后的主选区随同一次编辑发给宿主。宿主核对原文和结果中的两个端点，把原选区和原文记在同一条撤销记录里。
- 查找和替换交给插件自己的查找栏，因为匹配要显示在插件画的内容上，宿主的查找栏只认识源码行。快捷键、菜单和命令仍由宿主统一触发，再经画面连接发一条 `find` 消息；插件不认识时忽略。
- 从搜索结果、诊断等位置跳到某一行时，标签切回文本编辑器，因为插件编辑器没有“行”的约定。
- 菜单可以声明覆盖。覆盖后 Lithe 的菜单收进末尾的子菜单，不会消失。

### 正确做法

- 新增一种会显示文档的入口时，用 `customEditorOf` 判断当前显示的是谁，不要只看文件扩展名。
- 新增文件右键菜单时，用 `withFileMenus` 包住宿主自己的菜单项。

- 先从 `editor/getSelections` 确认宿主支持随编辑保存选区。旧宿主未声明支持时省略这两个字段。收到文档变更通知后，读取同一文档、同一版本的选区和文本。用户在等待期间又移动过光标时，保留用户的新位置。

### 不要这样做

- 不要在插件中凭正文内容猜测一次撤销。两次编辑可能产生完全相同的正文，却需要恢复不同的选区。
- 不要让插件直接写磁盘上的文件来保存。Lithe 会把它当作外部修改，未保存的内容可能因此冲突。
- 不要在宿主里为某个插件的编辑器加分支。

## 考虑过的备选方案

### 安装后自动接管

用户少点一次。但装一个插件就改变所有同类文件的打开方式，出错时用户不知道是谁造成的，两个插件抢同一类文件时也没有合理的先后，所以没有采用。

### 由插件持有文档

插件可以用自己的数据模型。但自动保存、冲突检测、未保存恢复和其他插件读到的内容都要另做一套，还会出现两份不同的正文，所以没有采用。

### 覆盖时完全隐藏 Lithe 的菜单

菜单最干净。但用户会找不到重命名、版本控制等操作，所以改为收进子菜单。

## 后果

- 插件编辑器不需要实现保存和冲突处理。
- 文档快照一次最多 128 KB，更长的文档由插件分段读取，各段必须属于同一个版本。按大文件方式打开的文件（默认超过 16 MiB）只能用文本编辑器，因为 Lithe 不在每次改动后处理它的全文。
- 远程工作区里的插件界面在另一台机器上运行，目前退回文本编辑器。支持远程插件界面后需要重新评估。

## 验证

`./scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run 'TestFilesOpenInThePlugin|TestTheTextEditorStandsIn|TestUndoAndSaveStay|TestDocumentWatchFollows|TestPluginEntriesInFileMenus'` 应全部通过。匹配与选择规则由 `./scripts/desktop/desktop-go.sh test ./internal/core -run 'TestCustomEditorsFollow|TestFileMenusFollow'` 对照 Core 的共享用例。插件编辑器打不开时标签空白，或选择被清掉，都说明决策被破坏。

用 `TestPluginWorkbenchEditViaPluginServiceRPC` 核对选区越界时整批拒绝。用 `TestUndoAndSaveStayTheWindowsInAPluginEditor` 在自定义编辑器获得焦点后按撤销和重做快捷键，核对正文、选区锚点和活动端。

## 适用范围

- `desktop/internal/editorview/hostedit.go`
- `desktop/internal/workbench/pluginworkbench.go`
- `desktop/internal/pluginservice/hostdocuments.go`

- `desktop/internal/workbench/custom_editors.go`
- `desktop/internal/workbench/document_watch.go`
- `desktop/internal/workbench/file_menus.go`
- `desktop/internal/pluginservice/customeditors.go`
- `desktop/internal/pluginservice/filemenus.go`
- `desktop/internal/pluginservice/hostdocumentwatch.go`
- `desktop/internal/core/plugin_file_contributions.go`
