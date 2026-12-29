# Agent 笔记：Markdown 格式栏和斜杠菜单共用源码编辑器

状态：已实现

## 先说结论

两个格式栏分别开关，共用同一个选区和一组格式动作。斜杠菜单只在实际显示时接管按键。只有点击候选，或用方向键选中再确认，才替换查询词。

## 问题

空行开头的斜杠也可以是绝对路径的第一个字符。输入法上屏也会产生文本插入事件。后台返回结果时，光标可能已经移走，但文档修订号仍然相同。

## 决策

- 工作台在原输入处理器执行前记录组合态。组字期间让输入法处理按键。粘贴和撤销不会打开菜单。
- Core 按源码片段和前文判断可用动作。编辑器的高亮器在远距离跳转后会推测状态。工作台优先复用同一修订的预览切点和围栏信息。超出读取预算时保留普通输入。
- 按钮让焦点留在源码编辑器。浮栏只放在可见选区的上方或下方。分栏只在源码一侧显示工具栏。
- 两个格式栏都提供加粗、斜体、删除线、行内代码和链接。只有选中整段行内代码或其完整内容时，才可取消行内代码格式。
- 斜杠菜单按标题、内容块和列表分组。分隔线使用 `***`，避免把上一段变成标题。右侧空间不足时，插入预览移到左侧。两侧都放不下时只显示菜单。高度不足时列表可以滚动，方向键会让当前行保持可见。
- 首项和鼠标悬停项只用于预览。用 Viva 的 `HoverCrossed()` 区分指针移动和布局变化，避免弹窗展开或列表滚动时，静止的鼠标抢走键盘选项。示例不写入文档。
- 窗口缩小或光标移出可见区时，文档和候选项可能都没变。用菜单的绘制结果决定是否接管键盘。菜单隐藏时清除选中项，恢复窗口后要重新选择。没有匹配项时，Esc 留给编辑器。
- 提交前核对文档、视图、修订号和选区两端。过期结果直接丢弃。用一次行编辑完成替换和选区恢复。已有链接只移动选区。当前文档拒绝编辑范围时记录失败并提示用户，日志不含源码。

## 考虑过的备选方案

拦截斜杠并在弹窗中维护查询文本，会改变路径输入、组字和撤销。直接向预览页面写入样式，会让保存内容依赖预览方式。

## 后果

关闭菜单和按 Esc 都会保留已输入的字符。确认插入后撤销一次，会恢复确认前的查询。多光标或无法确认前文时不提供自动编辑。

## 验证

用本地配套 Core 或已包含 `markdown.editPlan` 的修订运行以下命令。第一条覆盖窗口缩放、无匹配项和无效范围。第二条检查中英文、浅色和深色界面。第三条测量选区变化、菜单筛选和整帧绘制。

```bash
./scripts/desktop/desktop-go.sh test -tags dev ./internal/core ./internal/settingswindow ./internal/workbench -run 'TestMarkdown(EditPlan|Bars|Formatting|Slash|InvalidPlan)' -count=1
LITHE_VISUAL_OUTPUT_DIR="$PWD/.artifacts/markdown-editing" ./scripts/desktop/desktop-go.sh test -tags dev,vivahead,lithevisual ./internal/workbench -run '^TestVisualMarkdownEditing$' -count=1
LITHE_DESKTOP_CORE_PROFILE=release ./scripts/desktop/desktop-go.sh test -run '^$' -bench '^BenchmarkMarkdownEditing$' -benchmem -count 6 -benchtime 200ms ./internal/workbench
```

## 适用范围

- `desktop/internal/workbench/markdown_edit.go`、`desktop/internal/workbench/markdown_edit_view.go`
- `desktop/internal/editorview/lineedit.go`、`desktop/internal/editorview/semantics.go`
- `desktop/internal/settingswindow/markdown_preview_view.go`
