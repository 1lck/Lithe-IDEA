# Agent 笔记：随包插件单独构建签名，由维护者手动发布

状态：已实现

## 先说结论

随 Lithe Desktop 预装的插件由 [Official Plugins 工作流](../../../../.github/workflows/official-plugins.yml)构建和签名，结果放进一个草稿 Release。维护者在 GitHub 上点 “Publish release” 后才公开。桌面发版只使用已经发布的包，不再构建或签名插件。

开发者要记住：升级随包插件的版本号并合入 main 后，要先发布草稿，再发桌面版。

## 问题

原来桌面发版自己构建插件。Agent Manager 要编译两次 Rust Core，在 Intel Mac 上需要 30 分钟以上。v0.9.0 的发版就因为这一步超时，后面的打包和发布全部没有执行。插件构建失败时只能重跑桌面发版，而且要等到发版当天才会发现。

## 决策

- **触发**：`module/official-plugins.json` 在 main 上变化时运行。已发布的包和草稿里已有的包不重复构建。
- **构建**：每个插件、每个平台各一个任务。某个任务失败时，用 “Re-run failed jobs” 只重跑它。
- **签名**：私钥只交给签名那一步，那一步不运行插件包里的代码。全部构建成功后才签名。
- **草稿**：签名后的包放进下一个 `official-plugins-N`，同一时间只有一个草稿。草稿没有 Git 标签，桌面发版和用户都下载不到。工作流没有发布草稿的命令，也不修改已发布的 Release。
- **同一版本改了代码**：版本号还没发布时，模块可能继续修改而不升版。手动运行工作流会用当前 main 重新构建所有未发布的包，并替换草稿里的旧包。
- **桌面发版**：第一个任务核对本版登记的每个包都已发布，并把摘要写进 `official-plugins.lock.json`。缺包时列出名单并停止，此时还没有取消其他 CI，也没有占用打包机器。上一稳定版锁过的包如果摘要变了，同样停止。

## 考虑过的备选方案

- **版本号合入后自动公开发布**：少一步操作，但合入 PR 就等于对外发布。维护者选择保留手动发布。
- **用 GitHub Environment 审批发布任务**：需要先改仓库设置，等待审批的运行也有期限。草稿 Release 不需要配置，发布前还能直接下载检查。
- **使用 `native-modules.yml` 的产物**：可以少构建一次。但它在一个任务里依次构建全部模块，Intel Mac 用时接近 60 分钟上限，任何一个模块失败都会挡住其他插件。它继续负责 PR 和 main 上的检查。
- **把模块移到单独的仓库**：Agent Manager 仍使用桌面端的许多内部包，现在还移不出去。

## 后果

桌面发版不再受插件构建耗时和失败的影响。代价是发版多一个前置步骤，桌面发版预检也要求插件已经发布。每发布一次草稿就多一个 `official-plugins-N`，下载时从新到旧逐个查找。

AutoBuild 不受影响，仍在自己的任务里用临时密钥构建插件。

## 验证

- `python3 scripts/ci/common/test_official_plugins.py`（需要 `cryptography`）覆盖只构建未发布的包、手动运行重建草稿、缺包或摘要冲突时停止、草稿流程不改已发布的 Release，以及签名格式。
- `node --test scripts/ci/common/official-plugins.test.mjs` 覆盖按版本和平台选包、换卷查找和摘要校验。

## 适用范围

- `.github/workflows/official-plugins.yml`
- `.github/workflows/desktop-release.yml`
- `scripts/ci/common/official_plugins.py`
- `scripts/ci/common/official-plugins.mjs`
- `module/official-plugins.json`
