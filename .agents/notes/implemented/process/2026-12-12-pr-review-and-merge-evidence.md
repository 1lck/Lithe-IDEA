# Agent 笔记：评审和合入必须核对同一份改动

状态：已实现

## 先说结论

代码审查回答这次变更会产生什么行为。合入前还要证明独立评审与自动检查覆盖的正是即将合入的版本。作者、评审人和维护者按[贡献流程](../../../../CONTRIBUTING.md)分别提供证据，Agent 在没有操作授权时只报告结论。

## 问题

同一 PR 的同一个头提交（head）可以先以草稿身份跑一轮检查，再转为正式评审重跑。[一次草稿检查](https://github.com/1lck/Lithe-IDEA/actions/runs/48985547942)跳过原生平台后通过，[后续检查](https://github.com/1lck/Lithe-IDEA/actions/runs/48988628206)却在 Linux 和 Windows 失败。单看绿色标志、检查名称或 head 都可能拿错结果。

目标分支也会移动。PR 的分叉点、当前目标分支指向的提交、GitHub 为测试生成的试合并提交可能不同，其他 PR 也可能使用同一个 head。作者的自审和“没有发现问题”无法证明有人独立验证了最后一次推送。

[一轮通过的检查](https://github.com/1lck/Lithe-IDEA/actions/runs/49073426311)只看到新的 0.8.33 版本说明，应用清单仍是 0.8.32。[后续提交](https://github.com/1lck/Lithe-IDEA/pull/3051)单独修正版本号，又触发了功能矩阵要求。反过来，[同时更新一行版本和对应说明的发版](https://github.com/1lck/Lithe-IDEA/pull/2977)没有改变功能，也被旧矩阵逻辑要求补能力记录。

## 决策

- 模板只要求作者提供实际行为、风险、验证和已知缺口。评审人沿真实入口验证主路径与失败路径，复审修复和未解决的反馈。维护者独立确认当前版本、有效批准、适用检查和操作授权。
- 草稿汇总改名为 `Desktop CI draft`，正式评审保留已有的必需检查 `Desktop CI gate`，两者继续用同一个脚本核对各自的任务。[#3060 的草稿运行](https://github.com/1lck/Lithe-IDEA/actions/runs/49089850885) 被正式评审运行取代时，汇总仍把已经取消的任务报成失败。为避免在同一提交上留下单独的失败检查，只有整轮草稿检查被取消时才省略汇总。正式评审和主线继续报告失败与取消。工作流摘要列出本轮目标、分支、实际测试的提交和各任务结果，允许评审人在失败时也能核对范围。
- 记录已审目标与 head。只读工具核对实时目标、试合并的两个父提交以及工作流运行引用。先选择最新一轮，再核对该轮的任务。重试编号是工作流的属性，所以发生重试时还要用该次尝试的任务清单逐项核对链接和结果。取证期间发生版本变化、记录截断或关键字段缺失时保留疑问。
- 在原有作业里验证检查工具。Linux 对实际测试的提交做增量静态检查，macOS 与 Windows 分别验证计时入口能选中用例、启用开发检查并把失败传回 CI。工具自测与应用测试分别报告。
- 纯发版、纯文档和单个独立模块允许跳过桌面测试。合入工具用已审的两个提交重新分类，再用 CI 的汇总规则核对。模块测试和打包结果另查独立工作流。不能凭标题、类型、标签或发布人的身份省略验证。
- 新增稳定版说明时，取同一 head 中的 `[app]` 版本并用发布脚本的校验器检查说明。只有清单单行版本改动和对应新说明这两份文件时，矩阵无需改写。旧说明的勘误不改变应用版本。
- 合入时还要匹配已审 head。主线推送有独立结果，被取消时追踪包含该提交的替代运行。

## 考虑过的备选方案

只要求 GitHub 上同名的汇总检查通过，无法识别草稿与正式评审的不同覆盖范围。要求所有任务一律成功，又会错误拒绝已核实的跳过项。在 PR 正文堆叠更多勾选项也无法让作者预知未来的批准和执行结果。

## 后果

每条结论可以追溯到对应的代码版本和测试运行。代价是需要查询 GitHub 并在版本变化后复核。工具依赖当前工作流名称和可复用工作流引用，调整这些入口时需同时核验工具和样例。只读结果不能锁住远端状态，也不能替代对评审质量、线程内容和授权的人工判断。

## 验证

运行 `node --test --test-timeout=60000 scripts/ci/desktop-ci/verify-guides.test.mjs scripts/ci/desktop-ci/verify-ci-gate.test.mjs .agents/skills/lithe-code-review/scripts/check-merge.test.mjs`，核对 Skill 入口、相对链接和实际工作流名称，覆盖旧批准、草稿与正式评审同提交、检查期间的新推送、跨运行混用和允许跳过的范围。运行 `node --test --test-timeout=60000 scripts/ci/desktop-ci/detect-release-only.test.mjs scripts/platform-feature-matrix/test-platform-feature-matrix.mjs`，核对真实 Git 树、遗漏版本、无效说明、额外字段和历史勘误。调整 GitHub 查询时再用实际开放 PR 对照原始记录。

## 适用范围

- `CONTRIBUTING.md`
- `.github/pull_request_template.md`
- `.agents/skills/lithe-code-review/SKILL.md`
- `.agents/skills/lithe-code-review/scripts/check-merge.mjs`
- `.github/workflows/desktop-ci.yml`
- `scripts/ci/desktop-ci/verify-guides.test.mjs`
- `scripts/ci/desktop-ci/detect-release-only.mjs`
- `scripts/platform-feature-matrix/verify-platform-feature-matrix-change.mjs`
