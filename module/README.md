# 编辑器可卸载模块

第一次写模块，先读[创建同仓模块](CREATING.md)：怎么选界面形态和语言，绘制损耗、跨进程通信、崩溃隔离要提前考虑什么。本文只讲登记、构建、注入和打包的要求。

| 模块 | 作用 | 界面与语言 | 分发 |
| --- | --- | --- | --- |
| [github](github/) | GitHub 工具窗口 | `nativeView`，Zig 界面 + Zig 后端 | 随桌面预装 |
| [dependencies](dependencies/) | 依赖浏览器 | `nativeView`，Zig 界面 + Go 后端 | 随桌面预装 |
| [terminal-motty](terminal-motty/) | Motty 终端 | `ui.terminalProviders`，Go 动态库 | 随桌面预装 |
| [agent-manager](agent-manager/) | AI 管理与对话 | `processView`，Go + Viva + Rust | 随桌面预装 |
| [markdown](markdown/) | Markdown 编辑器 | `processView`，Go + Viva | 随桌面预装，实验性 |
| [ide-mcp](ide-mcp/) | 外部编程助手连接项目 | 设置页视图，Go 后端 | 按需安装，实验性 |

## 新增同仓模块的标准模板（必遵）

凡是放在 `module/<name>/` 下、需要随 `make run` 注入、随桌面包分发或由 [native-modules.yml](../.github/workflows/native-modules.yml) 构建的同仓模块，都**必须**按以下统一跨平台模板组织（以 [github](github/) 和 [dependencies](dependencies/) 为标准示例）：

