---
name: develop-lithe
description: 在 Lithe 仓库开始实现、重构、修复、评审、调试、测试、构建或文档工作前使用。确定 Rust Core、桌面端和插件的职责，按改动选择领域规则、验证和交付证据。
---

# Lithe 开发规范

本 Skill 是 Lithe 编码与验证规则的唯一真源。设计理由与历史取舍记在 `.agents/notes/`，领域细则在 `references/` 下按需读取。PR 协作与合入条件见[贡献流程](../../../CONTRIBUTING.md)，自审和独立审查方法见 [lithe-code-review](../lithe-code-review/SKILL.md)。

## 用词约定

| 用词 | 含义 |
| --- | --- |
| 必须、不得 | 没有例外。无法满足时停下来告知用户，不得自行放宽。 |
| 默认 | 除非满足写明的例外条件，否则照做；采用例外时在 PR 说明中写明理由。 |
| Core | `Lithe-core-rust` 的 `rust/crates/`（C ABI 入口 `rust/crates/core/`），修订由 `scripts/desktop/build-desktop-core.sh` 固定。 |
| 平台层 | `desktop/` 中的 Viva（Go）呈现、系统适配和桥接。 |
| 原生适配器 | 直接调用 OS API 的桌面适配器，以及 `Lithe-core-rust` 的 `rust/crates/git-host/` 等进程执行 crate。 |
| 共享契约 | `Lithe-core-rust` 的 `rust/contracts/` 与 `rust/fixtures/`（唯一真源，本仓库不存副本；桌面测试经 `contractfixture.CoreFixture` 读取）。 |
| 主线程 | Viva 窗口的 UI 线程及平台原生窗口要求使用的线程。 |

路径除特别说明外均相对于仓库根目录；Markdown 链接相对于本文件。

## 本地定向验证与 Desktop CI

- **全量检查由 [Desktop CI](../../../.github/workflows/desktop-ci.yml) 执行。** 批量启动测试程序可能触发 macOS 验证窗口，打断前台输入。除非用户明确要求在本机跑全量，否则所有 Agent 都不得本地运行 `make check`、`make test`、`scripts/desktop/check.sh`、`desktop-go.sh test ./...`，也不得通过遍历包、拆批或并行任务变相跑全量。
- **本地只验证改动。** 按第十一节选包和用例，保留必要的回归、`-race`、截图、性能与原生验收。CI 失败先读失败步骤和日志，再定向复现；CI 未触发、排队、取消或跳过都不是本地全跑的理由。
- 主 Agent 统一安排验证。子 Agent 默认只修改或检查文件，返回建议命令；委派验证时明确互不重复的范围。合并包、构建标签和测试选项相同的用例，留意截图、计时和基准脚本也会编译。负载未知或资源紧张时串行执行必要的重型任务。
- 超时、取消或断连后，先确认原任务和子进程是否退出，再决定是否重试。出现内存告警、交换空间快速增长、卡顿或输入焦点受扰时，暂停派发，停止本任务的重型进程，保留其他会话和用户进程。未完成的检查标为待验证。

## 一、核心要求

以下八条适用于所有改动，完整规则见括号内章节或参考页：

1. **性能好、内存少**是首要目标。多方案都能实现时，选常驻内存更少、主线程工作更少的方案。（第四节）
2. **可共享的宿主逻辑必须放进 Rust Core。** 通用规则归 Core，工具专属知识归插件，平台层只做原生 I/O 和呈现。（第三节）
3. **修复缺陷不得引入回归。** 先复现、定位根因、写出修复前失败的回归测试，再改代码。（第八节）
4. **难以理解的配置和功能必须用 ⓘ 解释。**（第五节、[设置与交互细则](references/settings-and-ui.md)）
5. **用户可修改的配置不得只显示“自动”**，必须显示为“自动（实际生效值）”。（第五节、[设置与交互细则](references/settings-and-ui.md)）
6. **清理本次造成的无用代码，登记范围外的既有债务**。开发时查重并建 `refactor` Issue，纯审查时只核对和报告，见第九节。
7. **警告、错误和被丢弃的失败必须走统一日志。** 在处理边界记目录事件，例外仅限封闭清单并写 `// log-exempt: <类别>：<原因>`；新增记录回调须在每个生产构造处接上真实实现。（[日志接入](references/logging.md)）
8. **插件内容只在插件仓库，宿主对具体插件零依赖。** 插件的代码、测试、功能矩阵、i18n 和资源说明只归插件仓库。（第三节、[插件架构与零依赖](references/plugin-architecture.md)）

