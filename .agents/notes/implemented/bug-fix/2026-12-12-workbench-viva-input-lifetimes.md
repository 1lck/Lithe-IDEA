# Agent 笔记：工作台拖放、通知和查找的交互边界

状态：已实现

## 先说结论

Viva 根据命中区域决定指针能操作哪个控件。工作台允许不同拖动手势落在同一块区域，所以接收方要保留每个手势自己的回调。声明可选按钮时，按钮和它的身份必须同时出现。绘制结束后执行的回调只能使用先前取得的焦点标识，此时已经不能读取页面画布。

## 问题

[#3056](https://github.com/1lck/Lithe-IDEA/issues/3056) 记录了升级后几种看起来相似的交互失败。拖动工具按钮、文件标签或终端标签时，松开指针没有效果。打开有很多条目的通知列表、点击输出控制台的查找按钮时，应用可能在绘制或处理点击时退出。Agent 列表测试在滚动之前就失败了，运行配置测试也无法在保存失败后输入文字。

这些问题出现在不同层。拖放丢失可以在只有两个来源和一个目标的 Viva 页面上复现。通知和查找都由工作台决定何时声明控件、何时执行操作。Agent 列表的末行仍在命中记录中，但被完全裁掉后宽高均为零。只检查记录的纵坐标会把这行算作可见。

## 决策

- 工作台根容器继续在同一个命中区域上接收工具、编辑器标签和运行会话。Viva 的[投放路由修复](https://github.com/Lithe-IDEA/Lithe-viva/pull/102)用命中标识和拖动状态（`DragState`）区分接收方。按下时仍按命中标识选择一个来源。复用上帧绘制结果或移除一种手势时，其他回调保持有效。Lithe 固定到 [fork 主线的合入提交](https://github.com/Lithe-IDEA/Lithe-viva/commit/5655cd40c1282889c47fc0b4f86cd1d16a4a17e7)。
- `ui.Part` 为下一个元素指定身份。通知的主操作、次操作和日志入口只在确实绘制按钮时声明身份。无操作行不会把身份传给虚拟列表的占位元素（`Slot`）。重复通知可以撤掉旧按钮，邻行仍保留自己的操作。
- 运行日志和插件输出共用工具栏和菜单的查找入口。工具栏在点击时读取焦点。菜单则在第一次展开时，用 `ui.State` 保留控制台的焦点标识。这时右键按下已把焦点移到控制台，等到用户点击菜单项，焦点就已属于即将销毁的菜单行。绘制结束后的 `ui.After` 只使用之前取得的标识。按 Esc 关闭查找后，键盘操作回到刚才的控制台。
- Viva 会给屏外控件保留键盘停靠点。测试用 `Hit.Offscreen` 排除这些点，运行配置保存失败后也先滚动到工作目录输入框，再验证它已恢复编辑。滚动前末行不可点，滚动后必须有足够的可见高度并留在固定的底部按钮上方。最后点击末行，核对实际选中的会话或 Agent。
- [欢迎页的移除测试](https://github.com/1lck/Lithe-IDEA/issues/3061)也要保证命中坐标对应真实状态。仅交换内存中的最近项目会在偏好目录刷新时丢失顺序。用置顶操作持久化重排，等目标到达首行后取得移除坐标，再主动刷新一次。点击后检查原菜单对应的项目从历史中移除，其他记录和磁盘目录都保留。

## 考虑过的备选方案

调整三个拖动目标的登记顺序只能改变哪个手势最后生效。拆出重叠的接收层会让工作台自己处理遮挡和指针优先级。保留同一接收区域，在 Viva 区分各个手势，其他页面也能复用相同行为。

关闭开发模式检查会掩盖通知占位元素收到了错误的身份。让查找回调保存整张画布则会跨越画布的有效期。两者都可以通过缩短声明或取值的范围解决。

## 后果

每个实际使用的投放目标和手势组合保留一条路由，直到该绑定撤销。共享区域不再每次重绘都替换路由。控件位置、通知文案、查找协议、日志事件和持久化格式保持不变。升级 Viva 时应复测多个手势共享同一目标、可选控件消失和绘制后回调。

## 验证

在 Lithe 仓库根目录运行以下用例，分别检查滚动后选择、共享投放目标、通知列表重复更新和两类输出的查找操作。

```sh
./scripts/desktop/desktop-go.sh test -tags dev -count=1 -timeout=180s ./internal/workbench \
  -run '^Test(WelcomeProjectMenuRemovesOnlyTheChosenRecentEntry|AgentSwitcherScrollsOverflowingConversations|AgentPickerScrollsOverflowingCatalog|DragToolButtonToAnotherStripeZone|DetachedStripeDragWithoutATargetDoesNotCommit|TerminalTabDragJoinsAndSplitsEditorGroupsThroughThePage|FileTabDragSplitsTheEditorThroughThePage|NotificationRowDropsOnlyItsOwnActions|NotificationsToolWindowScrollsToOlderNotices|RunWindowDragDetachesSessionToTabAndMergesBack|RunConfigEditorDisabledInputsRejectEditsWhileDialogSavingOtherTask|RunConsoleFind.*|WorkflowOutputConsoleFind.*)$'
```

在对应的 Viva 检出中运行 `go test ./base -run '^TestOneDropTargetAcceptsIndependentDrags$' -count=1`。先投放，再复用相同画面，最后移除一种手势，核对每次投放的来源、目标和回调次数。

## 适用范围

- `desktop/internal/workbench/root.go`、`module/agent-manager/internal/agentchat/agents_chat_view_test.go`、`desktop/internal/workbench/runconfig_disabled_inputs_test.go`、`desktop/internal/workbench/welcome_test.go`
- `desktop/internal/workbench/notifications.go`、`desktop/internal/workbench/notifications_test.go`
- `desktop/internal/workbench/run_view.go`、`desktop/internal/workbench/outputlinks_view.go`、`desktop/internal/workbench/plugin_workflow.go`、`desktop/internal/workbench/output_find_test.go`
- `desktop/go.mod` 中的 Viva 固定版本
