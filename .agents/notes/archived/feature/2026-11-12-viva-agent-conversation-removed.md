# Agent 笔记：Viva 桌面端不做 Agent 对话，只保留 AI 生成

状态：已实现
归档日期：2026-12-12

## 先说结论

2026-11-25 用户决定重新做 Agent：只调用用户自己安装、登录好的官方 CLI，能用 CLI 原生协议就用原生，不行才用 ACP，本地会话的调用记录、统计和搜索放在 Core。设计见 [Agent 原生调用官方 CLI，本地会话记录与搜索放在 Core](../../proposed/architecture/2026-11-25-agent-native-cli-and-local-session-records.md)。此后，桌面端已恢复原生会话与 AI 管理。当时的约束见[轮次交互](../../implemented/architecture/2026-11-30-agent-turn-interaction-and-delivery.md)、[AI 管理窗口](../../implemented/feature/2026-11-28-ai-management-window.md)和[会话能力记录](https://github.com/1lck/Lithe-IDEA/blob/25bf52411ff3fd3a3628bf4ccf3978d2d83449b3/shared/platform-feature-matrix/features/agent-native-sessions.json)。现行入口见 [Agent Manager 模块](../../../../module/agent-manager/README.md)。本文保留当时删除旧实现的原因。

2026-11-12 用户决定 Viva 桌面端不做 Agent 对话。#1799 删除了助手工具窗口、会话与历史、Agent 安装与管理、自定义 Agent，以及 Agents、指令、技能、Hooks、MCP 配置五个设置页；理由写在 `docs/viva-migration.md` 的“放弃：Agent 对话”。

第二轮清理把当时只标为“放弃”的记录也删掉了：功能矩阵里对应的 36 个条目、`shared/i18n/` 里全部 593 条含 `agent` 的词条，以及旧客户端 Agent 对话的 15 篇 Note。原因是旧 SwiftUI 与 Tauri 客户端目录已经在本分支整体删除，那些词条、能力和笔记不再有任何消费者；留在 `implemented/` 和矩阵里会让后来的人以为功能仍存在。

保留 AI 提交信息生成、编辑器行内 AI 编辑和创建 PR 时的 AI 描述。三者共用的 Codex/Claude provider 发现只调用 Core 的 `ai.configuration.sources` 和 `ai.configuration.parse`，不再经过 Agent 状态。2026-11-14 起，provider 发现、Core AI 命令的封装、HTTP 请求和三条生成流程都放在独立的 Go 包 `desktop/internal/ai`，与 Core 的 `lithe-ai` crate 对应，以后由用户团队单独维护；`desktop/internal/core` 不再含 AI 代码，`desktop/internal/workbench` 只保留界面状态和本地化的错误文案。设置窗口的 AI 分组只剩“生成”和“IDE 连接”两页。

Rust Core 的 Agent 宿主（`lithe-agent-host` 和 C ABI 里的 Agent 入口）以及 `shared/fixtures/agent/`、`shared/contracts/agent-turn-policy.json` 保持不变：它们属于 Core 的兼容面，删除要单独的 Core PR 并提升 `PINNED_CORE_REVISION`。桌面端不再调用它们。

后续清理又删掉了 Core 侧全部 Agent 代码（Lithe-core-rust#18）。`shared/fixtures/mcp` 与 `shared/contracts/mcp-registry-page.json` 随后随 MCP 管理整块删除一起移除（Lithe-core-rust#19），历史决策见 `.agents/notes/archived/feature/2026-10-17-mcp-server-library.md`。

本仓库剩下的 `shared/fixtures/agent/` 与 `shared/contracts/agent-turn-policy.json` 已没有读者，在 #1853 删除整个 `shared/contracts`、`shared/fixtures` 副本时一并删除，原因见 [应用契约与 fixture 只在 Rust Core](../../implemented/architecture/2026-11-14-core-app-contracts-single-source.md)。

## 问题

Agent 对话是迁移中剩余最大的一块：旧客户端的历史、订阅登录、附件、工具卡片、计划、用量和 MCP 管理都还没迁，Viva 又没有 WebView，回复只能用简化的 Markdown 视图。半成品面板会让用户以为功能可用，还要维护 ACP 适配器子进程的启动、退出清理和凭据传递。

同时，AI 提交信息和行内编辑依赖原来写在 Agent 代码里的 provider 发现（`agent_provider.go`）和 Agent 设置页里的“生成”选项。删 Agent 时如果连带删掉这些，两个日常在用的功能会失效；如果只删入口、留下代码，又会留下一套没有调用方的会话、权限和历史逻辑。

## 决策

- **删除范围。** 桌面端删除 `desktop/internal/workbench/agent*.go`、`settings_mcp.go`、`desktop/internal/core/agent*.go`、`mcp.go`、`desktop/internal/agentbrand/`、`desktop/internal/mcpconfig/`、`desktop/internal/settingswindow/` 里的 Agent/MCP/技能/Hooks 页面，以及 `desktop/internal/i18n/` 中只给这些界面用的消息。快捷键表删除“新建 Agent 对话”和 Agent 分组。工具窗口布局里原来放助手的位置不再有占位。
- **保留的 provider 发现只走 Core 的配置解析。** `ai.Discover` 先向 Core 要该来源的本机配置文件，再把文件文本交给 Core 解析；Go 只按 Core 返回的凭据定位器读取同一份 JSON 文本或进程环境。Key 只在内存里，不写设置、日志或错误信息。Codex `config.toml` 的内联 `experimental_bearer_token` 需要 TOML 路径解析，仍报“不支持”，不为这一条路径在 Go 里再写一份配置解析器。
- **生成选项归 AI 分组的“生成”页。** 原 Agent 设置里的生成来源、输出语言和自定义指令移到 `pageAIGeneration`（`desktop/internal/settingswindow/ai_generation*.go`）；设置文件里的 `aiGeneration` 字段不变，已保存的选择继续生效。设置文件中原有的 `agentContextLimits`、`customAgents` 等 Agent 字段读取时忽略。AI 分组在 `desktop/internal/settingswindow/model.go` 的 `parents` 表里只声明“生成”和“IDE 连接”；以后新增 AI 页面仍只加进这个分组。
- **文案最终全删。** 第一轮只删掉被桌面端 Agent 界面用到的 474 条词条，剩下的 490 条因为与旧客户端共享，只去掉 `desktop` 平台并留给“旧客户端历史代码和其他平台”。旧客户端目录随后在本分支整体删除，这条理由不再成立，第二轮把两批合成一回：`shared/i18n/` 里 593 条含 `agent` 的词条全部删除。`native.sSHAgent` 与 `native.automaticTriesYourSSHAgentAndKeysFirst…` 属于 SSH agent，不是 Agent 对话，保留。
- **唯一还在用的文案改用通用词条。** `agent.state.cancel` 一直被 Git 提交、分支、日志窗口和设置窗口当作通用的“取消”按钮文案使用，第二轮把它换成 `ui.cancel`，并给 `ui.cancel` 补上 `desktop` 平台；此后桌面端没有任何 `agent.*` 词条引用。
- **能力记录直接删除，不做 `missing` 占位。** 38 项放弃能力的清单保留在 `docs/viva-migration.md`，功能矩阵只描述当前产品能力，因此 `shared/platform-feature-matrix/features/agent-*.json` 的 36 个条目删除。矩阵从 255 条降到 219 条。
- **旧 Note 进 `archived/`。** 15 篇描述旧客户端 Agent 对话实现的 Note 从 `implemented/` 移到 `archived/`，同一批修好指向它们的链接。`implemented/` 是默认要读的目录，不能在那里继续陈列已经不存在的实现。
- **Core 不在这次删除。** Core 的 Agent 代码跟插件、Git 等宿主在同一个仓库，删除需要单独的 Core PR 并提升 `PINNED_CORE_REVISION`；桌面端先停止调用，Core 去留由用户决定。

## 考虑过的备选方案

- **只隐藏助手入口，保留代码**：没有调用方的会话、权限、历史和进程清理代码仍要随 Viva、Core 升级维护，测试也要继续跑，收益为零。
- **连 AI 提交信息和行内编辑一起删**：用户明确要保留这两个功能，它们只需要 provider 发现，不需要 ACP 会话。
- **同一个 PR 删除 Core 的 Agent 宿主**：Core 变更要单独评审和固定 commit，且用户还没决定 Core 是否保留给以后的插件化 Agent；先删桌面端不影响 Core 的去留。
- **矩阵条目保留为 `missing` 占位**：占位会让矩阵长期停着 36 项永不实现的能力，读者要自己去对照迁移文档才知道是放弃还是没做；放弃理由留在 `docs/viva-migration.md` 一处就够。
- **只删 `desktop` 平台、保留 `native`/`windows` 平台的 490 条词条**：这两个平台的客户端已经不在仓库里，留下的是没有任何代码能加载的死词条，只会让词条审计误以为还有别的消费者。

## 后果

- Viva 没有 Agent 对话；需要对话的用户直接使用 Codex/Claude 的命令行或其他客户端。
- 之前装在 `Application Support/Lithe Desktop/agents` 的 ACP 适配器不再被读取，Lithe 也不主动删除它，用户可以手动清理。
- 进程信号测试 `TestCoreChildProcessesKeepGoSignalStack` 原来靠启动 Agent 子进程验证，现在改为多轮 Go 与 Core 的 `git status` 子进程，覆盖的仍是 Core 子进程不破坏 Go 的 `SA_ONSTACK` 信号处理。
- Core 静态库仍包含 Agent 代码，桌面端二进制体积要等 Core 删除后才会下降。
- 旧客户端 Agent 对话的 15 篇 Note 只在 `archived/` 里可查，默认检索看不到；需要历史细节时按该目录查找。

## 验证

- `scripts/desktop/desktop-go.sh build ./...`、`scripts/desktop/desktop-go.sh vet ./internal/... ./cmd/...`：删除后桌面端编译、静态检查通过（在 `desktop/` 下运行）。
- `scripts/desktop/desktop-go.sh test ./internal/ai/ ./internal/workbench/ ./internal/settingswindow/ ./internal/core/ ./internal/shortcuts/ ./internal/i18n/ -count=1`：provider 发现用真实 Core 解析写入的配置文件、凭据定位器、AI 生成选项页、设置侧栏分组与搜索、工具窗口拖放和信号处理回归。
- `node scripts/i18n/generate-i18n.mjs --check`、`node scripts/i18n/verify-app-language-localization.mjs`、`node --test --test-timeout=60000 scripts/i18n/test-i18n.mjs`：删到 11 067 条词条后生成结果一致、中英覆盖完整、界面文案仍全部走 i18n。
- `scripts/platform-feature-matrix/verify-platform-feature-matrix.sh`：删除 36 个条目后 219 条能力校验通过。
- `scripts/platform-feature-matrix/verify-platform-feature-matrix-change.sh <PR head> <改动后快照>`：能力记录确有实质变更，门禁不要求 `matrix-exempt`。
- `scripts/agent-notes/verify-agent-notes.sh`：归档 15 篇 Note 并修正入链后，链接与适用范围有效。

## 适用范围

- `desktop/internal/ai/`
- `desktop/internal/workbench/ai_generation.go`
- `desktop/internal/settingswindow/ai_generation.go`
- `desktop/internal/settingswindow/ai_generation_view.go`
- `desktop/internal/settingswindow/model.go`
- `desktop/internal/core/signal_guard_darwin_test.go`
- `desktop/internal/i18n/`
- `shared/i18n/messages.json`
- `shared/i18n/locales/`
- `shared/platform-feature-matrix/features/`
- `.agents/notes/archived/`
- `docs/viva-migration.md`
- `https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/fixtures/ai/cli-configuration-v1.json`
- [删除前的桌面端 Agent 实现（历史版本）](https://github.com/1lck/Lithe-IDEA/tree/e2737bf7b48285a59191943d8af926ab5aa4df4a/desktop/internal/workbench)
