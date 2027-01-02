# GitHub 后端

## 运行条件与权限

- 目标为 macOS 和 Linux GNU 的 x86_64、arm64，以及 Windows GNU x86_64，Zig 0.17.1 + libc。REST、GraphQL 和 OAuth 均通过 `lithe/host/network/request`；不启动 GitHub CLI、终端或直接 HTTP 客户端。
- 仅本地 origin 探测、分支、发布与检出使用 Git。在 PATH 绝对目录查找 git（Windows 为 git.exe），无 shell 回退，禁用 Git 交互提示。Git 的授权与插件登录独立。
- Git 只继承白名单绝对路径：HOME、XDG_CONFIG_HOME、SSH_AUTH_SOCK；Linux 另有 XDG_RUNTIME_DIR；Windows 另有 USERPROFILE、APPDATA、LOCALAPPDATA、SystemRoot、TEMP、TMP 和 ComSpec。子进程 PATH 重建，不传 GitHub 令牌。
- 子进程 stdin、stderr 指向空设备。评论、评审和创建 PR 使用 JSON 请求体，正文不进入子进程参数或管道。
- 宿主以可写插件状态目录作为后端工作目录；`github.repos` 在其中原子替换 `github-repositories.json`。工作区路径只传给对应子进程，Windows 支持绝对盘符路径和 UNC 共享路径。
- 权限：`ui.contribute`、`backend.launch`、`workspace.metadata`、`editor.open`、`browser.open`、`window.messages`、`window.progress`、`credentials.store`、`network.request`、`views.refresh`。Core 的 backend.hostServices 与桌面实际注册服务取交集（`pluginhost/launch.go:GrantServices`）。凭据服务名为 `credentials`，网络授权按完整方法名，未授予时不尝试其他凭据源或网络。
- 浏览需要 GitHub 身份能读取目标仓库及其 Pull requests、Issues、Checks；按 PR 查检查还须读 PR。通知读取的是当前用户的通知和线程，需支持该端点的用户授权（classic token 的 `notifications` 或 `repo` scope，不能假设细粒度令牌支持通知）。指定仓库的开放列表使用 GraphQL，个人搜索使用 `involves:@me`。私库还需相应仓库访问，组织可能要求 SSO。
- `github.act` 是写操作：评论需 Issues 写权限，评审、合并、新建 PR 需 Pull requests 写权限（合并还需 Contents 写权限并满足分支保护）。权限不足或 GitHub 拒绝时返回 `ok:false` 和 GitHub 给出的原因。检出由 Git 从 `origin` 获取 PR，并且只创建新分支，不复用或重置已有分支。已读标记只在前端，不修改 GitHub 通知。
- `github.avatar` 从 `avatars.githubusercontent.com` 取用户头像，不带 Authorization。
- `github.openEditor` 接受 `repo`、`kind`（`issues` 或 `pulls`）和 `number`，使用宿主附加的上下文调用 `lithe/host/editor/openView`，只能打开本插件声明的窗口。带 `onPage:true` 时在共用的阅读页打开，否则单独开标签；此时可带 `item`（列表里已有的标题、作者、分支等，序列化后超过 8 KiB 则忽略），由 `github.page` 原样交给阅读页，在详情到达前先显示。PR 的 `headRef` 和 `headSha` 均来自详情响应。

## 账号及本机偏好

- `github.account`：`login` 使用固定公开客户端请求 `https://github.com/login/device/code`，scope 为 `repo read:user`。仅返回 `userCode`；`wait` 必须带相同短码、工作区 ID 和代际，消费一次性挑战。按 interval 等待，处理 authorization_pending、slow_down、拒绝、取消和到期。固定 `https://github.com/login/oauth/access_token` 返回 Bearer 后先查 `/user`，再通过 `lithe/host/credentials/set` 写入当前插件的 `github.com.device.v1`。无客户端密钥或配置覆盖。
- `status` 经 `credentials/get` 和 `/user` 校验。缺失或 401 返回空 login；普通 API 此时返回 `{signedOut:true}`。存储拒绝、超限或网络失败不等于注销。`logout` 复核 `login` 一致才调用 `credentials/delete`，不远端撤销。取消已发出的存储操作不能保证回滚。凭据方法按插件 ID 隔离，不接受 workspace 参数；托管网络必须带有效上下文。
- `github.repos` 支持 get/add/select/remove/color。最多 64 个 owner/repo，忽略大小写去重；registered 为字符串数组，selected 为可选字符串，旧对象格式拒绝且不迁移，未命中选择跟随 origin。只在工作目录读写，拒绝符号链接、未知字段、损坏及超限文件；独立锁文件非阻塞保护读改写、原子替换及重读。color 参数为 status、previous、color，后两者是空串或 #RRGGBB；previous 不匹配拒绝覆盖，空 color 恢复默认值。

