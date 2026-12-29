# Viva 界面基线与高频易错点

适用于 Viva 跨平台桌面端（`desktop/`）的界面实现、共享控件与交互改动；Viva 通用 API 与写法见 [building-with-viva](../../building-with-viva/SKILL.md)，视觉审美、主题 DIY 与动效分级见 [design-and-motion.md](../../building-with-viva/design-and-motion.md)，通用架构、i18n、设置和连续列表规则见 [Lithe 开发规范](../SKILL.md)。路径均相对于仓库根目录。

---

## 第一部分：Viva 高频易错点（写界面前先过一遍）

以下均为本仓库踩过的真实崩溃与静默回归，改 Viva 代码时逐条规避：

### 1. 身份与命名

用 `desktop/go.mod` 固定的 Viva 版本核对 API。Viva 0.7 的页面函数不接收绘制上下文。`ui.Key`、`ui.KeyInt`、`ui.Part` 各自是独立调用，只给下一个元素命名。先做可见性判断，再紧挨着要命名的元素调用一次。不要在组件内外重复命名。

- 兄弟元素的键必须唯一，重复会让窗口无法绘制。插件合并、LSP/DAP、多个仓库或可编辑列表的数据可能重复，按每次绘制的每个列表重新声明 `rowkey.Keys`。优先用稳定的数据 ID，多个字段组成键时要能区分每个字段。
- 一组子行需要独立作用域。命名组容器，在 `ui.Column().Children(...)` 内声明子行，见[推送窗口](../../../../desktop/internal/workbench/gitpush_workspace_view.go)和[重复键故障](../../../notes/implemented/bug-fix/2026-12-04-viva-duplicate-row-keys.md)。`ui.Part` 用于固定结构，`ui.Key` 用于动态数据。
- `ui.Text`、`ui.Wrap`、`ui.Icon`、`ui.Spacer`、`ui.Divider`、`ui.Effect` 和 `ui.ContextMenu(target, items)` 不消费新名字。`Menu`、`MenuAt`、`ContextMenuAt`、`ModalWith` 和 `PopoverWith` 关闭时直接返回。给这类调用提前命名可能触发开发断言或影响下个元素（包括把身份传给虚拟列表占位 `Slot`），见[设置窗口故障](../../../notes/implemented/bug-fix/2026-11-21-viva-settings-and-window-shutdown.md)与[工作台交互边界](../../../notes/implemented/bug-fix/2026-12-12-workbench-viva-input-lifetimes.md)。
- **`ListState.Key` 与 `TreeState.Key` 必须返回 `[0, 2^31-1]` 的唯一非负标识**：加载页脚等不可选行保留 `0`，真实行从 `1` 编号，禁止用负数表达“不可选”或截断哈希摘要，见 [Viva Fork 维护记录](../../../notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md)。

```go
ui.Part("checks")
ui.Column().Children(func() {
	var keys rowkey.Keys
	for i, item := range items {
		if i > 0 {
			ui.Divider()
		}
		ui.Key(keys.Next(item.ID))
		ui.Row().Children(func() { ui.Text(item.Label) })
	}
})
```

### 2. 事件通道、重绘与输入状态

- **严格区分 `ui.After` 适用范围**。`ui.After` 仅在点击或指针事件通道排队，普通重绘帧会静默丢弃回调：
  - 键盘输入、IME 提交、方向键步进触发的 `TextField`/`TextArea`/`InputNumber` `.Changed()`，必须在分支内直接更新模型并按需请求下一帧，不得包进 `ui.After`，见[故障与复现](../../../notes/implemented/bug-fix/2026-12-07-viva-changed-callbacks-outside-event-pass.md)。
  - 悬停展开的子菜单、弹窗或面板“一出现就要启动”的后台查询（如“打开方式”），在声明当帧直接启动并用状态去重，不得放进 `ui.After`，见[悬停查询故障](../../../notes/implemented/bug-fix/2026-11-18-open-with-lookup-on-hover.md)。
  - 绘制结束后执行的 `ui.After` 不能再读页面画布焦点，必须消费此前捕获的焦点标识（菜单展开时用 `ui.State` 保存），见[工作台交互边界](../../../notes/implemented/bug-fix/2026-12-12-workbench-viva-input-lifetimes.md)。
  - 按钮点击、菜单选择和拖放可继续用 `ui.After` 推迟结构变化。
- [运行配置表单](../../../../desktop/internal/workbench/runconfig_form_view.go)的 `markRunConfigFormEdited` 直接标记修改并调用 `ui.Canvas()` 请求重绘。

```go
ui.Part("value")
if ui.TextField(&variable.value, valueLabel, valueLabel).Disabled(!ready).Changed() {
	a.markRunConfigFormEdited(p, f)
}
```

