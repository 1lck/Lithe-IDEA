# Agent 笔记：工作台设置在后台串行落盘

状态：已实现

## 先说结论

设置回调复制当前设置并继续处理界面事件，工作台为每个设置目录安排一个按需启动的写入者。写入者拿到文件锁后处理最新的待写快照。正常关闭窗口异步等待写入排空，等待最多五秒。

## 问题

[#2021](https://github.com/1lck/Lithe-IDEA/issues/2021) 的基线只在文件锁已被占用时转后台。锁空闲时，窗口线程仍执行创建目录、重读、合并及原子替换。暂停写入器可以稳定重现设置回调不能返回。

## 决策

- 闲时没有写入任务，忙时每个设置目录最多保留一份正在落盘和一份待写快照。锁竞争期间仍可替换待写快照，写入期间可以接收下一份快照。
- 写入者拿到原文件锁后重新读取，为原子替换保留磁盘上的未知字段，依照 [#1943](https://github.com/1lck/Lithe-IDEA/issues/1943) 移走无法读取的原文件。失败进入原有设置保存日志和界面通知，通知通过窗口队列送达。
- 关闭窗口前把最新窗口尺寸一并入队。退出时文件系统若超过期限仍未返回，沿用工作台的有界关闭流程并记录超时。导入旧设置的回读和跨渠道更新的副本等待对应批次完成。新窗口启动另一个进程读取设置，也会等待本次保存，等待到期后仍可继续打开项目。
- 工作台和设置窗口关闭时只提交变化的尺寸字段。待写批次有完整设置时，就把尺寸合并到那份快照。只有尺寸待写时，在文件锁内把尺寸应用到磁盘上最新的设置。关闭一个持有旧设置的标签页仍能保存尺寸，并保留另一个标签页刚修改的其他字段。

## 考虑过的备选方案

- 每次点击都创建一个独立写入任务。文件锁可以互斥，但等待顺序不等同于用户修改顺序，且连续修改会积累任务。

## 后果

新开的项目标签页和同一设置目录的新窗口在有待写或已发布设置时，直接从发布快照取初始值，不再各自读旧副本后再相互覆盖。依照 [#1851](https://github.com/1lck/Lithe-IDEA/issues/1851)，同一设置目录下的发布状态（`appLatest` 与按字段记录修改代次的 `appDirty`）在写盘时只将变更过的应用设置字段合并到磁盘最新文件；跨标签页、跨窗口修改以及外部文件监控重载会通过设置订阅（`settingsSubscription`）投递给所有打开的窗口，并在对应窗口线程上同步派生状态和已打开的设置窗口（`settingswindow.Controller.ValuesChanged`），同时保留各窗口各自独立的几何布局与窗口状态。

## 验证

在 Viva 无头工作台运行 `TestSettingsSaveReturnsWhileDiskWriteIsBlocked`、`TestSettingsSaveCoalescesPendingWritesAndFlushesOnClose` 和 `TestSettingsCloseProceedsWhenFlushDeadlineExpires`。锁竞争、窗口尺寸、未知字段和损坏文件另存由同一工作台包的回归测试验证。

`TestSettingsCloseKeepsLatestPreferencesAcrossTabs` 暂停一个标签页的写入，再从持有旧设置的标签页提交最终尺寸。它覆盖正常退出、直接关闭工作台和设置窗口的尺寸上报，并回读最终尺寸与最新设置。

`TestAppSettingsPublicationPropagatesAcrossTabsAndWindows`、`TestAppSettingsWatchReloadsExternalChangesAndPreservesThemOnSave`、`TestAppSettingsPublicationHandlesWriteFailureAndRetries`、`TestAppSettingsPublicationSeedsNewTabAndWindowDuringInFlightWrite`、`TestSettingsCloneAndDiff` 与 `TestSettingsWindowValuesChangedUpdatesOpenWindow` 验证应用级设置在多标签页与多窗口之间的传播、外部监控更新合并、失败重试及设置窗口实时刷新。

## 适用范围

- `desktop/internal/workbench/settings_save.go`
- `desktop/internal/workbench/app_settings_publication.go`
- `desktop/internal/workbench/settings_publication.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/settingswindow/editor_preferences_publication.go`
- `desktop/internal/store/store.go`
