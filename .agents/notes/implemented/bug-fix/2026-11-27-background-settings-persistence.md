# Agent 笔记：工作台设置在后台串行落盘

状态：已实现

## 先说结论

同一设置目录内，各窗口共享一份最新的应用偏好。设置回调只发布本窗口改过的字段，后台写入者按需启动。写入者拿到文件锁后处理最新的待写快照。正常关闭窗口异步等待写入排空，等待最多五秒。

## 问题

[#2021](https://github.com/1lck/Lithe-IDEA/issues/2021) 的基线只在文件锁已被占用时转后台。锁空闲时，窗口线程仍执行创建目录、重读、合并及原子替换。暂停写入器可以稳定重现设置回调不能返回。

[#1851](https://github.com/1lck/Lithe-IDEA/issues/1851) 中，另一个窗口即使只改了一个选项，也会把自己缓存的其他旧值一并写回。

## 决策

- 闲时没有写入任务，忙时每个设置目录最多保留一份正在落盘和一份待写快照。锁竞争期间仍可替换待写快照，写入期间可以接收下一份快照。
- 写入者拿到原文件锁后重新读取，为原子替换保留磁盘上的未知字段，依照 [#1943](https://github.com/1lck/Lithe-IDEA/issues/1943) 移走无法读取的原文件。失败进入原有设置保存日志和界面通知，通知通过窗口队列送达。
- 关闭窗口前把最新窗口尺寸一并入队。退出时文件系统若超过期限仍未返回，沿用工作台的有界关闭流程并记录超时。跨渠道更新的副本等待对应批次完成。新窗口启动另一个进程读取设置，也会等待本次保存，等待到期后仍可继续打开项目。
- 工作台和设置窗口关闭时只提交变化的尺寸字段。待写批次有完整设置时，就把尺寸合并到那份快照。写入者在文件锁内把尺寸和目录中上次保存失败的字段合并到磁盘上的最新设置。关闭时不会用旧窗口缓存的其他字段覆盖新值。
- 每个窗口保留上次接收的快照。保存时对比这份快照，把本次修改合入目录共享的 `appLatest`，并在 `appDirty` 记录每个字段最新的修改代次。写入者只合并这些字段，成功后只清除本次已写入的代次。文件丢失或损坏时，从最新的应用偏好和独立的编辑器偏好快照恢复。
- 窗口在创建阶段就绑定目录下的设置快照和网络代理队列，首帧订阅时再开始监听。最后一个订阅者关闭时释放目录监听和主题运行时。若还有未订阅的窗口，它首次订阅时会重新创建监听并重置主题修订号。
- 同一窗口的标签页共用界面线程，在下一次操作前同步设置。其他窗口收到唤醒后在各自线程更新。新增的可变字段必须在 `settings.clone` 和适用的设置页快照中复制，避免后台写入者或已打开的设置页持有可变引用。
- 新标签页创建时，把目录的最新偏好同步到同一窗口的其他标签页，再共用更新器和背景。若从旧标签页单独复制紧凑模式或工具条可见性，下一次保存无关设置也可能覆盖其他窗口刚改的偏好。
- 同一目录的背景副本由后台任务串行写入和删除。选择器返回路径后、解码前取顺序号，移除时也取号。写入成功或移除时记录最新生效的编号。写入成功的后台任务直接发布副本名称和强度，并向该目录的设置写入队列提交保存请求，即使发起选择的窗口已经关闭也能完成。较早的文件操作和窗口回调不能覆盖新副本，写入失败仍保留上次成功的选择。强度修改只作用于当前副本，不能恢复已移除的背景。同名图片也要重新加载。只调强度或读回本次保存的设置时沿用标识，避免重复解码。设置文件仍只记录图片名称与强度。
- 各窗口共享用户为行内编辑选定的插件 ID。选择变更时，各窗口取消旧请求，并按自己的工作区刷新可用插件列表。某个工作区没有选中的插件时，设置页保留选择并显示不可用。
- 原生插件运行方式和崩溃记录由插件服务单独保存。同目录的执行选项按提交顺序在后台写入。写入完成或目录监听发现变化时，已请求插件列表的窗口重新查询 Core，并忽略迟到的旧列表。
- 外部修改由目录监控读取，跳过尚未保存的本地字段。主题选择由外观模块验证。跨窗口下载期间，当前下载继续使用原来的源，新选择由下一次下载使用。

## 考虑过的备选方案

- 每次点击都创建一个独立写入任务。文件锁可以互斥，但等待顺序不等同于用户修改顺序，且连续修改会积累任务。

## 后果

新标签页和窗口可以立即使用尚未写盘的偏好。现有窗口能看到其他窗口的修改，已编辑的设置页草稿继续保留。代价是每个窗口需要保留上次接收的快照，保存时需要逐字段对比。同一进程内，调试步进过滤器、仓库排除项等按独立条目合并。多个进程同时修改同一字段时，最后取得文件锁并写入的值生效。

## 验证

在 Viva 无头工作台运行 `TestSettingsSaveReturnsWhileDiskWriteIsBlocked`、`TestSettingsSaveCoalescesPendingWritesAndFlushesOnClose` 和 `TestSettingsCloseProceedsWhenFlushDeadlineExpires`。锁竞争、窗口尺寸、未知字段和损坏文件另存由同一工作台包的回归测试验证。

`TestSettingsCloseKeepsLatestPreferencesAcrossTabs` 暂停一个标签页的写入，确认另一个标签页已同步偏好，再从后者提交最终尺寸。它覆盖正常退出、直接关闭工作台和设置窗口的尺寸上报，并回读最终尺寸与最新设置。

`TestAppSettingsPublicationOwnsWindowsBeforeTheirFirstFrame` 反向订阅两个已创建的窗口。`TestAppSettingsPublicationRestartsAfterLastSubscriberClosed` 验证旧窗口先关闭时，新窗口会重新监听目录和主题。

`TestAppSettingsPublicationNewTabKeepsOtherWindowsChromeBeforeDrain` 验证旧窗口创建新标签页后保存无关设置，仍保留另一窗口的选择。`TestAppSettingsPublicationRefreshesReplacedBackgroundWithSameName` 检查同名背景替换及强度切换。`TestAppSettingsPublicationStrengthKeepsUndrainedBackground` 验证旧窗口调整强度时保留最新选择或移除结果。`TestAppSettingsPublicationDelayedBackgroundChangeKeepsReplacement` 推迟旧窗口的删除、写入和回调，核对新副本及保存的名称。另以 TestAppSettingsPublicationDelayedPickerKeepsReplacement 和 TestAppSettingsPublicationBackgroundOutlivesChoosingWindow 验证选图回调延迟和写入中途关闭窗口时的副本与持久化。

`TestAppSettingsPublicationCloseRetriesDirtyFields` 在写入失败后从仍持有旧设置的独立窗口保存尺寸，验证失败的字段一并写入。

`TestAppSettingsPublicationPropagatesAcrossTabsAndWindows`、`TestAppSettingsWatchReloadsExternalChangesAndPreservesThemOnSave` 和 `TestAppSettingsPublicationMergesIndependentPluginAndRepoChoices` 分别验证窗口间同步、外部写入和旧窗口的独立条目修改。`TestAppSettingsRecoveryKeepsEditorPreferences` 覆盖完整保存和仅保存尺寸时的配置恢复。`TestSettingsWindowValuesChangedUpdatesOpenWindow` 验证已打开的设置页接收更新时保留正在编辑的草稿。

`TestAppSettingsPublicationSharesInlineEditSelection` 和 `TestAppSettingsPublicationAppliesQueuedInlineEditSelection` 验证跨窗口切换行内编辑插件时取消旧请求、保留各工作区可用的插件列表，并避免对同一选择重复写盘。`TestSettingsWindowValuesChangedRefreshesInlineEditSelection` 验证已打开的设置页显示另一工作区选中的不可用插件。

`TestAppSettingsPublicationSharesNativeExecutionChoices` 覆盖双窗口和外部修改插件运行方式。`TestAppSettingsPublicationSerializesNativeExecutionWrites` 验证先提交的任务即使延迟执行，也不能覆盖后续选择。

## 适用范围

- `desktop/internal/workbench/settings_save.go`
- `desktop/internal/workbench/app_settings_publication.go`
- `desktop/internal/workbench/settings_publication.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/settingswindow/editor_preferences_publication.go`
- `desktop/internal/store/store.go`
