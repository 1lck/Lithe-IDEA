# Agent 笔记：手动工具链输入可执行文件时先还原安装根目录

状态：已实现

## 先说结论

设置页手动登记工具链时，用户可能输入 `tool.cmd`、`bin\tool.exe` 这类可执行文件路径，而不是安装根目录。宿主现在只在输入确实是现有普通文件、并且路径末尾匹配插件声明的 `executableLayouts` 时，把它还原为安装根目录，再交给 Core 验证和保存。不要在设置层另存“直接可执行文件 pin”：持久化工具链仍以安装根目录为单位。

## 问题

Windows 上 npm 全局安装的命令常是 `.cmd` 批处理 shim（启动脚本），真实程序也可能在包的 `bin\*.exe` 布局下。设置页的检查入口把用户输入一律当作安装根目录。输入可执行文件后，Core 收到的 home 是文件而不是目录，路径事实不满足安装布局，检查失败；某些路径还会表现为快照参数无效。

## 决策

宿主在 `desktop/internal/toolchain/load.go` 准备固定值时做这一次输入规范化：

1. 用 workspace 的文件事实确认输入是现有普通文件。
2. 用 `executableLayoutHome` 按当前平台和文件系统大小写规则匹配声明的布局后缀。
3. 匹配成功才改为安装根目录；不匹配或不是文件时保持原输入，让 Core 按原规则拒绝。
4. `commandHomes` 复用同一个布局映射函数，PATH 发现和手动输入不再维护两份后缀匹配逻辑。

Core 的固定值、pin 和安装验证模型不变。插件不进入宿主代码或测试；回归使用合成的 `dev.lithe.test.*` 清单。

## 考虑过的备选方案

- **在设置页保存直接可执行文件 pin。** 没有采用。Core 当前的持久 pin、环境导出和 home 生命周期都围绕安装根目录；为设置页单独引入第二种持久语义会扩大契约，并把“同一个安装”拆成两种身份。
- **只修插件清单。** 不够。清单可以声明批处理 shim 和 native executable 布局，但用户直接输入文件路径时宿主仍把它当目录。
- **任何文件路径都取父目录。** 没有采用。`bin\tool.exe` 的安装根目录是上级 `bin` 的父目录，而根部的 `tool.cmd` 父目录才是根；只有按声明布局还原才不会猜错。

## 后果

用户可以手动输入与声明布局匹配的 `.cmd` shim 或 native `.exe`，检查结果仍保存为安装根目录。代价是：如果同一根目录同时有多个布局，最终启动哪个程序仍按插件声明的布局优先级，而不是记住用户输入的某一个文件；需要这种精确语义时，必须先扩展 Core 的固定值和 pin 契约。

## 验证

- 修复前 `TestFixedExecutableInputResolvesInstallationHome` 两个子用例均以 `unsafePath` 失败；修复后通过。`TestExecutableLayoutHomePreservesFilesystemRoots` 覆盖盘符根目录安装，避免把 `D:\` 还原成驱动器相对路径 `D:.`。
- `scripts/desktop/desktop-go.sh test ./internal/toolchain -count=1`
- `scripts/desktop/desktop-go.sh test -race ./internal/toolchain -run '^TestFixedExecutableInputResolvesInstallationHome$' -count=1`
- Windows 本机设置页：输入安装根部的批处理 shim 和 `bin` 下的 native executable 都能识别版本并还原为对应安装根目录。

## 适用范围

- `desktop/internal/toolchain/load.go`
- `desktop/internal/toolchain/path_windows_test.go`
- `desktop/internal/settingswindow/toolchains_view.go`
- `desktop/internal/workbench/settings_toolchains.go`
