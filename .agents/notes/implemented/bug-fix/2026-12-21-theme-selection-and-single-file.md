# Agent 笔记：保留主题选择和显式背景色

状态：已实现

## 先说结论

设置页用用户保存的主题标识判断哪张卡片已选中。渲染时即使已经显示内置回退色，用户也能点击该卡片替换失效的选择。单文件窗口在首次解析前读取静态插件主题，编辑器则按颜色来源决定是否显示壁纸。

## 问题

删除正在使用的主题后，窗口需要一套可绘制的颜色。把临时回退的主题标为已选会让点击失效，重启后应用又要尝试加载已删除的文件。壁纸也会遇到类似问题，主题文件、父主题和用户覆盖都能显式设置编辑器底色，只认当前主题文件会让颜色选择器显示的保存结果与编辑器不同。

单文件窗口没有项目插件服务，仍和项目窗口使用相同的偏好目录。缺少已启用插件的声明时，直接选择的插件主题和继承它的用户主题都会解析失败。

## 决策

- 在设置卡片和悬停预览中使用同一份已保存配置。比如 `custom:gone` 已不存在，浅色窗口可以用默认浅色绘制，默认卡片仍可预览并点击保存。只打开页面或移开指针都不改文件。预览期间单独保留最后一次未预览时的快照。文件已经损坏时，即使连续悬停多张卡片，移开也能恢复损坏前的最后有效配色。
- 工作台尊重当前主题、父主题、全局和指定主题范围内的显式 `editor.background`。默认背景或仅由其他颜色推导的背景继续透出壁纸。重置后重新使用解析结果中的来源。
- 单文件窗口只读取核心服务筛选出的已启用声明。首次读取在主题工作线程中进行，偏好目录监听发现插件启用状态变化或需要重新同步时，单文件窗口在同一工作线程重读静态声明，普通的悬停和绘制不会触发扫描。系统打开的文件标签也会订阅已有项目窗口的主题工作线程。目录事件由任一标签消费时，都从同目录仍存活的单文件订阅中选一个读取声明。项目直接发布的清单会使更早排队或正在执行的读取失效，包括最后一个插件停用后的空清单。清单变化时清除旧快照，防止取消预览后恢复已停用的插件。

## 考虑过的备选方案

直接把回退值写回设置可以消除诊断，但临时损坏的文件修好后会失去原选择。只在选择标识以 `plugin:` 开头时读取插件看似更快，却漏掉继承插件的用户主题。启动完整项目插件服务也能读到主题，但会给打开单文件带来不需要的项目初始化和后端行为。

## 后果

损坏主题的用户可以主动改选，修复文件后也能继续沿用原选择。单文件窗口在首次解析和启停状态变化时增加有时限的清单读取，后续重绘复用快照。预览期间额外保留一份已保存配色的快照。若增加新的显式颜色来源，应同时检查壁纸和重置后的取色。

## 验证

运行 `scripts/desktop/desktop-go.sh test -tags dev -count=1 -timeout=90s -run '^TestTheme(BrokenSelection|EditorBackground|SingleFile|LiveInventory|WatchKeepsLastGood)' ./internal/settingswindow ./internal/workbench ./internal/appearance`。断言回退卡片可以保存，壁纸只显示在允许透底的区域，单文件独立启动、通过系统打开并与项目共享状态、项目标签关闭后都能响应插件开关，停用后的空清单不会被较早的读取覆盖。

## 适用范围

- `desktop/internal/settingswindow/theme_editor.go`
- `desktop/internal/settingswindow/theme_page.go`
- `desktop/internal/workbench/documents.go`
- `desktop/internal/workbench/settings_publication.go`
- `desktop/internal/workbench/theme_publication.go`
- `desktop/internal/appearance/runtime.go`
- `desktop/internal/workbench/editor_preferences_watch.go`
- `desktop/internal/pluginstate/pluginstate.go`
