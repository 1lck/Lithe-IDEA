# Agent 笔记：Viva 列表行名字重复导致窗口打不开

状态：已实现

## 先说结论

Viva 要求同一个容器里的兄弟元素在一次绘制里名字（`c.Key`、`c.KeyInt` 给出的身份）各不相同，重复时在所有构建里 panic，窗口直接关掉或打不开。行名字只能取自同一段代码保证唯一的值；数据来自插件、调试适配器、多个仓库或目标的合并结果时，用 `desktop/internal/rowkey` 的 `Keys.Next` 生成名字。一组数据的子行放进以该组命名的容器，同一个容器里的两段循环各自包一层容器。会出现重复数据的列表都要有“同一条数据出现两次”的回归测试。

## 问题

2026-12-03 设置窗口打不开：侧栏为空，页面停在“正在读取工具链…”，通知显示“无法打开设置窗口：darwin: failed to create initial text texture”。日志里先有 `app.runtime.panic_interrupted`，原因是 `ui: two siblings have the key "trustedWorkspaces …" in one paint`：可信位置页把同一个远程路径在两个连接目标下各列一行，两行用了同一个路径作名字。

这条报错和用户看到的文字对不上，原因有三层：

1. Viva 的 `base/page.go` 发现同一父容器里两个兄弟元素名字相同时直接 panic，dev 和 release 构建都会。（名字给了不能命名的文字、图标等叶子元素，只在 dev 构建报错；重复的 `Part` 名字不检查。）
2. macOS 平台层在 AppKit 回调里恢复 panic、报告故障并关闭视图。
3. `OpenWindow` 随后只看到原生视图没建成，报出“failed to create initial text texture”，真正的原因只留在日志里。

`Key`、`KeyInt` 和 `Part` 只给“下一个元素”定名字，不建立新的作用域；只有容器的 `Children` 才开启新作用域。所以名字是否冲突，要看同一个父容器里所有兄弟的名字，而不是只看当前这段循环。

扫描全部约 390 处 `Key`/`KeyInt` 后，除可信位置页外还有六处同类崩溃，和四处“名字被分隔线拿走”的问题：

| 位置 | 重复从哪来 |
| --- | --- |
| 拉取请求详情（`github_checks_view.go`） | 检查项、评审文件、文件下的评审线程都在同一列里从 `KeyInt(0)` 编号；线程用 `i*1000+j` 拼编号，第一个文件的第一条线程和第一个检查项同名。只要拉取请求有评审线程就崩溃。 |
| 推送对话框（`gitpush_workspace_view.go`） | `c.Key(repo.ID)` 只给仓库那一行命名，各仓库的提交仍在同一个容器里以提交哈希命名；同一个仓库的两个工作树待推送同一个提交时重名。 |
| 构建选项的关联目录（`build_linked_roots.go`） | 原写法 `c.Key(entry.systemID).Key(entry.root)` 想用两个字段命名，但第二个 `Key` 覆盖了第一个，行实际只以目录命名；同一个目录关联给两个构建系统时重名。 |
| 构建选项的忽略规则（`build_options.go`） | 同样连写两个 `Key`，分组实际只以构建系统 ID 命名；两个插件给同一个构建系统声明规则时重名。 |
| 目录标记的类型列表（`directory_marks_view.go`） | 自定义类型和多个插件声明的类型合在一起，以类型 ID 命名；Core 只检查单个插件内部是否唯一，不检查插件之间。 |
| 断点对话框的异常过滤器（`debug_sections_view.go`） | 以调试适配器上报的过滤器 ID 命名；协议没有要求适配器不重复上报。 |

另外，远程详情的最近文件夹与主机格、远程连接步骤、构建设置首页目录，都先调用 `c.Key(...)` 再声明不带名字的分隔线。名字给了分隔线，行本身没有名字。这不会崩溃，但行的悬停、焦点等状态会随着位置而不是数据走。

