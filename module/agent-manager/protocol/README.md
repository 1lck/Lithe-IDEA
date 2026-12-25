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
    "provider": { "id": "io.github.lithe-idea.agent-manager", "name": "Lithe Agent Manager" },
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

## 查询 CLI 的位置

用户可能在 Lithe 里选定了 CLI 的路径，而 Lithe 只把它告诉 Agent 插件自己。`native.function` 用 `{"kind": "tool"}` 指定程序时，模块就要问插件，所以插件在通道上注册函数 `agentAdapter.resolveTool`：

| | 内容 |
| --- | --- |
| 参数 | `{ tool, context? }`。`context` 是对话所在的工作区，格式是 `{ contextID, generation }`；和工作区无关时没有这一项 |
| 结果 | 与契约的 [`lithe/host/tools/resolve`](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/shared/plugins/contract/v1/README.md#resolving-a-tool) 相同 |
| 失败 | 用插件错误回答，说明照抄 Lithe 给的。Lithe 的 `details.reason` 是 `notFound` 时，错误码用 `tool.notFound`，对话窗口会引导用户安装；其他情况用 Lithe 的错误码，对话窗口直接显示说明 |

插件把参数原样交给 `lithe/host/tools/resolve`，再把回答原样返回，不用解释其中的内容。没有注册这个函数时，用 `{"kind": "tool"}` 的 Agent 不能开始对话。

## 适配已有的 Agent 插件

协议沿用原来的消息，所以翻译 CLI 输出的代码不用改。插件收到通道后，在它上面把原来的后端再运行一遍，并在文本和 `Content-Length` 帧之间转换。Rust 写法见 [lithe-ai-plugins](https://github.com/Lithe-IDEA/lithe-ai-plugins) 的 `shared/agent_adapter.rs`（目前在分支 `feat/agent-manager-adapter` 上）。
