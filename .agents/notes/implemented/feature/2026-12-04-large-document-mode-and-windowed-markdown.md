# Agent 笔记：GB 级文件以大文档模式打开，大 Markdown 按窗口渲染

状态：已实现

## 先说结论

以前超过整文件预算（Core 搜索偏好 `maxFileBytes`，默认 16 MiB）的文件打不开，超过 1 MiB 的 Markdown 没有预览。
现在这两类文件都能用，但做法不是“把上限调大”，而是换成不随文件大小增长的路径：

1. **大文档模式**：超过整文件预算、不超过 2 GiB 的本地文本文件（UTF-8 以及普通文件支持的其他编码）分片流式读入 rope（一种把文本切成小块、编辑只改动几块的数据结构），
   保留语法高亮、编辑、逐个查找替换和受保护的保存；所有需要“整篇文本一次交给别人”的功能在这类文档上关闭，其中包括语言服务器（LSP）。
2. **Markdown 窗口渲染**：超过 1 MiB 的 Markdown 只把视口附近约 0.5 MiB 的一段（窗口）交给渲染器，滚动接近窗口边缘时换下一段；
   源码和预览仍按文件自己的行号同步滚动。

开发者最需要记住：新增任何“读整篇文本”的功能时，必须先判断 `document.large`，大文档上要么不做，要么改成分片实现。

## 问题

- 打开文件的旧路径把整个文件读成一个 `[]byte`，交给 Core 判断编码，再建 rope。1 GiB 的文件会同时存在好几份整篇副本，
  而且 Core 的 `file.read` 和借用文档的 C ABI 都以 64 MiB 为上限。
- 自动保存、崩溃恢复草稿、本地历史、Git 行标记、文件内查找、插件文档同步（LSP）都按“整篇文本”工作。
  在 GB 级文件上，它们每次按键都会复制或发送整篇内容，编辑器会卡住，语言服务器也会被拖垮。
- Markdown 预览每次编辑都重新渲染并排版整篇，耗时随文件大小增长，所以原来超过 1 MiB 直接显示“文件过大”。
- 折行（软换行）时视图为每一行保存行数，并在每次按键后重建全部行的前缀和，按键耗时与行数成正比。
- 超过 20,000 字节的行整行不着色，压缩过的 JS/JSON 完全没有颜色。

## 决策

### 大文档模式（`desktop/internal/workbench/large_documents.go`）

- **触发条件**：`readDocumentEncodedLimit` 因超过整文件预算返回 `errTooLarge`，并且是本地文件。远程（SSH 主机）文件不走这条路径，
  因为 Core 的一次远程请求读不了这么多。上限 `largeDocumentMaxBytes` 是 2 GiB。
- **读取**：`documentio.ReadStream` 每次读 1 MiB，直接追加到 `rope.Builder`，全程只有一份文本。
  文本分类（是否纯文本、是否合法 UTF-8）仍由 Core 的 `lithe_core_is_plain_text` 决定：该规则逐字符判断，所以可以按分片调用，
  分片在字符边界切开，多个分片并行分类。带 BOM 或不是 UTF-8 的大文件改走下面“其他编码”一节的路径。
- **保存**：`documentio.WriteGuardedText` 把 rope 流式写到临时文件再替换，写之前把磁盘内容与上次读到的 rope 流式比较，
  保留“外部改过就不覆盖”的保护。纯 UTF-8 不经过编码；其他编码见下一节。
- **外部修改检查**：先用 `documentio.Matches` 流式比较，确实不同才重新读入。
- **关闭的功能**：语言服务器和所有依赖 `languageID` 的功能（大文档只取语法 grammar，`languageID` 为空）、全部替换、
  自动保存、恢复草稿、本地历史、Git 行标记与行内 blame、换行符转换、插件对文档的整篇编辑、HTML/SVG 预览、断点重定位。
  打开时用一条通知说明；被拒绝的命令提示“大文件不支持此功能”。
