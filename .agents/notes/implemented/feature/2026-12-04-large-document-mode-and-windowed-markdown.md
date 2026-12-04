# Agent 笔记：GB 级文件以大文档模式打开，大 Markdown 按窗口渲染

状态：已实现

## 先说结论

以前超过整文件预算（Core 搜索偏好 `maxFileBytes`，默认 16 MiB）的文件打不开，超过 1 MiB 的 Markdown 没有预览。
现在这两类文件都能用，但做法不是“把上限调大”，而是换成不随文件大小增长的路径：

1. **大文档模式**：超过整文件预算、不超过 2 GiB 的本地 UTF-8 文件分片流式读入 rope（一种把文本切成小块、编辑只改动几块的数据结构），
   保留语法高亮、编辑和受保护的保存；所有需要“整篇文本一次交给别人”的功能在这类文档上关闭，其中包括语言服务器（LSP）。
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
  分片在字符边界切开，多个分片并行分类。带 BOM 或不是 UTF-8 的大文件不打开，提示编码不支持。
- **保存**：`documentio.WriteGuardedText` 把 rope 流式写到临时文件再替换，写之前把磁盘内容与上次读到的 rope 流式比较，
  保留“外部改过就不覆盖”的保护。不经过 `encodeForSave`，因为大文档只有 UTF-8。
- **外部修改检查**：先用 `documentio.Matches` 流式比较，确实不同才重新读入。
- **关闭的功能**：语言服务器和所有依赖 `languageID` 的功能（大文档只取语法 grammar，`languageID` 为空）、文件内查找、
  自动保存、恢复草稿、本地历史、Git 行标记与行内 blame、换行符转换、插件对文档的整篇编辑、HTML/SVG 预览、断点重定位。
  打开时用一条通知说明；被拒绝的命令提示“大文件不支持此功能”。
- **保留的功能**：视口语法高亮（高亮器本来就只分词可见范围）、编辑、撤销重做、手动保存、Markdown 窗口预览。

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
- 整篇行宽扫描（`widestOf`）按行区间并行。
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
“磁盘与上次读到的内容比较”这条保存保护就失去了依据；Windows 上映射还会锁住文件。实测流式读入 1 GiB 约 2 秒，可以接受。

### 把 Core 的整文件上限调到 GB 级

改动最少。没有采用，因为整篇 `[]byte`、JSON 载荷和 rope 会同时存在，内存是文件的几倍，而且每个整篇功能都要跟着放大。

### Markdown 整篇渲染后在页面里虚拟滚动

页面滚动最顺滑。没有采用，因为瓶颈在 Core 渲染整篇和 WebView 解析整篇 HTML，虚拟滚动不减少这两步，每次编辑仍要重做。

### 不扫全文，从最近的标题行开始窗口

省掉每个版本一次的扫描。没有采用，因为代码块里以 `#` 开头的注释行会被误认为标题，窗口从那里开始就会把整段代码渲染成正文。

## 后果

- 1 GiB 文件（Apple M4）：打开 1.7–2.0 秒，按键 34 µs，与磁盘比较约 90 ms，保存 0.9–2.0 秒且只额外分配 3 MiB。
- 折行文档按键：10 MiB 从 379 µs 降到 32 µs，不再随行数增长。
- 512 MiB、5280 万行的 Markdown 扫描切点 1.1 秒，在后台；取窗口 26 µs。编辑后的预览要等这次扫描完成才更新。
- 大文档上没有查找、历史和语言功能。Core 的查找需要整篇载荷，分片查找要另行设计。
- 大文档的阈值规则和 Markdown 切点扫描目前写在 Go 平台层，属于应进 Core 的可共享逻辑，迁移另行跟踪。
- 重新评估的触发条件：Core 提供分片文档接口后，查找、编码转换和阈值判定应迁入 Core。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/editor/rope/ ./internal/documentio/ ./internal/editorview/ ./internal/editor/syntax/ -count=1`
- `./scripts/desktop/desktop-go.sh test ./internal/workbench/ -run 'Large|Markdown|Preview|Outline' -count=1`
- `./scripts/desktop/perf/editor-bench.sh run --count 6`：改动前后对比写在 PR 说明里。

## 适用范围

- `desktop/internal/editor/rope/stream.go`
- `desktop/internal/documentio/stream.go`、`write.go`
- `desktop/internal/workbench/large_documents.go`、`documents.go`、`document_observation.go`
- `desktop/internal/workbench/markdown_window.go`、`markdown_preview.go`、`markdown_web.go`
- `desktop/internal/webpreview/assets/markdown.js`
- `desktop/internal/editorview/wrap_index.go`、`wrap.go`、`view.go`
- `desktop/internal/editor/syntax/highlighter.go`
- `shared/platform-feature-matrix/features/editor-large-documents.json`、`markdown-rendering.json`
