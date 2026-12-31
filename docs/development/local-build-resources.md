# 本地编译与运行资源

处理编译缓存、清理磁盘，或新增会落盘的资源时查这份表。选检出和复制缓存的步骤见[检出与缓存](../../.agents/skills/develop-lithe/references/checkout-and-cache.md)。

## 总原则

1. **默认不跨检出复制。** 只有下面标“可复制”的才可以，并且要满足写明的前提。目录存在不代表能用。
2. **运行时不写安装目录。** 本页所有资源都写在安装包之外，不影响代码签名和增量更新。随包文件在打包阶段编进可执行文件。
3. **用户数据不是缓存。** 不清理、不复制、不拿真实数据做测试。测试使用自己的临时目录。
4. **截图和性能报告只证明当次运行。** 它们写在当前检出的 `.artifacts/` 或 `LITHE_VISUAL_OUTPUT_DIR`，换了提交就重新生成。

新增下载、解压、生成或缓存资源时，在对应的表里加一行，写清路径、谁创建和清理、能否复制。

## 构建产物（当前检出内）

| 路径 | 内容 | 能否复制 |
| --- | --- | --- |
| `.artifacts/desktop/` | Core 源码检出与 Cargo 目录（`lithe-core-rust/`）、暂存的静态库和头文件（相同内容的静态库复用已有副本，`lithe-core/<profile>/`）、桌面程序（`bin/`） | 可复制。两边的 `PINNED_CORE_REVISION`、固定的 Viva、平台、架构和工具链都相同，源检出没有在编译，并且没有使用 `LITHE_CORE_RUST_DIR` |
| `.artifacts/desktop/tools/viva-<版本>/` | 打包和签名更新源用的 `viva` 命令 | 随上一行复制，前提相同。不满足时删掉重建 |
| `.artifacts/desktop/remote-server/` | 远端服务程序与清单，由 `build-remote-server.sh` 生成 | 随第一行复制，另要求 Rust 目标相同。使用前运行 `scripts/desktop/verify/verify-remote-server-artifacts.mjs` |
| `.artifacts/desktop/devcontainer-cli/` | 手动集成验证用的 `@devcontainers/cli` | 版本、Node、平台和架构都相同时可复制 |
| `.artifacts/agent-notes-board/cache/github.json` | 工程看板的公开 PR 和 Issue 缓存 | 可复制，删除后会全量重读。同目录的 `site/` 不可复制 |
| `.artifacts/editor-perf/`、`workbench-perf/`、`dependency-perf/`、`test-stability/`、`platform-feature-matrix/`、各种 `*-visual/` | 报告、矩阵视图和截图 | 不可复制，由开发者自行清理 |
| `dist/desktop/`、`dist/autobuild/`、`dist/feed/` | 安装包、更新清单和补丁 | 不可复制 |

Core 构建的几个要点：

- 联调未合入的 Core 改动时设置 `LITHE_CORE_RUST_DIR=/path/to/Lithe-core-rust`，脚本只读取它。它与固定检出共用一个 Cargo 目录，换检出时脚本会自动运行 `cargo clean --workspace`，第三方依赖仍然命中缓存。
- `LITHE_DESKTOP_CORE_PROFILE=release` 选择 release 版。`identity.txt` 只描述本检出最近一次构建，不能用来判断复制来的产物是否可用。
- `desktop-go.sh` 每次运行都会重新暂存 Core，并把静态库摘要写进 cgo 参数，所以 Core 变化后 Go 会自动重编。
- 编译远端服务前先用 `rustup target add` 安装 `x86_64-unknown-linux-musl` 和 `aarch64-unknown-linux-musl`。

## 共用缓存（用户目录或本机）

| 资源 | 说明 |
| --- | --- |
| Go 构建缓存与模块缓存、`~/.cargo/registry` | 所有检出共用，不另设位置，不手动清空。`desktop-go.sh` 每小时至多修剪一次，把 32 MiB 以上的条目控制在 16 GiB 内 |
| 调试信息 | 开发和测试构建默认不带完整调试信息，需要时设 `LITHE_DESKTOP_GO_DEBUG=1`，见[决策笔记](../../.agents/notes/implemented/process/2026-12-02-bounded-go-build-cache-and-link-debuginfo.md) |
| Docker 镜像 `lithe-linux-glibc228-build:almalinux-8.10` | 由 `scripts/ci/common/linux-glibc228-env.sh prepare` 创建，同架构的检出共用。容器定义变化后重新运行 |
| CI 的 `~/.cache/lithe-visual/fonts.deb` | 视觉任务的中文字体包，由 Actions 管理，版本和摘要写在[安装脚本](../../scripts/ci/desktop-ci/install-visual-fonts.sh)里 |

