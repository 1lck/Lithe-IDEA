# GitHub 原生工具窗口（官方开发模块）

`module/github` 与桌面同仓，独立构建和测试，不随桌面构建自动安装。`dev.lithe.github` 0.1.1 使用 API 0（`ui`、`nativeUI`、`backend`）。Zig 前端通过 Viva C ABI 和 `lithe_native_bind_v2` 绘制，不使用 WebView。`ui.contribute` 提供右侧工具窗口和命令面板入口，`backend.launch` 启动随包 Zig 后端，`workspace.metadata` 用于识别当前仓库。

**构建产物不能直接用于生产安装。** `dist/package` 和 `dist/dev.lithe.github-0.1.1-<platform>-<arch>.zip` 是签名前的开发产物。清单要求 `publisherPackage`，链接器的 ad hoc 签名不能替代发布者签名。生产分发须完成发布者签名、宿主验证和权限审批。原生库与 IDE 同进程，不是沙箱；请用下述测试验证未签名包，不要绕过宿主校验。

## PR 与 Issue 列表配色

只需编辑 [frontend/status-colors.json](frontend/status-colors.json)。每个状态独立指定 `icon`（图标）、`foreground`（标签文字）、`background`（标签底色），均为 `#RRGGBB`。例如只改 `issueOpen.foreground` 不会改变打开的 Issue 的绿色图标。当前 Viva ABI 不提供明暗模式查询，明暗共用高对比度文字和不透明浅色底；改色时请在两种主题下检查图标。工具栏强调色、检查及合并提示沿用相应状态的图标色。

在模块根目录执行 `python3 scripts/build/status_colors.py` 可单独校验；重复键、缺项、未知键或非法色值会使构建失败。执行 `make check` 查看 `.artifacts/screenshots/*-mixed.png`，再按正常流程重新打包发布。颜色在构建时转为 Zig 常量，渲染时不访问文件，不支持运行时热加载。

开放列表按更新时间混排。`reviewRequested` 和 `reReviewRequested` 仅指当前账号的直接评审请求；只请求了他人且自己没有评审记录的 PR 显示 `ready`（就绪），不代表已满足合并条件。无项目时的个人搜索没有完整评审历史，不推断待我评审。

## 支持范围

原生构建目标：macOS 13+、Linux glibc、Windows，均含 amd64 和 arm64。需要支持 v2 和原生请求取消的宿主。支持仓库管理、跨仓库收件箱和筛选、PR 与 Issue、通知、检查、变更文件和并排 diff。详情支持评论分页、评审线程和跳转到工作区文件。正文、评论与线程支持 Markdown 子集（标题、列表、引用、强调、代码和网页链接），不是完整 GFM；不加载远程图片。

支持评论、通过或请求修改、创建 PR（含草稿）、发布分支、检出和合并。检出先只读预览，确认目标分支后复核工作区与 PR 提交，只新建分支，不覆盖已有分支。合并仅接受明确可合并的开放 PR，绑定详情中的提交 SHA，并核对 GitHub 的合并结果。

### 中央编辑器详情

点击列表标题或在聚焦标题上按 Enter，通过已授权工作区的 `editor/openView` 打开原生编辑器。标签名固定为 `Issue #88 · owner/repo` 或 `PR #73 · owner/repo`，仓库名按小写规范化。同项目内相同标签复用；每个标签单独加载详情、评论与评审，侧栏不参与详情导航。没有项目上下文或打开失败时保留列表并提示错误，不在侧栏加载详情。

需配套支持原生标签标题回调 `lithe_native_editor_title` 的桌面端。仅替换插件不能使旧宿主按标题区分文档。标题只用于呈现及标识文档，工作区仍由宿主绑定；检出时后端复核实际 origin。

### 与桌面内置版的差距

在以下依赖和流程完成替代前，仍需保留内置入口：

- 账户：目前使用外部 `gh`，没有内置设备授权、账户恢复、退出和多窗口同步。已保存仓库与偏好也不会自动迁移。
- 评审与创建：没有 Agent 会话和 Skill 选择、评审历史与可编辑草稿交接、AI 生成 PR 标题和正文；创建表单及发布预览仍与内置版不同。
- 呈现：详情尚无完整 Markdown 交互及草稿预览。收件箱缺运行时配色设置与可见时定时刷新，运行中的检查也不自动刷新。
- 分发：六目标已配置 CI，除 Apple Silicon 外原生运行待验证，签名随包安装尚未验收。Windows arm64 模块构建不代表桌面宿主已支持该目标。市场的匿名查询不再需要账户实例，仍复用公共 HTTP 传输与 Core 请求计划。

真实使用需要宿主 PATH 中有已持久登录 github.com 的 `gh`，包内不含 CLI，不转发 `GH_TOKEN` 或 `GITHUB_TOKEN`。打开 GitHub 后输入 `owner/name`，或留空尝试识别单目录本地工作区。权限、并发上限及调用协议见[后端说明](backend/README.md)。请求没有业务截止时间；取消后不会自动重试，刷新重试当前页或详情。更换目标、返回和销毁视图会取消失效请求，过期回包不能更新视图。

## 从干净检出构建

