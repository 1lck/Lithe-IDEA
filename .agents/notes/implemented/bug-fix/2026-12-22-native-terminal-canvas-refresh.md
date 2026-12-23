# Agent 笔记：原生终端画布的唤醒与重绘

状态：已实现

## 先说结论

原生终端读取了新输出，Viva 仍可能复用上次画面。宿主要在界面线程通知 Viva 画面已变，并把同一实例的多次唤醒合为一次调度。隐藏和关闭排空期间仍要处理唤醒，但不请求绘制。

## 问题

在两次绘制之间推进终端（`Pump`）不会自动改变 Viva 的画面缓存键。只把后台通知转给窗口，下一帧可能仍显示旧内容。反过来，每次空闲推进都使缓存失效又会重复触发唤醒。

## 决策

每个实例以自己的挂载令牌接收通知。后台只投递第一次待处理唤醒；界面线程处理时先更新可见画面的缓存键，再在进入提供者前重新允许通知。更新缓存键本身会触发 Viva 唤醒，这次回调不能再排一次队。撤销后不再接受旧令牌。

### 正确做法

- 流读取实际取得字节、成功执行改变显示的动作或改变可见视口时，通知 Viva 画面已变。隐藏时读到的内容在重新显示时绘制。
- 工作台换色时，即使没有新输出，也要把完整外观交给提供者。隐藏标签里的程序仍可能查询背景色；先标记不可见，再发送变化的颜色，等下次推进时发回复。不要为隐藏标签做字体测量。
- 首次布局先交付实际字宽、含行距的行高和字体，再通知视口大小。只改颜色时重绘已有内容但不改变行列；改变字体时，即使窗口大小没变也要重新计算行列。输入法沿用原输入控件，使用提供者返回的光标位置。
- 提供者自行更新画面或预算用完仍有工作时调用 `wake`。调用方按代安排下一次推进，不依赖可见帧，关闭后丢弃旧请求。

### 不要这样做

- 不在后台直接重绘，不把事件上报、仅写回复、无进展的就绪信号或相同视口当作新画面。
- 不在推进返回后才清空待处理标记，否则提供者在推进期间请求的下一轮会被覆盖。

## 考虑过的备选方案

只靠提供者在每次读取后唤醒会漏掉不额外发通知的连续输出。每帧强制绘制虽能避开旧缓存，却让空闲终端也持续工作。

## 后果

宿主不用检查终端字节内容。读取有进展但不改变像素时可能多绘一帧；相反，自管会话的异步显示变化仍依赖提供者主动唤醒。工作台比较上一次发送的外观，只有发生变化才重新编码并通知提供者。这样会为每个会话多保留一份外观快照，但不会让静止的标签反复重绘。

## 验证

运行 `./scripts/desktop/desktop-go.sh test -tags dev ./internal/termview -run 'Test(Appearance|HiddenTerminal|Composition)'`，核对首帧、隐藏标签换色和组字坐标。用 `./scripts/desktop/desktop-go.sh test -tags dev ./internal/settingswindow -run 'Test(TerminalFont|Fonts)'` 确认旧的共享字体记录仍能读取，改一侧不会写另一侧。

运行 `./scripts/desktop/desktop-go.sh test -tags 'dev vivahead' -run '^TestTerminal(PumpFrame|WakeFrame|WakeContinuation)$' ./internal/nativeplugin`。核对连续输出的文字与像素均变化、空闲不重绘、并发通知只重绘一次、隐藏和排空仍能收到下一轮通知。

## 适用范围

- `desktop/internal/termview/configure.go`
- `desktop/internal/settingswindow/terminal_fonts.go`
- `desktop/internal/workbench/terminals.go`
- `desktop/internal/nativeplugin/terminal.go`
- `desktop/internal/nativeplugin/terminal_abi.go`
- `desktop/internal/nativeplugin/lithe_native_terminal.h`
- `desktop/internal/nativeplugin/terminal_frame_test.go`
