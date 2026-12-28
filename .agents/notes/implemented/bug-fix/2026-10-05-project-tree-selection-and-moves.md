# Agent 笔记：项目树独立选择与批量移动

状态：已实现

## 先说结论

目录是一个独立选项，选择目录不会让它的后代一起高亮。目录名称负责选择，箭头或目录名称双击负责展开；上下方向键移动选择，左右方向键展开、折叠或进入显示子项、返回显示父项。拖动一个已选项时携带完整选择集合，移动目录时按整个目录处理，后代不再单独移动。可见行、选择修正和多选规则由 Rust Core 计算，界面层不再增加这类共享规则。

## 问题

目录后代继承高亮，看起来像全选，点击大目录还可能卡顿。原选择集合只包含目录，但显示层沿父路径判断选中。拖动只提供单个文件 URL，目录没有拖动入口，项目树也没有移动接收端。普通点击同时触发展开，递归的非懒加载视图会实例化全部已展开行，选择成本与展开成本必须分开。

## 决策

### 选择语义

- 选择和展开是两种动作：单击只选择，双击或点击箭头才展开或折叠。
- 行高亮和右键目标只使用明确的选择集合。修饰键点击增减单项，Shift 只在需要范围时读取可见行顺序。
- 上下方向键只选择可见行，不打开文件；选择变化后滚动到焦点项。
- 目录变化时的选择修正、可见行计算和多选（普通、修饰键、Shift 与批量目标）由 Core 的 `workspace.projectTree.rows` 和 `workspace.rowSelection.reduce` 完成（[#1800](https://github.com/1lck/Lithe-IDEA/issues/1800)）。

正确示例：同时选择 `src`、`src/A.java`、`README.md`，拖到 `archive`，实际只移动 `src` 与 `README.md`，后代随目录移动。不要将 `src/A.java` 再移动一次，也不要为了目录高亮去遍历或加载未展开的后代。

### 项目树中的插件内容、草稿与控制台

同一棵树里可以有文件、插件提供的库、临时文档和运行会话。它们共用滚动区域和行号分配器。只有文件行有工作区路径。选择其余行时清空文件选择，按插件和节点标识、草稿存储键或会话标识找回选中项。两个会话同名时，打开其中一个必须回到对应的输出，不能靠显示名查找，也不能启动新进程。

展开插件根才订阅视图，收起后结束订阅。展开临时文件目录时只在后台读取草稿头，首次写入、丢弃或另存完成后再更新列表。读取失败可重试，收起后重新展开会建立新列表，先前的读取不能向它回写。单击叶子只选中，双击或回车才打开。文件批处理、拖动和删除始终只接收文件目标。

### 懒加载与视口

只为视口及少量相邻行创建控件。目录变化时重新测量可见树中最长名称，保证最长行尚未滚入视口时也能横向滚动。这一策略仍需遍历已加载且展开的行，不等于完整的增量虚拟树。

### 监听与重列

项目级递归原生监听与项目搜索共用，后台先由 Core 过滤隐藏路径，再只重列已加载的相关目录。事件队列有界；丢失事件或积压超限时重列已展开目录。同一目录的列出请求同一时刻最多一个在途，过期结果不发布。

重列复用仍存在的节点和已加载子树；选中的子节点消失时回退到最近仍存在的父目录；文件插在视口上方时按原可见行及像素偏移锚定。根目录不可用时释放失效监听并提供重试，关闭项目时释放共享监听。

Linux 的递归监听需要逐目录注册，暂时沿用按需目录监听，最多 128 个，超限时记录并提示，优先保留展开目录。

### 本地单项重命名和拖移

窗口可以提前提示重名，但不能用之前查到的空名额覆盖后来出现的条目。保存相关文档后，项目树在后台调用 Core 的 `workspace.renameEntry`，不再自行调用 `os.Rename`。Core 拒绝重名时提示「已有同名条目」，原标签页不动；只有成功后才迁移标签、目录标记和本地历史，再刷新项目树和 Git。只改大小写的合法重命名也由 Core 判定。

移动过程中关项目或退出时，让窗口继续响应，把关闭推迟到移动结果已处理、目录标记和本地历史的写入都已结束。不能只等磁盘上的改名：例如 `src` 已变成 `lib`，但标记还没落盘，此时取消项目任务会让重新打开的项目仍把 `src` 当成源码目录。树和 Git 的读取可以随项目取消，不需要为了退出等待所有后台任务。

若改名前正在核对磁盘内容的标签被淘汰，文档移除后要把未完成的检查按失败交还给每个等待者，且只通知一次。这样改名会在写盘前中止，关闭项目也不会等一个永远不会再收到的回执。

本地剪切粘贴也在保存相关文档后调用 Core 改名，持有项目写入名额直到文档路径和目录标记迁移完成；远程移动仍使用独立入口。对不支持排他改名的卷，Core 契约允许降级为先检查再移动，因此不能把此修复当作所有文件系统都支持原子改名的保证。

### 系统文件剪贴板与树焦点（#2787）

树单击预览文件时保留行焦点，Ctrl/Cmd+C、X、V 和 Delete 只注册在树元素上。Enter、双击和“打开选中文件”仍把焦点交给编辑器；不要在窗口全局拦截这些按键，否则编辑器和弹窗内的复制、删除也会误操作树文件。

本地复制通过 Viva（桌面界面框架）的系统文件剪贴板接口发布绝对路径，粘贴按用户操作读取系统文件列表。远程文件的本地占位路径不能代表远程内容，因此仍保留远程工作区私有剪贴板。文件内容读取、复制、改名与重名后的重试都在后台；目录菜单每帧构造时不读取其他应用的剪贴板，避免外部剪贴板所有者阻塞窗口。

本地剪切必须绑定操作系统的剪贴板写入序号。macOS 用 `NSPasteboard.changeCount`，Windows 用 `GetClipboardSequenceNumber`，只在用户操作时取值，不轮询。即使外部应用重新复制相同文件列表，也不能沿用之前的剪切所有权；缺少可靠写入序号的平台保留原有私有剪切。正确例子是剪切 `a.txt` 后复制一段文字，再粘贴时不移动 `a.txt`；不要只比较文件列表是否相同就决定移动。

Core 用 `workspace.planPaste` 选择名字，以排他复制或改名确认目标没有被占用。跨项目复制通过 Core 的独立来源根校验，桌面端只提交用户系统剪贴板授权的来源；插件工作区权限仍限定在上下文根。剪切成功后更新打开的文档、目录标记和构建关联根，再允许项目关闭。

本地新建文件/目录和建副本同样在后台通过 Core 执行并持有项目写入名额直到树刷新和状态更新完成：新建调用 `workspace.createEntry`，在输入框未关闭前以代次序号隔离迟到拒绝（`entry_exists` 保持原输入框并显示重名提示）；建副本从父目录读取同级条目名后调用 `workspace.planDuplicate` 规划副本名称（如 `.gitignore copy`），再调用 `workspace.copyEntry` 进行不覆盖复制并在遇重名时有界重算，不再在 Go 平台层实现递归复制。远程工作区仍走独立的远端主机接口。

### 批量移动（设计要求，Viva 尚未实现）

拖动已选集合时，界面携带完整选择。工作区模块复用文件操作端口，后台预检整个集合，排除父子重复、根目录、同名目标、越界符号链接和移入自身或后代。当前目录中的项目保持原位。

未保存文档在历史记录前后检查，成功项立即更新打开文档，再迁移历史和目录标记。批量操作期间持有批量标志，工作区切换后停止后续项。中途失败不自动回滚已成功项，因为回滚可能覆盖期间发生的外部编辑；界面提示完成数量与剩余项。

## 考虑过的备选方案

- 给每个库或草稿构造一个文件路径可以复用文件菜单，但路径可能和真实文件冲突。把两类选择分开还可以阻止删除操作落到上一次选中的文件。

- 仅修复高亮：无法补齐批量移动，不能满足完整操作链。
- 点击目录仍展开：把选择和大目录布局绑在同一次动作上，不采用。
- 完整替换为原生树控件：会扩大菜单、图标、定位和滚动的改动范围，本次保留现有行呈现。

## 后果

独立选择减少误解，目录移动不需要枚举磁盘后代，懒加载避免为屏幕外每行启动图标任务。代价是需要维护原生输入适配器，真实拖动和大目录性能仍需实机验收。

当前 Viva 已具备独立选择、多选、右键菜单和本地系统文件剪贴板入口。批量拖移的设计要求与实现验收仍按对应功能矩阵记录；无头用例不能替代真实 macOS / Windows 的系统剪贴板和拖动验收。

## 验证

- 运行 `scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run '^TestProject(ViewAppears|ScratchTree|Consoles|TreePluginPackages)' -count=1`，检查订阅时机、文件目标隔离、草稿恢复、会话选择和折叠。

- `scripts/desktop/desktop-go.sh test ./internal/core ./internal/workbench -run 'Test(ProjectTree|ProjectCloseWaitsForClipboard|ProjectCloseWaitsForCreateAndDuplicate|ClipboardCopy|PlanWorkspacePaste|PlanWorkspaceDuplicate)' -count=1`：覆盖共享复制与建副本规划 fixture、新建与建副本经 Core 不覆盖执行及迟到应答隔离、系统剪贴板菜单与快捷键、重名不覆盖、外部替换后旧剪切失效、编辑器/弹窗作用域和慢写期间输入及关闭。
- `scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual ./internal/workbench -run '^TestVisualProjectTreeClipboardAndDelete$' -count=1`：设置 `LITHE_VISUAL_OUTPUT_DIR` 后生成明暗主题、中英文的外部文件粘贴菜单和 Delete 确认截图；Windows 资源管理器双向互通仍需本机 Windows 验收。

- `scripts/desktop/desktop-go.sh test ./internal/workbench -run '^TestProjectCloseWaitsForTreeMove$' -count=1`：分别暂停改名回执、历史迁移和目录标记写入，确认关闭不会提前完成；关闭后从存储检查标记、历史路径和快照内容。
- `scripts/desktop/desktop-go.sh test ./internal/workbench -run '^Test(EvictingTabDuringRenameCheckAllowsProjectClose|ProjectCloseVerifiesMovedTabAfterRenameReceipt)$'`：检查源标签被淘汰时改名中止且项目仍能关闭，以及保留打开的标签时会话记录的是新路径。
- `scripts/desktop/desktop-go.sh test ./internal/workbench -run '^TestProjectTree(HonorsCoreRenameRefusal|CaseOnlyRenameKeepsOpenTab|RenameOntoExistingFile|DragOntoExistingFile|DragIntoAvailableName)$' -count=1`：检查 Core 拒绝时文件和标签不动、已有重名提示、无冲突拖移和仅改大小写。
- `scripts/desktop/desktop-go.sh test -race ./internal/workbench -run TestProjectTree -count=3`：覆盖真实文件系统的新增、删除、空目录变化、视口锚定、过期结果、监听关闭和根目录重试。其中 `TestProjectTreeBatchSelectionFollowsCore` 覆盖批量选择与 Core 的一致性。
- `scripts/desktop/desktop-go.sh test ./internal/workbench -run '^$' -bench '^BenchmarkProjectTreeResize1000$' -benchmem -benchtime=1s -count=3`：固定 1,000 行并反复改变窗口宽度，只统计无头布局。
- 多选、拖动和真实 macOS / Windows 窗口行为仍需实现并验收。
- `./scripts/agent-notes/verify-agent-notes.sh`

## 适用范围

- `desktop/internal/workbench/filetree_project_views.go`
- `desktop/internal/workbench/filetree_scratches.go`
- `desktop/internal/workbench/filetree_packages.go`
- `desktop/internal/workbench/filetree_project_views_test.go`
- `desktop/internal/workbench/filetree_scratches_test.go`

- `desktop/internal/workbench/filetree.go`
- `desktop/internal/workbench/filetree_menu.go`
- `desktop/internal/workbench/filetree_duplicate.go`
- `desktop/internal/workbench/filetree_test.go`
- `desktop/internal/workbench/filetree_clipboard.go`
- `desktop/internal/workbench/filetree_clipboard_test.go`
- `desktop/internal/workbench/filetree_create_duplicate_test.go`
- `desktop/internal/workbench/documents.go`
- `desktop/internal/fileclipboard`
- `desktop/internal/core/file_changes.go`
- `desktop/internal/core/project_tree.go`
