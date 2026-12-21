# Agent 笔记：原生视图的预装与会话授权

状态：已实现

## 先说结论

经宿主固定、验签和整包复核的官方首次预装自动获得原生权限。授权跟随这次安装，重启或停用不撤销，停用时不能加载。移除后重装，即使字节相同也要重新询问，用户仍可选择仅此次或本次应用会话。

## 问题

签名证明谁发布了包，不证明用户仍保留这次预装。仅凭版本清单或可写的来源字段会让普通安装和卸载后的重装绕过确认。只检查库摘要也会忽略被换掉的资源和同包程序。

## 决策

桌面打包默认从 `module/official-plugins.json` 按目标选包，`LITHE_OFFICIAL_PLUGINS` 可指定清单。发行作业可通过 `LITHE_OFFICIAL_PLUGIN_ROOT` 指向独立分发仓库中的签名产物。宿主构建单独提供 `LITHE_PLUGIN_PUBLISHER_KEYS`，即键为发布者密钥标识、值为十六进制 Ed25519 公钥的 JSON 对象。构建工具核对最终解压树、签名和库摘要，将公钥、版本、整包与归档摘要编入客户端。`updateOnly` 只固定经审查的版本，不分发其归档。跨宿主版本保留仍受支持的旧版本固定信息，否则旧版本不再有自动准入资格。

首次预装在用户插件根创建 `.bundled/<ID>` 防复活标志，独立的 `native` 子目录用硬链接绑定签名文件的实际文件身份，名称绑定规范化根及批准收据。停用不删除链接；卸载删除授权但保留标志。手工删除后原链接不再匹配，下次清点清理失效来源。已批准的更新只在当前安装仍匹配、前后两个包均通过宿主固定与验签时转移授权。未固定的新版本不继承。

官方市场先展示当前客户端编入的随包目录，不从已安装列表反推，也不等网络返回。构建时从已验签包取 Core 读取的名称和发布者，浏览时无需解压。远程官方索引与本地目录复用市场现有的按来源聚合：同一标识保留远程版本记录和更新操作，详情另列随包版本。社区和自定义源不能通过同名条目获得这个入口。

用户明确选择随包版本时，只按标识和版本回查当前分发的归档，重新核对归档摘要、签名和完整目录。按用户选择的本地包审查和提交，不下载、不清除防复活标志，也不授予首次预装的原生权限。不能通过删除标志再调用首次预装来恢复，否则一次点击会让插件重新获得免确认权限。

界面只用内存提示安排后台检查。每次加载复核当前启用版本、目录、清单、整包、签名及 Core 审批。命中固定版本而证据不符时，手动授权也不放行。会话授权仅在成功挂载后写入，按根、插件和具体视图隔离，生命周期操作使旧回调失效。投影的 `maxPending` 为零等价于省略时的 64，不改写原始清单。

### 正确做法

- 用构建工具从实际发行包生成固定信息，发布前独立核对公钥。工具窗口与设置区域都走 `ResolveNative`。

### 不要这样做

- 不从插件包、运行时环境、批准记录或应用更新密钥导入信任根；不要用防复活标志作为授权。

## 考虑过的备选方案

仅按签名或版本免确认不能区分重装。将会话授权写入收据则会把临时决定变成持久授权。

## 后果

每次打开都需后台复核整包。文件系统必须支持硬链接，否则不能持久授权。文件身份防止普通复制和重装沿用权限，不防同一系统用户任意改写宿主私有状态。验签不是沙箱，加载器仍须核对库摘要。

## 验证

使用含原生视图契约的本地 Core，运行 `./scripts/desktop/desktop-go.sh test -tags=dev -p 2 -race ./cmd/bundle-plugins ./internal/pluginservice ./internal/pluginview -run '^(TestNative|TestBundl)'`，核对真实合成签名、双入口、禁用恢复、更新、删除与重装。合成包不代表真实发行包已经通过验收。

运行 `./scripts/desktop/desktop-go.sh test -tags dev ./internal/pluginservice ./internal/settingswindow -run '^Test(BundledMarketplace|MarketplaceBundledOfficial)'`，核对离线展示、远程升级与本地恢复并存、签名失败拒绝和重装后显式会话授权。

## 适用范围

- `desktop/internal/settingswindow/marketplace_model.go`
- `desktop/internal/workbench/plugins.go`
- `desktop/cmd/bundle-plugins/main.go`
- `desktop/internal/pluginservice/bundled.go`
- `desktop/internal/pluginservice/native_catalog.go`
- `desktop/internal/pluginservice/native_signature.go`
- `desktop/internal/pluginservice/native_installation.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/plugininstall/installed_tree.go`
- `desktop/internal/pluginview/native.go`
