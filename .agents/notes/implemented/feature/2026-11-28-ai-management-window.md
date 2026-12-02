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

**历史日期由 Core 汇总。** 桌面在一次 `agentSessions.stats` 概览请求中传入时段、筛选、图表粒度和当地时钟偏移的变化。Core 在同一份数据库快照上给出总计、分组和图表。读取已结束的日期时复用每日汇总。迟到记录、文件重建或撤销授权会使对应日期失效。今天、部分日期、小时图和文字搜索按实际明细计算。这样窗口重新打开时仍可立即显示旧结果，历史数据的正确性由持有明细的 Core 保证。

**额度卡片。** 卡片固定每行两张，只有一张时也只占半宽，不撑满。额度只来自 Core 的 `rate-limits.json`，由智能体运行时的实时事件或解析会话文件更新；Claude Code 的会话记录里没有额度，所以只要用户没在 Lithe 里运行它，快照就一直是旧的，旧快照里的窗口可能早已重置。因此：窗口的重置时间已过，就显示“已重置”（0% 进度条，“x 天前重置”），不再把重置前的百分比当成现在的用量；“更新于 x”从卡片右上角改成 ⓘ 提示，写明只有在 Lithe 里运行该智能体才会更新。主动刷新额度（读 OAuth 令牌或钥匙串）涉及凭据，没有做，要做先问用户。

**每日令牌图表**用 Viva 自带的 `chart.Bar`：Y 轴刻度和横向网格、X 轴日期、悬停提示（日期、输入、输出的完整数字）。超过 60 天按周聚合，X 轴仍是该周周一的日期。图表按“回答、语言、明暗、今天”重新布局，其余帧复用，悬停状态跟着视图保存。

**概览对照 magpie 补齐（2026-12-01，用户要求“需要这些功能的都必须要去做”）。** 控件在 `usage_controls_view.go`，状态在 `usageModel`，查询拼装在 `usage_filter.go` 和 `usage_overview.go`：

- **时段与刷新。** 今天、24 小时、7 天、30 天、全部之外加“自定义”（Viva 日历选起止日，结束日含当天）。顶栏显示当前筛选下的费用合计、刷新按钮和自动刷新间隔（关、30 秒、1 分钟、5 分钟、15 分钟）。间隔只在本次打开窗口期间有效，不写入偏好；定时器的每一拍经 `m.post` 回到窗口，窗口关闭后排队的拍被丢弃。
- **筛选。** Agent、模型、供应商、成功/失败和搜索词，搜索词停止输入后才查询。候选项是本时段里出现过的模型和供应商，按令牌从多到少排序（`optionNames`）。筛选是 Core 查询的参数（`models`、`providers`、`failed`、`search`），不在桌面端对结果二次过滤，所以卡片、图表、明细和导出永远是同一份范围。额度卡片不受筛选影响：额度是 Agent 账号的窗口，不是请求的属性。
- **卡片与图表。** 五张卡片：令牌、缓存命中（带命中条，比率用 Core 给的 `cacheHitRate`，它只算上报了缓存数的请求，不能拿“缓存读取 ÷ 全部输入”自己算：没上报缓存的请求会把比率拉低；多个汇总相加后比率不成立，所以合并后不显示）、请求（失败数与成功率）、输出速度、首字耗时（后两者注明采样数）。图表在令牌、费用、请求、输出速度、首字耗时之间切换，今天和 24 小时按小时、其余按天、超过 60 天按周，柱状（令牌、费用、请求堆叠，速度与首字耗时不可相加所以柱状不堆叠）或折线，按模型、模型·供应商、供应商或 Agent 拆分，各组颜色与右侧明细的色块一致，没有记录的槽：可相加的指标是零高度，不可相加的指标（速度、首字耗时）是断点，不画成 0。费用刻度各档小数位相同（`costDecimals`），避免 `$0.1`、`$0.15` 混着写。
- **速度与首字耗时不可相加。** 输出速度是中位数，首字耗时是平均，都带采样数（`detail: true`）。合并多个汇总时按采样数加权，所以超过 60 天按周显示的速度是各日中位数的加权平均，是近似值，不是整周的真实中位数。
- **导出 CSV（`usage_export.go`）。** 按当前筛选与时段分页读完 Core 的请求记录（每页上限 `agents.MaxCallsPage` = 500），超过 Core 允许的偏移上限时提示被截断；保存面板由 `Options.SaveFile` 提供。取消面板不报错，写文件失败不留半个文件，日志只记错误码。Core 的分页没有快照，翻页期间写入的请求会让总数和各页错位，所以每一页都要和第一页的总数一致、按请求标识去重，不一致就整个重读，最多三次，仍不一致就报“数据在导出时发生变化”（`errExportChanged`），不写出一份重复或缺行的文件。文件先写临时文件再改名，沿用原文件的权限，新建的文件是 0600（用量里有项目路径和会话标识）。开始时间写到毫秒（RFC3339 带小数），缓存写入没有上报时留空，不写成 0。以 `=`、`+`、`-`、`@`、制表符或回车开头的单元格加前缀，防止表格软件把它当公式执行。CSV 的格式化在 Go 里做：它只是把 Core 返回的请求行写成文本，不含业务计算，不属于要下沉 Core 的可共享逻辑。
- **缓存只管默认查询。** `usageCache` 只存“默认筛选、默认拆分、非自定义范围”的结果；换了筛选或拆分的查询每次都读 Core，不进缓存，避免把一个筛选的数字挂在另一个筛选下。

