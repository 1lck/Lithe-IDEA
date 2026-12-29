# Agent 笔记：打开文件时按类别默认折叠，符号列表按类型显示图标

状态：提议中

## 先说结论

本提案对应 [Issue #2763](https://github.com/1lck/Lithe-IDEA/issues/2763)。它让用户在设置里选择“打开文件时默认折叠哪些代码”：import、方法、内部类，以及方法内的类（匿名类和局部类）。其中 import 默认开启，其余三项默认关闭。Structure 窗口和全局搜索的类型、符号结果，改用按符号类型区分的图标，包括类、接口、枚举和方法等。

哪段代码属于哪一类，只用语言服务器协议（LSP，编辑器和语言服务器之间的标准协议）的标准数据判断，不在宿主里按 Java 写特判。识别和匹配规则放在 Rust Core，桌面端只负责请求数据、在合适的时机折叠，以及显示设置。

项目树按文件内的类型显示图标（Issue 讨论中的方案 B）需要新增插件扩展点，本提案不做，单独开 Issue。

## 问题

用户打开一个 Java 文件后，会看到几十行 import 和所有方法体完整展开，要先手动折叠，才能看清类的结构。编辑器已经能折叠，范围按“语言服务器 → 插件 → 缩进”的顺序获取，见 `desktop/internal/workbench/folding.go`。但打开文件时不会自动折叠任何内容，也没有设置可以选择要折叠的类别。

现有数据其实够用，只是有一部分在宿主这边被丢掉了：

- Core 解析语言服务器的折叠范围（folding range）时，保留了 `kind` 字段，也就是这段范围是 `imports`、`comment` 还是 `region`。Core 也向服务器声明了支持这三种类型。但 `setDocumentFoldRanges` 只把起止行交给编辑器视图，`kind` 在这一步丢了。
- 方法和类的范围来自文档符号（document symbols，语言服务器返回的文件符号树，每个符号带 LSP 标准的 `SymbolKind` 编号）。目前只有 Structure 窗口打开时，才会请求文档符号。

图标方面：Structure 窗口用彩色字母（C、I、E……）表示符号类型，见 `desktop/internal/workbench/outline_view.go`。全局搜索的“类型”和“符号”结果，用的是所在文件的扩展名图标，看不出结果是类、接口还是方法。

## 提案

### 一、默认折叠

#### 用户看到什么

- “设置 → 外观与行为 → 编辑器”里新增一张“代码折叠”卡片，标题下写“打开文件时默认折叠”，下面有 4 个开关：import、方法、内部类、方法内的类（匿名类和局部类）。卡片带 ⓘ，说明两点：这个功能依赖语言服务器提供折叠范围和文档符号，没有语言服务器时不会自动折叠；修改设置只影响之后打开的文件。
- 打开文件后，语言服务器第一次给出折叠范围时，按设置一次性折叠对应的范围。之后用户手动展开、编辑文件或重新请求折叠范围，都不会把展开的内容再折回去。
- 光标所在的位置不会被折叠，包括从“跳转到定义”打开的目标行和会话恢复后的光标行，保证用户要看的那一行可见。

#### 四类折叠的识别方式

折叠范围和文档符号都是 LSP 标准数据，下面的识别方式对任何语言服务器都成立。

| 设置项 | 识别方式 | 默认 |
| --- | --- | --- |
| import | 折叠范围的 `kind` 为 `imports` | 开 |
| 方法 | `SymbolKind` 为 Method（6）、Constructor（9）、Function（12）的符号所对应的折叠范围 | 关 |
| 内部类 | 类型符号，即 Class（5）、Interface（11）、Enum（10）、Struct（23），它最近的“类型或函数”祖先是类型 | 关 |
| 方法内的类 | 类型符号，它最近的“类型或函数”祖先是方法或函数（包括匿名类和局部类） | 关 |

最外层的类型没有类型或函数祖先，所以不会被折叠。

把符号对应到折叠范围的规则（对应规则）：

1. 只考虑 `kind` 既不是 `comment` 也不是 `imports` 的折叠范围。这样方法上方的 Javadoc 不会被当成方法体。
2. 折叠范围的起始行要落在符号范围内，并且早于符号的最后一行；折叠范围的结束行等于符号最后一行或倒数第二行。不同服务器对右花括号所在行的处理不同，所以允许差一行。
3. 整个落在某个子符号行范围内的折叠范围，归那个子符号，父符号不能认领。否则服务器没给内部类本身折叠范围时，内部类会认领它最后一个方法的范围（方法的结束行正好是内部类的倒数第二行），只开“内部类”时却折叠了方法。这条是 Core PR 评审中发现后补上的。
4. 一个符号匹配到多个折叠范围时，取起始行最早的一个，也就是最外层。没有匹配到的符号直接跳过，不报错。
5. 会让某个“必须保持可见的行”被隐藏的范围，不折叠。折叠后范围的起始行仍然可见，所以必须可见的行正好是起始行时，这个范围照样可以折叠。

#### 各部分负责什么

**Rust Core（Lithe-core-rust，第一个 PR）**

- `rust/crates/editor/src/preferences.rs`：在存储偏好和解析后的偏好里各增加 `foldImportsByDefault`（默认 `true`）、`foldMethodsByDefault`、`foldNestedTypesByDefault`、`foldTypesInFunctionsByDefault`（这三项默认 `false`），由 `editor.preferences.resolve` 给出实际生效值。`rust/fixtures/editor/ide-essentials-v1.json` 同步更新。
- 新增纯计算命令 `editor.folding.defaultCollapsed`，实现放在 `rust/crates/editor/src/`，命令在 `rust/crates/core/src/protocol/command.rs` 注册。
  - 输入：折叠范围（带 `kind`）、文档符号树（可以为 `null`）、上面 4 个偏好、必须保持可见的行。
  - 输出：要折叠的范围，每项带起始行和结束行，按起始行升序排列。同一起始行只保留一项，取最长的。返回起止行而不只返回起始行，是因为同一行可能开始多个范围，而 Core 检查“必须可见的行”时依据的是具体某一个范围；视图按起止行折叠，结果才和检查一致。
  - 识别和对应规则只在这里实现一份。
- 新增 fixture，例如 `rust/fixtures/editor/default-folding-v1.json`，至少覆盖：import 块；带 Javadoc 和注解的方法；参数分多行的方法签名；匿名类作为方法调用的参数；局部类；内部类里的方法；单行方法（没有可折叠范围）；符号为 `null`（只处理 import）；某个范围包含必须可见的行。
- 输入有上限：折叠范围 50,000 个，符号 50,000 个（只在需要符号时计数），必须可见的行 10,000 个。超过时返回 `invalid_request`。
- 已提交为 Draft PR [Lithe-IDEA/Lithe-core-rust#304](https://github.com/Lithe-IDEA/Lithe-core-rust/pull/304)。
- 这些改动只涉及 Core 内部命令和应用契约，不改插件契约，不升任何版本，也不需要改四种语言的插件 SDK。合入后，把 `scripts/desktop/build-desktop-core.sh` 的 `PINNED_CORE_REVISION` 升到包含这次改动的 commit。

**桌面端（本仓库，第二个 PR）**

- `desktop/internal/core/`：新增调用 `editor.folding.defaultCollapsed` 的方法；同步 `EditorStoredPreferences`、`EditorPreferences` 的新字段。
- `desktop/internal/workbench/folding.go`：
  - `documentFolds` 增加默认折叠状态，分“等待 / 进行中 / 结束”三个阶段，并记录文档打开时的版本号（revision）。流程写在新文件 `folding_defaults.go`。
  - 从语言服务器或插件拿到折叠范围后，把带 `kind` 的原始范围交给默认折叠流程。按缩进算出的范围没有 `kind`，不触发这个流程。空的折叠范围不算第一次结果，继续等待，因为服务器可能还没读完文件。原始范围只在流程进行中暂存，结束后释放，不常驻内存。
  - 以下情况直接结束，不折叠：虚拟文档、没有标签页的文档（`documents_tabless.go` 打开的文档）、文档版本号已经不等于打开时的版本号（用户已经编辑过）、4 项设置全部关闭。对比视图有自己的编辑视图（`difftab.go`），不经过文档折叠，不受影响。
  - 只有开启了方法、内部类或方法内的类，并且服务器支持文档符号时，才请求一次文档符号。请求用单独的语义方法 `defaultFoldSymbols`，和 Structure 窗口共用文档符号能力和服务器。如果 Structure 窗口已经有同一文档、同一版本的符号，直接复用。只开 import 时不发这个请求。文档符号 10 秒内没有回答就放弃，退回只处理 import。
  - Core 调用在后台执行，结果回到界面线程后，先检查文档仍然打开、流程仍在进行中、版本号没变，再应用。关闭文档时，`documentFolds.release` 取消进行中的请求和计时器。
- `desktop/internal/editorview/fold.go`：新增批量折叠方法 `CollapseFolds(folds []FoldRange) bool`，按 Core 返回的起止行一次折叠多个范围，先设好全部折叠状态，再只重算一次布局（`refold`）。
  - 只折叠和视图自己的范围起止行完全一致的项。视图每个起始行只保留最长的范围，和 Core 的取法相同，所以正常情况下都能对上；对不上的项跳过，不去猜。
  - 折叠时保持当前第一行可见内容的位置不变，避免语言服务器结果来得晚时页面跳动。如果那一行本身被新折叠藏起来，就改为保持包住它的最外层折叠的起始行。
  - 跳过会把任一光标或选区锚点藏起来的范围，作为视图的兜底，防止 Core 计算期间光标已经移动。
- 必须保持可见的行：发起 Core 调用时，所有光标（含多光标）和选区锚点所在的行，由 `editorview` 新增的 `CaretLines()` 给出。
- 会话恢复重新打开的文件走同一流程，恢复后的光标行自然会被保护。本期不保存用户手动折叠的状态。
- 失败处理（不弹提示，不影响手动折叠）：
  - 服务器对文档符号请求报错，或请求没能提交时，退回只处理 import。服务器报错已经由语义请求层记录（`operation` 为 `plugin_semantics.defaultFoldSymbols`），这里不重复记录。
  - 文档符号超时、符号解码失败时，退回只处理 import；Core 命令失败时直接结束，不折叠。这三种情况用 `backgroundFailed` 记录，事件为 `app.background.operation_failed`，`operation` 写 `editor_default_folding`。

**设置页（同在第二个 PR）**

- `desktop/internal/settingswindow/editor_folding_view.go`：在编辑器页（`window_view.go` 的 `editorPage`）的最后，新增“代码折叠”卡片。放在最后，编辑器页已有卡片的位置都不变。读写方式和 `editor_preferences_view.go` 的现有开关一样：只写用户改过的那一项，通过 Core 解析、发布到已打开的窗口；“恢复默认”恢复为 import 开、其余关。
- 文案全部放在 `shared/i18n/features/editor-default-folding.json`，键名为 `desktop.editorPrefs.folding.*`，中英文同时补齐。运行 `node scripts/i18n/generate-i18n.mjs`，提交生成结果。
- 设置搜索靠编辑器页的关键词词条 `desktop.editorPrefs.folding.keywords`：中文界面用“折叠”“fold”“import”都能找到编辑器页，英文界面用“fold”“import”能找到。英文词条里不放中文。

### 二、符号类型图标（方案 A，第三个 PR）

- 从 JetBrains IntelliJ Community 仓库的 `platform/icons/src/expui/nodes/`（Apache 2.0 许可）选取类、接口、枚举、方法、函数、字段、属性、变量、常量、枚举成员、包或命名空间等节点图标，每种都要有亮色和暗色两版。文件放进 `desktop/internal/fileicons/svg/`，用 `scripts/desktop/generate-desktop-file-icons.sh` 重新生成，并在 `desktop/internal/fileicons/NOTICE` 写明来源路径和修订号。只加入这次确实会用到的图标。
- `desktop/internal/fileicons/`：新增按 `SymbolKind` 取图标的函数。没有对应图标的种类（如 String、Number、Operator）返回“无”。
- Structure 窗口（`outline_view.go` 的 `symbolBadge`）：有图标就画图标，没有就保留现在的彩色字母。
- 全局搜索的“类型”和“符号”结果：这两类行只来自语言服务器的 `workspace/symbol`，由桌面端的 `everywhereRankedMatches` 拼成；Core 的全局搜索从不返回这两类结果。所以符号类型只在桌面端记录：给这类行记下 `SymbolKind`（只在宿主内使用，不加进 Core 的搜索结果契约），`everywhereRow` 有它时显示符号图标，没有时仍显示文件图标。
- 已知限制：LSP 的 `SymbolKind` 里没有“注解”。jdtls 可能把注解类型报成 Interface，那样注解会显示成接口图标。宿主不能按 `@interface` 文本或 jdtls 的私有输出去区分。需要先在 Java 插件仓库实测，结果写进 PR 说明，并为“区分注解”单独开 Issue。
- `fileicons.ForType`、`fileicons.ForSymbol` 从引入起就没有被包外调用过，已按 develop-lithe 第九节建单 [#2820](https://github.com/1lck/Lithe-IDEA/issues/2820)，由 [#2835](https://github.com/1lck/Lithe-IDEA/pull/2835) 在图标 PR 之前单独删除。图标 PR 新增的按 `SymbolKind` 取图标的函数，是 `fileicons` 里唯一的符号图标入口。`class.svg`、`class_dark.svg`、`variable.svg` 和生成的 `Class`、`ClassDark`、`Variable` 保留，图标 PR 选图时可以复用。

### 正确做法

- 用 `kind == "imports"` 识别 import，用 `SymbolKind` 和符号的父子关系识别方法和类。
- 识别和对应规则只写在 Core，桌面端只把 Core 返回的起止行交给视图。
- 只在第一次拿到语言服务器或插件的折叠范围时应用一次，之后尊重用户的手动操作。

### 不要这样做

- 不要在 Go 里判断某一行是否以 `import ` 开头，或按 `.java` 扩展名分支。这是语言特判，换成 Kotlin 或 TypeScript 就会出错，也违反“宿主不得按语言或工具名判断”的规则。
- 不要按 jdtls 给匿名类起的名字（`new X() {...}`）区分匿名类和局部类。这是工具私有的输出格式，换个服务器就失效，所以两者合成一项。
- 不要每次拿到新的折叠范围都重新套用默认折叠。用户刚展开的方法，在输入一个字符后又被折回去，体验会很糟。

### 交付顺序

一共 3 个 PR。顺序是：Core PR → 默认折叠 PR → 图标 PR。#2820 的清理不再排在最后，已由 #2835 提前单独提交，见下方“清理 #2820”。每个 PR 合入后，下一个从最新的 `main` 重新拉分支或 rebase，不叠在未合入的分支上。

**① Core PR（Lithe-core-rust）：最先提交，后面两个 PR 都依赖它**

- 内容：
  - 编辑器偏好增加 4 个默认折叠字段，import 默认开启。
  - 新命令 `editor.folding.defaultCollapsed`，识别规则和对应规则都在这里实现。
  - 配套的 fixture 和 `cargo test`。
  - 全局搜索的符号类型不在这个 PR 里：Core 的全局搜索不产出“类型”“符号”结果，它们由桌面端拼成，见第二部分。
- 为什么排第一：桌面端只能调用已经合进 Core `main` 的命令和字段。按共享契约规则，fixture 必须和命令在同一个 Core PR 里合入，桌面端再把 `PINNED_CORE_REVISION` 升到包含它的 commit。
- 这个 PR 不改插件契约，不升任何版本，所以不需要改四种语言的 SDK，也不需要登记插件协议更新记录。PR 说明里写明这一点。

**② 桌面端 PR：默认折叠和设置卡片，Core PR 合入后提交**

- 内容：
  - 升级 `PINNED_CORE_REVISION`。
  - 实现 `folding.go` 的默认折叠流程和 `editorview` 的批量折叠。
  - 设置页新增“代码折叠”卡片，并补齐 i18n 词条。
  - 新增功能矩阵条目 `editor-default-folding.json`。
  - 带上本提案 Note。
- 动 `editorview` 之前，先在干净的 `main` 上运行 `editor-bench.sh` 和 `workbench-bench.sh`，留下改动前的基线。改完后在同一台机器上再跑一遍，把对比写进 PR 说明。不先跑基线，事后就没法对比。
- PR 流程：
  1. 先用 `gh pr create --draft` 建 Draft PR，这时只跑 Linux 检查。
  2. 依次完成本地测试、无头截图、macOS 本机验收和 Windows 虚拟机验收。
  3. 全部通过后再用 `gh pr ready` 改为可评审，这时才会运行完整 CI。
  4. 之后的修改攒在一起推送，不为了看 CI 结果反复推送。
- 合入前，在 Java 插件仓库用真实 jdtls 跑一遍行为验收（import、方法、内部类、匿名类和局部类），把结果写进 PR 说明。“jdtls 是否把匿名类列为符号”在这一步确认；如果没有列出，在 PR 说明和设置的 ⓘ 里写明。

**③ 桌面端 PR：符号类型图标（方案 A），在 ② 合入后提交**

- 内容：
  - 新增 IntelliJ 节点图标的 SVG，重新生成图标代码，并更新 `NOTICE`。
  - Structure 窗口改用图标显示符号类型。
  - 全局搜索的“类型”“符号”行在桌面端记下 `SymbolKind`，按它显示符号图标。
  - 更新功能矩阵的 `outline-symbols.json` 和 `search-global.json`。
- 它不需要新的 Core 改动，和 ② 改的文件也基本不重叠，技术上可以并行开发。排在 ② 之后，是为了不同时改动同一批工作台文件，也避免两个 PR 交替推送、重复运行完整 CI。
- 在 PR 说明里写明 jdtls 下注解类型实际显示成什么图标，并为“区分注解”单独开 Issue。
- 这个 PR 合入时，#2763 才算全部完成。所以要在这个 PR 里把本 Note 从 `proposed/` 移到 `implemented/`：把“提案”改写成“决策”，补上“后果”和“验证”两节，并运行 `./scripts/agent-notes/verify-agent-notes.sh`。

**清理 #2820：已由 #2835 提前单独提交，不再等 ③**

- 原计划是 ③ 合入后，先确认新函数覆盖了旧用途，再删除旧入口。实际核对发现 `fileicons.ForType`、`fileicons.ForSymbol` 没有任何调用方，“覆盖旧用途”没有内容可确认，所以提前删除，让 ③ 从一开始就只有一套符号图标接口。
- #2835 只删除这两个函数、只服务它们的枚举值和对应测试，保留图标资源，不改变界面行为。它仍是单独的小 PR，没有夹在 ③ 里。
- ③ 开始前确认 #2835 已合入 `main`，再从包含它的 `main` 拉分支。③ 里不要再新增只区分“类型 / 非类型”的入口。

**之后单独开的 Issue**

- 项目树和编辑器标签页按文件内类型显示图标（方案 B），需要新增插件扩展点。
- 区分注解类型的图标。
- 保存用户手动折叠的状态。

## 考虑过的备选方案

### 宿主扫描文本识别 import 和方法

好处是不依赖语言服务器，打开文件马上就能折叠。不采用的原因：每种语言都要写一份规则，违反“工具专属知识归插件或上游”的规则；而且语言服务器已经能给出准确结果，没必要另写一份。

### 只在 Go 里把 `kind` 和符号匹配起来

改动最少，不需要动 Core。不采用的原因：这些都是与平台无关的规则，按逻辑归属必须放进 Core。另外，单独放在 Core 里，fixture 才能覆盖各种边界情况。

### 让语言服务器或插件直接返回“方法”“内部类”等自定义折叠类型

LSP 允许自定义 `kind` 字符串，这样匹配最准确。不采用的原因：jdtls 不会返回这些类型，要做到就得改插件契约，并让每个插件都实现一遍；标准的符号数据已经够用。

### 项目树也在这一期按类型显示图标（方案 B）

用户最直观的需求可能就是这一项。不在这一期做的原因：项目树里的文件大多没有打开，拿不到文档符号，需要新增“文件符号类型”插件扩展点，涉及 Core 契约、四种语言 SDK 和插件仓库，工作量和风险都远大于方案 A。

## 验收标准

### 默认折叠：行为

- 新安装或从未修改过设置的用户，打开带 import 的 Java 文件，语言服务器就绪后 import 块自动折叠，方法和类都不折叠。
- 4 项设置分别单独开启时，各自只折叠自己那一类：
  - 方法：普通方法、构造器、内部类里的方法都会折叠。
  - 内部类：成员内部类、内部接口、内部枚举都会折叠，最外层的类不会。
  - 方法内的类：作为方法参数的匿名类和方法里的局部类都会折叠，成员内部类不会。
- Javadoc 不会被当作方法折叠。
- 光标所在的范围不会被折叠，包括从“跳转到定义”和全局搜索打开的目标行，以及会话恢复后的光标行。
- 默认折叠完成后，手动展开某个范围，再编辑文件、保存，或等折叠范围重新请求，该范围都保持展开。
- 语言服务器还在启动时就开始编辑的文件，服务器就绪后不再自动折叠。
- 没有语言服务器的文件，或只有缩进折叠的文件，不会自动折叠，也没有报错提示。
- 关闭全部 4 项后，打开文件时不额外请求文档符号。只开 import 时，也不额外请求文档符号。
- 默认折叠前后，页面第一行可见内容的位置不变。
- 修改设置不会改变已经打开的文件；之后打开的文件按新设置折叠。

### 设置

- “外观与行为 → 编辑器”里能看到“代码折叠”卡片，4 个开关显示的是实际生效值（默认 import 开、其余关），ⓘ 说明适用条件。
- 修改后重启应用，设置保持不变；“恢复默认”恢复为 import 开、其余关。
- 中文界面搜索“折叠”“fold”“import”，英文界面搜索“fold”“import”，都能找到这张卡片所在的编辑器页。

### 图标

- Structure 窗口里，类、接口、枚举、方法、构造器、字段、常量等使用不同的图标，亮色和暗色主题下都清晰。没有对应图标的种类仍显示原来的彩色字母。
- 全局搜索的“类型”和“符号”结果显示符号图标，文件和文本结果仍显示文件图标。
- PR 说明写明 jdtls 下注解类型显示成什么图标（实测结果）。

### 工程要求

- Core：`cargo test` 覆盖新命令和所有 fixture 情况；Core PR 不改插件契约，不升任何版本。
- 桌面端测试按 `.agents/skills/write-stable-tests/SKILL.md` 编写，不依赖任何具体插件：
  - 语言服务器来源：用合成插件（插件 ID 形如 `dev.lithe.test.folding`）和测试提供的替身语言服务器，返回带 `kind` 的折叠范围和文档符号，断言折叠了哪些行、只应用一次、编辑后不再重新折叠、光标所在的范围不折叠。
  - 插件提供者来源：沿用 `newRegisteredProviderFixture`（`completion_provider_test.go`）的方式覆盖。
  - 失败路径：文档符号请求失败时只折叠 import；文档符号超时时只折叠 import，并记录 `app.background.operation_failed`。
- `editorview` 的批量折叠有单元测试：只折叠视图自己的范围，第一行可见内容位置不变，不隐藏光标。“只重算一次布局”由实现的写法保证（先设好全部折叠状态再调用一次 `refold`），不单独测试。
- 截图证据：设置卡片和 import 折叠后的编辑器各有中文深色和英文浅色的无头截图；Structure 窗口和全局搜索的图标各有亮暗两套截图。
- 性能：在同一台空闲机器上，分别在改动前后运行 `scripts/desktop/perf/editor-bench.sh` 和 `scripts/desktop/perf/workbench-bench.sh`，对比结果写进 PR 说明；新引入的超预算项逐项解释。
- i18n：`node scripts/i18n/verify-app-language-localization.mjs` 和 `node scripts/i18n/generate-i18n.mjs --check` 通过。
- 功能矩阵：
  - 新增 `shared/platform-feature-matrix/features/editor-default-folding.json`。
  - 图标改动更新 `outline-symbols.json` 和 `search-global.json`。
  - macOS 和 Windows 的状态只按实际验证结果填写。
- 平台验收：
  - Windows 用 Parallels 虚拟机做交互验收，按 `.agents/skills/debug-windows-on-parallels/SKILL.md` 进行；macOS 在本机验收。
  - 验收后关闭所有测试用 Lithe 进程，并确认没有残留。
- 插件仓库：在 Java 插件仓库用真实的 jdtls 跑一遍上面的行为验收（import、方法、内部类、匿名类和局部类），结果写进桌面端 PR 说明，不搬进本仓库。

## 风险

- **语言服务器结果来得晚**：jdtls 冷启动可能要几十秒。如果用户这时还在看文件开头，import 被折叠时内容会往上移。缓解：保持第一行可见内容的位置不变；用户编辑过就不再应用。如果实测仍然干扰明显，可以再加“打开后超过一定时间就不应用”的上限，上限值放在 Core 偏好里。
- **对应规则在其他语言上可能不准**：对应规则按“结束行相差不超过一行”匹配，个别服务器的范围可能对不上，多数情况下只会少折叠。有一种情况会折错：服务器没给方法本身折叠范围，而方法体最后一个语句块的范围又刚好结束在方法倒数第二行，这时会折叠那个语句块。语句块不是符号，单靠 LSP 的范围和符号数据分不出来；目前已知的服务器都会给方法本身折叠范围。新的边界情况补进 Core fixture。
- **jdtls 是否把匿名类列为符号**：如果 jdtls 不在文档符号里返回匿名类，“方法内的类”就只对局部类生效。需要在 Java 插件仓库实测；如果确实缺失，在 PR 说明和设置的 ⓘ 里写明，而不是在宿主里补特判。
- **注解显示成接口图标**：注解类型可能显示为接口图标，见第二部分的已知限制，后续单独开 Issue 处理。
- **多一次文档符号请求**：开启方法类设置后，每次打开文件会多一次文档符号请求。这只发生一次，并且优先复用 Structure 窗口已有的结果，所以影响有限，用工作台基线确认。
- **回退方式**：用户关闭全部 4 项设置即可完全回到原来的行为；第三个 PR 可以单独回滚，不影响折叠功能。

## 适用范围

- `desktop/internal/workbench/folding.go`
- `desktop/internal/workbench/folding_defaults.go`
- `desktop/internal/editorview/fold.go`
- `desktop/internal/core/plugin_symbols.go`
- `desktop/internal/core/editor_essentials.go`
- `desktop/internal/core/default_folding.go`
- `desktop/internal/settingswindow/editor_preferences_view.go`
- `desktop/internal/settingswindow/editor_folding_view.go`
- `desktop/internal/workbench/outline_view.go`
- `desktop/internal/workbench/search_everywhere_lsp.go`
- `desktop/internal/workbench/search_everywhere_view.go`
- `desktop/internal/fileicons/`
- `shared/i18n/`
- `shared/platform-feature-matrix/features/`
