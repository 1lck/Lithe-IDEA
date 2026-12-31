# Agent 笔记：统一 VCS 模型与 Provider 接入

状态：已实现

## 先说结论

SVN 这类版本控制系统（VCS）由插件提供，宿主只认一套通用模型，界面按能力显示入口，不看 VCS 的名字。Git 暂时不接入这套模型，仍走自己的模块。没做完的是交互式认证和原生平台验收，进度看功能矩阵。

## 问题

如果每种 VCS 各写一套模块，提交面板、变更列表、文件颜色和行边标记都要复制一遍。如果把 Git 的全部能力塞进通用层，Rebase、Worktree 这些概念又会成为其他 VCS 永远实现不了的负担。

## 决策

### 谁负责什么

| 层 | 负责 | 不负责 |
| --- | --- | --- |
| Rust Core | 通用模型、根目录识别、文件归属、请求和回复的校验 | 启动进程、弹窗、存储 |
| 桌面端 | Provider 进程、监听刷新、界面、控制台 | 解析任何 VCS 的输出 |
| 插件 | 回答状态、基线内容、历史，执行提交、回滚和更新 | 界面、跨根聚合 |

字段和方法以 Core 仓库的 [VCS Provider 契约](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/contracts/vcs-provider-v1.md)为准。

### 必须遵守的规则

- **只统一各种 VCS 都有的概念。** Git 的提交图、Rebase、Worktree 和 Stash 留在 Git 模块；SVN 的锁、属性和 Cleanup 由 SVN 插件提供。
- **界面只看能力。** 没有“推送”能力就只显示“提交”。不要写 `if vcs == "svn"`。
- **修订 ID 不透明。** 宿主不解析，也不比较先后，需要时问 Provider。
- **文件归最深的根。** 归属统一问 Core 的 `vcs.ownerOf`。同一目录有两种标记时算歧义，不猜。
- **先识别，后启动。** 识别根目录只读目录项，不启动进程；需要状态时才启动 Provider，关闭工作区时停止。
- **刷新只看 Provider 声明的元数据路径。** 宿主自己的请求执行期间和刚结束时忽略这些变化，否则每次提交都会再刷新一遍。
- **重命名和移动先交给 Provider。** 失败时不退回普通磁盘操作，否则历史会断开。
- **密码不进命令参数、控制台和日志。** 现在只用命令行客户端自己的认证缓存，失败时提示用户先在命令行登录。

### SVN 插件

SVN 是[独立仓库](https://github.com/Lithe-IDEA/lithe-plugin-svn)里的插件，用 Node SDK 编写，调用用户安装的 `svn` 并解析 `--xml` 输出。主仓库只用合成 Provider 测试通用能力，不引用 SVN 插件的检出。

## 考虑过的备选方案

- **每种 VCS 一套模块。** 首个最快，但每加一种就复制一遍界面。
- **第一期就把 Git 包成 Provider。** 会把 Git 专属的结果类型带进通用层，以后更难精简。Git 接入要另写提案，并先删掉重复逻辑。
- **SVN 内置到宿主，或留在主仓库发布。** 宿主会出现 SVN 专属代码，发版也被绑在一起。
- **嵌入 SVNKit 或 libsvn。** 需要 JVM，或者为每个平台编译签名；`svn --xml` 已经稳定。
- **只用声明式命令。** 能读状态，但表达不了提交、冲突和认证这类多步操作。

## 后果

- 新的 VCS 只需要写插件，桌面端不用改。
- SVN 用户要自己安装 `svn` 和 Node。
- Git 和插件 VCS 目前是两条路径，改提交面板或文件颜色时两边都要检查。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/workbench/... -run Vcs`
- 功能矩阵条目 `vcs-subversion-and-plugin-providers` 记录两平台状态，原生验收仍是待办。

## 适用范围

- `desktop/internal/workbench/vcs.go`
- `desktop/internal/workbench/vcs_owner.go`
- `desktop/internal/workbench/vcs_observation.go`
- `desktop/internal/core/vcs.go`
- `desktop/internal/pluginservice/vcs.go`
