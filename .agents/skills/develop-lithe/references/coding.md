# 编码与修复

沿用相邻代码的写法：命名清楚、职责单一、控制流直接。不夹带无关的格式化、改名和推测性抽象。注释解释约束和取舍，不复述代码。

## Go 与 Viva

- 用 `gofmt` 格式化。`desktop/` 的 Go 命令统一走 `scripts/desktop/desktop-go.sh`，只有查询工具链的 `go version`、`go env` 例外。
- Viva 固定在 [Lithe-IDEA/Lithe-viva](https://github.com/Lithe-IDEA/Lithe-viva) `main` 的提交上。Viva 的缺陷在 Viva 修，不在应用层绕过。何时升级固定版本由维护者决定，任务没有要求就不升。流程见 [fork 维护笔记](../../../notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md)。
- 脚本调用 Viva CLI 时不要用 `go run` 或 `go install ...@<版本>`，它们会忽略 `replace`。
- 写界面代码以 [building-with-viva](../../building-with-viva/SKILL.md) 和[工作台入口](../../../../desktop/internal/workbench/root.go)为准，常见故障见 [Viva 易错点](viva-ui.md)。

Rust 代码的规范、平台差异数据化和注释检查见 [Rust Core 规范](rust-core.md)。

## 跨平台

三个平台共用同一套 Viva 界面。文件监听、进程、PTY/ConPTY、路径、原生窗口和安装差异放在平台适配器里。支持的目标是 macOS arm64/amd64、Windows amd64、Linux amd64/arm64。

日常开发只在 macOS 本机验证，其他平台由 CI 覆盖。改动涉及 Windows 原生窗口、终端、安装或更新，而 CI 又证明不了时，才用 [Windows 实机](../../debug-windows/SKILL.md)。没有验证的平台在 PR 写明。

## 安全与资源

- 不写死开发机路径、主目录、临时目录或工具路径。测试数据不用真实秘密和单机路径。
- macOS 应用包和 Windows 安装目录是增量更新的精确字节基线，运行时不能写入。可写路径来自平台存储适配器，不要从 `installedpackage.Root()` 或 `Executable()` 推导，也不要靠启动前清理来补救。
- 新增会写盘的流程时，补 `installedpackagetest.Run`/`Outside` 测试，并登记到 `scripts/desktop/verify/verify-runtime-bundle-immutability.sh` 的 `installed_package_workflows`。理由见[安装包只读边界](../../../notes/implemented/bug-fix/2026-09-25-runtime-bundle-immutability-and-update-delta.md)。
- 新增构建产物、缓存或运行资源时，在[本地编译与运行资源](../../../../docs/development/local-build-resources.md)登记路径、归属、生命周期和能否复制。

## 显式处理失败

丢弃错误的写法（Go 的 `_ =`、只有 `return`/`continue`/`break` 的 `if err != nil`，Rust 的 `.ok();`、`let _ =`）要么记录目录事件，要么属于[日志接入](logging.md)第二节列出的例外并写豁免标记。跨边界保留稳定的错误分类，不泄漏凭据和内部路径。

## 修复缺陷

1. 复现，写清步骤、实际结果和期望结果。无法复现时写明日志、堆栈或代码依据。
2. 找到根因。用 `git log -S`、`git blame` 和 `.agents/notes/implemented/bug-fix/` 核对原来的设计意图。
3. 中档以上先写一个修复前失败、修复后通过的测试，放在能覆盖问题的最低层。小修复能低成本补测试时也补上。无法自动化时写明手动验证步骤。
4. 搜索全部调用方和同类写法，包括其他平台、插件、脚本和按字符串分发的地方。
5. 只有行为约束变了，或者问题容易复发时，才写 `.agents/notes/implemented/bug-fix/`。

## 碰到旧问题

- 本次改动造成的无用代码当次删除。
- 顺手能修的旧问题当次修掉，用单独的提交，并在 PR 里写一行。删除前搜索生产代码、插件、脚本、CI 和动态分发，确认没有使用者。
- 需要单独设计、会明显扩大 PR，或者风险与本次任务无关的大块，才按 [submit-lithe-issue](../../submit-lithe-issue/SKILL.md) 查重后建单，并在 PR 附上链接。同一原因合成一张单，不要拆成很多小单。
- 只读审查时只报告，不修改、不建单。
