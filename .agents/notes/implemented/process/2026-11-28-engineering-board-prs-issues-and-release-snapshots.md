# Agent 笔记：工程看板加入跨仓库 PR 与 Issue，公开快照在发版、定时检查和手动运行时更新

状态：已实现

## 先说结论

原来的 Agent Notes 看板只展示决策。现在它是“工程看板”：除了 Note，还列出主仓库和 Lithe-IDEA 组织所有公开、未归档仓库的 PR 与 Issue，并把它们和 Note 互相关联。点任何一项都在右侧抽屉里展开，只看 PR 或 Issue 本身（标题、正文、状态、标签、关联），不看代码差异和评论内容。

公开的 Pages 页面不随每次合并更新，而是一份快照，三种情况下重新生成：每次桌面端发版成功后；每 6 小时检查一次、发现有变化时；有仓库写权限的人在页面上点“更新快照”、到 GitHub 上手动运行工作流时。要看实时的评审、CI 和冲突状态，在本地运行 `node scripts/agent-notes/serve-agent-notes-board.mjs`。Note 仍是决策的唯一来源，PR 和 Issue 的数据只是 GitHub 的只读副本。

## 问题

维护者每天要处理主仓库、Rust Core、插件仓库、Store 和 Viva fork 的 PR 与 Issue，外部贡献者也会在这些仓库里提交。原看板只读 `.agents/notes/`，看不到“哪个 PR 落地了哪个决策、哪个 Issue 还没有 PR、哪个外部 PR 在等评审”。在 GitHub 上逐个仓库翻又会丢失跨仓库的关联，例如桌面 PR 依赖的 Core PR。

同时，看板要公开发布，所以不能带私有仓库的内容；已经归档的仓库不再需要处理，也不应出现在待处理列表里。

只在发版时更新又不够：两次发版之间可能隔一两周，期间合入的 PR、关闭的 Issue 在公开页面上都看不到，而不是每个人都会在本地运行实时模式。更新要更频繁，但不能违反 GitHub 对 Actions 的使用要求：用量要与项目收益相称，没有变化时不应反复重建。

## 决策

### 数据从哪里来

- **Note**：构建时从当前工作区读取 `.agents/notes/`，解析规则与校验器共用 [`scripts/agent-notes/agent-notes-parser.mjs`](../../../../scripts/agent-notes/agent-notes-parser.mjs)。每篇 Note 的演进时间线来自 `main` 的第一父提交历史：提交标题以 `(#N)` 结尾、且 GitHub 记录该 PR 正是以这个提交合入（或标题与 PR 标题一致）时，才算这个 PR 交付了这篇 Note。
- **PR 与 Issue**：[`scripts/agent-notes/engineering-board-github.mjs`](../../../../scripts/agent-notes/engineering-board-github.mjs) 用 GitHub GraphQL 读取。仓库范围是 `1lck/Lithe-IDEA`，加上每次刷新时重新发现的 `Lithe-IDEA` 组织下所有公开、未归档仓库；仓库归档或转为私有后，下次刷新就把它的记录从缓存里删掉。
- **增量缓存**：读取结果写在 `.artifacts/agent-notes-board/cache/github.json`（先写临时文件再改名，进程中断也不会留下半个文件）。每个仓库按更新时间保存水位线，下次只读更新过的记录；打开的 PR 每次都重新读，因为评审、CI 和冲突状态会变但不一定改变更新时间。文件是合法的 JSON，但每条记录占一行、按仓库和编号排序，同样的数据总是写出同样的字节，改一条记录只改一行。缓存可以随时删除，删除后下一次构建全量读取。
- **缓存放在仓库的数据分支上**：Pages 工作流把缓存保存在本仓库的 `engineering-board-cache` 分支，分支里只有 `github.json` 和一份说明。运行前用 [`scripts/ci/deploy-agent-notes-board/board-cache.sh`](../../../../scripts/ci/deploy-agent-notes-board/board-cache.sh) `restore` 取回上一次的文件，发布成功后由单独的任务 `save`：以分支当前提交为父提交生成一个新提交，内容没变就不提交，推送不强制覆盖。分支不存在或读不到时照常全量读取，删除分支就等于清空缓存。

### 关联怎么算

