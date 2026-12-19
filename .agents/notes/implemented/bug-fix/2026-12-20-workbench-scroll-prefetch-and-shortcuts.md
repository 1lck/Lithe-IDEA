# Agent 笔记：Git 日志快滚时提前读取，工作台绘制不复制快捷键目录

状态：已实现

## 先说结论

滚动时要区分两种停顿：画面已算完但下一页还没到，或本帧在做与滚动无关的工作。Git 日志根据列表实际移动速度提前读取下一页。工作台在插件命令变化时更新快捷键目录，不再为查询按钮提示或注册窗口按键而重复复制整张表。

## 问题

列表剩余 240 像素时才请求下一页，在每秒 7200 像素的速度下只剩约 33 毫秒。读取历史后还要等提交图布局完成，期间即使每帧绘制都不超时，列表也可能停在旧页底部。只看执行一次滚动的耗时，发现不了这样的停顿。

编辑器的视图基准不包含工具栏。窗口声明按钮时还会把快捷键加到提示里，此前查一个命令也会分配并复制所有内置和插件命令。

## 决策

### 正确做法

- 由 Git 日志视图采样同一批提交行的实际纵向偏移。取连续两次向下移动中较慢的速度，预留约 180 毫秒，距离限制在 240 至 1440 像素。停顿满 50 毫秒、换图、显式跳转或逆向滚动后重新取样。静止重绘本身不扩大预读范围。
- 仍按当前行数计算列表末端，由原有加载路径负责去重、等待提交图、失败暂停和游标管理。速度只属于这个视图。
- 排序后的快捷键列表和按命令 ID 查找的索引作为同一份只读快照发布。绘制时用 `Find` 或迭代 `Actions`。需要独立切片的调用方仍用 `All`。
- 标题栏和两侧工具按钮只复用静态名称。切换语言或换掉按钮目录后重取名称；拖动位置、选中、悬停、图标和状态栏读数仍在本帧声明。不要跨帧保存 Viva 的 `ui.Box`。
- 每个窗口按当前语言、插件目录版本及完整的自定义绑定复用提示和按键注册列表。另一条命令也可能占用原来的默认键，因此不能只看当前命令。只保存修饰键、键名和命令 ID，终端焦点、调试状态、Vim 拦截仍在每帧判断。一个命令只留最近的按钮文案，提示最多 64 项，满时清空；超过 512 个窗口绑定就按原顺序遍历，不丢弃命令。超大自定义方案不做快照。

### 不要这样做

不要用滚轮请求的距离代替实际位移，触底时两者不同。不要在遍历时持有跨窗口的锁，也不要缓存最终按键提示而忽略语言、绑定或插件更新。

## 考虑过的备选方案

固定加大预取距离实现简单，但慢速阅读或停在短列表时也会提前读取。用最后一次位移估算容易把一次跳转当成持续快滚。快捷键查找改成加锁顺序扫描可以避免复制，但每次查询的比较次数仍随插件数增加。

## 后果

快速浏览会更早开始有限的后台读取，用户中途停下可能多读一页。后台超过预留时间仍可能触底；这不是对帧率的保证。快捷键索引占用与当前命令数成正比的空间，旧快照在遍历结束后可释放。

## 验证

运行 `./scripts/desktop/desktop-go.sh test -tags dev ./internal/shortcuts ./internal/workbench -run '^Test(FindDoesNotAllocateDuringPaint|FindTracksPluginCatalogReplacement|ActionsKeepsOneSnapshotPerPass|LogViewport.*|LogPagingWaitsForTheCurrentProjection|LogFooterClickWinsOverAutomaticPaging)$'`。验证快速下滚提前触发、慢滚保留原有距离、重绘不重复取页、更新插件不改变正在进行的遍历，查找命中和未命中都不分配。

运行 `LITHE_DESKTOP_CORE_PROFILE=release ./scripts/desktop/desktop-go.sh test ./internal/workbench -run '^Test(ChromeButtonLabelReuse|ChromeTooltipSteadyPaint|ShortcutHint.*|ShortcutWindowKeys.*)$' -bench '^BenchmarkChrome(EditorScroll|Tooltips)$' -benchmem`。提示基准测三个按钮；滚动基准保留完整工作台，每步都检查实际滚动偏移。二者不要混为一谈。

手动比较长历史时，滚到相同的最终位置，另计有向下输入但视口停在旧页末端且读取或布局仍在进行的次数。无头测试不测屏幕实际呈现时间。

## 适用范围

- `desktop/internal/workbench/gitlog_view.go`
- `desktop/internal/workbench/gitlog_page.go`
- `desktop/internal/workbench/gitlog_prefetch_test.go`
- `desktop/internal/workbench/root.go`
- `desktop/internal/workbench/catalog.go`
- `desktop/internal/workbench/chrome_view.go`
- `desktop/internal/workbench/shortcut_hints.go`
- `desktop/internal/workbench/shortcut_hints_test.go`
- `desktop/internal/workbench/shortcut_invalidation_test.go`
- `desktop/internal/shortcuts/shortcuts.go`
- `desktop/internal/shortcuts/catalog_lookup_test.go`
