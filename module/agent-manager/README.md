# Lithe Agent Manager · dev.lithe.agent-manager

Lithe 的 AI 模块，一个普通的插件后端进程。Lithe 提供窗口、插件间通道和设置，不知道 Agent 是什么；和 Agent 有关的界面与逻辑都在这里。整体方案见[设计稿](../../.agents/notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md)。

从内置 AI 升级时，模块在首次启动时只读导入旧宿主的数据，之后独立使用自己的配置。

## 现在能做什么

- 从命令面板或菜单的 “AI Management (Lithe Agent Manager)” 打开 AI 管理窗口。
- 从右侧工具窗口条或命令面板的 “Agents (Lithe Agent Manager)” 打开对话窗口，新建对话、发消息、回答权限请求、停止和续接。关掉工具窗口后对话继续，关闭工作区时对话和 CLI 一起结束。
- 新对话默认在编辑器标签里打开；想默认放在侧栏，在设置里把“新对话打开位置”改成侧栏。点击对话窗口的“在编辑器中打开”可把不同对话放进多个标签，关闭标签会把对话送回侧栏，不会结束会话。对话跟随 Lithe 的主题和编辑器等宽字体。
- 读取 Agent 插件提供的会话、用量和配置。安装模块和 Agent 插件后默认即可读取，升级用户也一样。Agent 插件要按[接入协议](protocol/README.md)适配，目前只有 Codex 的适配分支。
- 导出 [`agent.run.*`](protocol/agent-run.md)（v1），其他插件可以请 Agent 在一个普通会话里完成一件事并取得回复，不限时长。GitHub 模块的 AI 评审用的就是它。
- 导出通用文本生成函数 `ai.generate`（v1），并通过提交面板扩展提供提交说明生成（`commit.generate`）。
- 在“设置 › 插件 › Lithe Agent Manager › 设置”调整新对话的打开位置和默认权限（自动、跳过确认，或沿用 Agent 自己的配置）、会话提醒、闲置多久后关闭进程、是否检查 Agent CLI 更新、MCP 会话搜索和供应商密钥的存储位置。更改立即生效，不等设置窗口的“好”。
- 自带 MCP 会话搜索，默认关闭。在设置页打开后，运行中的模块会在 `${stateDir}/mcp-sessions.json` 暴露受令牌保护的本机回环端点，外部 MCP 客户端可直接通过 `agent-manager -mcp -state <stateDir>` 以 stdio 方式调用 `lithe_sessions_search` 和 `lithe_sessions_read`。
- 支持插件自管 CLI（可选子协议 v1）。在可信本地工作区点击对话窗口的 `CLI · 名称` 查询版本，明确确认后才向支持更新的插件请求更新。旧适配继续由模块启动。

