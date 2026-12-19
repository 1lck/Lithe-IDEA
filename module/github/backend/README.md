# GitHub 后端

## 运行条件与权限

- 当前实现面向 macOS（Darwin `posix_spawn`，Zig 0.17.1 及以上 + libc）。插件包带后端，不带 GitHub CLI。需要宿主进程的 `PATH` 能找到可执行的 `gh`（只查绝对目录，取首个匹配，不经过 shell）。GUI 的 PATH 可能与终端不同。
- 使用支持 `gh repo view --json nameWithOwner,url`、`gh pr checkout` 和 `gh api --hostname github.com --method GET|POST|PUT --include` 的 GitHub CLI。先以同一用户执行 `gh auth login --hostname github.com`，用 `gh auth status --hostname github.com` 检查持久登录。自动识别还依赖系统 Git 和可识别的工作区远端。显式 `repo` 跳过识别。
- 子进程只继承绝对路径形式的 `HOME`、`GH_CONFIG_DIR`、`XDG_CONFIG_HOME`；PATH 固定为 `/usr/bin:/bin:/usr/sbin:/sbin`，固定 GH_HOST 为 github.com，关闭提示、分页、颜色和更新通知。**不转发 GH_TOKEN、GITHUB_TOKEN 或代理环境变量**。仅靠环境变量登录的终端能用不代表后端能用。stdin 和 stderr 指向 `/dev/null`，后端不自行读写令牌。
- 清单权限为 `ui.contribute`（视图和命令）、`backend.launch`（启动后端）、`workspace.metadata`（自动识别时查询工作区）。这些不是 GitHub 授权，也不代表对子进程的沙箱隔离。`gh` 需要本机配置/钥匙串访问和 GitHub 网络连接；只对可信 PATH 和工作区使用。
- 浏览需要 GitHub 身份能读取目标仓库及其 Pull requests、Issues、Checks；按 PR 查检查还须读 PR。通知读取的是当前用户的通知和线程，需支持该端点的用户授权（classic token 的 `notifications` 或 `repo` scope，不能假设细粒度令牌支持通知）。收件箱用 `involves:@me` 搜索，跨仓库。私库还需相应仓库访问，组织可能要求 SSO。
- `github.act` 是写操作：评论需 Issues 写权限，评审、合并、新建 PR 需 Pull requests 写权限（合并还需 Contents 写权限并满足分支保护）。权限不足或 GitHub 拒绝时返回 `ok:false` 和 GitHub 给出的原因。检出在工作区目录运行 `gh pr checkout`，会改动本地工作树和分支。后端不扩权、不登录、不标记已读。CLI 自身的登录授权可能比这些调用更宽。

## stdio 协议