**没有数据来源、这一版没做的。** magpie 的用量页里这些在 Lithe 没有数据：电脑、账号、用途、重试后成功、已取消、流量（上传与下载字节）、图片省下，以及整个流量页签。要做先在 Core 和 Agent 插件里加采集和类型化方法，宿主不按 Agent 名字猜。Viva 的折线图会把贴着绘图区左右边缘的点切掉一半，是 Viva 的行为，不在应用里绕过。同理，额度卡片上的 ⓘ 用的是应用里所有 ⓘ 共用的 `Tooltip`：指针悬停时显示，并作为按钮的描述交给读屏软件，但 Viva 没有“键盘聚焦时显示提示”，所以只用键盘、又看得见屏幕的用户看不到它。这是 Viva 的缺口，不在这个窗口里单独做一套点击展开的说明（设置窗口和工作台的十几处 ⓘ 会和它不一致），等 Viva 提供聚焦提示后所有 ⓘ 一起受益。

不要这样做：不要在桌面端对 Core 返回的结果再按筛选条件过滤；不要把中位数、平均数当成可相加的量；不要为了“不闪”而在时段切换时保留上一个时段的数字；不要把非可加的汇总（中位数、命中率）按天缓存后相加；不要在“今天”或未满一天的日期上信任缓存；不要用一个 UTC 偏移读一个含时钟变化的时段，也不要拿现在的偏移去读过去的范围（把时区偏移变化传给 Core）；不要拿“缓存读取 ÷ 全部输入”冒充缓存命中率；撤销同意后不要只清屏幕、留着缓存。

### 侧栏分组、Agent 与供应商页、资源库行（2026-12-02 对照 magpie）

**页签改为侧栏。** 顶部的分段页签去掉了，所有页面放进左侧侧栏，按 magpie 分三组：“使用”（Agent、会话、资源库）、“模型”（供应商）、“观测”（用量）。选中的行是浮起的白色卡片。资源库下面缩进列出四个子项（指令、MCP 服务器、技能、Hooks），左侧一条细线，右侧是数量；资源库读到之前不显示数量。⌘1–⌘5 按侧栏顺序切换页面。标题栏的路径写成“使用 / 资源库 / 技能”。窗口记住的页面名多了 `agents` 和 `providers`。