## 二、开始前：按任务读取资料

先读改动位置附近的实现与测试，再按下表按需加载，不预读无关文档：

| 任务 | 必须读取 |
| --- | --- |
| 调整模块归属、依赖方向或架构边界 | `.agents/notes/implemented/architecture/` 中对应模块的 Note |
| 跨平台行为或共享接口 | `Lithe-core-rust` 的 `rust/contracts/application-boundary.md`、`rust-core-api.md` 及对应 `rust/fixtures/` |
| 插件 API、内置工具迁移、插件测试/矩阵/i18n/资源边界 | [插件架构与零依赖](references/plugin-architecture.md) 及 `.agents/notes/implemented/architecture/2026-10-31-plugin-capability-and-domain-boundaries.md` |
| 创建插件或为已有插件新增提供者 | [create-lithe-plugin](../create-lithe-plugin/SKILL.md) |
| 新增或修改语言服务器插件 | [LSP 插件构建与资源归属](../../notes/implemented/architecture/2026-09-30-lsp-plugin-build-and-distribution.md) |
| 界面、控件、Viva 写法或视觉交互 | [building-with-viva](../building-with-viva/SKILL.md) 与 [Viva 界面基线与高频易错点](references/viva-ui.md) |
| 滚动列表、树、表格、日志、长文本或分页列表 | [滚动内容与连续列表](references/scrolling-content.md) |
| 编辑器模块（`desktop/internal/editor/**`、`editorview/**`）或基线 | [编辑器性能基线](references/editor-performance.md) |
| 工作台启动、打开项目、项目树、搜索、控制台、Agent 对话或输入 | [工作台性能基线](references/workbench-performance.md) |
| 升级 Viva、修复 Viva 缺陷或改用 Viva CLI 的脚本 | `.agents/notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md` |
| 分隔条、可调整面板、连续拖动、滚动等高频交互 | `.agents/notes/implemented/architecture/2026-09-13-resizable-ui-performance-boundaries.md` |
| 新增、修改或审查设置项 / 设置页 | [配置来源和冲突保护](../../notes/implemented/architecture/2026-10-25-settings-native-configuration-editing.md)、[设置与交互细则](references/settings-and-ui.md)、[设置页分类](../../notes/implemented/feature/2026-10-15-macos-settings-hierarchy.md) |
| 运行时资源路径、下载或解压 | 第七节与[安装包只读边界](../../notes/implemented/bug-fix/2026-09-25-runtime-bundle-immutability-and-update-delta.md) |
| 宿主用户可见文案 | 第五节与[共享词条维护](../../../shared/i18n/README.md) |
| 修复缺陷 | 本文件第八节及 `.agents/notes/implemented/bug-fix/` 对应模块 Note |
| 日志事件、写入器、诊断采集、界面警告/错误、丢弃错误 | [日志接入](references/logging.md) 与固定 Core 修订的 `rust/logging/README.md` |
| 新增、移动或审查脚本 | [脚本放置与分类](references/scripts.md) |
| 修改 `Lithe-core-rust` 的 Rust 代码、测试或注释 | [Rust Core 规范](references/rust-core.md) 与 Core 根目录 `CONTRIBUTING.md` |
| 创建、修改或审查测试及测试基础设施 | `.agents/skills/write-stable-tests/SKILL.md` |
| 选择检出、建工作树或复制编译缓存 | [检出与编译缓存复用](references/checkout-and-cache.md) |

Agent Note、发布、提 Issue、审查、Windows 虚拟机诊断按 `AGENTS.md` 加载对应 Skill。

## 三、架构与逻辑归属

### 目录归属

| 路径 | 职责 |
| --- | --- |
| `Lithe-core-rust` `rust/crates/core/` 及同级 crate | 共享确定性逻辑：命令、模型、解析、校验、状态规则与 C ABI |
| `Lithe-core-rust` `rust/crates/git-host/` | 原生子进程执行、管道、临时输入、进程树归属与有界清理 |
| `desktop/` | Viva（Go）统一客户端：窗口、工作台呈现、平台适配与 Core C ABI 桥接；macOS/Windows/Linux 系统适配仍须分别验证 |
| 各插件仓库 | 插件源码、工具专属知识、插件包、插件测试、功能矩阵、翻译与构建资源说明 |
| `shared/` | 宿主 `shared/i18n/` 与 `shared/platform-feature-matrix/`（不收录插件内容、不放编译实现） |
| `scripts/`、`.github/` | 仓库脚本（见[脚本放置与分类](references/scripts.md)）与 CI 工作流 |

