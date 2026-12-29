# Agent 笔记：状态栏帧率以系统报告的屏幕刷新率为准

状态：已实现

## 先说结论

状态栏帧率在空闲时应等于屏幕刷新率。以前用相邻两次重绘的间隔推算刷新率，60 Hz 的 MacBook 会显示 165。现在 macOS 和 Windows 直接读取系统报告的刷新率，读到多少就用多少，不设上限；Linux 继续按间隔测量。掉帧同时以 ERROR 写入日志。

## 问题

Viva 在 macOS 上有空闲画布时不等屏幕刷新就画下一帧。实测 60 Hz 屏幕上动画期间约每 5 ms 重绘一次，推算结果在 144、165、195 之间变化。原来还把短于 4 ms 的间隔丢掉，超过 250 Hz 的屏幕也测不出来。

## 决策

- `sysinfo.WindowRefreshRate` 按窗口位置找到所在屏幕并读取刷新率。Windows 的窗口坐标随缩放变化，因此先按位置找到本进程的窗口，再由窗口找显示器。
- Windows 会截掉小数，59、119、143 这类值按 60、120、144 显示。
- 读取在后台进行：窗口绘制时每 10 秒至多一次，窗口移动后最快 1 秒一次；刷新率没变就不重绘。状态栏没显示帧率时也读，因为掉帧日志按它计数。
- 动画期间，下一帧比屏幕该刷新的时间晚半帧以上就算掉帧，不管慢在界面声明、渲染还是显卡；已由回调计入的部分不重复算。没有动画时的停顿、窗口隐藏期间不算。
- 掉帧记为 `perf.frames.skipped`，级别 ERROR：卡顿是用户直接看得到的问题，要能从诊断包里找出来。第一次掉帧后汇总 1 秒再写，之后最快每 10 秒一条，关闭窗口时写完剩余部分。记录包含掉帧数、卡顿次数、最长一次的时长和阶段（`event`、`wake`、`paint`、`present`）以及刷新率，并归到最长那次卡顿所属的用户操作下；一次回调涉及多个操作时不归属。
- “用其他应用打开”的选择器改到后台打开。它原来占住界面线程，选择期间窗口不重绘，也会被记成长时间卡顿。
- 系统能报告刷新率时不再使用重绘间隔；第一次读到之前按 60 计算。

## 考虑过的备选方案

- 把读数限制在 60：高刷新率屏幕会显示错误。
- 丢掉动画开头几帧再测量：实测整段动画都是约 5 ms 一帧，丢掉开头没有用。
- 在 Viva 增加刷新率接口：需要升级固定版本并重做性能对照。以后 Viva 提供该接口时可以替换这里的系统调用。
- 每次掉帧写一条日志：持续卡顿时会刷屏，写日志本身也会加重卡顿。

## 后果

- 读数表示界面线程来得及显示的帧数，不是 Viva 实际绘制的次数。
- Viva 自身最快每秒约 240 帧，在更高刷新率的屏幕上，动画达到这个速度不算掉帧。
- Linux 没有读取系统刷新率，仍依赖重绘间隔，跟进见 [#3583](https://github.com/1lck/Lithe-IDEA/issues/3583)。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run 'FrameMeter|FrameReadout|FrameReport|DroppedFrames'`
- `./scripts/desktop/desktop-go.sh test ./internal/sysinfo -run 'WholeHertz|RefreshRate|ModeHertz|DisplayStructures'`
- `./scripts/desktop/desktop-go.sh test ./internal/core -run TestEveryLoggedEventIsAcceptedByTheKernel`

## 适用范围

- `desktop/internal/sysinfo/display*.go`
- `desktop/internal/workbench/display_rate.go`
- `desktop/internal/workbench/frame_meter.go`
- `desktop/internal/workbench/frame_report.go`
- Rust Core `rust/logging/events/perf.json`
