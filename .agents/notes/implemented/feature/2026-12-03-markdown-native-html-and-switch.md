# Agent 笔记：Markdown 原生渲染支持常见 HTML 标签，并可在设置中切换

状态：已实现

## 先说结论

Markdown 预览有两条路径：网页渲染（Core 的 `markdown.render` 输出的净化 HTML，在 WebView 中显示）和原生渲染（Viva 的 Markdown 组件）。
本次做两件事：

1. 设置页“通用”新增“Markdown 预览”开关，默认仍用网页渲染；开启后 Markdown 文件直接用原生渲染。
2. 原生渲染支持一批常见 HTML 标签。Viva 的 Markdown 解析器只读 Markdown，标签会原样显示；现在由 `desktop/internal/markdownhtml` 把块和行内标签转换为 Viva 能绘制的块与样式。

## 问题

- 网页渲染依赖 WebView，每个 Markdown 标签页都要一个网页，较重；Linux 上没有网页引擎，原生渲染又看不到 README 里的 HTML。
- 用户希望大部分内容走原生，只有原生画不出来的才交给网页。但原生解析器不会因为遇到 HTML 而报错，只会把标签当文字显示，所以“渲染失败再回退”的触发条件永远不成立。因此先做一个由用户决定的开关，回退规则留到问题出现后再定。

## 决策

- **开关放在设置页的“通用”中，存入 settings.json（`markdownNativePreview`，缺省为 false，即网页渲染）。** 缺省值保持现有行为，不改变已有用户的体验。开关只影响 Markdown 文件；HTML、SVG 等预览不变。
- **切换即时生效。** 保存后让界面重绘；`markdownWebPage` 会关闭已打开的网页并让标签页改用原生绘制。
- **不改 Viva。** Viva 的 `markdown.Document` 导出了 `Append*` 构造函数和 `Blocks`（含 `Start`、`End`）。Lithe 先让 Viva 解析源码得到块及其字节范围，再生成一份新的 Document，并把每个块的 `Start`、`End` 原样拷回。这样标题大纲和源码行同步不受影响。
- **标签集合按用户列表定：** p、br、h1–h6、strong/b、em/i、s/del、u、code/kbd、a（只接受 http、https、mailto）、img、ul/ol（含 start）、li、blockquote、table 及其子元素、pre、hr；div、center、section 等只包裹内容；其余未知标签保留源码文字，不静默丢弃。
- **行内标签与 Viva 的 Markdown 行内结果合并。** 标签可以跨 Viva 的 span 开闭；`<b>**x**</b>` 中的 Markdown 仍按 Viva 规则加粗。
- **HTML 块中的 Markdown 文字用 Viva 再解析一次**，这样 `<p>**粗体**</p>` 也能显示粗体。

- **分栏默认按源码位置联动。** 同步开关作用于当前标签。关闭后，只在用户明确选择标题时同时移动两侧。网页目录用 `jumped` 区分标题选择和一般的 `scrolled`，目录仍在网页内绘制。重新开启联动时以源码的当前位置为准。
- **原生行号取自块起点。** 只画视口内的行号，折行和一块原文生成的多段布局共用一个行号。切窗时加上文件起始行，跨窗围栏用原始开栏行。图片重排前保留旧布局中的源码位置。

## 考虑过的备选方案

- **原生渲染失败再回退网页。** 未采用。解析器不报错，失败条件无法检测；静态判断是否“可原生”需要白名单，留到用户给出具体问题后再做。
- **在 Viva 中增加 HTML 解析。** 未采用。Viva 是独立的 fork，改动需要先在 fork 合入、再向上游提 PR，周期长；Viva 的块与样式模型已足够承载这些标签。
- **用 Core 的 HTML 输出做原生渲染。** 未采用。Core 输出的 HTML 没有源码行号，会破坏滚动同步和标题大纲。

## 已知缺口（原生绘制受 Viva 样式模型限制）

- `<u>` 没有下划线，只显示文字。Viva 的 `Style` 没有下划线位。
- `<sub>`、`<sup>`、`<mark>`、`align` 对齐、`<details>` 折叠 均按文字显示，没有对应样式或交互。
- 数学公式、Mermaid、内联 SVG、PlantUML 仍需网页渲染。

## 后果

- 原生路径能显示 README 中最常见的徽章、居中标题、表格和列表。
- 开关的状态保存在 settings.json，不属于 Core 的编辑器偏好，不影响其他平台。
- 未来若要扩展标签，只需改 `markdownhtml` 和本笔记的标签列表，不动 Viva。

## 验证

- 用 `TestMarkdownSplitScrollSwitch` 检查原生和模拟网页消息的分栏切换、目录选择和重新联动。用 `TestVisualMarkdownSplitScroll` 检查原生分栏开关和行号画面。真实系统 WebView 的交互仍需在目标系统验收。

- `scripts/desktop/desktop-go.sh test ./internal/markdownhtml/ -count=1`：标签到样式、链接安全规则、未知标签保留源码、表格、列表起始编号、代码块、源码字节范围保持不变。
- `scripts/desktop/desktop-go.sh test ./internal/workbench/ ./internal/settingswindow/ -run 'Markdown|markdown|AutoSave|Autosave|Editor' -count=1`：通过。
- `node scripts/i18n/generate-i18n.mjs --check`、`node scripts/i18n/verify-app-language-localization.mjs`：通过。

## 适用范围

- `desktop/internal/workbench/markdown_window.go`、`desktop/internal/webpreview/assets/markdown.js`

- `desktop/internal/markdownhtml/`（新增）
- `desktop/internal/workbench/markdown_preview.go`、`markdown_web.go`、`app.go`、`settings.go`
- `desktop/internal/settingswindow/markdown_preview_view.go`（新增）、`controller.go`、`window_view.go`
- `shared/i18n/features/markdown-render-mode.json`
- `shared/platform-feature-matrix/features/markdown-rendering.json`
