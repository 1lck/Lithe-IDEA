# 桌面端 CI、发布与产物

查 CI 结果、复现 CI、排查发布流程时读本文。平时写代码不需要读，选验证命令看[验证与交付](../.agents/skills/develop-lithe/references/verification.md)。缓存与 artifact 策略的取舍见[决策笔记](../.agents/notes/implemented/process/2026-09-13-ci-build-cache-and-artifact-strategy.md)。

## 工作流和验证范围

提交、审查和合入按[贡献流程](../CONTRIBUTING.md)执行。CI 验证的是某次事件的提交和配置。查结果时先对齐事件类型、PR、目标与 head、运行编号和重试次数。

| 工作流 | 触发与职责 |
| --- | --- |
| [Desktop CI](../.github/workflows/desktop-ci.yml) | 面向 `main` 的 PR 在打开、推送更新、重新打开、转 Ready 时触发。也检查 `main` push 和手动运行。标题、正文、标签或仅修改目标分支不会启动新一轮 Desktop CI |
| [Verify Agent Notes](../.github/workflows/verify-agent-notes.yml) | 仅对命中路径过滤的 PR 单独运行。Desktop CI 的格式与脚本作业也校验笔记 |
| [Verify Platform Feature Matrix](../.github/workflows/verify-platform-feature-matrix.yml) | 有路径过滤，PR 标签变动也会触发。检查源记录、生成历史版本视图。见[矩阵维护](development/platform-parity.md) |
| [Desktop Release](../.github/workflows/desktop-release.yml) | `desktop-v*.*.*` 标签或手动指定版本。验证并按参数发布稳定版和签名更新源 |
| [Desktop cross-build](../.github/workflows/desktop-cross-build.yml) | 手动触发。Linux runner 并行构建五个预览目标，产物保留 3 天 |
| [Desktop Release Performance](../.github/workflows/desktop-release-performance.yml) | 由 Desktop Release 启动，发版不等它。见[发版性能对比](#发版性能对比) |
| [Desktop AutoBuild](../.github/workflows/desktop-autobuild.yml) | 每天 UTC 04:00（北京时间 12:00）或手动构建滚动预发布版 |
| [Desktop Core cache](../.github/workflows/desktop-core-cache.yml) | `main` 上固定版本、环境或工作流等指定路径变更，或手动触发。在 Ubuntu 预热两种 macOS 目标、Linux ARM64 和宿主工具的 Core |

### 依赖变更的同机双基线

必需任务 `Compare dependency performance`（`dependency-perf`）在 PR 上比较事件的 base 与 head 两棵树。它在 `linux-test` 之后运行，复用该任务缓存的 release Core。以下文件的增删改会触发对比，其他 PR 只做检测即通过：

- 根目录、`desktop/` 或 `module/terminal-motty/` 的 `go.mod`、`go.sum`、`go.work`、`go.work.sum`
- `desktop/vendor/modules.txt`、`rust-toolchain.toml`、`scripts/desktop/build-desktop-core.sh`

本地复现时，在同一台空闲的 Linux（GNU time）或 macOS 机器准备两个干净检出，`OUT` 用尚不存在的新路径：

```bash
node scripts/desktop/perf/dependency-bench.mjs detect --base-sha "$BASE_SHA" --head-sha "$HEAD_SHA"
node scripts/desktop/perf/dependency-bench.mjs run \
  --base "$BASE" --head "$HEAD_DIR" --base-sha "$BASE_SHA" --head-sha "$HEAD_SHA" \
  --machine "$MACHINE" --out "$OUT"
```

- 两端各锁定自己的 Core 修订，强制 release，并记录 Go 实际解析的 Viva 版本，拒绝没有修订的本地替换。**不要在带凭据的机器上运行不可信 PR。**
- 场景清单以 [dependency-scenarios.mjs](../scripts/desktop/perf/dependency-scenarios.mjs) 为准，包括编辑器、工作台、专项、编码、模块、终端和文件历史内存几个套件，计时场景每端六个样本。新增场景要同步该清单和测试。
- 尚未覆盖：终端模块的会话绘制、插件的描述界面、调试与合并面板，Core 的 LSP、调试、构建、远程和 Agent 会话命令，以及真实窗口上屏、进程启动、macOS 和 Windows。这些范围变慢不会被发现。
- `report.md` 按场景列出差异和结论。直接判失败的情况：缺端、缺样本、场景失败或跳过、机器或修订不符、原始文件被改动，以及三类与机器无关的退化（零分配路径出现分配；非内存场景分配次数增长超过 25% 且至少 20 次；关闭后保留内存超过 256 KiB，且增长超过 25% 和 256 KiB）。
- 耗时增长超过 15% 且至少 20 ns/op 时需要复核。共享 runner 的计时不能直接定论，按[贡献流程](../CONTRIBUTING.md#依赖变更的性能证据)复测并解释后才能合入。
- 可以追加 `--release`、`--fixed`，与留存的发布版或审核过的固定版比较。只检查已有原始文件时用 `check-raw --out "$RAW_DIR"`，它不能代替双端对比。
- 报告和日志在 artifact `dependency-perf-<head SHA>-<attempt>` 中保留 14 天。失败先看 `failure.txt` 和对应的 `.stderr`。

### Desktop CI 如何判定

- [分类器](../scripts/ci/desktop-ci/detect-release-only.mjs)比较事件中的两个提交，决定跑哪些任务。[汇总脚本](../scripts/ci/desktop-ci/verify-ci-gate.mjs)判定选中的任务是否都成功，缺失、失败、取消和意外跳过都不算通过。各范围允许跳过什么见[合入核对表](../CONTRIBUTING.md#维护者在合入前核对)。手动运行总是完整检查。
- **纯文档**（`docs_only`）：根目录 Markdown、`docs/`、Agent 笔记与 Skill 文档等。`desktop/` 里的 Markdown 可能是测试样本或打包资源，仍跑完整检查。
- **单个独立模块**（`module_only`）：只改 `module/github/`、`module/dependencies/` 或 `module/terminal-motty/` 中的一个，由 [Native module packages](../.github/workflows/native-modules.yml) 测试和打包。`agent-manager` 和终端模块的 Go 依赖文件走完整检查。
- 以上两类仍检查版本固定、格式、文档、笔记、功能矩阵和脚本。跨范围、无法识别或没有差异时按普通改动处理。
- **Draft** 不跑 macOS 和 Windows，汇总名为 `Desktop CI draft`。转 Ready 后的运行才上报 PR 要求的 `Desktop CI gate`，并取消仍在执行的 Draft 运行。
- 同一个 PR 或 `main` 的新运行会取消旧运行。macOS 和 Windows 等 `linux-test` 通过、且没有进行中的 Desktop Release 才启动。关闭 PR 后有[取消清理](../.github/workflows/cancel-closed-pr-runs.yml)。
- 运行摘要里的 Base、Head、Tested 分别是目标提交、分支提交和实际测试的提交。PR 的 Tested 是 GitHub 生成的试合并提交。
- 格式与脚本任务覆盖 gofmt、ShellCheck、本地化、笔记、矩阵、安装目录只读、脚本测试、[文档链接](../scripts/ci/desktop-ci/verify-guides.test.mjs)和[测试稳定性检查](../.agents/skills/write-stable-tests/SKILL.md)。稳定性检查只拦截新引入的阻塞写法。
- [远端服务](../.github/workflows/desktop-remote-server.yml)构建一次 Linux musl 的 amd64 与 arm64 文件，再在两种架构的原生 runner 上冒烟测试。CI、Release 和 AutoBuild 都用它。

### 发版性能对比

独立工作流 `desktop-release-performance.yml` 在 ubuntu-22.04 上比较上一个已发布版本和本次要发的组合：源码、Viva 和 Core 都用这次发版的提交。Desktop Release 在标签发布和 `publish=false` 的预检中用 `start-performance` 启动它，之后不等它，也不读取结果；变慢、失败或启动不了都不影响发布。报告通常在发布之后才出来。重跑同一版本的发版会取消旧的对比并重新测。

1. 两端按套件交替，各测一轮全部场景，范围与上一节的双基线相同。上一版没有的基准只列出，不算失败。
2. 只对变差的场景再测两轮：上一版、本版代码配上一版依赖、本版，第三轮把先后顺序倒过来，避免机器一时变慢被当成退化。三轮都超过门限、且两端六个样本基本不重叠才警告。
3. 按最后一轮判断来源。换上一版依赖后仍变差是“实现”，只有换上新依赖才变差是“依赖”，本版代码不能配上一版依赖运行时写“无法拆分”。

门限为耗时 15%、每次操作的分配字节 5%、分配次数 1%、保留内存和峰值内存 15%。报告打印在任务日志和运行摘要页，不附到 GitHub Release，报告与原始数据在 artifact `release-performance` 中保留 90 天。任务变红表示本版有场景没有测到，查报告的“本版没有测到”和对应 `.stderr`。

本地复现时准备两个可丢弃的检出，运行 [release-bench.mjs](../scripts/desktop/perf/release-bench.mjs)，参数见文件开头。加 `--only BenchmarkGitLogAppend100` 可只测某个场景。

### 本地复现与产物

全量测试由 Desktop CI 执行，下面的全量命令只用来手动复现 CI 环境，不是提交前置条件。

- 三个平台都运行 [check.sh](../scripts/desktop/check.sh)，本地对应 `make check`。包清单、构建标签和工作台测试的分组以脚本为准，每组保留 Go 默认的 10 分钟时限。本地遇到首个失败组就退出。CI 设置 `LITHE_WORKBENCH_DEADLINE`，剩余时间不够跑完一组时不再启动，并在摘要写明未运行原因。
- 本地对照 macOS 任务时，使用[工作流](../.github/workflows/desktop-ci.yml)里的 `GOFLAGS`、`GOMEMLIMIT` 和 `LITHE_DESKTOP_CORE_PROFILE=release` 运行 `/usr/bin/time -l make check`。
- 工作台的无头截图统一在 `linux-visual` 生成，macOS 和 Windows 只截设置窗口。`linux-visual` 失败会阻止合入。截图保留 14 天。
- `core-cache-<系统>-<架构>` 是 `.artifacts/test-stability/` 的报告，`timing-wrapper.junit.xml` 只证明计时工具本身正常，工作台测试结果看 `Vet and test` 步骤。
- Linux 测试和发布包的 Core 在 `almalinux:8.10`（glibc 2.28）容器中构建，由 [verify-linux-glibc.mjs](../scripts/desktop/verify/verify-linux-glibc.mjs) 检查符号版本。
- 发版和 AutoBuild 优先使用 `main` 编好的五个目标的 Core 缓存，没有命中时按目标编译。

### 发布用的 Viva 版本

AutoBuild 和稳定版不使用 `desktop/go.mod` 固定的 Viva，而是跟随 [Lithe-viva](https://github.com/Lithe-IDEA/Lithe-viva) `main` 的最新提交。`prepare` 运行 [follow-viva.sh](../scripts/desktop/follow-viva.sh) 解析一次，同一次运行的所有任务都用它。实际提交写在运行摘要里，也能用 `go version -m <程序>` 读出。本地构建、`make run` 和 PR 检查仍用仓库固定的版本。

- 固定版本与最新提交的 `capi/viva.h` 不同时，`prepare` 直接失败，要先用 PR 升级 `desktop/` 和 `module/` 的固定版本，否则原生插件无法加载。
- 读不到 Lithe-viva 时给出警告并改用固定版本。
- 要锁定版本，手动运行时填 `viva_revision`（40 位提交或 `pinned`），标签发布则设置仓库变量 `LITHE_VIVA_REVISION`，用完清空。
- 只重跑失败的任务沿用原来的提交，重跑全部任务会重新解析。只有 Lithe-viva 更新时，定时 AutoBuild 不会触发新包。

### AutoBuild 每日发布

`desktop-autobuild.yml` 每天 UTC 04:00 构建 `main`，也可以手动运行并用 `source_branch` 指定分支。

1. `prepare` 固定源码提交和版本号 `X.Y.Z-autobuild.YYYYMMDDHHMMSS`，重试沿用同一个版本。滚动标签和所有下载源都已指向该提交时，定时任务跳过。
2. `build` 与 `build-windows` 打包。macOS 有证书时用 Developer ID 签名，否则用临时签名，首次打开可能被系统拦截。Windows 没有证书时不签名。产物保留 3 天。
3. `publish` 上传安装包，在单独步骤用 `VIVA_UPDATE_KEY` 签名 `autobuild.json`，再依次上传补丁、说明、清单与签名。滚动标签始终是 `desktop-AutoBuild`。

补丁以上次清单列出的归档为基线。某个架构取不到基线时，它的客户端改下完整包。

### 随包插件

[Native module packages](../.github/workflows/native-modules.yml) 和 [Official Plugins](../.github/workflows/official-plugins.yml) 共用[模块构建步骤](../.github/actions/setup-module-build/action.yml)，在 GitHub 托管的 `ubuntu-24.04` 上并行构建五个目标。macOS 两种架构使用与桌面发版相同的 [Apple 下载源](#macos-sdk-与签名)。外部 PR 和 Dependabot 只用公开下载源。下载或摘要校验失败会中止对应任务。

匹配宿主的任务跑模块原生测试，交叉目标逐包校验二进制格式、架构、权限和清单摘要。需要五个平台的原生加载测试时，手动运行 Native module packages 并勾选 `native`。单独复现见[模块打包命令](../module/README.md#linux-交叉编译)。

`official-plugins.yml` 构建、签名并发布随桌面预装的插件，让桌面发版不用等插件构建。`module/official-plugins.json` 里的新版本合入 main 后自动构建。发布者点 “Run workflow” 才签名并把包追加到现有的 `official-plugins-N`，然后再运行桌面发版，见[随桌面打包](../module/README.md#随桌面打包)。

### 稳定版

Desktop Release 和 AutoBuild 在 GitHub 托管的 Ubuntu 上并行打包。两种 macOS 目标和 Windows x64 使用 `ubuntu-24.04`，Linux x64 和 ARM64 分别在 `ubuntu-22.04` 和 `ubuntu-22.04-arm` 上进入 glibc 2.28 容器。Windows 任务在 Ubuntu 用 MinGW-w64 和 NSIS 生成程序、ZIP 和安装包。设置 `WINDOWS_SIGNING_CERTIFICATE_BASE64` 和 `WINDOWS_SIGNING_CERTIFICATE_PASSWORD` 可启用 Authenticode，时间戳地址由 `WINDOWS_TIMESTAMP_SERVER` 指定。

`desktop-release.yml` 由 `desktop-v*.*.*` 标签或手动指定版本触发，**推送标签就会发布**。手动运行默认 `publish=true`，只想预检时显式设 `publish=false`、`feed_only=false`。版本必须与 `desktop/viva.toml` 相同，说明文件为 `docs/releases/v<version>.md`，随包插件必须都已发布。三平台产物通过校验后才发布。发版步骤见 [release-lithe](../.agents/skills/release-lithe/SKILL.md)。

正式版的应用内更新读取滚动 Release `desktop-update-feed`，由 `scripts/ci/desktop-release/publish-update-feed.sh` 在安装包上传后写入：

- 更新源列出 macOS zip、Windows 安装程序和 zip、Linux tar.gz，不含 dmg。
- 增量补丁以当前更新源提供的版本为基线，下载后核对摘要再生成。下载失败或摘要不符的平台只发完整包。同一版本重新运行时沿用原来的基线。
- CNB 镜像由 `desktop/cmd/mirror-update-feed` 从同一份更新源改写下载地址后重新签名，不重新生成补丁。
- `stable.notes.md` 是版本说明，不签名。安装哪个文件只由签名的更新源决定。
- 私钥 `VIVA_UPDATE_KEY` 只交给签名步骤，打包任务只拿公钥 `vars.LITHE_UPDATE_PUBLIC_KEYS`。没有私钥时跳过更新源，Release 照常完成。
- 公钥列表里保留一把备用公钥，对应私钥离线保存。私钥泄露时从列表删掉它的公钥，并尽快发布用另一把签名的版本。步骤见[更新渠道笔记](../.agents/notes/implemented/feature/2026-11-15-desktop-update-channels-and-dialog.md)。

### 手动重建 AutoBuild

经明确授权，仓库所有者或 `LITHE_RELEASE_ACTOR` 中的发布者可以手动触发：

```bash
gh workflow run desktop-autobuild.yml --repo 1lck/Lithe-IDEA --ref main -f source_branch=main
```

不要重跑旧的失败任务，它仍使用旧的工作流文件。各平台 build 与 publish 都成功后，再核对 `desktop-AutoBuild` 的更新时间和资产。

### 三平台打包清单

Desktop Release 与 AutoBuild 共用 [desktop-packages.mjs](../scripts/ci/common/desktop-packages.mjs)，一共 8 个包和 8 个 `.sha256`：

| 系统与架构 | 下载格式 |
| --- | --- |
| macOS Apple 芯片（ARM64）、Intel（x64） | DMG、ZIP |
| Windows x64 | 安装版 EXE、便携版 ZIP |
| Linux x64、ARM64 | tar.gz |

发布前按清单校验文件名、非空内容和 SHA-256，多包、少包或哈希不符都会停止。Linux 由 `scripts/install/linux.sh` 安装，不提供 deb 和 rpm。本地手动打 macOS 测试包用 `package-desktop.sh --ad-hoc-sign`，它不代替 Developer ID 签名和公证。

### 在 Mac 上一次打齐五个目标

使用带 Xcode 命令行工具的 Mac，准备仓库要求的 Go、Rust、Node.js、Python 3，并登录有权读取仓库变量和 Release 的 `gh`。首次补齐工具和 Rust 目标，以下组合用 Zig 0.17.1、Rust 1.100.0 和 Go 1.27.5 验证过。

```bash
brew install zig mingw-w64 makensis
rustup target add aarch64-apple-darwin x86_64-apple-darwin x86_64-pc-windows-gnu \
  x86_64-unknown-linux-gnu aarch64-unknown-linux-gnu \
  x86_64-unknown-linux-musl aarch64-unknown-linux-musl
```

在要发版的检出中准备好 `desktop/viva.toml` 和 `docs/releases/v<版本>.md`，执行以下命令。

```bash
sh scripts/desktop/package-all.sh
```

[脚本](../scripts/desktop/package-all.sh)使用当前源码、仓库固定的 Core 和 Viva，记录 HEAD，读取 `LITHE_UPDATE_PUBLIC_KEYS` 和 `LITHE_PLUGIN_PUBLISHER_KEYS`（环境变量优先，其次为仓库变量）。每次联网锁定已发布的插件，复核本地缓存的 SHA-256，构建两份远端服务后按顺序打包。同一检出中的打包命令共用临时嵌入文件，须串行执行。

最后一行是 `dist/desktop-local/lithe-<版本>-<随机串>/packages/` 的绝对路径，含上表 8 个包和各自的校验文件。上一级的 `official-plugins.lock.json` 用于随版本存档。每次成功都产生新目录，失败可直接重试。脚本到清单校验为止，标签、发布、签名更新源和公证由发布者另行处理。

macOS 默认临时签名，Developer ID 签名需设置 `APPLE_CERTIFICATE` 和 `APPLE_CERTIFICATE_PASSWORD`。Windows 默认无签名，签名需安装 `osslsigncode` 并设置 `WINDOWS_CERTIFICATE` 和 `WINDOWS_CERTIFICATE_PASSWORD`。两种证书变量使用与 Desktop Release 相同的 base64 编码。

Linux 桌面主程序检查 glibc 2.28 上限。Zig 0.17.1 无法转发 Rust 请求的 Cortex-A53 勘误 843419 链接器选项，涉及早期 Cortex-A53 的发行请使用原生 Linux ARM64 任务产物。

### 在 Linux 上验证五目标交叉编译

运行 Actions 的 [Desktop cross-build](../.github/workflows/desktop-cross-build.yml)。五个目标都在 Ubuntu 上构建，内嵌两种架构的远端服务。每个目标上传一份 `SHA256SUMS`，共八个预览包，保留三天。macOS 两种架构各有 ZIP 和 DMG，Windows 有 NSIS 安装包和 ZIP，Linux 两种架构各有 tar.gz。预览包省去正式版的插件和更新源，发布由维护者另行操作。

Mac 预览默认用临时签名。Desktop Release 发布者可勾选 `developer_id`，使用仓库的 `MACOS_SIGNING_CERTIFICATE`（仅含一个 Developer ID Application 身份的 base64 P12）和 `MACOS_SIGNING_PASSWORD`。缺值或签名失败会中止打包。持证签名请求时间戳，公证与装订需另行完成。

### macOS SDK 与签名

Ubuntu 从 Apple Software Update 并行下载 Command Line Tools 27.3 的两个包。仓库 Actions 变量 `LITHE_APPLE_SDK_URL` 对应 `CLTools_macOSLMOS_SDK.pkg`，`LITHE_APPLE_TOOLS_URL` 对应 `CLTools_Executables.pkg`。两项留空时用[脚本内的官方地址](../scripts/ci/common/apple_sdk.py)。两项一起设置时也要通过同一组 SHA-256 校验。升级时一起核对 Apple 软件更新目录、两个包的签名、摘要和解包路径。SDK 的使用环境按[该版本附带的 Apple 协议](https://swdist.apple.com/content/downloads/08/36/142-28105-A_F0FG4R1Z8A/izhlhjech0hbdntjjczgxtbxekul3hbw4l/142-28105.English.dist)第 2 条确认，普通非 Apple 硬件需另获授权。

脚本仅提取 macOS 26.5 SDK 和 Clang 21 的 `libclang_rt.osx.a`，后者用于 Viva 的 Objective-C 系统版本判断。LLVM 19 读不了 27.3 SDK 的 `arm64e.x1` 标记。两个包只缓存在本机。Ubuntu 24.04 本地复现时在仓库根目录执行一次，后续复用该目录。

```bash
sudo apt-get install -y curl python3 libarchive-tools clang-19 lld-19 llvm-19
export PATH="/usr/lib/llvm-19/bin:$PATH"
export SDKROOT="$PWD/.artifacts/desktop/MacOSX26.5.sdk"
python3 scripts/ci/common/apple_sdk.py "$SDKROOT"
```

Desktop Release 和 AutoBuild 在配置 `MACOS_SIGNING_CERTIFICATE` 与 `MACOS_SIGNING_PASSWORD` 后使用单身份 Developer ID Application P12。缺少证书时用临时签名，部分配置会报错。正式发布可另设 GitHub 密钥 `MACOS_NOTARY_API_KEY`，内容为 `rcodesign encode-app-store-connect-api-key` 生成的 JSON。发布时先对签好的 app 公证、装订，再写入 ZIP 和 DMG，最后签名、公证并装订 DMG。公证失败会中止发布。`publish=false` 的预检、AutoBuild 和手动预览只执行签名和打包校验。

如果使用已有的私有 SDK 归档，可以在 Mac 上用 Command Line Tools 生成它。

```bash
mkdir -p .artifacts/desktop
tools=/Library/Developer/CommandLineTools
COPYFILE_DISABLE=1 tar -czf .artifacts/desktop/sdk.tar.gz \
  -C "$tools/SDKs/MacOSX26.5.sdk" . \
  -C "$tools/usr/lib/clang/21/lib/darwin" libclang_rt.osx.a
shasum -a 256 .artifacts/desktop/sdk.tar.gz
```

把私有归档的 HTTPS 下载地址设为仓库密钥 `LITHE_MACOS_SDK_URL`，把 64 位小写 SHA-256 设为变量 `LITHE_MACOS_SDK_SHA256`。两项齐全时优先使用私有归档，只设一项会报错。

Linux 本地复现时按工作流准备 LLVM 19、`mkfs.hfsplus`（Ubuntu 的 `hfsprogs`）、[rcodesign](https://github.com/indygreg/apple-platform-rs) 和 [Mozilla 的 hfsplus、dmg](https://github.com/mozilla/libdmg-hfsplus)，把工具目录加入 `PATH`。运行以下命令可在 `dist/desktop/darwin-arm64/` 生成 `.app`、ZIP 和 DMG。Intel 目标把 `arm64` 换成 `amd64`。

```bash
SDKROOT=/path/to/MacOSX.sdk scripts/desktop/package-desktop.sh --target darwin --arch arm64 --ad-hoc-sign
```

持证时去掉 `--ad-hoc-sign`，设置 `APPLE_CERTIFICATE` 和 `APPLE_CERTIFICATE_PASSWORD`。只需裸程序时把签名参数换为 `--format binary`。显式的 `--target linux` 选择 Zig，`--target windows --arch amd64 --no-sign` 选择 MinGW-w64 和 NSIS。

Linux 复用 Viva 的资源、文件关联和 ZIP 写入逻辑。DMG 使用 HFS+ 和 `/Applications` 快捷方式，Finder 采用默认布局。工作流检查签名标记、资源封装、架构，解开两种包对照整个应用与执行权限。在 Mac 上用 `codesign --verify --deep --strict "Lithe Desktop.app"`、`codesign --verify --strict <映像路径>` 和 `hdiutil verify <映像路径>` 复核，再挂载检查启动。

### 独立工作树的本地编译

可选模块 IDE MCP 的 `module/ide-mcp/dist/` 由模块独立生成，只有源码版本、目标系统与架构、Go 工具链和签名身份一致时才可复制。构建临时目录和插件私有 `connections/` 不跨工作树复制。

编译目录只有留在同一个检出里才能增量复用。选检出和复制缓存的方法见[检出与缓存](../.agents/skills/develop-lithe/references/checkout-and-cache.md)，每种构建产物、缓存和用户数据归谁、能不能复制见[本地编译与运行资源](development/local-build-resources.md)。新增这类资源时在后者登记。