## stdio 协议

双向 JSON-RPC 2.0，UTF-8，逐帧 `Content-Length: <正文的字节数>\r\n\r\n` 后紧跟一个 JSON 对象。stdout 只写协议帧，响应可乱序，也可能夹有宿主请求或日志通知。以下省略帧头：

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"locale":"zh-CN","capabilities":{"experimental":{"litheFunctions":{"versions":[0]},"litheLogging":{"versions":[0]}}}}}
{"jsonrpc":"2.0","id":"list-1","method":"lithe/function/invoke","params":{"context":{"contextID":"demo","generation":1},"functionID":"github.list","operationID":"view.1","params":{"kind":"pulls","repo":"owner/name","page":1}}}
{"jsonrpc":"2.0","id":3,"method":"lithe/function/invoke","params":{"context":{"contextID":"demo","generation":1},"functionID":"github.detail","operationID":"view.2","params":{"kind":"pulls","repo":"owner/name","number":7}}}
{"jsonrpc":"2.0","id":4,"method":"lithe/function/invoke","params":{"context":{"contextID":"demo","generation":1},"functionID":"github.act","operationID":"view.3","params":{"repo":"owner/name","action":"comment","number":7,"body":"LGTM"}}}
{"jsonrpc":"2.0","method":"$/cancelRequest","params":{"id":"list-1"}}
```

1. 先等 `initialize` 响应，两个实验能力均须包含版本 0，返回协商版本和函数列表；locale 以 zh 开头时使用中文错误消息，否则英文。
2. 请求 `id` 为整数或 ≤128 字节的字符串，`2` 与 `"2"` 不同。未完成的 ID 不得重复（重复返回 `id:null`、`-32600`，不替换原任务）。`operationID` 是日志关联标识，不用于取消；与 `contextID` 一样须为 1–128 个 ASCII 字母、数字或 `._:/-$`，不要包含敏感信息。
3. 除 `github.repos` 外必须提供有效 `params.context`（contextID 和正整数 generation）。显式仓库使用 `owner/name`。自动识别和 Git 操作先用 `lithe/host/getCapabilities` 确认 `lithe/host/workspace/getContext` 可用，核对 ID、代际、local authority 和唯一目录绝对路径。缺少授权或工作区立即失败，不尝试个人搜索。Git 使用 `remote get-url origin`。
4. `github.list` 返回 `{repo,items,hasNext}`。REST 只看 Link 的 next 标记，不跟随链接；默认 20 项，搜索最多 50 页。GraphQL 两类各 10 条，独立游标最多各 100 条，更多标记 partial。`labelColors` 与 `labels` 顺序一致，为不带 `#` 的六位色值。变更文件按页合并，至多 1500 个。`github.detail` 的 `number` 为 1–9007199254740991。PR 和 Issue 的详情各用一次 GraphQL 取全；GraphQL 拒绝、缺数据或超过响应上限时退回 REST，分两次取。Issue 评论每页 10 条，page 为 1–10000；从第 2 页起仅用 REST 请求评论。

