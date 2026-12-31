# 验证与交付

先按 [develop-lithe](../SKILL.md#先定改动大小)定好改动大小，再从下表挑相关的行。

## 本地只跑相关的

全量由 [Desktop CI](../../../../.github/workflows/desktop-ci.yml) 执行。批量启动测试程序会触发 macOS 的验证窗口，打断用户输入，所以不要用遍历包、拆批或并行的办法变相跑全量。CI 没触发、排队、取消或跳过，都不是在本机补跑的理由。

- 只选受影响的包和用例。截图、计时和基准脚本也会编译，尽量合并，重型任务串行。
- 委派子 Agent 时由主 Agent 统一安排验证，子 Agent 默认只返回建议命令。
- 命令超时或取消后，先确认原进程已经退出再重试。机器卡顿或内存告警时停掉自己启动的重型任务，把没跑完的写成待验证。
- CI 失败时先读失败步骤和日志，再针对性复现。

## 按改动选命令

| 改动 | 命令 |
| --- | --- |
| 桌面 Go 代码 | `./scripts/desktop/desktop-go.sh test -race <受影响的包>`，界面包加 `-tags dev`，用 `-run` 筛选时核对确实命中了用例 |
| 界面 | 上一行，加[截图](interface.md#界面改动附截图) |
| 文案 | `node --test --test-timeout=60000 scripts/i18n/test-i18n.mjs`、`node scripts/i18n/verify-app-language-localization.mjs`、`node scripts/i18n/generate-i18n.mjs --check`。带数量的英文另跑 `./scripts/desktop/desktop-go.sh test ./internal/i18n` |
| 写盘、资源路径、安装目录 | `./scripts/desktop/verify/verify-runtime-bundle-immutability.sh` |
| 插件相关的宿主代码 | [零依赖自查](plugin-architecture.md)，结果为空 |
| Core 契约、桥接或固定修订 | Core 仓库跑受影响的 crate 和它自己的检查，本仓库用 `desktop-go.sh test` 跑使用方 |
| 性能敏感路径、新增基准、依赖升级 | [性能与内存](performance.md#什么时候要测) |
| 功能矩阵 | 见下一节 |
| 测试或测试基础设施 | [write-stable-tests](../../write-stable-tests/SKILL.md) |
| Skill、指南、贡献流程、PR 模板 | `node --test --test-timeout=60000 scripts/ci/desktop-ci/verify-guides.test.mjs`。改了评审工具或 CI 约定时另跑 `node --test --test-timeout=60000 .agents/skills/lithe-code-review/scripts/check-merge.test.mjs` |
| Agent Note | `./scripts/agent-notes/verify-agent-notes.sh` |

只改文档时不构建桌面端。

## 功能矩阵

矩阵只记录宿主自己的能力，插件能力由插件仓库维护。中档以上新增能力或改变行为时，在同一个 PR 更新 `shared/platform-feature-matrix/features/<id>.json`，写法见[功能矩阵](../../../../docs/development/platform-parity.md)。只有代码、没有实际运行时，验证状态保持 `pending`。

小改动不需要更新矩阵，也不要为了通过检查编造条目。但 CI 目前只看文件，`desktop/` 有任何改动而矩阵没有变化时都会失败，唯一的例外是纯发版改动。所以小改动在 PR 的“功能矩阵”一行写明原因，由评审人加 `matrix-exempt` 标签，作者不要自己加。

提交后、推送前核对：

```bash
./scripts/platform-feature-matrix/verify-platform-feature-matrix-change.sh origin/main HEAD
./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh
```

## 交付

- 提交前看一遍完整差异，大改动按 [lithe-code-review](../../lithe-code-review/SKILL.md) 审查。按路径 `git add`，不带入无关文件、`.artifacts/`、`target/`、`dist/` 或本机 IDE 设置。
- 按[贡献流程](../../../../CONTRIBUTING.md)提 Draft PR。说明改了什么、验证了什么、还有什么没验证，本地结果和当前提交的 CI 状态分开写。
- 提完就可以交付，不必守着 CI。不要为了拿到 CI 结果擅自转 Ready 或重跑工作流。
