# Agent 笔记：CI 构建缓存与测试产物策略

状态：已实现

## 先说结论

缓存只保存受版本和依赖约束的中间构建结果，最终程序和安装包始终从当前源码构建。主线预热五个发布目标的 Core，未命中时由使用它的作业补编。普通 Draft 延后 macOS 和 Windows 检查，减少原生 runner 的占用。合入时如何核对实际执行范围见[评审与合入证据](2026-12-12-pr-review-and-merge-evidence.md)。

## 问题

Viva 桌面端要在 macOS、Windows 和 Linux 上构建，Rust Core 和 Go 桌面端的耗时来源不同。如果只缓存最终可执行文件，容易复用错误的构建结果，也无法稳定获得测试安装包。

## 决策

- [官方模块](../../../../module/README.md#linux-交叉编译)在 Ubuntu 上按目标交叉打包，共用桌面端工具链和按目标区分的 Core 缓存。缺少 SDK 配置的构建及外部 PR 保留 macOS 原生任务。上传前逐包核对清单和二进制，平台签名早于原生库摘要，插件发布者签名由独立任务完成。模块与宿主匹配才加载原生代码，手动 `native` 模式覆盖五个原生环境。复用旧包时同时比较模块源码和共用构建输入。

- Mac 本地打包和 Linux 手动交叉编译共用发布矩阵。`desktop-go.sh --target` 只为目标设置 Rust 链接器和 Go 的 C 编译器，生成文件关联和校验插件仍要运行宿主架构的程序。Intel Mac 发布任务在暂存 Intel Core 后恢复同一修订的 ARM64 Core，供 Apple 芯片上的插件校验复用。跳过文件关联检查只能省掉第一个使用者。
- 本地五目标打包复用同一个检出的生成文件，按目标串行执行，最后整批核对。预览 CI 的各目标有各自的检出，可以并行。交叉编译的 Core 使用独立缓存键，暂存身份记录 Zig 的目标或 macOS SDK 的标识。
- Linux 上用 Clang 和 LLD 编译 Mac 程序。Go 链接器会重写 Mach-O 的 UUID，所以等最终链接和 Viva 资源封装完成后再让 rcodesign 签名。ZIP 和 HFS+ 磁盘映像复用同一份签好的应用，映像最后单独签名。预览默认临时签名，使用 Developer ID 需由发布者显式选择。工具、私有 SDK 和签名材料均留在构建环境。
- 日常开发只使用 `main` 作为基线：新分支从最新 `origin/main` 创建，PR 直接合入 `main`。每日 AutoBuild 默认构建 `main`，Agent Notes 和功能矩阵网页也跟随 `main`；`preview` 不再承担集成或发布源码入口。预发布渠道、标签和 appcast 名称是产品更新协议，不随源码分支改名。
- `main` 的保护由 GitHub 规则集控制。用 `gh api repos/1lck/Lithe-IDEA/rules/branches/main` 查询生效条件，审批人员和豁免名单随授权变化，不在笔记中固定。仓库所有者和 `LITHE_RELEASE_ACTOR` 控制 Desktop Release 工作流的运行资格，不能由此推断所有手工发布权限。
- `Desktop CI gate` 依赖范围分类、版本固定、格式与脚本、Linux 测试、Linux 视觉检查、远端服务、依赖性能对比、macOS 和 Windows 的结果。纯文档、单个独立模块和纯发版按[分类结果](../../../../docs/ci-builds.md#desktop-ci-如何判定)跳过桌面测试。保留工作流入口，让[汇总脚本](../../../../scripts/ci/desktop-ci/verify-ci-gate.mjs)始终能上报正式评审所需的检查。Linux 作业还检查 Agent 笔记、功能矩阵源数据及平台变更对应的能力记录，防止独立工作流的路径过滤遗漏必需检查。
- 更换 PR 目标后需要对新目标重新取证。标题、正文或仅修改目标分支不会触发 Desktop CI，原有结果可能仍对应旧基线。
- `Desktop CI` 采用快速失败分层依赖：`linux-test` 与 `remote-server` 等待 `prepare`、`pins`、`linux` 通过后再启动；`wait-for-release`、`macos` 与 `windows` 等待 `linux-test` 通过后再分配原生 runner，既避免格式/单测失败时浪费原生机时，也在 `main` 快速连续合入被取消时把消耗留在 Linux 阶段，汇总时仍逐项核对本轮应执行的任务。
- `check.sh` 将 `./cmd/lithe` 与所有 UI 包归入 `DEV_TESTED`，按同一分区执行 `go vet` 和 `go test`（`buildinfo` 在无标签和 `-tags dev` 下各跑一次，Linux CI 另在 glibc 2.28 容器内无标签编译 `./cmd/lithe`），避免无标签阶段重复编译 `workbench`。`workbench` 通过 `go test -c -tags dev` 一次性编译链接测试二进制，再经 `desktop-go.sh --exec` 分八组执行，前七组按名称选择 A–C、D–G、H–N、O–Q、R–S、T–U、V，最后一组执行其余用例（每组显式 `-test.timeout=10m`，退出时清理临时目录），避免每组重复 cgo 链接并让 macOS 硬链接测试替身复用同一代码签名身份。Windows 上以 T 到 Z 开头的工作台测试一起运行仍会达到 10 分钟时限（#3569），因此单独运行包含版本控制测试的 V 组。拆分耗时较长的组，沿用每组时限。最后一组排除前面实际运行的范围，保留其他名称和示例。用 `node --test --test-timeout=60000 scripts/desktop/check.test.mjs` 检查分区、单次链接、分组、退出码与清理。
- macOS 的 Desktop CI 测试任务设置 `GOMEMLIMIT=3600MiB`，并对 `workbench` 测试包设置 `-dwarf=false -N -l -c=1`（关闭测试编译优化、内联与编译器后端并发）。标准 `macos-26` 运行器仅有 7 GB 物理内存（系统常驻约 1.6 GB），随着 `workbench` 规模增长，旧配置 `GOMEMLIMIT=5600MiB` + `-l` 的编译峰值已升至约 5.65 GiB（6.06 GB），触发 macOS 内核压缩内存膨胀至 2.66 GB 与 71% 内核 `sys` CPU 抖动，单次编译耗去约 39 分钟（见 2026-12-18 运行 `50354298493`）；以 `GOMAXPROCS=3` 本地对照实测，改为 `GOMEMLIMIT=3600MiB` + `-N -l -c=1` 后峰值 RSS 降至约 4.90 GiB（5.26 GB，下降约 800 MB），这是当时的测量值。发布构建保持原有无限制优化配置。
- macOS 整个任务限时 160 分钟。2026-12-29 的[超时任务](https://github.com/1lck/Lithe-IDEA/actions/runs/52391356223/job/162075409649)出现持续换页。工作台测试到第 116 分钟才开始，原有的 120 分钟上限只够跑第一组的一部分。[同版主线](https://github.com/1lck/Lithe-IDEA/actions/runs/52327398127/job/161928115104)从第一组开始到结束约需 25 分钟。余量留给 Core 缓存未命中和运行器波动。每组测试仍限 10 分钟。整项任务最坏会多占用运行器 40 分钟。`top` 每分钟采样一次，覆盖检查步骤全程。
- `linux-visual` 等待 `linux-test` 解析并暂存 Core，再用同一提交和缓存键运行十组截图。独立任务会增加一次环境准备，但字体源故障和截图失败不会再阻止原生平台启动。视觉检查仍是合入条件，普通 Draft 也不跳过。只有 PR 在 Core 验证成功、单测失败后继续出图，方便评审。主线和手动运行在单测失败后跳过截图。纯软渲染的 `workbench` 截图测试（`TestVisualDiagnosticUnderline`、`TestVisualUpdateDialog`）统一归口到 `linux-visual` 复用预编译无头二进制（避免 9 次重复链接）；`macos` 与 `windows` 仅保留轻量包 `./internal/settingswindow` 的原生设置无头截图，使原生 runner 上 `workbench` 只编译一次。
- 发版和测试都尽量不编译 Core。暂存 Core（staged Core，`build-desktop-core.sh` 编好、可以直接拿去链接的 Core 静态库、头文件、`lithe-mcp` 和记录构建身份的 `identity.txt`，每个目标约 13 MB）按构建目标分开缓存。缓存键由“构建目标 + Linux 的 glibc 版本 + Rust 工具链身份 + release + 固定的 Core 修订”组成，Desktop CI、Desktop Core cache、AutoBuild 和 Desktop Release 对同一目标用同一个键。例如 Release 打 Linux arm64 包时恢复 `desktop-core-staged-aarch64-unknown-linux-gnu-glibc2.28-<工具链>-release-<修订>`，这份由 main 上的 Desktop Core cache 保存；恢复后 `build-desktop-core.sh` 核对 `identity.txt`（含 `linux-glibc=2.28`）一致就直接返回，不跑 git 和 cargo。
- main 负责把五个目标都编好。Desktop CI 在 main 推送时编 aarch64-apple-darwin、x86_64-unknown-linux-gnu 和 x86_64-pc-windows-gnu；`desktop-core-cache.yml` 在 main 改动固定修订或工具链时，编 CI 不测的 x86_64-apple-darwin 和 aarch64-unknown-linux-gnu；AutoBuild 缺哪个就编哪个，存在 main 的作用域。发布标签的运行能读 main 的缓存，所以正常发版一个 Core 都不编。
- 编完 Core 立刻保存暂存 Core，不等测试或打包成功。不要用 `actions/cache` 在任务结束时统一保存：它只在任务成功时保存，测试失败一次，下一次运行又要冷编。v0.8.20 发版耗时 49 分钟，就是因为 Core 缓存这样丢失了。
- 缓存里的 Core 必须和打包时自己编出来的一样。Linux 上用新 glibc 编出的 Core 在旧 glibc 上不能运行（例如 Ubuntu 22.04 的 glibc 2.35 产物在 UOS 1070、Debian 10 等 glibc 2.28 发行版会报 `GLIBC_2.29..2.34 not found`）。因此所有 Linux Core 编译（`x86_64-unknown-linux-gnu`、`aarch64-unknown-linux-gnu`）与 Linux 桌面包构建（`package-release.sh`、`package-autobuild.sh`）都在宿主机 runner（`ubuntu-22.04` / `ubuntu-22.04-arm`）上通过 `scripts/ci/common/linux-glibc228-env.sh` 统一进入 `almalinux:8.10`（glibc 2.28）容器执行：Core、内嵌 `lithe-mcp` 与 Go cgo 链接全部面对同一套 glibc 2.28 系统头文件与基础库，同时把 Go/Cargo/Rust 工具链缓存路径从宿主机挂载进容器，且严格不把宿主机 `/usr/bin` 前置进容器 `PATH`，确保 `gcc`/`ld` 始终使用容器内置版本。Desktop CI、Desktop Core cache、AutoBuild 和 Release 对 Linux 目标统一向 `resolve-desktop-core-pin` 传入 `linux-glibc: '2.28'`，并在保存暂存 Core 与发布包前用 `scripts/desktop/verify/verify-linux-glibc.mjs --max 2.28` 校验 ELF `DT_VERNEED`/`SHT_GNU_verneed`，拒绝任何高于 `2.28` 或 `GLIBC_PRIVATE` 的依赖（交叉编译 Windows Core 的 `windows-core` 作业仍直接使用宿主机 `ubuntu-latest`）。Windows 的暂存 Core 无论在 Windows runner 上原生编，还是在 Linux 上交叉编，得到的都是同样的 Windows 静态库、`lithe-mcp.exe` 和 `identity.txt`，链接都由 Windows runner 的 MinGW 完成，所以用 `enableCrossOsArchive` 共用一个键。
- Cargo 构建目录（依赖、编译中间产物和构建脚本输出，约 300 MB；固定修订变化时只重编改动的部分）只由 main 保存。PR 只恢复、不保存：同一个 PR 的后续运行已经能恢复暂存 Core，而每个 PR 存一份构建目录会挤掉 main 和发版要读的缓存（仓库缓存上限 10 GB，已经用满）。发布标签的运行也只读 main 的 Cargo 缓存，只保存体积小的暂存 Core，让重跑同一标签的失败任务时不必再编；标签作用域里的缓存只有这个标签自己能读到。
- macOS 两种芯片（`darwin/arm64` 与 `darwin/amd64`）在 Desktop Release 与 AutoBuild 中拆成两个独立矩阵任务并行打包，不再在同一台 macOS runner 上串行循环；每个任务只编单个目标，Cargo 构建目录缓存键直接用单目标 `matrix.rust-target`（`aarch64-apple-darwin` 或 `x86_64-apple-darwin`），与 Desktop CI 和 Desktop Core cache 的键保持一致。
- Desktop Release 与 AutoBuild 的 Windows 打包是独立任务 `build-windows`，只有它依赖交叉编译的 `windows-core`；macOS 和 Linux 不等待。Windows Core 缓存未命中时要编约 8 分钟，而 macOS 打包通常最后完成，让它等待会直接推迟整个发版。两个任务用 YAML 锚点共用同一份环境变量和步骤，修改打包步骤只改 `build`。`publish` 必须同时要求两者成功。不为此在 Desktop Core cache 里增加 Windows 目标：固定修订一天可能变动多次，多数修订不会发版，main 的 Desktop CI 也已保存这份 Core。
- 发版性能对比是独立工作流 `desktop-release-performance.yml`。Desktop Release 只用 `start-performance` 启动它并传入源码、Viva 和 Core 的提交，不等待也不读取结果。对比要跑约一小时，而它只给警告；v0.9.0 的五个安装包打完后，发布仍在等它。不能只从 `publish` 的依赖里去掉它而留在同一个工作流：运行要等它结束才算完成，依赖发版完成事件的看板部署也会推迟。
- 读取固定修订和 glibc 版本的逻辑只在 `.github/actions/resolve-desktop-core-pin` 一处，所有工作流都调用它，不要在工作流里再复制一份 sed。桌面 Core 的键不含构建脚本的哈希，判断旧缓存能否使用靠 `identity.txt` 记录的修订、rustc、目标、配置、`linux-glibc` 与 macOS 部署版本。如果修改构建脚本会改变 Core 的字节，却不改变这些字段（例如新增 Cargo 特性或链接参数），就必须同时把新参数写进 `identity.txt`，否则会继续恢复旧 Core。远程服务器的缓存键另含 `build-remote-server.sh` 的哈希。
- 只缓存 Cargo 构建目录和暂存 Core，不缓存最终安装包或桌面可执行文件。Go 桌面端和安装包每次都从当前源码重新构建和打包。
- 关闭或合并 PR 时，清理工作流按来源仓库、来源分支和关闭时间查找所有历史运行，不能只查最后一次提交。清理使用 GitHub 的强制取消接口，避免旧运行继续占用托管 runner。取消失败只有在运行已经结束时才视为正常竞争；权限或 API 故障必须使清理检查失败，不能伪装成清理成功。保留关闭后创建的运行、其他来源仓库、非 PR 事件和清理运行自身。
- 清理工作流不依赖 `pull_request_target`（GitHub 默认禁止公开仓库运行它，2026-12-03 起曾导致关闭 PR 时启动失败），顶层默认 `permissions: {}`，改为职责分离的双触发互补：`pull_request` 的 `closed` 事件（仅需 `actions: write`）继续即时清理同仓库分支 PR 的在跑运行；同时监听 `push` 到 `main`（作业级 `actions: write`、`contents: read`、`pull-requests: read`），专职清理外部 fork PR 的残留运行——先经 `commits/{sha}/pulls`（保序去重且确保 `github.sha` 不被 20 提交上限截断）反查合入的外部 fork PR 并按来源仓库/分支/关闭时间强行取消全部历史在跑运行，再对剩余活跃外部 fork `pull_request` 运行按 `pulls?state=all&head=<owner>:<branch>` 核实分支上仅存在已关闭 PR 后清扫（覆盖未合入直接关闭的 fork PR，且规避 `commits/{sha}/pulls` 漏返未合入关闭 PR 与 422 报错）。两类作业均按工作流路径 `.github/workflows/cancel-closed-pr-runs.yml` 排除并发清理运行本身，避免同仓合入时相互取消或并发竞争。
- Desktop CI 按 PR 编号或分支对运行分组。后续推送会取消同一个 PR 或 `main` 的旧运行，防止连续合入挤占原生 runner。手动运行单独分组。确认主线结果时必须找到覆盖该提交的成功运行。
- 取消不算验证通过。当前工作流未被取消时，即使测试失败，汇总检查也必须执行并失败；不能在 shell 中把取消结果转换为成功。
- Windows 的 Core 克隆使用 `--no-checkout`。即使克隆的 HEAD 已经等于固定修订，也必须在没有 Git 索引时检出工作树；否则 Cargo 清单不存在。这个恢复不使用 `--force`，冲突的未跟踪文件会阻止检出。已有索引的工作树如果缺少清单则报错，不静默恢复用户删除的文件。
- Windows 的 Rust 静态库依赖 Cargo crate 提供的导入库，不能只传系统库名称给 Go 链接器。桌面构建入口读取对应 target/profile 的 Cargo 构建输出，把实际使用的导入库目录加入链接搜索路径；相同库名对应不同字节时拒绝构建，避免误用旧缓存。路径按 Go 的参数解析规则整体引用，包含空格的目录也可使用。
- Windows 打包工具的版本检查通过 Git Bash 启动原生 NSIS 时，用单次命令的 `MSYS2_ARG_CONV_EXCL=/VERSION` 保留版本开关；否则 Git Bash 会把 `/VERSION` 转成 Git 安装目录下的路径，NSIS 误以为是安装脚本并终止。不要全局关闭路径转换，后续真实文件参数仍需要正常处理；共享工具准备 action 的 PATH、x86 与 x64 查找路径都适用这一约束。
- `setup-desktop-windows-build-tools` 始终准备并检查 MinGW-w64；`nsis` 输入默认 `true`，保持 Desktop Release 和 AutoBuild 的安装包构建行为。设置 `nsis: false` 时只准备 MinGW-w64，不查找、安装或检查 NSIS，desktop-ci 的 Windows 测试任务使用此模式。本地 action 必须在 checkout 之后调用。
- Lithe 的发布包必须显式用 Viva 的 `--cgo` 构建选项：Linux 和 Windows 默认的纯 Go 打包会关闭 cgo，使 Rust Core 的 C ABI 桥接文件不参与编译。宿主打包入口继续由 `desktop-go.sh` 提供目标编译器、静态库和头文件，再将公开选项传给 Viva；不在宿主修改 Viva 源码或增加缺失桥接的空实现。这个选项不增加运行时资源路径，也不改变资源所有权；安装包仍然只读。Linux 的最低 glibc 基线由 `almalinux:8.10` 容器（glibc 2.28）及 `verify-linux-glibc.mjs` 门禁共同保证，不能因为 Viva 默认纯 Go 就宣称 Lithe 安装包不依赖 glibc。
- macOS 没有 Developer ID 证书时，AutoBuild 和 Desktop Release 显式调用 Viva 的临时签名（ad hoc）功能，并无条件校验完整 app bundle。只保留 Go 链接器生成的可执行文件签名，会漏掉 Info.plist 与资源封装，实际下载包报“code has no resources but signature indicates they must be present”；不能以“没有证书”为由跳过完整性校验。临时签名不提供 Apple 开发者身份或公证，Gatekeeper 仍可能拦截，下载说明必须如实说明；不能把临时签名包装成免提示分发。
- Desktop Release 和 AutoBuild 必须共用 `scripts/ci/common/desktop-packages.mjs` 定义的构建矩阵、格式和下载文件名，不能各维护一套清单。macOS 两种芯片各提供 DMG/ZIP，Windows x64 提供 EXE/ZIP，Linux 两种架构各提供 tarball，共 8 个包和 8 个校验文件。两条流程在任何发布写操作前检查完整清单和 SHA-256，不能只检查“下载到的文件”而漏掉未生成的包。0.8.39 起不再提供 DEB 和 RPM：它们不能在应用内更新，Linux 只保留 `scripts/install/linux.sh` 与 tarball 自带的 `install.sh`。文字与 XCB 库由 Viva 通过 `dlopen` 打开，不会出现在 ELF 依赖里，缺少时由安装脚本提示对应的安装命令。
- Desktop Release 的标签是 `desktop-v<version>`，发布说明的唯一文件却是 `docs/releases/v<version>.md`：两者用途不同，解析版本与上传 Release 必须按版本读取同一文件。不能另存一份带 `desktop-v` 前缀的副本来迁就读者，否则双语说明会漂移；离线解析回归只创建规范文件，缺失、空白或 manifest 版本不符时仍拒绝发布。
- 对二进制做流式校验时，匹配到目标后仍必须读完生产者的输出：`strings | grep -q` 会提前关闭管道，使 macOS `strings` 报 flush 错误，再被 `pipefail` 当成缺少版本。发布检查使用完整行匹配并把 grep 输出丢到 `/dev/null`，不关闭 `pipefail`、不忽略生产者退出码；回归同时覆盖大输出正常匹配、无匹配和匹配后的读取失败。
- 菜单无头测试先按 `gfx.RoleMenuItem` 角色过滤，再从菜单项中选择最深层；Linux/Windows 的窗口按钮可能比所有菜单层更高，不能直接把最高层的全部控件当作菜单。用合成的高层窗口按钮回归这个选择边界，保留原有远程目录、顺序与分支动作断言，不通过跳过平台或放宽预期让 CI 变绿。
- 只有 Node 脚本、没有外部依赖的工作流不为了打开 `cache` 而引入不存在的 lockfile；Bun 的真实依赖缓存保留。

## 考虑过的备选方案

### 缓存最终可执行文件

可以减少部分打包时间，但容易受到源码、编译器、SDK 和构建参数变化影响，也会掩盖当前提交是否真正完成构建，因此不采用。

### 只缓存下载依赖

能减少网络等待，但无法覆盖 Rust Core 的主要编译成本，因此扩展为缓存 Cargo 的中间输出和构建脚本结果。

### 发版前先用一个共用任务编好全部 Core

可以用一个可复用工作流或计划任务统一编五个目标，再让各打包任务下载。但这样每次发版都会多一层任务依赖和产物传递，而且新的任务结构只能在真实发版时验证，出错就会挡住发版。改为由 main 提前编好、发版只恢复缓存，发版流程本身的结构保持不变。

### PR 也保存 Cargo 构建目录

可以让同一个 PR 的下一次运行少编一点，但同一 PR 已经能恢复暂存 Core，多存的约 300 MB 只会挤掉 main 和发版要读的缓存，因此不采用。

### 发布标签不保存任何缓存

标签作用域的缓存别的运行读不到，看起来没有用处。但发版任务失败后重跑同一个标签很常见，暂存 Core 很小，存下后重跑不用再编；体积大的 Cargo 构建目录仍然不存。

### 保留 preview 作为长期集成分支

会让审核、必需检查、定时构建和文档基线分成两套，并且需要额外的 preview 到 main 提升 PR。两条分支完成历史整合后改为 main 单一基线，减少权限和源码来源漂移；代价是 main 同时承载日常集成，稳定发布仍通过版本标签区分。

### 所有 PR 都强制生成完整安装包

会增加文档和不需要产品包的改动的构建时间与存储成本。安装包不是合并判断的输入，因此 PR 只运行测试，需要安装包时手动运行发布工作流。

### 所有 Linux 测试和发布都改用 `container:` 或 `zig cc`

本地打包和手动交叉编译用 `zig cc`，对最终 ELF 和 MCP 检查 glibc 符号上限。Zig 0.17.1 无法传递 Rust 给早期 Cortex-A53 的勘误 843419 链接选项，Windows 目标还需要 MinGW-w64 的导入库。原生测试和发布保留各自的工具链。

把整个 GitHub Actions 作业放到旧基础镜像 `container:` 下会与当前固定在 Node 24 的官方 actions（以及跨平台 `build` 矩阵里同时包含 macOS/Windows runner）冲突，且难以与宿主机上已准备的 `setup-go` / `rust-toolchain` 工具链和缓存目录统一配合；改用 `zig cc` 交叉链接 Rust staticlib 与 Go cgo 则引入额外编译器链并存在与 Rust/MinGW/Viva 链接器细节漂移的风险。改由脚本 `scripts/ci/common/linux-glibc228-env.sh` 在步骤内以 Docker 执行编译与打包，既保持原有矩阵与官方 actions 在宿主机运行，又使用真实 `almalinux:8.10`（glibc 2.28）C 工具链。

### 在 PR 中等待完整的 Release 编译

Release 编译和打包会把反馈推迟到最慢的任务结束。Draft PR 和普通 PR 只需要测试结果，发布工作流负责产出安装包。

## 后果

- 普通 PR 更快得到检查结果；Draft PR 迭代期间不占 macOS 和 Windows runner。
- 缓存命中可以减少 Core 的重复编译，同时通过完整缓存键避免跨环境误复用。
- 冷构建、编译器变化、依赖变化和 runner 排队仍可能很慢，不能把缓存策略当作总耗时保证。
- 键里加入 glibc 版本、Windows 暂存 Core 改为跨系统共用，以及 Linux 基线从 `glibc2.35` 切换到 `glibc2.28` 后，对应旧键全部失效，合入后的第一轮 main 运行要重新编一次（能恢复旧 Cargo 目录的目标只重编改动部分）。独立插件仓库中自带的原生二进制或语言服务器仍遵循各自插件的构建基线，不由宿主打包器自动降级。
- 固定修订刚改、main 还没编完就发版时，发版任务会自己编缺少的目标，耗时和以前一样；先等 main 上的 Desktop CI 和 Desktop Core cache 跑完再发版。
- 缓存配额仍然紧张。GitHub 超过 10 GB 时先删最久没用过的缓存，所以 main 每次改固定修订都会让旧修订的缓存逐渐被替换。
- 工作流调整时必须同步检查缓存键、gate 依赖和平台矩阵；新增发布目标时，要同时在 Desktop CI 或 Desktop Core cache 里加上编这个目标的任务。

## 验证

- `sh scripts/desktop/package-all.sh` 在 Mac 上产出 8 个安装包和 8 个校验文件。见[本地构建和预览工作流](../../../../docs/ci-builds.md#在-mac-上一次打齐五个目标)。
- [Linux 预览工作流](../../../../.github/workflows/desktop-cross-build.yml)解开 ZIP 和 DMG，比对应用内容、权限和安装快捷方式。rcodesign 0.29.0 的 verify 对临时签名的空 CMS 报错，Linux 检查签名结构，Mac 上用 codesign 和 hdiutil 复验。
- `node --test scripts/desktop/verify/verify-linux-glibc.test.mjs scripts/ci/common/linux-glibc228-env.test.mjs`：离线验证纯 Node ELF64 `GLIBC_*`/`GLIBC_PRIVATE` 校验器与 glibc 2.28 容器辅助脚本的挂载、`PATH` 隔离与环境变量透传。
- `node --test scripts/ci/desktop-release/resolve-release-version.test.mjs`：纯版本与 desktop-v 标签都读取规范文件；缺失、无效说明及 manifest 不符均拒绝。

- `node --test --test-timeout=60000 scripts/ci/common/desktop-packages.test.mjs scripts/ci/desktop-release/package-release.test.mjs scripts/desktop/package-desktop.test.mjs` 验证两个渠道共用五个目标、8 个下载包，覆盖缺包、校验失败、宿主与目标架构选择及 SDK 缺失。

- `node --test scripts/ci/desktop-autobuild/package-autobuild.test.mjs`：离线验证 Linux 双架构 RPM 收集及校验和、macOS 临时签名选择和无效签名拒绝发布。

- `node --test --test-timeout=60000 scripts/ci/desktop-ci/verify-ci-gate.test.mjs scripts/ci/desktop-ci/detect-release-only.test.mjs` 验证汇总规则、改动范围分类、失败、取消、缺失结果、命令入口和 macOS 采样时长。检查真实任务时，对照首条 `workbench: A-C`、最后一组结果和设置截图步骤的时间。
- `actionlint` 核对工作流事件、依赖和表达式。另查 GitHub 上 `main` 的实际必需检查与权限范围。
- Core 缓存共用的验收要在 GitHub 上看：main 上的 Desktop CI 和 Desktop Core cache 跑完后，`gh cache list --repo 1lck/Lithe-IDEA --ref refs/heads/main --key desktop-core-staged-` 能列出五个目标当前修订的键；之后的 AutoBuild 或 Desktop Release 日志里，五个 “Restore staged … Core” 步骤都显示命中，“Restore the core build” 步骤被跳过。
- `make -C desktop check`：当前 macOS 本机的格式、vet 和 Go 测试；它不证明 GitHub Actions 或 Windows 已通过。
- `scripts/desktop/desktop-go.sh test ./internal/core -run '^TestDesktopGoFindsWindowsCargoImportLibraries$'`：受控 Cargo 输出夹具验证导入库发现、带空格路径和冲突拒绝；Windows 实机仍须编译与链接实际 Core。
- `scripts/desktop/desktop-go.sh test ./internal/core -run '^TestBuildDesktopCoreChecksOutFreshPinnedRevision$'`：使用本地 Git 仓库和编译器替身验证空工作树检出，并确认不会恢复已有工作树中主动删除的文件。
- `node --test scripts/ci/cancel-closed-pr-runs/cancel-closed-pr-runs.test.mjs`：用离线 GitHub CLI 替身验证关闭清理，覆盖分页历史运行、来源隔离、关闭时间、取消竞争和 API 失败传播。
- 真实的 CI 和发布流程需要在 GitHub 上分别验收，离线测试不能替代。

## 适用范围

- `.github/workflows/cancel-closed-pr-runs.yml`
- `.github/workflows/desktop-ci.yml`
- `.github/workflows/desktop-release.yml`
- `.github/workflows/desktop-cross-build.yml`
- `scripts/desktop/package-all.sh`
- `scripts/desktop/zig-cc.sh`
- `scripts/desktop/darwin-cc.sh`
- `.github/workflows/desktop-autobuild.yml`
- `.github/workflows/desktop-core-cache.yml`
- `.github/workflows/desktop-remote-server.yml`
- `.github/actions/resolve-desktop-core-pin/action.yml`
- `.github/actions/setup-desktop-windows-build-tools/action.yml`
- `scripts/desktop/build-desktop-core.sh`
- `scripts/desktop/desktop-go.sh`
- `scripts/desktop/verify/verify-linux-glibc.mjs`
- `scripts/ci/common/linux-glibc228-env.sh`
- `scripts/ci/cancel-closed-pr-runs/`
- `docs/ci-builds.md`
