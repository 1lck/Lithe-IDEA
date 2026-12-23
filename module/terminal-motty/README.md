# terminal-motty · dev.lithe.terminal 0.1.0

Lithe 同仓原生终端模块。Go `-buildmode=c-shared`，不是 Go `plugin`、SDK 子进程或工具窗口后端。只导入宿主批准的非阻塞流，使用已有 Viva 页面。宿主决定授权、本地或远端连接、shell、PTY 和窗口。插件不启动进程、不调用 Core、不读写桌面安装或用户配置。

## 构建

在模块目录执行。需要 Go 1.27、Python 3.9+、Bash、cgo。macOS 用 Xcode CLT，Linux 用原生 `cc` 和 libc 开发文件，Windows 用 Git Bash 与 Zig 0.17.1（`zig cc -target x86_64-windows-gnu` 或 `aarch64-windows-gnu`）。可用 `CC` 指定目标一致的 C 编译器、`PYTHON` 指定 Python。Windows 无 Make 可直接调用 Bash。

```sh
make package       # 构建、C 探针、渲染、打包、验证 ZIP 和文件树
make frontend      # 仅原生库和 C 探针，生成 .artifacts/terminal.<后缀>
make test-package  # 无需桌面或编译器的包布局、清单、翻译和摘要测试
make test          # 包测试、Go 单测、C 和桌面加载器探针，不替换 dist
make check         # 再检查 gofmt，成功后发布本机开发包到 dist
bash scripts/build/ci.sh   # 同 check；由主 CI 各 runner 原生执行
```

`make test` 和 `make check` 中的 `TestPackagedTerminalSettings` 从打包清单加载真实动态库，用 `OpenTerminalSettings` 和 Viva 无头页面检查中英明暗四种场景的卡片、徽章、布局、帮助与输入回写。要同时保存页面和帮助浮层 PNG，在模块目录运行 `LITHE_TERMINAL_SCREENSHOTS="$PWD/.artifacts/settings" make test`。请用绝对路径，加载器的临时工作目录会在测试后删除。主题和配置由测试提供，不启动完整设置窗口。

| GOOS | GOARCH | 库 | 开发 ZIP 平台名 |
| --- | --- | --- | --- |
| darwin | arm64 / amd64 | `lib/terminal.dylib` | macos |
| linux | amd64 / arm64 | `lib/terminal.so` | linux |
| windows | amd64 / arm64 | `lib/terminal.dll` | windows |

`GOOS/GOARCH`、可选 `TARGET` 必须匹配 Go 原生主机。输出 `dist/package` 和 `dist/dev.lithe.terminal-0.1.0-<平台>-<架构>.zip`。Darwin 由正式发布脚本将 macos 归一为 darwin。ZIP 显式写入 Unix 普通文件权限，库 0755，其余 0644。macOS 先 ad hoc 签名再计算摘要。无后端、生成头、调试伴生文件或安装操作。**构建包未做 publisherPackage 签名；不能直接用于正式安装。**

## ABI 与授权

- 仅支持 Viva #147 `44f3d49d5dcdbe554901099c19b717ec682cabae`，ABI 1.1 build **2**。由 Go 下载锁定的 `github.com/Lithe-IDEA/viva v0.7.2-0.20261222104459-44f3d49d5dcd`，`go.sum`、`go mod verify` 及 `scripts/build/inputs.py` 的 `capi/viva.h` SHA-256 共同校验。`VIVA_DIR` 若存在也必须有同摘要的头，不能切换模块。不要用 go.work、旧头或修改 build ID 来凑兼容性。
- 终端 ABI 1 来自同仓 `desktop/internal/nativeplugin/lithe_native_terminal.h`，归一 CRLF 后验 SHA-256。只把校验通过的两份头暂存于唯一的 `motty_abi/`，不搜索实验目录的历史同名头。正式目录 `module/terminal-motty` 从仓根读取桌面，实验目录 `.artifacts/lithe-terminal-motty` 从 `.claude/worktrees/issue-3284` 读取；可用 `LITHE_HOST_DIR` 指定含 `desktop` 的根目录。正式构建拒绝旧桌面或 GitHub 模块锁；实验模式只在临时加载器中替换旧桌面 Go 依赖，并明确警告，不能加载到原 build 1 桌面。
- `viva_plugin_open` 拒绝 build 1，终端扩展为 `lithe_native_terminal_bind_v1`，不导出工具窗口 `lithe_native_bind_v2`。C 探针实际加载库，检查错误版本、容量、未授权能力、生命周期、网格绘制、文本输入和回调线程。Go 探针用临时副本编译桌面 `OpenTerminal` 和 Viva，按生成的清单验证错误摘要、挂载、隐藏启动、读流、快照及关闭。无真实 shell、授权绕过或桌面数据目录。探针不替代 Core 授权、发布签名和完整 GUI 联调。
- `ui.contribute`、`terminal.provide` 和 `onTerminalProvider:dev.lithe.terminal.motty` 按 Core #392 `0d85dd7facb1529089d9dc03774c60c5e4887971` 契约。选择为 `{"provider":"dev.lithe.terminal.motty","variant":"canvas","session":"stream","surface":"canvas"}`。允许 local/remote，功能为 `interactive`、`hiddenStart`、`retainedText`、`clear`。宿主按声明、运行时协商和授权取交集，签名和原生载入同意不可省略。中英文文本在 `resources/l10n`，按 provider ID 关联；终端标题是否读取这些键取决于宿主本地化支持，清单英文兜底。