双向 JSON-RPC 2.0，UTF-8，逐帧 `Content-Length: <正文的字节数>\r\n\r\n` 后紧跟一个 JSON 对象。stdout 只写协议帧，响应可乱序，也可能夹有宿主请求或日志通知。以下省略帧头：

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"locale":"zh-CN","capabilities":{"experimental":{"litheFunctions":{"versions":[0]},"litheLogging":{"versions":[0]}}}}}
{"jsonrpc":"2.0","id":"list-1","method":"lithe/function/invoke","params":{"functionID":"github.list","operationID":"view.1","params":{"kind":"pulls","repo":"owner/name","page":1}}}
{"jsonrpc":"2.0","id":3,"method":"lithe/function/invoke","params":{"functionID":"github.detail","operationID":"view.2","params":{"kind":"pulls","repo":"owner/name","number":7}}}
{"jsonrpc":"2.0","id":4,"method":"lithe/function/invoke","params":{"functionID":"github.act","operationID":"view.3","params":{"repo":"owner/name","action":"comment","number":7,"body":"LGTM"}}}
{"jsonrpc":"2.0","method":"$/cancelRequest","params":{"id":"list-1"}}
```

1. 先等 `initialize` 响应，两个实验能力均须包含版本 0，返回协商版本和函数列表；locale 以 zh 开头时使用中文错误消息，否则英文。
2. 请求 `id` 为整数或 ≤128 字节的字符串，`2` 与 `"2"` 不同。未完成的 ID 不得重复（重复返回 `id:null`、`-32600`，不替换原任务）。`operationID` 是日志关联标识，不用于取消；与 `contextID` 一样须为 1–128 个 ASCII 字母、数字或 `._:/-$`，不要包含敏感信息。
3. `params.params.repo` 是 `owner/name`。缺省或空串时在外层 `params.context` 提供 `{"contextID":"demo","generation":1}`（正整数）。后端以独立递增 ID 请求 `lithe/host/getCapabilities`，确认 `services.workspace.methods` 包含 `lithe/host/workspace/getContext` 后以 `{context:{contextID,generation}}` 查询。仅接受相同 ID 和代际、`authority.kind=local`、单个 `folders[].path`（绝对路径、无 NUL、≤4096 字节）；在该目录运行 `gh repo view`，校验 github.com URL。其他情况请显式指定仓库。
4. `github.list` 返回 `{repo,items:[{number,title,state,url,author,repo,pull}],hasNext}`，`hasNext` 仅据 Link 的 next 标记，不跟随链接；项内 `repo`/`pull` 只对收件箱有值。`github.detail` 返回 `{title,body,state,url,author,branch,comments:[{author,body,created}],moreComments}`；`branch`（`head 标签 → base`）只对 PR 有值，评论只对 PR 和 Issue 抓取，最多 100 条，更多时 `moreComments` 为真。PR 的 `state` 会细化为 `draft` 或 `merged`。`number` 为整数，最大 9007199254740991，详情必须大于零。每页 20 项，`page` 默认 1，范围 1–10000，Issue 和收件箱搜索最多 50 页。

| kind | 列表 | 详情 number / body |
|---|---|---|
| pulls | 开放 PR | PR 编号 / 正文 |
| issues | 搜索开放 Issue，按更新时间倒序，不混入 PR | Issue 编号 / 正文 |
| notifications | 当前用户在该仓库的通知，含已读 | 线程 ID / reason，校验所属仓库 |
| checks | 最新 check runs；正数 number 先解析 PR head SHA，否则用远端 HEAD | check run ID / summary 或 text |
| files | `number` 指定 PR 的变更文件，`state` 为文件状态，`author` 为 `+增 −删` | `pr` 为 PR 编号、`number` 为文件序号（从 1 起）/ patch |
| inbox | 与当前用户有关的开放 PR 和 Issue（`involves:@me`），`repo` 可省略，省略时不查询工作区 | 不支持，按项内 `repo` 和 `pull` 用 pulls 或 issues 查详情 |

5. `github.act` 返回 `{ok,number,url,message}`。`ok:false` 表示请求已到达 GitHub 但被拒（权限、分支保护、冲突等），`message` 为 GitHub 的原因，≤512 字节；网络或 CLI 失败仍按下文的错误返回。动作由 `action` 指定：

| action | 参数 | GitHub 调用 |
|---|---|---|
| comment | `number`、非空 `body` | POST issues/{n}/comments（PR 与 Issue 共用） |
| review | `number`、`event`（APPROVE / REQUEST_CHANGES / COMMENT）、`body`（APPROVE 外必填） | POST pulls/{n}/reviews |
| merge | `number`、`method`（merge / squash / rebase） | PUT pulls/{n}/merge |
| create | `title`（去首尾空白后非空，≤256）、`head`、`base`（空则先取仓库默认分支）、`body`、`draft` | POST pulls；`number`、`url` 为新 PR |
| checkout | `number`；`repo` 可选，提供时须与工作区识别出的仓库一致 | 在工作区目录运行 `gh pr checkout {n}`，必须带 `context` |

`body` ≤64 KiB。分支名须为合法 Git 引用（不含 `..`、`//`、`@{`，不以 `-`、`/` 开头，不以 `/`、`.`、`.lock` 结尾），且 `head` 不能等于 `base`。参数不合法时返回 `-32602`，不运行 `gh`。写操作被取消后结果未知：请求可能已到达 GitHub。

