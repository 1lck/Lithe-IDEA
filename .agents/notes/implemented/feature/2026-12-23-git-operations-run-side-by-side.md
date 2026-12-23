# Agent 笔记：Git 同步操作并行运行，读取不等待写入

状态：已实现

## 先说结论

过去桌面端只要有一个 Git 同步操作（获取、更新、拉取、推送）在运行，就会禁用其他同步入口、新建分支和补丁导出。现在每个操作各自运行，有自己的进度和取消按钮，读取状态、日志和导出补丁不等待它们。会不会冲突由 Rust Core 判断：Core 只让改动同一份 Git 状态的写操作排队。开发者新增入口时，不要再用“有没有同步在运行”来禁用它。

## 问题

项目里原来只有一个全局的忙碌标记。向慢速远程推送时，用户不能获取另一个仓库，也不能新建分支。这个限制与 Git 的真实冲突无关：Core 已经按检出目录、分支、远程、标签等资源登记写操作（写入租约，即写操作开始前声明自己要改什么），读取不登记。

## 决策

- `syncState.runs` 保存正在运行的操作。仓库、操作种类和目标文案共同标识一个操作，相同的操作不会启动第二次，其他操作直接启动。
- 界面只禁用与正在运行的操作相同的入口。例如正在更新 `main` 时，“更新 main”不可用，“推送”和“更新 dev”可用。
- 抢占同一份状态的写操作在 Core 中排队，等待期间可以取消，超过 Core 的等待上限时返回 `git_operation_conflict`。桌面端不复制这套判断。
- 获取只移动引用、不改工作区文件，因此不登记为宿主写入（`backgroundHostWrite`，它会让依赖打开文件的功能等待）。拉取、更新等会改文件的操作仍然登记。
- 操作结束时如需询问（分叉、推送被拒），而用户正在填写另一个同步对话框，问题会排队，等该对话框关闭后再打开，避免指针下的按钮突然换成别的含义。

### 正确做法

- 新增同步操作用 `runSyncAt` 或 `startSync`，后续处理写在返回的 `syncRun.done` 上，并处理返回 `nil`（相同操作已在运行）的情况。

### 不要这样做

- 不要用 `syncState.active()` 禁用按钮。它只回答“有没有操作在运行”，供自动获取让路使用。
- 不要把对话框的后续处理存到项目级字段。并行时，后结束的操作会取走别人的回调。

## 考虑过的备选方案

### 桌面端按仓库各设一个忙碌标记

改动较小，但同一仓库里推送与获取、新建分支仍会互相阻塞，而且等于在界面层再写一份粗略的冲突规则。

### 把后来的操作在桌面端排队

用户能连续点击，但互不冲突的操作也要等，慢速网络下问题没有解决。

## 后果

- 慢速推送或获取不再挡住其他 Git 工作，取消只影响被取消的操作。
- 状态栏和后台任务列表可能同时出现多个 Git 任务。
- 两个写操作改同一份状态时，后一个会显示为运行中，实际在 Core 中等待。如果用户分不清等待与执行，需要由 Core 上报等待阶段后再展示。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev ./internal/workbench -run 'TestSyncOperationsRunSideBySide|TestGitReadsDoNotWaitForSyncOperations|TestSyncQuestionWaitsForTheOpenDialog|TestGitSyncDialogsDisabledInputsWhileBusy'` 应全部通过。若读取测试超时，说明读取重新开始等待写入。
- Core 的资源冲突规则由 Core 仓库 `rust/crates/git/src/operation_lease/tests.rs` 覆盖。

## 适用范围

- `desktop/internal/workbench/gitsync.go`
- `desktop/internal/workbench/gitsync_workspace.go`
- `desktop/internal/workbench/gitpull.go`
- `desktop/internal/workbench/gitpush_update.go`
- `desktop/internal/workbench/background_tasks.go`
- `desktop/internal/workbench/gitsync_concurrency_test.go`
