# Agent 笔记：AI 管理窗口由宿主原生绘制，Agent Hub 插件退役

状态：已实现

## 先说结论

Agent 的会话、用量和资源库（指令、MCP 服务器、Skills、Hooks）放在一个独立的“AI 管理”窗口里。这个窗口和日志窗口一样由宿主用 Viva 原生绘制（`desktop/internal/aiwindow`），整个应用只有一个，所有项目标签页共用。原来设计里由 Agent Hub 插件用插件视图画的管理界面已经退役。

窗口里的数据全部经 Rust Core 读写：会话和用量来自 `agentSessions.*`，资源库来自各 Agent 插件声明的配置（configuration）和 Core 的资源库存储。宿主不认识任何具体 Agent，名称、图标和能改哪些配置都来自插件清单。开发者以后给这个窗口加页面，只能在 `aiwindow` 里画界面、经 `aiwindow.Source` 调 Core，不要按插件名加分支，也不要让插件自己画一份。

## 问题

2026-11-28 之前的设计（见 [Agent 原生调用官方 CLI](../../proposed/architecture/2026-11-25-agent-native-cli-and-local-session-records.md) 第 10 节）让一个通用管理插件 `io.github.lithe-idea.agent-hub` 用插件视图画“Agent Hub”工具窗口，Claude Code、Codex 插件通过跨插件函数（API-35，插件之间互相调用的函数）把资源和供应商信息交给它。做出来后发现：

- 插件视图只能用宿主给的有限控件，画不出参考原型里的用量表格、柱状图、可拖选的会话列表和资源库的按 Agent 开关胶囊。
- 资源库要修改 CLI 自己的配置文件。经跨插件函数转一手后，“谁写了哪个文件、写回前文件有没有被别人改过”要在三个插件里各做一遍。
- 会话和用量是整个应用的数据，跨项目；做成工具窗口后，每个项目标签页各有一份，切标签就要重新读。

用户因此决定：AI 管理做成像设置那样的独立窗口，由宿主原生绘制；资源库和供应商改走 API-45 的类型化方法；Agent Hub 插件退役。

## 决策

### 窗口是应用级的，入口三处

- 第一个工作台创建 `aiwindow.Controller`（`desktop/internal/workbench/ai_window.go`），之后的标签页都用它。再次打开时只把已有窗口带到前面并切到对应页面，不开第二个。
- 入口：齿轮菜单、命令面板的“AI 管理”，以及 Agent 工具窗口“更多操作”菜单。没有 Agent 内核（Core 不支持 `agents` 能力）时三个入口都不出现。
- 窗口和主窗口用同一套语言、明暗主题和 Agent 图标：每个标签页配置完 Agent 后发布目录（`publishAIWindowAgents`），窗口在自己的线程里只读这份目录。
- 会话页点“继续”时，窗口把请求交回工作台：文件夹已在某个标签页打开就在那里恢复；没打开就像“打开项目”一样先打开（当前标签页没有项目时在这里打开，否则新开标签页），项目打开并配置好 Agent 后再恢复。

### 会话行显示每个会话的用量

参照 magpie 的会话页，会话行右侧显示这个会话用过的令牌总数、“输入 · 输出 · 缓存”明细和费用（绿色），展开后的面板（浅底圆角）里再列令牌、调用次数、费用。数据不新增 Core 方法：页面读取和重新读取时，按当前 Agent 筛选发一次 `agentSessions.stats`（`groupBy: "session"`、全部时间），结果按 Agent 与会话 ID 存成 `sessionsModel.usage`；这份用量是列表的附加信息，读取失败时保留上次结果、列表照常显示，失败只按错误码记日志，不在页面上报错。每次读取用 `load` 的序号丢弃过期回答，所以切换 Agent 时迟到的旧回答不会盖住新回答。

没有任何请求记录的会话没有这份数据，用量列留空；没有价格的请求不计费用，也不显示费用。令牌列和费用列宽度固定，这样用量读到之前和之后行不会跳动。“继续”按钮改用无边框的浅底胶囊（`buttonSoft`），避免每行都带一圈边框。

