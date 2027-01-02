# Agent 笔记：通过可卸载的 IDE MCP 模块向外部助手开放当前项目

状态：已实现

## 先说结论

外部编程助手通过模型上下文协议（MCP）连接当前项目。独立的 Go 模块 `module/ide-mcp` 拥有连接、设置、授权和客户端协议，作为可选官方模块（`defaultBundled: false, optional: true`）通过官方发布流水线签名并进入内置官方目录供用户按需安装、卸载与重装，不在首次启动时预装。启用连接时模块通过通用租约方法 `lithe/host/workspace/retain` 在宿主保持非被动资源，使后台进程在项目打开期间不受 5 分钟空闲回收影响；禁用、关闭项目或卸载时自动释放。模块现已完整提供 17 个工作流工具，涵盖构建/运行/输出（11 个）以及编译诊断（含超过 5 秒执行的按 `operationID` 错误取回）、单文件改动核验和代码导航/符号查询（6 个），所有投影与证据状态机规则均由 Rust Core 的 `plugins.workflow` 单一实现。

## 问题

[桌面 #3662](https://github.com/1lck/Lithe-IDEA/issues/3662) 涉及两个生命周期。用户想随时卸载外部连接，构建任务、编辑器文档和语言服务却必须继续工作。原先桌面端在打包时嵌入专用程序，Core 还要保存工具清单、处理连接和请求队列。此外，仅在模块进程内持有回环监听器会被宿主默认的 5 分钟后端空闲回收策略终止；而未标记 `optional` 的非预装官方模块会被 `official-plugins.yml` 跳过，导致升级后的用户无处安装。

## 决策

- **可选官方模块分发（#3689）**：`module/official-plugins.json` 为 `dev.lithe.ide-mcp` 保留 `"defaultBundled": false` 并新增 `"optional": true`（与 `defaultBundled`、`updateOnly` 互斥）。`official_plugins.py`、`official-plugins.mjs` 和 `bundle-plugins` 一同构建、签名、发布并打包该模块的元数据与归档；桌面端 `InstallBundled()` 对 `Optional` 条目永不自动预装，`BundledCatalog()` 则将其展示在“设置 › 插件 › 官方”目录中，支持 Stable、AutoBuild 与离线环境一键安装、卸载和重装。
- **连接与授权边界**：设置页和标准输入输出客户端共用包内程序。后端只监听本机回环地址，按当前项目持有独占锁。凭据只放在宿主分配的插件私有状态目录，关闭项目即撤销。复制的配置只指向程序和描述文件。重开项目需要重新授权。
- **5 分钟空闲回收保护**：宿主新增通用方法 `lithe/host/workspace/retain`（复用已有 `workspace.metadata` 权限，每会话每工作区上下文上限 1 个非被动 `hostResource`），并由既有 `lithe/host/subscriptions/dispose` 释放；同时在已校验的插件宿主调用处刷新 `session.touch()`。启用连接时模块申请工作区租约，关掉设置页后空闲超过 5 分钟仍保持存活；关闭连接、关闭项目或卸载插件时租约自动释放，恢复正常回收。宿主不写任何针对 `ide-mcp` 的特例。
- **权限与作用域校验**：Core 按方法检查清单权限和参数。桌面端检查调用会话、项目身份、代次和信任，经过等待后再次检查。模块再落实用户对当前助手的授权。修改选项与执行代码分别控制，默认关闭。切换授权仅取消写/执行类在途调用并返回 `PERMISSION_DENIED`，不中断并发只读查询；工作区关闭才返回 `WORKSPACE_CLOSED`。
- **分步演进与完整工具集**：第一步（#3705 / Core #461）落地独立可卸载模块与原有 11 个工作流工具（`lithe_project_inspect`、`lithe_build_{inspect,reload,configure,execute}`、`lithe_run_{list,start,restart}`、`lithe_operations_list`、`lithe_operation_{output,stop}`）。第二步在同模块补齐 6 个低 Token 查询与编译核验工具（`lithe_diagnostics` 含可选 `operationID`、`lithe_check_changes`、`lithe_definition`、`lithe_references`、`lithe_symbols`、`lithe_outline`），桌面端同步注册 `diagnostics/read`、`diagnostics/checkDocument`、`symbols/query` 三个通用宿主方法并保留单次执行的结构化编译诊断（`prepareRun` 与声明式构建失败解码）。
- **工作区结果全部由 Core 计算（#3685）**：桌面端只采集受权工作区的不可变快照、诊断与语言服务原始项，并在窗口线程外调用 Rust Core 的 `plugins.workflow`（Core #461 与 #460）：执行等待策略（`workspaceExecutionWait`）、构建分节分页（`workspaceBuildPage`）、控制台游标分页与倒序筛选（`workspaceOutputWindow` / `workspaceOutputPage` / `workspaceOutputFilter`）、诊断与代码查询投影（`workspaceQueryProject`）以及单文件严格核验状态机（`workspaceDocumentCheck`）。`workspaceDocumentCheck` 仅在磁盘一致、文档版本与诊断版本匹配、无进行中同步/构建且无截断/无效丢弃项时才允许返回 `clean`（`verified: true`），绝不以空快照或截断结果误报编译通过。
- **撤销与重试**：标准输入输出客户端用独立的本机连接感知后端退出，外部助手保持输入管道打开时也能释放程序文件。关闭时先撤销本机访问。租约释放失败时保留订阅 ID，在下次启用前重试幂等释放，避免重复申请被宿主拒绝。

### 正确做法

任何需要按工作区持有后台监听或桥接服务的插件，都在用户开启服务时调用 `lithe/host/workspace/retain`，关闭服务时调用 `lithe/host/subscriptions/dispose`，关闭项目后由宿主 `releaseContext` 自动收回租约。

### 不要这样做

让客户端传入任意宿主方法或进程命令会绕过工具授权。按路径寻找重新打开的项目会使旧请求影响新项目。不要在宿主空闲回收逻辑中硬编码插件 ID。

## 考虑过的备选方案

### 保留内置程序

可以兼容旧的客户端配置，但每个桌面包仍需携带专用程序。用户卸载插件后也无法移除这部分功能。采用显式重新复制配置，不改写外部客户端文件。

### 合并到 Agent Manager

这能复用助手管理界面，却让仅使用外部助手的用户必须安装整个模块。会话搜索和工作区授权的对象也不同。两套模块分别安装，互不读取会话和凭据。

### 仅在线拉取 `Plugins/marketplace/index.json` 而不内置可选归档

可以减少约 2–3 MB 桌面安装包体积，但 AutoBuild 通道明确跳过远端官方索引，完全依赖 `BundledCatalog()`，且需要合并后二次手动发布与索引 PR 才能让升级用户看到入口。先通过 `optional: true` 复用既有签名与内置官方目录机制，后续如出现大型可选模块再按需扩展在线索引。

## 后果

用户可以按需安装和彻底移除 IDE MCP，且开启连接后关闭设置页长时空闲不会断连。代价是桌面包携带约 2–3 MB 的可选模块归档（版本不变时增量更新不重复传输），且旧版客户端需重新复制配置。

## 验证

- 在模块目录运行 `bash scripts/build/ci.sh` 与 `go test -race ./...`：授权组合测试覆盖原有 11 个工具的全部读写/配置/执行授权组合、授权切换与关闭隔离、`workspace/retain` 与 `subscriptions/dispose` 租约生命周期；打包测试启动实际后端和复制出的客户端命令，验证按能力发现、撤权、卸载重装恢复和包内文件不变。
- 运行 `python3 -B scripts/ci/common/test_official_plugins.py`、`node --test scripts/ci/common/official-plugins.test.mjs` 与 `desktop/cmd/bundle-plugins` / `desktop/internal/pluginservice` 测试，验证 `optional: true` 纳入官方发布与目录、启动绝不预装、安装/卸载/重装完整闭环。
- 在桌面端运行 `TestWorkspaceRetainSurvivesIdleReclaimAndReleasesOnDisposeOrClose`（真实 `BackendSession.checkIdle()` 路径）及 `TestWorkspaceAction*` / `TestIDE*` 套件，验证构建分页、输出过滤、游标失效、超过空闲超时无调用仍存活、释放租约与关闭项目后正常回收。

## 适用范围

- `module/ide-mcp/`
- `module/official-plugins.json`
- `scripts/ci/common/official_plugins.py`
- `scripts/ci/common/official-plugins.mjs`
- `desktop/cmd/bundle-plugins/`
- `desktop/internal/pluginservice/bundled.go`
- `desktop/internal/pluginservice/hostmethods.go`
- `desktop/internal/pluginservice/hostresources.go`
- `desktop/internal/pluginservice/hostworkspacequeries.go`
- `desktop/internal/workbench/workspace_action_dispatch.go`
