# Agent 笔记：原生窗口标题显示工作区、最近项目与文件

状态：已实现

## 先说结论

窗口的系统标题要让任务栏预览、Alt+Tab 与窗口菜单能区分多个 Lithe 窗口。Windows 上标题固定以本地化的“工作区 N”开头，随后列出该窗口最近使用的至多三个已打开项目，最后追加焦点编辑器中的文件名；标题完整交给 Windows，由系统按显示宽度截断。macOS 只显示项目，Linux 保持“项目 – 文件”，没有项目时显示应用名。

## 问题

多个项目窗口在任务栏上都只显示应用名或相同项目名时，用户只能根据缩略图判断要切换的窗口。只改应用内的标题栏，不能让系统窗口切换器得到相同信息；两个同名项目（例如同一仓库的两个检出）也需要能区分。Issue #3186 进一步要求 Windows 的每个窗口有稳定可区分的“工作区 + 编号”，并带上该窗口最近打开的几个项目，方便在同时打开多个项目或多个同项目窗口时切换。

## 决策

- **Windows 标题格式。** 以 `desktop.title.workspace` 词条生成“工作区 {number}”，后面各段使用 IntelliJ 同样的 en dash 分隔（`" – "`）。随后列出当前窗口最近使用的最多三个已打开非单文件项目，最近一次打开或激活的排最前；最后追加当前焦点编辑器组的文件名。焦点在终端、工具页或空组时不追加文件。欢迎页只显示“工作区 N”；单文件窗口显示“工作区 N – 文件名”，文件父目录不算已打开项目。
- **工作区编号。** `allocateWorkspaceNumber` 以同一用户数据目录（Windows 路径先清理并转小写，避免大小写差异划分成两个池）的哈希为前缀，在 `Local\Lithe.Workspace.<hash>.` 命名互斥量（named mutex；Windows 内核对象，关闭句柄或进程结束时由系统回收）池中取最小空闲编号。编号在窗口生命周期内保持不变；窗口关闭或进程崩溃后自动释放并可被下一个窗口复用。`Local\` 命名空间只在当前登录会话内可见，正好对应共享任务切换器的窗口集合。分配失败时记录 `app.background.operation_failed`（operation 为 `workspace_number`），标题退回“工作区 1”，不阻止窗口打开。`releaseWorkspaceNumber` 幂等关闭句柄，供窗口关闭和 `Run` 退出路径调用。
- **最近使用顺序。** `windowSessions.recentTabs` 记录打开标签的最近使用顺序，由 `noteProjectOpened` 与激活路径 `noteProjectUsed` 移到最前，由 `forgetProject` 在关闭或脱离时移除。恢复会话时尚未访问的后台标签按标签栏顺序补在末尾，确保不遗漏。单文件标签不进入项目列表，只贡献当前文件名。
- **不手动截断。** `windowsWindowTitle` 把完整标题交给 `window.SetTitle`，由 Windows 在任务栏和 Alt+Tab 中自行截断；不要为显示宽度砍掉项目名或文件名。
- **平台差异。** macOS 标题只包含项目名，窗口自己的标签栏已经显示文件；Linux 保持“项目 – 文件”。`windowTitleFor(goos)` 把平台作为参数，让 macOS 规则可在任意宿主上单测；`syncWindowTitle` 在 `page` 顶层调用，欢迎页和单文件页也能同步 Windows 编号标题。
- **同名项目附加父目录名。** 当其它打开的项目名称相同时，`projectDisplayName` 在项目名后附加上一级目录名，使两个检出可以区分；远程项目显示连接信息。

正确做法：新增标题内容时在 `windowTitle.go` 计算并复用 `recentProjectTabs` 的窗口内顺序；需要编号时只通过 `allocateWorkspaceNumber` 获取并在窗口关闭时释放。

不要这样做：不要在标题函数里读最近项目文件或猜测其它窗口状态（缓存可能包含已关闭窗口）；不要用计数文件、文件锁或注册表持久化编号（崩溃会留下过期编号，还要处理清理和并发）；不要把编号当成跨登录会话或跨用户身份。

## 考虑过的备选方案

- **只更新网页标题。** 未采用。网页标题不是原生窗口标题的可靠同步契约。
- **把工具名称或最近编辑文件放进标题。** 未采用。会让标题频繁变化，并且工具页只显示项目是既定的产品选择。
- **从持久化缓存中猜测项目列表。** 未采用。缓存可能包含已关闭的窗口，也无法证明目录归属。
- **只用标签栏顺序列出项目。** 未采用。最近使用顺序才能让用户刚切换过的项目出现在标题前部。
- **用计数文件或注册表保存窗口编号。** 未采用。进程崩溃会泄漏编号，删除与并发冲突都需要额外清理；命名互斥量由系统随句柄或进程结束回收，不留下需要清理的文件。
- **用进程 ID 或启动时间作为编号。** 未采用。数值不连续也不稳定，用户无法直观得到“工作区 1、工作区 2”。
- **由 Lithe 按像素截断标题。** 未采用。Issue 明确要求完整设置标题，让 Windows 按任务栏和 Alt+Tab 的可用宽度截断。
- **把最近项目做进跨窗口全局列表。** 未采用。本次决定当前工作区只列本窗口标签，跨窗口继续走最近项目（见[项目菜单的当前工作区与最近项目](2026-12-18-project-menu-current-workspace.md)）。

## 后果

- Windows 任务切换器中每个窗口有稳定编号，可以区分同一项目的多个窗口，并能看到该窗口最近使用的项目与当前文件。
- 标题长度随项目名增长，但完整交给系统截断；Lithe 不额外限制。
- 最多显示三个项目，第四个及更早的项目不在标题中，仍可在标签栏和当前工作区菜单看到。
- 每个窗口持有一个命名互斥量句柄，开销固定且很小；编号在窗口关闭后可被新窗口复用，重新打开窗口不保证得到原编号。
- 如果编号分配失败，标题会退回“工作区 1”，可能与其他失败窗口重复，诊断包中会有 `workspace_number` 背景失败记录。
- macOS 与 Linux 的标题行为不变：macOS 只显示项目，Linux 显示项目与当前文件。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/workbench -run 'TestWindowsWindowTitle|TestWindowTitleKeepsNonWindows|TestWindowTitleForUsesRequestedPlatform|TestAllocateWorkspaceNumber|TestProjectDisplayNameTellsSameNamedProjectsApart' -count=1 -timeout=300s`：覆盖 Windows 中英文标题、最多三个项目与最近使用顺序、关闭项目后的顺序、单文件标题、非 Windows 标题不变，以及命名互斥量的唯一性、大小写归一、释放复用与幂等。
- 真实 Windows 窗口验收（2026-12-18，amd64，独立 `APPDATA` 隔离）：启动两个窗口分别打开不同项目，读取 Win32 顶层窗口标题确认出现“工作区 1/2”与项目名；在同一窗口交接打开其它项目与单文件，确认标题按最近使用顺序更新并显示当前文件；关闭窗口后新窗口复用编号；结束时关闭全部本次启动的 Lithe 进程。命令与抓取结果见 PR 说明。
- macOS 与 Linux 标题规则只有单元测试覆盖，未在对应宿主机实机验收。

## 适用范围

- `desktop/internal/workbench/window_title.go`
- `desktop/internal/workbench/window_number_windows.go`
- `desktop/internal/workbench/window_number_other.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/workbench/app.go`
- `desktop/internal/workbench/window_title_test.go`
- `desktop/internal/workbench/window_number_windows_test.go`
- `shared/platform-feature-matrix/features/windows-taskbar-project-titles.json`