magpie 里还有一些是 Core 或插件没有的数据，这一版没做：子代理的展开内容（只有数量，没有子代理明细）、按 Agent 生成的“继续”命令、“换 Agent 继续”、导出 Markdown、删除会话、上下文占用曲线。要做就先在 Core 加类型化方法，再由插件声明各 Agent 的做法，宿主不按 Agent 名字写死。

### 用量页：先显示读过的结果，只读增量，额度卡片不装新鲜

2026-12-01 的用户验收发现三个问题：额度卡片被拉成整行宽、右上角“更新于 2 天前”没有用、每次打开页面都会闪一下才出数字。原因和做法如下。

**结果缓存（`usage_cache.go`）。** 用量页读到的结果由 `aiwindow.Controller` 持有（`usageCache`），关闭再打开窗口、切换时段和页签都先显示上次的结果，不出现骨架。每个时段、每类回答（概览、请求第一页、会话汇总）各留一份，读取的是同一个本地日历日才会用：时段从日历算起，昨天读到的“今天”不是今天。结果超过 30 秒（`usageFreshFor`）才在后台重新读，重读期间旧数字一直在屏幕上；刚读过就不读。换时段时，新时段没有缓存就清空显示，**不会**把别的时段的数字挂在这个时段的名字下；读取失败保留上次的数字并显示错误码，失败的回答不进缓存。请求页只缓存“没有筛选的第一页”：筛选和翻页的结果不会盖住它。

**每日柱状图只读增量（`dayCache`）。** 已经过去的日子不会再变，按日汇总只在缓存里留这些天；下一次读取只问 Core 从上次读到的那天往后（今天永远重读），时段变长时再补一次前面缺的那段（`StatsQuery.UntilMs`）。缓存按 UTC 偏移记录，偏移变了就整段重读；每小时（`dayCacheTTL`）、刷新按钮、超过 6000 天（`maxCachedDays`）也整段重读，因为 Core 可能晚些才索引到旧日期的记录。按 Agent、按模型的汇总**没有**这样处理：它们带缓存命中率、速度中位数和多字段费用，不能把两次读取的结果相加，所以每次后台重读整段。用合成数据实测每次约 17.5 万条请求、每个查询 0.1 到 0.2 秒；真正的增量要 Core 保存每日汇总，另提 Issue 跟进。

**额度卡片。** 卡片固定每行两张，只有一张时也只占半宽，不撑满。额度只来自 Core 的 `rate-limits.json`，由智能体运行时的实时事件或解析会话文件更新；Claude Code 的会话记录里没有额度，所以只要用户没在 Lithe 里运行它，快照就一直是旧的，旧快照里的窗口可能早已重置。因此：窗口的重置时间已过，就显示“已重置”（0% 进度条，“x 天前重置”），不再把重置前的百分比当成现在的用量；“更新于 x”从卡片右上角改成 ⓘ 提示，写明只有在 Lithe 里运行该智能体才会更新。主动刷新额度（读 OAuth 令牌或钥匙串）涉及凭据，没有做，要做先问用户。

**每日令牌图表**用 Viva 自带的 `chart.Bar`：Y 轴刻度和横向网格、X 轴日期、悬停提示（日期、输入、输出的完整数字）。超过 60 天按周聚合，X 轴仍是该周周一的日期。图表按“回答、语言、明暗、今天”重新布局，其余帧复用，悬停状态跟着视图保存。

**概览对照 magpie 补齐（2026-12-01，用户要求“需要这些功能的都必须要去做”）。** 控件在 `usage_controls_view.go`，状态在 `usageModel`，查询拼装在 `usage_filter.go` 和 `usage_overview.go`：

