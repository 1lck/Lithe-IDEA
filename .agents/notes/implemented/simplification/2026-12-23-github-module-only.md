# Agent 笔记：GitHub 协作只由模块提供

状态：已实现

## 先说结论

同仓的原生模块已能提供 GitHub 协作界面。宿主删除内置窗口、账号、拉取请求（PR）和议题（Issue）详情及评审，不再维护第二套登录和编辑器状态。插件市场仍可匿名查询公开仓库，不需要安装模块或登录。

## 问题

两套入口会让用户面对不同的登录、偏好和待处理列表。只隐藏侧栏仍会留下启动时读取凭据、后台任务、命令和设置。另一方面，删除所有 GitHub 请求会使插件市场无法按最新提交读取索引，也无法展示已安装插件的版本记录。

## 决策

- 协作界面走通用插件窗口与编辑器扩展点。宿主不再注册专属菜单、快捷键或设置页，也不从旧凭据、偏好或评审记录填充模块状态。不迁移或清除旧数据。
- 删除旧 PR 描述生成和专用 Agent 评审流程，不将旧实现移入模块。模块后来重新提供的 AI 评审是另一套设计，见 [AI 评审交给 Agent 会话](../feature/2027-01-01-github-ai-review-runs-as-agent-conversation.md)。通用 Agent、提交信息生成、行内编辑、Git 和插件凭据服务仍由各自的入口提供。
- 市场复用 Core 的仓库解析、请求规划和响应规范化。只对公开 API 发送 `latestCommit` 和 `listReleases` 的匿名读取；不接受需要认证、请求体或写方法的计划。例如索引定位失败时仍回退到原始地址，不借用模块身份重试。

## 考虑过的备选方案

保留内置功能作模块缺失时的后备可以少一次安装，但登录和窗口状态仍有两个所有者。把市场查询也交给模块可以删除更多代码，却会让插件安装和更新依赖另一个可卸载组件。两者都不采用。

## 后果

宿主不再为协作功能保存账号和项目状态。代价是未安装模块时没有协作入口，原有登录和配色不会自动继承，旧版专属 AI 功能及其设置不再可用。市场匿名请求仍受公开接口限流。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run '^TestMarketplace(Pin|Releases)WithoutGitHubAccount$'`：使用模拟传输验证匿名请求、版本前缀和回退。
- `./scripts/desktop/desktop-go.sh test -tags dev ./internal/settingswindow -run '^Test(GitIsTheOnlyPageOfTheVersionControlGroup|VersionControlPageListsAndOpensGit)$'`：版本控制目录只列 Git，仍能打开并返回。
- `make check` 验证宿主；模块独立运行 `make -C module/github check`。无头检查不能证明真实账号授权或发布签名可用。

## 适用范围

- `desktop/internal/workbench/catalog.go`
- `desktop/internal/settingswindow/version_control_view.go`
- `desktop/internal/workbench/marketplace_service.go`
- `desktop/internal/githubapi/transport.go`
- `desktop/internal/core/github.go`
- `module/github/README.md`