**Agent 页（`agents_view.go`）。** 每个目录里的 Agent 一行：图标、名称、插件声明的命令行工具和插件 ID、标签（是否授权运行、对话或终端形态、是否读取会话、插件是否声明自更新），资源库里已写入它的 MCP 服务器、技能和 Hooks 数量（按 `agentLibrary.read` 返回的状态数 `on`），它自己的指令文件路径（用户主目录写成 `~`），以及最近 30 天的请求数和最近一次使用时间（`agentSessions.stats`，`groupBy: "agent"`）。CLI 版本、当前模型、当前供应商和登录账号来自 `agentProviders.read`（插件读 CLI 配置后报给 Core），插件没报的项不显示；宿主不按 Agent 名字去读 CLI 配置猜。magpie 的“接入开关”和“有新版本”Core 没有数据，这一版没做。

**供应商页（`providers_view.go`、`providers.go`，2026-12-02 接入 Core #248）。** 按 Agent 分组。每个 Agent 先是当前模型、当前供应商、配置档三行，各写来源层（用户配置、配置档、默认值、环境变量；Core 只报这四层，不认识的层不写来源，不报错），来源文件路径放在悬停提示里、用户主目录写成 `~`。插件没给出的值不显示，不补成默认值。下面是它的供应商：内置、停用、“已保存，未生效”标签，基础 URL、协议、模型、密钥状态（“密钥：已设置 / 未设置 / 环境变量 <名字>”）、请求头名称，以及最近 30 天发往它的请求、Token 和费用，点开列出各模型。请求的归属由 Core 汇总：`groupBy: "provider"` 与 `groupBy: "modelProvider"`，都按 `splitBy: "agent"` 拆分，窗口只按供应商 ID（其次名称）和 Agent 对上号，对不上的列在“仅在请求记录中”。撤销会话同意后，这两页的汇总和用量页一起丢弃并重读（`forgetStats`）。读取和修改都不带工作区参数：2026-12-02 曾按工作区计算并多列项目、托管等来源层，用户撤回，已全部删除（含词条）。

修改只出现插件在 `operations` 里声明的那几种：添加、编辑、移除（先确认）、启停供应商，换模型、换当前供应商、换配置档。每次修改经 `agentProviders.apply` 写回，成功弹提示，失败在页面顶部说明错误码（含 `invalidKey`、`activeProvider`、`endpointExists`、`backupFailed` 等），无论成败都重新读取。值来自环境变量时不给“修改”按钮，只写“被环境变量覆盖”并用 ⓘ 解释；Core 以 `agentProviders.overridden` 拒绝时，说明“这个值被更高优先级的配置覆盖，修改不会生效”。对话框的 ID、名称、URL、协议、模型、密钥、变量名先按 Core 的同一套规则在本地检查，错误就地显示，不发出请求。内置供应商不给编辑和移除按钮。

**供应商列表由谁保存（`listKeptBy`）。** Core 对每个 Agent 报 `listKeptBy`：`cli` 表示 CLI 配置里本来就有一份供应商列表；`lithe` 表示 CLI 配置只放生效的那一个，列表由 Lithe 保存，选中哪个就把它写进 CLI 配置。宿主只按这个字段和 `operations` 分支，不按插件名或 Agent 名。`lithe` 模式下列表上方说明这一点；对话框多一个“模型”栏（`provider.model`，只在这个模式发送），新增供应商必须填基础 URL。每个供应商带 `origin`：`configuration` 来自 CLI 配置，`lithe` 只在 Lithe 保存、还没写进 CLI 配置，显示“已保存，未生效”加 ⓘ。

**密钥：只能写入，永不读回。** Core 对每个供应商只报 `keySet`（是否已有密钥）和 `saved`，从不返回密钥本身。对话框的密钥栏是遮罩输入（`.Secure()`），编辑已有密钥的供应商时占位符写“已设置，留空则不修改”，旁边是“清除密钥”；密钥栏和变量名栏都有 ⓘ。密钥只在对话框状态和那一次 `agentProviders.apply` 里出现（`change.key`，清除时发 `clearKey: true`，两者不同时发），提交、取消或关闭后立即清空；`ProviderChange` 的 `String`/`GoString` 不含密钥，所以日志、错误、剪贴板和存储里都不会有它。本地检查与 Core 相同：非空、最多 1024 字节、不含控制字符和换行。Lithe 保存的那份密钥由 Core 放进系统密钥库（macOS 钥匙串、Windows 凭据管理器），生效的那份由插件写进 CLI 自己的配置文件；桌面端两处都不读。输入框内部的编辑缓冲和撤销历史由 Viva 负责擦除：`Secure()` 的输入框不再被声明（对话框关闭）或绑定值被程序清空时，Viva 把缓冲和撤销、重做历史清零（Lithe-IDEA/Lithe-viva#88，上游 vivaui/viva#537），应用层不另做。

