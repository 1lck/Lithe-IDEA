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
- 窗口在创建阶段就绑定目录下的设置快照、密钥存储和代理队列，首帧订阅时再开始监听。最后一个订阅者关闭时释放目录监听和主题运行时。若还有未订阅的窗口，它首次订阅时会重新创建监听并重置主题修订号。
- 同一窗口的标签页共用界面线程，在下一次操作前同步设置。其他窗口收到唤醒后在各自线程更新。新增的可变字段必须在 `settings.clone` 和适用的设置页快照中复制，避免后台写入者或已打开的设置页持有可变引用。
- AI 生成页只提交本次操作的控件，提供者与模型一同更新。工作台通过原有设置快照确认已处理的编辑序号。即使用户连按撤销回到原文，较早的回执也不会改写正在编辑的内容。
- 原生插件运行方式和崩溃记录由插件服务单独保存。同目录的执行选项按提交顺序在后台写入。写入完成或目录监听发现变化时，已请求插件列表的窗口重新查询 Core，并忽略迟到的旧列表。
- 外部修改由目录监控读取，跳过尚未保存的本地字段。主题选择由外观模块验证，后台任务在密钥迁移提交后才发布存储模式。发起迁移的标签页关闭后，任务仍能结束并释放同目录的迁移锁。跨窗口下载期间，当前下载继续使用原来的源，新选择由下一次下载使用。

## 考虑过的备选方案

- 每次点击都创建一个独立写入任务。文件锁可以互斥，但等待顺序不等同于用户修改顺序，且连续修改会积累任务。

## 后果

新标签页和窗口可以立即使用尚未写盘的偏好。现有窗口能看到其他窗口的修改，已编辑的设置页草稿继续保留。代价是每个窗口需要保留上次接收的快照，保存时需要逐字段对比。同一进程内，插件授权、仓库排除项等按独立条目合并。多个进程同时修改同一字段时，最后取得文件锁并写入的值生效。

## 验证

在 Viva 无头工作台运行 `TestSettingsSaveReturnsWhileDiskWriteIsBlocked`、`TestSettingsSaveCoalescesPendingWritesAndFlushesOnClose` 和 `TestSettingsCloseProceedsWhenFlushDeadlineExpires`。锁竞争、窗口尺寸、未知字段和损坏文件另存由同一工作台包的回归测试验证。

`TestSettingsCloseKeepsLatestPreferencesAcrossTabs` 暂停一个标签页的写入，确认另一个标签页已同步偏好，再从后者提交最终尺寸。它覆盖正常退出、直接关闭工作台和设置窗口的尺寸上报，并回读最终尺寸与最新设置。

`TestAppSettingsPublicationOwnsWindowsBeforeTheirFirstFrame` 反向订阅两个已创建的窗口。`TestAppSettingsPublicationRestartsAfterLastSubscriberClosed` 验证旧窗口先关闭时，新窗口会重新监听目录和主题。

`TestAppSettingsPublicationCloseRetriesDirtyFields` 在写入失败后从仍持有旧设置的独立窗口保存尺寸，验证失败的字段一并写入。`TestAppSettingsPublicationKeyMigrationOutlivesOwner` 验证发起迁移的窗口关闭后，另一个窗口仍能正常使用新存储。

`TestAppSettingsPublicationPropagatesAcrossTabsAndWindows`、`TestAppSettingsWatchReloadsExternalChangesAndPreservesThemOnSave` 和 `TestAppSettingsPublicationMergesIndependentPluginAndRepoChoices` 分别验证窗口间同步、外部写入和旧窗口的独立条目修改。`TestAppSettingsRecoveryKeepsEditorPreferences` 覆盖完整保存和仅保存尺寸时的配置恢复。`TestSettingsWindowValuesChangedUpdatesOpenWindow` 验证已打开的设置页接收更新时保留正在编辑的草稿。

`TestAppSettingsPublicationMergesGenerationEdits` 和 `TestAppSettingsPublicationAppliesQueuedGenerationControls` 覆盖并发修改和延迟回调。`TestGenerationInstructionsUndoBeforeAcknowledgement` 在旧回执到达前撤销输入。`TestAppSettingsPublicationSharesNativeExecutionChoices` 覆盖双窗口和外部修改插件运行方式。`TestAppSettingsPublicationSerializesNativeExecutionWrites` 验证先提交的任务即使延迟执行，也不能覆盖后续选择。

## 适用范围

- `desktop/internal/workbench/settings_save.go`
- `desktop/internal/workbench/app_settings_publication.go`
- `desktop/internal/workbench/settings_publication.go`
- `desktop/internal/workbench/window_sessions.go`
- `desktop/internal/settingswindow/editor_preferences_publication.go`
- `desktop/internal/store/store.go`
