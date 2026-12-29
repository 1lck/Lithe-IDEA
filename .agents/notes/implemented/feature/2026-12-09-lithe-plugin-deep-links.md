# Agent 笔记：lithe:// 链接只打开插件详情

状态：已实现

## 先说结论

Lithe 注册了 `lithe://` 链接协议（URL scheme，系统把这类链接交给哪个程序打开的登记）。目前只有一种链接：`lithe://plugins/<插件 ID>`，官网插件页的“在 Lithe 中打开”就用它。点开后 Lithe 启动或来到前台，设置窗口打开到“插件市场”，切到 Lithe Store 仓库并选中这个插件；**只显示详情，不会自动安装**。链接的格式由 Core 判断，桌面端每条入口都重新交给 Core 解析。

## 问题

官网要能把访客直接带到某个插件的安装页面。网页能做的只有打开一个链接，所以 Lithe 必须接管某种链接，并且在三种情况下都能接住：Lithe 没在运行、已经在运行、从终端 `lithe` 命令传入。

链接可以由任何网页、任何程序发起，所以它是不可信输入。如果链接能触发安装，任何网页都能让用户装上插件。

## 决策

- **只开放一种链接，只做显示。** `lithe://plugins/<插件 ID>` 打开插件市场上这个插件的详情。安装、更新仍要用户在详情里点按钮，和平时一样经过插件信任确认。链接不带任何参数；带查询串、片段、多余路径或其他主机名（如 `lithe://settings/...`）的链接一律拒绝，并提示“打开失败”。
- **解析在 Core。** Core 的 `application.cli.planLaunch` 把这种参数规划成 `action=link`，返回 `link{kind, pluginID, href}`，`href` 是规范化后的链接（大小写统一、去掉结尾斜杠）。插件 ID 的合法性用 Core 的插件 ID 规则判断。`--` 之后的参数仍是路径，不当链接。见 Lithe-IDEA/Lithe-core-rust#308 和 `rust/contracts/rust-core-api.md`。
- **三条入口，都再交给 Core 一次。**
  - macOS：系统用“打开 URL”事件把链接交给应用，冷启动和运行中都一样。Viva 的 `application.OnOpenURL` 会把启动阶段到达的事件排队，窗口就绪后交给当前标签的 `receiveSystemLink`。它只接受 Core 规划成链接的参数，别的一律拒绝。
  - Windows 和 Linux：系统用链接作为参数启动程序（NSIS 注册的命令是 `"%1"`，Linux 桌面文件是 `%U`）。`main` 交给 Core 规划；能交接时只交出规范化后的 `href`（`cli.HandOffArgs`），运行副本走和路径交接相同的 `LaunchInbox`，再经 Core 规划一次；不能交接时，新进程把链接放进 `Options.Link`，窗口就绪后打开。
  - 终端：`lithe lithe://plugins/<ID>` 和 Windows/Linux 的系统启动是同一条路；`--cli` 让启动器另起进程，和打开路径一样。
- **固定打开 Lithe Store 仓库。** 链接里的插件 ID 是官网列出的插件，官网的数据来自 Lithe Store，所以链接总是切到插件市场的第一个仓库（`linkedSource`），并清空搜索框，让列表滚动到这个插件。
- **商店里没有这个插件时明说。** 平时刷新后找不到原来选中的插件，会改选第一个插件；链接选中的插件不这样做，而是保留选中，详情区显示“插件市场里没有 <ID>”（`desktop.marketplace.linkedPluginMissing`）。否则用户会以为看到的就是链接里的插件。
- **URL scheme 在打包时写入。** `desktop/viva.toml` 的 `url_schemes = ["lithe"]` 由 Viva 写进 macOS 的 Info.plist、NSIS 安装脚本和 Linux 桌面文件，运行时不改安装目录。
- **日志。** 系统链接和启动时带的链接记 `app.action.performed`，`action=app.launch.link`、`surface=launch`；交接来的链接仍记 `app.launch.handOff`。链接被拒绝时记 `app.notification.operation_failed`（`operation=launch_handoff`），并在当前标签提示。

正确做法：以后要加新的链接（比如打开某个设置页），先在 Core 的 `lithe_link` 里加一种 `kind` 和它的校验，再在桌面端 `openLink` 里加一个分支。

不要这样做：在桌面端自己用字符串前缀判断 `lithe://`，或让链接直接调用安装、启用、修改设置等会改变状态的操作。前者让各平台规则分叉；后者把“点一个网页链接”变成“未经确认改变用户环境”。

## 考虑过的备选方案

- **链接直接安装插件。** 官网少一次点击，但任何网页都能触发安装，绕过了插件市场里的安装确认。否决。
- **链接带仓库参数（如 `?source=official`）。** 能打开任意仓库的插件，但官网只列 Lithe Store 的插件，多一个参数就多一种要校验、要测的输入。以后真有需要，再加新的 `kind`，不放宽现有格式。
- **桌面端自己解析链接。** 少一次 Core 调用，但 Windows、Linux 的启动参数和 macOS 的事件会各写一套解析，规则容易分叉；也绕开了 Core 已有的插件 ID 校验。否决。
- **找不到插件时退回第一个插件。** 和平时刷新一致，但用户会以为看到的就是链接里的插件。否决，改为明确提示。

## 后果

- 收益：官网插件页可以一键带用户到 Lithe 里的安装位置；三种启动方式行为一致；链接不能改变用户环境。
- 代价：多了一个系统级入口，每加一种链接都要同时改 Core 规则、fixture 和桌面端。
- 代价：官网只有在包含这个功能的稳定版发布后，才能显示“在 Lithe 中打开”按钮（官网 `site.config.json` 的 `deepLink`）。旧版本没有注册 scheme，点了没有反应。
- 限制：两个平台都还没有在安装包上做过原生点击验收，见功能矩阵 `lithe-deep-links`。

## 验证

```bash
LITHE_CORE_RUST_DIR=<Core 检出> scripts/desktop/desktop-go.sh test ./internal/cli ./internal/core -run 'TestHandOffArgs|TestCLISharedFixture'
LITHE_CORE_RUST_DIR=<Core 检出> scripts/desktop/desktop-go.sh test ./internal/settingswindow -run TestMarketplaceLink
LITHE_CORE_RUST_DIR=<Core 检出> scripts/desktop/desktop-go.sh test ./internal/workbench -run TestLitheLinksOpenThePluginListing
./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh
```

`desktop-go.sh` 要在 `desktop/` 目录下运行。原生验收步骤见功能矩阵 `shared/platform-feature-matrix/features/lithe-deep-links.json`。

## 适用范围

- `desktop/viva.toml`
- `desktop/cmd/lithe/main.go`
- `desktop/internal/cli/launch.go`
- `desktop/internal/core/cli.go`
- `desktop/internal/workbench/launch_handoff.go`
- `desktop/internal/workbench/settings.go`
- `desktop/internal/settingswindow/marketplace_model.go`
- `desktop/internal/settingswindow/marketplace_view.go`
- 相关决策：[再次启动交给已在运行的 Lithe](2026-11-30-cli-launch-hands-off-to-running-copy.md)
