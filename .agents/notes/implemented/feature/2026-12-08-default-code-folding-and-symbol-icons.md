# Agent 笔记：打开文件时默认折叠，符号按类型显示图标

状态：已实现

## 先说结论

用户可以在编辑器设置里选择打开文件时自动折叠哪些代码：import（默认开）、方法、内部类、方法内的类。Structure 窗口和全局搜索按符号类型显示图标。两者都只用语言服务器协议（LSP）的标准数据，宿主不按语言写特判。

## 问题

打开 Java 文件先看到几十行 import 和展开的方法体，要手动折叠才能看清结构。Structure 窗口只用彩色字母区分类型，全局搜索的符号结果只显示文件图标。

## 决策

### 默认折叠

- 识别规则只写在 Rust Core 的 `editor.folding.defaultCollapsed`，桌面端负责请求数据和执行折叠。
- import 看折叠范围的 `kind`；方法和类看文档符号的 `SymbolKind` 与父子关系。最外层的类不折叠。
- 只在第一次拿到语言服务器或插件的折叠范围时折叠一次。用户手动展开后不会再折回去，已经编辑过的文件也不再折叠。
- 光标和选区所在的行始终可见，页面第一行内容的位置不变。
- 只有开启了方法或类的折叠时，才额外请求一次文档符号；失败或超时就只折叠 import。

不要用文本判断 `import `，不要按扩展名分支，也不要识别 jdtls 给匿名类起的名字。

### 符号图标

`fileicons.ForSymbolKind` 是唯一入口。没有对应图标的类型，Structure 窗口仍显示彩色字母，全局搜索仍显示文件图标。

## 考虑过的备选方案

- **宿主扫描文本。** 不用等语言服务器，但每种语言都要写一份规则。
- **规则写在 Go 里。** 改动少，但规则与平台无关，放进 Core 才能用共享样例覆盖。
- **让插件返回自定义折叠类型。** 最准确，但每个插件都要改，标准数据已经够用。
- **项目树也按类型显示图标。** 树里的文件大多没打开，拿不到符号，需要新的插件扩展点，没有做。

## 后果

- 没有语言服务器的文件不会自动折叠。
- 语言服务器启动慢时，折叠会来得晚。
- LSP 没有“注解”类型，注解可能显示成接口图标。
- 用户手动折叠的状态不保存。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/workbench/... ./internal/editorview/... -run Fold`
- 识别规则的样例在 Core 仓库的 `rust/fixtures/editor/`。

## 适用范围

- `desktop/internal/workbench/folding.go`
- `desktop/internal/workbench/folding_defaults.go`
- `desktop/internal/editorview/fold.go`
- `desktop/internal/settingswindow/editor_folding_view.go`
- `desktop/internal/workbench/outline_view.go`
- `desktop/internal/fileicons/`
