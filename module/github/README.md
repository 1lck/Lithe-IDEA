# GitHub 原生工具窗口（官方开发模块）

`module/github` 是 IDE 随包提供的官方内置模块，以插件形式独立构建和测试。`dev.lithe.github` 0.1.2 使用 API 0（`ui`、`nativeUI`、`backend`）。Zig 前端通过 Viva C ABI 和 `lithe_native_bind_v2` 绘制，不使用 WebView。`ui.contribute` 提供右侧工具窗口和命令面板入口，`backend.launch` 启动随包 Zig 后端，`workspace.metadata` 用于识别当前仓库。

**构建产物不能直接用于生产安装。** `dist/package` 和 `dist/dev.lithe.github-0.1.2-<platform>-<arch>.zip` 是签名前的开发产物。清单要求 `publisherPackage`，链接器的 ad hoc 签名不能替代发布者签名。生产分发须完成发布者签名、宿主验证和权限审批。原生库可按宿主策略在进程内或独立进程运行，独立进程不是沙箱；请用下述测试验证未签名包，不要绕过宿主校验。

## PR 与 Issue 列表配色

侧栏“⋯ 更多操作”→ 状态配色，可按状态输入 #RRGGBB、预览图标、显式保存或恢复原色。11 个状态独立保存，标签文字与底色按主题和选色混合，避免深底黑字或浅底白字。使用 Viva 主题快照，不在绘制线程读文件。颜色和跟踪仓库均位于插件状态目录，不修改桌面全局设置。并发改动同一配色时拒绝覆盖，刷新后再编辑。

[frontend/status-colors.json](frontend/status-colors.json) 是构建默认值。执行 `python3 scripts/build/status_colors.py` 校验键、状态及色值；默认浅色沿用设定的三通道样式。`make check` 输出 `*-mixed.png` 与 `*-palette*.png` 供检查。

开放列表按更新时间混排。`reviewRequested` 和 `reReviewRequested` 仅指当前账号的直接评审请求；只请求了他人且自己没有评审记录的 PR 显示 `ready`（就绪），不代表已满足合并条件。已授权工作区缺少 GitHub origin 时的个人搜索没有完整评审历史，不推断待我评审。

## 支持范围

原生构建目标：macOS 13+ 和 Linux glibc 的 amd64、arm64，以及 Windows amd64。需要支持 v2 和原生请求取消的宿主。界面分两处：右侧工具窗口是侧栏，只用来找和选；阅读和操作都在中央编辑区的阅读页。

支持评论、批准或要求修改、创建 PR（含草稿）、发布分支、检出、合并，以及标记为可审查、转为草稿、关闭和重新打开。检出先只读预览，确认目标分支后复核工作区与 PR 提交，只新建分支，不覆盖已有分支。合并仅接受明确可合并的开放 PR，绑定详情中的提交 SHA，并核对 GitHub 的合并结果。

### 侧栏

- 搜索框接受文字、`#编号` 和 `label:名称`。旁边是排序、筛选条件、视图、来源和刷新。
- 视图是常用筛选的组合：拉取请求、我创建的、待我评审、草稿、议题、全部。默认只列 PR，按“我创建的”和“其他”分组。
- 来源在项目 origin、已添加的仓库和“全部”之间切换，也在这里添加或移除仓库。
- “⋯ 更多操作”里有新建 PR、AI 评审设置、状态配色和 GitHub 账号。

点击一行，或聚焦后按 Enter，在中央编辑区的“拉取请求”标签里打开。之后点别的 PR 或议题仍用这个标签，写了一半的评论按条目保留。没有项目上下文或打开失败时保留列表并提示原因。

### 阅读页

- **摘要**：描述、AI 评审、待审查者、指派、标签和里程碑。议题只有这一部分和评论。
- **动态**：评论、评审、提交和状态变化，按时间排列，可加载更早的内容。
- **代码**：全部改动或某一个提交的改动。可切换并排与统一视图、自动换行、显示空白字符、按目录显示、隐藏测试文件，折叠或展开文件，标记“已查看”，或在编辑器中打开文件。“已查看”保存在 GitHub 上。
- **构件**：GitHub Actions 为最新提交保留的文件，在浏览器中下载。
- **检查**：点标题区的检查结果打开。运行中的检查会自动刷新。

