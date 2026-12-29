# Lithe Agent 入口

在仓库中开始任何工作前，先读 [develop-lithe](.agents/skills/develop-lithe/SKILL.md)。编码、架构边界和验证以该 Skill 为准，第二节按任务指向领域规则与决策记录。接手已有 PR 时，从可信的目标分支读取这些规则，单独评审 PR 对规则本身的修改。

## 测试分工：本地定向，全量交给 Desktop CI

- 主 Agent 和子 Agent 都只在本地验证受影响的包、用例和必要专项。除非用户明确要求本地全量复现，不运行 `make check`、`make test`、`scripts/desktop/check.sh` 或等价的全包命令。提交、自审、转 Ready 不是例外。
- 按 [验证与交付](.agents/skills/develop-lithe/SKILL.md#十一验证与交付)选择命令。分开报告本地结果与当前 PR 的 CI 状态；缺少全量结果时如实标明原因，不在本机补跑。

## 按任务追加加载

| 任务 | 入口 |
| --- | --- |
| 生成 Lithe Desktop 更新日志长图或发版海报 | [lithe-release-poster](.agents/skills/lithe-release-poster/SKILL.md) |
| 提交前自审、审查代码或 PR、复审反馈、判断能否合入 | [lithe-code-review](.agents/skills/lithe-code-review/SKILL.md) 和 [贡献与合入流程](CONTRIBUTING.md) |
| 创建、迁移、更新、归档或审查架构决策和 Agent 笔记 | [agent-notes](.agents/skills/agent-notes/SKILL.md) |
| 创建、修改或审查测试及测试基础设施 | [write-stable-tests](.agents/skills/write-stable-tests/SKILL.md) |
| 创建插件或为已有插件新增提供者 | [create-lithe-plugin](.agents/skills/create-lithe-plugin/SKILL.md) |
| 确定版本、准备或发布桌面预发布版及稳定版 | [release-lithe](.agents/skills/release-lithe/SKILL.md) |
| 整理问题、功能建议、起草或提交 Issue、登记既有技术债 | [submit-lithe-issue](.agents/skills/submit-lithe-issue/SKILL.md) |
| Windows 本地构建、测试、调试或交互验收 | [debug-windows-on-parallels](.agents/skills/debug-windows-on-parallels/SKILL.md) |
| 编写、修改或调试 Viva 界面（`desktop/` 或插件 UI） | [building-with-viva](.agents/skills/building-with-viva/SKILL.md) |

## 协作与交付

- 从最新 `origin/main` 切任务分支，有 Issue 时带编号。按[检出与缓存规则](.agents/skills/develop-lithe/references/checkout-and-cache.md)先复用空闲检出，保留他人未提交的工作。桌面端 Go 命令走 `./scripts/desktop/desktop-go.sh`。
- GitHub 操作用 `gh`，排查 CI 时必要可用 `curl`，不用 Computer Use。授权受限时先按运行环境规则复用已登录的 `gh`，不得回显凭据。
- [PR 模板](.github/pull_request_template.md)收集证据。默认提 Draft，按[合入流程](CONTRIBUTING.md)区分作者自审、独立评审、当前提交的 CI 与执行授权。只读审查不发评论、不批准、不合并。
- 本次造成的无用代码当次删除。既有债务按 `develop-lithe` 第九节查重、建单并回填，纯审查保留只读边界。
- 除非用户要求保留，关闭并核实本次构建、测试、调试或预览启动的应用、子进程和临时实例。清理失败时有界重试并报告，不误关已有进程。

## 插件契约只在 Rust Core

可共享的业务逻辑归 Rust Core。插件契约、指南、四语 SDK 与端到端测试只在 [Lithe-core-rust/shared/plugins](https://github.com/Lithe-IDEA/Lithe-core-rust/tree/main/shared/plugins) 维护。先读 Core 仓库的 `AGENTS.md`。本仓库的版本固定、登记与消费规则见[插件架构与零依赖](.agents/skills/develop-lithe/references/plugin-architecture.md)及 [API 复用与版本演进](.agents/skills/develop-lithe/SKILL.md#api-复用与版本演进)。
