# Agent 笔记：更新时关闭并重开所有窗口

状态：已实现

## 先说结论

每个 Lithe 窗口是独立进程，各自有自己的 updater。安装更新的窗口现在先通过窗口更新收件箱请其他窗口走正常退出流程关闭、等它们进程结束、写好重开清单，才交给安装器；新版本启动时读清单，在本窗口恢复被替换窗口的项目，并为每个其他窗口另起一个窗口。单窗口时流程与以前完全一致。

## 问题

issue #3278：Windows 上开多个窗口，点更新只关闭当前窗口；切到另一个窗口仍显示有更新、还能再点更新。期望下载后所有窗口关闭，更新后重新打开所有窗口。

根因：

- `--new-window` 进程（`launchClient`）不领取 viva 的 singleinstance，窗口之间没有通道。
- `installUpdate()` 只调用本进程的 `sessions.closeAll`，然后 `appupdate.Install`；Windows 的 viva helper 只 `Wait-Process` 父进程 PID，然后静默跑 NSIS 并重启一个不带参数的窗口。
- 其他窗口进程仍占着旧可执行文件和库，安装器替换失败或跳过，那些窗口继续运行旧版本；重启也不会恢复其他窗口。

## 决策

- 每个真实窗口在 `Run()` 期间用 `singleinstance` 领取以随机 token 命名的更新收件箱，并在 `<prefs>/update-windows/<token>.json` 登记收件箱 id 和进程身份（pid、启动时间、命令，复用 `processledger.Self/Alive`）；窗口循环结束即删除登记并释放收件箱。单文件窗口和测试里没有 `store` 的窗口不登记。
- 安装窗口在 `installUpdate` 关闭自己的项目后，在后台读取登记文件（跳过自己，清掉已死进程或无法解析的记录），用 `filelock.TryAcquire` 防止两个窗口同时安装，向其他窗口发严格校验的关闭请求（标记、nonce、一次性回复收件箱、目标 token），等待每个窗口的回复和进程退出（有界 60 秒）。
- 其他窗口收到请求后在窗口线程走 `closeAllWithCancel`：用户保留未保存文件时回复未关闭并保持窗口，否则回复已关闭并附上本窗口要重开的内容（项目列表与 active，或单文件路径），然后退出应用。
- 任一窗口未关闭或超时则不调用安装器，`updateFailed` 记日志并显示本地化原因（`desktop.updates.otherWindowsOpen` / `desktop.updates.alreadyInstalling`），保留 `Ready` 以便重试。
- 全部关闭后写 `update-reopen.json`（本窗口标记 primary，其余各一条）。新版本启动时 `restoreStartupProjects` 在后台读取并先删除该清单，为每个其他窗口用 `launchClientArgs` 另起 `--new-window -- <路径>`，在窗口线程用 `restoreProjects` 恢复 primary 的项目；没有清单时照旧恢复上次工作区会话。
- 跨平台共用同一套实现；viva 模块不改。

## 考虑过的备选方案

- 修改 viva 的 Windows helper 等所有 Lithe 进程退出：仍无法让其他窗口自己关闭（会变成强杀或无限等待），也不能恢复它们打开的项目，且改动在另一个仓库。
- 用轮询共享文件通知其他窗口关闭：违反空闲不轮询的约束，singleinstance 收件箱已有事件驱动通道。

## 后果

- 其他窗口有未保存文件时会在各自窗口弹出保存提示，安装窗口最多等 60 秒；用户取消则该次更新不执行，需要重新点击安装。
- 被关闭的其他窗口只按 active 项目重开一个窗口；同一窗口里额外的项目标签不会自动恢复（主窗口由工作区会话/重开清单恢复标签）。
- 安装窗口因其他窗口未关闭而中止时，它自己的项目标签已经关闭，与安装器拒绝时的现有行为一致。

## 验证

`./scripts/desktop/desktop-go.sh test ./internal/workbench -run 'TestUpdateClosesOtherWindowsAndReopensThem|TestUpdateStopsWhenAnotherWindowStaysOpen|TestOtherUpdateWindowsSkipsOwnDeadAndUnreadableRecords|TestRestoreStartupProjectsOpensOtherWindows|TestCloseForUpdateAnswersAndQuits' -count=1` 通过，既有更新相关测试通过；`GOOS=windows GOARCH=amd64` 交叉编译 `./internal/workbench ./internal/cli ./internal/processledger` 通过。未在 Windows 真机或 Parallels 上验证实际多窗口更新流程。

## 适用范围

- `desktop/internal/workbench/update_multi_window.go`
- `desktop/internal/workbench/updates.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/workbench/project_open_destination.go`
- `desktop/internal/workbench/app.go`
- `desktop/internal/workbench/plugin_delta.go`
- `desktop/internal/cli/launch.go`
- `desktop/internal/processledger/processledger.go`
- `shared/i18n/`