### 逻辑归属：可共享的逻辑必须放进 Rust Core

按顺序匹配第一行决定归属：

| 逻辑 | 位置 |
| --- | --- |
| 成熟上游工具已提供的事实（符号、源码根、模块归属、classpath、编译状态、调试目标等） | 上游工具；Core 只校验、规范化与编排，不存第二份 |
| 单个工具或运行时专属知识（配置格式解析、版本别名、框架参数、工具专属规则） | 该工具的插件 |
| 只为一个可整体卸载的自带模块服务的逻辑（如 Agent Manager 的会话、供应商和文本生成） | 该模块（`module/<名称>/`），用 Go 编写，不进 Core |
| 必须调用 OS 或 UI 框架 API 的操作（文件系统、进程、终端、监听、凭据、持久化、窗口、渲染、焦点、动画） | 平台层的原生适配器或视图 |
| 其余全部逻辑（解析、校验、规范化、匹配、过滤、排序、分组、去重、默认值/“自动”/优先级、状态机、可用性判断、错误码、限额、树/列表投影、分页与差异计算） | **Core** |

平台层只保留三类逻辑：单平台系统概念（如 macOS 应用菜单、Windows 注册表）、视图自身呈现状态（布局/动画/焦点/悬停/逐帧偏移）、把 Core 错误/诊断码与参数本地化。

- 新功能的可共享逻辑必须先在 Core 实现并补齐契约与 fixture，再接入平台层，不得先写在 Go 平台层“以后迁移”。
- 自带模块尽可能不用 Rust：Rust 库不能交叉编译，编译慢，编译时内存占用高。新模块用 Go；现有的 Rust 部分在改到它时按[模块设计](../../notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md)逐块改写。确需 Rust 时在 PR 写明原因。
- 修改平台层已有的可共享逻辑时必须把改动部分迁入 Core；紧急修复确无法当次迁移时，在 PR 说明理由并建 `refactor` Issue，不得扩大平台层逻辑。

### 分层边界与复用成熟上游

- Viva 视图只做呈现和输入转发，不直接管理平台进程或重复共享规则；`desktop/internal/core/` 只做类型化 C ABI 桥接，不调用 Rust 的错误、操作来源、日志和主题类型在 `desktop/internal/coreapi/`，不执行 Core 命令的包引用后者；后台 I/O 不阻塞主线程。
- 语言智能、项目导入、构建建模、依赖解析、编译、格式化、重构、测试发现、运行调试与 LSP/DAP 优先复用完整成熟上游子系统，不重建其项目状态或依赖图。只有上游缺失、实测不满足需求/性能/内存或受许可限制时才可自研，并在 Agent Note 记录证据与迁移路径；始终验证完整端到端用户流程。

### 插件能力

语言、构建工具、运行时、VCS、调试器等独立工具集成优先走插件与通用扩展点，不得把工具专属逻辑或按名称/封闭枚举的特判塞进 Core 或宿主。完整 8 条规则见[插件架构与零依赖](references/plugin-architecture.md)。

#### API 复用与版本演进

- API-01–45 是可扩展的领域分类，先查 Core `api-catalog.md` 复用已有能力，确有缺口在领域内兼容扩展，不得自编新编号。
- 插件、语言服务器、构建工具的特有需求**不得提升任何系统 API 版本**；能用可选字段兼容表达的公共变化也不升版，且不回退已有高版本。
- 公共插件 API 扩展必须在同一个 Core PR 内同步契约文档、schema、fixture、日志接线、无冲突错误码、协议登记及 **Rust / Go / Node / Java 四语官方 SDK**，详见[插件架构与零依赖](references/plugin-architecture.md)。

### 插件归属与宿主零依赖

插件的代码、测试（含端到端）、功能矩阵、翻译和构建资源说明只放在插件仓库。宿主与 Core 的测试、CI、功能矩阵和 `shared/i18n/` 对具体插件零依赖，通用扩展点只用测试内联合成插件（`dev.lithe.test.<name>`）、Core 契约 fixture（`LITHE_PLUGIN_CONTRACT_DIR`）和市场索引快照验证。完整定义与 8 条规则见[插件架构与零依赖](references/plugin-architecture.md)。

