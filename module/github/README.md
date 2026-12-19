# GitHub 原生工具窗口（官方开发模块）

`module/github` 与桌面同仓，独立构建和测试，不随桌面构建自动安装。`dev.lithe.github` 0.1.0 使用 API 0（`ui`、`nativeUI`、`backend`）。Zig 前端通过 Viva C ABI 和 `lithe_native_bind_v2` 绘制，不使用 WebView。`ui.contribute` 提供右侧工具窗口和命令面板入口，`backend.launch` 启动随包 Zig 后端，`workspace.metadata` 用于识别当前仓库。

**构建产物不能直接用于生产安装。** `dist/package` 和 `dist/dev.lithe.github-0.1.0-macos-arm64.zip` 是签名前的开发产物。清单要求 `publisherPackage`，链接器的 ad hoc 签名不能替代发布者签名。生产分发须完成发布者签名、宿主验证和权限审批。原生库与 IDE 同进程，不是沙箱；请用下述测试验证未签名包，不要绕过宿主校验。

## 支持范围

仅支持 Apple Silicon Mac，编译目标为 macOS 13.0。需要支持 v2 和原生请求取消的宿主。只读浏览 github.com 的开放 PR、开放 Issue、当前用户在仓库的通知和检查结果（默认 HEAD 或指定 PR）。支持分页、本页筛选、详情、取消和刷新重试；不支持提交评审、合并、编辑或标记已读。未提供 Intel Mac、Windows、Linux 包。

真实使用需要宿主 PATH 中有已持久登录 github.com 的 `gh`，包内不含 CLI，不转发 `GH_TOKEN` 或 `GITHUB_TOKEN`。打开 GitHub 后输入 `owner/name`，或留空尝试识别单目录本地工作区。权限、并发上限及调用协议见[后端说明](backend/README.md)。请求没有业务截止时间；取消后不会自动重试，刷新重试当前页或详情。更换目标、返回和销毁视图会取消失效请求，过期回包不能更新视图。

## 从干净检出构建

需要包含 `inputs.lock` 中宿主提交的 Git 历史、Xcode 命令行工具、Go（验证版本 1.27.4，启用 cgo）、Python 3.9+ 和 `jsonschema`、`zip`、`unzip`。`tests/go.mod` 和 `tests/go.sum` 固定 Viva fork `7556a1a6d38f` 和加载依赖。首次构建可能下载 Go 模块。

在桌面仓库根目录执行。第一条命令用桌面工具链准备测试所需的干净 Core 和静态库；只构建插件时可跳过。已有匹配缓存无需重建。

```sh
LITHE_CORE_PIN=1 ./scripts/desktop/desktop-go.sh build
cd module/github
mkdir -p .toolchain
curl -fL https://ziglang.org/download/0.15.2/zig-aarch64-macos-0.15.2.tar.xz -o .toolchain/zig.tar.xz &&
  printf '%s\n' '3cc2bab367e185cdfb27501c4b30b1b0653c28d9f73df8dc91488e66ece5fa6b  .toolchain/zig.tar.xz' | shasum -a 256 -c - &&
  tar xf .toolchain/zig.tar.xz -C .toolchain
make check
```

也可设置 `ZIG` 为该发行版可执行文件的绝对路径。脚本按 `inputs.lock` 校验 Zig 可执行文件、宿主 ABI 头和 Viva 头，不在运行时下载工具链。`.zig-cache/` 和 `.artifacts/` 为模块私有输出。

- 宿主默认 `../..`，可用 `LITHE_HOST_DIR` 指定。加载器和头文件取自 Git 提交 `9c72f22bc7f843046a8f0625bed83a78dae363bc`，浅克隆须先补齐该对象。
- Core 固定为 `86724efaf72ce5a9cc4511df97b7799555219ac5`。可在桌面构建和模块测试前导出 `LITHE_CORE_RUST_DIR` 指向该提交的干净外部检出（建议绝对路径）。未指定时，测试依次从桌面仓库的同级 `Lithe-core-rust` 和桌面管理的 `.artifacts/desktop/lithe-core-rust/source` 查找该提交的清单 Schema。
- `LITHE_CORE_BUILD` 可指向已生成的 Core 目录，默认使用桌面 `.artifacts/desktop/lithe-core/aarch64-apple-darwin/debug`。需要 `identity.txt`、`include/`、`lib/` 和 `native-static-libs.txt`；检查拒绝修订不符或非干净的缓存。

## 构建目标与测试边界

- `make frontend` 只链接动态库。`make package` 生成两个 ReleaseSafe arm64 Mach-O，按最终库字节填写摘要，并校验 ZIP 文件集合、内容、动态库摘要和后端执行位。两者均不需要 Core。`dist/package` 会被替换。
- `make test` 检查前端格式、清单 Schema、Core 清单校验和安装审查，挂载真实动态库，以可控回调运行 Viva 无头交互测试和 Go race 检测。截图保存在 `.artifacts/screenshots/`（360×520、2×，中英文明暗各含等待、列表、详情）。
- `make check` 还检查后端格式，使用假 `gh` 测试实际并发后端，再组装并校验包。测试不访问真实 GitHub 账户。
- `make smoke` 另需已生成的 ZIP 和图形登录会话，不属于 `make check`。解包到临时目录，以固定宿主加载器打开 AppKit/Viva 窗口，经 Core `lsp.functionRequest.nativeView: true` 调用包内后端，绘制回包后退出并复核包内容。使用固定仓库和 `tests/window/gh.sh`，不经过完整 IDE 安装、授权或工作区服务。测试超时只用于防止卡死。

| 功能 | macOS arm64 测试覆盖 |
|---|---|
| 清单、权限、缺少原生能力时拒绝 | `tests/validate.py`；不验证发布者签名或安装卸载 |
| 仓库切换、本页筛选与返回 | `tests/panel_test.go` 的 `TestRepositoryAndFilter`；不验证真实项目自动识别 |
| PR、议题、通知、检查、翻页、PR 检查与错误提示 | `TestNavigation`；不验证真实数据和账户权限 |
| 列表与详情加载、取消、重试、明暗主题和中英文 | `TestPanelCancelRetry`；不覆盖剪贴板和长正文手动操作 |
| 并发、慢请求、队列、关闭和取消隔离 | `backend/test_async.py`；上游使用可控替身 |
| 原生窗口、Core、实际后端和包内容不变 | `tests/window/main.go`、`tests/archive.py`；独立冒烟测试，不是发布客户端验收 |

宿主观察 `nativeView/open`，后端的 `github.list` / `github.detail` 高频成功不发 INFO，取消不报错，失败走 `lithe/log` → `plugins/dev.lithe.github/host`。没有独立日志文件或降级/恢复路径。尚未在完整 IDE 日志窗口逐条验收，也未完成全部协议 fixture、跨平台及发布签名验证。