向下滚动时标题区收缩。⇧⌘C 复制链接，⇧⌘K 复制编号（Windows 和 Linux 用 Ctrl）。

“⋯ 更多操作 → 在单独标签页打开”为一个条目单独开标签，标题为 `PR #73 · owner/repo` 或 `Issue #88 · owner/repo`，仓库名按小写规范化，标题相同时复用。这需要桌面端支持标签标题回调 `lithe_native_editor_title`。标题只用于显示和区分标签，工作区仍由宿主绑定；检出时后端复核实际 origin。

### 独立进程模式的差异

宿主让原生界面在独立进程运行时，不提供文字测量和逐字绘制。前端会改用估算的字宽，功能不变，外观有这些差别：代码不是等宽字体，始终自动换行，没有换行开关；评论按钮在页面底部占一行，不浮在右下角。

### AI 评审

侧栏的“AI 评审”按钮进入多选，最多选 20 个 PR；阅读页也有“AI 评审”按钮。阅读页的“⋯ 更多操作”里还有“提问”“解释此 PR”和“在会话中修复问题”，各打开一个带着该 PR 信息的会话。需要安装并启用 Lithe Agent Manager 模块和至少一个 Agent 插件，且工作区在本机并已信任。缺少时界面会说明原因。

- **设置**：选择 Agent、评审提示词和回复格式，以及评审完成后的处理方式。留用默认内容时，以后会跟随新版本的默认值。
- **先由我阅读**（默认）：在阅读页的摘要里阅读和修改，再作为评论、批准或要求修改发送。
- **自动发送到 GitHub**：以当前账号发布，只作为评论，不会批准或要求修改。发送失败或内容过长时保留为待阅读。
- 每个评审都是 Agents 窗口里的完整会话，不限时长，最多同时运行 2 个。Agent 需要授权时，侧栏和阅读页会标出，点“查看会话”回答。状态栏显示进度，也可以在那里停止。
- Agent 在当前打开的工作区运行，不会自动检出 PR。差异过大时只附上一部分，其余文件列出名称，由 Agent 自行读取。
- PR 内容会发送给所选 Agent 使用的模型服务。PR 里可能有他人写的误导指令，提示词已标明那是数据，但不能完全防住；Agent 能做什么取决于你给它的权限。
- 插件保存最近 30 条评审。退出 Lithe 会中断未完成的评审。

### 账号、同步与操作预览

- 打开已授权工作区，进入账号 → 使用 GitHub 登录。复制设备码，仅在 `https://github.com/login/device` 输入，核对 `repo read:user` 权限后决定是否批准。界面可以取消等待；拒绝或过期需重新开始。不依赖 GitHub CLI，不读取旧账号、旧偏好目录或令牌环境变量。只使用宿主提供的插件隔离安全存储及托管 HTTPS；未授予、不可用或缺少上下文时不会自行联网或落盘凭据。
- 本机退出需二次确认并复核用户名，只删除本插件的本机登录，不影响其他客户端。要撤销远端 OAuth 授权，请在 GitHub 的 Settings → Applications 操作。API 返回 401 或凭据缺失时清空旧列表、草稿、预览和已读缓存。网络/权限错误不作为注销；身份复查失败保留界面并暂停写入，刷新账号后重试。
- 后端在账号变化、发现授权失效或保存偏好后，通过 `views.refresh` 权限和 `lithe/host/views/notify` 广播 `account` 或 `preferences`。只传主题，不传账号、凭据或草稿。两个运行模式下，工具窗口和编辑器在下次绘制时重新读取状态。账号变化会清理旧草稿，偏好刷新则等当前编辑结束，避免改写创建目标。首次读取和通知触发的重读不再次广播。
- 同进程窗口保留原有的本地重绘通知，旧宿主不支持上述方法时不能跨进程刷新。没有账号或列表定时轮询。仅对当前页运行中的检查按可见帧时钟约 20 秒刷新；设备授权等待按 GitHub 要求限频。外部撤销在下次 API 请求或手动刷新时发现。
- 创建表单可预览标题、目标、草稿标记和 Markdown 并返回编辑。“比较远端分支”按输入的远端 head、base 查询（base 留空时查默认分支），显示领先/落后、首批提交和文件；点击有补丁的文件可看并排差异。不包含未推送的提交，部分结果有提示。发布先读取 origin 推送地址、当前分支和提交，显示仓库、分支、SHA；确认再校验工作区及上述状态，按已核对 SHA 推送，不强推、不改 upstream。发布和新建 PR 是两个独立操作。是否已发布以本地同名 origin 跟踪引用为提示，不代表实时远端状态。
- 正文、评论和草稿预览由 Viva Markdown 排版，可以选择和复制。`#编号`、`@用户` 和图片显示为链接，代码块和表格带复制按钮。不是完整 GFM：不解释 HTML，不加载远程图片，任务项只读。议题评论每页 10 条，前后翻阅。预览不会发送草稿。