**修改前备份、可恢复（参照 magpie）。** Core 第一次修改某个 Agent 的配置前，把原配置备份到 Core 的平台数据目录（macOS 在 Application Support，Windows 在 AppData），不在应用包或安装目录里，不影响代码签名和 Sparkle 增量更新；桌面端只看 `agentProviders.read` 返回的 `backup: {savedAtMs, modifiedSince}`，从不读写备份内容。有备份时，供应商页和 Agent 页写“Lithe 已修改此配置 · 原配置备份于 <时间>”，旁边是“恢复原配置”；没有备份就都不显示。第一次修改后的提示多一句“原配置已备份，可随时恢复”。恢复前先确认；`modifiedSince` 为真（备份之后配置又被别人改过）时，确认文字说明这些修改会丢掉，并发送 `discardLaterChanges: true`，否则不发这个字段，Core 会拒绝（`changedSinceApply`）。恢复经 `agentProviders.restore` 完成，无论成败都重新读取；错误码 `noBackup`、`restoreFailed` 等在页面顶部说明。

正确做法：页面要的每个值都让插件经 Core 报出来，宿主按字段画；不要这样做：在宿主里按 Agent 名字拼 `~/.codex/config.toml` 的路径去读，或者把 Core 没有返回的值补成默认值；不要在桌面端读密钥、读备份内容，或在启动时写任何配置文件。

**资源库筛选。** 服务器、技能、Hooks 三个页签上方是搜索框、Agent 筛选（某个 Agent 已放入或未放入）和排序（默认、名称、Agent 数）。搜索词停止输入后才发出；三项都是 `agentLibrary.read` 的参数，按 Core 返回的 `matches` 顺序显示，宿主不再过滤或排序。只有排序时显示全部条目数，有筛选时显示“匹配数 / 总数”。

**资源库行。** 名称改用正文字体加粗，行高 60。编辑、删除按钮平时透明，悬停在这一行（打开区域、胶囊或按钮本身）时才显示；按钮一直占位，所以出现时不挤动胶囊。做法是把整行包进一个只负责命中的容器（`widgets.go` 的 `hoverRow`），按钮用 `Opacity(0).StateFrom(行)`（`reveal`）跟随它：Viva 的 `StateFrom` 跟随容器时，指针或焦点在容器里的任何子控件上都算。这个行为是 Lithe-IDEA/Lithe-viva#88（上游 vivaui/viva#537）加的；之前窗口自己合并各部分状态的 `active`、`revealOn` 已删除，没有在应用层保留绕过。各 Agent 的胶囊放进同一个圆角框；有两个及以上 Agent 时后面多一个“全部”：有 Agent 还没启用就全部启用，全部已启用就全部移除。同名但内容不同的条目、不能写入或读不出配置的 Agent 不受“全部”影响，只能用各自的胶囊（会先确认）。“全部”一个接一个写，第一个失败就停下，之后重新读取显示各 Agent 的实际状态，日志动作是 `aiWindow.library.applyAll`。

**“仅在 Agent 中”横幅。** Agent 配置里有、资源库里没有的条目，原来是一个小节标题加整列表，现在收成一张卡片：标题写数量，下面一行列出名称，点“展开”才列出每一行和“加入资源库”。服务器的环境变量和请求头只显示数量，悬停看名称，不再把一长串名称挤在行里撑破布局。

**写入提示。** 资源库写入成功后，窗口底部居中弹出一条提示（Viva 的 `ui.Toaster`），说明写进了哪些 Agent、保存了或移除了；失败仍用页面顶部的错误条和错误码。