| kind | 列表 | 详情 number / body |
|---|---|---|
| pulls | 开放 PR | PR 编号 / 正文 |
| issues | 搜索开放 Issue，按更新时间倒序，不混入 PR | Issue 编号 / 正文 |
| notifications | 当前用户在该仓库的通知，含已读 | 线程 ID / reason，校验所属仓库 |
| checks | 最新 check runs；正数 number 先解析 PR head SHA，否则用远端 HEAD | check run ID / summary 或 text |
| files | `number` 指定 PR 的变更文件，含 `additions`、`deletions` 和 `viewed`；带 `sha`（40 位）时为该提交的文件，没有 `viewed` | `pr` 为 PR 编号、`number` 为文件序号（从 1 起）/ patch |
| patches | `number` 指定 PR、`page` 指定第几批（每批 10 个文件），返回 `{patches:[{number,title,body}]}`，`number` 与 `files` 的文件序号一致；`sha` 同上，`headSha` 是所读 PR 的提交，只用于区分缓存。整批超过响应上限时返回空数组，由前端逐个读取 | 不支持 |
| timeline | `number` 指定 PR 的动态，返回 `{events,before}`；请求团队评审时 `text` 为空，因为读取团队名称需要 `read:org`；`before` 非空时原样传回可取更早的内容 | 不支持 |
| artifacts | `number` 指定 PR 最新提交的 Actions 构件，`author` 为工作流名称 | 不支持 |
| inbox | 指定仓库查 GraphQL 开放 PR/Issue；有效本地工作区找不到 GitHub origin 时查 `involves:@me` | 不支持；按项内 repo 和 pull 查详情 |

新建 PR 的选项来自三个只读函数：

- `github.branch` 返回 `{branch,published,base,branches}`。`branches` 是本地 origin 跟踪引用的名字，最近有提交的在前，最多 1000 个。用本地 Git 是因为 GitHub 的 `refs` 不能按提交时间排列分支。
- `github.options {repo}` 返回 `{base,assign,labels,labelColors,users,milestones,templates}`。`users` 和 `labels` 各取前 100 个，`milestones` 是前 50 个开放的里程碑，项为 `{number,title}`；`templates` 是 PR 模板，项为 `{name,body}`。`assign:false` 表示账号只有读取权限，不能设置评审人、指派、标签和里程碑。
- `github.commits {repo,head,base}` 返回 `{ahead,behind,commits}`，`commits` 从旧到新，最多 20 个，项为 `{title,body}`。它不带补丁，大分支的 `github.compare` 可能超过 128 KiB 的响应上限。

`github.compare` 接受 repo、head、base，空 base 首先查 default_branch，再读 compare 首批 10 个提交和最多 300 个文件；返回 base、ahead、behind、commits、files、partial。未提供 patch 时只显示统计，不伪造内容。

5. `github.act` 通常返回 `{ok,number,url,message}`。`ok:false` 表示前置检查不通过、Git 操作失败或 GitHub 拒绝，`message` 为原因，≤512 字节。动作由 `action` 指定：

| action | 参数 | GitHub 调用 |
|---|---|---|
| comment | `number`、非空 `body` | POST issues/{n}/comments（PR 与 Issue 共用） |
| review | `number`、`event`（APPROVE / REQUEST_CHANGES / COMMENT）、`body`（APPROVE 外必填）；发送 AI 评审时另传 `headSha` 和 `reviewId` | POST pulls/{n}/reviews；有 `headSha` 时绑定该提交，成功后把 `reviewId` 记为已发送 |
| merge | `repo`、`number`、`headSha`、`method`（merge / squash / rebase） | GET pulls/{n} 核对编号、`open`、非草稿、未合并、明确 `mergeable:true` 和 SHA 后才 PUT pulls/{n}/merge（带 `sha`）；仅 `merged:true` 且 HTTP 成功才报成功 |
| create | `title`（去首尾空白后非空，≤256）、`head`、`base`（空则先取仓库默认分支）、`body`、`draft`；可选 `labels`、`assignees`、`reviewers`（各 ≤50 项）和 `milestone` 编号 | POST pulls；`number`、`url` 为新 PR。随后依次设置标签、指派和里程碑、评审人；其中一项失败时仍返回 `ok:true`，`message` 写明哪项没有设置及原因 |
| publishPreview | `repo`、`head`，外层带 `context` | 只读；返回 branch、headSha 和 previewToken，绑定工作区、推送地址及提交 |
| publish | 同上并传 previewToken | 重查并比对后仅推送该 SHA 至 origin 同名分支，禁用自动附带标签，不强推 |
| checkoutPreview | `repo`、`number`、`headRef`、`headSha`，外层带 `context` | 只读预览；成功返回 `{ok:true,number,branch,previewToken}`，显示 `branch` 后再确认 |
| ready / draft | 详情返回的 `nodeId` | GraphQL：标记为可审查、转为草稿 |
| close / reopen | `number` | 关闭或重新打开 PR 或 Issue |
| viewed / unviewed | `nodeId` 和 `path` | GraphQL：设置当前账号的“已查看”标记 |
| checkout | 原样携带上述参数和 `context`，另传 `previewToken` | 复查预览，获取 `refs/pull/{n}/head` 并核对 SHA，再复查，最后 `git checkout -b` 创建分支 |

