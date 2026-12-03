# Agent 笔记：插件最近项目导入的宿主接线

状态：已实现

## 先说结论

宿主应答插件的 `lithe/host/workspace/recentProjects.importEntries`（Core PR [Lithe-IDEA/Lithe-core-rust#269](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/269)，API-05 领域内扩展，不升版）：handler 把条目交给窗口的 `ImportRecentProjects`，后者经既有历史队列 `queueRecent` 合并、保存并发布，handler 在调用方 goroutine 等待结果。宿主不含任何来源工具知识——IDEA、VS Code 等格式解析都在插件后端。欢迎页没有新增入口；迁移插件用自己的命令和消息 UI 发起导入。

## 问题

维护者否掉了宿主内置的 IDEA 最近项目导入（1lck/Lithe-IDEA#2636、PR #2637 已关闭）：欢迎页保持聚焦，工具格式兼容维护成本与使用频率不匹配。改为插件路线后，契约缺一个把规范化条目并入宿主最近项目列表的公共方法；Core 侧补方法，宿主侧补执行。宿主执行必须复用窗口自己的历史链路，否则插件写入会绕过文件锁、跨窗口发布和内存历史的一致性。

## 决策

- `pluginservice` 注册 `handleImportRecentProjects`：`decodeStrict` 解码 `{entries}`（Core 已校验形状与限额），调 `Workbench.ImportRecentProjects`，失败经 `hostFailureOf` 映射。方法注册即能力声明：Core 把授权与已注册 handler 求交，未注册不广告。
- `Workbench` 接口新增 `ImportRecentProjects(ctx, entries) (added/removed, error)`，`pluginWorkbench` 实现：post 到窗口线程排队 `queueRecent(core.ImportRecentEntries(...), save=true, done)`，done 回调把结果送入通道；调用方 goroutine select 等待或 ctx 取消。**不得在窗口线程内阻塞等待 done**——done 本身投递到窗口线程，会死锁。
- 合并语义全部来自 Core reducer：已列出路径保留较新时间、容量裁剪、`added`/`removed` 计算。宿主不做第二份合并规则。
- 列表是应用全局的，请求不带工作区上下文；欢迎页（无项目）与工作台共用同一队列。

正确示例：插件送来 `/projects/atlas@1000`，窗口已列 `@5000`，合并保留 5000，`added` 不含它。不要这样做：handler 直接写 `recent-projects.json`，或在 `onWindow` 的 fn 里阻塞等 `queueRecent` 的 done。

## 考虑过的备选方案

- handler 直接调 `reduceStoredRecent` 绕过队列：文件锁虽能串行化磁盘写入，但绕过窗口内存历史的顺序与刷新，欢迎页可能显示旧列表，拒绝。
- 在 `onWindow` 内同步等待合并：done 投递回同一窗口线程，死锁，拒绝。
- 宿主内置 IDEA 解析（原 PR #2637 方案）：维护者已否，工具知识归插件，拒绝。

## 后果

插件获得通用导入通道，第二个工具（VS Code 等）接入零宿主改动。代价：宿主 PR 依赖 Core #269 合入并升 `PINNED_CORE_REVISION`；旧 pin 的 Core 不转发该方法，handler 永不触发（单元测试不受影响，因不经过 Core 路由）。真实插件端到端在插件仓库验证。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/pluginservice -run TestImportRecentProjects`：handler 转发、未知字段拒绝、窗口失败映射、方法级授权。
- `scripts/desktop/desktop-go.sh test ./internal/workbench -run TestPluginImportRecentProjects`：经历史队列合并、较新时间保留、存储与欢迎页刷新、取消。
- 本地用 `LITHE_CORE_RUST_DIR` 指向含 #269 的 Core 检出运行；CI 在 pin 升级后覆盖完整路由。
- `./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh`、`./scripts/agent-notes/verify-agent-notes.sh`。

## 适用范围

- `desktop/internal/pluginservice/hostrecentprojects.go`
- `desktop/internal/pluginservice/hostsurface.go`
- `desktop/internal/workbench/pluginworkbench.go`
- `shared/platform-feature-matrix/features/plugin-recent-projects-import.json`