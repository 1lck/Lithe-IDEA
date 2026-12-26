# Agent 笔记：资源库整份保存时保留桌面端不编辑的字段

状态：已实现

## 先说结论

资源库的 `agentLibrary.save` 是整份替换：保存里没写的列表和字段，Core 当作删除。Core 给资源库加了服务器的环境变量、请求头、备注、开关、超时，钩子的名称和说明，以及子 Agent、命令、规则和共享环境变量之后，桌面端的结构体还不认识这些字段，任何一次保存都会把它们删掉。现在 `module/agent-manager/internal/agents` 的 `Library`、`LibraryServer`、`LibraryHook` 解码时把不认识的键原样留着，保存时原样写回；改名的服务器带上 `renamedFrom`，Core 据此保留变量的值。以后 Core 再给资源库加字段，桌面端不需要先改结构体也不会丢数据。

## 问题

Core #264、#272、#273 合入、桌面端把 Core 固定到包含它们的提交以后，桌面端的 `LibraryServer` 只有 `name`、`transport`、`command`、`args`、`url`，`LibraryHook` 没有 `name`、`description`，`Library` 只有服务器、钩子和指令三项。用户在 AI 管理窗口里改一个服务器的命令、给钩子换个命令，或者从 Agent 导入一个服务器，保存出去的资源库就不带这些字段，Core 照整份替换的规则把它们从 `library.json` 里删掉，其中环境变量和请求头的值是用户填的密钥，删掉后找不回来。

## 决策

- `Library`、`LibraryServer`、`LibraryHook` 各有一个不导出的 `rest` 字段，`UnmarshalJSON` 把结构体字段之外的键放进去，`MarshalJSON` 把它们补回输出。桌面端编辑的字段仍以结构体为准：用户清空的匹配器不会被 `rest` 里的旧值补回，因为结构体认识的键不进 `rest`。
- 读到的变量只有 `name`、`valueSet`（和 `note`），没有值。Core 的保存接受 `valueSet` 并忽略它，没有值的变量沿用资源库里同名变量的值，所以原样写回是安全的。
- 编辑对话框不再从零构造服务器或钩子，而是用 `LibraryServer.Edit`、`LibraryHook.Edit` 在读到的那一项上换掉桌面端编辑的字段。服务器改名时 `Edit` 填 `renamedFrom`；传输方式在 stdio 和 http/sse 之间切换时，丢掉新传输方式不接受的那组变量（http/sse 不带环境变量，stdio 不带请求头），否则 Core 会拒绝整份保存。
- `aiwindow` 的 `savedLibrary` 从读到的资源库复制出保存用的副本，再换掉要编辑的列表，不重新构造 `agents.Library`，否则资源库顶层的其他列表会丢。

正确做法：

```go
library := l.savedLibrary()
library.MCPServers[at] = library.MCPServers[at].Edit(server)
```

不要这样做：

```go
library := agents.Library{MCPServers: servers, Hooks: hooks, Instructions: instructions}
library.MCPServers[at] = agents.LibraryServer{Name: name, Transport: transport}
```

## 考虑过的备选方案

- 给结构体补齐 Core 现在的全部字段。能修好这一次，但 Core 每加一个字段桌面端都要同步改，漏一次就又丢一次数据；而且桌面端暂时不编辑这些字段，补齐后只是照搬。
- 让 Core 的保存对省略的字段保持原值。这改变了契约里“整份替换”的语义，删除一个字段就得另设写法，也会让其他宿主的保存行为变得含糊。

## 后果

收益：桌面端只需关心自己编辑的字段，Core 加字段不会让旧的保存路径删数据。

代价：三个结构体有手写的 JSON 编解码，含 map 的结构体不能再用 `==` 比较，测试改用 `reflect.DeepEqual`。切换传输方式会丢掉对应的变量，桌面端的服务器表单接入环境变量和请求头编辑之前，用户在窗口里看不到这一点。

## 验证

```bash
./module/agent-manager/scripts/go.sh test -tags dev ./internal/agents -run TestLibraryKeepsWhatTheHostDoesNotEdit -count=1
./module/agent-manager/scripts/go.sh test -tags dev ./internal/aiwindow -run TestLibrarySaveKeepsWhatTheWindowDoesNotEdit -count=1
```

去掉 `Library` 的 `MarshalJSON`，或让 `savedLibrary` 重新构造 `agents.Library`，第二个测试以 “dropped the library's other lists” 失败。

## 适用范围

- `module/agent-manager/internal/agents/library.go`
- `module/agent-manager/internal/aiwindow/library.go`
- `module/agent-manager/internal/agents/library_test.go`
- `module/agent-manager/internal/aiwindow/library_kept_test.go`
