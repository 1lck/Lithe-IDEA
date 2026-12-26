# Agent 笔记：原生视图的预装与会话授权

状态：已实现

## 先说结论

经宿主固定、验签和整包复核的官方首次预装自动获得原生权限。授权跟随这次安装，重启或停用不撤销，停用时不能加载。移除后重装，即使字节相同也要重新询问，用户仍可选择仅此次或本次应用会话。主程序升级后，仍由宿主管理的随包模块在启动时自动换成新客户端带的版本。

## 问题

签名证明谁发布了包，不证明用户仍保留这次预装。仅凭版本清单或可写的来源字段会让普通安装和卸载后的重装绕过确认。只检查库摘要也会忽略被换掉的资源和同包程序。

## 决策

桌面打包默认从 `module/official-plugins.json` 按目标选包，`LITHE_OFFICIAL_PLUGINS` 可指定清单。发行作业可通过 `LITHE_OFFICIAL_PLUGIN_ROOT` 指向独立分发仓库中的签名产物。宿主构建单独提供 `LITHE_PLUGIN_PUBLISHER_KEYS`，即键为发布者密钥标识、值为十六进制 Ed25519 公钥的 JSON 对象。构建工具核对最终解压树、签名和库摘要，将公钥、版本、整包与归档摘要编入客户端。`updateOnly` 只固定经审查的版本，不分发其归档。跨宿主版本保留仍受支持的旧版本固定信息，否则旧版本不再有自动准入资格。随包模块不依赖这一点，见下文的随包升级。

随包归档与固定信息一起用 `go:embed` 编入程序本体（`bundled_embed.go`），程序旁边不放任何插件文件。启动时归档摘要与已安装的相同就直接跳过，不解压、不替换。发版时锁文件里没变的插件沿用同一份已签名归档，字节完全相同，增量补丁因此不会再带一遍。

首次预装在用户插件根创建 `.bundled/<ID>` 防复活标志，独立的 `native` 子目录用硬链接绑定签名文件的实际文件身份，名称绑定规范化根及批准收据。停用不删除链接；卸载删除授权但保留标志。手工删除后原链接不再匹配，下次清点清理失效来源。已批准的更新只在当前安装的证明仍有效、内容与收据一致，且新包通过宿主固定与验签时转移授权。旧包不需要仍在当前固定列表里：它在安装时已由当时的宿主验证，而新宿主可能换了密钥或不再列出旧版本。未固定的新版本不继承。

随包升级在启动清点时进行。当前安装由宿主管理（证明有效、内容未改）时，客户端带的版本更新，或者版本相同但归档不同，就换成客户端带的包。只比较版本号不够，因为重新构建的模块常常保留版本号，但内容和签名密钥都变了。停用的模块也会升级，并保持停用。用户卸载过的、手动安装的和版本更高的安装都不动；内容被改过的安装会报告错误，不覆盖。新包完整验证后才会移动旧包，发布失败时放回旧包。

替换前在 `native` 子目录写入 `upgrading` 标记，新证明写好后随旧证明一起清除。进程在替换中途被结束时，下次启动看到标记就继续替换，不会把暂时缺失的包当成用户手工删除。卸载和手动安装都会清除整个 `native` 子目录，因此标记不会让卸载失效。

官方市场先展示当前客户端编入的随包目录，不从已安装列表反推，也不等网络返回。构建时从已验签包取 Core 读取的名称和发布者，浏览时无需解压。远程官方索引与本地目录复用市场现有的按来源聚合：同一标识保留远程版本记录和更新操作，详情另列随包版本。社区和自定义源不能通过同名条目获得这个入口。

用户明确选择随包版本时，只按标识和版本回查当前分发的归档，重新核对归档摘要、签名和完整目录。按用户选择的本地包审查和提交，不下载、不清除防复活标志，也不授予首次预装的原生权限。不能通过删除标志再调用首次预装来恢复，否则一次点击会让插件重新获得免确认权限。

界面只用内存提示安排后台检查。每次加载复核当前启用版本、目录、清单、整包、签名及 Core 审批。命中固定版本而证据不符时，手动授权也不放行。会话授权仅在成功挂载后写入，按根、插件和具体视图隔离，生命周期操作使旧回调失效。投影的 `maxPending` 为零等价于省略时的 64，不改写原始清单。

### 正确做法

- 用构建工具从实际发行包生成固定信息，发布前独立核对公钥。工具窗口与设置区域都走 `ResolveNative`。

### 不要这样做

- 不从插件包、运行时环境、批准记录或应用更新密钥导入信任根；不要用防复活标志作为授权。

## 考虑过的备选方案

归档放在程序旁边的 `lithe-plugins/` 目录是最初的做法。macOS 和 Linux 的应用内更新、从 DMG 拖拽安装、Linux 的 `install.sh` 都只替换程序本体，用户更新后会缺少预装插件；内置终端引擎移除后，这意味着没有终端。执行替换的是用户手里旧版本的更新器，新版本无法改变它，所以归档必须在程序里面。启动时从分卷 Release 补下载也不采用：断网时没有终端，也不能离线恢复。

“任何已有版本都不替换”是最初的做法。主程序升级后，旧模块的版本和密钥不再受新客户端固定，或者界面库的二进制接口已经变化，模块会停在打不开的状态，用户只能手动卸载重装。

仅按签名或版本免确认不能区分重装。将会话授权写入收据则会把临时决定变成持久授权。

## 后果

程序本体每个平台增加约 5–9 MB。跳过版本或无法使用补丁而改下完整包时，没变的插件会随完整包一起下载，但不会重新安装。

每次打开都需后台复核整包。文件系统必须支持硬链接，否则不能持久授权。文件身份防止普通复制和重装沿用权限，不防同一系统用户任意改写宿主私有状态。验签不是沙箱，加载器仍须核对库摘要。

## 验证

使用含原生视图契约的本地 Core，运行 `./scripts/desktop/desktop-go.sh test -tags=dev -p 2 -race ./cmd/bundle-plugins ./internal/pluginservice ./internal/pluginview -run '^(TestNative|TestBundl)'`，核对真实合成签名、双入口、禁用恢复、更新、删除与重装，以及随包升级的换密钥、同版本重建、停用、手动安装、内容改动、归档损坏和中断恢复。合成包不代表真实发行包已经通过验收。

运行 `./scripts/desktop/desktop-go.sh test -tags dev ./internal/pluginservice ./internal/settingswindow -run '^Test(BundledMarketplace|MarketplaceBundledOfficial)'`，核对离线展示、远程升级与本地恢复并存、签名失败拒绝和重装后显式会话授权。

## 适用范围

- `desktop/internal/settingswindow/marketplace_model.go`
- `desktop/internal/workbench/plugins.go`
- `desktop/cmd/bundle-plugins/main.go`
- `desktop/internal/pluginservice/bundled.go`
- `desktop/internal/pluginservice/bundled_embed.go`
- `desktop/internal/pluginservice/bundled_upgrade.go`
- `desktop/internal/pluginservice/native_catalog.go`
- `desktop/internal/pluginservice/native_signature.go`
- `desktop/internal/pluginservice/native_installation.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/plugininstall/installed_tree.go`
- `desktop/internal/pluginview/native.go`
