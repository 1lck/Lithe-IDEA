# Agent 笔记：GitHub 模块的 AI 评审交给真正的 Agent 会话

状态：已实现

## 先说结论

GitHub 模块可以多选拉取请求（PR）交给 AI 评审，结果先给用户看，或者自动发到 GitHub。评审在 Agent Manager 模块里开一个普通的 Agent 会话，不是一次限时的文本生成。开发者要记住：GitHub 模块只准备材料和处理结果，怎样运行 Agent 全由 Agent Manager 负责。

## 问题

评审一个 PR 往往要读仓库里的其他代码、运行命令或联网查资料，可能持续很久，中途还可能要用户授权。一次性的文本生成做不到这些，给它加上联网权限也仍然有时限。另一方面，用户需要能改评审要求、批量处理，并决定内容是否直接公开。

## 决策

- Agent Manager 导出 `agent.run.*` 函数，任何插件都能用。每次运行都是 Agents 窗口里的普通会话，不设总时限。等待用短调用反复进行，单次调用到时间只表示“还没变化”。
- GitHub 模块的后端读取 PR 信息和差异，拼好提示词，取 Agent 的最后一条消息作为评审内容。不要在 GitHub 模块里启动 CLI、选择模型或判断 Agent 的权限模式。
- 没有安装 Agent Manager 时直接说明依赖它，不换用别的方式生成。
- 默认先由用户阅读。自动发送以用户的账号发布，只作为评论，不批准也不要求修改。这两种结论只能由用户点击按钮作出。
- PR 的标题、描述和差异由他人编写，可能夹带指令。提示词用随机标签把它们圈起来并标明是数据，同时要求 Agent 不自己在 GitHub 上操作。这只能降低风险，不能完全防住。
- 评审默认不询问权限（各 CLI 的 bypass 模式）。评审几乎总要运行命令，每条都等用户确认就没法批量处理，也没法放着不管。代价是被误导的 Agent 可以直接执行命令，所以设置里写明风险，并且可以关掉。“提问”“解释”和“修复”有用户在场，照常询问。
- GitHub 模块只传 `unattended: true`，由各 Agent 插件翻译成自己 CLI 的启动参数。Claude Code 只有启动时带参数才允许进入 bypass，启动后再切会被拒绝，所以它是启动参数，不是会话设置。
- 发送时带上评审所针对的提交。PR 之后有新提交时界面会提示。

### 正确做法

- 其他插件也想让 Agent 处理一件事时，调用 `agent.run.start`，再用 `agent.run.wait` 等结果。

### 不要这样做

- 不要在宿主或模块里按 `bypassPermissions`、`:danger-full-access` 这类名字判断或切换模式。名字由插件跟着 CLI 维护。
- 不要给整个运行加超时。Agent 可能正在等用户授权，中断会丢掉已经完成的工作。
- 不要让自动发送带上“批准”。AI 的结论会因此变成合入条件的一部分。

## 考虑过的备选方案

### 用 `ai.generate` 一次生成评审

实现最简单，不需要新函数，用量也容易预计。但模型只能看到提示词里的差异，不能读相关代码，而且有时限。用户明确否定了这个方向。

### 让 GitHub 模块自己启动 Agent CLI

少一次跨模块调用。但会话、权限请求、续接和 CLI 管理都要再做一遍，用户也没法在 Agents 窗口里接着聊。

### 在差异的具体行上发表评审意见

更接近人工评审。但需要 Agent 输出固定的结构，与用户自定义的回复格式冲突，行号不准时 GitHub 会拒绝整条评审。首版只发一段正文。

## 后果

- 用户能看到评审的全过程，中途可以回答或停止，结束后可以接着追问。
- 最多同时运行 2 个评审，其余排队。会话占用 Agent 的额度，数量多时需要较长时间。
- Agent 在用户当前打开的工作区里运行，那里可能是另一个仓库或分支。提示词会提醒它先确认，但不会自动检出 PR。
- Lithe 退出时未完成的评审会中断，需要重新开始。
- 需要按行评论，或需要在独立检出里评审时，重新评估这个设计。

## 验证

- `module/agent-manager/scripts/go.sh test -run 'TestAnotherPlugin|TestAPluginStops|TestARun' .`：运行的开始、等待、授权、停止和错误，使用示例 Agent。
- `module/github/backend/test_async.py`：提示词的组成、排队、停止、自动发送和失败时保留内容，使用离线的宿主替身。
- `module/github/tests/reviews_test.go`：多选、设置、阅读后发送和旧提交提示，使用真实动态库。
- 以上都不访问真实的 GitHub 账号，也不运行真实的 Agent CLI。

## 适用范围

- `module/agent-manager/agent_run.go`
- `module/agent-manager/internal/agentchat/agents_runs.go`
- `module/agent-manager/protocol/agent-run.md`
- `module/github/backend/review.zig`
- `module/github/frontend/model.zig`
- `module/github/frontend/dialogs.zig`
- `module/github/frontend/sidebar.zig`
- `module/github/frontend/page.zig`
