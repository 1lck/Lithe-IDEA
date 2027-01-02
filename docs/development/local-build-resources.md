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
| `module/ide-mcp/.artifacts/build.*/`、`module/ide-mcp/dist/` | 可选插件的本次构建临时目录和分发包 | 临时目录退出即删。仅在源版本、GOOS、GOARCH、Go 工具链与签名身份相同时可复制完整分发包 |
| `.artifacts/desktop/` | Core 源码检出与 Cargo 目录（`lithe-core-rust/`）、暂存的静态库和头文件（`lithe-core/<profile>/`）、桌面程序（`bin/`） | 可复制。两边的 `PINNED_CORE_REVISION`、固定的 Viva、平台、架构和工具链都相同，源检出没有在编译，并且没有使用 `LITHE_CORE_RUST_DIR` |
| `.artifacts/desktop/tools/viva-<版本>/` | 打包和签名更新源用的 `viva` 命令 | 随上一行复制，前提相同。不满足时删掉重建 |
| `.artifacts/desktop/remote-server/` | 远端服务程序与清单，由 `build-remote-server.sh` 生成 | 随第一行复制，另要求 Rust 目标相同。使用前运行 `scripts/desktop/verify/verify-remote-server-artifacts.mjs` |
| `.artifacts/desktop/official-plugins/<锁文件摘要>/<目标>/` | 本地五目标打包缓存的已发布插件，复用前逐个检查摘要 | 同一锁文件和目标下可复用。无打包进程时可删除旧摘要目录 |
| `.artifacts/desktop/package-all.lock/`、`.artifacts/desktop/sdk.tar.gz` | 五目标脚本运行锁和手动准备的私有 SDK 归档 | 不随检出复制。进程异常退出后确认打包已停止再移除残留锁 |
| `dist/desktop/darwin-*/.mac-build.*/` | Linux 封装 Mac 的私有临时目录，含主程序、打包工具、HFS+ 卷和可选签名材料 | 退出时清理。进程异常中断后确认任务结束并删除残留目录。禁止复制或上传 |
| `.artifacts/desktop/devcontainer-cli/` | 手动集成验证用的 `@devcontainers/cli` | 版本、Node、平台和架构都相同时可复制 |
| `.artifacts/agent-notes-board/cache/github.json` | 工程看板的公开 PR 和 Issue 缓存 | 可复制，删除后会全量重读。同目录的 `site/` 不可复制 |
| `.artifacts/editor-perf/`、`workbench-perf/`、`dependency-perf/`、`test-stability/`、`platform-feature-matrix/`、各种 `*-visual/` | 报告、矩阵视图和截图 | 不可复制，由开发者自行清理 |
| `dist/desktop/`、`dist/desktop-local/`、`dist/autobuild/`、`dist/feed/` | 安装包、更新清单和补丁。五目标打包成功后按版本和随机串保留，按需清理旧版本 | 不可复制 |
| `.artifacts/ide-compare/`（或指定的输出目录） | IDE 对比的本机采样、探针、试跑截图和报告。每次启动的项目与配置副本在用户目录下的 `.idebench-*`，脚本退出该轮时清理 | 原始文件仅供本地核对，由运行者清理。跨机器重测，归档只保留脱敏结果 |

Core 构建的几个要点：

- 联调未合入的 Core 改动时设置 `LITHE_CORE_RUST_DIR=/path/to/Lithe-core-rust`，脚本只读取它。它与固定检出共用一个 Cargo 目录，换检出时脚本会自动运行 `cargo clean --workspace`，第三方依赖仍然命中缓存。
- `LITHE_DESKTOP_CORE_PROFILE=release` 选择 release 版。`identity.txt` 只描述本检出最近一次构建，不能用来判断复制来的产物是否可用。
- `desktop-go.sh` 每次运行都会重新暂存 Core，并把静态库摘要写进 cgo 参数，所以 Core 变化后 Go 会自动重编。
- 编译远端服务前先用 `rustup target add` 安装 `x86_64-unknown-linux-musl` 和 `aarch64-unknown-linux-musl`。

## 共用缓存（用户目录或本机）

| 资源 | 说明 |
| --- | --- |
| Go 构建缓存与模块缓存、`~/.cargo/registry` | 所有检出共用，不另设位置，不手动清空。`desktop-go.sh` 每小时至多修剪一次，把 32 MiB 以上的条目控制在 16 GiB 内 |
| Zig 全局缓存 | Linux 交叉编译生成的目标库和编译器中间文件。位置见 `zig env` 的 `global_cache_dir`，由 Zig 管理 |
| `$XDG_CACHE_HOME/lithe/apple-clt/<产品编号>/`（默认 `~/.cache/lithe/apple-clt/`）和 `SDKROOT` | [apple_sdk.py](../../scripts/ci/common/apple_sdk.py) 在本机缓存并复核两个 Apple 安装包，SDK 解到指定的新目录（CI 用 `$RUNNER_TEMP/MacOSX.sdk`，本地示例用 `.artifacts/desktop/MacOSX26.5.sdk`）。构建结束后可删除，由 runner 清理临时目录。仅在获准使用的本机复用 |
| 调试信息 | 开发和测试构建默认不带完整调试信息，需要时设 `LITHE_DESKTOP_GO_DEBUG=1`，见[决策笔记](../../.agents/notes/implemented/process/2026-12-02-bounded-go-build-cache-and-link-debuginfo.md) |
| Docker 镜像 `lithe-linux-glibc228-build:almalinux-8.10` | 由 `scripts/ci/common/linux-glibc228-env.sh prepare` 创建，同架构的检出共用。容器定义变化后重新运行 |
| CI 的 `~/.cache/lithe-visual/fonts.deb` | 视觉任务的中文字体包，由 Actions 管理，版本和摘要写在[安装脚本](../../scripts/ci/desktop-ci/install-visual-fonts.sh)里 |

## 打包时嵌入的文件

以下文件只在打包时生成，被 Git 忽略，打包结束或失败时由 `package-desktop.sh` 删除：

| 生成文件 | 构建标签 | 运行时去向 |
| --- | --- | --- |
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
| IDE MCP 插件私有状态目录 `connections/` | 按项目存放回环连接描述文件与互斥锁。授权终止后删除描述文件，进程退出释放锁。含临时凭据，禁止复制。运行时只读插件包，不改变签名与补丁基线。 |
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
| `.lithe/lsp/` | 各语言独立的 `<语言 ID>.json` 和 `scripts/` 可共享。仅本机配置 `<语言 ID>.local.json` 由设置页加入 `.lithe/.gitignore` |

远程主机上的 `<installRoot>/target-identity-v1` 标识那台主机，不要复制到另一台。

已知缺口：远程身份核验的 `lithe-evidence-<random>/ssh.log` 只限制了读取量（64 KiB），OpenSSH 持续写入时文件大小没有上限。

具体插件自己的构建输出、下载资源和测试夹具由插件仓库记录，SDK 的由 Core 仓库记录，都不写进本页。