- **时段与刷新。** 今天、24 小时、7 天、30 天、全部之外加“自定义”（Viva 日历选起止日，结束日含当天）。顶栏显示当前筛选下的费用合计、刷新按钮和自动刷新间隔（关、30 秒、1 分钟、5 分钟、15 分钟）。间隔只在本次打开窗口期间有效，不写入偏好；定时器的每一拍经 `m.post` 回到窗口，窗口关闭后排队的拍被丢弃。
- **筛选。** Agent、模型、供应商、成功/失败和搜索词，搜索词停止输入后才查询。候选项是本时段里出现过的模型和供应商，按令牌从多到少排序（`optionNames`）。筛选是 Core 查询的参数（`models`、`providers`、`failed`、`search`），不在桌面端对结果二次过滤，所以卡片、图表、明细和导出永远是同一份范围。额度卡片不受筛选影响：额度是 Agent 账号的窗口，不是请求的属性。
- **卡片与图表。** 五张卡片：令牌、缓存命中（带命中条）、请求（失败数与成功率）、输出速度、首字耗时（后两者注明采样数）。图表在令牌、费用、请求、输出速度、首字耗时之间切换，今天和 24 小时按小时、其余按天、超过 60 天按周，柱状（令牌、费用、请求堆叠，速度与首字耗时不可相加所以柱状不堆叠）或折线，按模型、模型·供应商、供应商或 Agent 拆分，各组颜色与右侧明细的色块一致，没有记录的槽：可相加的指标是零高度，不可相加的指标（速度、首字耗时）是断点，不画成 0。费用刻度各档小数位相同（`costDecimals`），避免 `$0.1`、`$0.15` 混着写。
- **速度与首字耗时不可相加。** 输出速度是中位数，首字耗时是平均，都带采样数（`detail: true`）。合并多个汇总时按采样数加权，所以超过 60 天按周显示的速度是各日中位数的加权平均，是近似值，不是整周的真实中位数。
- **导出 CSV（`usage_export.go`）。** 按当前筛选与时段分页读完 Core 的请求记录（每页上限 `agents.MaxCallsPage` = 500），超过 Core 允许的偏移上限时提示被截断；保存面板由 `Options.SaveFile` 提供。取消面板不报错，写文件失败不留半个文件，日志只记错误码。以 `=`、`+`、`-`、`@`、制表符或回车开头的单元格加前缀，防止表格软件把它当公式执行。CSV 的格式化在 Go 里做：它只是把 Core 返回的请求行写成文本，不含业务计算，不属于要下沉 Core 的可共享逻辑。
- **缓存只管默认查询。** `usageCache` 只存“默认筛选、默认拆分、非自定义范围”的结果；换了筛选或拆分的查询每次都读 Core，不进缓存，避免把一个筛选的数字挂在另一个筛选下。

**没有数据来源、这一版没做的。** magpie 的用量页里这些在 Lithe 没有数据：电脑、账号、用途、重试后成功、已取消、流量（上传与下载字节）、图片省下，以及整个流量页签。要做先在 Core 和 Agent 插件里加采集和类型化方法，宿主不按 Agent 名字猜。Viva 的折线图会把贴着绘图区左右边缘的点切掉一半，是 Viva 的行为，不在应用里绕过。

不要这样做：不要在桌面端对 Core 返回的结果再按筛选条件过滤；不要把中位数、平均数当成可相加的量；不要为了“不闪”而在时段切换时保留上一个时段的数字；不要把非可加的汇总（中位数、命中率）按天缓存后相加；不要在“今天”或未满一天的日期上信任缓存。

### 恢复会话先显示旧消息，再接收新轮次

工作台恢复前先同步该 Agent 的记录，固定已读取的字节数和文件版本（generation），读取末尾一页，再把原会话 ID 交给 CLI。同一 Agent 的同一会话正在运行时，再次点击继续会选中它，不启动第二个进程；恢复时打开 Agent 工具窗口，跨项目恢复到另一个标签页也一样。

历史和实时对话用同一套行显示。`agentSessions.page` 返回的消息折进同一份 `agents.Transcript`（`desktop/internal/agents/recorded.go`）：每条用户消息开始一轮，工具调用和它的结果是同一 toolCallID 的两条消息，合成一条工具调用，后到的状态、标题、位置和输出覆盖先到的。记录的轮次从 2^62 往下编号（不低于 2^61），和 Core 给实时会话的轮次不相交，所以恢复后旧消息排在新轮次前面，也不会被当成待发送的提示。历史页打开的会话是一个已结束的只读对话，同样用这套行显示。

