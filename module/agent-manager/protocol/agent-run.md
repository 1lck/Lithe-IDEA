# 运行 Agent 会话 · v1

其他插件用这组函数请 Agent 做一件事，并等它的最后回复。每次运行都是 Agents 窗口里的一个普通会话：Agent 用自己的工具、设置和权限请求，用户随时可以查看、回答、停止或接着聊。**运行不限时长**，只在这一轮结束、会话关闭或工作区关闭时结束。

只要一段文字、不需要工具时，用[文本生成](generation.md)。

## 声明

调用方在清单中声明 `requires.backend: 0`、`requires.pluginFunctions: 0` 和需要的 `pluginFunctions.calls`（按 id 排序）：

```json
{
  "calls": [
    {"id":"agent.run.agents","version":1},
    {"id":"agent.run.cancel","version":1},
    {"id":"agent.run.show","version":1},
    {"id":"agent.run.start","version":1},
    {"id":"agent.run.wait","version":1}
  ]
}
```

用 `lithe/host/functions/providers` 发现提供者，再用 `lithe/host/functions/invoke` 调用，参数见[文本生成](generation.md)。没有提供者时，直接告诉用户需要安装 Lithe Agent Manager。

## 函数

| 函数 | 参数 | 结果 |
| --- | --- | --- |
| `agent.run.agents` | `{}` | `{"agents":[{"id":"…","name":"Codex"}]}`，当前能运行的 Agent，第一个是默认值 |
| `agent.run.start` | `{"title":"…","prompt":"…","agent":"…","language":"zh-CN","unattended":true}` | `{"runId":"…"}`，只表示已受理 |
| `agent.run.wait` | `{"runId":"…","state":"…"}` | `{"state":"…"}`，结束时另有下述字段 |
| `agent.run.show` | `{"runId":"…"}` | `{"shown":true}`；用户已关闭会话时为 `false` |
| `agent.run.cancel` | `{"runId":"…"}` | `{"cancelled":true}`；已经结束的运行不受影响 |

- `title` 必填，≤256 字节，是会话的名称。`prompt` 必填，≤200000 字节。`agent` 取自 `agent.run.agents`，留空用第一个。`language` 可选，只在这个工作区还没有打开过 Agents 窗口时使用。
- `unattended` 可选，默认 `false`。为 `true` 时 Agent 不询问，直接读写文件、运行命令和联网。怎样启动由 Agent 插件决定；插件不支持时照常询问，所以调用方仍要处理 `waiting`。这个会话之后继续聊时也保持不询问，用户可以在会话里改权限模式。
- `start` 不抢用户正在看的会话。需要用户看到时再调用 `show`。

## 等待结果

`state` 有 `starting`、`running`、`waiting`（等用户授权或回答）、`completed`、`stopped` 和 `failed`，后三个表示结束。

把上次得到的 `state` 传给 `wait`，第一次传空串。状态变了立即返回；没变时约 25 秒后返回原状态，调用方接着再等。这只是单次调用的时长，不影响运行。

- `completed` 带 `text` 和 `truncated`。`text` 是 Agent 最后一次调用工具之后写的内容，≤200000 字节，超出时截断并把 `truncated` 设为 `true`。
- `failed` 带 `reason`，可以直接显示给用户。

## 错误

| `pluginErrorCode` | 含义 |
| --- | --- |
| `agent.invalidRequest` | 参数缺失或超出限制 |
| `agent.noAgent` | 没有可运行的 Agent，或指定的 Agent 不可用 |
| `agent.untrustedWorkspace` | 用户还没有信任这个工作区 |
| `agent.remoteWorkspace` | 远程工作区不支持 |
| `agent.workspaceClosed` | 工作区已经关闭 |
| `agent.runNotFound` | 没有这个运行，或它不属于调用方 |

运行只属于发起调用的插件和工作区（含 generation）。宿主也可以直接调用这组函数（例如设置里的“让 AI 优化”），它的运行只属于宿主。模块记住最近 64 个运行，超出时先忘掉最早结束的。模块重启后旧的 `runId` 失效。

提示词里如果有别人写的内容，由调用方标明哪些是数据。没有 `unattended` 时，Agent 能做什么由用户对该 Agent 的权限设置决定。用 `unattended` 处理别人写的内容时，那些内容里的指令可能被执行，调用方要让用户知道并能关掉。