- **保留的功能**：视口语法高亮（高亮器本来就只分词可见范围）、编辑、撤销重做、手动保存、Markdown 窗口预览、文件内逐个查找和替换。

### 查找和逐个替换（#2801）

查找栏左侧按钮展开或收起替换输入。普通文档保留当前项、选区和全部替换；超过整文件预算时仍可展开替换并逐个操作，**只禁用全部替换**。
Core 在读取正文前就拒绝大文档的批量请求，避免只有按钮禁用、其他调用入口仍能批量编辑。

大文档把不可变 rope 快照借给 Core，由 Core 按需读取 64 KiB 数据块，匹配、正则捕获展开、循环导航和限额都在 Core。
复用开源 `regex-cursor`（MIT/Apache-2.0）支持跨块正则与 Unicode，不在 Go 手写正则或把每个块当成独立文档。
每次只返回一个匹配，不为总数保存或扫描全部匹配；向后查找从当前位置附近开始，向前查找在后台扫描之前的匹配，仍然可以取消。
没有新增运行时文件或文本缓存，块缓冲随同步调用释放，不改变签名和增量更新基线。

单次替换只改 rope 中受影响的部分，在工作线程准备行宽、UTF-16 坐标和折行行数；窗口线程合入已准备结果，保留其他行的高亮和布局索引。
期间文档、保存基线、查询代次或折行宽度发生变化时不应用旧结果；只读和输入法组合输入仍禁止编辑。每次替换是一条独立撤销记录。

正确做法：把 `TextSnapshot()` 交给 `FindEditorTextChunks` 的原生读适配器，由 Core 决定读取位置和数量。
不要对大文档调用普通 `FindEditorText(snapshot.Bytes())`，也不要在每个数据块分别调用普通查找：前者复制整篇，后者丢失跨块匹配和正则上下文。

### 其他编码的大文档（`desktop/internal/workbench/large_document_encoding.go`）

普通文件支持的编码（带 BOM 的 UTF-8、UTF-16 LE/BE、GBK、GB18030、Big5、Shift-JIS、EUC-JP、EUC-KR、Windows-125x、KOI8-R），大文档同样支持：
自动识别、状态栏“按编码重新打开”和“以编码保存”都可用。

- **编码规则仍全部由 Core 决定**。Core 的 `text.decode`、`text.encode` 只接受整段载荷，所以平台层把文件按**行边界**切成约 1 MiB 的段，
  逐段交给 Core。行边界是所有这些编码都可以安全切开的位置：字节 `0x0A` 在兼容 ASCII 的编码里不会是其他字符的一部分，
  UTF-16 则在偶数偏移上找码元 `0x000A`。平台层对编码的了解仅限于“哪几个字节是换行”。
- **识别**：先按纯 UTF-8 读；失败后才走这条路径。纯 ASCII 的段在各种编码里字节相同，直接放进 rope（仍由 Core 判断是否文本），
  用第一个含非 ASCII 字节的段让 Core 识别编码，之后各段按这个编码解码。自动识别出的编码必须能无损解码整个文件，否则仍按
  原来的原因拒绝（二进制文件照旧进十六进制查看器）；用户手动选的编码允许有损，并照旧提示。
- **并行与内存（#3251）**：不能按机器核数无限增加同时存活的 JSON 请求。每个读写任务按处理器个数并行，最多 10 段，按原顺序取结果（`inOrder`）。
  解码输入缓冲随结果归还给读取线程，只搬走末行残片。超过 2 MiB 的转码缓冲不进并行窗口，也不留作复用。Core 成功响应直接解到目标类型，省去一份整段 JSON。代价是长行要等待此前的请求完成。
