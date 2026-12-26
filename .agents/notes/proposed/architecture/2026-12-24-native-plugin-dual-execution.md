# Agent 笔记：原生插件长期支持进程内和独立进程两种运行方式

状态：提议中

## 先说结论

原生插件的动态库有两种运行方式：**进程内**（加载进 Lithe 自己的进程）和**独立进程**（在辅助进程里运行，崩溃不影响 Lithe）。两种都长期保留，同一个动态库不改代码、不重新编译就能用任意一种。

**插件定义能力，宿主决定在哪里运行。** 决定由 Rust Core 按“库”作出，工作台、设置窗口和插件都不自己判断。用户要求独立进程而当前做不到时，拒绝加载并说明原因，绝不悄悄改成进程内。

这篇 Note 推翻[终端独立进程提案](2026-12-24-native-terminal-process-isolation.md)里“验证后删除进程内路径”的旧计划。默认策略兼顾性能与稳定：**自动模式默认将终端及与其共用动态库的界面放入独立进程，其余原生工具窗口与设置区域默认在进程内运行**；用户可在插件页全局或按插件覆盖，两种运行方式长期保留。

## 问题

- 两种方式各有适合的场景。独立进程能防崩溃和卡死；进程内没有额外进程和内存，也便于插件作者调试。只留一种，都会让一部分用户吃亏。
- 第一版的选择散在三处：工作台读环境变量，`pluginservice` 传一个布尔值，`nativeplugin` 再看平台是否支持。工具窗口不在其中，所以开关打开后，如果有插件让工具窗口和终端共用一个库，这个库仍会被工具窗口加载进 Lithe，保护随之失效。
- 第一版在平台不支持时会退回进程内，用户以为受到保护，其实没有。

## 提案

### 谁负责什么

```text
安装与授权（身份、签名、用户同意）         pluginservice
        ↓
运行策略：进程内 / 独立进程 / 拒绝          Rust Core，plugins.nativeExecution.resolve
        ↓
按决定创建对应的实现                       nativeplugin
        ↓
终端标签、设置页、工具窗口、设置区域        termview、settingswindow、pluginview
```

- 所有原生界面都经过 `pluginservice` 的 `resolveNative`。它在那里问一次 Core，把答案放进 `NativeAdmission.Execution`，后面各层只传递，不修改。
- `nativeplugin.Execution` 没有默认值。没有决定就加载会报错；决定为独立进程的库走到 `load()` 也会报错，因为 `load()` 是把库映射进 Lithe 的唯一入口。
- 安装来源、签名和运行方式互不相关。官方或预装插件不会因此得到进程内运行的资格，运行方式也不能代替授权。

### 决定的顺序

1. 先取单插件的明确选择。单插件选“自动”时，桌面端清除该覆盖，改用插件页齿轮菜单中的全局默认。
2. 全局也是“自动”时，由 Core 按库决定：支持隔离时，终端（`terminalProvider`）及与其共用动态库的界面默认独立进程，其余默认进程内。
3. 结果要求独立进程，当前界面却做不到时，拒绝加载并解释原因。
4. 结果是进程内，但这个版本反复使 Lithe 崩溃时，能隔离就改用独立进程，不能隔离就暂停。

插件清单不参与，所以插件不能要求降低隔离。

### 按库决定，不按界面决定

同一份清单里，凡是用到同一个库的界面都得到同一个答案，把它声明为依赖库也算，隔着第三个界面也算。例如终端用 `lib/a`，设置区域的 `lib/b` 依赖 `lib/a`，那么终端隔离时，设置区域也必须隔离。

工具窗口和设置区域也按这个决定打开。独立进程模式下每个页面有自己的辅助进程，不能依赖库中的全局变量跨页面同步。例如切换账号时，插件后端先保存新状态，再通过 `lithe/host/views/notify` 通知本插件的原生视图按需重读。省略 `context` 时通知同一安装目录下该插件在各项目标签和窗口中的视图（包括设置区域），提供时只通知对应工作区。每个项目都有自己的插件服务，所以不能只查发起服务的视图。按规范化安装目录和插件标识登记，最后一个视图关闭时删除登记。普通 `views/refresh` 仍按原会话查找。

