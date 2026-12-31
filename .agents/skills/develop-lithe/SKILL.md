---
name: develop-lithe
description: 在 Lithe 仓库开始实现、重构、修复、评审、调试、测试、构建或文档工作前使用。按改动大小决定要做多少，列出不能违反的红线，并指向各领域细则。
---

# Lithe 开发规范

这一页读完就能开工，领域细则在 `references/`，用到哪篇读哪篇，不要预读。规则之间有冲突时，以用户最近的要求为准，其次是本页，然后是细则和 Agent Note，并在同一次改动里改掉过时的那条。

`Core` 指独立仓库 `Lithe-core-rust`，`宿主` 指本仓库的 `desktop/`（Viva，Go）。Markdown 链接相对于本文件，其余路径相对于仓库根目录。

## 先定改动大小

| 大小 | 例子 | 要做什么 |
| --- | --- | --- |
| 小 | 文案、样式、文档、局部小修复 | 跑受影响的测试。改了界面附截图 |
| 中 | 新功能、改变行为、逻辑缺陷 | 小档全部，加回归测试、更新功能矩阵。新增用户会反复触发的路径时补基准 |
| 大 | 架构、插件 API、依赖升级，或改动编辑器、输入、滚动等性能敏感路径 | 中档全部，加 Agent Note、改动前后的性能对比、按 [lithe-code-review](../lithe-code-review/SKILL.md) 完整审查 |

按实际影响归类，不看行数，拿不准时取高一档。大档中与本次改动无关的项可以省略，例如纯性能优化不必写 Agent Note，在 PR 里写一句原因即可。具体命令见[验证与交付](references/verification.md)。

## 红线

没有例外。做不到时停下来告诉用户，不要自行放宽。

1. **界面线程不等待。** 文件、进程、网络操作和随数据总量增长的计算都放后台。缓存、队列和历史要有上限，空闲时不轮询、不重绘。
2. **逻辑放对地方。** 宿主通用逻辑进 Rust Core，自带模块（`module/`）的逻辑用 Go 写在模块里，语言和工具专属知识归插件。
3. **宿主不认识具体插件。** 不按插件、语言或工具的名字写分支。插件的代码、测试、功能矩阵和翻译只放在插件仓库。
4. **修缺陷先复现、找到根因。** 不打只压住症状的补丁，不破坏旧修复。
5. **不静默吞掉错误。** 警告、错误和被丢弃的失败走统一日志，给用户看的失败要说明怎么办。
6. **安装目录运行时只读。** 缓存、日志、下载和解压结果写到可写目录，否则会破坏签名和增量更新。
7. **不提交秘密和个人信息。** 包括凭据、私有端点、个人路径。截图也不进 `main`。
8. **不在本机跑全量。** 不运行 `make check`、`make test`、`scripts/desktop/check.sh` 或等价命令，全量由 Desktop CI 负责。用户明确要求时除外。
9. **不丢别人的工作。** 保留未提交的改动，不擅自推送、强推、合入、发布或执行破坏性 Git 命令。
10. **没验证就说没验证。** 跳过、失败和待 CI 的项目如实写明，不删场景、不放宽预算来换取通过。

## 做什么读哪篇

| 任务 | 读 |
| --- | --- |
| 判断代码放哪、改模块边界、改 Core 契约或插件 API 版本 | [架构与归属](references/architecture.md) |
| 写 Go、Rust 或跨平台代码，修缺陷，清理旧代码 | [编码与修复](references/coding.md) |
| 选验证命令、更新功能矩阵、准备交付 | [验证与交付](references/verification.md) |
| 改界面、文案、翻译，或准备截图 | [界面与文案](references/interface.md)，写 Viva 代码另读 [building-with-viva](../building-with-viva/SKILL.md) 和 [Viva 易错点](references/viva-ui.md) |
| 改设置项或设置页 | [设置与交互](references/settings-and-ui.md) |
| 改滚动列表、树、表格、日志或长文本 | [滚动内容](references/scrolling-content.md) |
| 可能影响启动、内存、流畅度，或要补基准 | [性能与内存](references/performance.md) |
| 改日志、诊断、错误提示，或需要丢弃错误 | [日志接入](references/logging.md)，先读前两节 |
| 改插件相关的宿主代码 | [插件架构与零依赖](references/plugin-architecture.md) |
| 创建插件或给插件加提供者 | [create-lithe-plugin](../create-lithe-plugin/SKILL.md) |
| 改 Core 仓库的 Rust 代码 | [Rust Core 规范](references/rust-core.md) 和 Core 仓库的 `AGENTS.md` |
| 写或改测试 | [write-stable-tests](../write-stable-tests/SKILL.md) |
| 新增、移动脚本 | [脚本放置](references/scripts.md) |
| 选检出、建工作树、复用编译缓存 | [检出与缓存](references/checkout-and-cache.md) |
| 想知道当初为什么这样设计 | 用关键词搜 `.agents/notes/implemented/`，只读命中的几篇 |

其他任务（提 Issue、发版、Windows 实机、海报、Agent Note）的入口在 [AGENTS.md](../../../AGENTS.md)。

## 通用做法

- 先看改动位置附近的实现和测试，再动手。沿用相邻代码的风格，优先复用已有控件、函数和成熟上游工具。
- 本次造成的无用代码当次删除。顺手能修的旧问题当次修掉，需要单独设计的大块才[建单](references/coding.md#碰到旧问题)。
- 决策变了才更新 Agent Note。实现细节、日常修复和进度不写 Note。
- 任务结束时关闭本次启动的应用、子进程和临时实例，不误关用户已有的。
