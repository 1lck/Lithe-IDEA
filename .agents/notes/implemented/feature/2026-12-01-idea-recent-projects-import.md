# Agent 笔记：IntelliJ IDEA 最近项目导入

状态：已实现

## 先说结论

用户可以从欢迎页侧栏的导入按钮或设置齿轮菜单，把本机 IntelliJ IDEA 最近打开的项目一键并入 Lithe 的最近项目列表。IDEA 配置格式的解析按 2026-12-01 用户明确批准，作为 `develop-lithe` “工具专属格式归插件”规则的任务例外内置在 Go 客户端 `desktop/internal/idearecentimport/`，与内置快捷键导入同例；这个例外不扩大到其他功能。合并、去重和较新时间保留全部复用 Core 的 `workspace.recentProjects.reduce`（`importEntries` 动作），Go 侧不另写一份合并规则。

## 问题

从 IDEA 迁移的用户希望欢迎页直接列出他们常用的项目，而不是逐个手动打开。IDEA 把最近项目存在各版本配置目录的 `options/recentProjects.xml`：路径用 `$USER_HOME$` 等宏，时间是 Unix 毫秒，同一台机器可能装过多个 Ultimate/Community 版本。直接复制整个配置目录会带入凭据和插件状态；把死路径和无法识别的宏路径导入进来只会给欢迎页添乱；在 Go 里重写合并规则则会和 Core 的容量、去重语义漂移。

## 决策

- 发现与读取只在 `desktop/internal/idearecentimport/`：扫描平台的 JetBrains 配置根（macOS `~/Library/Application Support/JetBrains` 和旧版 `~/Library/Preferences`，Windows `%APPDATA%\JetBrains`，Linux `~/.config/JetBrains`）下 `IntelliJIdea*` 与 `IdeaIC*` 目录，只读 `options/recentProjects.xml`。来源文件全程不写、不移、不删。
- 读取有界：每文件最多 1 MiB、元素嵌套最多 16 层、每个配置根最多检查 64 个候选目录、最多保留 8 个来源（按版本新→旧）、每来源最多 128 条可导入条目；合并后总裁剪到 512 条，低于 Core 单次请求 1024 条的上限。拒绝 DTD/实体声明、命名空间、重复属性；符号链接、FIFO 等非普通文件拒绝读取（Unix 用非阻塞打开，防止被替换成 FIFO 时挂起）。
- 路径只展开 `$USER_HOME$`；其他宏（自定义 `path.macros.xml`、`$APPLICATION_HOME_DIR$`）不猜测，条目跳过并计数。时间优先 `activationTimestamp`，回退 `projectOpenTimestamp`；两者都不可用则跳过。目录已不存在的条目跳过，不给欢迎页添死行。
- 弹窗列出每个来源的产品名、版本和可导入数量，跳过条目单独汇总；确认后经 `changeRecent(core.ImportRecentEntries(...))` 走既有的文件锁、保存和跨窗口发布链路。Core 对已列出的路径保留较新时间，只把真正新增的路径计入 `Added`，成功通知用这个数量。
- 入口两处：欢迎页侧栏设置按钮旁的下载图标按钮（`icons.Download`，悬停提示写出动作和后果）与齿轮菜单“从旧版 Lithe 导入设置…”旁的菜单项，共用同一个弹窗和读取流程。读取在后台执行，失败经 `operationFailed` 记录并提示原因；未找到来源只提示，不弹窗。

正确示例：IDEA 2026.2 和 Community 2025.1 都记录过 `/Users/x/Code/demo`，分别激活于 3000 和 1000，导入只产生一条时间为 3000 的记录；Lithe 已列出该路径且时间为 5000 时保留 5000。不要这样做：在 Go 里按路径自己合并两个来源再覆盖 Core 的结果，或把 `$CUSTOM_MACRO$/project` 猜成某个目录导入。

## 考虑过的备选方案

- 按默认规则做成插件：需要先在 Core 新增通用“最近项目导入提供者”API、四语 SDK、契约文档，再建插件仓库；对一次性迁移成本过高。用户明确批准内置 Go 例外，与 2026-11-14 内置快捷键导入同例；该例外只覆盖本功能。
- 把 XML 解析放进 Rust Core：工具专属格式知识不得改写为 Rust 后进 Core，违反逻辑归属表，不采用。
- 导入全部条目（含死路径和未知宏路径）：欢迎页已有缺失标记，但迁移场景下大量死行需要用户手动清理，体验差；改为读取时按目录存在性过滤并公开跳过数量。
- 用 `ImportRecent`（paths 动作）统一盖当前时间：会丢掉 IDEA 的真实打开顺序，且把旧项目排到最前；`importEntries` 带原始时间并入才是正确语义。

## 后果

用户无需插件即可完成迁移，两个平台共用同一份 Go 发现与解析代码；来源只读，不影响 IDEA 继续使用，也不写发行包，不改变签名和 Sparkle 增量更新基线。代价：IDEA 格式兼容维护随 IDE 本体发布；未知宏和自定义 `idea.config.path` 不自动发现（后者可后续用手动选择目录扩展）；最近列表仍受 Core 默认容量（20 条未置顶）约束，超出部分按时间淘汰，与旧版 Lithe 导入行为一致。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/idearecentimport -count=1`：真实格式解析、宏展开与跳过、时间回退、DTD/实体/命名空间/深度拒绝、非普通文件拒绝、发现与来源上限、合并裁剪、取消。
- `scripts/desktop/desktop-go.sh test ./internal/workbench -run TestIdeaRecentImport -count=1`：弹窗列出来源、确认合并并保存、取消不写、较新时间保留、未找到/读取失败提示、欢迎页按钮与齿轮菜单双入口。
- `LITHE_VISUAL_OUTPUT_DIR=<目录> scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/workbench -run TestVisualIdeaRecentImport -count=1`：明暗主题、中英文的欢迎页按钮、弹窗与齿轮菜单截图。
- `node scripts/i18n/generate-i18n.mjs --check`、`node scripts/i18n/verify-app-language-localization.mjs`、`./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh`、`./scripts/agent-notes/verify-agent-notes.sh`。
- macOS/Windows 原生窗口与真实 IDEA 配置的验收待完成，功能矩阵保持 `pending`。

## 适用范围

- `desktop/internal/idearecentimport/`
- `desktop/internal/workbench/idea_recent_import.go`
- `desktop/internal/workbench/idea_recent_import_view.go`
- `desktop/internal/workbench/idea_recent_import_test.go`
- `desktop/internal/workbench/idea_recent_import_visual_test.go`
- `shared/i18n/features/idea-recent-import.json`
- `shared/platform-feature-matrix/features/settings-idea-recent-import.json`