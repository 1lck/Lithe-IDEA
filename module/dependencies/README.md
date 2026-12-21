# Lithe Dependencies · 0.1.0（macOS arm64 开发原型）

`dev.lithe.dependencies` 是可卸载的 `nativeView` 依赖浏览器。**它消费接口，不实现各语言的包管理。** 面板没有 `network.request`、`workspace.files.read` 或写入权限。它只声明 `ui.contribute`、`backend.launch`、`workspace.metadata`，不依赖任何具体语言插件的安装。没有兼容提供者时显示「未接入依赖提供者」。真实语言插件需要分别接入下面的约定；测试用提供者不随模块分发。

## 语言插件如何接入：API-35 / v1

语言插件在自己的 backend 注册函数并合并以下清单片段。依赖窗口在 `plugin.json.in` 中声明对应的 `calls`，Core 负责路由和生命周期。两方不互持窗口或函数指针，不需要改 Core。这里是本模块提出的 v1 约定，不是 Core 已内置的语言协议。

```json
{
  "requires": { "backend": 0, "pluginFunctions": 0 },
  "pluginFunctions": { "exports": [
    { "id": "dependencies.inventory", "version": 1, "context": "workspace" },
    { "id": "dependencies.update", "version": 1, "context": "workspace" }
  ] }
}
```

### `dependencies.inventory({})`：本地只读枚举

使用 Core 传递的本地工作区上下文，不从参数接收任意路径。语言插件负责清单与锁文件解析、私有依赖策略和脱敏；枚举不应联外。没有适用项目时返回空数组。示例：

```json
{
  "rows": [{"name":"typescript","version":"~5.8.2","locked":"5.8.2","kind":"dev","source":"package.json","ecosystem":"npm","lookup":"opaque-key-1","reason":""}],
  "issue":"", "warnings":[], "limited":false
}
```

`version` 是声明，不是实际安装版本。`locked` 可省略。`source` 为可展示的清单标识，不应含绝对路径。`lookup` 是提供者内唯一、稳定、非敏感的不透明标识（最多 256 字节）；缺失、重复、`reason` 非空或提供者不导出 update v1 时，该行只读。`provider` 身份取自 Core，不信任返回值中的自报 ID。清单按提供者、来源和生态分组。

### `dependencies.update({"lookup":"opaque-key-1","confirmed":true})`：单个依赖的版本和维护者说明

用户点击「检查更新」→核对提供者→「确认查询」。面板重新发现提供者，核对工作区、代际、插件及行内容，再将原始 lookup 仅传给原提供者。提供者仍需校验调用方、权限、确认、当前清单、包身份和版本。插件自己决定如何查询注册表、仓库 Release、迁移指南和变更日志；勿把用户输入的任意地址当成官方来源。`confirmed` 不是权限凭证。

