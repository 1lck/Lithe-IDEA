# Agent 笔记：资源库 Hook 用通用事件，按 id 取出，编辑失败时写回

状态：已实现

## 先说结论

资源库的 Hook 现在可以用通用事件（portable event，所有 CLI 都有、但各自叫法不同的事件，例如“答完一轮”），由各 Agent 插件声明怎么翻译成自己 CLI 的事件名。因为同一个 Hook 写进不同 Agent 后长得不一样，桌面端不再自己拼出“旧的事件和命令”去删除，而是按 Hook 的 id 让 Core 按当初写入的样子取出。编辑一个正在使用的 Hook 时，先取出、再保存、最后写回，任何一步失败都把已经取出的写回去。

## 问题

Core #272 之前，资源库 Hook 只有 CLI 自己的事件名，写进 Agent 的就是资源库里存的原样。桌面端停用或删除时发 `{category:"hooks", op:"remove", hook:{event, matcher, command, timeoutSeconds}}`，编辑时先保存新内容，再用旧内容去删旧的那一份。

有了通用事件以后，这两种做法都不成立：

- 资源库里存的是 `turn-end`，写进 Claude Code 的是 `Stop`，写进 Codex 的又是另一个名字。桌面端拿资源库里的 `turn-end` 去删，Agent 的文件里根本没有这一条。
- 编辑时先保存，资源库里就只剩新的写法了；这时再让 Core 取出旧的那一份，Core 只能按新的写法去找，旧的那一份留在 Agent 里删不掉，Agent 会同时运行新旧两个 Hook。

## 决策

- 停用、批量停用、删除和编辑，一律发 `removeHookChange(id)`，也就是 `{category:"hooks", op:"remove", id}`。翻译只由 Core 和插件声明完成，宿主不认识任何 CLI 的事件名。
- 编辑只改名称或说明时（`writtenSame` 为真），写进 Agent 的内容没有变，只保存资源库、再对正在使用它的 Agent 各发一次 `put`（Core 写入相同内容，文件不变）。
- 编辑改了事件、匹配条件、命令或超时时，顺序是：对正在使用它的每个 Agent 先 `remove`（这时资源库还是旧的，Core 按旧写法取出），再保存资源库，最后对这些 Agent 各发一次 `put`。保存失败，或者在后面的 Agent 上 `remove` 失败，就用 `putBack` 把已经取出的 Agent 写回去；界面上报告的是编辑本身的错误，写回再失败时，下一次读取会把该 Agent 的开关显示为关。
- “仅在 Agent 中”的 Hook 改用 Core 读回答里的 `found.hooks` 分组：两个 CLI 里写法不同的同一个通用事件 Hook 合成一行，能否加入以 Core 的 `importable` 为准，加入时用通用事件写进资源库。宿主不再自己按事件、匹配条件、命令和超时分组。
- 胶囊提示按 `stateDetails.hooks[id][agent].reason` 区分“插件没有声明 Hook”（`hooksNotDeclared`）、“不能单独匹配这种情况”（`unsupportedMatcher`）和其余不支持的情况。

正确做法：

```go
m.apply(agent, "hook:"+id, removeHookChange(id))
```

不要这样做：

```go
m.apply(agent, "hook:"+id, agents.LibraryChange{Category: "hooks", Op: "remove",
	Hook: &agents.HookSpec{Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command}})
```

## 考虑过的备选方案

- 先保存、再按旧内容的翻译去删。宿主要自己知道每个 CLI 怎么翻译通用事件，违反“Core 对具体 Agent 零特判、宿主不认识 CLI”的边界。
- 先保存，再让 Core 按 id 取出。保存以后资源库只剩新写法，Core 无从得知旧的那一份写成什么样。
- 编辑失败时不写回，让用户自己重新打开开关。Agent 会在用户不知情时少运行一个 Hook，而用户看到的错误是“保存失败”，不会想到 Hook 已经被取出了。

## 后果

收益：一个 Hook 能同时用于不同 CLI 的 Agent；宿主的删除和编辑不依赖任何 CLI 的事件名。

代价：编辑改变写入内容时，每个正在使用它的 Agent 多一次 `remove`；在保存成功之前，这些 Agent 有一小段时间没有这个 Hook。写回失败时只能靠下一次读取显示真实状态。

## 验证

```bash
./module/agent-manager/scripts/go.sh test -tags dev ./internal/aiwindow -run 'Hook' -count=1
```

`TestAFailedEditOfAHookPutsItBackIntoItsAgents` 覆盖保存失败和后面的 Agent 取出失败两种情况；把 `saveHook` 里的 `putBack` 去掉，它会因为缺少写回的 `put` 失败。`TestPortableHookEventsAreTheContractsAndHaveWords` 和 `TestEveryHookReasonHasWordsAndTheSwitchSaysWhy` 读 Core 的 `agents/library-hooks-v1.json`，Core 增加通用事件、匹配条件或原因而桌面端没有词条时会失败。

## 适用范围

- `module/agent-manager/internal/aiwindow/library.go`
- `module/agent-manager/internal/aiwindow/library_found.go`
- `module/agent-manager/internal/aiwindow/library_view.go`
- `module/agent-manager/internal/agents/library.go`
- `module/agent-manager/internal/aiwindow/library_hooks_test.go`