分页按完整行进行，字节边界由 Core 返回。会话从末尾打开（搜索命中从命中处按命中时的文件版本打开）；上滑到列表顶部连续两帧可见时自动读更早一页，并把原来的第一行滚回顶部；查看历史时滑到底部自动读后面一页。不做“加载更多”按钮：用户 2026-12-01 明确要求像聊天一样直接上滑查看。对话记录有条目数和字节上限，放不下下一页时：查看历史时从新的一页重新开始，恢复的对话在顶部说明更早的消息去“历史”查看。文件变化或读取失败时停止自动请求，提供刷新或重试。回复里的相对链接按会话自己的目录解析，解析结果不在当前项目内就不打开。

正确做法：不要把历史提问逐条交给 `Transcript.AddPrompt`：它表示等待 CLI 接受的新提示。格式解析和可靠消息标识由插件提供，Core 负责整行读取和返回预算，宿主只折叠插件给出的通用消息字段；不能在宿主按具体 Agent 名字解析文件。

### 数据只经 Core，页面状态在 `aiwindow.Model`

- `aiwindow.Source` 是窗口能调用的全部 Core 方法：会话列表与搜索、统计（`agentSessions.stats`）、逐条请求（`agentSessions.calls`）、资源库读写（`agentLibrary.*`）和 Skill 导入删除。测试用假的 Source，窗口代码不直接碰 `core.Client`。
- 每类读取带一个序号（`load(m, &seq, …)`）。用户在读取途中换了时段或筛选，旧的回答到达时序号已经过期，直接丢掉，不会盖住新结果。窗口关闭后到达的回答也丢掉。
- 页面第一次显示时才读取，打开窗口不会把所有页面都读一遍。

### 资源库：读取只读，写入只在用户确认后

- 资源库目录是平台偏好目录下的 `agent-library`（macOS 在 Application Support，Windows 在 AppData），由 Core 拥有，第一次保存时才创建。宿主只把路径、用户主目录和 Agent 配置路径要用的环境变量交给 Core（`agentLibraryConfig`），配置本身不写任何文件。它不在应用包或安装目录里，不影响代码签名和 Sparkle 增量更新。
- 打开页面只读取（`agentLibrary.read`）。添加、编辑、删除、按 Agent 启用或停用都是用户操作，写入后重新读取显示。保存带读取时的修订号，文件在这之间被改过，Core 拒绝写入，窗口提示重新读取。
- 指令集同一时间只用一组，写进每个 Agent 自己的指令文件；文件里有不是 Lithe 写入的内容时，先确认再替换。没保存的修改在重新读取时保留在草稿里。
- MCP 服务器和 Hooks 在资源库里加一次，再在每个 Agent 的胶囊上启用。胶囊直接说明为什么不能点：同名冲突、Agent 不支持这种连接方式或事件、插件不能修改、插件没有获得授权、配置读不出来。
- 环境变量和请求头只显示名称，资源库不保存它们的值，界面提示密钥留在各 Agent 自己的配置里。

### 日志只记动作和代码

窗口线程的失败经 `aiWindowFailed` 记为 `app.background.operation_failed`，只有操作名和错误码，错误消息也用错误码代替，因为 Core 的消息可能带资源库路径或服务器名。用户的修改经 `aiWindowRecorded` 记为 `app.action.performed`，动作是固定 ID，写明页面、类别和动作（如 `aiWindow.library.mcpServers.save`）；改了哪些 Agent、多少条由 Core 自己的 `agent.library.*` 事件记录，宿主不重复记。命令、路径、服务器名、指令内容、会话标题和提示都不进日志。

### 正确做法与不要这样做

