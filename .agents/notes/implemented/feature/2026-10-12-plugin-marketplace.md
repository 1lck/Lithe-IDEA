# Agent 笔记：插件市场与插件仓库源

状态：已实现

## 先说结论

插件市场列出“插件仓库源”（一个 JSON 索引）中的插件，默认源是官方索引，另外可以添加第三方源（HTTPS 索引地址，或 GitHub 仓库地址自动指向根目录的索引文件）。索引格式、校验与信任判断只在 Rust Core 中计算，桌面端只负责下载、展示与确认。官方插件各自按自己的标签发布，不跟随 Lithe 版本发版。社区源另有一份机器人自动收录、没人审核过的列表，其中的插件会标“未审核”，安装前单独提醒，也不自动更新。

## 问题

插件下载入口若写死在宿主里，每个新插件都要改宿主代码；插件跟着 Lithe 版本发布，插件没改也要重新发版，插件改了又要等宿主发版。第三方开发者也无法分发插件，用户无法判断插件包的作者和它会运行什么程序。

## 决策

- **索引按“插件 → 版本 → 各平台下载包”组织。** 每个下载包写明平台、下载地址与 SHA-256。Core 负责格式检查、命名空间检查、平台匹配和插件 API 版本判断；不合法的条目被单独忽略，不会让整个源失效。
- **下载地址限定为插件自己仓库的 GitHub Release `.zip` 资产。** 这样“来源仓库”一栏不能伪造。
- **语言。** 索引的 `description` 使用英文作为默认文本，`localizedDescriptions` 按语言标签提供翻译；界面按 Lithe 设置的语言选择，找不到时显示默认文本。
- **官方源只接受签名包，第三方源只接受不签名的包。** 第三方源不能声明 `dev.lithe.*` 命名空间；官方已知插件的签名要求由宿主固定，包不能自行降级。
- **首次安装前必须确认。** 市场包的流程是：下载，与索引的 SHA-256 比对（不匹配则不解压），检查声明与包内容，Core 审查，用户确认，安装。确认时展示全部权限与程序，不能只展示差异。
- **同批准范围的市场更新在后台静默进行。** 从市场列表、详情或已安装页触发更新时，如果来源、权限和完整程序声明与已安装版本的批准记录一致，就直接在后台下载、校验并安装，不弹出下载确认、审查或进度窗口，也不阻塞切换到其他设置页；新增权限或程序声明变化时才暂停并展示审查窗口等待授权，失败时显示原因并允许重试。
- **市场图标使用索引声明的 SVG。** 列表与详情按原色显示，复用桌面端已有的 Viva SVG 编译器，不为市场增加第二套渲染器。无资源、加载中、下载或编译失败时使用原有缩写头像，失败在后台边界记录一次。只为可见条目读取，同一地址共用结果；“已安装”标签用同一份索引条目的 `icon` 画列表行和详情头部，与市场标签共用同一份内存缓存，索引没有该条目的本地包保留缩写头像。离开插件页或关闭设置窗口时释放页面任务、失败记录和目录图标表。SVG 原始字节另存在 `<os.UserCacheDir()>/Lithe/PluginIcons/`（以图标地址的 SHA-256 命名，24 小时内直接使用，下载失败才回退过期副本，最多 512 项和 16 MiB，原子写入，只保存通过大小与编译校验的字节），重启后不必重新下载，不写发行包。市场编译器不支持的图像仍降级。
- **重开“已安装”时先画上次的图标，不复用旧目录。** 磁盘缓存只能省下载，不能省等待索引和重新编译。设置控制器只保留最近显示过的最多 32 份已安装图标，重用期限为一小时，满时淘汰最久未显示的一项。默认社区索引还没返回时，只用同一社区源、插件标识、安装来源和版本的图标；其他来源须先匹配图标地址。新索引确认后按当前声明或随包图标显示，换图或撤图不沿用旧图。不要用预览地址发请求，更不能从旧目录推断更新或安装动作。
- **图标来源不改契约。** 已安装页只使用索引里该插件的图标声明，不新增清单字段，也不让 Core 读取包内图标；这样不需要新的能力版本，也不会让离线本地包凭空获得网络读取。包内声明图标（清单字段）需要 Core 契约变更，另行设计。
- **随包插件的介绍随客户端内嵌。** 模块在登记清单的 `listing` 指向一份介绍文件（简介、Markdown 介绍、标签、许可证、主页及译文），打包时校验并写入随包索引，断网和未安装时也能显示。介绍不进插件包，改文案不用升版；也不进插件清单和市场索引契约。市场详情直接显示它，“已安装”的概览在当前索引没有该插件时使用它。不填来源仓库，因为更新日志会读取该仓库的 Release，随包插件在主仓库没有自己的 Release。
- **资源上限。** 下载时边收边计数，超过 512 MiB 立即中止；索引超过 5 MiB 也会被拒绝。ZIP 解压前检查中央目录声明的展开大小与文件数，解压过程中也要实测，因为压缩包可以谎报大小。
- **下载不限总时长，断开后续传。** 下载连续一分钟没有收到数据时以超时结束（`ErrArchiveStalled`，界面显示“操作超时”），整体不限时长，审查窗口可以随时取消；只有解包与检查（`Installer.Prepare`）保留 5 分钟上限。下载断开或被取消时，设置窗口的 `ArchiveSession` 保留已收到的字节，同一归档（下载地址和 SHA-256 都相同）的下次下载用 `Range` 只请求剩下的部分。服务器不支持或回答的范围不对时从头下载；续上的归档与索引摘要不符时拒绝并删掉保留的字节，下一次从头下载。会话在磁盘上最多留一份文件：上次校验通过的归档，或被切断的传输；下载别的归档或关闭设置窗口时删掉。
- **安装记录保存来源与内容摘要。** 市场来源与磁盘来源分别记录，内容摘要绑定本次批准的字节，不证明发布者身份。同 ID 的本地插件不会因为市场出现同名条目而被市场接管。
- **未审核列表与审核过的索引分开。** 仓库打上 GitHub 主题 `lithe-idea` 后，Lithe Store 的机器人会把它收进另一个文件 `lithe-plugin-unreviewed.json`，没有人看过代码。审核过的 `lithe-plugin-index.json` 不受影响。Core 把两份合成一个列表并标出未审核的插件，规则是：索引里出现过的 ID 归索引；未审核插件的 ID 必须是 `io.github.<仓库所有者>.<名称>`；列表损坏时只丢掉这份列表。
- **未审核插件要让用户看得出、点得慎重。** 它们在列表、详情和已安装页标“未审核”，下载和审查两步都有提醒，排在审核过的插件后面（搜索时按相关度排），不参与推荐，也不自动更新。批准记录里保存的来源是未审核列表自己的地址，所以插件以后通过审核、移进索引时，下一次更新会重新请用户批准；反过来，被移出索引的插件也不会以未审核的身份自动更新。
- **只有预置的社区源会读取未审核列表。** 它与索引同时请求，不增加等待；读不到时记日志，审核过的插件照常显示。用户自己添加的源不会被多请求一次。CNB 镜像只存这份列表，不存未审核插件的安装包和图标，它们始终从 GitHub 下载。
- **社区源预置但信任相同。** 预置的社区源与用户手动添加的第三方源信任相同：插件标为“社区”，安装前必须确认；用户删除后不会被自动加回。