[`scripts/agent-notes/engineering-board-links.mjs`](../../../../scripts/agent-notes/engineering-board-links.mjs) 从 PR、Issue 和 Note 的正文里找引用，规则尽量和 GitHub 的显示一致：完整链接、`owner/repo#N`、裸 `#N`（指当前仓库）都算；HTML 注释、代码块和行内代码里的编号不算。跨仓库的简写由 `BOARD_CONFIG.prefixes` 声明，例如 `Core #12` 指 Rust Core，插件仓库可以用 `go #26` 这类短名。

每对条目只保留最强的一种关系：关闭（`Fixes`、`Closes`）、Note 交付（新增、改名、修改、删除）、`Refs` 类引用、正文提到。看板用它画“问题 → 交付 → 决策”的关联链路。

### 页面怎么用

页面模板是 [`assets/agent-notes-board.html`](../../../../assets/agent-notes-board.html)，构建时把关联扫描器内联进去。四个页签：

- **待处理**：只看打开的 PR 和 Issue，标出草稿、待评审、已批准、要求修改、CI 失败或运行中、有冲突、外部贡献者、多少天没动、没有回复的 Issue（只看评论数）；上方按仓库汇总，没有打开项的仓库默认折叠。
- **PR**、**Issue**：全部记录，可按状态、类型、关联和仓库筛选。
- **决策**：原来的架构基线、演进时间线、避坑智库和决策清单。

点任何一项都在右侧抽屉展开，抽屉里的关联可以继续点，不离开看板。只有编号直接通往 GitHub：列表行、搜索结果、抽屉标题下和关联卡片里的 `#N` 是链接，在新标签页打开那个 PR 或 Issue，点行或卡片的其他位置仍然在抽屉里展开；正文和列表侧边的引用标签（chip）单击在抽屉里展开，按住 ⌘、Ctrl 或 Shift 单击（或用鼠标中键）才去 GitHub。抽屉右上角另有“GitHub ↗”按钮。正文里的图片直接引用作者写的原地址显示，看板不下载、不转存；点图片在新标签页打开原图（图片本身带链接时打开那个链接）。图片取不到时（网络不通、文件已删除）显示“图片没有载入，点击在新标签页打开”，不留破图标。本地服务停止后再打开抽屉，正文位置会说明连不上本地服务，而不是显示浏览器的“Failed to fetch”。PR 和 Issue 的正文不放进首屏数据，而是按仓库和编号分片（`data/bodies/<仓库>--<编号/100>.json`），打开抽屉时才加载。公开页面请求索引和分片时用 `no-cache`：浏览器保留副本，每次只向服务器确认是否有新快照，没有就收到 304，不会每次访问都重新下载几 MB；本地实时模式的数据在内存里随时变化，用 `no-store`。

### 公开快照和本地实时模式

