# alma-herdr

基于 **Alma 的 Herdr** 改装，使用 [Viva](https://github.com/vivaui/viva) 实现的多 Agent 桌面界面：一个窗口里和 Claude Code、Codex、Antigravity（agy）、pi、omp 对话。做法与 Alma 的 Herdr 相同，**界面和终端各管一半**：

- **Chat**：读各家 CLI 写在本机的会话日志，排成消息、步骤、diff。
- **Terminal**：每个会话背后是一个真实终端里的原版 CLI。审批弹窗、工作状态从它的屏幕上读出来，你的消息和按键也打进这个终端。

不调用任何模型 API，也不读取密钥；登录、模型、MCP、hooks 都沿用你自己的 CLI 配置。这是独立试验用的 Go 模块，不依赖 `desktop/` 或 `module/agent-manager`，只在显式选择时编入开发版，不登记进正式发行清单。

## 在 IDE 中试用

从仓库根目录运行 `make run plugin=alma-herdr`，或用 `make build-plugin plugin=alma-herdr` 只构建开发版。此入口选择单个源码模块，不同时注入其他模块。单独执行 `make` 仍显示仓库帮助。

打开受信任的本地项目，点击左侧“Alma · 对话”展开或收起对话列表。选中会话或新建后，在普通编辑器标签中对话。用标题栏的移动按钮切换到侧栏或返回编辑器。同一项目复用会话、输入草稿和终端；颜色和语言跟随 IDE。关闭项目会释放界面，已由 herdr-core 持有的进程继续运行。

列表包含本机所有目录的会话，打开时停在当前项目；点“工作区”标签切换目录，超过 10 个时其余收进“+N”。每个窗口只接回自己启动的终端。

本地 CI：`LITHE_CORE_PIN=1 ./module/alma-herdr/scripts/build/ci.sh`，覆盖模块竞态检查、工作台无头交互及带标签构建。安装 herdr-core 后可加 `ALMA_HERDR_TEST_HC=1` 验证隔离核心。

## 独立运行

需要 Go 1.27.4 以上，以及至少一个已登录的 CLI。

```sh
cd module/alma-herdr  # 从 Lithe-IDEA 仓库根目录进入
go run ./cmd/alma-herdr            # 本机所有会话
go run ./cmd/alma-herdr -demo      # 只看界面，用编造的会话，不碰本机数据
```

| 参数 | 作用 |
| --- | --- |
| `-cwd <目录>` | 只列这个目录的会话 |
| `-theme light\|dark\|soft-dark` | 初始主题 |
| `-lang en\|zh` | 界面语言，默认跟随系统 |
| `-width` / `-height` | 初始窗口大小 |

## 使用

- 回车发送，Shift+回车换行。可以直接粘贴文件或截图，它们以路径的形式附在消息后面。
- 给旧会话发消息会自动恢复它（`claude --resume`、`codex resume` 等），再把消息送进去。
- 消息先以灰色显示，等 CLI 写进会话日志后变成正常颜色。CLI 还没准备好（在启动，或有弹窗挡着）时，消息会排队，不会打进弹窗里。
- 弹窗显示为卡片，可以点选，也可以用方向键加回车。
- 列表按“等你处理、进行中、今天、昨天、过去 7 天、更早”分组。归档的会话在底部“以往的对话”里，可以只读查看、放回列表或移除；移除不删 CLI 自己的记录。
- 模型和推理强度在会话里直接切换。权限是启动参数，在空闲的会话上修改会重启 CLI 并恢复对话；CLI 工作时不能改。
- 输入 `/` 列出命令和技能，`@` 引用文件，`$` 引用技能。名单按 Alma 的做法从各 CLI 的目录和实时输出读取。
- 工具返回的图片直接显示在折叠的步骤下面，回复里提到的本机图片路径也显示成图。点图放大，`←` `→` 翻看这段对话里的图，滚轮缩放，双击放大一倍，Esc 关闭。支持 PNG、JPEG 和 GIF（只显示第一帧），不下载网络图片。
- 正在别的终端里运行的会话只能看，不能写：两个进程写同一份日志会把对话弄坏。

## 限制

- 默认优先使用 `hc` 或 `herdr-core`。关窗只断开连接，已经送进终端的任务继续跑；再次打开时按项目目录接回本模块启动的终端。还在界面里排队、尚未送出的消息不会保留。要结束 CLI，请在 Terminal 里退出它。
- 未安装 herdr-core 或显式使用 `-local` 时使用本地 PTY，关窗会中断任务。已安装但首次连接失败时会报错，不会偷偷启动第二份 CLI。
- 嵌入宿主时通过 `runtime.Config.Core` 传入 `hc.Command(path, nil)`；不依赖宿主的 agent-manager。可用 `ALMA_HERDR_TEST_HC=1 go test -race ./...` 启用隔离的真实核心测试，CLI 仍由测试程序模拟。
- 弹窗和状态靠识别屏幕文字，CLI 大改界面后可能认不出来。这时切到 Terminal 照常操作，并把新屏幕补进 `prompt/*_test.go`。
- agy 只列它的 `history.jsonl` 里有记录的对话。其他程序用 `agy -p` 留下的日志没有目录信息，无法恢复，所以不显示。
- agy 没有 Ask 权限档，pi 没有权限档。
- 终端部分用的是 Unix PTY，Windows 上只能看会话，不能对话。

## 结构

| 包 | 内容 |
| --- | --- |
| `core` | 共用的类型，以及界面和后端之间的 `Backend` 接口 |
| `transcript` | 五种会话日志的发现、解析、增量读取 |
| `pty` | 启动参数、真实终端、VT 屏幕、按键编码 |
| `prompt` | 从屏幕识别弹窗、状态行、输入框是否就绪，以及回答弹窗的按键 |
| `runtime` | 把以上几项合成 `Backend`：新建、恢复、排队发送、状态 |
| `catalog` | 各 CLI 的模型、推理强度、命令、技能和子代理名单 |
| `repo` | 会话所在分支与 PR 的状态，用 `git` 和 `gh` 读取 |
| `i18n` | 中英文词条，键名与 Alma 相同，自有词条以 `lithe.` 开头 |
| `ui`、`theme` | viva 界面和配色 |

## 测试

```sh
go vet ./... && go test -race ./...
```

`runtime/fakecli_test.go` 让测试程序在真实终端里假扮 Claude 和 Codex，走完「新建、信任弹窗、对话、关闭、重开、续聊」，不需要登录，也不花 token。

## 来源

模块资源 `assets/icon.png` 来自 Alma 应用图标，工作台左侧入口直接嵌入同一份资源。右栏只用于接收移动过来的对话，不另设入口。

界面、交互、弹窗识别规则和 `catalog` 移植自 [Alma](https://github.com/yetone/alma) 的 Herdr（MIT License，Copyright (c) 2025-2026 yetone，许可全文见 `catalog/LICENSE.alma`），对照版本为 `6a762a702d8f`（2026-12-25）的 `desktop-native/internal/app`。各 CLI 的标志同样取自 Alma；线条图标来自 Lucide（ISC License）。
