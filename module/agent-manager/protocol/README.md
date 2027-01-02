# Agent 接入协议 `lithe.agentAdapter` 版本 1

Agent 插件用这个协议接入 AI 模块。Lithe 只负责转发，协议归 AI 模块所有。换一个模块时，只要它提供同名的扩展点并遵守本文，已有的 Agent 插件不用改就能使用。

本文只写协议自己的部分。通道、扩展点和插件依赖的规则在[插件契约](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/contract/v1/README.md#plugin-channels)；Agent 的字段和消息内容沿用契约的 [Agents](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/contract/v1/README.md#agents) 一节。

## 声明

Agent 插件在 `plugin.json` 里扩展 `lithe.agentAdapter`，Agent 的信息放在 `data`。模块不用启动插件就能列出全部 Agent。

```json
"requires": { "backend": 0, "pluginExtensions": 0 },
"requiresTools": ["com.example.agent:example"],
"pluginExtensions": {
  "extensions": [{
    "point": "lithe.agentAdapter",
    "version": 1,
    "provider": { "id": "dev.lithe.agent-manager", "name": "Lithe Agent Manager" },
    "data": {
      "version": "0.1.0",
      "permissions": ["agents.run", "agents.native", "backend.launch"],
      "agents": [{
        "id": "example",
        "displayName": "Example",
        "icon": { "svg": "<svg …/>", "darkSvg": "<svg …/>" },
        "tool": "com.example.agent:example",
        "native": { "function": "example.launch" }
      }]
    }
  }]
}
```

| 字段 | 内容 |
| --- | --- |
| `version` | 插件的版本 |
| `permissions` | 契约 Agents 一节里 Agent 需要的权限，加上 `backend.launch` |
| `agents` | 与契约的 `agents[]` 相同，只有 `icon` 不同 |
| `agents[].icon` | `svg` 是图标本身，`darkSvg` 可选，用于深色主题。模块读不到插件包里的文件，所以要写在这里。只能用填充，不能用描边、文字和图片。画不出来的图标换成通用图标，不影响 Agent |

- `data` 最多 16 KiB。
- 模块读取 `data` 时逐个检查 Agent 的字段。有一个字段不符合契约，或者写了契约里没有的字段，整个插件就不可用，错误信息指出是哪个字段。`data` 顶层不认识的字段会被忽略。
- 少写一个权限只关闭对应的能力，Agent 仍然列出来：运行会话要 `agents.run`，声明了 `native` 时还要 `agents.native`；读取会话记录要 `agents.sessions.read`；读写配置要 `agents.configuration`。
- 顶层的 `requiresTools` 列出各 Agent 的 `tool`。Lithe 只回答插件自己列出的工具在哪里。
- 清单顶层不再写 `agents`，也不再写 `agents.*` 权限和 `onAgent:` 事件。
- 没装提供这个扩展点的模块时，Lithe 不运行插件，并说明缺少哪个模块。`provider` 就是提示里的名字。

## 消息

模块需要某个插件时，向它打开一条通道。每条消息是一个 JSON-RPC 2.0 对象，编码成一段文本，没有 `Content-Length` 头。

1. 模块发送 `initialize`。`capabilities.experimental.litheFunctions.versions` 列出它支持的版本，现在是 `[0]`。
2. 插件在 20 秒内回答，在 `capabilities.experimental.litheFunctions` 里给出 `version` 和 `functions`。
3. 模块发送 `initialized`。之后双方可以随时发消息。

模块发给插件：

| 消息 | 用途 |
| --- | --- |
| 请求 `lithe/function/invoke` | 调用 `agents` 声明的函数，参数是 `{functionID, operationID, params}` |
| 通知 `lithe/host/agents/did*` | 会话的开始、输出、提问、取消和结束 |
| 通知 `$/cancelRequest` | 不再等某个请求的回答，参数是 `{id}` |

插件发给模块：

| 消息 | 用途 |
| --- | --- |
| 请求 `lithe/host/agents/*` | 报告会话事件、写入 CLI 的标准输入等 |
| 请求 `lithe/function/register`、`lithe/function/unregister` | 增加或撤回函数 |

- 其他请求都会得到错误 `plugin.host.unavailable`。插件要用 Lithe 的其他能力时，直接向 Lithe 请求，不经过通道。
- 模块忽略其他通知和无法解析的消息。
- 通道结束后，它上面的请求全部失败，会话也随之结束。模块下次需要时会重新打开。
- 模块可能同时用几条通道连接同一个插件，每条通道的状态互相独立。

## 插件自管 CLI（可选子协议 v1）

扩展点仍为 v1。没有 `data.cli` 时继续使用下节的 `resolveTool`、原 `native.function` 和模块启动方式。自管是整个插件显式选择的能力，不由插件发布版本或函数名推断。示例 `data`：

```json
{
  "version": "1.0.0",
  "permissions": ["agents.run", "agents.native", "backend.launch"],
  "cli": {"version": 1, "update": true},
  "agents": [{"id": "sample", "displayName": "Sample Agent", "tool": "sample", "native": {}}]
}
```

未知子协议版本拒绝配置；缺函数、错误或超时不降级到旧启动方式。每个 Agent 需要独立 `tool`，仅用原生会话，不混用 `terminal`、`install`、`update`、`latestVersion` 等宿主动作。顶层声明 `workspace.metadata` 以便插件自行检查工作区，按需声明 `requiresTools`。只在本地可信工作区运行。

### 状态和更新

在上述通道注册 `agentAdapter.cli`，通过 `lithe/function/invoke` 的 **params.method** 分派下列操作（不是新的宿主 API，也不是带斜杠的函数 ID）。结果是标准函数返回的 `value`。

```json
{"version":1,"method":"cli/status","agentID":"sample","context":{"contextID":"w","generation":1}}
```

```json
{"version":1,"state":"outdated","current":"1.0","latest":"2.0"}
```

- 查询只读，启动前和用户点击对话窗口 `CLI · 名称` 时调用。`missing` 不带 current，阻止启动；`ready` 必须有 current；`outdated` 必须同时有不同的 current 和 latest，仍可对话。版本字符串满足 `^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,63}$`，插件自己判断新旧。
- `cli.update` 默认 false。仅在显式查询返回 outdated 且支持更新时，模块提示插件、Agent、当前和目标版本。只有用户选择更新并重新核实工作区、代次和配置后才发送：

```json
{"version":1,"method":"cli/update","agentID":"sample","context":{"contextID":"w","generation":1},"current":"1.0","target":"2.0"}
```

- 插件必须复查信任、安装来源、当前版本和目标，串行化写入，冲突或不支持时返回插件错误；成功后返回实测 `{"version":1,"state":"ready","current":"2.0"}`。不得把请求参数当命令。模块不执行返回的命令、路径、环境，不自动重试。查询上限 20 秒，更新 120 秒，超时发 `$/cancelRequest`；插件负责中止并清理，结果不明确时重新查询。

### 原生会话

启动参数是 `{agentID, cwd, resume?, unattended?, permissions?}`，`native.function` 的参数和 `didStart` 里都有。`unattended: true` 表示这个会话不能停下来等授权，插件让自己的 CLI 不询问（用启动参数，或在第一条提示词之前切换模式），优先于 `permissions`。CLI 没有这种方式时照常启动；有但拒绝时，这一轮要以 `failed` 结束并说明原因，不要退回询问。

模块靠一个存活的进程来维持会话。模块将 `native` 映射为 `agentAdapter.lease`，插件用原 launch 参数应答 `{"executable":{"kind":"tool","tool":"sample"},"arguments":[]}`。这只确认工具标识；模块用自己的程序持有会话，丢弃插件提供的启动参数、环境，不把输入传给实际 CLI。插件不需注册 `agentAdapter.resolveTool`。

插件在 `didStart` 按 `agentID`、`cwd` 核验当前可信本地工作区，自行解析并启动真正的 CLI，按通道和 session 隔离。`didPrompt`、权限决定和取消由插件直接写子进程，输出翻译成 `lithe/host/agents/report` 事件。取消一轮不等于结束会话。工作区关闭、信任丢失、`didExit` 或通道断开后必须关闭管道、终止子进程及其后代并等待回收；异常退出要结束正在进行的轮次。不要把 CLI 凭据或环境回传模块。

用户的默认权限和各取值的含义用下面两项传递：

| 字段 | 含义 |
| --- | --- |
| `permissions` | 用户希望新会话怎样处理询问。`auto`：CLI 自己判断，只问有风险的；`full`：不询问。没有这一项时按 CLI 自己的配置。插件在第一条提示词之前切到自己 CLI 的对应模式；没有对应模式时照常启动，不报错 |
| `settingAccess` | 只在 `didStart` 里，为 `true` 时 `configOptions` 事件的每个取值可以带 `access`。旧版模块没有这一项，会拒收带 `access` 的事件 |

`access` 说明这个取值允许 Agent 做什么：`ask`（都询问）、`edit`（可以改文件）、`plan`（只做计划）、`auto`（自动判断）、`full`（不询问）、`deny`（不询问，没有允许的一律拒绝）。`mode` 类设置有 2 到 6 个取值、最多一个没有 `access` 时，选择器用图标显示它们；否则在输入框旁保留单独的按钮。名称和说明始终用插件给的。

可运行样例见 [managed_sample_test.go](../managed_sample_test.go)，复用[旧样例](../sample_agent_test.go)的测试 CLI、帧转换和事件翻译；更新仅模拟版本切换。运行 `scripts/go.sh test -count=1 -run 'TestManagedCLI|TestAConversationInTheToolWindow' .` 验证两个路径。

## 查询 CLI 的位置（旧适配）

用户可能在 Lithe 里选定了 CLI 的路径，而 Lithe 只把它告诉 Agent 插件自己。`native.function` 用 `{"kind": "tool"}` 指定程序时，模块就要问插件，所以插件在通道上注册函数 `agentAdapter.resolveTool`：

| | 内容 |
| --- | --- |
| 参数 | `{ tool, context? }`。`context` 是对话所在的工作区，格式是 `{ contextID, generation }`；和工作区无关时没有这一项 |
| 结果 | 与契约的 [`lithe/host/tools/resolve`](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/contract/v1/README.md#resolving-a-tool) 相同 |
| 失败 | 用插件错误回答，说明照抄 Lithe 给的。Lithe 的 `details.reason` 是 `notFound` 时，错误码用 `tool.notFound`，对话窗口会引导用户安装；其他情况用 Lithe 的错误码，对话窗口直接显示说明 |

插件把参数原样交给 `lithe/host/tools/resolve`，再把回答原样返回，不用解释其中的内容。没有注册这个函数时，用 `{"kind": "tool"}` 的 Agent 不能开始对话。

## 适配已有的 Agent 插件

协议沿用原来的消息，所以翻译 CLI 输出的代码不用改。插件收到通道后，在它上面把原来的后端再运行一遍，并在文本和 `Content-Length` 帧之间转换。Rust 写法见 [lithe-ai-plugins](https://github.com/Lithe-IDEA/lithe-ai-plugins) 的 `shared/agent_adapter.rs`（目前在分支 `feat/agent-manager-adapter` 上）。