- **Pages**：[`.github/workflows/deploy-agent-notes-board.yml`](../../../../.github/workflows/deploy-agent-notes-board.yml) 有三种触发方式：`Desktop Release` 工作流成功完成后（`workflow_run`）、手动运行（`workflow_dispatch`）、每 6 小时一次的定时运行（`schedule`，cron 表达式 `23 */6 * * *`）。它校验 Note、生成功能矩阵、从数据分支恢复缓存，再执行 `scripts/agent-notes/build-agent-notes-board.mjs` 增量读取 GitHub 并输出静态站点。读取 PR 和 Issue 正文的任务只有只读令牌；写回缓存的是另一个只有 `contents: write` 权限的任务，它通过一天后过期的 Actions artifact 拿到新缓存，不读取任何外部文本。读不到 GitHub 时构建失败，Pages 保留上一版，不会发布一份没有 PR 和 Issue 的看板。同一站点里的平台功能矩阵也随每次发布更新。
- **定时运行先判断有没有变化**：整点是 GitHub 定时任务最拥挤的时候，整点的运行可能被推迟甚至丢弃，所以定在每 6 小时的第 23 分。定时运行先由 `changes` 任务执行 [`scripts/ci/deploy-agent-notes-board/board-changed.mjs`](../../../../scripts/ci/deploy-agent-notes-board/board-changed.mjs)：以这个工作流上一次成功的运行为基线，`main` 有了新提交，或者 GitHub 搜索查到基线开始前 30 分钟以来有 PR 或 Issue 更新，才继续构建和发布；否则这次运行几秒就结束。往前多查 30 分钟，是因为搜索索引有延迟。读不到 GitHub 时按“有变化”处理，多构建一次只花几分钟。发版失败触发的那次运行所有任务都被跳过，GitHub 记为 `skipped`，不会成为基线；判断为“没有变化”的定时运行记为 `success`，它确认了到那时为止快照仍是最新的，可以作为下一次的基线。发版和手动运行不做这个判断，总是重新生成。
- **运行排队，不互相取消**：并发组设为 `cancel-in-progress: false`。正在发布时又来一次运行，新运行等前一次结束；GitHub 最多保留一个等待中的运行，更新的那个替换它。这样手动运行不会打断正在部署的发版快照。
- **在页面上更新快照**：公开页面的状态栏有“更新快照 ↗”链接，在新标签页打开这个工作流的 GitHub 页面，有写权限的人在那里点 Run workflow。页面同时用 GitHub 的公开 API（不带令牌）跟踪这个工作流的运行：页面可见时每 15 秒查一次，状态栏依次显示“等待运行”“排队中”“正在生成快照”；运行成功后重新读取 `data/index.json`，生成时间变了就载入新快照。运行失败或被取消、10 分钟内没有看到新运行、运行 30 分钟还没结束、公开 API 的次数用完，都会停止跟踪，并在横幅里说明原因、附上运行链接。公开 API 每个 IP 每小时只能请求 60 次，但它的响应带 ETag（内容指纹），页面用 `no-cache` 重新验证，没有变化时 GitHub 返回 304，不计入次数。页面在点击时记下最新的运行编号，只跟踪之后的运行，不依赖浏览者电脑的时钟。工作流文件名只在 `BOARD_CONFIG.pagesWorkflow` 登记一次，页面链接和定时判断都从这里读。
- **本地实时模式**：[`scripts/agent-notes/serve-agent-notes-board.mjs`](../../../../scripts/agent-notes/serve-agent-notes-board.mjs) 只监听 `127.0.0.1`，数据放在内存里。启动时先用 Note 和缓存出一版，再增量读取 GitHub；页面开着时每 10 分钟刷新一次，也可以点“刷新”；保存 Note 会立即重建，但不访问 GitHub。页面通过 `/events`（服务器推送事件）得知新版本后重新拉取数据。令牌按 `GITHUB_TOKEN`、`GH_TOKEN`、`gh auth token` 的顺序查找，只在服务器进程里使用，不交给页面。

### 正确做法

- 新增一个需要简写的跨仓库前缀：在 `BOARD_CONFIG.prefixes` 里加一行，并在 [`scripts/agent-notes/test-engineering-board.mjs`](../../../../scripts/agent-notes/test-engineering-board.mjs) 的引用扫描测试里加例子。
- 想看评审和 CI 的最新状态：运行本地实时模式，而不是手动触发 Pages 工作流。
- 想让公开页面马上反映刚合入的 PR 或刚关闭的 Issue：在页面上点“更新快照”，到 GitHub 上点 Run workflow，回到页面等它自动载入。
- 改了工作流的文件名：同步修改 `BOARD_CONFIG.pagesWorkflow`，否则页面链接和定时判断都会找不到它。

### 不要这样做

- 不要把生成的站点或 GitHub 缓存提交到 `main`；站点每次重建，缓存只放在数据分支上。
- 不要手动修改、变基或合并 `engineering-board-cache`。缓存有问题时直接删除这个分支，下一次运行会全量读取并重新创建它。
- 不要把写仓库的权限给构建看板的任务。它处理外部贡献者写的 PR 和 Issue 正文，只需要只读令牌。
- 不要让页面带着令牌调用 GitHub，也不要让访客把自己的令牌存进浏览器（`localStorage`）来直接触发运行。页面会渲染外部贡献者写的正文，一旦被注入脚本，存在页面里的令牌就会泄露；本地页面拿到令牌也会扩大泄露面。公开页面只用不需要令牌的公开 API 查看运行状态。
- 不要把定时运行改得更频繁，也不要去掉变化判断。看板落后几小时不影响判断，每次重建却要读二十多个仓库、部署一次 Pages；要更新得更快，用“更新快照”或本地实时模式。
- 不要为了“更完整”去读评论内容或代码差异。看板只回答“这项工作是什么、和谁有关、现在卡在哪”。