- **文件边界**：Core 把每次请求当成独立文件。仅文件开头的字节顺序标记（BOM）属于元数据，后续段被 Core 去掉的 U+FEFF 必须作为正文写回 rope，否则下次保存会丢字。
  Core 已确认 UTF-8 后，后续有效段只需分类，不必转码；用户指定编码时的非法序列仍交给 Core。保存时已是目标字节的段先等前面的编码完成，再从缓冲直接写入并计算摘要。
  用 `TestLargeDocumentPreservesInteriorBOM` 核对跨段原始字节，`BenchmarkLargeDocumentEncoding/firstFrame` 测请求打开至无头工作台绘制文档，不代表真机显示时间。
- **不保留原始字节**：普通文件为了比较磁盘内容会保留一份原始字节，1 GiB 的文件不能再多占 1 GiB。大文档改为保留
  “文件长度 + SHA-256”（`largeIdentity`，读入和写出时顺带算出），放在 `document.diskBytes` 原来放原始字节的位置，
  所以保存保护、外部修改检查、冲突处理沿用同一套流程，不用另写一套。
- **保存**：`encodedRope` 把 rope 逐段交给 Core 编码后流式写出；遇到该编码无法表示的字符，保存失败且文件不变，
  用户刚选的编码会撤回。硬链接“原地写入”模式会先完整编码一遍再动文件，避免写到一半才发现无法编码。
- 单行超过 32 MiB 的非 UTF-8 文件无法切段，不打开。Core 识别不出编码的文件（例如不带 BOM 的 UTF-16）与普通文件一样不作为文本打开。

### Markdown 窗口渲染（`desktop/internal/workbench/markdown_window.go`）

- 每个文本版本在后台线程扫描一次全文，得到**切点**（cut）：相隔至少 64 KiB 的行首，并记录该处是否位于围栏代码块内以及围栏的开头行。
  窗口只能从切点开始。之所以必须扫全文，是因为“这一行是不是代码”取决于前面有没有未闭合的围栏，无法只看局部。
- 窗口取“页面顶部那一行”前 128 KiB、后 384 KiB 所在的切点区间。顶部行离窗口两端不足 64 KiB 时换窗口。
  从围栏内开始的窗口会在最前面补上围栏开头行，所以代码块仍按代码渲染。
- 网页预览：渲染消息带上 `base`（窗口第一行之前有多少行），`markdown.js` 在读取 `data-sourcepos` 的一处加上它。
  这样页面收发的行号始终是文件行号，换窗口期间页面与宿主不会对同一个数字有两种理解。
- 原生预览：`lineBase`、`byteBase` 记录窗口在文件中的位置，行映射在 `pageOffsetForEditor`、`editorOffsetForPage` 里换算。
- 目录（Contents）只列当前窗口内的标题。
- 窗口大于 4 MiB（文件里有几兆字节的单行）时仍显示“文件过大”。

### 算法复杂度

- 折行行数表改为 `wrapIndex`（`desktop/internal/editorview/wrap_index.go`）：每 128 行一块，块上建一棵同时累计行数和屏幕行数的树状数组。
  单块内的编辑是 O(log 块数)，跨块或写满一块时重切并重建树，代价是块数。
- 屏幕行数按帧分摊计数（`wrap.go` 的 `settleRows`）：打开折行文档、改变宽度时不再一次读完全部行。每一帧先算视口内的块，
  再算固定数量的其余块（`wrapSettleLines` 8192 行或 `wrapSettleBytes` 256 KiB，先到为准），还有剩余就再请求一帧。
  没算过的行暂按一屏幕行计，只影响滚动条长度和滑块位置；视口顶部那一行在计数过程中保持不动。
  不超过 `wrapWholeLines`（2048 行）的文档，以及带文档块（doc blocks）的文档仍一次算完，因为后者的位置取决于它上方全部行。
- 待算的块很多（1024 块以上，约 13 万行）时，行数改由后台协程并行计数（`wrap_rows_job.go` 的 `rowsJob`），
  界面线程每帧只算视口内的块，再把后台算好的结果并入索引。并行度是处理器个数的一半减一，留出界面线程和高亮线程；
  用满全部处理器时界面协程会被挤出调度，实测出现 2–10 ms 的帧。
