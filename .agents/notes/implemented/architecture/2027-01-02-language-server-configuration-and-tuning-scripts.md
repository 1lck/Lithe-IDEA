# Agent 笔记：按语言配置语言服务器，用插件和用户脚本调优

状态：已实现

## 先说结论

每种语言在每个范围都有独立配置文件。一个工作区内同一种语言选用一个语言服务器，提供候选的多个插件可以同时启用。语言服务器协议（LSP）以外的运行、测试和调试功能继续由插件提供。

## 问题

过去切换语言服务器会停用整个插件，连带失去与服务器无关的功能。用户也需要在同一项目里共享团队约定，保留各自的本机路径，并根据开发环境动态生成选项。

## 决策

### 正确做法

- Rust Core 的 `lsp.serverConfiguration.*` 负责校验、选择、合并、编辑和规划调优脚本。桌面端提供候选、读取文件、启动进程和呈现结果。插件管理其配套服务器的安装和专属适配。
- 全局文件是用户配置目录下的 `lsp/<语言 ID>.json`。项目共享文件是 `.lithe/lsp/<语言 ID>.json`，仅本机的文件是 `.lithe/lsp/<语言 ID>.local.json`。后两层依次覆盖前一层。保存本机文件时将 `/lsp/*.local.json` 写入 `.lithe/.gitignore`。对象按字段合并，数组整体替换，替换命令时清除继承的参数。
- 每份文件用 `server` 选择候选，用 `servers` 保存各候选的参数。插件键形如 `<插件 ID>:<服务器 ID>`，自定义键需要提供命令。缺少首选项时回退到可用候选。启用同语言插件可改变全局选择，保留用户明确选择的自定义命令。此规则替代了 2026-11-14 的同语言插件互斥决策。
- 默认列出 C、C++、Go、Java、JavaScript、Python、Rust 和 TypeScript。受信任项目中匹配文件的语言置顶。已安装插件和已有配置涉及的语言也列出，其他已知语言按名称、语言 ID 或服务器名称搜索添加。
- 独立发行版来自 Lithe-store 的独立语言服务器目录。桌面端固定目录提交和 SHA-256，按平台显示可用版本。每版的上游地址、摘要、可执行文件、参数和图标由目录声明。仅当插件版本与目录记录一致时才展示该包对应的服务器版本。
- 维护者用 Store 内的 Go 工具按已审核的平台和文件名从发布页、官网或包注册表刷新版本。桌面端按目录顺序选择最新稳定版，支持指定版本。声明工具链探测时优先匹配工具链版本，找不到兼容版本时提示手选。选择结果在安装时固定。
- 包管理器按目录声明的参数数组在用户目录安装已验证的主包，安装过程可解析其他依赖。完成后才发布可复用标记。工具链提供的程序在本机查找。项目文件不能提供安装步骤或探测命令。
- 用户确认后复用受管运行时的校验、解压与缓存。安装完成后将版本和可执行路径加入该语言的全局或本机草稿，用户应用后才启用。项目共享设置中发起的安装使用项目本机文件，避免提交机器路径。切换版本保留原有配置和调优脚本。
- 缺少语言支持时从社区市场展示当前平台可用且经过审核的语言支持包。市场版本要求须包含语言服务器能力，标签和名称只用于推荐。用户确认后通过现有市场流程下载，安装后以清单为准。缺少服务器命令时复用插件声明的安装器，成功后重试打开的相关文档。用户自定义命令由用户管理。
- 设置页左侧选语言，右侧表单和 JSON 共用一份草稿。保存前校验文件，按磁盘快照检测冲突，先写脚本再写引用它的配置。部分写入失败时保留剩余草稿。应用和重新读取按生效的服务器、选项和脚本内容决定重启。
- 仅信任项目才读取项目配置、运行自定义命令或脚本。脚本由 `script.path` 显式指定，位于配置目录的 `scripts/` 下，项目共享和本机文件共用该目录。解释器由 `script.command` 或脚本首行 `#!` 给出。宿主在启动前传入 JSON，字段含 `language`、`server`、`platform`、`workspace`、`configuration`。脚本向标准输出写 JSON 覆盖启动设置，10 秒超时、输出超限、非零退出或解析失败时沿用原计划并提示用户。
- AI 按钮通过已启用的 Agent 提供者开启对话。先等待会话就绪，再显示对话。提示词请 Agent 结合当前项目与记忆提出建议，征得用户同意后修改文件，通过重新读取加载磁盘变更。

### 不要这样做

不要根据脚本扩展名猜解释器，不要扫描并运行项目里的脚本。需要插件专属服务器的构建和调试请求应检查提供者，避免发给当前的其他服务器。

## 考虑过的备选方案

### 在宿主内置每种服务器的适配

这会让宿主与具体工具和版本绑定。插件已有启动计划和运行环境管理能力，可以按需适配。

### 在设置里嵌入固定的脚本引擎

需要维护新运行时。标准输入输出协议允许用户沿用 PowerShell、Shell、Python、JavaScript 或 TypeScript 的执行工具。

## 后果

- 受信任的仓库更新调优脚本后，下次启动就会执行新内容。自定义服务器与解释器必须通过 PATH 或项目目录外的绝对路径解析。
- 用户可以只改一门语言的配置。某个范围的无效文件有独立错误提示，其他有效配置仍可参与选择。
- 需要插件私有协议的功能在选择其他服务器后可能不可用。多服务器并行、常驻诊断或补全处理脚本属于后续独立设计。

## 验证

- 在配套的 Core 检出运行 `cargo test --manifest-path rust/Cargo.toml -p lithe-core --lib -- lsp_policy installed_lifecycle`，核对 `server_configuration_matches_shared_fixture` 和 `shared_plugin_lifecycle_fixture_plans_every_action`。
- 在桌面仓库用 `scripts/desktop/desktop-go.sh test -tags dev -run 'LanguageServer|ServerScript|CustomServer|SavingServerDocuments|SharedLanguages|OpenAgentConversation' ./internal/settingswindow ./internal/pluginservice ./internal/workbench` 验证选择、单文件编辑、应用、冲突、失败回退与打开对话。选择第二个插件时原插件应继续启用。切换语言后编辑器应展示对应的文件。

## 适用范围

Viva 桌面端的 `desktop/internal/settingswindow/language_servers_state.go`、`desktop/internal/settingswindow/language_servers_view.go`、`desktop/internal/workbench/settings_language_servers.go`、`desktop/internal/workbench/language_server_selection.go`、`desktop/internal/pluginservice/server_configuration.go` 和 `module/agent-manager/agent_run.go`。Core 规则见 `rust/crates/lsp-policy/src/server_configuration.rs` 和 `rust/crates/plugin-lifecycle/src/lib.rs`。