需要包含 `inputs.lock` 中宿主提交的 Git 历史、原生 Go（验证版本 1.27.4）、Python 3.9+、Bash、Git 和 Zig。Windows 使用 Git Bash，macOS 需要 Xcode 命令行工具和 cgo。完整 macOS 测试另需 `jsonschema`、`unzip`。`tests/go.mod` 和 `tests/go.sum` 固定 Viva fork `44f3d49d5dcd` 和加载依赖。首次构建可能下载 Go 模块。

在模块目录用 `bash scripts/build/plugin.sh package` 构建本机包；`bash scripts/build/ci.sh` 同时检查格式、执行单测、加载动态库、用真实 Git 和离线仓库验证包内后端。Windows 设置 `PYTHON=python`。工作流 `native-modules.yml` 按同仓清单在六种原生 runner 上运行并上传签名前 ZIP。

以下 macOS 完整测试在桌面仓库根目录执行。第一条命令用桌面工具链准备测试所需的干净 Core 和静态库；只构建插件时可跳过。已有匹配缓存无需重建。

```sh
LITHE_CORE_PIN=1 ./scripts/desktop/desktop-go.sh build
cd module/github
make check
```

需要自行安装 Zig，版本不低于 `inputs.lock` 中的 `zig_min`（当前 0.17.1）。脚本默认使用 `PATH` 上的 `zig`，也可设置 `ZIG` 为可执行文件路径。脚本按 `inputs.lock` 校验宿主 ABI 头和 Viva 头，不在运行时下载工具链。`.zig-cache/` 和 `.artifacts/` 为模块私有输出。

- 宿主默认 `../..`，可用 `LITHE_HOST_DIR` 指定。打包所用的加载器和头文件取自 `inputs.lock` 的 `host_rev`，浅克隆须先补齐该对象。macOS 的 `make test` 和 `make check` 会另外从本地宿主读取 `nativeplugin.go`、`loader.go` 和 `loader_darwin.go`，逐一核对锁定的摘要，确保桌面标题回调、加载器与快照目录接口配套。
- Core 固定为 `0d85dd7facb1529089d9dc03774c60c5e4887971`。可在桌面构建和模块测试前导出 `LITHE_CORE_RUST_DIR` 指向该提交的干净外部检出（建议绝对路径）。未指定时，测试依次从桌面仓库的同级 `Lithe-core-rust` 和桌面管理的 `.artifacts/desktop/lithe-core-rust/source` 查找该提交的清单 Schema。
- `LITHE_CORE_BUILD` 可指向已生成的 Core 目录，默认使用桌面 `.artifacts/desktop/lithe-core/aarch64-apple-darwin/debug`。需要 `identity.txt`、`include/`、`lib/` 和 `native-static-libs.txt`；检查拒绝修订不符或非干净的缓存。

## 构建目标与测试边界

- `make frontend` 链接并加载动态库。`make package` 生成本机 ReleaseSafe 动态库与后端（Mach-O、ELF 或 PE），按最终库字节填写摘要，并校验 ZIP 文件集合、内容、动态库摘要和后端执行位。两者均不需要 Core。`dist/package` 会被替换。
- `make test` 检查前端格式、清单 Schema、Core 清单校验和安装审查，挂载真实动态库，以可控回调运行 Viva 无头交互测试和 Go race 检测。截图保存在 `.artifacts/screenshots/`（360×520、2×，中英文明暗各含等待、列表、详情）。
- `make check` 还检查后端格式，使用假 `gh` 测试实际并发后端，再组装并校验包。测试不访问真实 GitHub 账户。
- `make smoke` 另需已生成的 ZIP 和图形登录会话，不属于 `make check`。解包到临时目录，以固定宿主加载器打开 AppKit/Viva 窗口，经 Core `lsp.functionRequest.nativeView: true` 调用包内后端，绘制回包后退出并复核包内容。使用固定仓库和 `tests/window/gh.sh`，不经过完整 IDE 安装、授权或工作区服务。测试超时只用于防止卡死。

| 功能 | macOS arm64 测试覆盖 |
|---|---|
| 清单、权限、缺少原生能力时拒绝 | `tests/validate.py`；不验证发布者签名或安装卸载 |
| 仓库切换、本页筛选与返回 | `tests/panel_test.go` 的 `TestRepositoryAndFilter`；不验证真实项目自动识别 |
| PR、议题、通知、检查、翻页、PR 检查与错误提示 | `TestNavigation`；不验证真实数据和账户权限 |
| 列表与详情加载、取消、重试、明暗主题和中英文 | `TestPanelCancelRetry`；不覆盖剪贴板和长正文手动操作 |
| 并发、慢请求、队列、关闭和取消隔离 | `backend/test_async.py`；上游使用可控替身 |
| 原生窗口、Core、实际后端和包内容不变 | `tests/window/main.go`、`tests/archive.py`；独立冒烟测试，不是发布客户端验收 |

宿主观察 `nativeView/open`，后端的 `github.list` / `github.detail` 高频成功不发 INFO，取消不报错，失败走 `lithe/log` → `plugins/dev.lithe.github/host`。没有独立日志文件或降级/恢复路径。尚未在完整 IDE 日志窗口逐条验收，也未完成全部协议 fixture、跨平台及发布签名验证。
