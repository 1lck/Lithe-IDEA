# Lithe Agent 入口

本文件只做任务路由与仓库级协作约定；编码、架构和验证规则的唯一真源是 `.agents/skills/develop-lithe/SKILL.md`，不在此复制会漂移的细则。

## 按任务加载 Skill

| 场景 | 先加载 |
| --- | --- |
| 任何编码、重构、修复、构建、调试或文档改动 | `.agents/skills/develop-lithe/SKILL.md` |
| 代码审查或 PR 评审 | `.agents/skills/lithe-code-review/SKILL.md` |
| 创建、迁移、更新、归档或审查 Agent Note | `.agents/skills/agent-notes/SKILL.md` |
| 创建、修改或审查测试及测试基础设施 | `.agents/skills/write-stable-tests/SKILL.md` |
| 创建新插件或为已有插件新增提供者 | `.agents/skills/create-lithe-plugin/SKILL.md` |
| 版本号决策、预发布（`desktop-v*`）或稳定版发布 | `.agents/skills/release-lithe/SKILL.md` |
| 整理问题报告、功能建议、Issue 草稿或提交 GitHub Issue | `.agents/skills/submit-lithe-issue/SKILL.md` |
| 从 macOS 在本地 Parallels Windows 虚拟机构建、测试或诊断 | `.agents/skills/debug-windows-on-parallels/SKILL.md` |

## 测试进程生命周期与清理

除非用户明确要求保留运行，否则本次构建、测试、调试、预览或验证启动的任何 Lithe 应用、子进程、辅助进程和临时应用实例，都必须在任务或测试完成后关闭并确认无残留再交还结果。不要启动重复实例或把测试应用留在用户应用列表中；无法正常停止时明确报告并做有界的尽力清理。

## 开发与协作

1. 每次功能开发或缺陷修复都从最新的 `origin/main` 切新分支（有关联 Issue 时带上编号）；选检出与编译缓存复用见 `.agents/skills/develop-lithe/references/checkout-and-cache.md`。
2. GitHub 操作和 CI 排查一律优先使用 `gh` CLI（其次 `curl`），不要使用 Computer Use。沙盒内缺少 `gh` 授权时，先申请更高权限复用主环境已有 token，找不到再请用户登录。
3. PR 描述必须以 `.github/pull_request_template.md` 为骨架逐项填写（关联 Issue、变更类型、改动细节、单平台 feat 的跟进 Issue、功能矩阵与日志检查项）；`gh pr create` 带 `--body` / `--body-file` 时不会自动套用模板，必须先读取模板。
4. 默认创建 Draft PR（`gh pr create --draft`），仅触发 Linux 检查；本地验证通过、可评审后再 `gh pr ready` 跑完整 CI。标记 ready 后把修改攒在一起再 push，不要为了看 CI 反复 push（避免触发 Actions 用量限制）。
5. 发现既有债务（无用代码、可重构之处、未沉入 Core 的逻辑）必须当次建 `refactor` Issue，不接受“以后再改”；规则以 `develop-lithe` 第九节为准。
6. PR 截图和文档图片不得提交到 `main` 分支（如 `docs/assets/`、`docs/visual-qa/`）；人工提交用 GitHub PR 附件，脚本或 Agent 推送到独立孤儿分支 `assets` 后用 raw URL 引用，细则见 `develop-lithe` 第五节。

## 插件契约只在 Rust Core

插件契约、开发指南、四语官方 SDK（Rust / Go / Node / Java）及端到端测试只在 [Lithe-IDEA/Lithe-core-rust](https://github.com/Lithe-IDEA/Lithe-core-rust) 的 `shared/plugins/` 维护，本仓库不保存副本。新增/修改插件 API、能力版本、协议变更登记（API 总表与协议更新记录）及 `LITHE_PLUGIN_CONTRACT_DIR` / `PINNED_CORE_REVISION` 同步规则，见 `.agents/skills/develop-lithe/references/plugin-architecture.md` 与 [develop-lithe 的“API 复用与版本演进”](.agents/skills/develop-lithe/SKILL.md#api-复用与版本演进)。

## 高频领域快速入口

细则均在对应 Skill 参考页或 Agent Note 中维护，触及时先读再改：

| 改动涉及 | 必读入口 |
| --- | --- |
| 运行时资源 / 发行包只读边界 | `develop-lithe` 第七节、`.agents/notes/implemented/bug-fix/2026-09-25-runtime-bundle-immutability-and-update-delta.md` |
| 界面文案与 i18n | `develop-lithe` 第五节、`shared/i18n/README.md` |
| 高频 UI 交互（分隔条/拖动/滚动） | `develop-lithe` 第四节、`.agents/notes/implemented/architecture/2026-09-13-resizable-ui-performance-boundaries.md` |
| Viva 界面基线与高频易错点 | `.agents/skills/develop-lithe/references/viva-ui.md` |
| 编辑器 / 工作台性能基线 | `.agents/skills/develop-lithe/references/editor-performance.md`、`workbench-performance.md` |
| Viva fork 维护与版本固定 | `develop-lithe` 第六节、`.agents/notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md` |
| 设置页分类与真实配置读写 | `.agents/skills/develop-lithe/references/settings-and-ui.md`、`.agents/notes/implemented/feature/2026-10-15-macos-settings-hierarchy.md` |
| 脚本放置与分类 | `.agents/skills/develop-lithe/references/scripts.md` |
| 检出选择与编译缓存复用 | `.agents/skills/develop-lithe/references/checkout-and-cache.md` |
| 跨平台功能矩阵与提交流程 | `develop-lithe` 第十节 |