## 考虑过的备选方案

### 每次合并 main 都重新发布

这是原来的做法，公开页面总是最新的。但现在每次发布都要读二十多个仓库的 GitHub 数据，合并又很频繁；日常的实时状态用本地模式更准确。因此先改为发版后发布，功能矩阵一起改为发版时更新；后来又补上有变化才重建的定时运行和页面上的手动入口，解决两次发版之间落后太久的问题。

### 由 `desktop-v*` 标签直接触发

这样最直观。但仓库的 `github-pages` 环境只允许从 `main` 部署，标签触发的任务会被环境规则拒绝；要放开就得改仓库设置。`workflow_run` 任务运行在默认分支上，不用改设置，也只在发版成功后运行。

### 页面在浏览器里直接读取 PR 和 Issue

不需要构建步骤。但公开页面没有令牌，未认证请求每小时只有 60 次；本地模式如果把令牌交给页面，任何能读页面的脚本都能拿到它。所以读取放在构建脚本和本地服务器里。页面只用公开 API 查看 Pages 工作流的运行状态，一次更新只需要十几个请求，其中大多是不计次数的 304。

### 在页面上一键触发运行，令牌放在页面或浏览器里

最方便。但触发 `workflow_dispatch` 需要有仓库写权限的令牌（经典令牌要 `repo` 范围）。把令牌写进公开页面等于公开发布；让维护者把自己的令牌存进浏览器，又会因为页面渲染外部正文而有被脚本窃取的风险。所以页面只打开 GitHub 的工作流页面，由维护者用自己的 GitHub 登录点 Run workflow。

### 用 Issue 评论触发，例如评论 `/refresh`

不离开 GitHub，也不需要额外的服务。但任何人都能评论，工作流要再校验评论者的权限；每条评论都会启动一次运行，即使绝大多数评论和刷新无关；还会在 Issue 里留下与讨论无关的评论。打开工作流页面点一次按钮更直接。

### 公开的中转服务，例如 Cloudflare Worker 加 GitHub App

页面上真正一键刷新，令牌留在服务端。但要部署和维护一个额外的服务、保管 App 私钥；匿名访客都能触发时还要限流和防滥用，否则等于把运行次数交给了外人。目前维护者很少，多跳一次 GitHub 页面的代价更小。

### 更频繁的定时运行，或者定时运行不判断变化

落后时间更短，或者实现更简单。但夜里和周末大多没有变化，每次重建都要重读打开的 PR、重新部署 Pages、给数据分支增加提交，用量和收益不相称；变化判断只需要两次 API 请求。

### 用数据分支的提交信息记录基线

缓存每次保存都会提交，可以把 `main` 的提交和读取时间写进提交信息。但缓存没变时不提交，判断为没有变化的定时运行也不提交，基线就会停在很早以前；工作流的运行记录本来就有 `head_sha`（运行时 `main` 的提交）和开始时间，不需要新增格式。

### 读取评论和代码差异

信息更全。但数据量会成倍增长，公开快照还会复制所有评论；维护者在看板上只需要判断优先级，细节仍在 GitHub 看。最后只保留评论数，用来判断 Issue 有没有人回复。

### 继续把全部数据内嵌到一个 HTML 文件

原来的单文件看板可以离线打开。现在有两千多个 PR、八百多个 Issue，全部正文内嵌后首屏要下载十几 MB。改为首屏只加载索引，正文按需加载。

### 缓存放在 Actions 缓存里

不占仓库空间，也不需要写权限。但 Actions 缓存 7 天没有被读取就会被删除，两次发版之间常常超过 7 天，实际效果接近每次全量读取；维护者也希望缓存留在仓库里，可以查看和删除。

### 缓存提交到 `main`

所有人都能直接看到缓存。但 `main` 的规则集要求通过 PR 合入，工作流不能直接推送；每次发版都开一个只改缓存的 PR，会给评审和 CI 增加无意义的工作。

### 缓存放在不属于分支的自定义引用

例如 `refs/engineering-board/cache`，普通克隆和 `fetch-depth: 0` 的检出都不会下载它，没有额外的下载量。但 GitHub 网页上看不到这种引用，查看和删除都只能用命令行，出了问题不容易发现；按目前的大小，数据分支带来的额外下载量可以接受，所以选了普通分支。