1. **全平台登记清单（[official-plugins.json](official-plugins.json)）**
   - `make run`（[run-with-plugins.sh](../scripts/desktop/run-with-plugins.sh)）、桌面打包（[package-desktop.sh](../scripts/desktop/package-desktop.sh)）和 5 平台 CI（[native-modules.yml](../.github/workflows/native-modules.yml)）都**不会**自动扫描 `module/` 目录，只读取 `module/official-plugins.json`。
   - 新模块必须登记全部 5 个目标平台：`darwin-arm64`、`darwin-amd64`、`linux-amd64`、`linux-arm64`、`windows-amd64`，并设置 `"localArchive": "<name>/dist/package"`。
   - 随桌面预装的模块设置 `"defaultBundled": true`。暂不预装的设为 `false`，此时桌面打包和 `native-modules.yml` 会跳过它，`make run` 仍会注入。
   - 预装模块的每条登记写 `"icon": "<name>/assets/icon.svg"`（或 `.png`），作为插件市场和「已安装」页的列表图标。路径相对 `module/`，文件不进插件包，因此只改图标无需升版。图标不超过 8 KiB，并在明暗主题下都清晰。优先用纯填充 SVG（可用两色线性渐变），不用描边、`<text>`、`<style>` 或 `<image>`；SVG 无法还原的官方图稿用 PNG，边长至少 96 像素。`terminal-motty/assets/icon.png` 是 [Motty](https://github.com/t8y2/motty) 官方 `assets/icon-tile.png` 的原文件（Apache-2.0）。`bundle-plugins` 编译校验后写入客户端内嵌的随包索引，无法绘制时停止打包。
   - 预装模块的每条登记写 `"listing": "<name>/assets/listing.json"`，作为插件市场详情和「已安装」概览里的介绍。与图标一样不进插件包，只改介绍无需升版。文件字段见下表，未知字段、空文本、单个文件超过 4 KiB 或非 https 主页都会让 `bundle-plugins` 停止打包。介绍面向使用者，写能做什么、怎么开始和限制，用词与插件界面一致，不写构建步骤和内部协议。

     | 字段 | 内容 |
     | --- | --- |
     | `description` | 必填，一句英文简介 |
     | `localizedDescriptions` | 按语言标签的译文，至少提供 `zh-Hans` |
     | `overview`、`localizedOverviews` | Markdown 介绍的文件名，相对 `listing.json` 所在目录，按 `overview.md` 和 `overview.zh-Hans.md` 命名 |
     | `tags`、`license`、`homepage` | 标签、SPDX 许可证标识、模块主页 |
     | `experimental` | 整个模块仍在测试时写 `true`，插件市场和「已安装」页会显示「实验性」标签。稳定后删掉这一行，随下一个桌面版本生效。只有个别功能在测试时不要写，见[标注实验性功能](CREATING.md#标注实验性功能) |

2. **清单模板 `plugin.json.in` 不得写死平台后缀**
   - 原生动态库与后端可执行文件路径必须使用 `@LIBRARY@`、`@BACKEND@` 与 `@SHA256@` 占位符，由打包脚本按目标平台替换：
     - macOS：`lib/<name>.dylib`、`bin/<backend>`
     - Linux：`lib/<name>.so`、`bin/<backend>`
     - Windows：`lib/<name>.dll`、`bin/<backend>.exe`

3. **统一构建与 CI 脚本布局**
   - `Makefile`：薄封装，统一转发到 `bash scripts/build/plugin.sh $@`，至少支持 `package`、`frontend`、`test`、`check`。
   - `scripts/build/plugin.sh` 从模块根目录加载 [module-target.sh](../scripts/ci/common/module-target.sh)，默认按 `go env GOHOSTOS / GOHOSTARCH` 打包。Linux 上支持用 `LITHE_MODULE_TARGET` 选择目标。构建后端和动态库，完成平台签名后再渲染 `plugin.json`，产出 `dist/package/` 和 `dist/<id>-<version>-<platform>-<arch>.zip`。
   - `scripts/build/package.py`：渲染清单与打 ZIP；打包时必须显式写入 Unix 文件权限位（`create_system = 3`，库与后端 `0100755`，清单 `0100644`），避免 Windows 构建出的 ZIP 在 Unix 解压后丢失可执行权限。
   - `scripts/build/ci.sh` 在目标与宿主一致时执行格式检查、单元测试、原生探针与打包。交叉编译时 CI 直接调用 `scripts/build/plugin.sh package`，通过 ZIP 中的文件头、执行位、清单和原生库摘要验收。两条路径都应能在干净检出里获取固定版本的 SDK。
   - `.gitignore`：至少忽略 `dist/`、`.zig-cache/`、`.artifacts/`，避免构建产物污染工作区。

由后端进程绘制界面（`processView`）的模块没有动态库，不需要 `@LIBRARY@`、`frontend`、Zig 和原生导出探针，其余要求相同，见 [agent-manager](agent-manager/)。

## 使用 GitHub 工具窗口

模块按 macOS 和 Linux 的 amd64、arm64，以及 Windows amd64 分别构建；各平台的运行验证与宿主支持范围见模块说明。安装包含 GitHub 模块的桌面包后，在右侧工具窗口或命令面板打开 GitHub，从账号菜单登录，不需要 GitHub CLI。输入 `owner/name`，或留空让模块识别当前仓库。可在插件管理页卸载模块。

## 单独构建与验证

先按 [GitHub 模块说明](github/README.md) 准备 Zig 和测试依赖，再从仓库根目录运行：

```sh
make -C module/github package
make -C module/github test-package
# macOS 完整验证（需配套 Core）
make -C module/github check
```

`module/github/dist/package` 和同目录下的 ZIP 是未签名开发产物。单独构建不会安装模块，也不能直接用于桌面预装。

### Linux 交叉编译

用 Linux CI 维护五个目标。在 Linux 上按 [CI 工具链](../.github/actions/setup-module-build/action.yml) 准备 Go、Zig、目标 Rust 标准库和链接器。Windows 使用 MinGW-w64，Linux 使用 Zig 和 glibc 2.28 基线。macOS 使用 LLVM、rcodesign 和 [Apple 官方 SDK 与运行库](../docs/ci-builds.md#macos-sdk-与签名)，日常 CI 在 Ubuntu 直接下载并校验。

```bash
# 在仓库根目录为 Windows 构建单个模块
LITHE_MODULE_TARGET=windows-amd64 bash module/github/scripts/build/plugin.sh package

# 在一个全新检出中按 CI 清单构建并校验同一目标的所有模块
TARGET=windows-amd64 LITHE_MODULE_TARGET=windows-amd64 LITHE_CORE_PIN=1 \
  python3 -B scripts/ci/common/official_plugins.py build-modules
```

每个目标使用独立检出，CI 要求每个模块的 `dist/` 中只有一个 ZIP。只给目标编译命令设置 `GOOS`、`GOARCH` 和 `CC`，让测试、清单生成和探针工具使用宿主工具链。提交前需要验证各系统实际加载行为时，在 [Native module packages](../.github/workflows/native-modules.yml) 手动勾选 `native`，在五个匹配的宿主上运行 `ci.sh`。日常调试继续用 `make run`。

## 本地运行时注入

在 `desktop/` 下执行 `make run`（或 `make dev`），会把 [同仓清单](official-plugins.json) 里匹配本机平台、带 `Makefile` 或 `scripts/build/plugin.sh` 的模块全部打包（不论 `defaultBundled`，只更新不预装的 `updateOnly` 条目除外），用一次性密钥签名后注入 Dev 客户端并启动。

| 命令 | 作用 |
| --- | --- |
| `make run` | 打包并注入全部已登记模块后启动（不跑模块测试） |
| `make run test` | 同 `make run`，并运行每个模块的 `test` |
| `make run plugin=github` | 只注入指定的已登记模块，可写模块目录名或插件 ID，多个用英文逗号分隔（如 `plugin=github,markdown`，可加 `test`） |
| `make build-plugin` | 只构建带注入模块的客户端，不启动（可加 `test`） |
| `NO_PLUGINS=1 make run` | 不注入模块，构建普通 Dev 客户端 |

本地先列出要注入的插件，再对每个模块执行 `package`（仅在传入 `test` 时继续执行 `test`），给出各自的用时和结果，全部结束后构建 Lithe。同时处理几个模块由启动时的空闲情况决定，每个模块预留 2 个空闲核和 3 GB 可用内存，至少 1 个，可用 `PLUGIN_JOBS=2 make run` 指定。模块任务以较低优先级运行。

模块打包失败时跳过它，测试失败只提示，都不影响启动。每一步的完整输出在 `.artifacts/plugin-logs/`，失败时直接显示末尾部分。本机缺少模块 `test` 需要的条件时，`test` 应以状态 77 退出，并把原因作为最后一行输出，这里会显示为跳过。

设置了 `CI` 环境变量时改为执行模块的 `check`，任何模块失败都会中止。两种情况都经过 `bundle-plugins` 的签名与清单校验；一次性密钥只用于开发，正式发布签名仍由下面的打包流程负责。

首次启动时，宿主默认安装当前平台随包提供的全部预装模块。可在「设置 → 插件 → 已安装」逐个卸载。开发版重新构建只刷新仍有随包安装凭据的已安装副本，保留已卸载模块的标记，不覆盖手动安装的同 ID 插件。

## 随桌面打包

正式版按 `official-plugins` 前缀查主仓库的分卷 Release（`official-plugins-1`、`official-plugins-2` 等）。正整数仅表示存储分卷，不表示兼容版本。按卷号从大到小查找精确文件名，仅在 404 时换卷，校验失败直接中止。资产名为 `<id>-<version>-<GOOS>-<GOARCH>.zip`，发布后不覆盖，也不清理历史版本。修改模块须同步升版。

新版本合入 main 后，[Official Plugins 工作流](../.github/workflows/official-plugins.yml)提前构建，发布者在 GitHub Actions 点 “Run workflow” 才签名并追加到编号最大的现有分卷。以前的运行构建成功的包可以复用，即使那次运行整体失败。缺包、模块源文件（`.md` 除外）或共用构建输入发生变化时会重建。发布后再改代码必须升版。一卷最多 1000 个文件，放不下时由维护者手动建好下一卷再重跑。某个任务失败时用 “Re-run failed jobs” 重跑。

桌面发版（包括预检）不构建插件，只使用已发布的包：开始时核对本版登记的包都已发布，与上一稳定版锁过的摘要一致，否则列出缺少的包并停止。每次桌面 Release 附带 `official-plugins.lock.json`，记录本版全部 ZIP 摘要。AutoBuild 仅使用本次固定提交的源码在各平台原生构建，以临时密钥签名并随客户端交付；不读取正式版锁、不下载或发布官方插件 ZIP。预览版官方列表仅提供随包恢复，社区市场不受影响。每个桌面版本按自己的检出选择包，不读 Latest。构建需配置 `LITHE_PLUGIN_PUBLISHER_KEYS`，缺摘要、下载失败或签名不匹配时停止打包。校验清单和签名 ZIP 都编入程序本体，应用内更新和各种安装方式都会带上。锁文件里没变的插件字节相同，增量补丁不会重复携带，启动时也不会重新安装。卸载只删除安装副本，断网时仍可从「插件市场 → 官方」恢复；恢复须重新审批，不继承首次预装的原生权限。

普通源码构建（`go build` 或 `NO_PLUGINS=1 make run`）无需准备签名产物，也不会把本地开发包带入安装包。指定 `LITHE_OFFICIAL_PLUGIN_ROOT` 或 `LITHE_OFFICIAL_PLUGINS` 启用随包分发后，桌面打包脚本按 [同仓清单](official-plugins.json) 和目标平台选择模块。`localArchive` 默认相对清单目录解析，可用 `LITHE_OFFICIAL_PLUGIN_ROOT` 指定独立的已签名产物目录。例如在该目录下准备 `github/dist/package/`，并在构建环境中设置 `LITHE_PLUGIN_PUBLISHER_KEYS`（密钥 ID 到十六进制 Ed25519 公钥的 JSON 对象），然后执行：

```sh
LITHE_OFFICIAL_PLUGIN_ROOT="$PWD/.artifacts/distribution" \
  ./scripts/desktop/package-desktop.sh --arch arm64 --format app,zip --ad-hoc-sign
```

桌面应用的临时签名不能替代模块发布者签名。匹配目标的模块缺包或签名验证失败时，打包会停止。需要自选清单时，用 `LITHE_OFFICIAL_PLUGINS` 指定 JSON 文件路径。
