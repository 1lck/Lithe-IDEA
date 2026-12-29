# Agent 笔记：再次启动交给已在运行的 Lithe

状态：已实现

## 先说结论

Lithe 已在运行时，再执行 `lithe <路径>`、从访达或 Dock 再次启动，不再新开进程。新进程把路径交给正在运行的那个 Lithe（下称“运行副本”），由运行副本把窗口带到前台，打开文件夹或文件，新进程在创建窗口、日志、插件和登录 shell 之前退出。只有找不到运行副本时，新进程才自己启动，并接收之后的启动。`lithe --new-window <路径>` 和单文件窗口里的“以项目打开所在文件夹”仍然另开进程。

## 问题

以前每次启动都新开一个进程和窗口。用户想在已打开的窗口里多开一个项目标签，却得到一个新窗口；多个进程还会同时读写同一份用户数据（偏好、日志、插件状态、会话恢复），互相覆盖。命令行也没有办法区分“复用窗口”和“确实要另开一个窗口”。

## 决策

- **要不要交接由 Core 决定。** Core（共享 Rust 规则层）的 `application.cli.planLaunch` 给出 `handOff`：只有前台启动、没有 `--new-window`、动作是打开欢迎页或打开路径时才为真。桌面端不自己解析参数来判断。
- **跨进程通道用 Viva 的 `app/singleinstance`。** 它在每个用户的固定位置建认领：macOS 和 Linux 上是用户目录里的 Unix socket，Windows 上是带用户 SID 摘要的命名管道。第一个认领成功的进程是运行副本，后来者把参数写给它后退出。认领失败（既交不出去也建不起来）时，新进程照旧自己运行，并记一条 `app.background.operation_failed`（`operation=single_instance_claim`）。
- **实例名包含用户数据目录。** `cli.InstanceID` 由应用 id 和 `store.Dir()` 组成，所以测试或便携配置使用其他数据目录时，不会把启动交给用户日常使用的 Lithe。开发构建再加上可执行文件的路径和修改时间（`cli.DevelopmentBuild`），这样开发构建不会交给安装版；重新编译后的二进制也不会把启动交给仍在运行的旧代码。
- **交出去的是解析后的绝对路径。** 新进程先用 `cli.Target` 把路径转成绝对路径、去掉符号链接，再交出 `--` 加路径。运行副本的工作目录和新进程不同，相对路径到了那边会指向别处；`--` 让以短横线开头的路径仍被当成路径。
- **运行副本不信任收到的参数。** `workbench.LaunchInbox` 在窗口就绪前最多排队 16 个启动，超出的丢弃；窗口就绪后，每个启动都交给当前显示的标签处理，提示也显示在这个标签上。处理时先交给 Core `planLaunch` 再校验一次：不是交接请求的参数（比如带 `--new-window`）会被拒绝并提示。然后用 `cli.Observe` 重新确认路径类型，最后按类型打开：
  - 文件：新开一个单文件标签。
  - 已经打开的文件夹：切到那个标签。
  - 其他文件夹：交给现有的 `openProject`，按“打开项目的位置”设置决定当前窗口、新标签或新窗口。当前显示的是单文件标签时，改用第一个项目标签打开；没有项目标签时，单文件标签按原有规则在新窗口打开项目。
- **认领随窗口事件循环结束而释放。** `App.Run` 在 `RunApplication` 返回后关闭收件箱并释放认领，之后到达的启动被丢弃。`main` 退出前再调一次 `Close`，`Close` 可以重复调用。
- **访达“打开方式”和交接用同一套打开规则。** 访达交给 `OnOpenFile` 的路径也经 `cli.Observe` 判断类型后交给 `openLaunchTarget`：文件夹以前报“不是普通文件”并拒绝，现在按项目打开；提示显示在当前显示的标签上，不再落到后台标签。
- **日志。** 收到交接记 `app.action.performed`，`action=app.launch.handOff`，界面来源 `surface=launch`（Core 日志目录同步加入这个取值）。参数被拒绝或路径失效时，记 `app.notification.operation_failed`（`operation=launch_handoff`），同时在标签上提示。排队超限或窗口关闭后到达的启动被丢弃，记 `app.background.operation_failed`（`operation=launch_handoff`）。

正确做法：新入口要“在运行副本里打开某个路径”时，走 `cli.HandOffArgs` 和 `LaunchInbox`，让运行副本按上面的规则处理。

不要这样做：在桌面端自己判断“这个参数要不要交接”，或在运行副本里不经 Core 校验就直接 `openProject(args[1])`。前者会让两端规则分叉；后者会让一个参数格式不对的启动绕开 `--new-window` 的语义。

## 考虑过的备选方案

