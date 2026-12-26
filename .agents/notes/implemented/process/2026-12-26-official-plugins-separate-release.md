# Agent 笔记：随包插件单独构建、签名和发布

状态：已实现

## 先说结论

随 Lithe Desktop 预装的插件由 [Official Plugins 工作流](../../../../.github/workflows/official-plugins.yml)构建、签名，并发布到现有的 `official-plugins-N`。桌面发版只使用已经发布的包，不再构建或签名插件。

开发者要记住：把随包插件的新版本号合入 main，就等于公开发布这个版本。发桌面版前要等它发布完成。

## 问题

原来桌面发版自己构建插件。Agent Manager 要编译两次 Rust Core，在 Intel Mac 上需要 30 分钟以上。v0.9.0 的发版就因为这一步超时，后面的打包和发布全部没有执行。插件构建失败时只能重跑桌面发版，而且要等到发版当天才会发现。

## 决策

- **触发**：`module/official-plugins.json` 在 main 上变化时运行。只构建还没发布的包。手动运行可以重试。
- **构建**：每个插件、每个平台各一个任务。某个任务失败时，用 “Re-run failed jobs” 只重跑它。
- **签名**：私钥只交给签名那一步，那一步不运行插件包里的代码。全部构建成功后才签名。
- **发布**：签名后自动追加到编号最大的现有分卷，不覆盖已有文件。上传中断后重跑，只补还没发布的包。
- **分卷由维护者切换**：工作流不创建 Release。GitHub 限制一个 Release 最多 1000 个文件，放不下时停止并提示，由维护者手动建下一卷。
- **发布后改了代码**：必须升版。同一版本不会重新构建或替换。
- **桌面发版**：第一个任务核对本版登记的每个包都已发布，并把摘要写进 `official-plugins.lock.json`。缺包时列出名单并停止，此时还没有取消其他 CI，也没有占用打包机器。上一稳定版锁过的包如果摘要变了，同样停止。

## 考虑过的备选方案

- **签名后由维护者手动发布**：先后试过草稿 Release（#3565）和手动运行工作流（#3566 的第一版）。草稿每次都会多出一卷，手动运行多一个步骤。维护者要求工作流直接发布到现有分卷。
- **使用 `native-modules.yml` 的产物**：可以少构建一次。但它在一个任务里依次构建全部模块，Intel Mac 用时接近 60 分钟上限，任何一个模块失败都会挡住其他插件。它继续负责 PR 和 main 上的检查。
- **把模块移到单独的仓库**：Agent Manager 仍使用桌面端的许多内部包，现在还移不出去。

## 后果

桌面发版不再受插件构建耗时和失败的影响。代价是合入版本号后不能反悔，有问题只能再升一版。桌面发版预检也要求插件已经发布。

AutoBuild 不受影响，仍在自己的任务里用临时密钥构建插件。

## 验证

- `python3 scripts/ci/common/test_official_plugins.py`（需要 `cryptography`）覆盖只构建未发布的包、只向现有分卷追加、分卷已满或缺少签名包时停止、桌面发版缺包或摘要冲突时停止，以及签名格式。
- `node --test scripts/ci/common/official-plugins.test.mjs` 覆盖按版本和平台选包、换卷查找和摘要校验。

## 适用范围

- `.github/workflows/official-plugins.yml`
- `.github/workflows/desktop-release.yml`
- `scripts/ci/common/official_plugins.py`
- `scripts/ci/common/official-plugins.mjs`
- `module/official-plugins.json`
