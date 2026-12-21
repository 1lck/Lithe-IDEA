# Agent 笔记：原生视图声明并校验包内依赖库

状态：已实现

## 先说结论

原生插件视图的入口库（entry library，即视图真正加载的那一个动态库）以前只能解析操作系统目录里的库，插件包内自带的动态库即使存在也加载不了。现在清单可以在 `nativeView.dependencies` 里声明入口库导入的包内库，宿主在授权和加载两处都逐个核对摘要，再把它们和入口映像放进同一个私有目录后加载；没有声明的导入不会解析到任何文件。Windows 还有一个连带约束：操作系统拒绝删除仍被映像节（image section，把文件映射成可执行代码后持有的内核对象）占用的文件，所以成功加载的快照目录会留到进程退出。

## 问题

- Windows 加载器只用 `LOAD_LIBRARY_SEARCH_SYSTEM32` 解析导入，入口库导入的包内库不在系统目录里，加载直接失败。
- 把包目录、应用目录或 PATH 加进搜索路径，会让未批准的字节被执行。
- 宿主把校验过的入口库复制到私有临时目录再加载，依赖库如果留在包里，同样解析不到。
- Windows 成功映射后无法删除快照目录：既有的清理路径会把它记成清理失败，让本次加载返回错误，之后每次加载都被拒绝。

## 决策

- 契约字段归 Core：`nativeView.dependencies` 是可选数组，每项是包内相对路径 `library` 和 64 位小写十六进制 `sha256`，最多 32 项，路径规则与入口库一致，且不得与入口库或彼此同名。旧 Core 遇到这个字段会拒绝清单，所以平台层不需要兼容旧清单。
- 准入（`pluginservice`）把声明的依赖当作加载内容的一部分：包内每个依赖文件的摘要必须仍与清单一致，否则按 `ErrPackageRead` 拒绝；声明列表变化即视为另一个视图，会话授权不延续。
- 加载器（`nativeplugin`）每次打开都重新校验依赖字节；需要映射新映像时，把校验过的依赖按导入文件名写进与入口映像相同的私有目录。
- Windows 用 `LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32` 加载入口映像：先查私有目录，再查系统目录，不查应用目录、PATH 和包目录。
- 映像永不从进程卸载，所以加载器记下每个已校验依赖占用的文件名。之后任何映像想用同名但不同摘要的文件都会被拒绝；Windows 上还会拒绝进程里已经映射着同名模块的名字。
- 映像缓存键包含入口库与全部依赖的路径和摘要，依赖字节不同就不会复用旧映像。
- Windows 上成功映射的映像所在的私有目录保留到进程退出，不再计入清理失败。

### 正确做法

- 新增依赖库时，在清单里声明它并让打包流程写入摘要；宿主会按导入文件名把它和入口映像放在一起。
- 平台层只做字节校验、暂存和调用系统加载器；声明规则、路径和摘要格式的校验留在 Core。

### 不要这样做

- 不要为了“能加载”把包目录、应用目录或 PATH 加进 Windows 的搜索标志：未批准的字节会被执行。
- 不要在宿主里重新实现依赖声明的校验规则：旧 Core 拒绝未知字段，平台层再写一份只会出现两套规则。
- 不要在成功映射后尝试删除快照目录：Windows 会拒绝，并让后续加载全部失败。

## 考虑过的备选方案

### 把包目录加入搜索路径

实现最简单，但包内任何同名文件都会被执行，而授权只覆盖了入口库一个文件。

### 只声明文件名、不校验摘要

省掉一次哈希，但依赖库被替换后宿主仍会加载新字节，授权范围就失效了。

### 假设同名模块不会被复用

Windows 的加载器在查目录之前先按文件名复用已加载模块，无法关闭。因此改为登记已校验的文件名并在冲突时拒绝，而不是假设不会发生。

## 后果

- 收益：插件可以带自己的依赖库运行；未声明的导入不会解析到文件。
- 代价：每次打开都要重新校验依赖字节；Windows 每次成功加载会留下一个私有目录直到进程退出，数量受映像上限约束；同名依赖文件被另一映像占用时该映像会被拒绝。
- 未声明的导入仍可能解析到本进程此前已批准加载的同名模块，这是系统加载器的行为，宿主无法关闭。
- 需要重新评估的触发条件：Core 契约字段变化、平台加载器更换、依赖数量上限调整。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/nativeplugin` 覆盖声明校验、摘要不符拒绝、同名冲突，以及 Windows 真实动态库的验收用例 `TestWindowsDeclaredDependency`（需要 MinGW）。
- `./scripts/desktop/desktop-go.sh test ./internal/pluginservice -run TestNativeInspectionPinsDeclaredDependencies` 覆盖准入阶段的依赖摘要核对。
- macOS 与 Linux 只验证了共享路径，没有在真机上验证依赖加载。

## 适用范围

- `desktop/internal/nativeplugin/loader.go`
- `desktop/internal/nativeplugin/loader_windows.go`
- `desktop/internal/nativeplugin/loader_unix.go`
- `desktop/internal/nativeplugin/nativeplugin.go`
- `desktop/internal/nativeplugin/dependency_windows_test.go`
- `desktop/internal/core/plugin_settings.go`
- `desktop/internal/pluginservice/native_admission.go`
- `desktop/internal/pluginview/native.go`
- `shared/platform-feature-matrix/features/plugin-native-views.json`