## 生命周期与边界

可先预填纯文本，仅改变显示；用 `{}` 启动一次，隐藏中仍可 pump。短写或 Later 后保留剩余数据至 Writable。`ready` 表示接受启动计划，`drained` 表示收到 EOF，均不代表进程状态。begin_close 停止发送，允许排空及读取最后快照。stop 回收 Go handle，destroy 释放 C 对象。禁止 dlclose/FreeLibrary；保持库映射到进程退出。

Viva 的常规 C 插件假设不启动 Go runtime；本模块是例外。Darwin amd64 两个 Go runtime 共用固定 TLS 槽，直接同线程调用会崩溃。该目标每实例用独立 pthread 执行插件 Go，所有 stream、输入关联和 Viva 宿主调用同步回到等待的 UI 线程；不修改 TLS，不允许重入。其他平台直接调用。发布前仍需各原生 runner 验证双 runtime、信号与线程行为。

宿主在首次视口前经 `configure` 交付工作台底色、文字、选区、光标和 16 色 ANSI 表，以及字体、实测字宽和含行距的行高。换色重绘已有输出，改变单元格尺寸时重新排版并通知流端调整行列。网格、选区、滚动条、鼠标上报、链接和 `caret` 组字定位使用同一套坐标；不提供查找和内嵌图片绘制。

字体卡片在「工具 → 终端」中自绘。宿主异步提供等宽字体及自动值，插件提交字体族、字号、字重、行距与连字，宿主只更新终端作用域。`TestPackagedTerminalAppearance` 使用同一实例和固定视口检查换色、字体和重排；设置 `LITHE_TERMINAL_SCREENSHOTS` 时一并导出浅色、深色和深色放大后的原生网格截图。

## 同仓接入

主 `module/official-plugins.json` 中该 ID 为六行，均 `defaultBundled: true`、`localArchive: terminal-motty/dist/package`。不要覆盖其他条目或手改发行锁。主 `native-modules.yml`、预览和发布流程按登记表发现模块；应把 `desktop/go.mod`、`desktop/go.sum`、`desktop/internal/nativeplugin/**` 加入原生 CI 的 PR/push 路径过滤。现有六 runner、Go、Zig 足够，无需 Core SDK。桌面、GitHub 的 `tests/go.mod`/`go.sum` 与 `inputs.lock` 的 `viva_sha` 必须成套升级；Dependencies 从 `HEAD:desktop/go.mod`、`go.sum` 获取版本，须对已包含新锁的检出重建。两旧模块都要升版并跑各自的 `lithe_native_bind_v2` 探针，不能沿用 build 1 发行 ZIP。Core 和桌面需支持终端贡献、安装审查和每次加载的授权。

## 来源

`internal/term`（含测试与 fuzz 语料）、`internal/termview/NOTICE`、`LICENSE` 来自 Lithe `052b81c3f3fb641b8f29beab5a7bc29af19c70c5` 的桌面移植，源自 [Motty](https://github.com/t8y2/motty)，Apache-2.0。新适配层与第三方说明见 `NOTICE`，包内保留移植履历、Go 许可和 Viva 的许可及声明。