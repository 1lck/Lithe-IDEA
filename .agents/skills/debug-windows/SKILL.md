---
name: debug-windows
description: 从 macOS 经 SSH 连接 Windows 实机，构建、测试和诊断 Viva 桌面客户端。只在用户要求，或改动是 Windows 专属且 CI 无法证明时使用。日常改动和静态检查不需要。
---

# Windows 实机验证

先按 [develop-lithe](../develop-lithe/SKILL.md) 判断是否真的需要。日常改动只在 macOS 验证，Windows 由 Desktop CI 覆盖。以下情况才连实机：

- 用户明确要求。
- 改动是 Windows 专属，例如原生窗口、ConPTY、安装或更新，而 CI 证明不了结果。

## 连接

连接方式由用户的 SSH 配置或当前会话提供。不知道主机别名时直接问用户，不要扫描网络，也不要改用虚拟机。仓库文件、PR 和日志里不写主机名、地址和用户名。

连上后先记录系统与架构、`whoami`、工具版本和源码提交：

```powershell
whoami; go version; go env GOOS GOARCH; rustc -vV; node --version; git --version; gcc -dumpmachine
```

- 支持的目标只有 Windows amd64。`desktop-go.sh` 把它映射到 `x86_64-pc-windows-gnu`，拒绝 Windows arm64。需要 x64 的 MinGW-w64 GCC、Rust GNU 目标、Go、Node.js 和 Git for Windows，验证安装程序另需 NSIS。版本以[构建工具配置](../../../.github/actions/setup-desktop-windows-build-tools/action.yml)为准。
- 经 SSH 启动的程序没有可见的桌面。需要看窗口或操作界面时，在用户已登录的会话里启动，或者请用户操作，并说明这一步是谁做的。
- 插件任务用插件仓库自己的工具链和测试，这里只沿用连接和清理的规则。

## 准备代码

在实机的本地磁盘上使用专用的任务目录。优先用 Git 取得提交，未推送的改动用 `git bundle` 或 `scp` 传输，并核对提交或摘要。不覆盖用户已有的检出和正在运行的程序，不与 macOS 共用编译目录。

## 构建与测试

用 Git for Windows 的 Bash，不要用 WSL 的 `bash.exe`。在仓库根目录运行：

```powershell
$ErrorActionPreference = 'Stop'
$env:GOARCH = 'amd64'
$env:CC = 'gcc'
& '<Git for Windows>\bin\bash.exe' ./scripts/desktop/desktop-go.sh build -o ../.artifacts/desktop/bin/lithe.exe ./cmd/lithe
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
& ./.agents/skills/write-stable-tests/scripts/test-stability-windows.ps1 -Scope DesktopGo -GoPackages ./internal/core -GoTestPattern '<目标用例>'
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
```

- 每条原生命令之后立即检查退出码，否则会被下一条命令覆盖。
- 需要安装包时运行 `scripts/desktop/package-desktop.sh --arch amd64`，先看它当前的选项。
- 长命令写入任务日志并设置时限，避免 SSH 断开后留下没人管的进程。

## 收集证据

- 应用日志默认在 `%LOCALAPPDATA%\Lithe Desktop\Logs`，以 `desktop/internal/logstore/dir_windows.go` 为准，用户改过位置时按设置查找。
- 报告写清源码提交、命令、退出码、测试报告和没有验证的部分。区分环境问题和产品缺陷。
- 无头截图不能证明原生窗口、ConPTY、安装和更新正常。

## 清理

只结束本次启动的进程，按进程号操作，不按程序名批量结束。取回日志后删除本次的任务目录，保留用户原有的文件和程序。不关闭、不重启这台机器。