对话窗口里还有几处要等 Lithe 补上通用能力，见[还缺的通用能力](../../.agents/notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md#还缺的通用能力)。

## 结构

| 位置 | 内容 |
| --- | --- |
| `main.go`、`module.go` | 进程入口、模块状态 |
| `window.go`、`chatwindow.go` | AI 管理窗口、对话窗口 |
| `workspaces.go` | 每个打开的工作区一份对话状态 |
| `host.go` | 用插件 API 实现对话需要的编辑器能力，例如打开文件、开终端、显示通知 |
| `settings.go`、`settings_view.go` | 模块自己的设置和设置页 |
| `plugins.go` | 找出已启用的 Agent 插件，读取它们的声明和图标，管理到插件的通道 |
| `agent_run.go` | 供其他插件调用的 `agent.run.*` |
| `internal/aiwindow/`、`internal/agentchat/` | AI 管理窗口、对话窗口的界面 |
| `internal/agents/` | 界面使用的命令客户端和数据类型，以及输入框里 `@`、`/`、`$` 的解析。命令由下面几个包回答 |
| `internal/adapter/` | 已连接的 Agent 插件：校验并保存插件的声明（`declaration.go`），以及怎样在插件间通道上调用它们 |
| `internal/live/` | 运行中的对话：启动和结束 CLI、排队和追加输入、权限和提问、附件、闲置检测，把事件和会话记录整理成界面显示的行 |
| `internal/library/` | 资源库（MCP 服务器、Hook、指令、技能、子代理、命令、规则、环境变量）、供应商、模型和方案：保存用户的条目，请 Agent 插件把它们写进各 CLI 的配置，改动前备份，失败时还原 |
| `internal/mcpcheck/` | 连接一个 MCP 服务器并列出它的工具，支持 stdio、streamable HTTP 和 SSE |
| `internal/processes/` | 读取进程列表，找出并结束 CLI 启动的 MCP 服务器进程 |
| `internal/versions/` | 决定何时请插件查询 CLI 的最新版本，校验并保存答案，与已安装版本比较 |
| `internal/records/` | 会话记录和用量：经 Agent 插件读取和转换会话文件，回答列表、搜索、分页、导出和统计，保存用户设的价格、提醒、币种和归档标记 |
| `internal/sessions/` | `internal/records/` 用的 SQLite 缓存（纯 Go 的 `modernc.org/sqlite`）、增量读取、全文索引、计价和统计 |
| `internal/ai/` | 读取 Codex 和 Claude 的配置、生成文本和提交说明、检测供应商 |
| `protocol/` | Agent 接入协议，以及供其他插件调用的函数 |

- `go.work` 加入了 `desktop/`，模块直接使用这个检出里桌面端的图标、文案、主题等公共包和 Viva 版本。桌面端改动这些包时，Desktop CI（`scripts/desktop/check.sh`）会同时检查 `internal/` 下的包。
- 模块自己的代码全部用 Go 写，可以经 Core 的 C ABI（`desktop/internal/core`）使用 Core 已有的能力，例如按名称搜索文件。Core 只在模块最外层调用；`internal/` 下的包（测试除外）通过接口拿到结果，错误和操作来源用 `coreapi`。
- 模块和桌面端链接同一份 Core 静态库，不使用其中的 AI 代码。改写经过见[设计稿](../../.agents/notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md)第 2 节。
- 窗口都关了、也没有正在使用的对话时，模块释放全部通道，Lithe 可以停掉没人用的 Agent 插件。

## 构建和测试

需要 Go、Python 3 和编译 Core 用的 Rust 工具链。打包脚本支持 macOS 和 Linux 的 arm64、amd64，以及 Windows amd64。两条模块 CI 共用[Linux 交叉编译](../README.md#linux-交叉编译)，原生验证走 `scripts/build/ci.sh`。CI 为 Linux 目标使用 glibc 2.28 基线，本地原生包使用本机的 glibc。

```sh
make package   # 生成 dist/package 和 ZIP
make test      # 测试
make check     # 再加静态检查
```

- 默认使用桌面端固定的 Core 版本；`LITHE_CORE_RUST_DIR` 可以指定另一个 Core 检出。
- 多个包共用的测试示例在 `testdata/`，只有一个包使用的放在该包的 `testdata/`。
- 单独运行 Go 命令用 `scripts/go.sh`，例如 `scripts/go.sh test -run TestTheWindow ./...`。

## 试用

在仓库根目录执行 `make run` 会连同其他模块一起打包注入，只要这一个时用 `make run plugin=agent-manager`。这样启动用的是你平时的 Lithe 数据，首次启动会按下文“数据”一节导入旧配置。想用独立数据试用：

```sh
make package
scripts/try.sh <Agent 插件的包目录>... -- <项目目录>
```

`try.sh` 编译并启动这个检出里的 Lithe，装上模块和列出的插件包。它使用单独的主目录 `.artifacts/try/home`，不读也不改你正在用的 Lithe 和各 Agent 的真实文件。删掉这个目录就能重新开始。

## 数据

供应商、资源库和会话索引在 `${stateDir}`。设置在同一目录的 `agent-settings.json`，由模块自己读写而不用 Lithe 的声明式设置：初始值来自旧版导入，只有模块读得到。文件模式的密钥只存入仅用户可读写的 `provider-keys.json`。旧宿主选择系统钥匙串时仍使用原服务，不把密钥导出到文件。

从内置 AI（API-45）升级到模块 0.1 时，只有默认安装目录会导入旧数据（#3524）。保留模块已有的供应商、账号密钥、逐 Agent 模型设置和 `agent-settings.json`；不从 CLI、会话正文或缓存导入。安装模块和 Agent 插件后即可读取该 Agent 的本机会话记录，旧设置里没有打开过“读取会话文件”的插件也一样；旧设置里没有打开的 MCP 会话搜索仍为关闭。迁移失败不写完成标记，修复文件或权限后重新启动即可重试；成功后用户删除的配置和密钥不会在下次启动时恢复。原文件不改动，卸载模块会删除模块状态而非宿主原件。

## 已知问题

- 自管模式限原生会话；每个会话仍需一个模块租约进程。真实 CLI 的安装、升级实现和异常恢复由各插件负责，样例不修改机器上的安装。
