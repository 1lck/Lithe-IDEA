# Agent 笔记：工作台尺寸跨窗口共用，树的展开状态按项目恢复

状态：已实现

## 先说结论

用户调整过的工具窗口尺寸、分隔条位置、Git 日志列宽以及 Git 和提交工具窗口的页签选择，会在下次打开工作台时恢复。目录展开、Git 引用树折叠和日志显示开关只跟随各自的本地项目。接入新面板时，要保存用户选定的值，避免用窄窗口临时压缩后的尺寸覆盖它。

## 问题

两个项目都可能有 `src` 目录，用户在其中一个项目展开它，另一个项目不应跟着展开。另一方面，用户调宽作者列后，通常希望在其他项目也能看清作者名。若两个窗口各自写回启动时读到的整份布局，后写的窗口还可能抹掉另一个窗口刚做的调整。

## 决策

工作台通过用户偏好存储读写 `ui-layout.json`。视图为每个分隔条或列选用稳定的键，在拖动结束或键盘调整后记录尺寸或比例。比如把作者列拖宽后再缩小窗口，视图可以裁窄该列，但不要把裁窄后的宽度当作一次拖动。连续拖动的约束见[可调整界面的性能边界](../architecture/2026-09-13-resizable-ui-performance-boundaries.md)。

全局变化在后台按键合并。写入时先取得同目录的 `ui-layout.json.lock` 文件锁，再重读并更新本次改动的值。进程内用写入序号拦截同一项目迟到的旧快照。布局文件和锁都必须留在安装包外。

本地项目关闭时按根目录记录可见的展开路径、Git 引用树折叠项及日志显示开关。重开时等父目录列出后再逐层展开，避免为恢复布局遍历整棵树。若恢复途中又关闭项目，仍保留等待展开的路径。本次没有打开 Git 日志时，沿用上次保存的日志状态。远程项目和单文件窗口跳过项目级保存与恢复。

## 考虑过的备选方案

把尺寸也按项目保存会让用户在每个项目重复调整列宽。每次指针移动都写整份布局会增加磁盘写入，也会让另一窗口的旧值覆盖新选择。按键合并可以保留不同窗口对不同面板的调整。

## 后果

重开项目时可以继续浏览原来的目录。代价是本机偏好目录会保留项目根路径和部分目录名。只保留最近关闭的 40 个项目，每棵树最多记录 2000 项，超出范围的状态可能无法恢复。项目级状态在关闭时保存，异常退出可能丢失本次调整。

## 验证

- `./scripts/desktop/desktop-go.sh test -tags dev -count=1 -run '^TestLayoutMemory' ./internal/workbench` 检查重开项目、列宽与面板恢复、多窗口合并、容量限制及安装包内容不变。
- `./scripts/desktop/verify/verify-runtime-bundle-immutability.sh` 检查安装包只读测试登记。实际写入由 `TestLayoutMemoryLeavesInstalledPackageUnchanged` 在安装包副本中执行，并重读保存的尺寸。
- 手动将两个本地项目的同名目录设为不同展开状态，切换日志详情后分别关闭并重开。检查树和日志各自恢复，缩窄再放宽窗口后列宽仍符合用户选择。

## 适用范围

- `desktop/internal/workbench/layout_memory.go`
- `desktop/internal/workbench/gitlog_columns.go`
- `desktop/internal/workbench/filetree.go`
- `desktop/internal/workbench/layout_memory_installed_package_test.go`
- `shared/platform-feature-matrix/features/workbench-layout-memory.json`