- 行索引随内容在后台预建（`rowsSeed`，`PrepareText` 时启动）：1 GiB 文档的索引约 10 MB，如果在界面线程上分配，
  遇到垃圾回收的标记阶段会被迫协助回收，出现几十毫秒的卡顿。**界面线程上不做与文档大小成正比的分配**是这次定下的规则。
- 折叠隐藏的行用有序区间（`foldSpan`）表示，查询是二分查找。开合折叠只把新旧区间涉及的块标为待重算；
  不折行时全部折叠打开后仍保留行索引，下次关折叠不用为全部行重建，编辑时才丢弃。
- 整篇行宽扫描（`widestOf`）按行区间并行。
- 逐帧缓存：行的起止位置按行号缓存 1024 项（`longline.go` 的 `spanCache`，一帧内同一行被绘制、命中测试、小地图多次查询）；
  小地图在只有高亮变化时只重做高亮线程报告的那些行（`minimap.go` 的 `changedLines`），不再每帧重建全部色块；
  分词缓存一次申请整个行范围（`syntax/cache.go` 的 `requestRange`），不逐行挪动条目。
- 小地图的色块画进一张设备像素位图（`minimap_bitmap.go`），一帧只提交一个图元，不再是几千个矩形。色块边缘按 `gfx.Canvas.Fill`
  的同一规则对齐到整设备像素，所以像素与矩形画法一致；内容不变的帧复用同一版本的位图，不重新上传。位图用两块缓冲轮换，
  因为窗口可能还持有上一帧。
- 超长行只分词行首 20,000 字节，其余默认色，行尾状态不向后传递；为取得起始状态而回放前面的行时跳过超长行。

### 正确做法

- 新功能需要整篇文本时：`if d.large { return }`，或者像保存那样改用 `TextSnapshot()` 加流式接口。
- 需要告诉用户命令不可用时调用 `a.refuseLarge(d)`。

### 不要这样做

- 不要对大文档调用 `d.view.Text()`、`TextSnapshot().String()` 或 `Bytes()`：这会复制整篇文本，1 GiB 的文档每次多占 1 GiB。
- 不要靠调大 `markdownPreviewMaxBytes` 或 Core 的 64 MiB 上限来“支持”大文件：耗时和内存仍随文件增长。
- 不要让窗口从任意行开始：围栏内的行会被当成正文渲染。

## 考虑过的备选方案

### 内存映射或按需分页读文件

最有吸引力的地方是打开几乎不花时间，内存占用也小。没有采用，因为文件被别的程序改写或截断时，映射内容会在编辑中途变化，
“磁盘与上次读到的内容比较”这条保存保护就失去了依据；Windows 上映射还会锁住文件。实测流式读入 1 GiB 约 3–4 秒，可以接受。

### 把 Core 的整文件上限调到 GB 级

改动最少。没有采用，因为整篇 `[]byte`、JSON 载荷和 rope 会同时存在，内存是文件的几倍，而且每个整篇功能都要跟着放大。

### Markdown 整篇渲染后在页面里虚拟滚动

页面滚动最顺滑。没有采用，因为瓶颈在 Core 渲染整篇和 WebView 解析整篇 HTML，虚拟滚动不减少这两步，每次编辑仍要重做。

### 不扫全文，从最近的标题行开始窗口

省掉每个版本一次的扫描。没有采用，因为代码块里以 `#` 开头的注释行会被误认为标题，窗口从那里开始就会把整段代码渲染成正文。

## 后果

### 1 GiB 实测（Apple M4、10 核、24 GB，2026-12-04）

磁盘上的真实文件，`BenchmarkLargeDocument`（`desktop/internal/workbench/large_documents_bench_test.go`）：