### 模块边界与限制

GitHub 工具窗口和账号设置由模块提供，宿主不再提供内置入口。AI 评审依赖 Lithe Agent Manager 模块，本模块不启动 Agent CLI，也不接触模型密钥。不读取或迁移旧版登录和偏好。仓库仅接受字符串，旧对象格式直接拒绝，读写均不转换或覆盖。Git 检出和发布仍需本地 Git 及其独立配置；插件不会向 Git 注入 OAuth 凭据。

- 宿主边界：固定 Core 契约 `shared/plugins/contract/v1/README.md` 的 credentials、workspace 和 network/request，以及桌面 `hostcredentials.go`、`hostworkflow.go`。即使显式填写仓库也需要有效工作区；本地 Git 仅适用于单目录本地工作区。每次托管请求及响应正文各限 128 KiB，响应头限 16 KiB。大补丁、长讨论或大型 GraphQL 回复仍可能超限，不使用 CLI 或直接 HTTP 规避。
- 五个原生目标已配置 CI。交叉编译不是原生运行；Apple Silicon 以外仍需相应 runner 验收。未验收生产签名安装、真实账号、不同进程之间的一致性。宿主安全存储不提供跨会话原子比较删除，Git 环境和远端状态也可能在检查后变化。

首次使用可填写 `owner/name` 或从当前本地工作区识别 origin。只有在工作区校验通过、Git 未找到 GitHub origin 时，空仓库收件箱才查询与当前用户有关的条目。详情和写入权限见[后端说明](backend/README.md)。取消不会自动重试；已送出的写操作结果可能未知，先刷新再决定是否重试。

## 从干净检出构建

需要包含 `inputs.lock` 中宿主提交的 Git 历史、原生 Go（验证版本 1.27.4）、Python 3.9+、Bash、Git 和 Zig。Windows 使用 Git Bash，macOS 需要 Xcode 命令行工具和 cgo。完整 macOS 测试另需 `jsonschema`、`unzip`。`tests/go.mod` 和 `tests/go.sum` 固定 Viva fork `1738604c467c` 和加载依赖。首次构建可能下载 Go 模块。