独立进程用一条 `PROC_NOTIFY` 消息发送同一批通知。逐条发送会让辅助进程在两条消息之间绘制，显示只更新了一半的状态。两种方式都必须先处理整批，再绘制。

两种模式都按主题（`topic`）合并通知，每个视图最多保留 32 个待投递主题。只有空队列收到首条通知时才请求一次重绘；隐藏页面等到下次绘制前再投递，不逐条跨进程通信。投递使用可选钩子 `lithe_native_notify`，旧插件没有这个钩子就跳过。

辅助进程发送控件清单，桌面取走一页后才允许发送下一页。这样连续重绘不会积压；桌面按绘制单元请求的时间通知重画，隐藏页面不持续绘制。进程崩溃后重新打开视图，不保证恢复插件只保存在内存里的编辑内容。

### 插件页：能选就给开关，不能选就打标记

一个插件能用哪些方式，由 Core 的 `plugins.nativeExecution.options` 根据清单和当前平台算出，插件不声明，也不能隐藏。

| 插件的情况 | 插件页显示 |
| --- | --- |
| 所有原生界面都能放进独立进程 | “设置”标签页里的“运行方式”：自动（实际方式）、进程内、独立进程 |
| 至少有一个原生界面只能在进程内运行 | 列表和标题旁的“仅进程内”标记，说明它崩溃时 Lithe 会一起退出 |
| 没有原生代码 | 都不显示 |

标记是为了分清责任：这类插件崩溃会带走 Lithe，用户看到标记就知道不一定是 Lithe 自己的问题。支持独立进程的平台现在也为工具窗口和设置区域提供选择，插件不用改清单。

- 选择保存在偏好目录的 `plugin-native-execution.json`（`default` 存全局默认，`plugins` 存单个插件覆盖），选“自动”就清掉对应记录，卸载插件时删除该插件的记录。
- 选择对之后打开的终端和页面生效，已经打开的保持原样，直到关闭。
- 文件读不出来时拒绝加载原生插件，因为用户可能要求过独立进程。重新选一次即可恢复，坏文件会改名保留。
- 插件更新后失去用户选过的方式时，开关仍然显示，用户可以改选。否则界面一直被拒绝，却没有地方改。

### 进程内的插件崩溃时，指出是哪个插件

进程内的插件崩溃会带走 Lithe。崩溃时 `crashorigin` 沿出事线程的调用栈从里往外找，**最先遇到的插件代码或 Lithe 代码**就是责任方；系统库不算责任方，继续往外找。责任方是插件，就在本会话的崩溃文件里写一行。下次启动时写日志、弹通知，通知写明插件名、库、版本和崩溃原因，按钮打开这个插件的设置页。责任方是 Lithe，或者查不出来，就按原来的方式记录，不怪任何插件。

**回溯必须精确，不能猜。** 每一层调用都要由系统的规则得出：macOS 和 Linux arm64 用帧指针，Linux amd64 用编译器生成的栈展开表，Windows 用函数表；断了就停。最初的 Linux amd64 实现展开不下去时，会在栈里找“看起来像返回地址”的数，结果把 Lithe 自己的错误算到之前运行过的插件头上，因为插件返回后，它的地址还留在栈里没有清掉。

- 第一个进程内的插件库加载之前，什么都不安装。之后只在崩溃时运行，平时没有开销。
- 处理完总是交还给原来的处理程序，所以系统崩溃报告、Go 的崩溃输出和退出码都不变；Go 能恢复的空指针错误照常恢复，不会留下记录。
- 写文件时不分配内存、不加锁，因为崩溃时这些都不可靠。
- 别的进程发来的信号（例如 `kill -ABRT`）不怪插件：被打断的线程可能正好停在插件里，但它什么都没做错。
- Windows 上 Go 库和 C 的 `abort` 会绕过所有异常处理程序直接结束进程，所以加载后改写该库对这两个函数的导入。