## 打包时嵌入的文件

以下文件只在打包时生成，被 Git 忽略，打包结束或失败时由 `package-desktop.sh` 删除：

| 生成文件 | 构建标签 | 运行时去向 |
| --- | --- | --- |
| `desktop/internal/idehelp/lithe-mcp.bin` | `lithe_bundled_helper` | 应用数据目录的 `ide-host/bin/`。开发运行改用 `LITHE_IDE_HELPER` |
| `desktop/internal/remoteserver/<目标>.bin` 与清单 | `lithe_bundled_remote_server` | 用户缓存的 `Lithe/remote-server/<目标>/`，再上传到远程主机。开发运行改用 `LITHE_REMOTE_SERVER_STAGE` |
| `desktop/internal/buildinfo/package_info.go` | `lithe_package_info` | 编进程序。记录更新渠道、构建时间、提交和更新公钥 |

## 随仓库提交的资源

这些文件由 Git 管理，在当前检出重新生成或核对，不从别处复制：

| 资源 | 怎样更新和核对 |
| --- | --- |
| `desktop/internal/fileicons/`、`actionicons/` 的 SVG 和 `icons.go` | `scripts/desktop/generate-desktop-file-icons.sh`，需要 Python 3.9 或 3.11，可用 `LITHE_ICON_PYTHON` 指定。只改树箭头用 `--tree-only`，只改菜单图标用 `--actions-only`。完整生成可能改动无关曲线，提交前看差异 |
| `desktop/internal/icons/icons.go` | `scripts/desktop/generate-desktop-icons.sh`，来自固定版本的 Lucide |
| `desktop/internal/i18n/shared.generated.go` | `node scripts/i18n/generate-i18n.mjs`，核对加 `--check` |
| `desktop/viva.toml` 的文件关联 | `scripts/desktop/generate-file-associations.sh`，核对加 `--check` |
| `desktop/internal/bundledfont/fonts` | 来源和摘要在 `NOTICE.txt`，由 `TestTheFontFolderMatchesItsManifest` 核对。macOS 打包时用标签 `lithe_bundled_fonts` 嵌入 |
| `desktop/internal/localshell/conpty` | 来源和摘要在 `NOTICE.md`，由 `TestTheConPTYFolderMatchesItsNotice` 核对。运行时释放到用户缓存的 `Lithe/conpty/<digest>/`，旧目录不删 |
| `desktop/benchmarks/**/*.jsonl` | 性能历史记录，由基线脚本追加 |

## 运行时用户数据

一律不可复制。`<配置>` 指 `os.UserConfigDir()`，`<缓存>` 指 `os.UserCacheDir()`，`<插件根>` 指 `pluginpkg.DefaultRoot()`。`.lock` 文件是进程间的协调锁，进程退出后系统自动释放，留下空文件是正常的。

