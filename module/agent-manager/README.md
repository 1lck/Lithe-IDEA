# Lithe Agent Manager · dev.lithe.agent-manager

Lithe 的 AI 模块，一个普通的插件后端进程。Lithe 提供窗口、插件间通道和设置，不知道 Agent 是什么；和 Agent 有关的界面与逻辑都在这里。整体方案见[设计稿](../../.agents/notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md)。

从内置 AI 升级时，模块在首次启动时只读导入旧宿主的数据，之后独立使用自己的配置。

## 现在能做什么

- 从命令面板或菜单的 “AI Management (Lithe Agent Manager)” 打开 AI 管理窗口。
- 从右侧工具窗口条或命令面板的 “Agents (Lithe Agent Manager)” 打开对话窗口，新建对话、发消息、回答权限请求、停止和续接。关掉工具窗口后对话继续，关闭工作区时对话和 CLI 一起结束。
- 点击对话窗口的“在编辑器中打开”可把不同对话放进多个标签，关闭标签会把对话送回侧栏，不会结束会话。对话跟随 Lithe 的主题和编辑器等宽字体。
- 读取 Agent 插件提供的会话、用量和配置。安装模块和 Agent 插件后默认即可读取，升级用户也一样。Agent 插件要按[接入协议](protocol/README.md)适配，目前只有 Codex 的适配分支。
- 导出通用文本生成函数 `ai.generate`（v1），并通过提交面板扩展提供提交说明生成（`commit.generate`）。
- 在“设置 › 插件 › Lithe Agent Manager › 设置”调整会话提醒、闲置多久后关闭进程、是否检查 Agent CLI 更新、MCP 会话搜索和供应商密钥的存储位置。更改立即生效，不等设置窗口的“好”。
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
| `plugins.go` | 把 Agent 插件的声明转换成 Agent 代码能读的清单 |
| `channels.go`、`bridge.c` | 把 Lithe 的插件间通道交给 Rust 库，供运行中的对话使用 |
| `internal/aiwindow/`、`internal/agentchat/` | AI 管理窗口、对话窗口的界面 |
| `internal/agents/` | 会话、用量、资源库和供应商命令的客户端。会话记录和用量交给 `internal/records/`，CLI 版本检查交给 `internal/versions/`，资源库、供应商和方案交给 `internal/library/`，输入框的 `@`、`/`、`$` 解析在本包，运行中的对话调用 `library/` |
| `internal/adapter/` | 已连接的 Agent 插件：清单里声明了什么，以及怎样调用它们 |
| `internal/library/` | 资源库（MCP 服务器、Hook、指令、技能、子代理、命令、规则、环境变量）、供应商、模型和方案：保存用户的条目，请 Agent 插件把它们写进各 CLI 的配置，改动前备份，失败时还原 |
| `internal/mcpcheck/` | 连接一个 MCP 服务器并列出它的工具，支持 stdio、streamable HTTP 和 SSE |
| `internal/processes/` | 读取进程列表，找出并结束 CLI 启动的 MCP 服务器进程 |
| `internal/versions/` | 决定何时请插件查询 CLI 的最新版本，校验并保存答案，与已安装版本比较 |
| `internal/records/` | 会话记录和用量：经 Agent 插件读取和转换会话文件，回答列表、搜索、分页、导出和统计，保存用户设的价格、提醒、币种和归档标记。全部是 Go |
| `internal/sessions/` | `internal/records/` 用的 SQLite 缓存（纯 Go 的 `modernc.org/sqlite`）、增量读取、全文索引、计价和统计 |
| `internal/ai/` | 读取 Codex 和 Claude 的配置、生成文本和提交说明、检测供应商。全部是 Go，不经过 Rust 库 |
| `library/` | Rust 库：在通道上实现接入协议，引用 Core 里运行中对话的逻辑，它是最后一块还没有改写成 Go 的部分（见[设计稿](../../.agents/notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md)第 2 节） |
| `protocol/` | Agent 接入协议 |

- `go.work` 加入了 `desktop/`，模块直接使用这个检出里桌面端的图标、文案、主题等公共包和 Viva 版本。桌面端改动这些包时，Desktop CI（`scripts/desktop/check.sh`）会同时检查 `internal/` 下的包。
- 模块自己的代码用 Go 写，可以经 Core 的 C ABI（`desktop/internal/core`）使用 Core 已有的能力，例如按名称搜索文件。Core 只在模块最外层调用；`internal/` 下的包（测试除外）通过接口拿到结果，错误和操作来源用 `coreapi`。
- Rust 库的产物也叫 `liblithe_core.a`，它包含 Core，桌面端的 cgo 代码不用改就能链接。
- 窗口都关了、也没有正在使用的对话时，模块释放全部通道，Lithe 可以停掉没人用的 Agent 插件。

## 构建和测试

需要 Go、Rust 和 Python 3。打包脚本支持 macOS 和 Linux 的 arm64、amd64，以及 Windows amd64，只能在对应平台上构建。模块随桌面预装，`native-modules.yml` 和 `official-plugins.yml` 在五个平台上运行 `scripts/build/ci.sh`。CI 上的 Linux 包在 glibc 2.28 容器里编译，与桌面端的最低要求一致；本机构建直接用本机的 glibc，不能用于分发。

```sh
make package   # 生成 dist/package 和 ZIP
make test      # Rust 库和 Go 测试
make check     # 再加格式和静态检查
```

- 默认使用桌面端固定的 Core 版本；`LITHE_CORE_RUST_DIR` 可以指定另一个 Core 检出。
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

- 自管模式限原生会话；固定 Core 仍需每个会话一个模块租约进程。真实 CLI 的安装、升级实现和异常恢复由各插件负责，样例不修改机器上的安装。