查不出来的情况：插件自己调用 `exit()`；插件线程没有备用栈时的栈溢出；Windows 上静态链接 C 运行库的 `__fastfail`；插件最外层函数用尾调用进入系统函数，栈上已经没有插件。这些会话仍记为普通的异常结束。

### 反复崩溃后，不再让它进 Lithe 的进程

**同一个插件版本在 7 天内两次使 Lithe 崩溃，就算反复崩溃。** 能隔离的界面改用独立进程；不能隔离的界面暂停，什么都不加载。插件的后端、语言服务等本来就在别的进程里，不受影响。

- 只等两次，因为每一次都会让用户丢掉整个编辑器。如果插件随启动恢复的终端一起加载，等得越久，Lithe 越可能一直打不开。
- 它排在“用户选了进程内”之前，因为那个选择是在崩溃之前做的。用户在崩溃之后再选一次“进程内”，或者点“恢复运行”，就是知道了还要用，此时删掉崩溃记录，重新计数。
- **它不会过一段时间自动解除。** 库没有加载，当然不会再崩溃，这不能说明它好了。换了版本后只看新版本的崩溃；卸载会删掉记录。
- 是否反复由 Core 判断，宿主只提供每次崩溃的版本和时间，保存在偏好目录的 `plugin-native-crashes.json`，每个插件最多 8 条。
- 记录在启动时写入，早于任何窗口打开，否则恢复的终端会抢先加载这个插件。
- 记录读不出来时当作没有崩溃过，并写日志。它只是保护，不是用户的选择；一份坏文件不应挡住所有原生插件。
- 必须让用户看见：启动通知、插件页顶部的说明、列表里的标记，以及原本显示界面的位置，都写明 Lithe 做了什么、怎么改回去。

### 通用的独立进程

终端先做出了独立进程，其中与终端无关的部分已抽成 `nativeplugin/process*`，以后每种界面都建在它上面。一种能在独立进程里运行的界面，代码里叫 surface。

| 通用部分负责 | 每种界面自己负责 |
| --- | --- |
| 用 Lithe 主程序启动辅助进程、建立通道 | 库的哪个导出函数是它的入口 |
| 核对摘要、暂存、加载动态库，用完清理 | 打开时要告诉库什么，拒绝时怎么说明 |
| 排队发送、提问和等待上限、按编号收回答 | 自己的消息，编号从 `PROC_OWN` 起 |
| 5 秒没有回答算卡死、关闭后 2 秒强制结束 | 界面线程对每种操作最多等多久 |
| 崩溃后在后台换新进程，30 秒内第三次就停止 | 怎样让新进程回到原来的状态 |
| 接住崩溃信号，Lithe 退出时一起退出 | 绘制，以及要不要睡眠 |

- **一个打开的界面同一时间最多一个进程。** 由 `processInstance` 管理，没有进程池，也不预先启动。
- **通用部分不知道有哪些界面。** 两边只在 `surfaces.c` 的登记表里碰面。dependencies 模块的 macOS 构建会去掉所有终端文件再编译一次，通用部分引用了终端的东西就会失败。
- 这是 Lithe 与自己的辅助进程之间的约定，不是插件接口。插件和清单都不用改。

### 默认策略与回退

终端隔离已转为“自动”的默认行为（无需 `LITHE_TERMINAL_PROCESS` 环境变量）；其余原生视图默认进程内以保证性能和低内存。用户在插件页可全局切换（自动 / 进程内 / 独立进程）或按单个插件覆盖，单插件明确选择与反复崩溃保护优先于全局默认。

### 分阶段