## 考虑过的备选方案

- **官方插件随 Lithe 发版。** 未采用。插件与宿主已经解耦，绑定在一起会让无关改动触发重新发布。
- **社区插件也由 Lithe 签名。** 未采用。需要审核流程与签名基础设施，成本过高；现阶段使用固定 SHA-256、安装确认和内容摘要复查。
- **允许任意 HTTPS 下载地址。** 未采用。来源仓库无法与下载物对应。
- **为市场再引入一套完整 SVG/位图渲染依赖。** 未采用。本次只接通现有 SVG 能力，保持安装包和运行时依赖不变；复杂 SVG 与 PNG 需要以后在 Viva 统一支持。
- **随包插件运行时读取包内或线上 README。** 未采用。README 面向开发者；未安装时没有包可读，断网时线上内容也读不到。
- **把自动收录的插件直接写进索引，用一个字段区分。** 未采用。旧版客户端不认识这个字段，会把没人看过的插件当成审核过的显示；机器人也会因此拥有改写审核结果的权限。
- **客户端直接按主题搜索 GitHub。** 未采用。未登录时搜索接口很快会被限流，而且没有地方校验安装包、记录 SHA-256 或屏蔽恶意插件。
- **把索引校验写在界面层。** 未采用。不同平台需要同样的规则，应只在 Core 写一次。

## 后果