提交前在仓库根目录运行自查，结果必须为空（第三方插件 ID 与插件专属断言仍须人工复核）：

```bash
rg -n -i 'io\.github\.lithe-idea\.|lithe-idea/lithe-plugin-|PLUGIN_(ARCHIVE|MANIFEST|PACKAGE)\b|"plugin-provided"' \
  desktop scripts shared .github docs/ci-builds.md \
  -g '!desktop/internal/core/testdata/marketplace/**'
```

### 共享契约

- 跨进程/跨语言边界用 UTF-8 JSON；标识符用 `/` 分隔工作区相对路径；行号从 1 开始；缺失位置用 `null`；列表和序列化顺序必须确定。
- 异步状态显式区分 `idle` / `loading` / `ready` / `failed`；进程型功能保留 `operationID`、取消、超时和过期结果丢弃。
- 失败返回稳定错误码和面向用户消息（平台细节进 `details`）；新增数值错误码一对一独立分配。
- 新 Core 命令/字段接入平台前先在 Core `rust/fixtures/` 补 fixture 并升 `PINNED_CORE_REVISION`；修改命令名、JSON 字段、错误码、C ABI 或 Core 公开 Rust 类型/签名时同步全部真实消费者（含跨平台与插件）。

## 四、性能与内存

- **取舍与依赖**：优先常驻内存更少、主线程工作更少的方案；选更高消耗方案或引入大型依赖/新运行时前，在 PR 写明理由与实测影响。
- **启动与空闲**：子进程、LSP、插件后端、WebView 首次按需启动，不得启动/打开项目时预启；禁止空闲常驻轮询（优先监听/事件，必须轮询时设最小间隔并在失焦/不可见时暂停）；空闲不得重绘。
- **上限与释放**：缓存、队列、历史、日志与输出缓冲必须有命名上限和淘汰策略；关闭项目/窗口/面板/标签即释放独占子进程、监听、定时器和缓存；JVM 等子进程显式设内存上限。
- **数据与线程**：大数据只由一层持完整副本，跨 C ABI/IPC 只传增量、分页或可见窗口；主线程禁止文件/目录/进程 I/O 及与总量成正比的扫描排序，后台工作必须可取消并丢弃过期结果；高频事件发送端按批合并。
- **热路径与呈现**：逐帧/每次按键的热路径避免不必要堆分配与全量扫描；交给 Viva 的字符串保持不可变（不得 `unsafe` 复用缓冲）；一帧开销只取决于可见视口；滚动内容默认虚拟化（见[滚动内容与连续列表](references/scrolling-content.md)）；拖动/滚动逐帧状态留在视图本地，不发到 `workbench.App` 根状态。
- **性能基线随功能增长**：新增窗口、页面、面板、列表、常用 Core 命令或其他用户会反复触发的路径时，同一 PR 补基准并登记到升级对比和发版对比共用的场景清单；修复性能缺陷时补能测出该缺陷的基准。做法与豁免见[性能基线的覆盖](references/performance-coverage.md)。
- **测量与验证**：无数据不写性能结论，须在同一空闲机对比改动前后。编辑器模块跑 `scripts/desktop/perf/editor-bench.sh`（[编辑器性能基线](references/editor-performance.md)），工作台关键路径跑 `scripts/desktop/perf/workbench-bench.sh`（[工作台性能基线](references/workbench-performance.md)）；不得调高预算、删场景或缩规模；基线测不到的真机/进程/常驻内存项在打包应用上测，做不到则标明未验证。

## 五、界面与交互

### 共享控件与 Viva 易错点

界面改动前读[Viva 界面基线与高频易错点](references/viva-ui.md)。Viva 业务视图只提供内容与动作，复用现有共享控件，跨平台共用同一套 Viva 界面。

### UI 改动必须提供无头截图证据

任何 UI 改动（布局、控件、样式、文案、菜单、弹窗、可见交互状态）都必须运行受影响场景的 Viva 无头测试，实际生成并核验 PNG 截图，并在 PR 中直接嵌图或附可访问 artifact 链接（本地路径或日志不算证据）。

- 截图须对应最终提交，标明场景、主题、语言、尺寸、命令与 commit，按影响面覆盖明暗主题、中英文及改动前后对照；复用已有用例或补充有界可清理场景（工作台入口见 `desktop/internal/workbench/visual_capture_test.go`），真实插件界面截图留在插件仓库。
- PR 截图和文档图片不得提交到 `main` 分支（如 `docs/assets/`、`docs/visual-qa/`）；人工提交可直接使用 GitHub PR 附件上传，脚本或 Agent 提交统一推送到独立孤儿分支 `assets`（建议路径 `pr/<topic>/...`）并在 PR 或文档中通过 `https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/...` 引用。
- 无法生成/上传时明确标明 UI 验证未完成，补齐后再转 ready；无头截图不替代原生窗口与系统交互验证。