- 正确：要显示某个 Agent 的新配置项，让插件在 configuration 声明里报出来，Core 校验后交给窗口，窗口按声明画。
- 不要：在 `aiwindow` 里写 `if agent.PluginID == "io.github.lithe-idea.claude-code"` 去读 `~/.claude.json`。宿主不认识具体 Agent，读写 CLI 配置是插件后端和 Core 的事。
- 不要：把 Agent Hub 的插件视图或网页嵌回这个窗口。设置窗口和 AI 管理窗口都不嵌网页。

## 考虑过的备选方案

- **继续用 Agent Hub 插件视图**：插件视图画不出表格和图表，资源库写回要经跨插件函数在三个插件里各做一遍冲突保护。用户 2026-11-28 否决，插件已在 Lithe-IDEA/lithe-ai-plugins 删除。
- **放进设置窗口**：资源库像设置，但会话和用量不是设置，而且要大面积表格；设置窗口的侧栏分组规则也放不下“会话”。没有采用。
- **做成工作台的工具窗口**：数据跨项目，每个标签页一份会重复读取，切标签时状态也不连续。没有采用，改成应用级窗口。
- **用网页画界面**：违反“插件和宿主界面原生优先”的约定，也要另做一套 i18n 和主题。没有采用。
- **独立的只读历史窗口**：2026-11-30 的第一版把历史放在单独的行类型里，显示和实时对话不一样（工具调用和结果分成两行、没有“你”卡片和 Markdown 排版）。用户 2026-12-01 否决，改为折进同一份对话记录，用记录轮次编号和上限避免与实时轮次混淆、避免随文件大小无限增长。

## 后果

