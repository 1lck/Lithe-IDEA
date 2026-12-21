# Agent 笔记：原生视图“始终允许此插件”

状态：已实现

## 先说结论

原生视图（插件在 Lithe 进程内用动态库绘制的工具窗口或设置区域）每次打开都弹授权框，用户无法让一个信得过的插件不再被拦。授权框现在多了“始终允许”：按插件 ID 记住，覆盖这个插件的全部原生视图，重启和更新后仍有效，卸载时撤销。它只免去询问，每次加载仍完整校验安装包、审批记录和库文件摘要。

## 问题

已有的“仅本次运行”和“本次会话信任”都在退出 Lithe 后失效，后者还只覆盖单个视图。经常使用的原生插件每次启动、每个视图都要重新点一次，用户无法表达“这个插件我信任”。

## 决策

- 授权方式新增 `NativeAlways`。宿主把插件 ID 写进偏好目录下的 `plugin-native-trust.json`，由 `plugintrust.NativeTrust` 读写。这是“同意”，不是“完整性证明”。
- `resolveNative` 在所有方式下先读这份信任，命中后照样执行 `inspect`、`resolveApproved` 和 `checkNativeReceipt`。包内容或摘要变了照样拒绝，返回 `ErrPackageRead`。
- 只有视图挂载成功后才写文件。`NativeAdmission.Persist` 在工作线程执行，写入失败经视图的 `Failed` 进统一日志。`Remember` 仍只改内存、在 UI 线程执行。
- `NativeCandidate` 在 UI 线程只读进程内缓存。缓存还没被工作线程加载时返回“可能可信”，让工作线程去确认；不可信的插件仍回到授权框。
- 卸载走 `Uninstall` 的清理回调撤销信任，重装需要重新授权，与授权框中“重装后也需重新授权”的说法一致。
- 说明文字放在按钮的提示里，不加长脚注；按钮文案已缩短，保证中英文在 540 宽的弹窗里放得下。

### 正确做法

- 新增原生视图入口时，复用 `ResolveNative` 和 `NativeAdmission`，让 `Persist` 只在挂载成功后运行。
- 需要撤销入口时，调用 `NativeTrust.Revoke`，不要直接删文件，否则进程内缓存与文件不一致。

### 不要这样做

- 不要让始终允许跳过包或摘要校验。信任的是“这个插件可以运行原生代码”，不是“磁盘上现在的字节”。
- 不要在 UI 线程读写信任文件或在授权前写入信任。挂载失败的库不应被记成可信。

## 考虑过的备选方案

### 按插件版本加库摘要记住

更保守：库一变就再问。但插件更新时如果原生程序变了，安装审查本来就会列出新程序并要求确认，自动更新也只在程序完全相同时进行，再问一次只是重复拦截，正是用户要去掉的。

### 把信任写进 `plugin-approvals.json` 的版本记录

审批记录按版本存放、更新时会被替换，难以表达跨版本的信任，而且会让安装审查和运行时同意混在一起。

## 后果

- 收益：信任的插件不再被拦，其他插件的授权流程不变。
- 代价：进程首次显示原生视图时多一次工作线程往返；手动删掉插件目录（不经卸载）不会撤销信任。目前只能通过卸载撤销，没有单独的撤销界面。
- 需要重新评估：增加插件详情页撤销入口，或原生视图开始支持旁路加载（不经安装审查）时。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/plugintrust -run NativeTrust`：信任跨重启保留、撤销后消失、读不了的文件不被当作答案。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginservice -run TestNativeAlwaysTrustCoversPluginUntilUninstall`：覆盖其他视图、包内容改变仍拒绝、卸载后撤销。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginview -run TestNativeAlwaysButtonPersistsAfterMounting`：按钮请求 `NativeAlways`，挂载后才写入且只写一次。
- 在 `desktop/` 目录运行 `LITHE_VISUAL_OUTPUT_DIR=<目录> ../scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/pluginview -run TestVisualNativeConsent`，检查四个按钮在中英文下都没有超出弹窗。

## 适用范围

- `desktop/internal/plugintrust/native_trust.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/pluginservice/lifecycle.go`
- `desktop/internal/pluginview/native.go`
- `desktop/internal/pluginview/native_dialog.go`
- `shared/i18n/features/native-plugin-views.json`