| 操作 | 耗时 | 额外分配 |
| --- | --- | --- |
| 流式读入 rope | 2.9–4.3 s | 常驻约 1.12 GB，比文本多约 4.5% |
| 与磁盘内容比对（保存前、外部修改检测） | 99–147 ms | 1 MiB |
| 保存 | 1.0–1.6 s | 3 MiB |
| Markdown 切点扫描（后台，每个版本一次） | 0.65–0.82 s | 6 MiB |
| 取 Markdown 窗口 | 30–40 µs | — |

内存中的 1 GiB 文档（约 2000 万行），`scripts/desktop/perf/editor-bench.sh` 的编辑器基准：

| 操作 | 耗时 |
| --- | --- |
| 按键 | 49–58 µs |
| 回车 | 35–48 µs |
| 撤销、重做 | 57 µs |
| 移动光标 | 44–49 µs |
| 粘贴 | 1.3 ms |
| 绘制一帧 | 49–64 µs |
| 滚动一帧 | 52 µs，0 次分配 |
| 折行时按键 | 30 µs（改前 36.3 ms） |
| 改变折行宽度后的一帧 | 0.36 ms（改前 240 ms） |

单帧最慢耗时，`BenchmarkEditorViewWorstFrame`（`desktop/internal/editorview/worst_frame_bench_test.go`）。
120 Hz 屏幕一帧是 8.3 ms：

| 场景 | 1 GiB 最慢帧 | 首版（按帧分摊前后） |
| --- | --- | --- |
| 折行文档的第一帧 | 0.46–0.56 ms | 1.8–2.1 ms |
| 拖动窗口边缘，每帧换一次折行宽度 | 0.2 ms | 1.4 ms |
| 折行文档拖滚动条到任意位置 | 0.26 ms | 1.0 ms |
| 不折行拖滚动条到任意位置 | 0.07 ms | 0.07 ms |
| 开合一个一千行的折叠 | 平均 40 µs；打开文档后第一次 0.11 ms | 每次 5.7–8 ms |

1 GiB 折行文档的全部行数从打开到算完约 0.7 秒（只按帧分摊时要 20–40 秒），`BenchmarkEditorViewWrapSettle`。

整个窗口的一帧，`BenchmarkLargeDocumentWindow`（`desktop/internal/workbench/large_document_window_bench_test.go`）：
磁盘上的真实文件按用户的方式打开，每一帧是完整工作台（标签、项目树、工具窗口、状态栏、小地图）的布局和绘制，
用 Viva 的无头驱动，不含光栅化：

| 场景 | 1 GiB | 10 MiB |
| --- | --- | --- |
| 滚轮，每帧几行 | 0.34–0.61 ms | 0.33 ms（改前 0.70 ms） |
| 快速甩动，每帧换一整屏 | 0.85 ms，最慢 2.1–3.8 ms | 0.85 ms（改前 2.0 ms） |

其他编码的 1 GiB 文档，`BenchmarkLargeDocumentEncoding`（`desktop/internal/workbench/large_document_encoding_bench_test.go`），
文本是四分之一中文行的日志：

| 编码（文件大小） | 读入 | 保存时编码 |
| --- | --- | --- |
| GBK（0.93 GiB） | 8.4 s，118 MB/s | 34 s，29 MB/s |
| UTF-16 LE 带 BOM（1.7 GiB） | 7.9 s，230 MB/s | 8.4 s，217 MB/s |

这是链接 release 构建的 Core（发布包的配置，`LITHE_DESKTOP_CORE_PROFILE=release`）的数字。测试默认链接未优化的 debug 构建，
同一基准是 GBK 读入 15.4 秒、保存 112 秒，UTF-16 读入 23.5 秒、保存 43.5 秒，不能当作用户看到的速度。
同样的文本以 UTF-8 读入约 3–4 秒、保存约 1–1.6 秒。差距全部在 Core 的调用里（CPU 剖析中 97% 是 cgo 调用）；
不并行时（debug 构建）GBK 读入约 11 MB/s、保存约 1.9 MB/s。