- 收益：一份 Go 代码同时服务 macOS 和 Windows；界面能照原型还原；配置写回的冲突保护只在 Core 一处；插件只需声明 configuration，不再实现 `agentHub.*` 三个函数。
- 代价：窗口的每个新能力都要先在 Core 加类型化方法，不能像插件视图那样由插件自己扩展。供应商页还没有对应的方法，第一版不做（#2511）。
- 用量概览的“今天”和“24 小时”现在按小时分组显示，由 `agentSessions.stats` 的 `groupBy: "hour"` 提供（[Core #245](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/245)，#2513 的部分诉求）。桌面构建在 Core #245 合入前临时固定它的提交，合入后改固定 Core main 的提交。
- 资源库里的四个多行输入框（指令集正文、Agent 自己的额外指令、服务器参数、Hook 命令）现在是比例字体：Viva 的 Textarea 不支持 Mono，dev 构建遇到会直接 panic。Viva 补上后再加回（#2515）。单行输入框和文字可以用 Mono；标签是 Row，Mono 要交给里面的 Text，所以 Hook 的 matcher 用 `codeTag`。
- 两端原生整机验收还没做，Windows 上的窗口尺寸、目录选择器和 Skill 链接需要实机确认。
- 恢复和连续历史浏览需要配套 Core 的 `agentSessions.page`；命中按文件版本读取需要 `SearchHit.readBytes` 与 `generation`（[Core #240](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/240)、[Core #241](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/241)），桌面构建固定到包含它们的 Core 提交，本地也可用 `LITHE_CORE_RUST_DIR` 验证。源文件的单行上限和插件自己的单条文字预算仍生效，不宣称任意大小记录都能完整显示。

## 验证

- `desktop/internal/aiwindow/model_test.go`：会话按文件夹分组、按 Agent 筛选、搜索只对最后一次输入运行、“继续”只记 Agent；会话页只多发一次按会话分组的全时段统计，每个会话的令牌、调用数和费用与请求记录逐条相加的结果一致，没有定价的会话不显示费用，统计失败保留上次结果并按错误码记日志，读取中途切换 Agent 只显示新 Agent 的用量；用量时段从本地日历算起、读取中途换时段显示新时段、请求分页与只看失败；资源库重新读取保留草稿、只替换 Lithe 可以替换的指令文件、服务器改名和 Hook 编辑同步到已启用的 Agent、删除前先从 Agent 移除、Skill 导入与删除、失败时显示错误码并保留草稿；窗口关闭后丢弃迟到的回答。
- `desktop/internal/aiwindow/usage_overview_test.go`：自定义范围、各个筛选与拆分、搜索词防抖、候选项、自动刷新（计时器的一拍真的发出读取，停止后不再读取）、速度与首字耗时按采样数合并、指标缺口、按小时和按天的槽位布局。`usage_export_test.go`：导出的行与表头、筛选和时段带进导出、读完 Core 的每一页（1203 行跨三页）、取消面板、失败不留文件且日志只记错误码、被截断时提示、文件名为时段的日期、单元格不会被当公式、路径不可写时失败。`usage_overview_view_test.go`：堆叠柱的刻度顶部、费用刻度小数位一致。`usage_cache_test.go`：只缓存默认查询。`fixture_stats_test.go`：合成数据的统计查询与筛选。
- `desktop/internal/agents/library_test.go`：资源库和 Skill 命令只发 Core 接受的字段；逐条请求的查询带上筛选条件，没有记录的令牌数和 0 分开。
- `desktop/internal/workbench/ai_window_test.go`：所有标签页看到同一份 Agent 目录；没有 Agent 内核时不出现入口；三个入口都打开同一个窗口；“继续”在对应文件夹的标签页恢复，文件夹没打开时先打开项目；打不开时提示。`TestAgentLibraryLeavesInstalledPackageUnchanged` 从安装包副本运行真实 Core，保存一个服务器、导入一个 Skill，检查写入都在偏好目录下、安装包每个文件的字节不变；它登记在 `scripts/desktop/verify/verify-runtime-bundle-immutability.sh`。
- `desktop/internal/aiwindow/pages_test.go` 的 `TestEveryPagePaints` 在明暗两套配色下绘制每一页、每个页签和每个对话框（共 20 个场景），用不需要 GPU 的软件驱动。它必须带 `-tags dev` 运行：只有 dev 构建做 Viva 的属性检查，给元素用了它不支持的属性（比如 Textarea 上的 Mono）在 `make run` 里会直接 panic。`scripts/desktop/check.sh` 的 `DEV_TESTED` 和 `make test` 已包含 aiwindow 以及其他所有引用 `viva/ui` 的包。
- `desktop/internal/aiwindow/visual_capture_test.go` 复用同一份场景表，生成会话、资源库四页和用量各页（含各指标、折线、拆分、今天、自定义范围、筛选与空结果）的中英文、明暗截图，输出到 `LITHE_VISUAL_OUTPUT_DIR`；同文件的 `TestVisualAIWindowUsagePopups` 截模型筛选菜单和日历弹层，`TestVisualAIWindowUsageChartHover` 截图表悬停提示。截图提交在 `docs/assets/ai-usage-polish/`。
- `desktop/internal/workbench/agents_resume_test.go` 验证恢复显示旧问答和标题、新提示仍发送到原会话、不会接受历史提示、重复恢复复用运行中的会话、失败后重试。`agents_record_test.go` 覆盖会话按对话行显示（工具调用与结果合并）、上滑到顶自动读更早一页并保持原首行、没有加载按钮、命中按文件版本打开、相对链接按会话目录解析，以及文件变化后刷新。`internal/agents/recorded_test.go` 覆盖记录折叠、前插去重和丢弃记录。`ai_window_test.go` 验证跨项目恢复打开 Agent 工具窗口。`agents_visual_test.go` 包含合成 Agent 的 `chat-resumed` 和 `record` 场景。

```bash
scripts/desktop/desktop-go.sh test -tags dev ./internal/aiwindow -count=1
scripts/desktop/desktop-go.sh test ./internal/agents -count=1
scripts/desktop/desktop-go.sh test ./internal/workbench -run 'TestAIWindow' -count=1
```

## 适用范围

`desktop/internal/aiwindow/`、`desktop/internal/workbench/ai_window.go`、`desktop/internal/agents/library.go`、`desktop/internal/agents/calls.go`，以及 `desktop/internal/workbench/agents.go` 里的资源库目录配置。以后的供应商页、额度页也放进这个窗口，数据同样只经 Core。
