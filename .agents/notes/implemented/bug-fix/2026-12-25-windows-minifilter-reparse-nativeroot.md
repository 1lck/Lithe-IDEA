# Agent 笔记：Windows 沙箱微过滤驱动下 `os.Root` 触发 `ELOOP` 的受限根兼容方案

状态：已实现

## 先说结论

在深信服安全工作空间（`SfUemDesktop.exe` / aTrust）等使用 Windows 文件系统微过滤驱动（Minifilter，在内核拦截文件打开并通过 `STATUS_REPARSE` 重定向到沙箱虚拟卷的驱动）的环境中，Go 标准库的 `os.Root` 会在 `NtCreateFile` 上强制设置 `OBJ_DONT_REPARSE`，导致读取或写入 `%APPDATA%\Lithe Desktop\remote\connections.json` 等文件直接报 `statat ...: too many levels of symbolic links`（`syscall.ELOOP`）。桌面端运行时受限目录读写统一改走 `desktop/internal/nativeroot`：在非 Windows 平台和普通 Windows 环境下继续直接走 `os.Root`，仅在 Windows 上遇到 `syscall.ELOOP` 且逐段确认根目录下无真实磁盘 NTFS 重解析点（Reparse Point，如符号链接或目录联接点 Junction）时，才在保持根目录身份校验和句柄属性复核的前提下回退到不带 `OBJ_DONT_REPARSE` 的 Win32 文件操作。今后在 `desktop/internal/` 新增受限目录读写时，应使用 `nativeroot.Open`，不要直接调用 `os.OpenRoot`。

## 问题