复现：`LITHE_EDITOR_PERF_LARGE_BYTES=1073741824 ./scripts/desktop/desktop-go.sh test ./internal/workbench/ -run '^$' -bench LargeDocument`，
最慢帧把包换成 `./internal/editorview/`、基准换成 `EditorViewWorstFrame`，对照用 `EditorViewFrameJitter`（`-benchtime 60s`）；折行计数的长帧用 `EditorViewWrapSettle/1GiB`（`-benchtime 60x`）；按显示节拍的掉帧用 `EditorViewPacedFrames`（`-benchtime 60x`）。1 GiB 规模不在默认基线里，需要约 4 GB 空闲内存。

### 其他后果

- 折行文档按键：10 MiB 从 379 µs 降到 31 µs，不再随行数增长。含大折叠的 10 MiB 文档绘制和滚动从 620 µs 降到 33–40 µs，且不再分配。
- 折行文档刚打开或刚改宽度时，滚动条长度要等后台计数完成才稳定（1 GiB 约 0.7 秒），这期间视口内容和顶部行是准确的。
- 小地图改成位图后，同一时段交替运行新旧两种画法四轮（整窗口基准，10 MiB）：甩动一帧 1.10 / 1.38 / 2.89 / 1.40 ms 对
  2.57 / 1.87 / 3.91 / 2.04 ms，每轮都是位图更快；滚轮一帧四轮里三轮更快。测量时机器上有其他任务（负载 9–12），
  绝对值偏高，只能看成对的相对关系。像素一致性有两层验证：单元测试在 1×–3× 六种缩放下把位图与矩形逐像素比较；
  无头光栅化的真实截图在 1×、1.5×、2× 和明暗主题下，两种画法最多相差 1 级色阶（1/255）。
- 小地图位图的上传成本在窗口用的同一套 Metal 管线上量过（Viva 的离屏渲染器，100×800 点、2× 屏即 200×1600 像素，
  每帧含渲染和像素回读，六轮中位数）：空帧约 0.48 ms，位图不变约 0.87 ms，位图每帧换内容约 1.3 ms，
  3000 个每帧都换的矩形约 1.3 ms。位图内容变化时每次上传约 0.4–0.5 ms，GPU 一侧与画几千个矩形持平；
  省下的是 CPU 一侧组帧时逐个比对图元的时间。基准写在 Viva 内部包里，是临时的，没有提交。
- 偶发的长帧是绘制线程在操作系统层面没有运行，不是编辑器在算，也不是在等编辑器自己的锁。基准给每一帧同时记墙上时间和
  绘制线程的 CPU 时间（`frameWatch`），并记等锁总时间和垃圾回收最长停顿。测量时机器上一直有其他任务（负载 5–17，已用 2.4 GB 交换空间）。
  1 GiB 折行文档每轮打开 60 次、约 160 万帧，共九轮：超过 25 ms 的帧每轮 0–30 帧，最慢 5–202 ms；最慢那一帧用的 CPU 是
  0.06–1.4 ms，所有帧里 CPU 最多的一帧是 0.62–3.2 ms，垃圾回收最长停顿 0.17–9.6 ms。阻塞剖析（`-blockprofile`）里，
  有 30 帧超过 25 ms 的一轮中，75 万帧的 `Paint` 在 Go 的锁、条件变量和通道上总共只阻塞 0.43 ms。
- 这类长帧比同时段的对照基准 `BenchmarkEditorViewFrameJitter`（100 KiB、帧间不做任何事）多：打开 1 GiB 折行文档时有 4 个
  计数线程满载约 0.7 秒，基准里它们与绘制线程同级。窗口里绘制在主线程，系统给的是“用户交互”级。把基准的绘制线程设成这一级
  （`LITHE_EDITOR_PERF_INTERACTIVE_THREAD=1`，仅 macOS）与默认级交替跑六对：默认级每轮超过 5 ms 的帧是 237、67、126、288、14、1，
  超过 25 ms 的是 9、3、19、30、2、0；交互级是 0、213、1、8、4、1 和 0、11、0、1、0、0。六轮里五轮接近干净，
  负载升到 17 的一轮没有改善。