- **重绘同步模型值时不要覆盖聚焦中的输入框**：调 `field.SetText(...)` 前先检查 `!editing && ui.Canvas().Focused() != fieldID`，否则重绘会把用户刚敲的字洗掉（见 #2910）。
- **保存/提交期间禁用表单输入**：异步保存期间给输入框加 `.Disabled(saving)`，防止并发修改丢失（见 #2967）。
- **`ui.Effect` 声明在输入同步之后**：先处理本帧输入变化，再声明依赖最新请求键的 `ui.Effect`，并把 `requestKey` 带入结果防止过期响应回写（见 #2948）。
- **关闭弹层/查找栏后主动恢复焦点**：关闭按钮销毁时，仅靠模型保留旧目标 ID 不会把键盘焦点拉回原控件（如终端网格），须标记并在目标控件下一帧绘制时请求一次焦点（见[终端查找与焦点恢复](../../../notes/implemented/bug-fix/2026-12-04-terminal-find-shortcut-and-focus.md)）。
- **修饰键多选与空焦点 ID 防护**：Cmd/Ctrl 追加多选时，指针按下带来的焦点先让给点击处理，不得抢先覆写当前选中；匹配 Viva 焦点行时必须检查焦点 ID 非空（复用 `treelist.FocusedRow`），避免新加入行首次绘制前的空 ID 与“焦点清空”误匹配（见[主修饰键追加选择](../../../notes/implemented/bug-fix/2026-11-20-primary-click-selection.md)）。
- **原生自绘/终端画布按有效变化刷新缓存键**：仅在读到实际字节、视觉状态变化或视口改变时，在 UI 线程更新 Viva 画面缓存键并合并多次唤醒；进入提供者推进前先清除待处理标记，避免吞掉推进期间的新唤醒或造成空闲空转（见[原生终端画布刷新](../../../notes/implemented/bug-fix/2026-12-22-native-terminal-canvas-refresh.md)）。

### 3. 布局、滚动与裁切

- **可滚区域用 `ui.Scroll` / `ui.List` / `ui.Tree` 并显式 `.Scrollbars()`**：不要给普通 `ui.Column().MaxHeight(...)` 挂 `.Scrollbars()`，溢出时会触发 Viva scroll/bounds panic（见 #2963）；也不要漏 `.Scrollbars()`（Viva 默认不画滚动条）。
- **不要在虚拟 `ui.List` 内嵌套第二个 `ui.List`**：内外列表会共用行高测量范围导致外层定位错乱；长日志或工具输出改用 `ui/textview`（支持虚拟滚动与字符级拖选复制，见 `.agents/notes/implemented/bug-fix/2026-12-12-agent-tool-output-text-viewport.md`）。
- **窄宽度 `ui.Row` 里的徽标、计数和操作按钮必须加 `.Shrink(0)`**：否则空间不足时会把 pill/徽标压扁裁切，只让可省略的主文本收缩（见 #2968）；行内动态标签/按钮过多时设可见上限并把溢出项收进下拉菜单。
- **工作台浮层压原生 WebView 必须进 `LayerPaneChrome`**：悬停说明、补全和导航等浮层必须放入 `ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, ...})`，单靠写在正文之后仍在 0 层，会被系统原生 WebView 遮挡（见[插件网页浮层与层级](../../../notes/implemented/bug-fix/2026-11-24-web-content-overlays-and-function-failures.md)）。
- **工作台主外壳分隔缝隙不画线**：主外壳 `shellSplitter` 加 `.Opacity(0)` 隐藏 Viva 默认 1pt 分隔线及 3pt 悬停/按住高亮，仅保留间隙尺寸、拖动、光标与键盘路由；工具窗口内部次级分隔条保留分隔线（见[主分隔间隙不绘线](../../../notes/implemented/bug-fix/2026-12-19-workbench-shell-splitter-gap.md)）。
- **热路径不跨帧存 `ui.Box`、不复制大表、字符串保持不可变**：不得跨帧保存 Viva `ui.Box`；按钮快捷键提示与窗口绑定走只读快照和有界缓存（见[滚读预取与快捷键快照](../../../notes/implemented/bug-fix/2026-12-20-workbench-scroll-prefetch-and-shortcuts.md)）；交给画布的字符串不得用 `unsafe` 复用缓冲。

### 4. Page 结构、测试与窗口退出

