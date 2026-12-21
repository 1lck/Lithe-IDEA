# Agent 笔记：原生视图“始终允许此插件包”

状态：已实现

## 先说结论

原生视图（插件在 Lithe 进程内用动态库绘制的工具窗口或设置区域）每次打开都弹授权框，用户无法让一个信得过的插件不再被拦。授权框现在多了“始终允许”：它把同意绑定到**当前这个安装包的摘要**，覆盖该插件在此包下的全部原生视图，重启后仍有效。插件更新或代码变化会让摘要改变，授权框重新出现；卸载时撤销，插件详情页的权限标签也提供“撤销”入口。它只免去询问，每次加载仍完整校验安装包、审批记录和库文件摘要。官方插件走发布时打包的信任表（插件 ID + 版本 + SHA256），命中即静默放行，不经过这个授权框。

## 问题

已有的“仅本次运行”和“本次会话信任”都在退出 Lithe 后失效，后者还只覆盖单个视图。经常使用的原生插件每次启动、每个视图都要重新点一次，用户无法表达“这个包我信任”。同时，跨版本的持久信任又不能把“未来任意版本的代码”都提前放行。

## 决策

- 授权方式新增 `NativeAlways`。宿主把 `插件 ID → 包摘要` 写进偏好目录下的 `plugin-native-trust.json`，由 `plugintrust.NativeTrust` 读写。摘要用 `inspect` 对全部包文件算出的 `pin`（`grant.tree`），与安装收据各自独立。这是“同意”，不是“完整性证明”。
- `resolveNative` 先用 `Present` 判断该插件是否有任何记忆，有才去 `inspect`；拿到包摘要后再用 `Trusted(id, 摘要)` 判定是否放行。摘要对不上（更新或被改动）时记忆仍在但不算可信，授权框照常弹出。
- 命中信任后照样执行 `inspect`、`resolveApproved` 和 `checkNativeReceipt`。包内容或摘要变了照样拒绝，返回 `ErrPackageRead`。
- 只有视图挂载成功后才写文件。`NativeAdmission.Persist` 在工作线程执行 `Trust(id, grant.tree)`，写入失败经视图的 `Failed` 进统一日志。`Remember` 仍只改内存、在 UI 线程执行。
- `NativeCandidate` 在 UI 线程只读进程内缓存，只知道“该插件有没有记忆”（`Known`），不知道摘要。缓存还没被工作线程加载、或插件有记忆时返回“可能可信”，让工作线程去用摘要确认；摘要对不上就回到授权框。
- 卸载走 `Uninstall` 的清理回调调用 `Revoke(id)`，删掉该插件的全部摘要记忆，重装需要重新授权。
- 插件详情页的“权限与程序”标签在用户已授予“始终允许”时显示“原生代码”一栏和“撤销”按钮，点撤销调用 `RevokeNativeTrust`（内部 `NativeTrust.Revoke`），下一次原生视图重新询问。官方发布表信任的插件没有用户授权，因此不显示这一栏。该入口只读 App 的内存快照（`pluginNativeTrust`），不读文件；授权写入后由 `NativeOptions.Persisted` 回调刷新快照。
- 说明文字放在按钮的提示里，不加长脚注；按钮文案已缩短，保证中英文在 540 宽的弹窗里放得下。

### 正确做法

- 新增原生视图入口时，复用 `ResolveNative` 和 `NativeAdmission`，让 `Persist` 只在挂载成功后运行。
- 判定是否可信必须带上包摘要（`Trusted(id, digest)`）；`Present`/`Known` 只能当作“要不要去 inspect”的提示，不能当作放行依据。
- 需要撤销入口时，调用 `NativeTrust.Revoke`，不要直接删文件，否则进程内缓存与文件不一致。

### 不要这样做

- 不要让始终允许跳过包或摘要校验。信任的是“这个包可以运行原生代码”。
- 不要只按插件 ID 放行而不比对摘要。那会把该插件未来任意版本的代码都提前放行。
- 不要在 UI 线程读写信任文件或在授权前写入信任。挂载失败的库不应被记成可信。

## 考虑过的备选方案

### 只按插件 ID 记、跨版本有效（曾一度实现，已被否决）

更省心：信任一次，更新后不再问。但这等于替用户给“未来任意版本的原生代码”签了空白支票；安装审查和自动更新只能保证“程序相同”或“列出新程序”，不等于用户愿意继续信任被改动过的代码。用户要的是“我信任的是现在这个包”，所以改为绑定包摘要。

### 按插件版本加库摘要记住

版本号由插件自己声明，可被重复使用或伪造，不如直接对整包字节算摘要可靠。用 `pin`（全部文件的摘要）既能区分版本，也能发现同版本号下的任何改动。

### 把信任写进 `plugin-approvals.json` 的版本记录

审批记录按版本存放、更新时会被替换，而且会让安装审查和运行时同意混在一起，因此单独存一份 `plugin-native-trust.json`。

## 后果

- 收益：信任的包不再被拦；包一旦更新或被改动，用户会重新看到授权框，信任不会悄悄延续到新代码。
- 代价：进程首次显示原生视图时多一次工作线程往返；每次插件更新都要重新点一次“始终允许”。手动删掉插件目录（不经卸载）不会撤销信任，需要在插件详情页点“撤销”。
- 需要重新评估：原生视图开始支持旁路加载（不经安装审查）时。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/plugintrust -run NativeTrust`：信任跨重启保留、撤销后消失、读不了的文件不被当作答案；`TestNativeTrustBindsToPackageDigest` 证明只有相同摘要才可信、换摘要即失效、重新信任替换旧摘要；`TestNativeTrustAllListsRememberedPlugins` 证明 `All` 列出已记住的插件并在撤销后移除。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginservice -run 'TestNativeAlwaysTrust'`：覆盖其他视图、包内容改变仍拒绝、卸载后撤销（`...CoversPluginUntilUninstall`）；为别的包记的信任不放行当前安装包（`...BoundToInstalledDigest`）。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginview -run TestNativeAlwaysButtonPersistsAfterMounting`：按钮请求 `NativeAlways`，挂载后才写入且只写一次，写入后调用 `Persisted`。
- `./scripts/desktop/desktop-go.sh test ./internal/settingswindow -run TestInstalledPermissionsShowsAndRevokesNativeTrust`：无授权时不显示撤销栏；有授权时显示，点撤销调用回调并移除该栏。
- 在 `desktop/` 目录运行 `LITHE_VISUAL_OUTPUT_DIR=<目录> ../scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/pluginview -run TestVisualNativeConsent`，检查四个按钮在中英文下都没有超出弹窗。

## 适用范围

- `desktop/internal/plugintrust/native_trust.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/pluginservice/lifecycle.go`
- `desktop/internal/pluginview/native.go`
- `desktop/internal/pluginview/native_dialog.go`
- `desktop/internal/settingswindow/installed_view.go`
- `desktop/internal/settingswindow/controller.go`
- `desktop/internal/workbench/plugins.go`
- `desktop/internal/workbench/settings.go`
- `desktop/internal/workbench/plugin_view.go`
- `desktop/internal/workbench/app.go`
- `shared/i18n/features/native-plugin-views.json`
