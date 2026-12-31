# Lithe Agent 入口

开始任何工作前，先读 [develop-lithe](.agents/skills/develop-lithe/SKILL.md)。它只有一页，包括改动大小、红线，以及做什么读哪篇。其他资料用到再读，不要预读。

接手已有 PR 时，从可信的目标分支读取规则，PR 对规则本身的修改单独评审。

## 专项任务

| 任务 | 入口 |
| --- | --- |
| 自审、审查代码或 PR、判断能否合入 | [lithe-code-review](.agents/skills/lithe-code-review/SKILL.md) 和[贡献流程](CONTRIBUTING.md) |
| 写或改测试 | [write-stable-tests](.agents/skills/write-stable-tests/SKILL.md) |
| 写 Viva 界面 | [building-with-viva](.agents/skills/building-with-viva/SKILL.md) |
| 创建插件或给插件加提供者 | [create-lithe-plugin](.agents/skills/create-lithe-plugin/SKILL.md) |
| 整理或提交 Issue | [submit-lithe-issue](.agents/skills/submit-lithe-issue/SKILL.md) |
| 写、迁移或归档决策笔记 | [agent-notes](.agents/skills/agent-notes/SKILL.md) |
| 发布预发布版或稳定版 | [release-lithe](.agents/skills/release-lithe/SKILL.md) |
| 制作更新日志长图或发版海报 | [lithe-release-poster](.agents/skills/lithe-release-poster/SKILL.md) |
| 用户要求在 Windows 上验证 | [debug-windows](.agents/skills/debug-windows/SKILL.md) |

## 协作

- 从最新的 `origin/main` 切任务分支。先按[检出与缓存](.agents/skills/develop-lithe/references/checkout-and-cache.md)复用空闲的检出，保留他人未提交的工作。
- 主 Agent 和子 Agent 都只在本地跑相关测试，全量交给 Desktop CI。没有全量结果时写明原因，不在本机补跑。
- GitHub 操作用已登录的 `gh`，不用 Computer Use，不回显凭据。
- PR 默认提 Draft，按[模板](.github/pull_request_template.md)填写。只读审查不发评论、不批准、不合入。
- 插件契约、指南和四种 SDK 只在 [Core 仓库](https://github.com/Lithe-IDEA/Lithe-core-rust/tree/main/shared/plugins)维护，改之前先读那边的 `AGENTS.md`。