以下是固定的历史响应**示例**，不是实时版本。摘录见 [TypeScript 5.8.3 官方发布页](https://github.com/microsoft/TypeScript/releases/tag/v5.8.3)。

```json
{
  "latest":"5.8.3", "suggested":"5.8.3", "status":"patch", "strategy":"lock",
  "advice":"声明范围允许 5.8.3，可只更新锁文件。",
  "release":{
    "version":"5.8.3", "title":"TypeScript 5.8.3",
    "summary":"Note: this tag was recreated to point at the correct commit. The npm package contained the correct content.",
    "url":"https://github.com/microsoft/TypeScript/releases/tag/v5.8.3"
  }
}
```

- `release.summary`：版本对应的发布原文摘录。`release.recommendation`：**只有维护者明确写出的升级或迁移建议**，没有就省略。本例没有维护者建议。
- `advice`：语言插件自己的判断，可省略，单独标注。没有发布说明时不生成替代文案。`release` 仅在版本精确匹配 `latest` 或 `suggested`，有有效正文或建议，且提供可展示的 HTTPS 来源时显示；不接受凭据、IP、端口、查询、片段及转义路径。校验只针对格式和版本，不为来源真实性背书。内容是单行纯文本，不执行 HTML，不自动打开链接。
- `status` / `strategy`：`patch|minor|major` 搭配 `lock|manifest` 需给 `suggested`，搭配 `review|parent` 则留空。`review|changeRange` 配 `review`；`current|ahead|withinRange` 配 `none`，这些状态均需 `latest`，不指定目标时 `suggested` 为空。`unknown|offline|notFound|stale|unsupported|failed|denied|unavailable` 配 `none` 且两个版本字段为空。版本策略由提供者判断，不是窗口推测。
- 字段上限（UTF-8 字节）：版本、名称、清单 1024；类型、生态 256；发布标题 512；说明、维护者建议、插件建议各 4096；URL 2048。非法说明单独丢弃。单次返回最多 256 KiB，面板检查结果最多 16 KiB。首批最多 8 个提供者、256 行。枚举每个提供者 1.5 秒，更新 6 秒，单次面板操作总计 10 秒。

## 原生界面与生命周期

窗口用 `lithe_native_bind_v2` 调用**同包私有** `dependencies.list` / `dependencies.check`。面板端的 64 位十六进制 lookup 并非语言插件的原始值。选中其他项、刷新或关闭时取消旧请求，不复用迟到结果。停用或卸载语言插件后刷新时重新发现，不把原查询转给其他插件；卸载窗口不要求语言插件同步卸载。宿主负责在插件配置变化后同步路由表。原生库与 IDE 同进程，关闭实例不代表立即卸载库映像。

### 发布阻断项：宿主仍可能把一次取消升级为会话退出

固定宿主上运行 `LITHE_DEPENDENCIES_REPEAT=10 bash tests/host.sh "$LITHE_HOST_DIR"`。测试先停用、恢复独立提供者，然后让其在中继调用中阻塞读取，卸载依赖窗口，检查原会话身份和独立 `fixture.ping` 响应。未修改的宿主可复现提供者会话意外结束（不是整个 IDE 崩溃）。测试保留此断言，没有自动重启来掩盖问题。

诊断：`desktop/internal/pluginbackend/pluginbackend.go` 的 `answerGroup.start` 将子请求的 `context.Canceled` 记为 `g.err`，`Runner.Serve` 退出时其自身上下文仍有效。临时编译对照实验只在子请求的上下文已取消、返回错误也是 `context.Canceled` 时不记录全局错误，10/10 次保持原会话响应。此调整没有写入宿主、Core 或产品包，正式接入前仍需宿主修复并复验，不能把测试结论外推到真实语言服务。

## 构建与验证

使用 Lithe-IDEA `e0944a1a0eae32c4f54b9f50dc47691490fd4ea5`、Core `30d3493d6ec8f66a87a1bace826b479421dcd8c8`、Zig 0.17.1、Go 1.27.4 及宿主所需工具链、Xcode、Git、Python 3、Bash、Make 和 Viva 缓存。测试提供者另需 `golang.org/x/mod v0.44.0` 缓存。在本目录运行：

```sh
export LITHE_HOST_DIR=/path/to/Lithe-IDEA
export LITHE_CORE_RUST_DIR=/path/to/Lithe-core-rust
make check
bash tests/host.sh "$LITHE_HOST_DIR"
```

`make package` 只输出 `dist/package/` 的清单、动态库和消费端后端。`tests/catalog.json` 仅供隔离测试，不注册到默认预装清单。未做正式发布者签名、真实语言插件接入、完整桌面手测或跨平台发布。

`tests/provider/` 是独立的测试进程，保留了早期的解析、版本比较与查询样例，**不编入发布模块**。`tests/host.sh` 用临时签名和 Go overlay 驱动真实 Core、插件服务与无头 Viva，默认用固定版本响应和已核对的官方摘录，不联网。`LITHE_DEPENDENCIES_LIVE=1` 只允许该测试进程查询两个公开样例的版本，不代表已实现官方说明实时抓取。`LITHE_DEPENDENCIES_REPEAT` 可设置重复次数，`LITHE_DEPENDENCIES_THEME=dark` 选择深色。`LITHE_DEPENDENCIES_SCREENSHOT`、`LITHE_DEPENDENCIES_GO_SCREENSHOT`、`LITHE_DEPENDENCIES_EMPTY_SCREENSHOT` 可指定绝对截图路径。独立 Go 语言声明用于发现测试，不代表真实 gopls 的补全验证。
