# Agent 笔记：插件最近项目管理的宿主接线

状态：提议中

> 依赖 Core PR [Lithe-IDEA/Lithe-core-rust#269](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/269)（三方法设计）。Core #269 已合入，桌面端 0.8.27 的发布准备把 `PINNED_CORE_REVISION` 升到包含它的 Core main `ea8bf0d7`，Core 从此转发这三个方法。验收标准里“合成插件后端经 Core 路由端到端通过”还没有测试覆盖（现有测试直接调用 handler），补上之后本笔记再移入 `implemented/` 并标为已实现。

## 先说结论

宿主应答插件管理起始页最近项目的三个方法（Core #269，API-05 领域内扩展，不升版）：`recentProjects.list`（读权限）、`recentProjects.edit` 与 `recentProjects.setCapacity`（写权限）。三个 handler 都经窗口现有的 `queueRecent` 历史链路，不直写 `recent-projects.json`；`dryRun` 经 `previewRecent` 只计算，不保存、不发布。窗口侧实现复用 `onWindowAsync`，不再手写投递/通道/等待。合并、排序、去重、按上限裁剪仍由 Core reducer 负责（新增 `Edit` 批量动作），宿主不含工具名分支。

## 问题

维护者否掉了宿主内置的 IDEA 导入（1lck/Lithe-IDEA#2636、PR #2637 已关闭），并把 Core #269 的单一 `importEntries` 只写方法改成读/写/上限三方法：盲写无法预览（导入更近的项目会挤掉用户自己的项目）、用途太窄、上限改不了。宿主接线要跟着改，并复用既有设施而非各写一份。

## 提案

- `pluginservice/hostrecentprojects.go` 注册三个 handler：`decodeStrict` 解码后调 `Workbench` 对应方法，失败经 `hostFailureOf` 映射。方法注册即能力声明，Core 把授权与已注册 handler 求交。
- `Workbench` 接口三方法；`pluginWorkbench` 用 `onWindowAsync` 实现：
  - `list` 在窗口线程读 `a.recent` 与 `a.recentCapacity()`，远程项目只投影 `remote.name`，不返回连接 ID、SSH 指纹、WSL、容器。
  - `edit` 把插件的 operations 原样交给 `core.EditRecentProjects`（Core 校验），非 dryRun 走 `queueRecent(action, save=true)`，dryRun 走 `previewRecent`。
  - `setCapacity` 非 dryRun 写 `settings.RecentProjectCapacity`（等于默认 20 时置 nil）+ `queueSettingsSave` 持久化并发布，再 `queueRecent(Normalize, save=true)` 按新上限裁剪；dryRun 用新上限 `previewRecent`。
- 保留上限存法参照 `EditorTabLimit`（`settings.RecentProjectCapacity *int`，clone 时复制）。`recentCapacity()` 读它；`reduceStoredRecent` 增加 capacity 参数，`queueRecent`/`loadRecent`/`welcomeProjection` 全部用它替换写死的 `0`。上限改动经 settings 与 recent 两条发布到达各窗口，起始页立即刷新。
- 取消语义：操作一旦入队，ctx 取消后调用方拿到取消错误，但合并照样落盘并发布——`onWindowAsync` 的「已开始的工作不会被撤销」语义，接口注释写明。

正确示例：插件 `edit`（upsert + dryRun）预览 `removed`，用户确认后正式 `edit`。不要这样做：handler 直写 `recent-projects.json`；在窗口线程内阻塞等 `queueRecent` 的 done（死锁）；dryRun 走 `queueRecent(save=true)` 而落盘。

## 考虑过的备选方案

- handler 直接调 `reduceStoredRecent` 绕过队列：绕过窗口内存历史顺序与刷新，拒绝。
- 每个方法手写「投递窗口线程 + 通道 + 等待」：`onWindowAsync` 已做且用 `sync.Once` 保护 finish，复用，拒绝各写一份。
- 上限存独立文件：参照 `EditorTabLimit` 存 settings 更一致，且复用 settings 发布，拒绝另起存储。

## 验收标准

- `TestRecentProjects*`（handler 转发、未知字段拒绝、窗口失败映射、读写方法级授权）与 `TestPluginRecentProjects*`（远程脱敏、edit 原子/dryRun 不落盘、setCapacity 裁剪未置顶保留置顶并持久化、取消）通过。
- Core #269 合入、pin 升级后，合成插件后端经 Core 路由端到端通过；真实插件在插件仓库验收。
- `verify-platform-feature-matrix.sh`、`verify-agent-notes.sh` 通过。

## 风险

- `ea8bf0d7` 之前的 Core 不转发三方法，handler 永不触发；固定版本已升到 `ea8bf0d7`，但单测不经过 Core 路由，经 Core 路由的端到端测试仍待补。
- `setCapacity` 同时写 settings 与 recent 两个文件，两条发布独立；窗口重载顺序不影响最终一致（recent  watcher 与 settings watcher 各自刷新）。

## 适用范围

- `desktop/internal/pluginservice/hostrecentprojects.go`
- `desktop/internal/pluginservice/hostsurface.go`
- `desktop/internal/workbench/pluginworkbench.go`
- `desktop/internal/workbench/recent_store.go`
- `shared/platform-feature-matrix/features/plugin-recent-projects-import.json`