### 恢复会话先显示旧消息，再接收新轮次

工作台恢复前先同步该 Agent 的记录，固定已读取的字节数和文件版本（generation），读取末尾一页，再把原会话 ID 交给 CLI。同一 Agent 的同一会话正在运行时，再次点击继续会选中它，不启动第二个进程；恢复时打开 Agent 工具窗口，跨项目恢复到另一个标签页也一样。

历史和实时对话用同一套行显示。`agentSessions.page` 返回的消息折进同一份 `agents.Transcript`（`desktop/internal/agents/recorded.go`）：每条用户消息开始一轮，工具调用和它的结果是同一 toolCallID 的两条消息，合成一条工具调用，后到的状态、标题、位置和输出覆盖先到的。记录的轮次从 2^62 往下编号（不低于 2^61），和 Core 给实时会话的轮次不相交，所以恢复后旧消息排在新轮次前面，也不会被当成待发送的提示。历史页打开的会话是一个已结束的只读对话，同样用这套行显示。

分页按完整行进行，字节边界由 Core 返回。会话从末尾打开（搜索命中从命中处按命中时的文件版本打开）；上滑到列表顶部连续两帧可见时自动读更早一页，并把原来的第一行滚回顶部；查看历史时滑到底部自动读后面一页。不做“加载更多”按钮：用户 2026-12-01 明确要求像聊天一样直接上滑查看。对话记录有条目数和字节上限，放不下下一页时：查看历史时从新的一页重新开始，恢复的对话在顶部说明更早的消息去“历史”查看。文件变化或读取失败时停止自动请求，提供刷新或重试。回复里的相对链接按会话自己的目录解析，解析结果不在当前项目内就不打开。

正确做法：不要把历史提问逐条交给 `Transcript.AddPrompt`：它表示等待 CLI 接受的新提示。格式解析和可靠消息标识由插件提供，Core 负责整行读取和返回预算，宿主只折叠插件给出的通用消息字段；不能在宿主按具体 Agent 名字解析文件。

### 数据只经 Core，页面状态在 `aiwindow.Model`

