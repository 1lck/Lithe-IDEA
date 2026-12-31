# Agent 笔记：AI 提交信息设计

状态：已实现
归档日期：2026-12-26

## 先说结论

[#3527](https://github.com/1lck/Lithe-IDEA/pull/3527) 移除了宿主内置的提交说明生成入口。现在由 [Agent Manager 模块](../../../../module/agent-manager/README.md)提供 `commit.generate`，[提交面板](../../../../desktop/internal/workbench/plugin_commit_actions.go)负责检查暂存内容和草稿。新增提供者时请按[提交动作的验证要求](../../../../shared/platform-feature-matrix/features/plugin-commit-actions.json)核对覆盖确认、取消和过期结果。

以下保留[移除前的实现](https://github.com/1lck/Lithe-IDEA/blob/25bf52411ff3fd3a3628bf4ccf3978d2d83449b3/desktop/internal/workbench/aicommit.go)及当时的取舍。

AI 提交信息使用独立的服务商配置和可配置的生成规则，支持手动添加服务商以及导入本机 Codex、Claude 配置。生成只修改提交草稿，最终提交仍由用户操作。生成依据是 Core 采集的暂存改动证据，并在应用结果前再次核对 Git 状态。

## 问题

早期实现借用编辑器行内编辑服务，提交格式写死在组件中，无法配置语言和自定义提示词。设置页写入的模型字段与生成时读取的字段不一致，导致配置界面和实际请求不一致。

早期流程只抽取有限数量的文件差异，结果直接覆盖草稿。大量文件、请求期间切换项目、继续编辑草稿等场景，容易出现信息不完整或覆盖用户输入的问题。

## 决策

### 服务商和生成规则分别保存

提交生成的设置独立于聊天和补全的设置。服务商包含地址、模型、协议和凭据来源；规则包含语言、提交格式、自定义提示词、是否包含正文、标题长度、差异预算和推理强度。聊天和行内编辑继续读取各自原来的配置，不能用提交设置替换它们。

界面只保存凭据的引用，不把密钥写入设置、导出文件或共享夹具。手动输入的密钥保存在系统钥匙串中（`desktop/internal/credentials`，macOS 使用 `backend_darwin.go`，其他平台使用 `backend_other.go` 的系统密钥环）。导入的服务商在每次生成前重新读取来源配置。导入后的地址、协议、模型和认证字段不可编辑；“允许 HTTP”属于用户明确作出的选择，可以单独更改。

凭据来源必须绑定到当前服务商。声明了环境变量来源后，只读取该变量；变量缺失或为空时提示缺少密钥，不能回退到其他账号。自定义服务商默认不使用 OpenAI 的认证来源，也不能因为一个服务商需要密钥就推断其他服务商也需要。

### 确定性规则与平台输入输出分开

`desktop/internal/ai` 负责配置解析、输入校验、提示词、字符预算、协议请求计划和响应提取。Core 的 `ai.planCommit` 只输出不含凭据的 URL 与 JSON 请求体，不读取磁盘、不访问网络、不存储凭据；`ai.decodeCommitMessage` 解码结果。

宿主负责用户目录、配置文件、环境变量、凭据、HTTP 请求和取消。凭据和 HTTP 留在宿主，Core 接口不接收密钥。发请求前由宿主补上认证头，返回前丢弃密钥。

正确示例：宿主读取配置文件，把文本交给 Core 解析；发请求前补上密钥，返回前丢弃密钥。

不要这样做：界面直接读取服务商的认证文件并把完整解析结果写进界面状态或普通设置。这样会让凭据混入界面状态和设置导出。

### 配置发现测试隔离本机账号

服务商发现和配置路径查询把主目录、环境快照作为显式输入。生产入口仍读取真实主目录和 `loginenv`；真实 Core 集成测试传入临时主目录和测试自己构造的完整环境，空快照也不补读本机环境。路径发现、配置解析和凭据定位因此使用同一份输入，断言仍覆盖服务商数量、元数据和文件／环境凭据（#2214）。

只替换配置文件来源不能隔离 Claude 的纯环境配置；逐个清空已知变量又会漏掉以后支持的变量。因此不采用这两种做法，也不通过替换真实解析器、跳过测试或放宽数量断言来避免失败。代价是两个平台输入需要显式传递；测试无需改动进程环境，失败信息只报告匹配结果，不输出环境值或凭据。

### 以暂存改动生成草稿

生成依据是提交面板中当前变更列表的暂存改动（`desktop/internal/workbench/aicommit.go`）。Core 的 `git.commitMessageContext` 采集证据，并基于完整未截断的内容、仓库状态和索引标志生成令牌；应用生成结果前重新核对这个令牌，状态变化时不应用结果。

采集的证据有上限：超过 Git 补丁输出上限或读取不完整时中止，不把部分结果当成完整证据。环境文件和常见凭据路径在发送前拒绝。未跟踪目录展开后逐文件检查敏感名称。字符预算按文件分配，截断必须标识，提示词禁止推断被省略的部分。

已有草稿须确认替换；确认期间继续修改的内容仍优先保留。工作区、分支或暂存范围变化后，不应用结果。

### 请求边界与失败行为

支持 Responses、Chat Completions 和 Anthropic Messages 三种协议。网络请求和响应大小有上限，取消会使宿主丢弃正在等待的 HTTP 请求。

输出预算同时包含模型推理和最终文本，因此不能按短标题的长度直接设置额度。即使已经返回部分文本，额度耗尽也应提示重试，不能把未完成的标题当作成功结果。

默认仅允许 HTTPS；HTTP 需要服务商级开关。禁止 URL 内嵌账号密码、查询参数和片段，禁止 HTTP 自动重定向，避免把认证信息带到未选择的地址。错误通过稳定代码转为提示，不直接展示服务商响应正文或含凭据的网络错误。

## 考虑过的备选方案

- **继续复用行内编辑接口**：提交输入、配置与草稿生命周期都不是编辑器修改语义，继续使用会让两个功能互相牵制。因此只复用成熟的 Git、HTTP 与凭据能力，建立独立的提交服务。
- **把提示词逻辑直接写在界面层**：会让纯解析和协议语义在各平台重复一份。因此规则放在共享的 Core。
- **复制导入的密钥到 Lithe 设置**：实现简单，但密钥轮换不会自动生效，且容易进入设置导出，因此采用来源引用和请求时重读。
- **自动提交生成结果**：节省一步操作，却取消了用户检查和编辑的机会，因此 AI 入口始终只生成草稿。
- **只读取工作区中被勾选的文件**：与提交实际包含的内容不一致，会生成另一组内容的说明，因此采用暂存改动。

## 后果

用户可以独立控制提交信息的服务商和格式，也能复用本机 API 配置。提交生成的模型字段与聊天的模型字段互不影响。

代价是生成前后各读取一次证据，以换取更可靠的过期结果判断。字符预算会省略部分大文件内容，超过 Git 补丁输出上限时生成会明确失败，不会发送或接受不完整证据。

Codex/Claude 的 OAuth 登录不等同于可用的 API 密钥，本次不实现 CLI 登录令牌刷新或代理 CLI 调用。标题长度只作为模型指令，不强制切断生成的标题。推理强度由服务商决定是否支持。

## 验证

以下命令针对移除内置入口前的版本。

- `scripts/desktop/desktop-go.sh test ./internal/ai/... ./internal/workbench/...`：配置解析、凭据不序列化、协议映射、截断和错误边界。
- `TestProviderDiscoveryUsesRealCoreParser`：无配置、两个单独来源、Claude 纯环境配置、双源并存和配置目录覆写；即使运行测试的进程带有 Claude 环境变量，结果也只取决于显式快照。
- Core 仓库的 [AI 提交契约](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/contracts/ai-commit.md) 与 [共享夹具](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/fixtures/ai/commit-generation-v1.json)。
- `./scripts/agent-notes/verify-agent-notes.sh`

具体执行结果与使用步骤记录在 [实现文档](https://github.com/1lck/Lithe-IDEA/blob/a79e406e2e58ffde17a5f66cff3162ca39e1cde6/docs/development/windows-ai-commit.md)。

## 适用范围

- `desktop/internal/ai/commit.go`
- `desktop/internal/ai/http.go`
- `desktop/internal/ai/provider.go`
- `desktop/internal/ai/provider_test.go`
- `desktop/internal/workbench/aicommit.go`
- `desktop/internal/credentials/backend_darwin.go`
- `desktop/internal/credentials/backend_other.go`
- Core 仓库的 [AI 模块](https://github.com/Lithe-IDEA/Lithe-core-rust/tree/main/rust/crates/ai)，以 [Lithe-core-rust](https://github.com/Lithe-IDEA/Lithe-core-rust) 当前固定的修订为准。
