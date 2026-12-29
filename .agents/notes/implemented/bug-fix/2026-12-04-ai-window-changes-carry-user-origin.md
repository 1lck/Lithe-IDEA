# Agent 笔记：AI 管理窗口的每次修改都要标明是用户自己的操作

状态：已实现

## 先说结论

Core 只接受“用户自己的操作”发来的修改：资源库保存、对 Agent 配置的修改、技能导入与移除、供应商和模型的修改、恢复备份，都要求请求带 `origin.source=user`，否则以 `agentLibrary.userActionRequired` 拒绝。AI 管理窗口之前发出的修改都不带来源，在真实应用里全部被拒。现在窗口的两个修改入口（`Model.changeExpecting` 和 `providersModel.runMany`）用 `userAction` 给请求标上来源；测试用的假 Core 和真 Core 一样拒绝没有来源的修改。以后给窗口加新的修改，必须走这两个入口之一，或者自己用 `userAction` 包上下文。

## 问题

“来源”（origin）是桌面端随每个请求发给 Core 的一段说明：这个请求属于哪一次用户操作（`operation`）、由哪个入口触发（`trigger`）。Core 用它把一次操作引起的所有请求记在同一个操作下，也用它区分用户点出来的修改和后台刷新：插件和后台任务不能替用户改资源库或 Agent 的配置文件。

AI 管理窗口的读取和修改都用窗口自己的 `context.Background()` 派生的上下文，没有来源，Core 把它当作 `unknown`。资源库页的开关、保存、导入，Agent 页和供应商页的模型、供应商修改，都会在 Core 那里以 `agentLibrary.userActionRequired` 失败。窗口的单元测试用假 Core，假 Core 不检查来源，所以测试一直通过；工作台的集成测试 `TestAgentLibraryLeavesInstalledPackageUnchanged` 自己给上下文加了来源，也没有暴露这个问题。

## 决策

- `aiwindow.userAction(ctx, operation)` 给上下文加上一次新的用户操作，`trigger` 是 `aiWindow.` 加上修改的名称（例如 `aiWindow.agentLibrary.save`）。每次修改一个新的操作，同一次修改里的多个请求（先保存资源库，再逐个 Agent 写入）共用这一个。
- 资源库的修改都经过 `Model.changeExpecting`，供应商、模型和恢复都经过 `providersModel.runMany`，来源在这两处加上。窗口的读取不加来源。
- 测试里的 `fakeSource` 在每个修改方法开头调用 `userOnly`，没有来源就像 Core 一样拒绝，并且不记录这次调用。以后新增修改方法时也要先调用它。

## 考虑过的备选方案

- 让 `agents.Client` 给所有请求都加用户来源。这样后台刷新也会被当作用户操作，Core 的这条保护就形同虚设。
- 让 Core 把没有来源的请求当作用户操作。这会放开插件和后台请求，Core 是有意拒绝的。
- 在每个调用点各自加来源。调用点有二十多处，以后新增修改容易漏，集中在两个入口更不容易再犯。

## 后果

收益：AI 管理窗口的修改在真实应用里能写进去；Core 的日志能把一次修改引起的请求归到同一个操作下。

代价：新的修改如果不走这两个入口，需要自己调用 `userAction`；假 Core 会让漏掉来源的测试失败。

## 验证

```bash
./module/agent-manager/scripts/go.sh test -tags dev ./internal/aiwindow/ -run 'TestChangesAreTheUsersOwnActions' -count=1
```

去掉两个入口里的 `userAction` 后，`./internal/aiwindow/` 有 25 个测试失败（修改被假 Core 以 `agentLibrary.userActionRequired` 拒绝）。

## 适用范围

- `module/agent-manager/internal/aiwindow/model.go`
- `module/agent-manager/internal/aiwindow/library.go`
- `module/agent-manager/internal/aiwindow/providers.go`
- `module/agent-manager/internal/aiwindow/fixture_test.go`
- `module/agent-manager/internal/aiwindow/origin_test.go`