`headSha` 取自已审阅的 PR 详情（40 位十六进制），`headRef` 取自所选 PR 列表项。预览令牌（64 位十六进制）绑定后端会话、工作区和代际、PR、实际 origin、当前提交和分支。工作树不干净或目标分支有同名、父级、子级冲突时不允许检出。切换 PR、刷新、取消或失败后应重新预览。同一后端内检出与发布互斥；同一仓库同一 PR 不允许并发合并，冲突返回 `github.busy`。外部 Git 操作不受此互斥保护。

`body` ≤64 KiB。分支名须为合法 Git 引用（不含 `..`、`//`、`@{`，不以 `-`、`/` 开头，不以 `/`、`.`、`.lock` 结尾），且 `head` 不能等于 `base`。参数不合法时返回 `-32602`，不执行写入。写操作被取消后结果未知：请求可能已到达 GitHub。

6. `github.review` 管理 AI 评审。除下表注明的以外，都返回 `{settings,defaults,records}`；列表不含正文。

| action | 参数 | 行为 |
|---|---|---|
| list | 无 | 设置、默认提示词和格式、全部记录 |
| get | `id` | 返回 `{id,body}` |
| save | `prompt`（≤16 KiB）、`format`（≤8 KiB）、`agent`（空为第一个可用的）、`ask`（是否照常询问权限，默认 `false`）、`auto` | 保存设置；与默认相同的内容存为空，以后跟随默认值 |
| start | `items`：1–20 个 `{repo,number,title}` | 排队评审，已在评审中的跳过 |
| cancel / remove | `id` / `repo`、`number` | 停止；删除已结束的记录 |
| agents / open | 无 / `id` | 列出 Agent；显示评审的会话 |
| explain / ask / fix | `repo`、`number` | 为 PR 打开讲解、提问或修复问题的会话，不产生评审记录 |

失败时返回 `{ok:false,message}`，因为原生视图收不到错误的内容。记录的 `state` 为 `queued`、`running`、`waiting`、`ready`、`posted`、`cancelled` 或 `failed`，变化后以主题 `reviews` 通知视图。记录和设置保存在状态目录的 `github-reviews.json`，最多 30 条。

评审先读 PR 和变更文件（最多 300 个，差异约 140 KiB，其余只列名称），再通过 `lithe/host/functions/invoke` 调用 Agent Manager 的 [`agent.run.*`](../../agent-manager/protocol/agent-run.md)。最多同时进行 2 个，不设总时限。`ask` 为 `false` 时评审以 `unattended: true` 启动，讲解、提问和修复不带它。自动发送固定使用 `COMMENT`；发送失败时正文留作 `ready`，不自动重试。

## 缓存

打开看过的 PR 时先显示上次的内容，再在后台更新。只有参数带 `cached:true` 的请求才可能由缓存回答，手动刷新和写操作之后的重读都不带。

| 内容 | 多久内直接使用 | 之后 |
|---|---|---|
| PR、Issue 详情和变更文件 | 60 秒；GitHub 还在判断能否合并时为 0 | 30 分钟内返回旧内容并带 `stale:true`，前端显示后立即重读 |
| 某个提交的文件、差异 | 10 分钟 | 文件同上；差异直接重读 |
| 登录名 | 直到退出、令牌更换或 GitHub 返回 401 | 重新查询 `GET /user` |

- 内容只在内存里，最多 64 项、共 8 MiB，单项超过 512 KiB 不存，按最近使用淘汰。
- 每次先从宿主取得凭据再查缓存；凭据变化、缺失或返回 401 时全部清空。
- 写操作开始和结束（含失败和取消）时清除该 PR 或 Issue 的缓存，新建和发布清除全部；写入期间返回的旧读取不存。合并和检出始终向 GitHub 重新核对，不看缓存。
- 登录名保存在状态目录的 `github-identity.json`，新窗口不必先等一次网络请求。文件里另有令牌摘要的前 8 字节，用来识别令牌是否更换，不含令牌。账号弹窗里的刷新仍会查询 GitHub。

## 并发、取消与关闭

