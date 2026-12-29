# Agent 笔记：原生视图声明并校验包内依赖库

状态：已实现

## 先说结论

工具窗口和设置区域可以在 `nativeView.dependencies` 中声明随包提供的动态库。桌面端在授权和加载时逐个核对摘要，将入口和依赖放进同一个私有目录，进程内与独立进程共用这套校验和暂存逻辑。终端提供者继续拒绝依赖声明。系统如何解析导入仍取决于平台和库的链接参数。

## 问题

- Windows 加载器只用 `LOAD_LIBRARY_SEARCH_SYSTEM32` 解析导入，入口库导入的包内库不在系统目录里，加载直接失败。
- 把包目录、应用目录或 PATH 加进搜索路径，会让未批准的字节被执行。
- 宿主把校验过的入口库复制到私有临时目录再加载，依赖库如果留在包里，同样解析不到。
- Windows 拒绝删除仍被映射的文件，原有单文件回收标记无法描述含多个库的快照。

## 决策

- 契约字段归 Core：`nativeView.dependencies` 是可选数组，每项是包内相对路径 `library` 和 64 位小写十六进制 `sha256`，最多 32 项，路径规则与入口库一致，依赖不得指向入口本身。各依赖的文件名必须互不冲突。不同目录中的依赖可以与入口同名，因为入口在暂存时使用随机文件名。
- 准入（`pluginservice`）把声明的依赖当作加载内容的一部分：包内每个依赖文件的摘要必须仍与清单一致，否则按 `ErrPackageRead` 拒绝；声明列表变化即视为另一个视图，会话授权不延续。
- 加载器（`nativeplugin`）每次打开都重新校验依赖字节；需要映射新映像时，把校验过的依赖按导入文件名写进与入口映像相同的私有目录。
- Windows 用 `LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32` 加载入口映像：先查私有目录，再查系统目录，不查应用目录、PATH 和包目录。
- 进程内加载的映像不卸载，加载器记下每个已校验依赖占用的文件名。之后任何映像想用同名但不同摘要的文件都会被拒绝；Windows 上还会拒绝进程里已经映射着同名模块的名字。
- 映像缓存键包含入口库与全部依赖的路径和摘要，依赖字节不同就不会复用旧映像。
- Windows 上进程内成功映射的私有目录保留到进程退出。独立进程重启前还会核对缓存目录、文件清单和所有副本的摘要。只回收文件与标记匹配的过期快照，兼容旧版单库空标记。

### 正确做法

- 新增依赖库时，在清单里声明它并让打包流程写入摘要。使用与同目录布局匹配的链接参数，例如 macOS 的 `@loader_path` 或 Linux 的 `$ORIGIN`。
- 在 Core 维护清单契约，桌面端在使用系统 API 前检查目标平台路径、摘要、文件大小及冲突。

### 不要这样做

- 不要为了“能加载”把包目录、应用目录或 PATH 加进 Windows 的搜索标志：未批准的字节会被执行。
- 不要只按入口摘要复用独立进程的快照。复用时要检查包内原件和暂存副本，并拒绝目录内的额外文件。
- 不要在成功映射后尝试删除快照目录：Windows 会拒绝，并让后续加载全部失败。

## 考虑过的备选方案

### 把包目录加入搜索路径

实现最简单，但包内任何同名文件都会被执行，而授权只覆盖了入口库一个文件。

### 只声明文件名、不校验摘要

省掉一次哈希，但依赖库被替换后宿主仍会加载新字节，授权范围就失效了。

### 假设同名模块不会被复用

Windows 的加载器在查目录之前先按文件名复用已加载模块，无法关闭。因此改为登记已校验的文件名并在冲突时拒绝，而不是假设不会发生。

## 后果

- 插件可以带自己的依赖库运行，宿主只暂存清单中通过校验的文件。
- 每次打开都要重新校验依赖字节。进程内映像受加载预算限制，已占用的依赖名不能改用不同内容。
- 系统加载器仍可复用已加载的模块、解析系统库或遵循二进制内的搜索路径。声明校验不提供进程沙箱。
- 需要重新评估的触发条件：Core 契约字段变化、平台加载器更换、依赖数量上限调整。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/nativeplugin` 覆盖声明校验、摘要不符拒绝、同名冲突，以及 Windows 真实动态库的验收用例 `TestWindowsDeclaredDependency`（需要 MinGW）。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginservice -run TestNativeInspectionPinsDeclaredDependencies` 覆盖准入阶段的依赖摘要核对。
- `TestViewProcessDeclaredDependency` 在 macOS 实际加载调用了辅助库的入口，覆盖独立进程重启、源文件和副本变更、目录混入额外文件以及快照清理。Linux 和 Windows 的实测结果以 PR 记录为准。

## 适用范围

- `desktop/internal/nativeplugin/loader.go`
- `desktop/internal/nativeplugin/loader_windows.go`
- `desktop/internal/nativeplugin/loader_unix.go`
- `desktop/internal/nativeplugin/nativeplugin.go`
- `desktop/internal/nativeplugin/dependency_windows_test.go`
- `desktop/internal/nativeplugin/process_library.go`
- `desktop/internal/nativeplugin/process_dependency_test.go`
- `desktop/internal/core/plugin_settings.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/pluginview/native.go`
- `shared/platform-feature-matrix/features/plugin-native-views.json`
