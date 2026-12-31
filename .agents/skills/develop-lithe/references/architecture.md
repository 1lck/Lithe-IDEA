# 架构与归属

## 目录归属

| 路径 | 职责 |
| --- | --- |
| Core `rust/crates/core/` 及同级 crate | 共享的确定性逻辑（命令、模型、解析、校验、状态规则）与 C ABI |
| Core `rust/crates/git-host/` | 执行原生子进程，管理管道、临时输入、进程树和清理 |
| Core `rust/contracts/`、`rust/fixtures/` | 共享契约的唯一来源，本仓库不存副本。桌面测试经 `contractfixture.CoreFixture` 读取 |
| `desktop/` | Viva 客户端：窗口、工作台、系统适配和 Core C ABI 桥接 |
| `module/<名称>/` | 可整体卸载的自带模块，等同独立插件，只是暂时随宿主发布 |
| 各插件仓库 | 插件源码、工具专属知识、测试、功能矩阵、翻译和构建资源说明 |
| `shared/` | 宿主的 `shared/i18n/` 与 `shared/platform-feature-matrix/`，不收录插件内容 |
| `scripts/`、`.github/` | 仓库脚本（见[脚本放置](scripts.md)）与 CI 工作流 |

Core 的修订由 `scripts/desktop/build-desktop-core.sh` 中的 `PINNED_CORE_REVISION` 固定。

## 逻辑放哪

从上往下，取第一条符合的：

| 逻辑 | 位置 |
| --- | --- |
| 成熟上游工具已经提供的事实，如符号、源码根、classpath、编译状态、调试目标 | 上游工具。Core 只校验、规范化和编排，不存第二份 |
| 单个工具或语言的专属知识，如配置格式、版本别名、框架参数 | 该工具的插件 |
| 只服务于一个自带模块的逻辑 | 该模块，用 Go 编写，不进 Core |
| 必须调用系统或界面框架 API 的操作，如文件、进程、终端、监听、凭据、窗口、焦点 | 宿主的平台适配器或视图 |
| 其余全部，如解析、校验、匹配、过滤、排序、默认值与优先级、状态机、错误码、列表投影、分页 | **Core**，走 C ABI，方便以后更换外壳 |

- 宿主自己只保留三类逻辑：单个平台独有的概念（如 macOS 应用菜单、Windows 注册表）、视图的呈现状态、把 Core 的错误码和参数翻译成文案。
- 新功能的共享部分先在 Core 实现并补 fixture，再接入宿主，不要先写在 Go 里“以后迁移”。改到宿主里已有的共享逻辑时，把改动的部分迁进 Core。紧急修复来不及迁移时在 PR 写明。
- 自带模块新代码不用 Rust，因为 Rust 库不能交叉编译，而且编译慢、占内存。已有的 Rust 部分在改到时按[模块设计](../../../notes/proposed/architecture/2026-12-24-ai-as-removable-plugin-module.md)逐块改写。

## 分层边界

- 视图只负责呈现和转发输入，不直接管理进程，也不重复共享规则。
- `desktop/internal/core/` 只做类型化的 C ABI 桥接。不调用 Rust 的错误、操作来源、日志和主题类型在 `desktop/internal/coreapi/`，不执行 Core 命令的包引用后者。
- 语言智能、项目导入、构建、依赖解析、格式化、测试发现、LSP/DAP 优先复用完整的上游工具，不重建它们的项目状态。只有上游缺失、实测不满足要求或许可受限时才自研，并在 Agent Note 记录依据。
- 需要深入了解某个模块时读 `.agents/notes/implemented/architecture/` 中对应的 Note。跨平台接口读 Core 的 `rust/contracts/application-boundary.md` 和 `rust-core-api.md`。

## API 复用与版本演进

- 先查 Core 的 `api-catalog.md` 复用已有能力。API-01–45 是领域分类，确有缺口时在原领域内兼容扩展，不自编新编号。
- 插件、语言服务器和构建工具的特有需求不提升系统 API 版本。能用可选字段表达的公共变化也不升版，已有的高版本不回退。
- 公共插件 API 的扩展在同一个 Core PR 内同步契约文档、schema、fixture、日志、错误码、协议登记和 Rust、Go、Node、Java 四种 SDK，见[插件架构与零依赖](plugin-architecture.md)。

## 共享契约

- 跨进程和跨语言边界用 UTF-8 JSON。标识符用 `/` 分隔的工作区相对路径，行号从 1 开始，缺失位置用 `null`，列表顺序必须确定。
- 异步状态区分 `idle`、`loading`、`ready`、`failed`。进程型功能保留 `operationID`、取消、超时，并丢弃过期结果。
- 失败返回稳定错误码和给用户看的消息，平台细节放进 `details`。新增的数值错误码独立分配。
- 修改命令名、JSON 字段、错误码、C ABI 或 Core 公开的 Rust 类型时，同步全部使用者，包括各平台和插件。先合入带 fixture 的 Core PR，再升级 `PINNED_CORE_REVISION`。