### 设置项、ⓘ 说明与真实配置（Source-backed settings）

完整细则见[设置与交互细则](references/settings-and-ui.md)，核心硬红线：

- **ⓘ 解释**：专业术语、有隐含后果（写文件/重启/联网/丢数据）、多取值难区分或含“自动”模式的配置与功能区必须配 ⓘ 说明（仅图标按钮用悬停提示），不得在控件下常驻大段说明小字。
- **显示实际生效值**：用户可改配置不得只写“自动/默认/继承”，必须带括号显示 Core 运行时解析出的实际生效值（如 `自动（JDK 21）`、`自动（未找到）`），使用带参数 i18n 词条。
- **Source-backed settings**：打开设置页只读不写；编辑只改草稿，用户明确保存才原子写回原生来源并做冲突检查；写后重读回显；敏感字段不得明文回显或落盘日志。

### 界面文案与 i18n

宿主所有用户可见文案必须走 `shared/i18n/`（规则见 `shared/i18n/README.md`），插件文案由插件自译不得写入 `shared/i18n/`。桌面端一律经 `desktop/internal/i18n` 的 `i18n.Shared` / `i18n.SharedFormat` 读取，不得在 Go 硬编码或分段拼接翻译。

新增或修改文案在同一次改动完成：在 `shared/i18n/messages.json`（或 `features/<feature>.json`）声明（平台标 `desktop`，参数 `{name}`）→ 补齐 `en-US.json` 与 `zh-CN.json` → 运行 `node scripts/i18n/generate-i18n.mjs` 提交生成文件（不手改 `*.generated.*`）→ 跑第十一节三项 i18n 检查。
- **含数量的英文文案**：默认写成数中性表达（如 `Files: {count}`、`Matches: {count}`），避免 `1 files` 语法错误且不在 Go 另写复数分支；新增或修改含数量词条时，同步在 `desktop/internal/i18n/count_language_test.go` 补 `1` 与多项回归断言。
- **AST 校验**：`verify-app-language-localization.mjs` 已做 Go AST 分析，不得把展示文案藏进变量、常量或结构体字段绕过，也不得放宽豁免名单；上游诊断、用户代码、Agent 输出与日志标识保持原文。

### 滚动内容与连续列表

滚动内容默认虚拟化；每个滚动区（`ui.List`、`ui.Tree`、`ui.Scroll`、`ui.ScrollAt`）必须调用 `.Scrollbars()`；Git 历史、反汇编等连续浏览列表接近视口边缘自动加载下一页。细则见[滚动内容与连续列表](references/scrolling-content.md)。

## 六、语言与编码约定

遵循相邻代码风格：命名清晰、职责单一、所有权明确、控制流直接，不夹带无关清理、推测抽象或多余依赖。

### Go 与 Viva 桌面客户端

