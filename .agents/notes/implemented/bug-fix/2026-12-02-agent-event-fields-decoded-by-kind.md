# Agent 笔记：Agent 会话事件里同名不同义的字段按事件种类解码

状态：已实现

## 先说结论

Core 发给桌面端的 Agent 会话事件有十几种，桌面端用同一个平铺结构 `agents.Event` 接收全部种类。两种事件用了同一个字段名、类型却不同时，Go 会让整批 `agents.waitEvents` 解码失败，窗口里所有 Agent 会话都停止更新。`Event.UnmarshalJSON` 现在只在 `interactionState` 事件里把 `steering` 和 `questions` 当作交互状态解码。以后给 `Event` 加字段前，先在 Core 的事件定义里查这个字段名有没有被别的事件用成另一种类型。

## 问题

[#2614](https://github.com/1lck/Lithe-IDEA/issues/2614)：插件后端上报 `interactionCapabilities`（`steering`、`questions` 是布尔值）之后，所有 Agent 会话不再显示回复，恢复的历史对话也没有模型和审批模式选择器。

`Event` 内嵌了 `InteractionState`，它按 `interactionState` 事件的形状把 `steering` 声明成一条输入、把 `questions` 声明成提问请求的列表。Core 会把插件上报的每个事件原样放进事件队列，于是布尔值撞上了这两个字段。解码失败后读取位置不前进，下一次读到的还是同一批事件，每秒失败一次，直到重启应用。`questionRequested` 事件的 `questions` 是一次提问里的问题列表，形状也不同，之前只是碰巧能解码成一份没人读取的错误数据。

## 决策

- `Event` 保持一个平铺结构，测试和工作台里按字面量构造事件的写法不变。
- `Event.UnmarshalJSON` 先把 `steering` 和 `questions` 接成原始 JSON，其余字段照常解码；只有 `kind` 是 `interactionState` 时才把这两段解码进 `InteractionState`。其他事件里的这两个字段被忽略，桌面端的可用操作本来就只读 Core 算好的 `interactionState`。
- 新增一种事件，或给已有事件加字段时：字段名在 `Event` 里已经存在而类型不同，就在 `UnmarshalJSON` 里按种类分开，并在 `TestWaitEventsDecodesEventsThatReuseInteractionFieldNames` 的那批事件里加上它。

## 考虑过的备选方案

- 把 `Event` 拆成每种事件一个类型。这是更彻底的做法，但归约事件的逻辑计划整体迁入 Core（[#2552](https://github.com/1lck/Lithe-IDEA/issues/2552)），在桌面端先拆一遍会和那次迁移重复，也超出一次缺陷修复的范围。
- 让 Core 不把 `interactionCapabilities` 放进事件队列。桌面端确实用不到它，但这样改的是 Core 的事件流，桌面端的同名字段冲突仍在，下一种事件还会撞上。

## 后果

收益：一种事件的字段形状不再影响其他事件的解码，回归测试用 Core 实际发出的 JSON 覆盖了这条路径。

代价：`Event` 的解码多了一处要手工维护的按种类分支。一个事件解码失败仍然会让整批失败、界面没有提示，这个问题在 [#2615](https://github.com/1lck/Lithe-IDEA/issues/2615) 跟踪。

## 验证

```bash
./module/agent-manager/scripts/go.sh test -race ./internal/agents -run TestWaitEventsDecodesEventsThatReuseInteractionFieldNames -count=1
```

去掉 `Event.UnmarshalJSON` 后，这个测试以 `cannot unmarshal bool into Go struct field EventBatch.events.0.event.steering` 失败。

## 适用范围

- `module/agent-manager/internal/agents/types.go`
- `module/agent-manager/internal/agents/client.go`
- `module/agent-manager/internal/agents/agents_test.go`
