# 跨平台功能矩阵

[查看 main 的在线矩阵](https://1lck.github.io/Lithe-IDEA/platform-feature-matrix/)。核对页面上的提交 SHA。查看 PR 对应的快照请下载 **Verify Platform Feature Matrix** 运行摘要中的 artifact（保留 14 天）或在该提交本地生成。Pages 在桌面发版成功、手动触发或每六小时检查发现变化后更新。

## 更新宿主能力

1. 什么时候要更新，以及小改动怎样处理门禁，见[验证与交付](../../.agents/skills/develop-lithe/references/verification.md#功能矩阵)。每个可独立验收的宿主能力在 [features](../../shared/platform-feature-matrix/features/) 下拥有一个稳定的 `<id>.json`。插件独有能力由插件仓库记录。
2. 参照相邻条目填写分组、能力、负责人和验证步骤。分别为 `macos`、`windows`、`linux` 填写 `implementationStatus`、`verificationStatus` 和 `evidence`。代码已接入但未运行时保留 `implemented` 和 `pending`，只在完成实际验证后写 `verified`。状态含义以 [metadata.json](../../shared/platform-feature-matrix/metadata.json) 为准。
3. 在仓库根目录校验记录与路径，生成需要的阅读视图。只提交源记录，生成的 HTML、Markdown、CSV 和汇总 JSON 留在 `.artifacts/platform-feature-matrix/`。

```sh
./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh
node scripts/platform-feature-matrix/generate-platform-feature-matrix.mjs
```

## 核对 PR

- [差异检查](../../scripts/platform-feature-matrix/verify-platform-feature-matrix-change.mjs)读取两棵提交树，不包含未提交工作。它只能确定是否有实质条目变化。评审人须核实条目与本次行为对应，并检查三平台证据。
- 发版准备只有一行应用版本与对应的新说明时，脚本复用 [Desktop CI 分类器](../../scripts/ci/desktop-ci/detect-release-only.mjs)核对两份文件，不要求虚构功能变化。单改版本、混入其他文件或改变其他清单字段均按普通改动检查。
- [独立工作流](../../.github/workflows/verify-platform-feature-matrix.yml)面向 `main` 的 PR 与 push，忽略仅涉及 `docs/**`、`**/*.md` 或 `LICENSE*` 的改动，支持手动运行。符合路径条件时，增删标签会重跑 PR 检查。
- [Desktop CI](../../.github/workflows/desktop-ci.yml) 的格式与脚本作业还会校验源记录，在 PR 上执行同一个差异检查。增删 `matrix-exempt` 不会触发新的 Desktop CI。确认使用了包含正确标签和提交的事件后再判定结果，不要把独立工作流的成功当作先前失败已消除。