- 用 `gofmt` 格式化，依赖固定在 `desktop/go.mod`。桌面项目的 Go 命令统一由 `scripts/desktop/desktop-go.sh` 执行。查询工具链本身的 `go version`、`go env` 不需要构建 Core。
- Viva 固定到 fork [Lithe-IDEA/Lithe-viva](https://github.com/Lithe-IDEA/Lithe-viva) `main` 的 commit（见 `.agents/notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md`）：Viva 缺陷在 fork 修复、向 `vivaui/viva` 提 PR 后再升 `replace`，不在应用层绕过；fork `main` 只用 merge；脚本调用 Viva CLI 不得用 `go run`/`go install ...@<版本>`（会忽略 `replace`）。
- 一窗一 Page。Viva 0.7 的 `ui.PageConfig.View` 接受无参函数，命名与事件用 `ui.Key`、`ui.Part`、`ui.After` 等包函数。以 [building-with-viva](../building-with-viva/SKILL.md)（同步自 `desktop/go.mod` 固定提交的 Viva `docs/skills/building-with-viva/SKILL.md`）和[工作台入口](../../../desktop/internal/workbench/root.go)为准。
- 写 UI 前读[Viva 界面基线与常见故障](references/viva-ui.md)。重点复核重名或误挂的键、键盘输入和焦点、异步结果回写、滚动与裁切。定向 UI 测试带 `-tags dev`。

### Rust

Rust Core 的编码、平台差异数据化（`lithe-platform`）、平台测试放置（`lithe-platform-tests`）、CI `affected-crates`/`verify-platform-tests` 以及英文文档注释检查（`verify-rust-core-comments.sh`），见[Rust Core 规范](references/rust-core.md)与 Core 根目录 `CONTRIBUTING.md`。

### 跨平台系统适配

macOS / Windows / Linux 共用 Viva 界面；文件监听、进程、ConPTY/PTY、路径、原生窗口和安装差异放平台适配器，阻塞工作离开 UI 线程，高频事件有界合并。涉及原生窗口、终端、安装、签名或更新的改动须在对应目标平台验证（macOS 本机跑 Windows 原生验证时按 [debug-windows-on-parallels](../debug-windows-on-parallels/SKILL.md) 使用 Parallels 虚拟机），不得用无头测试替代。

## 七、安全、资源与失败处理

### 不得硬编码环境细节

不得提交凭据、token、私有端点、签名材料或个人数据；不得写死开发机路径、主目录、临时目录或工具路径；稳定常量集中命名；测试 fixture 禁用真实秘密或单机路径。

### 已安装程序包运行时只读

macOS app bundle 和 Windows 安装目录是增量更新（`viva feed -patch-from`）的精确字节基线，运行时严禁写入。缓存、索引、OSGi 状态、下载解压物、日志和锁文件必须经平台存储适配器写入可写目录，不得从 `installedpackage.Root()`/`Executable()` 推导写入路径，也不得用“启动前清理 bundle”补救。新增写盘工作流须同步补 `installedpackagetest.Run`/`Outside` 测试并登记到 `./scripts/desktop/verify/verify-runtime-bundle-immutability.sh` 的 `installed_package_workflows` 清单（详见 `.agents/notes/implemented/bug-fix/2026-09-25-runtime-bundle-immutability-and-update-delta.md`）。

### 检出与编译缓存复用

默认在已有空闲检出上切分支，全部被占用才按运行环境的持久目录约定建新工作树；禁止在系统/会话临时目录建工作树或改设 `CARGO_TARGET_DIR` / `GOCACHE` / `GOMODCACHE`，禁止 `go clean -cache` 或 `git worktree remove --force`。新工作树首次编译前在 macOS 用 APFS `cp -cR` 从匹配检出复制 `.artifacts/desktop` 或 Core `rust/target`（复制不共用；Core 复制后先 `cargo clean --workspace`）。完整空闲判定、缓存修剪与 `docs/ci-builds.md` 同步步骤见[检出与编译缓存复用](references/checkout-and-cache.md)。

### 显式处理失败

不得静默吞错：丢弃错误的写法（Go 的 `_ =`、仅 `return`/`continue`/`break` 的 `if err != nil`；Rust 的 `.ok();`、`let _ =`）必须记目录事件，或属于[日志接入](references/logging.md)第二节例外并写豁免标记。跨边界保留稳定错误分类；面向用户的失败信息须告诉用户怎么办，不泄漏凭据或内部路径；注释解释约束与取舍，不复述代码。

## 八、修复缺陷

1. **复现**：写清复现步骤、实际与期望结果（无法复现时写明日志/堆栈/代码推理依据）。
2. **定位根因**：改根因不打症状补丁；用 `git log -S` / `git blame` 与 `.agents/notes/implemented/bug-fix/` 核对原设计意图，不破坏旧修复。
3. **先写回归测试**：在最低层级（优先 Core 单测）补修复前失败、修复后通过的测试；无法自动化时写明手动验证步骤。
4. **检查影响面**：搜索全部调用方（含跨平台、插件、SDK、脚本与字符串动态分发）。
5. **只改必要代码**：不夹带无关重构或改名；发现的其他问题按第九节建单。
6. **排查同类问题**：检查另一平台同类实现，若两边各有一份则迁入 Core。
7. **运行验证**：跑受影响测试与第十一节门禁；修复前已失败的测试须附对比证据；性能/内存缺陷附前后基线数据。
8. **记录**：行为约束变化或易复发问题按 `agent-notes` 记入 `.agents/notes/implemented/bug-fix/`。

## 九、发现无用代码或可重构之处

本次任务已明确要求清理的内容直接纳入范围。只读审查时核对编号并列出未完成项，交由作者处理，不新增或修改外部记录。

开发、重构或自审中发现范围外的无用代码（零生产调用的函数/类型/文件/脚本/配置、退役兼容路径、被完全替代的旧实现）或可重构债务（重复实现、应迁入 Core 的逻辑、层次错位），按三步执行，不跳步：

1. **归类**。本次改动新造成的无用代码当次删除。范围外的既有债务当次登记，避免混入当前 PR。
2. **取证查重并建单**：用全仓搜索（含跨平台、插件、脚本、CI 与动态分发）确认无用，按 `submit-lithe-issue` 查重后建带 `refactor` 标签的功能建议 Issue（同因合并、异因分建，写清路径/符号、判定依据、保留代价与清理方案）。本条已授权直接建单，无 `refactor` 标签时告知用户、不自建。
3. **回填编号**：PR 说明列出 Issue 链接。建不了单时写明“未建单”及原因并标为未完成，合并前补齐；以下写法一律按违规处理：“后续处理”“以后再重构”“另开 PR”“另行安排”“记录在此”“已知问题，暂不处理”“本次先记下”。

## 十、跨平台功能矩阵与提交门禁

功能矩阵只记录宿主自身能力（插件能力由插件仓库维护）。新增宿主用户可见能力或改变跨平台行为时，同 PR 更新 `shared/platform-feature-matrix/features/<id>.json`（含 `macos`/`windows`/`linux` 的实现与验证状态、证据路径和验证动作；已删除能力删文件；仅有代码未运行验证时保持 `pending`；只改日期/metadata 不满足门禁）。更新后可运行 `node scripts/platform-feature-matrix/generate-platform-feature-matrix.mjs` 预览 `.artifacts/platform-feature-matrix/`，但不得提交生成视图。

门禁直接比较目标与 head 的两棵已提交文件树。`desktop/` 下的测试、配置和实现都在检查范围内。只有[分类器](../../../scripts/ci/desktop-ci/detect-release-only.mjs)核实的双文件发版改动不要求修改功能记录，即仅改变 `desktop/viva.toml` 的应用版本行并新增匹配且格式有效的说明。格式、键顺序、条目顶层 `lastReviewed` 或公共配置变化不计入能力变更。先更新目标引用，再在提交后、推送或转 Ready 前运行以下检查。目标不是 `main` 时替换相应引用。

```bash
git diff --name-only --no-renames origin/main HEAD -- desktop/ shared/platform-feature-matrix/features/
./scripts/platform-feature-matrix/verify-platform-feature-matrix-change.sh origin/main HEAD
./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh
```

`matrix-exempt` 仅限评审人用于无用户可见变化的重构，并在 PR 注明理由。无能力变化时不要伪造条目来通过检查。独立工作流与 Desktop CI 对标签事件的处理见[功能矩阵](../../../docs/development/platform-parity.md)。只改版本、额外改动清单字段或其他文件都不属于上述双文件情况。

## 十一、验证与交付

### 按改动选择验证

迭代先跑最小相关检查，交付时分列本地定向验证和当前提交的 CI 证据。只改文档时不构建桌面端。提交前运行 `node scripts/i18n/verify-app-language-localization.mjs` 和 `node scripts/i18n/generate-i18n.mjs --check`。代码审查和测试还要运行 `./scripts/desktop/verify/verify-runtime-bundle-immutability.sh`。以下按改动追加。

| 改动 | 最低验证 |
| --- | --- |
| 用户可见文案 | `node --test --test-timeout=60000 scripts/i18n/test-i18n.mjs`。含数量的英文词条另跑 `./scripts/desktop/desktop-go.sh test ./internal/i18n` |
| UI 改动 | 第五节规定的无头测试、PNG 截图核验与 PR 附图；需原生验证的在目标平台完成 |
| 缺陷修复 | 第八节回归测试（修前红、修后绿）及下方对应行检查 |
| 启动/打开项目/项目树/搜索/控制台/Agent 流式/输入 | 改动前后各跑 `scripts/desktop/perf/workbench-bench.sh run --count 6` 并 `compare` 写进 PR（[工作台性能基线](references/workbench-performance.md)） |
| Viva 或桌面依赖升级、回退、切源（含只改 `replace`、校验文件或 Core 固定修订） | 不论人或 Agent 操作，必须生成当前 base/head 的同机性能报告：编辑器、工作台各 `run --count 6` 并分别 `compare`，再核对滚动、快捷键、Git 日志和编码专项。按 [贡献流程](../../../CONTRIBUTING.md#依赖变更的性能证据) 复核后才能合入 |
| 新增用户会反复触发的路径，或新增、修改基准 | 按[性能基线的覆盖](references/performance-coverage.md)补基准、登记场景，并运行 `node --test scripts/desktop/perf/*.test.mjs`；PR 的“性能”一行写明新增的场景名或豁免理由 |
| 编辑器模块 | 改动前后各跑 `scripts/desktop/perf/editor-bench.sh run --count 6` 并 `compare` 写进 PR（[编辑器性能基线](references/editor-performance.md)） |
| Skill、开发指南、贡献流程或 PR 模板 | `node --test --test-timeout=60000 scripts/ci/desktop-ci/verify-guides.test.mjs`。核对引用的路径、命令和调用方。改评审工具或 CI 约定时同时跑 [lithe-code-review](../lithe-code-review/SKILL.md) 的离线测试 |
| Agent Note 或架构决策迁移 | `./scripts/agent-notes/verify-agent-notes.sh` |
| 日志事件/调用、界面警告或错误、丢弃错误 | 按[日志接入](references/logging.md)与 Core `rust/logging/README.md` 核对目录与用法；仓库无独立自动校验脚本时在 PR 如实标明未自动化校验边界 |
| 测试代码或测试基础设施 | 按 [write-stable-tests](../write-stable-tests/SKILL.md) 检查未提交和已提交的差异。Go 和 Rust 使用对应的计时入口，脚本测试运行本身的有界测试集 |
| 任何改动 | 第三节“插件归属与宿主零依赖”自查命令结果为空，并人工复核命令覆盖不到的写法 |
| Viva 桌面代码 | 本地用 `./scripts/desktop/desktop-go.sh test -race` 指定受影响的包，UI 包加 `-tags dev`，调试时可用 `-run` 进一步筛选并核对命中用例。保留目标平台原生验证；全量格式、vet 与测试由 [Desktop CI 按标签分组执行](../../../docs/ci-builds.md#本地复现与产物) |
| 共享应用行为 / JSON fixture / Core 桥接 | Core 仓库跑受影响 crate、注释检查与 `verify-platform-tests.mjs`；升级 `PINNED_CORE_REVISION`（或 `LITHE_CORE_RUST_DIR`）后用 `desktop-go.sh test` 跑桌面消费者测试；无独立跨仓自动门禁时如实标明未自动化边界 |
| 运行时资源或发行目录只读边界 | 第七节要求的安装包不变性回归测试，覆盖 macOS 和 Windows 的生产解析路径 |
| Core 公开 Rust 类型或签名 | 全仓检索 `desktop/` 调用方并检查 C ABI、契约及多平台桥接消费者 |
| Windows 实现验证 | 在本机 Parallels Windows VM 跑受影响桌面测试与原生工作流（按 `debug-windows-on-parallels` 记架构/仿真/清理） |

全量结果按[合入流程](../../../CONTRIBUTING.md#维护者在合入前核对)核对当前 PR 的目标提交、head、同一次运行和实际覆盖范围。普通 Draft 不能代替 Ready 的三平台检查与 `Desktop CI gate`。未触发写“待 CI”，运行中、跳过、取消、失败和本地无法验证的项目分别注明，不以定向测试代替。不得为了取得 CI 结果擅自推送、转 Ready 或重跑工作流。

### 保持改动可审查与交付说明

- 提交前按 [lithe-code-review](../lithe-code-review/SKILL.md) 自审最终差异。准备 PR 时按[贡献流程](../../../CONTRIBUTING.md)填[模板](../../../.github/pull_request_template.md)。
- 保留既有未提交工作，不改无关文件、不夹带大范围格式化或无关升级，不提交 `.artifacts/`、`target/`、`dist/` 或本地 IDE 设置，也不把 PR 截图或文档图片提交到 `main` 分支（统一走 GitHub PR 附件或独立孤儿分支 `assets`）。
- 未经任务明确要求，不执行破坏性 Git 命令、推送分支或修改发布元数据；结束后按 `AGENTS.md` 关闭本次启动的进程，不误关用户已有实例。
- 行为、职责或兼容面变化时更新对应 Agent Note；仅重构实现且决策不变时不改写 Note。
- 交付说明写清：改了什么、验证了什么、提交了哪些 `refactor` Issue，以及未覆盖的平台或测试限制（组件测试通过不等于整机验收通过）。