## 并发、取消与关闭

单后端共 **64** 个未完成调用（含等待宿主、排队和运行），满时新调用返回 `github.busy`。最多同时运行 **4** 个直接 `gh` 子进程。等待宿主不占进程位；就绪任务按入队顺序启动，同一调用的识别、PR 查询、抓取串行复用该位置。没有业务超时：一条慢请求不阻塞其他空位；若四条都不退出，队列会等待，需调用方取消。上游限流、网络及 CLI 自身限制仍适用。

`$/cancelRequest` 是通知，按原始请求 ID 移除排队任务、转发对未完成宿主请求的取消或终止目标进程组并回收子进程。原调用返回 `-32800/github.cancelled`；忽略未知取消和迟到的宿主响应。`shutdown` 请求先逐个取消全部调用，再返回 `result:null`，随后发送 `exit` 通知。直接 `exit` 或 stdin EOF 清理全部任务，不保证再回包。

## 错误、日志与边界

错误分类见 `error.data.code`。`github.act` 被 GitHub 拒绝时不走错误，而是 `ok:false`。协议错误包括 `-32700` 解析失败、`-32600` 请求无效、`-32601` 未知方法、`-32002` 未就绪、`-32602` 参数无效。业务失败为 `-32000`，包括 `github.workspace`、`github.missing`、`github.auth`（gh 退出码 4）、`github.busy`、`github.limit`、`github.response`、`github.unavailable`（含其他 gh 非零退出，不能据此区分权限、网络或限流）。

`lithe/log` 是通知，级别由宿主目录根据 `kind` 决定，不传自由文本或自定级别。

| 宿主级别 | kind | 本后端行为 |
|---|---|---|
| ERROR | operationFailed | 业务失败、已接收调用的参数错误及容量拒绝，在错误响应前发送 |
| WARN | degraded / recovered | 当前无降级或恢复事件，不发送 |
| INFO | operationFinished | 成功只回结果，不发送 |
| DEBUG / TRACE | 无 | 不输出调试帧或原始 CLI 数据 |

取消及直接协议拒绝不发操作日志。失败通知字段仅 `kind`、`operation`（函数名）、`operationId`、`durationMs`（含等待与排队，满载拒绝为 0）、`code`；不附仓库、路径、正文、命令行或凭据。

输入帧头 ≤8 KiB、正文 ≤256 KiB；单次 gh stdout ≤2 MiB、HTTP 头分隔符前 ≤32 KiB；JSON 深度 ≤48，字符串外逗号与冒号共 ≤60000；单个输出 JSON ≤1 MiB。非法帧头、截断或传输失败可终止会话。stdout 单帧写入有 500 ms 传输保护，宿主必须持续读；子进程 stdout EOF 后每 10 ms 非阻塞检查退出。两者都不是查询截止时间。

## 离线验证

在插件根目录使用 Zig 0.17.1 或更高版本、Xcode 命令行工具和 Python 3.9+，不运行打包脚本：

```sh
zig fmt --check backend/*.zig
mkdir -p backend/.build
zig build-obj backend/main.zig -lc -fcompiler-rt -O ReleaseSafe -femit-bin=backend/.build/check.o
xcrun clang -mmacosx-version-min=13.0 backend/.build/check.o -o backend/.build/check
python3 backend/test_async.py backend/.build/check -v
```

测试通过临时 PATH 和 Unix socket 控制假 `gh`，写操作、文件和收件箱用预置应答并记录参数，不访问真实账户或网络。测试等待上限只用于检测卡死，不改变生产行为。