同类问题此前至少出现过两次，都是逐处修补：[#2574](https://github.com/1lck/Lithe-IDEA/issues/2574) 启动两个服务后 Run 面板因端口行重名闪退；[#2577](https://github.com/1lck/Lithe-IDEA/issues/2577) AI 资源库同名条目导致界面崩溃，修复 [#2578](https://github.com/1lck/Lithe-IDEA/pull/2578) 在 `aiwindow` 里加了私有的 `rowKeys`。这次把它提升为共享包，所有窗口共用一种做法，并把判定规则写进 Skill。可信位置页自身的修复不在本次改动中。

## 决策

### 名字从哪里来

- 名字只取同一段代码能保证唯一的值：map 的键、刚去重过的 ID、枚举常量、`ui.List`/`ui.Tree` 的行（每行自带作用域）。
- 数据不由这段代码保证唯一时，用 `rowkey.Keys`：在列表外声明 `var keys rowkey.Keys`，每行用 `c.Key(keys.Next(base))`。第一次出现的值保持原名，重复的依次得到 `base + "\x00" + n`。只要列表内容不变，每次重绘得到的名字相同，行状态不会乱跳。典型来源：多个插件的声明合并、调试适配器或语言服务器上报的列表、多个仓库或连接目标的并集、用户可编辑的列表、远程接口返回的数据。
- 一行的身份由两个字段共同决定时（例如插件 ID 加构建系统 ID），拼成一个名字 `c.Key(a + "\x00" + b)`。`\x00` 不会出现在 ID 和路径里，所以拼接后不会和别的组合撞上。不要连写 `c.Key(a).Key(b)`、`c.Key(a).Part(b)`：后一次调用覆盖前一次，名字只剩最后一个。
- 不要用列表下标代替数据名字。下标永远唯一，但增删或排序后，悬停、焦点、展开等状态会留在原来的位置，落到别的行上。

### 名字的作用域

- 一组数据的子行（某个仓库下的提交、某个文件下的评审线程），放进以该组命名的容器：`ui.Column(c.Key(group.ID)).Children(...)`。只写 `c.Key(group.ID)` 给组的标题行命名，子行仍和其他组的子行在同一个作用域里。
- 同一个父容器里有两段或更多循环都用 `KeyInt(i)` 编号时，每段循环包进 `ui.Column(c.Part("名字"))`。不要用 `i*1000+j` 这类算术拼编号，它们迟早会撞。
- 分隔线等不带名字的元素先声明，再调用 `c.Key(...)` 给行命名。顺序反过来，名字会被分隔线拿走。

### 正确做法

```go
ui.Column(c).Children(func() {
	var keys rowkey.Keys
	for _, item := range mergedFromPlugins {
		row := ui.ButtonBase(c.Key(keys.Next(item.ID)), item.Label)
		// …
	}
})

ui.Column(c.Part("checks")).Children(func() {
	for i, check := range checks {
		ui.Row(c.KeyInt(i)) // 只和其他检查项比较
	}
})
```

### 不要这样做

```go
for _, item := range mergedFromPlugins {
	ui.ButtonBase(c.Key(item.ID), item.Label) // 两个插件声明同一个 ID 时窗口崩溃
}

for _, repo := range repos {
	a.drawRepository(c.Key(repo.ID), repo) // 只给仓库行命名，各仓库的提交仍在同一作用域
}

ui.Row(c.Key(entry.systemID).Key(entry.root)) // 第二个 Key 覆盖第一个，名字只剩 entry.root

k := c.KeyInt(i)
if i > 0 {
	ui.Row(c).Height(1) // 分隔线拿走了名字，下面的行没有名字
}
ui.Row(k)
```

## 考虑过的备选方案

### 一律用下标命名

下标永远唯一，改起来最省事。没有采用，因为行的悬停、焦点、展开、输入状态绑在名字上；用下标后，列表增删或排序时这些状态会落到别的行。#2578 选择数据名字也是这个原因。

### 在 Core 里给每种数据去重

Core 已经在单个插件内部检查很多声明是否唯一，在源头去重看上去最彻底。没有采用，因为跨插件合并、调试适配器上报、多个仓库的并集都在宿主拼起来，Core 看不到合并后的列表；而且“同一条数据出现两次”有时本来就合理，例如同一个提交在两个工作树仓库里待推送，两行都应该显示。

### 让 Viva 在 release 构建里遇到重名时不崩溃

在框架里兜底能覆盖所有遗漏，也能让 `OpenWindow` 报出真正原因。本次没有做：这会改变 Viva 的语义，需要在 fork 修复并向上游提 PR，固定版本的升级也由用户决定。即使以后兜底，dev 构建仍应尽早报错，应用层仍要给出正确的名字，所以本次规则不受影响。

### 只靠静态检查

在 `viva vet` 里加检查，能发现“同一容器里两段循环都用 `KeyInt`”“名字被下一个元素覆盖”这类写法问题。但它判断不了运行时数据会不会重复，仍然需要 `rowkey` 和重复数据测试。静态检查作为后续提案，由用户决定是否在 fork 中实现以及是否接入检查脚本。

## 后果

- 收益：插件、适配器、多仓库等外部数据出现重复时，列表照常显示每一行，不再让整个窗口打不开；各窗口用同一个 `rowkey` 包，不再各写一份。
- 代价：重复的行名字带序号后缀，列表中间插入一个重复项时，它后面同值的行会换名字，状态可能跟着移动一格。这只影响本来就重复的数据。
- 重新评估：Viva 改为 release 构建不 panic，或 `viva vet` 能检查名字重复后，回来更新本 Note 的检查手段；名字规则本身不变。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev ./internal/rowkey/ ./internal/aiwindow/ ./internal/settingswindow/ ./internal/workbench/`
- 每个修复点都有回归测试，在修复前的代码上全部失败，修复后通过：`TestPullRequestDetailShowsChecksFilesAndThreadsTogether`、`TestPushCommitsDialogListsTheSameCommitUnderTwoRepositories`、`TestBuildOptionsListTheSameFolderLinkedForTwoBuildSystems`、`TestBuildOptionsShowTheRulesOfTwoPluginsForOneBuildSystem`、`TestDirectoryMarksListTypesThatShareAnID`、`TestDebugBreakpointsDialogListsAFilterTheAdapterRepeats`。
- `TestVisualRowsOfRepeatedData`（`vivahead && lithevisual`）截取拉取请求详情和推送对话框在重复数据下的样子，用来确认新增的容器没有改变间距。

## 适用范围

- `desktop/internal/rowkey/`
- `desktop/internal/aiwindow/`
- `desktop/internal/workbench/github_checks_view.go`
- `desktop/internal/workbench/gitpush_workspace_view.go`
- `desktop/internal/workbench/build_linked_roots.go`
- `desktop/internal/workbench/build_options.go`
- `desktop/internal/workbench/debug_sections_view.go`
- `desktop/internal/workbench/remote_detail_view.go`
- `desktop/internal/workbench/remote_steps.go`
- `desktop/internal/settingswindow/directory_marks_view.go`
- `desktop/internal/settingswindow/build_directory_view.go`