Issue [#3503](https://github.com/1lck/Lithe-IDEA/issues/3503) 报告：Windows 10 环境下由深信服安全工作空间启动 Lithe Desktop 后，打开远程连接页面立即提示：

```text
无法读取已保存的连接：statat remote\connections.json: too many levels of symbolic links
```

且页面中“地址”、“继续”、“手动填写”和导入卡片全部禁用。原因如下：

1. Go 1.27 的 `os.Root` 在 Windows 上执行相对路径操作（`Lstat`、`Stat`、`OpenFile`、`MkdirAll`、`Remove`、`Rename` 等）时，会逐段调用 `NtCreateFile` 并设置 `OBJECT_ATTRIBUTES.Attributes |= OBJ_DONT_REPARSE`。
2. 深信服安全工作空间的微过滤驱动在 `IRP_MJ_CREATE` 预处理阶段通过返回 `STATUS_REPARSE` 把访问重定向到沙箱虚拟卷。
3. Windows 对象管理器遇到 `OBJ_DONT_REPARSE` 时会拒绝任何 `STATUS_REPARSE`（包含驱动重定向，不限于磁盘符号链接），直接返回 `STATUS_REPARSE_POINT_ENCOUNTERED`（`0xC000050B`）。
4. Go 把该状态码映射为 `syscall.ELOOP`，接着尝试用 `FSCTL_GET_REPARSE_POINT` 读取符号链接目标；因为磁盘/沙箱里的目录与文件并非真正的 NTFS 重解析点，读取失败，`os.Root` 便把 `ELOOP` 原样抛给调用方。即使删除目标文件，访问中间目录或目标路径时依然触发同样的 `ELOOP`。

除远程连接配置外，`desktop/internal/configfile`、`filelock`、`appearance`、`toolchain`、`pluginservice`、`pluginruntime` 和 `workbench/editor_session.go` 等运行时目录访问都依赖 `os.OpenRoot`，在同类沙箱环境中均会受影响。

## 决策

引入 `desktop/internal/nativeroot` 封装运行时受限根目录操作，由各桌面内部包通过 `nativeroot.Open` 替代直接调用 `os.OpenRoot`：

1. **普通路径零行为变更**：Unix（`root_unix.go`）直接委托给 `*os.Root`；Windows（`root_windows.go`）每次操作仍先调用 `*os.Root`，普通 Windows 环境继续完全享受内核 `OBJ_DONT_REPARSE` 防护。
2. **严格按条件触发 Windows 回退**：仅当 `*os.Root` 返回 `errors.Is(err, syscall.ELOOP)` 时进入回退；对 `MkdirAll` 额外处理 Go 1.27.5 `rootMkdirAll` 的 `EEXIST` 吞 `ELOOP` 分支（`mkdirat` 对已有目录先返回 `EEXIST`，随后 `lstatat` 命中 `ELOOP` 被丢弃并保留 `EEXIST`）：遇到 `os.ErrExist` 时先做词法校验并探测底层 `os.Root.Lstat`，**仅在底层 `Lstat` 明确返回 `syscall.ELOOP` 时**才复用 `mkdirAllFallback` 校验根目录身份、逐段非重解析点与目标确为目录，普通 `EEXIST`、同名普通文件和真实重解析点均不放行。任何其他错误（包括真实符号链接/联接点越界时 Go 返回的 `escapes from parent`、`os.ErrClosed` 等）直接返回，不进入回退。
3. **回退绝不放宽目录约束**：
   - 先做词法约束校验：拒绝空路径、`..`、绝对路径、盘符、NTFS 备用数据流（`:`）、`?`、空字节和 Windows 保留设备名（`filepath.IsLocal`）。
   - 校验已打开根目录自身身份：在 `nativeroot.Open` 时通过句柄立即捕获根目录 `FileInfo`，回退前再次通过句柄校验 `os.SameFile`，防止根目录路径被掉包。
   - 逐段检查根目录下所有已存在路径段：用不带 `OBJ_DONT_REPARSE` 的 `GetFileAttributesEx`（共享冲突时退回 `FindFirstFile`）确认每一段都没有 `FILE_ATTRIBUTE_REPARSE_POINT`；任一段是真实磁盘重解析点（符号链接、Junction、挂载点）时直接返回原始 `ELOOP` 错误。
   - 句柄级复核：`Stat`/`Lstat` 通过打开的句柄调用 `GetFileInformationByHandle` 获取实时文件 ID（避免 Windows `os.Stat` 延迟加载文件 ID）并复核非重解析点；`OpenFile` 打开后同样校验句柄非重解析点并复查路径段；`RemoveAll` 递归删除时绝不进入嵌套重解析点目录。

### 正确做法

- 桌面运行时代码需要把配置、锁、插件状态、主题或会话文件读写限制在根目录下时，调用 `nativeroot.Open(dir)` 并通过返回句柄执行 `Stat`、`Lstat`、`Open`、`OpenFile`、`Mkdir`、`MkdirAll`、`Remove`、`RemoveAll`、`Rename`、`Link`。

### 不要这样做

- 不要在新的桌面运行时代码里直接调用 `os.OpenRoot`，否则在深信服安全工作空间等 Minifilter 重定向环境下会再次触发 `syscall.ELOOP`。
- 不要因为兼容沙箱而在 Windows 上全面放弃 `os.Root`、跳过重解析点校验，或在遇到 `escapes from parent` 时也走回退。
- 不要在 Windows 上用延迟加载文件 ID 的 `os.Stat(path)` 替代句柄 `Stat()` 来保存根目录身份基线。

## 考虑过的备选方案

### 备选方案一：在 Windows 上全面移除 `os.Root`，改用纯 Win32 路径 + `os.Lstat`

最有吸引力的理由是实现简单、无需区分主路径和回退路径。未采用的原因是普通 Windows 环境下 `os.Root` 能提供内核态 `OBJ_DONT_REPARSE` 防护，几乎消除中间目录竞态（TOCTOU）窗口；为了少数 Minifilter 沙箱环境而在全部 Windows 机器上降级防护并不合理。

### 备选方案二：使用 `GetFinalPathNameByHandleW` 比较目标句柄和根目录句柄的最终卷前缀

最有吸引力的理由是句柄打开后可以直接核对规范路径前缀。未采用的原因是在写时复制/叠加型沙箱（Overlay Sandbox）中，根目录本身可能仍位于真实 NTFS 卷（如 `\Device\HarddiskVolume3\...`），而被重定向的子目录或文件位于沙箱虚拟卷（如 `\Device\SfVirtualVol\...`），两者卷前缀天然不同，直接比对前缀会导致合法读写被误拒。

### 备选方案三：只在 `remoteconn` 或 `configfile` 单点降级

最有吸引力的理由是改动面更小。未采用的原因是 `filelock`（`.settings.lock`）、`appearance`、`toolchain`、`pluginservice`、`pluginruntime` 和 `workbench/editor_session.go` 在同一沙箱下会踩到完全相同的 `OBJ_DONT_REPARSE` 冲突；把兼容逻辑集中放在 `desktop/internal/nativeroot` 可一次覆盖全部运行时调用方且避免重复实现。

## 后果

- 收益：修复深信服安全工作空间下远程连接页面及所有受限配置/锁/状态读写因 `STATUS_REPARSE_POINT_ENCOUNTERED -> ELOOP` 失败的问题；普通 Windows、macOS 和 Linux 路径保持原有 `os.Root` 语义与性能。
- 代价：Windows 平台在触发 Minifilter `ELOOP` 回退时采用“校验路径段 + 打开后校验句柄”的防御模式，竞态防护弱于内核原子 `OBJ_DONT_REPARSE`（仅在内核本身因 Minifilter 拒绝 `OBJ_DONT_REPARSE` 时启用）；`desktop/internal/pluginruntime/extract.go` 因依赖 `root.FS()`/`Symlink`/`Readlink` 暂未纳入本轮迁移。
- 需要重新评估的触发条件：如果 Go 上游改进 Windows `os.Root` 对非 NTFS 重解析点 Minifilter `STATUS_REPARSE` 的处理，或 `pluginruntime/extract.go` 也需要在同类沙箱中解压带符号链接的运行时包时，应重新评估是否收敛或扩展 `nativeroot`。

## 验证

本地 Windows 单元测试（在受影响的工作树中执行）：

```bash
scripts/desktop/desktop-go.sh test -count=1 ./internal/nativeroot ./internal/remoteconn ./internal/appearance ./internal/filelock
```

Windows 计时稳定性入口：

```powershell
./.agents/skills/write-stable-tests/scripts/test-stability-windows.ps1 -Scope DesktopGo -GoPackages ./internal/nativeroot
```

重点验证用例位于 `desktop/internal/nativeroot/root_windows_test.go`：

- `TestWindowsMinifilterReparseLoopReadsAndWritesRegularFiles`：模拟 `os.Root` 返回 `syscall.ELOOP`，验证缺失文件不创建目录且返回 `os.ErrNotExist`，以及 `MkdirAll`、`OpenFile`、`Rename`、`Lstat`、`Open`、`Link`、`Remove`、`RemoveAll` 全流程通过。
- `TestWindowsMinifilterStatDotCapturesEagerIdentity`：验证 `Stat(".")` 回退捕获实时句柄文件 ID，根目录被替换后 `os.SameFile` 能检出冲突。
- `TestWindowsMinifilterFallbackRejectsJunctionsAndEscapes` 与 `TestWindowsMinifilterRemoveAllDoesNotTraverseNestedJunction`：用真实 NTFS 目录联接点（`mklink /J`）验证回退路径依然拒绝联接点逃逸、不修改外部文件且不穿透删除外部目录。
- `TestWindowsMinifilterRenameReplacesExistingAndRejectsSwappedRoot`：验证原子覆盖已有文件、回退与 `os.Root.Stat(".")` 的 `SameFile` 一致性，以及根目录被掉包时拒绝回退。
- `TestWindowsMinifilterMkdirAllEExistWithLstatELOOP`：验证 Go 1.27.5 `rootMkdirAll` 返回 `EEXIST` 且底层 `Lstat` 命中 `ELOOP` 时，已有普通目录可正常通过，而同名普通文件、非 `ELOOP` 的 `EEXIST`、真实联接点、越界路径和掉包根目录仍全部拒绝。

局限：本地环境未安装深信服安全工作空间（aTrust / `SfUemDesktop.exe`），真实沙箱端到端验收仍需在深信服工作空间真机环境中复测（如由 Devin 或用户验证）。

## 适用范围

- `desktop/internal/nativeroot/root.go`
- `desktop/internal/nativeroot/root_unix.go`
- `desktop/internal/nativeroot/root_windows.go`
- `desktop/internal/nativeroot/root_test.go`
- `desktop/internal/nativeroot/root_windows_test.go`
- `desktop/internal/configfile/configfile.go`
- `desktop/internal/configfile/open_unix.go`
- `desktop/internal/configfile/open_windows.go`
- `desktop/internal/filelock/lock.go`
- `desktop/internal/appearance/source.go`
- `desktop/internal/toolchain/workspace_identity.go`
- `desktop/internal/pluginservice/settings_editor.go`
- `desktop/internal/pluginservice/native_installation.go`
- `desktop/internal/pluginservice/state_retention.go`
- `desktop/internal/pluginservice/hostkeymapimport.go`
- `desktop/internal/pluginservice/hostkeymapimport_open_unix.go`
- `desktop/internal/pluginservice/hostkeymapimport_open_windows.go`
- `desktop/internal/pluginruntime/runtime.go`
- `desktop/internal/workbench/editor_session.go`