- **一窗一 Page**。参照[工作台](../../../../desktop/internal/workbench/root.go)使用 `ui.NewPage(ui.PageConfig{View: m.page})` 和 `func (m *model) page()`。面板和弹窗由页面调用，后台工作用 `ui.Effect`，自绘控件用 `ui.Control` 和 `ui.Handlers`。
- **`app.WebHost` 归原生窗口，设置页禁嵌 WebView**：同一原生窗口的多项目标签共用 `windowSessions` 持有的 `app.WebHost` 与就绪态，各项目只留自己的页面状态（见[多项目共享网页宿主](../../../notes/implemented/bug-fix/2026-11-24-project-tabs-web-host-lifetime.md)）；设置窗口严禁嵌入 WebView，插件自定义设置区域走 JSON 节点树与有界矢量画布由 Viva 原生绘制（见[插件视图原生绘制](../../../notes/implemented/architecture/2026-11-12-plugin-authored-settings-content.md)）。
- **UI 回归测试必须跑 `-tags dev`，并过滤屏外命中**：Viva 的无身份叶子命名和严格属性校验只在 `dev` 构建开启；无头命中测试用 `Hit.Offscreen` 过滤 Viva 为屏外控件保留的零宽高键盘停靠点（见[工作台交互边界](../../../notes/implemented/bug-fix/2026-12-12-workbench-viva-input-lifetimes.md)）。
- **窗口循环返回后直接收尾**：退出时直接取消存活项目、释放服务器并写恢复草稿，不要再往已停的 `OnWake` 投递 UI 回调（见[设置属性校验与窗口收尾](../../../notes/implemented/bug-fix/2026-11-21-viva-settings-and-window-shutdown.md)）。

---

## 第二部分：共享控件与视觉交互基线

### 共享所有权与控件映射

已批准的下拉基线是 Git Log 的 Branch/User/Date/Paths 下拉、设置窗口下拉，以及 Project 侧栏的 Project/Dependencies 下拉（顶部项目切换器只是消费者）。业务调用方只提供内容、选择与动作，不另定义背景、边框、圆角、行尺寸或开启动画。修改共享实现前核对对应 IDEA Community 源码并在 Agent Note 记录路径与 revision；决策清单见 `.agents/notes/implemented/simplification/2026-09-30-macos-shared-dropdown-style.md`。

| 用途 | Viva 对应实现与本仓库参考调用处 |
| --- | --- |
| 动作下拉、勾选动作、开关与子菜单 | `ui.Menu`（例：`desktop/internal/workbench/title_run_view.go`，锚点由调用处传入） |
| 产品右键菜单 | `ui.ContextMenu`（例：`desktop/internal/workbench/tabstrip.go`） |
| 可搜索选择器与自定义弹层 | `ui.Combobox`（例：`desktop/internal/settingswindow/fonts_view.go`） |
| 值选择（含设置表单） | `ui.Select`（例：`desktop/internal/settingswindow/window_view.go`） |
| 主题、图标与滚动条 | `desktop/internal/workbench/theme.go`、`desktop/internal/toolicons/`、`desktop/internal/fileicons/`、`desktop/internal/uistyle/uistyle.go` |

### 菜单、输入框、图标、列表与字体规则

- **下拉与锚点**：产品下拉直接打开，不加 spring/弹跳/缩放动画；工具栏下拉锚定触发控件左下角并保留屏幕边缘夹取、键盘导航与外部点击关闭；主工具栏 Project 按内容测量、Branch 用 375pt 基线；弹层打开期间触发行保留正常悬停背景，不改蓝色选中态；“打开方式”为系统集成例外（见 `.agents/notes/implemented/feature/2026-11-03-macos-open-with.md`）。系统对话框、应用菜单、编辑器补全与悬停文档属于独立交互。
- **搜索与输入**：使用 Viva 共享输入控件（`ui.TextField` / `ui.TextArea`），保留 IME 组合输入与聚焦前 I-beam 光标；存在未提交组合文本且绑定值为空时不恢复占位提示；禁用组内的 ⓘ 仍可交互。
- **图标与标题栏**：使用仓库内生成的 IntelliJ Community New UI 图标集（`toolicons/`、`fileicons/`），保持原几何与深浅色着色，不猜测系统符号或叠字模拟粗描边；普通工具窗口标题栏保持 41pt 高度、13pt 粗体纯文本，不伪装成会话标签。
- **树、列表与选择**：使用 `ui.Tree` / `ui.List` 保持虚拟化；选择变化与主点击/激活分开，键盘移动游标不得意外打开文件或跑任务；焦点由平台与活动窗口决定，不传布尔值伪造焦点；区分行选择与复选框/徽标/活动栏状态；验证相邻输入、整窗失活/恢复、键盘边界、右键菜单与深浅色聚焦/非聚焦态。
- **字体与滚动条**：UI 与等宽字体走主题和 `desktop/internal/bundledfont/`，不运行时下载也不写发行包；项目头像徽标用 Mono DemiBold；滚动条几何走 `desktop/internal/uistyle/uistyle.go` 的 `Bars`（Diff 用编辑器角色）。
- **验证范围**：改共享实现前先查全部调用方，跑受影响包 `-tags dev` 测试并覆盖明暗主题；不得靠加豁免过关，组件测试通过不等于整机工作台验收完成。