| 阶段 | 内容 | 状态 |
| --- | --- | --- |
| 1 | 统一运行策略，终端和它的设置页接入，默认行为不变 | 已实现 |
| 2 | 从终端代码里抽出通用部分：启动、消息、退出、超时、资源回收 | 已实现 |
| 3 | 工具窗口和设置区域支持独立进程 | 已实现，macOS 安装包已验，Windows / Linux 待 CI 与目标平台实机验收 |
| 4 | 设置界面：单个插件的选择、实际生效值、“仅进程内”标记 | 已实现 |
| 4 | 进程内的插件崩溃后，下次启动指出是哪个插件 | 已实现 |
| 4 | 反复崩溃后改用独立进程，不能隔离的暂停 | 已实现 |
| 4 | 设置界面：全局默认 | 已实现 |
| 4 | 跨页面状态同步：`lithe/host/views/notify` 与可选原生钩子 `lithe_native_notify`（含隐藏页合并） | 已实现，macOS 安装包与官方内置模块已验，Windows / Linux 待 CI 与目标平台实机验收 |
| 5 | 验证三个平台的安装包；长期保留进程内模式 | 自动策略已落入 Core，macOS arm64 加固运行时安装包已验（三枚随包模块隔离、零宿主映射、8–12 MiB RSS、强杀恢复、安装包只读），Windows / Linux 待 CI 与目标平台实机验收 |

### 正确做法

- 新增一种原生界面时，让它经过 `resolveNative`，把得到的 `Execution` 原样传给 `nativeplugin`。能放进独立进程后，再把它的种类加进 `IsolableSurfaces()`。
- 让一种界面支持独立进程时，两侧各写一个 surface：Go 的 `processSurface` 和 C 的 `ProcSurface`，再登记到 `surfaces.c`。不要另写启动、超时或换进程的代码。
- 改了通用消息或任何界面的消息，都要递增 `PROC_VERSION`。`PROC_ARGUMENT` 发布后不能再改：Lithe 运行时如果被更新替换，新的主程序认不出旧参数，就会打开一个 Lithe 窗口。
- 改决定的规则时，先改 Core 和共享用例 `rust/fixtures/plugins/native-execution.json`，宿主只提供事实。
- 每种界面都用合成插件写成对测试：同一个库、同样的操作，两种方式结果相同；独立进程时 `nativeplugin.Stats()` 不变，证明 Lithe 没有加载过它。

### 不要这样做

- 不要在界面代码里判断插件在哪个进程，也不要读环境变量。
- 不要在独立进程启动失败后改用进程内。失败要让用户看见。
- 不要按插件名、ID 或语言加特殊处理。
- 不要为每个 C 调用发一次跨进程消息，也不要把指针或窗口句柄传过去。

## 考虑过的备选方案

### 验证后只留独立进程

最有吸引力：只维护一条路径。不采用：进程内没有额外内存，插件作者也需要它来调试和取得系统崩溃报告。代价是每种界面要维护两个实现和成对测试。

### 每种界面各自决定

最有吸引力：改动小，终端先隔离，其他以后再说。不采用：同一个库只要被任何一个界面加载进 Lithe，隔离就失去意义。

### 共用库时把整组都退回进程内

最有吸引力：试用开关打开时工具窗口照常能用。不采用：终端会悄悄失去保护，用户无从得知。

### 让插件在清单里声明想要或支持的方式

最有吸引力：作者最清楚自己的库是否稳定。不采用：不稳定的插件恰好会要求进程内，也不会主动给自己打标记。能不能隔离取决于宿主支持哪些界面，清单也不需要新字段，现有插件不用改。

### 崩溃后只看 Go 的报告或系统崩溃报告来判断

最有吸引力：不用写原生代码。不采用：崩溃发生在插件自己创建的线程上时，Go 什么都不写；系统报告的位置和格式三个平台各不相同，Linux 往往没有，macOS 也要等系统写完。

### 记录正在运行的插件，崩溃时怪它

最有吸引力：只要在每次调用插件前后做标记。不采用：插件自己的后台线程不经过这些调用；插件回调 Lithe 时 Lithe 自己出错，也会错怪插件。

### 反复崩溃后停用整个插件

最有吸引力：做法简单，用户也容易理解。不采用：插件的其他功能在别的进程里，没有出错；能隔离的插件换个进程就能继续用。

### 第一次崩溃就保护

最有吸引力：少崩溃一次。不采用：一次崩溃可能是偶然，例如内存不足。只能进程内运行的插件会因此马上不能用。第一次崩溃只弹通知，说明可以怎么做。

## 验收标准

