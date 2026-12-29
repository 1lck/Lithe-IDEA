# Agent 笔记：插件清单刷新时切换到当前版本的后台

状态：已实现

## 先说结论

手动更新插件后，工作台在发布新版贡献清单之前，先把正在运行的旧版后台替换为 Core 选中的当前版本。未使用的插件仍然按需启动，同版本刷新不会重启后台。后台拥有的原生 Agent 会话随旧后台结束，用户需要重新打开或恢复会话；自动更新仍暂存到下次启动，不触发本次切换。

## 问题

插件包已经更新，设置页和 Agent 清单也已经显示新版，但新会话仍可能交给旧后台处理。旧后台不认识新增的函数或上报字段时，界面就会缺少新能力，单纯新建会话无法恢复。

最早的 Viva 插件后台实现（#1799）按插件 ID 复用进程。#2193 为工具链查询增加了指定版本的替换路径，但一般函数调用和 Agent 入口仍沿用不指定版本的复用。手动安装完成后只刷新贡献清单，未把磁盘上的版本变更交给后台进程适配器，因此两套版本长期并存。

## 决策

版本选择继续由 Rust Core 的 `plugins.installed.select` 完成。Go 平台适配器只比较已经选定的版本和实际运行进程的身份，执行进程替换，不增加版本排序或插件专属规则。

工作台的插件清单刷新在后台任务中调用 `Service.RefreshBackends`，复用同一次读取的已安装清单快照（一次操作内共享的只读清单）。只有后台已运行且版本改变，或已有启动尚未完成时，才进入已有的串行启动入口；相同版本和未运行的插件直接跳过。普通函数调用继续从内存取得会话，不增加每次调用都扫描安装目录的开销。

替换先重新确认目标仍是当前安装版本，再请求旧后台停止、唤醒 Core 的事件等待，取消服务循环，并等待原生进程销毁后发布新后台。迟到的旧清单请求不能停掉新版进程，取消发生在替换之前时保留原会话。刷新失败由工作台记录 `plugin_backend_refresh` 操作下的后台失败事件。

旧后台创建的工作区注册会随会话释放。新版后台持有工作区权限时，刷新等待它初始化完成，再通过已有的工作区通知入口重放最新修订；该入口按会话和修订去重，所以同版本刷新不重复通知，也不把初始化前丢失的通知当作已经送达。

正确做法：安装新版、读取 Core 选定的清单、刷新活动后台，再发布新的工具窗口和 Agent 目录。不要只更新目录后继续按插件 ID 返回旧进程，也不要在每次输入或函数调用时重新遍历全部插件目录。

## 考虑过的备选方案

- 每次 `EnsureBackend` 都读取全部安装版本：能发现磁盘变化，但把目录扫描、清单读取和 Core 查询加入所有普通函数调用，故不采用。
- 更新任何插件时停止全部后台：会结束无关插件的 Agent、订阅和窗口资源，故只替换版本发生变化的活动后台。
- 只在 Agent 启动入口修复：插件页面和其他后台函数仍会访问旧版本，故修在通用插件清单刷新边界。
- 自动更新也立即切换：会在用户未发起更新操作时结束正在使用的会话，故保留现有暂存和下次启动激活机制。

## 后果

新版贡献目录和运行后台能够在一次刷新后保持一致，不新增轮询或长期缓存。常驻数据结构没有增加；刷新只遍历本次已经读取的清单，替换代价由发生版本变化的活动后台承担。

手动更新会结束被替换后台所拥有的原生 Agent 会话及订阅；Core 已有的后台结束处理负责结束 CLI 并回报状态，不把旧会话转交给新进程。停止或启动失败会记录诊断，不能把“包已安装”当作“后台已可用”。

没有新增可写路径。插件包保持只读；新版后台继续使用插件数据根下已有的 `.state/<插件 ID>/<版本>`，日志使用本次应用日志会话目录，不写 app bundle 或 Windows 安装目录，不改变代码签名和增量补丁基线。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/workbench -run '^TestPluginReloadReplacesUpdatedBackendBeforeFunctionDiscovery$' -count=1`：先在修复前复现刷新后仍得到旧版函数，修复后发现新版函数；受控后台要求旧会话销毁后才能创建新版，并检查同版本刷新不重启。另先复现新版后台遗漏工作区通知，再验证初始化后重放一次，同版本刷新不重复通知。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginservice -run '^TestRefreshBackendsUsesCurrentVersionAndPreservesReplacementOnStaleRefresh$' -count=1`：真实 Core 启动测试二进制扮演的合成后台，验证按需启动、旧进程销毁、同版本复用、迟到快照和取消隔离。
- `./scripts/desktop/desktop-go.sh test -race ./internal/pluginservice ./internal/workbench -run '^Test(RefreshBackends|PluginReloadReplacesUpdatedBackend|ToolchainProvider|StopAllWakes)' -count=1`：检查已有工具链替换与停止路径没有回归。
- `./scripts/desktop/verify/verify-runtime-bundle-immutability.sh`、`./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh` 和 `./scripts/agent-notes/verify-agent-notes.sh`。
- macOS 已执行合成后台与工作台回归；这些测试不等于实际插件原生界面验收。Windows 尚未执行，保留功能矩阵的待验证状态。

## 适用范围

- `desktop/internal/pluginservice/backendhost.go`
- `desktop/internal/workbench/plugins.go`
- `desktop/internal/pluginservice/backendhost_update_test.go`
- `desktop/internal/workbench/plugin_backend_update_test.go`
- `shared/platform-feature-matrix/features/plugin-functions.json`