### 包含私有仓库

能看到全部工作。但 Pages 是公开的，会把私有仓库的标题和正文发布出去，因此只读公开仓库。

## 后果

- 维护者在一个页面里看到所有公开仓库需要处理的 PR 和 Issue，以及它们和决策的关联；外部贡献、CI 失败、冲突和无人回复的 Issue 都有单独的信号。
- 代价一：公开快照会落后。两次定时检查之间最多约 6 小时，再加上 GitHub 推迟定时运行的时间。只改变 CI 结果、不改变更新时间（`updatedAt`）的变化，例如打开的 PR 跑出了新的 CI 结果，不会触发定时重建，要等下一次因其他变化、发版或手动运行而重建；新建的空仓库也一样。页面写明快照时间，并提示用“更新快照”或本地实时模式。
- 代价二：“更新快照”只对有仓库写权限的人有用，其他访客打开工作流页面也看不到 Run workflow 按钮。公开仓库 60 天没有提交时 GitHub 会自动停用定时运行，需要在 Actions 页面重新启用。
- 代价三：首屏索引包含全部 Note 正文和全部 PR、Issue 的摘要字段，目前约 4.8 MB（gzip 后约 1.4 MB），会随仓库增长。
- 代价四：数据分支让仓库变大。2026-11-28 实测，缓存文件约 15 MB（3105 条记录），第一次提交压缩后约 4.8 MB；之后每次运行只增加改动过的记录，一次真实的增量刷新压缩后只多约 10 KB。普通 `git clone`、`git fetch` 和 `fetch-depth: 0` 的 CI 检出（目前是 Desktop CI 的 Linux 任务和功能矩阵校验）都会多下载这一份。作为对比，全量读取 GitHub 用了 33 次请求、约 2 分钟，增量读取用了 11 次请求、约 24 秒，其中多数记录是每次都要重读的打开 PR；第一次运行（分支还不存在）仍是全量读取。
- 代价五：Actions 的 `GITHUB_TOKEN` 要能读取其他组织的公开仓库。如果某次发版后构建因权限失败，Pages 保留旧版，需要改用有只读权限的令牌。
- 代价六：数据分支的历史会保留曾经公开过的记录。某个仓库转为私有后，新提交里会删掉它，但旧提交仍在；需要彻底清除时删除数据分支，下一次运行全量重建。
- 需要重新评估的情况：首屏索引超过 10 MB，或缓存文件接近 GitHub 的 50 MB 单文件警告线，或数据分支压缩后超过 50 MB，或组织转为私有仓库为主，或 Pages 不再公开，或维护者经常需要在页面上一键刷新（这时再评估中转服务）。

## 验证

- `./scripts/agent-notes/verify-agent-notes.sh`
- `node --test scripts/agent-notes/test-engineering-board.mjs`
- `node --test scripts/ci/deploy-agent-notes-board/board-cache.test.mjs`
- `node --test scripts/ci/deploy-agent-notes-board/board-changed.test.mjs`
- `node scripts/agent-notes/build-agent-notes-board.mjs --offline`
- `git diff --check`

## 适用范围

- `assets/agent-notes-board.html`
- `scripts/agent-notes/build-agent-notes-board.mjs`
- `scripts/agent-notes/serve-agent-notes-board.mjs`
- `scripts/agent-notes/engineering-board-model.mjs`
- `scripts/agent-notes/engineering-board-github.mjs`
- `scripts/agent-notes/engineering-board-links.mjs`
- `scripts/agent-notes/test-engineering-board.mjs`
- `scripts/agent-notes/agent-notes-parser.mjs`
- `.agents/skills/agent-notes/SKILL.md`
- `.github/workflows/deploy-agent-notes-board.yml`
- `scripts/ci/deploy-agent-notes-board/board-cache.sh`
- `scripts/ci/deploy-agent-notes-board/board-cache.test.mjs`
- `scripts/ci/deploy-agent-notes-board/board-changed.mjs`
- `scripts/ci/deploy-agent-notes-board/board-changed.test.mjs`
- `.github/workflows/verify-agent-notes.yml`
- `.agents/notes/`
