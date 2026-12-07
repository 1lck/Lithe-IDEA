# Agent 笔记：非维护者必须通过 Issue 表单提交

状态：已实现

## 先说结论

`blank_issues_enabled: false` 只隐藏网页上的空白 Issue 入口，挡不住 API、`gh issue create` 和第三方客户端。由于自托管的 `lithe-bot-console`（`lithe-code-review` GitHub App）已到期停用，确定性的表单门禁、表单自动打标签和 Issue 认领（`/assign`、`/unassign` 及每日过期巡检）现已迁回仓库内的 GitHub Actions（`.github/workflows/lithe-issue-triage.yml` 和 `.github/workflows/lithe-issue-claim.yml`），逻辑集中在 `scripts/ci/lithe-issue-triage/` 和 `scripts/ci/lithe-issue-claim/`；原先由外部 Bot 承担的 AI 模型分诊随 Bot 一并退役。仓库 owner 和协作者直接放行，其他作者既没有 `issue-form:*` 标签、正文也不含任一表单全部必填字段的 Issue 会收到双语说明并以 `not_planned` 关闭；拿不准（包括协作者接口返回非 404 错误）的情况一律保留，由每日巡检补查。

## 问题

#988 是一个正文为空、没有经过表单的 Issue。只检查正文是否为空不够：通过 API 随便写一句话，同样绕过了表单，表单里的平台、模块、优先级等字段都缺失，也无法自动分类。

需要一个普通用户无法伪造、只有表单才会产生的信号；同时在自托管 Bot 退役后，必须保证认领命令（`/assign`、`/unassign`）和表单检查不依赖外部常驻服务，也不会因为每条普通评论拉起 runner 而再次触发 Actions 用量告警。

## 决策

### 用表单标签作为来源证明

Issue 表单（`.github/ISSUE_TEMPLATE/*.yml` 定义的结构化模板）顶层的 `labels:` 会在提交时自动加到 Issue 上，与提交者权限无关。REST API 创建 Issue 时，没有 push 权限的用户传入的 labels 会被 GitHub 静默丢弃；网页 URL 里的 `labels=` 参数同样要求打标签权限。所以普通用户只有通过表单才能得到 `issue-form:*` 标签。

### 标签缺失时按必填字段识别

只认标签的判定在 2026-10 实际失效过：`issue-form:bug` 标签有一段时间不存在，GitHub 会静默丢弃表单里不存在的标签，旧判定在“标签缺失”时放行，于是那段时间提交的 Issue 都没有被检查（例如 #1079、#1137）。另一次是 GitHub Actions 在账号解封期间没有正常执行，#1160 这个空白 Issue 留了下来。

因此现在用“有 `issue-form:*` 标签，或者正文包含某个表单全部必填字段的 `### 字段名`”判定为使用了表单。旧方案曾以“可以照抄结构伪造”否决按正文结构识别，这次改变取舍的理由是：门禁要保证的是维护者拿到表单要求的信息，照抄全部必填字段并填写的人已经提供了这些信息；而只认标签的方案一旦标签缺失就整体失效。必填字段清单集中在 `scripts/ci/lithe-issue-triage/rules.mjs`（`FORMS`），并通过测试与 `.github/ISSUE_TEMPLATE/*.yml` 自动比对校验。

### 谁可以不用表单

仓库 owner 和协作者（`GET /repos/{owner}/{repo}/collaborators/{username}` 返回 204，任意权限级别）可以直接提交 Issue。之前只放行 write 以上权限，维护者明确要求所有协作者都可以不用表单。不要用 `author_association` 判断：`OWNER` 可以直接放行，其余取值不等于协作者身份。当该接口因令牌权限等原因返回 `403` 或网络错误时，判定为权限未知（`null`），门禁返回 `skip` 保持 Issue 打开。

### 判定顺序

`gateDecision` 返回 `allow`、`close` 或 `skip`，只有 `close` 会评论并关闭：

1. 不是开放状态的 Issue、Pull Request、缺少作者信息：`skip`。
2. 作者是 Bot：`allow`。只有维护者安装的 App 或 workflow 才能以 Bot 身份建 Issue。
3. 作者是 owner：`allow`。
4. Issue 创建于 2026-10-01（规则生效）之前：`allow`，规则不追溯。
5. 触发者不是作者（维护者转移或重新打开 Issue）：`skip`。作者自己重新打开会再次检查。
6. 查询协作者身份失败：`skip`。
7. 作者是协作者：`allow`。
8. 使用了表单（标签或必填字段）：`allow`。
9. 其余情况：先评论（带 `<!-- lithe-issue-form-gate -->`，不重复评论），再以 `not_planned` 关闭。关闭前重新读取一次 Issue 并重新判定，避免 GitHub 刚补上表单标签或维护者刚处理过。

### 每日补查与认领巡检

- **表单门禁补查**（`lithe-issue-triage.yml` 每日 `23 2 * * *`）：检查规则生效后提交、仍然打开的 Issue，关闭漏掉的空白 Issue。被非作者（维护者）重新打开过的 Issue 视为维护者的决定，不再关闭。
- **Issue 认领与过期巡检**（`lithe-issue-claim.yml`）：处理普通 Issue 上的 `/assign` 与 `/unassign`，并在每日 `17 2 * * *` 检查 `claimed` 标签——30 天无进展提醒并加 `stale-claim`，再过 7 天自动释放。状态标记以 `github-actions[bot]` 和维护者评论首行的 `<!-- lithe-claim:... -->` 为准；若 Issue 已有正式负责人但缺少有效标记（例如旧 Bot 已失效的历史 Issue），保留 `claimed` 标签不清理。