- 同一个动态库可以在两种方式下运行，画面和操作结果相同。
- 独立进程方式下，Lithe 从未映射这个库。
- 要求隔离却做不到时拒绝加载，并说明原因。
- 未设置任何偏好时，支持隔离的终端和与其共用动态库的界面默认独立进程，其余界面默认进程内。
- 两种方式都支持的插件可以在插件页切换，只能进程内运行的插件带标记。
- Core 与宿主的规则和测试里没有任何具体插件的名字。
- 进程内的插件使 Lithe 崩溃后，下次启动的日志和通知指出这个插件；Lithe 自己的崩溃不怪插件。
- 同一个版本反复使 Lithe 崩溃后，它的库不再映射进 Lithe；只有用户重新允许、换版本或卸载才解除。

以上由 Core 的共享用例，以及 `TestNativeExecutionFollowsTheSharedCases`、`TestLibraryLoadsOnlyWhereItWasDecided`、`TestEverySurfaceOfATerminalLibraryRunsWhereItWasDecided`、`TestUserChoosesWhereATerminalLibraryRuns`、`TestInstalledPluginOffersOrMarksWhereItsNativeCodeRuns`、`TestCrashNamesThePlugin`、`TestNextStartNamesThePluginThatCrashedLithe`、`TestPluginThatCrashedLitheIsNamedAtTheStart`、`TestPluginThatCrashedRepeatedlyStaysOutOfThisProcess`、`TestInstalledPluginSaysWhatLitheDidAboutRepeatedCrashes`、`TestPausedNativeViewOffersToResume`、`TestRepeatedCrashesAreAnsweredAndTheUserCanUndoIt` 覆盖。通用的独立进程由 `TestProcess*`、`TestTerminalProcess*` 和 `TestTerminalSettingsProcess*` 覆盖。启用 `cgo` 后，用 `TestViewProcessCrash`、`TestViewProcessCalls`、`TestViewProcessMalformedPage`、`TestProcessesShareTheLibrary` 和 `TestViewNotifyInProcessAndIsolated` 检查恢复、调用、页面校验、库复用和跨页面通知投递与隐藏合并；宿主路由与权限隔离由 `TestNotifyQueueCoalescingBoundsAndValidation`、`TestNativeViewWatchRegistersAndUnwatches` 和 `TestViewsNotifyGlobalWorkspaceAndPluginIsolation` 覆盖。

## 风险

- **两个插件带着逐字节相同的库。** 决定只看一份清单，所以另一个插件仍可能把同样的字节加载进 Lithe。它崩溃时影响 Lithe，但不影响已隔离的那个插件。遇到真实例子再处理。
- **从进程内切换后，库还留在 Lithe 里。** 库映射进 Lithe 后，到退出才释放。切换后新打开的终端在独立进程里运行，但旧库自己留下的后台线程如果崩溃，仍会影响 Lithe。重启后完全隔离。
- **崩溃归因以库为单位。** 两个插件带着逐字节相同的库时，只映射一次，崩溃记在先加载它的插件名下。
- **回退。** 需要进程内运行时，明确选择“进程内”，反复崩溃保护仍优先。单插件选“自动”会清除覆盖并跟随全局；全局选“自动”时，支持隔离的终端及其共享库仍使用独立进程。

## 适用范围

- `desktop/internal/pluginview/native.go`
- `desktop/internal/nativeplugin/execution.go`
- `desktop/internal/nativeplugin/process*`
- `desktop/internal/nativeplugin/surfaces.c`
- `desktop/internal/nativeplugin/loader.go`
- `desktop/internal/nativeplugin/terminal_resolution.go`
- `desktop/internal/nativeplugin/notify.go`
- `desktop/internal/pluginservice/hostviewrefresh.go`
- `desktop/internal/pluginservice/hostworkflow.go`
- `desktop/internal/pluginservice/native_execution.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/pluginstate/execution.go`
- `desktop/internal/pluginstate/crashes.go`
- `desktop/internal/settingswindow/installed_execution_view.go`
- `desktop/internal/pluginview/native.go`
- `desktop/internal/crashorigin/`
- `desktop/internal/logstore/crash.go`
- `desktop/internal/workbench/plugin_crash.go`
