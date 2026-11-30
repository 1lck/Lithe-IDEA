# Agent 笔记：轮次交互由 Core 管理，交付确认后才消费输入

状态：已实现

## 先说结论

运行中的补充、下一轮队列、停止和结构化问答，由 Rust Core 的同一个会话状态机管理。桌面端读取 Core 给出的操作可用性并保留编辑草稿，插件负责把通用交互翻译成命令行工具的协议。输入被接收与输入被工具确认是两个不同阶段：停止或交付失败时，不能把用户尚未交付的文字当成已经执行。

## 问题

原生会话已经可以发送提示和流式显示输出，但运行中继续输入的含义不明确。把所有输入都当成新一轮会与当前轮次冲突；仅禁用发送又会让用户无法补充或提前安排下一项任务。

停止与正常完成还可能同时到达。若界面看到完成便启动下一项任务，用户刚按停止后就会继续运行。问答也有同样的交付问题：点击提交后立刻移除问题，后续写入失败就会丢失答案和重试入口。

## 决策

### Core 决定轮次顺序和操作可用性

Core 区分空闲发送、补充当前轮次和下一轮排队。队列按先入先出顺序运行，最多保留八条输入和四 MiB 内容，正在交付的队首也计入限额。正常完成才自动推进；失败或用户停止后暂停剩余队列，用户可以删除或显式继续。

桌面端直接读取 Core 的交互投影，不根据按钮是否忙碌、最后一条输出或本地计时器推测能否发送。停止只预约当前轮次，等待工具真正结束；停止与正常完成竞争时也保留暂停决定。重复停止不能重复启动任务或清空队列。

插件只声明实际具备的能力。补充必须由命令行工具确认，且绑定发起时的轮次；不支持补充的插件仍可以使用 Core 的队列。宿主不按工具名称决定按钮。

### 先预约，再确认交付

补充保留原文和附件，直到插件报告工具接受或拒绝。被拒绝或工具在确认前退出时，Core 发出一次恢复事件；桌面端把原文恢复到草稿，与用户之后输入的内容合并，不覆盖新草稿。

回答提交时先预约问题，确认写入成功才移除问题。交付失败释放预约并保留问题和答案草稿，允许用户重试。轮次结束和插件撤回问题会解除问题的生命周期，旧回答不能作用于下一轮。

例如，用户给任务 A 补充“只改当前文件”，工具拒绝该补充后，正确做法是恢复这句话并显示失败；不要把它静默改成任务 B。用户停止 A 时已排队的 B、C 应保留为暂停，不要在 A 随后上报正常完成时自动运行 B。

### 后台交付不能持有运行时锁

每个会话使用有界、有序的后台交付线程。Core 在锁内预约状态、放入交付任务，然后释放锁，再调用插件后端；不得持有运行时锁调用后端连接。否则后端处理通知时回调 Core，会与引擎的后端锁形成相互等待。

普通发送与停止有有界的传输确认等待。超过等待时长仍由后台交付任务负责最终结果，调用方不得把超时当作未接收而自动重发。交互投影只随交互变化发送，排队正文共享持有，不随每个流式文本事件重复复制。

### 日志只记录负责方的终态

Core 记录补充被拒绝和传输失败的终态，官方插件开发工具包（SDK）把补充处理失败转换成确认报告，避免重复记录同一失败。问答处理失败由 SDK 记录，Core 只释放预约供重试。用户主动取消不记错误；日志不含提示、答案、工具输出或拒绝消息正文。

## 考虑过的备选方案

- **在桌面端排队。** 界面实现更直接，但关闭面板、恢复会话或接入另一客户端时会产生不同的队列规则，也无法原子处理停止与完成竞争，因此由 Core 保存顺序和暂停状态。
- **用普通发送模拟立即补充。** 这会把不支持补充的工具启动成下一轮，或者提前显示尚未接受的输入，因此要求插件声明能力并等工具确认。
- **直接持锁发送通知。** 省去后台交付线程，却会与后端回调形成锁顺序反转，因此使用每会话有界线程，交付错误再按预约标识恢复状态。
- **提交回答即删除表单。** 看起来响应更快，但写入失败时无法重试，因此只在交付确认后消费表单。

## 后果

队列、停止和失败恢复由同一实现保证，桌面端不必重写工具协议。代价是每个活动会话多一个有界交付线程，且界面需要明确显示正在停止、等待确认和队列暂停。

这些改动不增加系统 API 版本，仍在 API-45 的 `agents` 0 内扩展。严格校验保持不变，新插件不能假定旧宿主理解新事件；必须固定包含扩展的 Core 和 SDK 提交后才能交付。当前组件和无头界面的证据不等同于目标平台的原生工具整机验收。

## 验证

Core 的[共享应用 fixture](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/fixtures/agents/turn-interaction-v1.json)依次覆盖排队、补充被拒绝、回答失败重试、正常完成推进、停止与完成竞争。Core 执行动作并核对投影，桌面测试读取同一份 fixture，核对提示显示、草稿只恢复一次及剩余队列暂停。

在指向本次 Core 检出的 `LITHE_CORE_RUST_DIR` 下，运行桌面的定向测试与竞态测试：

```bash
./scripts/desktop/desktop-go.sh test -race -tags dev ./internal/agents ./internal/workbench -run 'TestAgentInteraction|TestApplyAgentBatch|TestTranscript' -count=1 -timeout=120s
```

界面用合成会话覆盖运行、提问、停止和暂停四种状态，生成中英文和明暗主题截图：

```bash
LITHE_VISUAL_OUTPUT_DIR="$PWD/.artifacts/agent-turn-interaction" \
./scripts/desktop/desktop-go.sh test -tags 'dev vivahead lithevisual' ./internal/workbench -run '^TestVisualAgentInteractions$' -count=1 -timeout=120s
```

公共协议还通过 Core 仓库的 `node shared/plugins/scripts/sdk-e2e.mjs` 验证四语 SDK 通信。上述测试只验证通用扩展点；具体工具的协议翻译、日志和原生流程由各插件仓库验证。

## 适用范围

- [Core 会话交互状态机](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/crates/agent-runtime/src/interaction.rs)。
- [Core 插件契约](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/contract/v1/README.md)和[应用边界](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/contracts/application-boundary.md)。
- 桌面桥接 `desktop/internal/agents/`，交互动作和界面 `desktop/internal/workbench/agents_interaction.go`。
- 桌面事件消费 `desktop/internal/workbench/agents.go`。既有对话归约迁入 Core 的独立债务见 [#2552](https://github.com/1lck/Lithe-IDEA/issues/2552)。
