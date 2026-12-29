# Agent 笔记：Windows 网页地址映射必须保留根相对资源

状态：已实现

## 先说结论

Windows 插件页面能打开但没有 `window.lithe`，可能是框架转换网页地址时丢了桥接脚本的目录。Viva 已修复这次根因，宿主通过固定 fork 的提交接入。以后修改自定义网页地址的表示时，必须同时验证根相对资源和不同页面源的隔离；插件继续使用 `/` 包路径。

## 问题

Viva 提交 `a301317b` 把自定义 URL 的 authority（主机身份）放在虚拟 HTTPS 地址的首个路径段。例如入口 `test-app://dev.test.plugin/ui/index.html` 会转换成 `https://test-app.viva-app.invalid/dev.test.plugin/ui/index.html`。

浏览器解析 `/.lithe-host/bridge.js` 时会从源的根目录开始。资源回调仍把第一段当作插件身份删掉，最终请求成了 `bridge.js`，宿主桥接因此无法加载。不同插件身份也被转换到同一个浏览器源。

## 决策

修复放在 Viva Windows 的 WebView2 适配器：把主机身份可逆编码到独立 HTTPS 主机名，保留全部路径。资源回调只解码一次；导航策略和加载回调给应用还原后的自定义地址。同步、响应对象和异步资源服务使用同一套路径规则。

修复见 [上游 #510](https://github.com/vivaui/viva/pull/510) 和已合入的 [fork #80](https://github.com/Lithe-IDEA/Lithe-viva/pull/80)。宿主固定 fork `main` 的 `68d1a34e4abe1d03c7f1a55431e21fd5fd594c6e`，只包含原生产基线上的五文件修复，没有同步额外上游功能。完整分层约束由[插件网页架构 Note](../architecture/2026-10-18-plugin-web-content-in-host-windows.md)持有，这里只记录本次回归条件。

正确做法：入口位于 `ui/nested/index.html` 时，分别测试 `/.lithe-host/bridge.js`、`./main.js` 和 `../shared/style.css`，确认三者仍属于同一页面源且资源目录准确。不要通过给每个插件硬编码额外路径前缀，或把 URL 中的 `/` 替换成 Windows 的反斜杠来补偿框架缺陷。

## 考虑过的备选方案

- 在 SDK 或 Core 添加平台转换依赖：已有契约和原生文件适配器已处理包路径，本次错误是浏览器地址的表示，新增转换会重复职责。
- 在宿主注入脚本时拼接插件身份：只能掩盖桥接失败，相对资源和浏览器源隔离仍然错误。
- 直接升级到最新上游：会带入无关功能，并跳过生产 fork 的独有补丁；本次只合入同一个修复。

## 后果

根相对资源和插件间浏览器源恢复正确，公共 API、SDK 和插件清单无需改动。旧虚拟源的浏览器存储不迁移；状态仍应通过宿主桥接保存。超长身份受浏览器主机名长度约束。

资源加载通过不能代替完整网页策略验收。后续 [fork #81](https://github.com/Lithe-IDEA/Lithe-viva/pull/81) 将 Windows 宿主回复改为 WebView2 原生消息。严格 CSP 的原生验收由 [#2529](https://github.com/1lck/Lithe-IDEA/issues/2529) 跟踪。

## 验证

- Viva `internal/platform/windows/web_scheme_test.go` 与 `web_scheme_windows_test.go`：根相对资源和源隔离回归在旧映射失败，修复后 40 个条目及 `-race` 通过。
- 原生 WebView2 探针：根、子目录、嵌套入口，样式、中文和空格脚本、查询参数、三种响应模式、回调还原与独立源。
- 生产固定 Core 与共享 web-panel 契约夹具：根桥接、状态与函数往返、关闭重开恢复。正式固定 Viva `68d1a34e4abe` 后，完整工作台 `DesktopOptions/Run` 探针在 1.50 秒内通过样式、脚本、状态与隐藏重开，未使用本地依赖替换；该探针不包含函数调用。同一正式依赖的完整客户端编译通过。
- `scripts/desktop/desktop-go.sh test -race -count=1 -p=1 -parallel=1 -tags=vivahead,lithevisual` 在正式固定版本上的受影响 pluginservice/workbench 用例通过 16 个条目，未发现竞态；视觉父测试 9.06 秒，8 张明暗主题、中英文加载与无引擎错误截图已逐张检查。无头截图不证明原生网页外观。
- Viva fork 主 CI 通过；本机全量仍有 19 个失败条目及 DPI 超时，均有未修改基线复现记录。pluginweb 包的符号链接夹具缺少 Windows 权限，目标断言未执行。手动输入、遮挡、macOS 原生与完整 CSP 验收未完成。
- `./scripts/agent-notes/verify-agent-notes.sh` 与 `./scripts/platform-feature-matrix/verify-platform-feature-matrix.sh` 校验记录格式和证据路径。

## 适用范围

- `desktop/go.mod`、`desktop/go.sum`
- `desktop/internal/pluginweb/`、`desktop/internal/pluginpkg/`
- `shared/platform-feature-matrix/features/plugin-web-tool-windows.json`
- Viva Windows 自定义网页 scheme 的 URL 映射与资源回调