- 新插件只要进入某个索引，宿主不需要改代码。
- 索引是社区维护的数据，它的收录与版本追踪规则写在 Lithe Store 的仓库中，主仓库只保存源地址。
- 当前 Viva 桌面端可以读取并展示经 Core 校验的市场列表与详情；设置窗口的安装流程（`desktop/internal/workbench/plugins.go`）经 `ArchiveSession` 调用下载器，再交给 `plugininstall` 解包、审查和安装，安装后的启用与卸载见 [Viva 确认安装即启用插件](../bug-fix/2026-11-13-viva-plugin-install-enables-and-uninstall-cleans-state.md)。
- 磁盘包可以离线安装，但没有仓库更新来源，替换时需要用户重新选择包并确认。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/core ./internal/marketplace ./internal/settingswindow -count=1`：覆盖市场索引、来源与详情。
- `scripts/desktop/desktop-go.sh test -race ./internal/marketplace -count=3`：覆盖下载校验、超限、重定向、取消后的清理、断开后续传、服务器不支持范围时从头下载、保留的字节有误时拒绝、无数据超时与不限总时长。
- `scripts/desktop/desktop-go.sh test ./internal/workbench -run TestMarketplaceDownloadIsNotBoundedByThePreparationTime -count=1`：下载请求不带解包的时间上限。
- `scripts/desktop/desktop-go.sh test ./internal/pluginicons ./internal/marketplace ./internal/settingswindow -run "Test(CompileSVG|FetchIcon|MarketplaceSVG)" -count=1`：覆盖 SVG 原色、降级、共享读取、失败缓存、限额与离页取消。带 `vivahead lithevisual` 标签的 `TestVisualMarketplaceSVG` 生成中英文和明暗主题的加载前后截图；它是离线合成条目，不代表真实市场或原生窗口验收。
- `scripts/desktop/desktop-go.sh test -race ./internal/marketplace ./internal/settingswindow -run "Test(ReadIcon|IconCache|Installed)" -count=1`：覆盖已安装标签使用索引图标且行与头部共用一次读取、两个标签共用缓存、离开插件页释放页面任务、切回或重开时首帧复用已绘制图标、索引改换和撤下图标，以及磁盘缓存的命中、过期刷新、离线回退、取消、拒绝不落盘、损坏丢弃、容量淘汰和遗留临时文件。带 `vivahead lithevisual` 标签的 `TestVisualInstalledPluginIcons` 生成已安装标签的中英文、明暗主题截图，同样是离线合成数据，不代表原生窗口验收。
- `scripts/desktop/desktop-go.sh test -tags dev ./cmd/bundle-plugins ./internal/pluginservice ./internal/settingswindow -run "Test(BundlePluginsStage|BundledCatalog|MarketplaceDetailIntroduces|InstalledOverviewIntroduces)" -count=1`：覆盖介绍的打包校验、随包列表，以及两个标签页的中英文显示和切换。带 `vivahead lithevisual` 标签的 `TestVisualBundledListing` 生成截图，使用合成数据。
- `scripts/desktop/desktop-go.sh test -tags dev ./internal/core ./internal/marketplace ./internal/settingswindow ./internal/workbench -run "Unreviewed|CommunityFetch|AllSources|AutoUpdateCandidates" -count=1`：覆盖未审核列表的合并、来源记录、读取失败、排序、提醒和不自动更新。带 `vivahead lithevisual` 标签的 `TestVisualUnreviewedPlugin` 生成截图，使用合成数据。
- `scripts/desktop/verify/verify-runtime-bundle-immutability.sh`：检查资源路径不写入发行目录。
- 索引与来源的共享夹具（`TestMarketplaceIndexFixture`、`TestMarketplaceValidatesCommunityStore`）位于 `desktop/internal/core/marketplace_test.go`。

## 适用范围

- `desktop/cmd/bundle-plugins/main.go`
- `desktop/internal/core/marketplace.go`
- `desktop/internal/marketplace/archive_session.go`
- `desktop/internal/marketplace/download.go`
- `desktop/internal/marketplace/service.go`
- `desktop/internal/marketplace/icon.go`
- `desktop/internal/marketplace/icon_cache.go`
- `desktop/internal/pluginservice/bundled.go`
- `desktop/internal/settingswindow/marketplace_icons.go`
- `desktop/internal/settingswindow/marketplace_view.go`
- `desktop/internal/settingswindow/installed_view.go`
- `desktop/internal/settingswindow/plugin_install.go`
- `desktop/internal/workbench/plugin_auto_update.go`
- `desktop/internal/workbench/plugins.go`
- `shared/platform-feature-matrix/features/plugin-marketplace.json`
- 索引契约的权威来源：[Lithe-core-rust `shared/plugins/contract/v1/`](https://github.com/Lithe-IDEA/Lithe-core-rust/tree/main/shared/plugins/contract/v1)