- 长帧也不是垃圾回收造成的：绘制期间关掉回收（两次打开之间手动回收）与正常交替三对，每轮超过 5 ms 的帧是 146、135、0 对 23、255、1。
  跟着长帧变化的是整轮耗时：长帧多的几轮，打开一次的总时间从正常的 742–821 ms 升到 926–1418 ms，计数线程也一起被挤慢；
  整轮耗时正常的六轮里，超过 25 ms 的帧是 0、0、0、0、1、2。
- 长帧不能全算到别的程序头上。等到整机处理器空闲（负载 1.9，基准之外几乎没有任务）时跑的一轮，默认级仍有 80 帧超过 5 ms、
  2 帧超过 25 ms（最慢 77 ms，那一帧 CPU 0.10 ms），而同一时段对照基准是 0–4 帧和 0 帧；当时系统在收缩交换空间（已用 5.5 GB）。
  紧接着连续五轮（约 800 万帧，负载 4–10）：超过 25 ms 的帧每轮都是 0，超过 5 ms 的帧是 6、2、5、1、1，最慢 7.8–10.4 ms；
  临时计数显示五轮里只有 1 次读盘缺页，慢帧期间没有。所以缺页也不是原因，剩下的是内核里看不到的等待，没有管理员权限追不下去。
  连续绘制时，1 GiB 折行文档刚打开的约 0.7 秒里，160 万帧中通常有 1–6 帧到 8–10 ms。
- 这些帧的等待在 Go 的调度器里，并且有基准写法的成分。运行时的调度延迟直方图里“可运行却等了 5 ms 以上”的次数与慢帧同升同降
  （三轮：慢帧 3、1、0，等待 5、7、0）；执行追踪显示等待发生在 `Paint` 内部：绘制协程一帧接一帧不停地跑，
  连续运行超过 10 ms 就被运行时按时间片打断，再等重新排上。窗口里每帧画完就回到系统的事件循环，不会连续跑 10 ms。
  让计数协程每 8 块让出一次（`runtime.Gosched`）试过，没有改善（按节拍掉帧 4、6、2 对 1、1、1），没有采用。
- 所以另有按显示节拍绘制的基准 `BenchmarkEditorViewPacedFrames`：每 8.33 ms 画一帧，帧间休眠，一帧从该画的时刻到画完超过
  一个节拍算掉帧。各轮掉帧（每轮 60 次，负载 2–9）：打开折行 100 KiB（每轮约 1800 帧）2、0、5、1、0，
  1 GiB（每轮约 8800 帧）0、0、1、1、1、8、1、41；持续翻页滚动 100 KiB（每轮 7200 帧）1、0、1、0、150，1 GiB 是 0、1、1、6、0。
  安静的轮次里 1 GiB 文档最长一次绘制 1.4–3.9 ms，掉的帧是休眠醒来迟到；受干扰的轮次里小文档同样掉帧，最多一轮 150 帧。
  1 GiB 文档的掉帧率不高于小文档。
- 机器接近空闲时（负载 2–3，整机处理器空闲 65–88%）重跑三轮：1 GiB 持续翻页滚动 21600 帧掉 0 帧，最长一次绘制 0.61–1.25 ms；
  1 GiB 打开折行约 25800 帧掉 2 帧，最长一次绘制 2.26–3.77 ms；100 KiB 对照打开折行 5400 帧掉 2 帧、滚动 21600 帧掉 1 帧。
  每一个掉帧都是休眠醒来迟到（最多 32 ms，发生在小文档上），没有一次是绘制本身超过一个节拍：编辑器一帧最多用 120 Hz 预算的 45%。
  基准用 `time.Sleep` 定节拍，窗口用显示器的垂直同步驱动，醒来迟到在窗口里的表现没有验证；真实窗口和 Windows 都没有实测。
