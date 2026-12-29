# 文本生成 · v1

Agent Manager 通过 `pluginFunctions` 导出下列工作区函数。调用方在清单中声明 `requires.backend: 0`、`requires.pluginFunctions: 0` 和需要的 `pluginFunctions.calls`（按 id 排序）：

```json
{
  "calls": [
    {"id":"ai.generate","version":1},
    {"id":"ai.generate.cancel","version":1},
    {"id":"ai.generate.next","version":1},
    {"id":"ai.generate.start","version":1}
  ]
}
```

用 `lithe/host/functions/providers` 发现提供者，再用 `lithe/host/functions/invoke` 传 `pluginID`、`functionID`、`context: {contextID, generation}` 和 `params`。以下结果指中转响应的 `value`。不要在 `params` 中传身份、端点、请求头或密钥。

## 编辑器行内编辑

在桌面用户配置的 `aiGeneration` 对象中设置 `inlineEditPluginID`，值为用户选定的插件 ID（不是模型或供应商 ID）。插件必须已启用并声明工作区级 `ai.generate` v1；不符合时隐藏入口，不改用别的插件。迁移期间留空沿用内置生成。

桌面仅在用户提交指令时直接调用一次性函数，传入 `system` 和 `prompt`，后者包含指令、选区及预算内的邻近代码。工作区上下文必需；宿主没有 `caller.pluginID`，不能创建或读取流。编辑器负责展示差异、检查文档版本并等待用户确认。

## 调用

- `ai.generate`：`{"prompt":"介绍这个函数","system":"用中文回答","reasoningEffort":"default","providerId":"local","model":"example"}` → `{"text":"…"}`。只有 `prompt` 必填。
- `ai.generate.start`：同样的参数 → `{"streamId":"…"}`。返回表示已受理，不保证供应商会成功。
- `ai.generate.next`：`{"streamId":"…"}` → `{"delta":"…","done":false}` 或 `{"delta":"","done":true}`。同一流串行调用，按顺序原样拼接 `delta`，以 `done:true` 为成功。错误后不要把已收到的片段当作完整答案。
- `ai.generate.cancel`：`{"streamId":"…"}` → `{"cancelled":true}`。不再读取时主动取消。终态后句柄失效。

流只属于发起调用的插件和工作区（含 generation），以 Core 中转的 `caller.pluginID` 和 `context` 为准。所有调用使用同一个提供者插件。`commit.generate` 是提交面板动作，不是跨插件导出。

## 供应商协议

| 模型协议 | 普通请求 | 增量请求 | 文本来源 |
| --- | --- | --- | --- |
| `chatCompletions` | `/chat/completions` | `stream:true` | `choices[0].delta.content` |
| `responses` | `/responses` | `stream:true` | `response.output_text.delta` |
| `anthropicMessages` | `/v1/messages` | `stream:true` | `content_block_delta` 的 `text_delta` |
| `geminiGenerateContent` | `/models/{model}:generateContent` | `:streamGenerateContent?alt=sse` | 首个候选的非 thought 文本 parts |

增量调用直接读取供应商的 SSE，不把完整答案切片模拟流式，不回退到非流式请求。