- **在 Core 里自己实现跨进程通道。** Core 是同步的纯规则层，没有事件循环。平台 socket 和命名管道 Viva 已经有现成实现，并且在 Lithe-IDEA/Lithe-viva 维护，所以 Core 只保留 `planLaunch` 这条规则。
- **文件锁加轮询文件传路径。** 运行副本无法被及时唤醒，进程崩溃后锁文件和路径文件还会残留。
- **只按用户命名实例，不含数据目录。** 自动化测试和便携配置会把启动交给用户正在用的 Lithe，在用户的窗口里打开测试路径。
- **开发构建与安装版共用实例名。** 开发时执行 `lithe` 会把路径交给安装版，或者交给还没退出的旧开发构建，无法验证新代码。
- **开发构建一律不交接。** 这样就没法在开发构建里验证交接本身。
- **交接时让运行副本另开一个进程。** 这和直接新开进程没有区别，达不到复用窗口的目的。

## 后果

收益：

- 不带 `--new-window` 的启动只会有一个进程写同一份用户数据。
- 路径会在已有窗口里打开，并遵守“打开项目的位置”设置。

代价与限制：

- 每次交接仍会先启动一个进程，让它跑完 Core `planLaunch` 和路径观察，然后退出。
- 运行副本退出后，如果还有 `--new-window` 另开的进程在运行，下一次启动会成为新的运行副本，因为另开的进程从不认领。
- Viva 原先在 Lithe-IDEA/Lithe-viva#84 记录的跨进程认领问题（Unix 并发删除 socket 竞争、Windows 管道服务端未核对用户 SID）已由 `Lithe-IDEA/Lithe-viva#93`（commit `b686bea2`，上游 PR `vivaui/viva#560`）在 Viva 中修复，Lithe 通过升级 `desktop/go.mod` 的固定提交直接获得，未在应用层加绕过代码：
  - Unix 上通过同目录 `<socket>.lock` 文件的 `flock` 串行化建锁、清理与关闭，并在删除 socket 前用 `os.SameFile` 核对 inode，避免误删新运行副本的 socket。
  - Windows 上 `send` 无条件校验管道服务端进程的 user SID 与当前进程一致（`GetNamedPipeServerProcessId` / `OpenProcessToken` / `EqualSid`），不一致或查询失败时直接拒绝而不投递参数；Windows 侧实现已在 macOS 交叉编译验证，尚未在 Windows 真机运行。
- Windows 上把窗口带到前台受系统前台锁限制，还没有原生验收。

运行时资源：

| 平台 | 认领位置 | 所有者与生命周期 | 是否写入发行目录 |
| --- | --- | --- | --- |
| macOS | 用户配置目录 `~/Library/Application Support/viva/` 下的 `.sock` 与 `.sock.lock` | `.sock` 由 Viva 在认领时创建、`Close` 时按 inode 核对后删除，崩溃残留由下次启动串行清理；`.sock.lock`（`0o600`）用于 `flock` 串行化并保留在用户目录 | 否：不进入 app bundle，不影响代码签名或 Sparkle 增量更新 |
| Linux | `/run/user/<uid>/viva/` 下的 `.sock` 与 `.sock.lock` | 同上 | 否 |
| Windows | 命名管道，没有文件 | 随进程存在和消失 | 否：不写入安装目录 |

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/cli ./internal/core ./internal/workbench -run 'TestTarget|TestInstanceID|TestHandOffArgs|TestCLI|TestLaunchInbox|TestHandedLaunches|TestSystemDocumentFolder' -count=1 -timeout=180s`：链接同一 Core 检出。这组测试覆盖：
  - 真实文件和文件夹的类型判断；
  - 实例名按用户数据目录和开发构建区分；
  - 共享 fixture 里的 `newWindow` 与 `handOff`；
  - 收件箱的有界排队与只释放一次；
  - 交接来的文件夹、文件、已打开项目和被拒绝参数在真实工作台里的结果；
  - 访达文件夹按项目打开。
- `scripts/desktop/verify/verify-runtime-bundle-immutability.sh`：确认两个桌面平台的发行目录只读边界没有被破坏。
- 真实两个进程之间的交接（终端执行 `lithe` 时窗口来到前台）还需要 macOS 和 Windows 原生验收；单元测试只覆盖收件箱之后的部分。

## 适用范围

- `desktop/cmd/lithe/main.go`
- `desktop/internal/cli/launch.go`
- `desktop/internal/core/cli.go`
- `desktop/internal/workbench/launch_handoff.go`
- `desktop/internal/workbench/system_document.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/workbench/project_open_destination.go`
- `shared/platform-feature-matrix/features/cli-single-file-mode.json`
