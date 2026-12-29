# Agent 笔记：行历史追溯改写但尚未提交的代码行

状态：已实现

## 先说结论

把已提交的 `int timeout = 30;` 改成 `31` 后，在这一行查看行历史，会列出改写前那一行的提交，并标明追溯的是修改前的代码。哪一行对应哪一行由 Rust Core 判断，只在把握很大时才对应，拿不准就说明原因并列出被替换的原代码。开发者调整界面时不要自行按行号补齐没有对应上的行。

## 问题

以前 Core 把差异里被替换的整块都当作无法对应，界面随后又显示“这些行没有提交历史”。用户只改了一个字符，也会以为原行从未提交过。

## 决策

- 对应规则放在 Core 的 `lithe-diff`（`match_rewritten_lines`），与并排差异使用的 `pair_lines` 分开。并排差异必须给每一行找位置，配错只影响观感；历史配错会把别人的提交算到这一行，所以宁可不配。
- 两行必须互为最佳匹配，并明显领先于其他候选。重复行、拆分和合并得到的行一律返回 `ambiguous`，相差太大返回 `dissimilar`。
- 被替换的旧行都已找到去向时，多出来的行才算新增（`new`）。
- 结果显示在代码行下方的浮层，不占编辑器的空间，每次提交一行，点击后才展开。未提交的改动单独置顶。
- 浮层的右边框可以拖动。拖过之后用用户选的宽度，存进全局布局记忆，所有项目和重启后共用；窗口变窄时只临时收窄，不改用户选的值。拖拽与分支弹窗共用 `popover_resize.go`。
- 没有拖过时，浮层与编辑器正文同宽，正文比浮层的最小宽度还窄时（例如 Markdown 分栏）允许盖住旁边的预览。放不下的长行从改动前不远处开始显示，开头用 `…` 代替，否则行尾的改动根本看不到。
- 提交周围的上下文在展开时才读取，查询本身不为每个提交多启动一次 Git。

例如旧行 `connect(host, port);` 被拆成两行时，正确做法是两行都标为无法确定，并显示旧行；不要把第一行当作旧行的后继。

## 考虑过的备选方案

### 直接复用 `pair_lines`

少一套规则，但它对单行替换总会配对，超过规模上限时还会按位置配对，两种情况都会给出错误的历史。

### 按行号对应

实现最简单，但在上方插入一行就会错位，并混入相邻行的提交。

### 在编辑器右侧放面板

能同时显示更多上下文，但长期占用编辑器宽度，用户试看后认为不值得。

## 后果

- 改动过半的单行不会被追溯，用户需要查看列出的原代码或文件历史。
- 浮层显示的是查询那一刻的内容，继续编辑会关闭它，需要重新查询。

## 验证

- Core：`cargo test -p lithe-diff rewritten` 与 `cargo test -p lithe-core --lib git_line_history`。
- 桌面端：`./scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run 'LineHistory|UnmappedLines'`。

## 适用范围

- `desktop/internal/workbench/gitlinehistory.go`
- `desktop/internal/workbench/gitlinehistory_view.go`
- `desktop/internal/workbench/popover_resize.go`
- `desktop/internal/workbench/root.go`