- `aiwindow.Source` 是窗口能调用的全部 Core 方法：会话列表与搜索、统计（`agentSessions.stats`）、逐条请求（`agentSessions.calls`）、资源库读写（`agentLibrary.*`）、Skill 导入删除和模型供应商读写（`agentProviders.*`）。测试用假的 Source，窗口代码不直接碰 `core.Client`。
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
- 代价：窗口的每个新能力都要先在 Core 加类型化方法，不能像插件视图那样由插件自己扩展。供应商页等到 Core #248 的 `agentProviders.*` 才能读写配置，密钥、备份与恢复等到 Core #249；#249 合入前桌面构建临时固定它的提交 cd745c02，合入后改固定 Core main 的提交。同理，窗口用到的四处 Viva 修复（密钥输入框擦除、容器状态含子元素、命名控件保留名字、`viva vet` 的 `named-leaf`）在 Lithe-IDEA/Lithe-viva#88；它合入前 `desktop/go.mod` 临时固定分支 `pin/lithe-ai-window-viva-gaps` 的提交 4ebb11c8（原固定提交 727a1c14 加这五个提交），合入后改固定 fork main 的提交。
- 用量概览的“今天”和“24 小时”现在按小时分组显示，由 `agentSessions.stats` 的 `groupBy: "hour"` 提供（[Core #245](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/245)，#2513 的部分诉求）。桌面构建在 Core #245 合入前临时固定它的提交，合入后改固定 Core main 的提交。
- 资源库里的四个多行输入框（指令集正文、Agent 自己的额外指令、服务器参数、Hook 命令）现在是比例字体：Viva 的 Textarea 不支持 Mono，dev 构建遇到会直接 panic。Viva 补上后再加回（#2515）。单行输入框和文字可以用 Mono；标签是 Row，Mono 要交给里面的 Text，所以 Hook 的 matcher 用 `codeTag`。
- 两端原生整机验收还没做，Windows 上的窗口尺寸、目录选择器和 Skill 链接需要实机确认。
- 恢复和连续历史浏览需要配套 Core 的 `agentSessions.page`；命中按文件版本读取需要 `SearchHit.readBytes` 与 `generation`（[Core #240](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/240)、[Core #241](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/241)），桌面构建固定到包含它们的 Core 提交，本地也可用 `LITHE_CORE_RUST_DIR` 验证。源文件的单行上限和插件自己的单条文字预算仍生效，不宣称任意大小记录都能完整显示。

## 验证

- `desktop/internal/aiwindow/model_test.go`：会话按文件夹分组、按 Agent 筛选、搜索只对最后一次输入运行、“继续”只记 Agent；会话页只多发一次按会话分组的全时段统计，每个会话的令牌、调用数和费用与请求记录逐条相加的结果一致，没有定价的会话不显示费用，统计失败保留上次结果并按错误码记日志，读取中途切换 Agent 只显示新 Agent 的用量；用量时段从本地日历算起、读取中途换时段显示新时段、请求分页与只看失败；资源库重新读取保留草稿、只替换 Lithe 可以替换的指令文件、服务器改名和 Hook 编辑同步到已启用的 Agent、删除前先从 Agent 移除、Skill 导入与删除、失败时显示错误码并保留草稿；窗口关闭后丢弃迟到的回答。
- `desktop/internal/aiwindow/usage_overview_test.go`：自定义范围、各个筛选与拆分、搜索词防抖、候选项、自动刷新（计时器的一拍真的发出读取，停止后不再读取）、速度与首字耗时按采样数合并、指标缺口、按小时和按天的槽位布局。`usage_export_test.go`：导出的行与表头、筛选和时段带进导出、读完 Core 的每一页（1203 行跨三页）、取消面板、失败不留文件且日志只记错误码、被截断时提示、文件名为时段的日期、单元格不会被当公式、路径不可写时失败。`usage_overview_view_test.go`：堆叠柱的刻度顶部、费用刻度小数位一致。`usage_cache_test.go`：只缓存默认查询。`usage_dst_test.go`：用纽约时区（测试里内嵌时区库）检查夏令时：跨春季时钟变化的 7 天与 30 天互相切换、过去夏季范围在冬天查看保留 00:30 的请求、跨秋季 25 小时那天的范围逐请求落在自己的日期上、按小时的夏季范围用当时的时钟标注，并用共享 fixture 核对实际发出的概览请求；这些用例在改回“整段用一个偏移”时都会失败。`usage_filter_cache_test.go`：只看“没有供应商”的请求只汇总供应商名称为空的请求，来回切换都对。`usage_forget_test.go`：撤销同意后缓存与屏幕立即清空、撤销前发出的读取不会放回、会话页也一样、没有窗口时 `Controller.ForgetRecords` 也清缓存。`fixture_stats_test.go`：合成数据的统计查询与筛选。
- `desktop/internal/agents/library_test.go`：资源库和 Skill 命令只发 Core 接受的字段；资源库筛选的查询与 `matches`；供应商读取解出 `listKeptBy`、`keySet`、`saved`、`origin`、`model` 和 `backup`；修改的载荷（带密钥、带模型、`clearKey`），格式化 `ProviderChange` 不含密钥；恢复只在要丢弃之后的修改时发 `discardLaterChanges`；逐条请求的查询带上筛选条件，没有记录的令牌数和 0 分开。
- `desktop/internal/aiwindow/providers_test.go`：请求归到各 Agent 配置的供应商、对不上的单列且合计等于总请求数；对话框的本地检查与 Core 规则一致、编辑保留启用状态；每种修改各写一次并重新读取，被拒绝时显示错误码；读取失败可重试；四个来源层都有文案，未知层不写来源；资源库筛选把查询交给 Core 并按 `matches` 显示。`providers_key_test.go`：第一次修改的提示说明已备份、之后的提示不再说；恢复先确认，`modifiedSince` 时发 `discardLaterChanges`，被拒绝时显示错误码；密钥只发一次、去掉首尾空白、清除密钥、关闭对话框即忘记，换行、制表符和超过 1024 字节的密钥就地拒绝；`lithe` 模式带上模型；Core 拒绝之后屏幕文字、无障碍标签和日志里都没有合成密钥 `test-key-not-real`；密钥状态三种文案。合成数据覆盖 `cli`、`lithe` 两种列表保存方式、两种 `origin`、`keySet` 真和假。
- `desktop/internal/workbench/ai_window_test.go`：所有标签页看到同一份 Agent 目录；没有 Agent 内核时不出现入口；三个入口都打开同一个窗口；“继续”在对应文件夹的标签页恢复，文件夹没打开时先打开项目；打不开时提示。`TestAgentLibraryLeavesInstalledPackageUnchanged` 从安装包副本运行真实 Core，保存一个服务器、导入一个 Skill，检查写入都在偏好目录下、安装包每个文件的字节不变；它登记在 `scripts/desktop/verify/verify-runtime-bundle-immutability.sh`。
- `desktop/internal/aiwindow/pages_test.go` 的 `TestEveryPagePaints` 在明暗两套配色下绘制每一页、每个页签和每个对话框（共 53 个场景，含有备份的供应商页和 Agent 页、恢复确认、密钥对话框与清除密钥、`lithe` 模式下已保存供应商的对话框），用不需要 GPU 的软件驱动。它必须带 `-tags dev` 运行：只有 dev 构建做 Viva 的属性检查，给元素用了它不支持的属性（比如 Textarea 上的 Mono）在 `make run` 里会直接 panic。`scripts/desktop/check.sh` 的 `DEV_TESTED` 和 `make test` 已包含 aiwindow 以及其他所有引用 `viva/ui` 的包。
- `desktop/internal/aiwindow/visual_capture_test.go` 复用同一份场景表，生成 Agent 页、供应商页（含展开）、会话、资源库四页（含“仅在 Agent 中”展开）和用量各页（含各指标、折线、拆分、今天、自定义范围、筛选与空结果）的中英文、明暗截图，输出到 `LITHE_VISUAL_OUTPUT_DIR`；同文件的 `TestVisualAIWindowUsagePopups` 截模型筛选菜单和日历弹层，`TestVisualAIWindowUsageChartHover` 截图表悬停提示。截图提交在 `docs/assets/ai-usage-polish/`；侧栏和新页面对照 magpie 的前后截图在 `docs/assets/ai-window-magpie-alignment/`；接入 Core #248 后的供应商页（含备份行、密钥对话框和已保存供应商）、Agent 页、资源库筛选和供应商对话框截图在 `docs/assets/ai-window-providers-data/`。
- `desktop/internal/workbench/agents_resume_test.go` 验证恢复显示旧问答和标题、新提示仍发送到原会话、不会接受历史提示、重复恢复复用运行中的会话、失败后重试。`agents_record_test.go` 覆盖会话按对话行显示（工具调用与结果合并）、上滑到顶自动读更早一页并保持原首行、没有加载按钮、命中按文件版本打开、相对链接按会话目录解析，以及文件变化后刷新。`internal/agents/recorded_test.go` 覆盖记录折叠、前插去重和丢弃记录。`ai_window_test.go` 验证跨项目恢复打开 Agent 工具窗口。`agents_visual_test.go` 包含合成 Agent 的 `chat-resumed` 和 `record` 场景。

```bash
scripts/desktop/desktop-go.sh test -tags dev ./internal/aiwindow -count=1
scripts/desktop/desktop-go.sh test ./internal/agents -count=1
scripts/desktop/desktop-go.sh test ./internal/workbench -run 'TestAIWindow' -count=1
```

## 适用范围

`desktop/internal/aiwindow/`、`desktop/internal/workbench/ai_window.go`、`desktop/internal/agents/library.go`、`desktop/internal/agents/providers.go`、`desktop/internal/agents/calls.go`，以及 `desktop/internal/workbench/agents.go` 里的资源库目录配置。以后的额度页也放进这个窗口，数据同样只经 Core。
