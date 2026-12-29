# Agent 笔记：资源库 MCP 服务器的全部字段与整体开关

状态：已实现

## 先说结论

资源库的 MCP 服务器对话框现在编辑 Core #264 给出的全部字段：环境变量或请求头（值只写不读）、备注、禁用的工具、启动超时和调用超时。行上新增整体开关：关闭时先保存资源库，再让能记住开关的 Agent 写入“已关闭”，把不能记住开关的 Agent 里的服务器取出、记进 `pausedAgents`；开启时把服务器写回这两类 Agent。宿主不读、不显示变量的值，也不判断哪个 Agent 能记住开关以外的字段，这些都以 Core 的读回答为准。

## 问题

Core #264 之前，资源库只存名称、连接方式、命令、参数和 URL，桌面端提示“资源库不保存环境变量和请求头”。#264 以后资源库保存变量的值，但读回答只给 `{name, valueSet}`，保存时不带值的变量保留资源库里原来的值。服务器还多了 `enabled`：能记住开关的 Agent（插件在 `configuration.mcpServers.fields` 里声明 `enabled`）可以写入关闭的服务器；不能记住的 Agent，Core 拒绝写入（`agentLibrary.serverOff`），只能取出。

如果宿主沿用“只改五个字段、其余原样保留”的做法，用户既不能填值，也不能关闭服务器；如果关闭时只保存 `enabled: false`，不能记住开关的 Agent 里仍有一个开着的服务器，开启时宿主也不知道该写回哪些 Agent。

## 决策

- 对话框编辑全部字段，`LibraryServer.Edit` 只保留开关、`pausedAgents` 和宿主不认识的字段（例如图标）；对话框没有填的字段就是清空。
- 变量的值用密码框输入，从不回显。资源库已有值的变量，值框提示“已保存，留空则不变”；留空时保存 `{name, valueSet: true}`，Core 保留原值；输入了值才发 `value`。请求头按不区分大小写匹配已保存的值，与 Core 一致。
- 关闭：先保存 `enabled: false`，并把“正在使用它、但不能记住开关”的 Agent 写进 `pausedAgents`；然后对这些 Agent 发 `remove`，对能记住开关的 Agent 发 `put`（写入关闭状态）。
- 开启：先保存（去掉 `enabled` 和 `pausedAgents`），再对“关闭期间仍持有它”的 Agent 和 `pausedAgents` 里仍在目录中的 Agent 发 `put`。
- 第一步一律是保存资源库：保存失败时不动任何 Agent；后面某个 Agent 失败就停下，资源库已是新状态，下一次读取按 Core 的状态显示每个 Agent。
- 胶囊提示按 `stateDetails.mcpServers[name][agent]` 的 `reason` 区分连接方式不支持、不保存变量、缺少值、服务器已关闭；`unsupportedFields` 在提示第二行列出该 Agent 不保存的字段。不能替换的冲突（`conflict` 带 `reason`）不可点击。
- 对话框里的格式检查（变量名、重复、数量、值长度、备注长度、工具名、超时范围）与 Core 的规则一致，只为在字段旁直接说明问题；保存时 Core 仍会检查并拒绝。
- 粘贴配置添加服务器时，宿主不解析 JSON：文本交给 Core 的 `agentLibrary.parseServers`，按它读出的服务器和问题显示。只读到一个且没有问题时填进表单（值作为输入的值），由用户检查后保存；读到多个时列出来勾选，一次保存。
- 新服务器写进勾选的 Agent 时，Core 以 `transportUnsupported`、`fieldUnsupported`、`valueMissing` 或 `serverOff` 拒绝的 Agent 跳过，其余 Agent 继续，提示里点名跳过的 Agent。宿主不预先判断哪个 Agent 能用：新服务器保存前 Core 还没有它的状态，判断规则只在 Core。

正确做法：

```go
// 关闭：先保存，再按 Agent 能否记住开关分别 put 或 remove
server.Enabled, server.PausedAgents = &off, removes
source.SaveLibrary(ctx, revision, library)
```

不要这样做：

```go
// 只保存 enabled:false，不处理不能记住开关的 Agent
server.Enabled = &off
source.SaveLibrary(ctx, revision, library)
```

## 考虑过的备选方案

- 先改 Agent、最后保存资源库。保存失败时 Agent 已被改动，而资源库里没有记录取出了哪些 Agent，开启时无法写回。
- 关闭时对所有 Agent 都 `remove`。能记住开关的 Agent 会丢掉服务器的其余设置，用户在 CLI 里也看不到这个服务器曾经存在。
- 在宿主里显示变量值的打码形式。#2654 已定不做“密钥的打码显示和读回”，Core 也不返回值。

## 后果

收益：资源库成为 MCP 服务器配置的唯一来源，含值；一个开关同时作用于所有 Agent。

代价：关闭或开启是保存加多次 `apply`，不是事务；中途失败时要靠下一次读取显示真实状态。对话框的格式检查与 Core 重复一份，Core 规则变化时要同步。

## 验证

```bash
./module/agent-manager/scripts/go.sh test -tags dev ./internal/aiwindow -run 'Server' -count=1
```

`TestServerSwitchBringsTheAgentsAlong` 检查关闭与开启时每个 Agent 收到的 `put`、`remove` 和保存的 `pausedAgents`；`TestAFailedServerSwitchTouchesNoAgent` 检查保存失败时不改 Agent；`TestServerDialogEditsEveryField` 检查留空保留值、输入替换值、切换连接方式只保存对应的一类变量。

## 适用范围

- `module/agent-manager/internal/agents/library.go`
- `module/agent-manager/internal/aiwindow/library.go`
- `module/agent-manager/internal/aiwindow/library_view.go`
- `module/agent-manager/internal/aiwindow/library_chips_view.go`
- `module/agent-manager/internal/aiwindow/library_server_fields_test.go`
- `module/agent-manager/internal/aiwindow/library_paste.go`
- `module/agent-manager/internal/aiwindow/library_paste_view.go`
- `module/agent-manager/internal/aiwindow/library_paste_test.go`