在模块目录用 `bash scripts/build/plugin.sh package` 构建本机包；`bash scripts/build/ci.sh` 同时检查格式、执行单测、加载动态库、用真实 Git 和离线仓库验证包内后端。Windows 设置 `PYTHON=python`。工作流 `native-modules.yml` 按同仓清单[交叉编译五个目标](../README.md#linux-交叉编译)，上传发布者签名前的 ZIP。

以下 macOS 完整测试在桌面仓库根目录执行。第一条命令用桌面工具链准备测试所需的干净 Core 和静态库；只构建插件时可跳过。已有匹配缓存无需重建。

```sh
LITHE_CORE_REVISION=4938dd35fc926ebc2534c4b6292bcc0f7af05913 ./scripts/desktop/desktop-go.sh --print-core-stage
cd module/github
make check
```

需要自行安装 Zig，版本不低于 `inputs.lock` 中的 `zig_min`（当前 0.17.1）。脚本默认使用 `PATH` 上的 `zig`，也可设置 `ZIG` 为可执行文件路径。脚本按 `inputs.lock` 校验宿主 ABI 头和 Viva 头，不在运行时下载工具链。`.zig-cache/` 和 `.artifacts/` 为模块私有输出。

- 宿主默认 `../..`，可用 `LITHE_HOST_DIR` 指定。打包所用的加载器和头文件取自 `inputs.lock` 的 `host_rev`，浅克隆须先补齐该对象。macOS 的 `make test` 和 `make check` 使用同一修订的编辑器适配器和辅助进程，避免混用本地宿主文件。
- Core 固定为 `4938dd35fc926ebc2534c4b6292bcc0f7af05913`。可在桌面构建和模块测试前导出 `LITHE_CORE_RUST_DIR` 指向该提交的干净外部检出（建议绝对路径）。未指定时，测试依次从桌面仓库的同级 `Lithe-core-rust` 和桌面管理的 `.artifacts/desktop/lithe-core-rust/source` 查找该提交的清单 Schema。
- `LITHE_CORE_BUILD` 可指向已生成的 Core 目录，默认使用桌面 `.artifacts/desktop/lithe-core/aarch64-apple-darwin/debug`。需要 `identity.txt`、`include/`、`lib/` 和 `native-static-libs.txt`；检查拒绝修订不符或非干净的缓存。

## 构建目标与测试边界

- `make frontend` 链接并加载动态库。`make package` 生成本机 ReleaseSafe 动态库与后端（Mach-O、ELF 或 PE），按最终库字节填写摘要，并校验 ZIP 文件集合、内容、动态库摘要和后端执行位。两者均不需要 Core。`dist/package` 会被替换。
- `make test` 检查前端格式、清单 Schema、Core 清单校验和安装审查，挂载真实动态库，以可控回调运行 Viva 无头交互测试和 Go race 检测。截图保存在 `.artifacts/screenshots/`。
- `make check` 还执行包测试、后端格式和设备流测试、离线宿主与门控 Git 的并发回归，并重新组装校验安装包。测试不访问实际账号。
- `make smoke` 另需已生成的 ZIP 和图形登录会话，不属于 `make check`。解包到临时目录，以固定宿主加载器打开 AppKit/Viva 窗口，经 Core `lsp.functionRequest.nativeView: true` 调用包内后端，绘制回包后退出并复核包内容。使用独立临时 Git 仓库和离线的工作区、凭据、网络服务回包，不经过完整 IDE 安装、授权或工作区服务。测试超时只用于防止卡死。

| 功能 | macOS arm64 测试覆盖 |
|---|---|
| 清单、权限、缺少原生能力时拒绝 | `tests/validate.py`；不验证发布者签名或安装卸载 |
| 登录、取消、重查、退出、偏好格式/冲突、发布复核 | `backend/test_async.py` 的临时状态目录与假宿主、门控 Git；不启动授权 |
| AI 评审的多选、设置、阅读后发送与旧提交提示 | `tests/reviews_test.go`，模拟应答；提示词、排队、停止与自动发送见 `backend/test_async.py`。不运行真实 Agent |
| 阅读页：宽窄布局、标题区收缩、动态、代码、按提交查看、已查看、检查、构件、状态操作、合并和检出 | `tests/page_test.go`，真实动态库、模拟应答；不验证真实 GitHub 写操作 |
| 运行中检查的刷新、账号切换、草稿隔离、状态配色和远端分支比较 | `tests/workflows_test.go`，虚拟时钟、真实动态库、模拟调用 |
| 侧栏：来源、搜索、筛选、排序、视图、翻页、键盘和新建 PR | `tests/panel_test.go`；不验证真实项目自动识别、真实数据和账户权限 |
| 加载、取消、重试、明暗主题和中英文 | `tests/panel_test.go` 的 `TestPanelCancelRetry` |
| 独立进程下的简化绘制 | `plugin.sh` 以独立进程重跑 `TestPageWidths`、`TestCodeFolders` 和 `TestMixedReviewRows`；只验证能画出来且可操作，不比较像素 |
| 并发、慢请求、队列、关闭和取消隔离 | `backend/test_async.py`；上游使用可控替身 |
| 账号切换、撤销授权、修改偏好 | `tests/broadcast_test.go` 把原生视图请求交给包内后端，在两种运行方式下将后端发出的主题转交另一个真实视图。宿主路由、网络、凭据与目标重读应答用离线替身。另测隐藏页合并和子进程重启后的身份重读。 |
| 原生窗口、Core、实际后端和包内容不变 | `tests/window/main.go`、`tests/archive.py`；两种运行方式分别打开窗口，按摘要检查宿主加载的动态库。独立冒烟测试，不是发布客户端验收 |

宿主观察 `nativeView/open`，后端的 `github.list` / `github.detail` 高频成功不发 INFO，取消不报错，失败走 `lithe/log` → `plugins/dev.lithe.github/host`。没有独立日志文件或降级/恢复路径。尚未在完整 IDE 日志窗口逐条验收，也未完成全部协议 fixture、跨平台及发布签名验证。
