# Agent 笔记：Windows 受管运行时暂存目录重命名与清理有界重试

状态：已实现

## 先说结论

Windows 上解压受管运行时（如包含 `lib\src.zip` 的 JDK）后，杀毒软件或索引服务会短暂打开刚写入的文件。此时立即把 `.staging-<id>` 改名为正式目录 `install-<id>` 会返回 `ERROR_ACCESS_DENIED`，随后回滚删除该文件又会返回 `ERROR_SHARING_VIOLATION`，导致用户反复重试仍然失败。现在 `pluginruntime` 在 Windows 上对这两类瞬时文件占用做有界、可响应取消的指数退避重试，并在历史遗留的 `.staging-*` 仍被占用时记录诊断后允许新一次准备继续。

## 问题

`Manager.Prepare` 和 `Manager.InstallTo` 在解压并通过校验后，直接调用一次 `os.Rename` 发布暂存目录；失败后 `defer` 直接调用一次 `os.RemoveAll` 清理。在 Windows 上，只要目录下任意子文件被其他进程以不带 `FILE_SHARE_DELETE` 的句柄打开，父目录改名会立刻失败（`ERROR_ACCESS_DENIED`），删除被占用的子文件也会立刻失败（`ERROR_SHARING_VIOLATION`）。如果上一次失败留下的 `.staging-*` 还在被扫描，`removeAbandoned` 还会阻断下一次准备。

## 决策

- **平台判定分离**：只在 Windows（`fs_windows.go`）把 `ERROR_ACCESS_DENIED`、`ERROR_SHARING_VIOLATION`、`ERROR_LOCK_VIOLATION`（以及删除时的 `ERROR_DIR_NOT_EMPTY`）视为可重试的瞬时占用；其他平台（`fs_other.go`）保持零重试，非瞬时错误始终立即失败。
- **有界、可取消重试**：`fs_retry.go` 对暂存目录重命名使用 30 秒预算（`renameRetryBudget`），对清理和空目标移除使用 5 秒预算（`removeRetryBudget`），在上下文已取消时缩短为 500 毫秒（`cancelledRemoveRetryBudget`），退避间隔从 25 毫秒翻倍至上限 250 毫秒；预算同时计入退避等待与实际 `op()` 墙钟耗时。`removeCleanup` 在中途取消时停止重试并保留底层锁错误，不把 `context.Canceled` 混入非取消失败。
- **单次终态诊断**：重试后成功或延迟清理只在终态通过 `Progress.Cause` 上报一次带尝试次数的原因；`pluginservice/runtimes.go` 和 `workbench/command_installers.go` 均将其转发给 `recordPluginRuntimeIssue`，记为 `WARN` `app.storage.maintenance_failed`，不逐次刷日志。
- **共享遗留清理预算且不阻塞新准备**：`removeAbandoned` 在所有遗留临时条目（`.staging-*`、`.archive.*`、`.archive-`）间共享一份 `removeRetryBudget`；遇到仍被瞬时占用的旧条目（且当前未取消）时记录诊断并继续，新准备和 `atomicfile.WriteWithCheck` 仍使用全新的随机名称，`Find`/`Verify` 忽略这些临时条目。

### 正确做法

- 在 `pluginruntime` 内统一经 `renameStaging`、`removeStaging`、`removeCleanup` 处理暂存目录改名与删除，使 `Prepare` 和 `InstallTo` 共用同一重试预算和取消语义。
- 通过 `Manager.hooks` 注入瞬时错误和无休眠 `wait`，在单测中确定性地覆盖重试、耗尽、取消和遗留目录场景。

### 不要这样做

- 不要在非 Windows 平台或非瞬时错误（如磁盘已满、路径冲突）上重试。
- 不要吞掉重试耗尽或延迟清理的错误而不通过 `Progress.Cause` 交给宿主日志边界。
- 不要在测试中用真实 `time.Sleep` 等待锁释放；Windows 原生测试通过不带 `FILE_SHARE_DELETE` 的 `windows.CreateFile` 句柄精确复现 `ERROR_ACCESS_DENIED` 与 `ERROR_SHARING_VIOLATION`。

## 考虑过的备选方案

### 备选方案一：只增大重试等待而忽略历史遗留 `.staging-*`

优点是改动行数更少。但若上一次崩溃或杀软长时间扫描导致旧 `.staging-*` 仍被占用，`removeAbandoned` 仍会让用户每一次点击“重启服务器”立即失败。因此允许在记录诊断后跳过仍被瞬时占用的旧 `.staging-*`。

### 备选方案二：复制文件到目标目录代替重命名

优点是可以绕开对父目录改名的限制。但 JDK 等运行时体积大、文件数多，复制无法保证原子发布，还会再次写出整份 `lib\src.zip` 并二次触发杀毒扫描，放大失败概率与磁盘消耗。

## 后果

- 收益：Windows 下杀毒软件短暂扫描刚解压的运行时不再导致首次安装或修复反复失败；正常无锁路径没有任何额外延迟或日志；取消操作可立即退出且清理仍保持有界。
- 代价：若目标目录存在持续的权限拒绝（超过 30 秒预算），重命名失败提示会比原先慢最多 30 秒；遗留目录清理在每次 `Prepare` 中最多共享消耗 5 秒预算，仍被锁定的条目会留待下次准备时清理。
- 触发重新评估的条件：如果后续出现杀软扫描耗时稳定超过 30 秒或返回新的瞬时 Win32 错误码，再依据实测日志调整预算或错误集合。

## 验证

- macOS 与跨平台确定性单测：`./scripts/desktop/desktop-go.sh test -race -count=1 ./internal/pluginruntime/... ./internal/pluginservice/...`
- Windows 原生稳定性与 NTFS 锁句柄回归（在 Parallels Windows 11 VM 中运行）：`go test -v -count=1 ./internal/pluginruntime/...`，覆盖 `TestWindowsPrepareRecoversWhenScannerHoldsExtractedFile`、`TestWindowsInstallToRecoversWhenScannerHoldsExtractedFile`、`TestWindowsRemoveStagingRecoversFromSharingViolation`。
- 稳定性门禁：`./.agents/skills/write-stable-tests/scripts/test-stability-macos.sh --package ./internal/pluginruntime --filter '^Test'`

## 适用范围

- `desktop/internal/pluginruntime/fs_retry.go`
- `desktop/internal/pluginruntime/fs_windows.go`
- `desktop/internal/pluginruntime/fs_other.go`
- `desktop/internal/pluginruntime/runtime.go`
- `desktop/internal/pluginruntime/install_to.go`
- `desktop/internal/pluginruntime/fs_retry_test.go`
- `desktop/internal/pluginruntime/fs_windows_test.go`
- `desktop/internal/workbench/command_installers.go`
- `desktop/internal/workbench/command_downloads_test.go`