| 位置 | 内容与生命周期 |
| --- | --- |
| `<配置>/Lithe Desktop/` | 设置、最近项目（`recent-projects-v2.json`）、主题、搜索偏好、工具链登记与信任记录、编辑器最近文件。只在用户操作时写入 |
| `<配置>/Lithe Desktop/EditorRecovery/` | 未保存内容和 Scratch 的恢复副本。保存成功后删除，Scratch 保留到另存或丢弃 |
| `<配置>/Lithe/cli/bin/` | 用户注册的 `lithe` 命令，随注册移除 |
| 应用数据目录 | Agent 归档标记、配置备份、IDE 辅助程序 |
| 平台日志目录的 `sessions/<name>/` | 应用日志与诊断，见 `desktop/internal/logstore` |
| `<缓存>/Lithe/PluginArchives/` | 插件包，供增量更新使用。最多 256 MiB 和 128 项，可以安全删除 |
| `<缓存>/Lithe/PluginIcons/` | 市场图标，24 小时过期。最多 16 MiB 和 512 项，可以安全删除 |
| `<缓存>/Lithe/agent-sessions/` | 用量索引，可从会话文件重建 |
| `<缓存>/Lithe/terminal-paste/`、`agent-paste/` | 粘贴的图片，保留 7 天 |
| `<缓存>/Lithe/remote-workspaces` | 远程工作区的占位锚点。它是一个空的只读文件，让误用本机文件调用的代码直接失败 |
| `%LOCALAPPDATA%\Lithe\native-snapshots` | Windows 原生插件的 DLL 快照。一小时后且没有占用时回收 |
| `<插件根>/<plugin-id>/<version>/` | 已安装的插件，只读。经 `.staging/` 安装，经 `.trash/` 卸载，后台更新先放 `.pending-updates/` |
| `<插件根>/.state/<plugin-id>/` | 插件的可写状态，随卸载删除。包括构建快照、页面状态、[受管运行时](../../.agents/notes/implemented/architecture/2026-11-18-managed-plugin-runtimes.md)和[命令安装器](../../.agents/notes/implemented/architecture/2026-11-15-plugin-command-installers.md)的下载内容，以及调试会话目录 |
| 系统临时目录的 `lithe-*` | 一次运行、下载、保存设置或远程核验的私有文件，操作结束即删除 |
| 工作区内的 `.lithe/`、`.devcontainer/` | 用户的项目文件，随项目管理 |

远程主机上的 `<installRoot>/target-identity-v1` 标识那台主机，不要复制到另一台。

已知缺口：远程身份核验的 `lithe-evidence-<random>/ssh.log` 只限制了读取量（64 KiB），OpenSSH 持续写入时文件大小没有上限。

具体插件自己的构建输出、下载资源和测试夹具由插件仓库记录，SDK 的由 Core 仓库记录，都不写进本页。

### 远端插件资源

| 路径 | 所有权、清理与复用 |
| --- | --- |
| 远端运行目录 | 插件运行的临时输入和远端构建报告保存在远端用户目录 `~/.lithe-server/plugin-runs/<随机 ID>/` 下。远端会话拥有目录，单次运行或构建在进程退出并读完结果后释放，启动失败时也释放，结束整个会话时服务端会清理余下目录。目录不参与本地编译缓存，不跨会话或工作树复制。客户端运行时不会把这些输入或报告写进安装资源，应用签名和增量更新基线不会受影响。 |
| 部署暂存 | 已批准的插件进程资源和托管运行时归档先上传到远端用户目录 `~/.lithe-server/deployment-staging/<随机 ID>/`。连接拥有暂存目录，提交、取消或断开会释放它。若远端服务异常退出，下次连接扫描并回收没有进程持有租约的暂存目录。暂存不跨连接或工作树复制，也不包含正在执行的项目快照。 |
| 设置请求 | 远端原生设置助手将单次请求写到同一暂存区的 `settings-request-<随机 ID>/input/request.json`。连接在外层目录持有共享租约，原子写入在私有的 `input` 子目录取得排他锁。调用结束、失败或连接关闭时整棵请求目录一起回收。请求可能包含用户配置，不能作为构建缓存复制。它只写在远端用户目录，不改变客户端安装包、签名或增量更新基线。 |
| 部署缓存 | 资源全部校验通过后原子移到远端服务拥有的部署缓存。插件资源位于 `~/.lithe-server/plugin-deployments/<插件 ID>/<版本>-<SHA-256>/`，托管运行时位于同一用户目录的 `managed-runtimes/`。同一远端账户按部署哈希复用，连接时根据桌面端的完整安装清单移除已卸载、且没有会话使用的版本。部署缓存不能当作编译产物跨工作树复制。客户端不写安装资源，应用签名和增量更新基线不受影响。 |
| 跨平台归档与本机快照 | 异平台插件包由桌面端保存在 `<os.UserCacheDir()>/Lithe/remote-plugin-archives/<SHA-256>`。只保留校验和清单复核通过的完整 ZIP，最多 32 个、总计 1 GiB，按最近一次通过验证的使用时间淘汰。各客户端进程共用本机账户的目录和系统文件锁，每次解包重新验哈希。原子发布的暂存文件 `.pending` 随失败清理，异常退出遗留的文件由下次写入清理。用户可以清空缓存，程序会重新下载。对同平台安装包，桌面端在系统临时目录创建私有快照，核对安装时记录的文件路径、大小、内容和执行位，使用后删除。快照及缓存都不属于编译产物，不跨工作树复制，不改变应用签名或增量更新基线。 |
