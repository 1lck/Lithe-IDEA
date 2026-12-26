# Agent 笔记：切换 Vim 时在首帧同步状态栏与后台文档

状态：已实现

## 先说结论

从命令面板或设置切换 Vim 模式时，当前工作台的每个已打开文档都要立即切换。开关处理完就请求窗口重绘，用户无需再按键才能看到正确的模式。

## 问题

状态栏先读取当前文档的模式，随后画布才绘制编辑器。过去开关只保存偏好，编辑器在绘制时才读取新值，状态栏可能停在通用名称上。后台文档还可能一直等到用户选中它才切换。

## 决策

两个入口都调用工作台的 `setVimMode`。开关改变时，先让每个文档视图通过 `SetVimMode` 完成切换，再请求一次重绘。继续使用原有的异步保存入口。绘制时仍将当前设置应用到后来打开的文档，相同的开关值不会重置插入或可视模式。

本地开关和来自其他标签页、窗口的偏好更新共用 `project.applyVimMode`。发起切换的窗口已经写入新设置，接收偏好快照时可能没有差异，因此需要在本地操作中立即更新视图。

## 考虑过的备选方案

只请求下一帧仍会读到旧值。测试里强制再画一帧会掩盖第一次绘制的错误，也无法让后台文档更新。把状态栏文字固定成普通模式则会覆盖编辑器正在显示的真实模式。

## 后果

每次切换遍历一次当前工作台的文档，日常按键、绘制和保存路径不增加遍历。独立窗口之间的偏好发布仍由原有设置机制负责。

## 验证

运行 `scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run '^TestVimModeToggleStatusBarAndPersistence$'`。命令返回后、重绘前核对当前和后台文档，只处理一次窗口唤醒就检查状态栏。再检查模式切换、关闭和重启恢复。

## 适用范围

- `desktop/internal/workbench/vim_mode.go`
- `desktop/internal/workbench/app_settings_publication.go`
- `desktop/internal/workbench/vim_mode_test.go`
- `desktop/internal/workbench/visual_capture_test.go`
- `desktop/internal/workbench/editor_view.go`