单后端最多 **64** 个未完成任务，满时返回 `github.busy`。常规 Git、取凭据和 API 任务共用 **4** 个运行位，按 ticket 排队；同一调用的连续步骤复用位置。设备码等待不占 Git 位置，授权变更与写入互斥。`github.repos` 以独立文件锁同步处理。协议无整体业务超时；托管网络每次最多 30 秒。

macOS 用 `posix_spawn`，Linux 用 `fork` / `execve`，每条命令独占一个进程组；Windows 挂起启动，加入独立的 Job Object 后再恢复。直接子进程先退出时，清理仍持有 stdout 的同组后代，再读完管道中的数据。

`$/cancelRequest` 是通知，按原始请求 ID 移除排队任务、转发对未完成宿主请求的取消或终止目标进程树并回收子进程。原调用返回 `-32800/github.cancelled`；忽略未知取消和迟到的宿主响应。`shutdown` 请求先逐个取消全部调用，再返回 `result:null`，随后发送 `exit` 通知。直接 `exit` 或 stdin EOF 清理全部任务，不保证再回包。

## 错误、日志与边界

错误分类见 `error.data.code`。`github.act` 被 GitHub 拒绝时不走错误，而是 `ok:false`。协议错误包括 `-32700` 解析失败、`-32600` 请求无效、`-32601` 未知方法、`-32002` 未就绪、`-32602` 参数无效。业务失败为 `-32000`，包括 `github.workspace`、`github.missing`、`github.auth`、`github.busy`、`github.limit`、`github.response`、`github.unavailable`（含宿主拒绝、网络或限流）、`github.scope`（登录缺少查询需要的权限）。

`lithe/log` 是通知，级别由宿主目录根据 `kind` 决定，不传自由文本或自定级别。

| 宿主级别 | kind | 本后端行为 |
|---|---|---|
| ERROR | operationFailed | 业务失败、已接收调用的参数错误及容量拒绝，在错误响应前发送 |
| WARN | degraded / recovered | 当前无降级或恢复事件，不发送 |
| INFO | operationFinished | 成功只回结果，不发送 |
| DEBUG / TRACE | 无 | 不输出调试帧或原始 Git 或网络数据 |

取消及直接协议拒绝不发操作日志。失败通知字段仅 `kind`、`operation`（函数名）、`operationId`、`durationMs`（含等待与排队，满载拒绝为 0）、`code`；不附仓库、路径、正文、命令行或凭据。

输入帧头 ≤8 KiB，输入与输出正文各 ≤1 MiB；单次 Git stdout ≤2 MiB。JSON 深度 ≤48，字符串外逗号与冒号共 ≤60000。宿主 UTF-8 请求体和响应体各 ≤131072 字节（包括 JSON 转义开销），设备流程响应 ≤8192 字节，响应头 ≤16 KiB。宿主沿用平台证书和代理，不共享 Cookie、不跟随重定向；仅 api.github.com 收到 Authorization。超限时请求失败，部分可选数据（评审线程、元数据、旧检查状态）允许降级。

## 离线验证

在插件根目录执行，无需运行打包脚本。`zig test` 可在本机验证 Windows 路径和长正文 JSON 构造；Python 3.9+ 集成测试需要 macOS 或 Linux：

```sh
zig fmt --check backend/*.zig
zig test backend/sys.zig -lc
zig test backend/github.zig -lc
zig test backend/device.zig -lc
zig test backend/cache.zig -lc
mkdir -p backend/.build
zig build-exe backend/main.zig -lc -O ReleaseSafe -femit-bin=backend/.build/check
python3 backend/test_async.py backend/.build/check -v
```

交叉编译时加 `-target <arch>-<os>`，其中 `<arch>` 为 `x86_64` 或 `aarch64`，`<os>` 为 `windows-gnu`、`linux-gnu` 或 `macos`。Windows 输出文件用 `.exe` 后缀。轻量验证可用 `zig build-obj backend/main.zig -lc -target <arch>-<os> -femit-bin=backend/.build/check.o`，不代表已在目标系统运行。

测试通过临时 PATH 和 Unix socket 控制假 Git 和离线 JSON-RPC 宿主，写操作、文件和收件箱用预置应答并记录参数，不访问真实账户或网络。测试等待上限只用于检测卡死，不改变生产行为。
