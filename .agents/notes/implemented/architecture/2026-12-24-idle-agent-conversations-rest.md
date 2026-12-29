# Agent 笔记：闲置的 Agent 对话关闭 CLI，继续时原地接回

状态：已实现

## 先说结论

每个 Agent 对话都有自己的命令行进程（CLI）。CLI 连同它启动的 MCP 服务通常占几十 MB，对话放着不用也不会释放。现在对话闲置 15 分钟后自动关闭 CLI，界面、草稿和设置保持不变；用户再打字、改设置或发送时，在原位置续接同一个会话。

能不能关由 Rust Core 判断，什么时候关、怎么接回由桌面端负责。最需要记住两条：不能丢掉用户的东西（正在做的事、留下的后台命令、权限设置），也不能为此新增定时器。

## 问题

2026-12-24 在 macOS 上用 `footprint` 量过：一个 Codex 对话约 65 MB，由 `codex app-server` 和它启动的 MCP 服务组成；三个对话约 204 MB、15 个进程。用户常常开几个对话，只用其中一个。

直接结束闲置的 CLI 会带来三个问题：

- Core 结束会话时会结束整个进程树。Agent 替用户启动的开发服务器也在里面，会被一起结束。
- CLI 续接会话时使用自己的默认设置。用户选的“只读”权限可能悄悄变成别的模式。
- 对话会显示成“已结束”，输入框换成另一张卡片，正在输入的内容和焦点都受影响。

## 决策

### Core 判断能不能关

`agents.close` 增加可选的 `idleMilliseconds`。带上它时，Core 只在用户不会丢东西的情况下结束会话，否则回答原因并让会话继续运行。判断和发送提示使用同一把锁，不会出现“刚判断完可以关，用户就发了消息”的情况。

以下情况不关：正在工作或有排队输入、在等用户答复、Agent 没有可续接的记录、CLI 在这段时间内有过输入输出、Agent 启动的命令还在运行、读不到进程表。

“Agent 启动的命令”只看启动时间，不认任何程序名：第一次工具调用之前启动的进程属于 CLI 自己，例如 MCP 服务；之后启动的都当作 Agent 的工作。误判的结果只是不关闭，不会误杀。

### 桌面端决定什么时候关、怎么接回

全部放在 `module/agent-manager/internal/agentchat/agents_rest.go`，对话用 `rest` 字段记录休息的阶段。

- **不加定时器。** 检查跟着已有的事件读取进行，只要还有 CLI 在运行，它每隔几秒就会返回一次。全部对话都休息后，事件读取自己停止。
- **休息时看起来和运行时一样。** 设置、用量、计划沿用 CLI 最后一次报告的值，直到新的 CLI 报告自己的值。
- **打字就开始接回。** 用户通常打完一句话时 CLI 已经就绪。打字触发的启动失败时不弹提示；按发送会再试一次，再失败才说明原因。
- **先恢复设置，再发送。** 设置逐项恢复，每项都等 CLI 报告后再比较，因为换模型会改变可选的推理强度。有设置没恢复时不自动发送，改为提示用户检查。规则在 `module/agent-manager/internal/agents/settings_restore.go`。
- **接回属于用户操作。** Core 只允许用户操作启动 CLI 和修改设置，所以唤醒时要记下触发它的操作（`agentRest.op`），后续步骤都在这个操作下执行。

用户在“设置 › AI › Agent › 闲置对话”选择 5、15、30、60 分钟或从不关闭。可选值和默认值由 Core 的工作台偏好规则给出。

### 正确做法

- 新增“对话正忙”的状态时，同时在 `mayRestConversation` 里排除它。
- 判断对话是否还能用时，除了 `transcript.Live()`，也要考虑 `conversation.rest`。

### 不要这样做

- 不要按 CLI、MCP 服务或命令的名字判断能不能关。名单会过时，也会让 Core 依赖具体工具。
- 不要在接回后直接发送消息。权限模式可能还没恢复，Agent 会按错误的权限执行。

## 考虑过的备选方案

### 多个对话共用一个 CLI 进程

省得更多，而且不影响正在使用的对话。但能不能共用取决于具体 CLI 的协议，而现在由 Core 为每个会话启动一个 CLI。等 CLI 改由插件启动后再做；它和闲置关闭可以同时存在。

### 由插件上报有没有后台命令

比看启动时间准确。但目前没有插件上报这项信息，新增协议后还要等每个插件更新，没更新的插件会误杀命令。

### 把关闭和接回都放进 Core

换界面时不用重写。但接回涉及草稿、焦点和何时发送，都是窗口的状态；AI 功能以后还要搬进可替换的模块，不宜再给 Core 增加专用接口。

### 闲置的对话显示“已休眠”和“继续”按钮

实现简单，状态也明确。但这是 Lithe 自己为省内存做的事，不该让用户多点一次。

## 后果

- 收益：上面三个对话中有两个休息时，占用从约 204 MB 降到约 66 MB；全部休息时 CLI 不占内存。
- 代价：接回需要重新启动 CLI。Codex 实测约 2 秒，MCP 服务多的配置会更久。
- 从没发过消息的对话没有可续接的记录，不会关闭。
- 休息的对话会一直留在窗口里，直到用户关闭它。窗口清理旧对话时只清理已结束的。
- MCP 服务在第一次工具调用之后才启动的子进程（例如浏览器）会被当作 Agent 的工作，这个对话就不会关闭。
- 需要重新评估的时机：CLI 改由插件启动，或者插件开始上报后台命令。

## 验证

需要包含 `idleMilliseconds` 的 Core（[Lithe-core-rust#400](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/400)），桌面端固定的版本已经包含它。

```bash
./module/agent-manager/scripts/go.sh test -tags dev ./internal/agents ./internal/agentchat -run 'TestSettingsRestore|TestAgentRest' -count=1 -timeout=120s
LITHE_VISUAL_OUTPUT_DIR="$PWD/.artifacts/agent-rest" \
./module/agent-manager/scripts/go.sh test -tags 'vivahead lithevisual' ./internal/agentchat -run '^TestVisualAgentRest$' -count=1 -timeout=120s
```

`TestVisualAgentRest` 比较休息前后的整张截图，有一个像素不同就失败。Core 的判断规则由 `agent-runtime` 的 `tests/idle.rs` 覆盖。

2026-12-24 还用临时脚本做过一次端到端测量（macOS arm64，debug 版 Core）：真实 Core、真实 Codex 插件 0.1.0 和真实的 `codex app-server` 进程，回答由本地脚本模拟，没有发送真实提示。上文的内存和时间来自这次测量。Windows 和其他 Agent 没有做整机验证。

## 适用范围

- `module/agent-manager/internal/agentchat/agents_rest.go` 与 `module/agent-manager/internal/agentchat/agents_resume.go`。
- `module/agent-manager/internal/agents/settings_restore.go` 与 `module/agent-manager/internal/agents/client.go`。
- 设置页 `desktop/internal/settingswindow/agents_view.go`，文案 `shared/i18n/features/agent-idle-rest.json`。
- Core 的 `agent-runtime` 组件（`idle.rs`、`live.rs`）和工作台偏好规则。