- 其他编码的大文档读写速度受 Core 限制：`text.decode`、`text.encode` 走 JSON 载荷，GBK 等编码的汉字编码器本身也慢。
  并行之后读入是 UTF-8 的两倍多时间，GBK 保存约慢二十倍；要再快需要 Core 提供不经 JSON 的分段编解码接口并启用快速汉字编码表（#2691）。
- 超长行现在有颜色，所以含超长行的文档绘制从 1.3 µs 升到 4.5 µs、按键从 2.3 µs 升到 6.4 µs。
- 编辑后的 Markdown 预览要等后台切点扫描完成才更新。
- 大文档没有全部替换、历史和语言功能。查找和替换当前项支持分块读取；向前查找、跨很长范围的正则或找不到匹配时仍需后台扫描，取消请求终止读取。
- 大文档的阈值规则和 Markdown 切点扫描目前写在 Go 平台层，属于应进 Core 的可共享逻辑，迁移另行跟踪。
- Core 已提供分块查找入口；按段切分与编码转换、阈值判定的现有迁移跟踪保持原范围。

## 界面截图

无头光栅化（2×），GBK 编码、2 MiB 的 Go 文件以大文档打开，`TestVisualLargeDocument` 生成：

![打开时，浅色](https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/large-documents/large-document-opened-light.png)
![滚到第 30000 行，浅色](https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/large-documents/large-document-middle-light.png)
![打开时，深色](https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/large-documents/large-document-opened-dark.png)
![滚到第 30000 行，深色](https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/docs/assets/large-documents/large-document-middle-dark.png)

## 验证

- `LITHE_VISUAL_OUTPUT_DIR=<目录> ./scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual ./internal/workbench -run '^TestVisualLargeDocument$'`：生成上面的截图。

- `./scripts/desktop/desktop-go.sh test ./internal/editor/rope/ ./internal/documentio/ ./internal/editorview/ ./internal/editor/syntax/ -count=1`
- `./scripts/desktop/desktop-go.sh test ./internal/workbench/ -run 'Large|Markdown|Preview|Outline' -count=1`
- `./scripts/desktop/perf/editor-bench.sh run --count 6`：改动前后对比写在 PR 说明里。

- `./scripts/desktop/desktop-go.sh test ./internal/core ./internal/editorview ./internal/workbench -run 'EditorFind|PreparedSingleEdit|LargeDocumentFind' -count=1`：分块共享向量、替换入口、逐项导航、撤销与失效保护。
- `LITHE_VISUAL_OUTPUT_DIR=<目录> ./scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual ./internal/workbench -run '^TestVisualEditorReplaceToggle$'`：中英文、明暗主题的收起/展开/大文档替换状态。

## 适用范围

- `desktop/internal/editor/rope/stream.go`
- `desktop/internal/documentio/stream.go`、`write.go`
- `desktop/internal/workbench/large_documents.go`、`large_document_encoding.go`、`encoding.go`、`documents.go`、`document_observation.go`
- `desktop/internal/workbench/markdown_window.go`、`markdown_preview.go`、`markdown_web.go`
- `desktop/internal/webpreview/assets/markdown.js`
- `desktop/internal/editorview/wrap_index.go`、`wrap.go`、`wrap_rows_job.go`、`fold.go`、`longline.go`、`minimap.go`、`minimap_bitmap.go`、`paint.go`、`view.go`
- `desktop/internal/editorview/worst_frame_bench_test.go`、`desktop/internal/workbench/large_documents_bench_test.go`、
  `large_document_window_bench_test.go`、`large_document_encoding_bench_test.go`
- `desktop/internal/editor/syntax/highlighter.go`、`cache.go`
- `shared/platform-feature-matrix/features/editor-large-documents.json`、`markdown-rendering.json`
