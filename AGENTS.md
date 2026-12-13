# Lithe Agent 入口

本文件是仓库总入口：只保留开工速览、Skill 路由、协作底线与按需指针；完整编码与验证细则的唯一真源在 `.agents/skills/develop-lithe/SKILL.md`，不在此复制会漂移的长段规范。

## 开工 10 秒速览

- **四条硬红线**：可共享逻辑进 Rust Core（`Lithe-core-rust`），平台层只做原生 I/O 与呈现；宿主与 Core 对具体插件零依赖；用户可见文案全走 `shared/i18n/`（英文含数量词条写数中性并在 `count_language_test.go` 登记）；失败/警告/丢弃错误全走统一日志，UI 改动必交 Viva 无头截图并跑 `-tags dev`。
- **桌面端命令**：所有 `go` 命令一律经 `./scripts/desktop/desktop-go.sh` 运行（不要直接裸跑 `go build`/`go test`，会缺 cgo/Core 链接）；常用：`make test`、`make check`、`./scripts/desktop/desktop-go.sh test -tags dev -race ./internal/workbench -run <Test>`；联调本地 Core 检出传 `LITHE_CORE_RUST_DIR=<path>`。
- **跨仓提醒**：Core 源码、共享契约/fixture 与四语官方 SDK 在 `Lithe-core-rust` 仓库（先读该仓库 `AGENTS.md`）；Viva 框架在 `Lithe-IDEA/Lithe-viva` fork，不要在应用层为 Viva 缺陷写绕过代码。

## 按任务加载 Skill

| 场景 | 先加载 |
| --- | --- |
| 任何编码、重构、修复、构建、调试或文档改动 | `.agents/skills/develop-lithe/SKILL.md` |
| 代码审查、PR 评审或提交前自检 | `.agents/skills/lithe-code-review/SKILL.md` |
| 创建、迁移、更新、归档或审查 Agent Note | `.agents/skills/agent-notes/SKILL.md` |
| 创建、修改或审查测试及测试基础设施 | `.agents/skills/write-stable-tests/SKILL.md` |
| 创建新插件或为已有插件新增提供者 | `.agents/skills/create-lithe-plugin/SKILL.md` |
| 版本号决策、预发布（`desktop-v*`）或稳定版发布 | `.agents/skills/release-lithe/SKILL.md` |
| 提 `refactor` 技术债单、报告 Bug 或提交 GitHub Issue | `.agents/skills/submit-lithe-issue/SKILL.md` |
| 从 macOS 在本地 Parallels Windows 虚拟机构建、测试或诊断 | `.agents/skills/debug-windows-on-parallels/SKILL.md` |

## 开发与协作

1. **选检出与分支**：从最新 `origin/main` 切分支（有关联 Issue 带编号）；主检出空闲就原地切分支，被占用先复用空闲工作树，最后才在 `.claude/worktrees/` 新建并复制编译缓存（见 `.agents/skills/develop-lithe/references/checkout-and-cache.md`）。
2. **GitHub 与 CI 工具**：一律优先用 `gh` CLI（其次 `curl`），不用 Computer Use。沙盒缺授权时先申请权限复用主环境已有 `gh` token，找不到再请用户登录。
3. **PR 模板与 Draft 习惯**：`gh pr create --draft --body-file` 不会自动套模板，提交前先读 `.github/pull_request_template.md` 逐项填写。默认提 Draft PR（仅跑 Linux CI）；本地验证通过再 `gh pr ready` 跑全平台 CI，ready 后把修改攒在一起再 push，避免反复触发 Actions。
4. **发现债务当次建单**：本次改动新造成的无用代码当次删除；既有无用代码、重复实现或未沉入 Core 的逻辑当次按 `submit-lithe-issue` 内部快车道建 `refactor` Issue 并回填编号（规则见 `develop-lithe` 第九节）。
5. **测试进程清理**：除非用户明确要求保留，本次构建、测试、调试或预览启动的任何 Lithe 应用、子进程和临时实例必须在结束前全部关闭并确认无残留。
6. **PR 截图与文档图片不进 main**：不得将 PR 截图或文档图片（如 `docs/assets/`、`docs/visual-qa/`）提交到 `main` 分支；人工提交用 GitHub PR 附件，脚本或 Agent 推送到独立孤儿分支 `assets` 后用 raw URL 引用（细则见 `develop-lithe` 第五节）。

## 插件契约只在 Rust Core

插件契约、开发指南、四语官方 SDK（Rust / Go / Node / Java）及端到端测试只在 [Lithe-IDEA/Lithe-core-rust](https://github.com/Lithe-IDEA/Lithe-core-rust) 的 `shared/plugins/` 维护，本仓库不保存副本。新增/修改插件 API、能力版本、协议变更登记（API 总表与协议更新记录）及 `LITHE_PLUGIN_CONTRACT_DIR` / `PINNED_CORE_REVISION` 同步规则，见 `.agents/skills/develop-lithe/references/plugin-architecture.md` 与 [develop-lithe 的“API 复用与版本演进”](.agents/skills/develop-lithe/SKILL.md#api-复用与版本演进)。

## 按领域按需查阅（不预读）

| 改动涉及 | 必读入口 |
| --- | --- |
| Viva 界面基线与高频易错点 | `.agents/skills/develop-lithe/references/viva-ui.md` |
| 日志接入、目录测试与豁免 | `.agents/skills/develop-lithe/references/logging.md` |
| 界面文案、单复数与 i18n | `develop-lithe` 第五节、`shared/i18n/README.md` |
| 设置项、ⓘ 说明与真实配置读写 | `.agents/skills/develop-lithe/references/settings-and-ui.md`、`.agents/notes/implemented/feature/2026-10-15-macos-settings-hierarchy.md` |
| 高频 UI 交互与滚动虚拟化 | `.agents/skills/develop-lithe/references/scrolling-content.md`、`.agents/notes/implemented/architecture/2026-09-13-resizable-ui-performance-boundaries.md` |
| 编辑器 / 工作台性能基线 | `.agents/skills/develop-lithe/references/editor-performance.md`、`.agents/skills/develop-lithe/references/workbench-performance.md` |
| 运行时资源 / 发行包只读边界 | `develop-lithe` 第七节、`.agents/notes/implemented/bug-fix/2026-09-25-runtime-bundle-immutability-and-update-delta.md` |
| Viva fork 维护与版本固定 | `develop-lithe` 第六节、`.agents/notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md` |
| 检出选择与编译缓存复用 | `.agents/skills/develop-lithe/references/checkout-and-cache.md` |
| 脚本放置与分类 | `.agents/skills/develop-lithe/references/scripts.md` |
| Rust Core 规范 | `.agents/skills/develop-lithe/references/rust-core.md` |
| 跨平台功能矩阵与门禁 | `develop-lithe` 第十节 |