### 按表单内容打标签

新建或编辑 Issue 时，按表单里选的优先级、平台、模块和标题前缀增删 `P*`、`platform:*`、`area:*`、`bug`、`enhancement`。只改这些托管标签，不用 `setLabels` 整体替换，否则会抹掉 GitHub 稍后补上的 `issue-form:*` 等标签。

### 正确做法

- 新增或修改表单：在 `.github/ISSUE_TEMPLATE/*.yml` 更新 `labels:` 与必填字段后，同步更新 `scripts/ci/lithe-issue-triage/rules.mjs` 的 `FORMS` 及映射表，并运行 `lithe-issue-triage.test.mjs` 的模板同步测试。
- 误关时：由维护者重新打开 Issue，门禁与每日补查都不会再关闭它。
- 修改自动化逻辑：直接修改 `scripts/ci/` 下的模块并在同目录补测试，不在 workflow YAML 里内嵌复杂脚本。

### 不要这样做

- 不要改成只检查正文是否为空，API 写一句话就能绕过。
- 不要用 `author_association` 判断协作者身份。
- 不要在标签缺失时直接放行全部 Issue，那正是 2026-10 的漏洞来源。
- 不要去掉 `lithe-issue-claim.yml` 的 job 级 `if:` 评论过滤条件，否则每条普通评论和 PR 评论都会分配 runner 并浪费 Actions 配额。

## 考虑过的备选方案

### 只拦截空正文

实现最简单，但 API 或 CLI 写任意一句话即可绕过，而这类 Issue 同样缺少表单字段，所以没有采用。

### 只认表单标签

信号无法伪造，但标签缺失或被归档时只能整体放行，2026-10 已经因此失效一次。现在改为标签和必填字段二选一。

### 仓库级只允许协作者创建 Issue

服务端彻底限制，但普通用户将完全无法反馈问题，违背开放反馈的目标，所以没有采用。

### 继续依赖自托管 `lithe-bot-console`

曾把认领、表单门禁、打标签和模型分诊迁到 VPS 上的自托管 Bot 以减少 Actions 次数。但外部 GitHub App 与服务器生命周期到期后自动化会整体停摆，恢复维护成本高，因此改回仓库内零外部依赖的 GitHub Actions；模型分诊随 Bot 退役。通过以下三点规避此前的 Actions 用量问题：`lithe-issue-claim.yml` 在 job 级 `if:` 过滤 `pull_request == null`、非 Bot 以及包含 `/assign` 或 `/unassign`，普通评论零 runner 开销；门禁与打标签合并进同一个 `lithe-issue-triage.yml`，使 `issues` 触发减半；工作流均采用 `sparse-checkout: scripts/ci` 减少检出耗时。

## 后果

- 收益：零外部服务或密钥依赖，随仓库版本库直接演进与测试；普通评论不分配 runner，表单规则与模板同步受 CI 单测约束。
- 代价：AI 模型分诊不再运行；每条普通 Issue/PR 评论仍会在 Actions 列表产生一条 skipped 记录，但消耗 0 分钟 runner 配额。
- 代价：`GITHUB_TOKEN` 只有 `contents: read` 和 `issues: write` 权限；若 GitHub 对特定仓库策略限制 `GET /collaborators/{username}`，该检查会安全降级为 `skip`（不误关合法 Issue）。
- 重新评估触发条件：GitHub 提供原生的“必须使用表单”设置；新增或改名表单、修改必填字段；评论、标签或认领过期策略改变。

## 验证

```bash
node --test scripts/ci/common/github-api.test.mjs scripts/ci/lithe-issue-claim/lithe-issue-claim.test.mjs scripts/ci/lithe-issue-triage/lithe-issue-triage.test.mjs
actionlint .github/workflows/lithe-issue-claim.yml .github/workflows/lithe-issue-triage.yml .github/workflows/desktop-ci.yml
./scripts/agent-notes/verify-agent-notes.sh
```

测试使用内存中的 GitHub REST 替身和注入时钟，不访问网络，覆盖表单识别（含真实模板 YAML 同步校验）、托管标签增删、非表单空白 Issue 评论关闭与防重复评论、协作者与维护者重开豁免、协作者查询失败安全跳过、每日表单补查、`/assign` 与 `/unassign` 权限及兜底登记、历史无标记有负责人 Issue 保护、30 天提醒与 7 天自动释放。

## 适用范围

- `.github/ISSUE_TEMPLATE/bug_report.yml`
- `.github/ISSUE_TEMPLATE/feature_request.yml`
- `.github/ISSUE_TEMPLATE/config.yml`
- `.github/workflows/lithe-issue-triage.yml`
- `.github/workflows/lithe-issue-claim.yml`
- `scripts/ci/lithe-issue-triage/`
- `scripts/ci/lithe-issue-claim/`
- `scripts/ci/common/github-api.mjs`
