# Agent 笔记：原生视图库的签名、快照与运行时约束

状态：已实现

## 先说结论

原生插件视图靠 `dlopen` 加载插件自己的动态库，宿主和操作系统会各拦一次。macOS 的加固运行时要求应用签名带 `com.apple.security.cs.disable-library-validation`，否则所有 ad-hoc 或别团队签名的插件库都会被库验证拒绝；Linux 上如果临时目录挂了 `noexec`，校验通过的库也映射不成可执行内存。打包配置和加载器现在都处理了这两点，和以后是否改用 Developer ID 签名无关。

另外两条约束来自进程本身。Windows 不允许删除正在映射的 DLL，所以快照留在 Lithe 专用的用户缓存中。下次启动只回收带有匹配标记的过期快照，旧版的共享临时目录不再扫描。用 Go 编译的插件库会抢走宿主的抢占信号，宿主在第一次调用库之后把自己的处理器放回去。

## 问题

- macOS 0.8.37 的 ad-hoc 签名包启用了加固运行时，但没有例外 entitlement。插件的 dylib 是 ad-hoc 签名，dyld 以“映射进程与被映射文件的 Team ID 不同”拒绝加载，界面只显示“无法运行原生视图”。哈希校验已经通过，失败发生在 `dlopen`。
- Linux 加载器把校验后的库快照写到 `os.TempDir()` 再 `dlopen`。`/tmp` 挂 `noexec` 时，即使摘要一致也无法映射。
- Windows 加载器映射快照后立即删除它，系统总是拒绝（`Access is denied`）。加载器把它当成清理失败，于是这次加载失败，之后的所有加载也被拒绝，任何原生模块都打不开。这个问题一直没有被常规测试发现，因为没有用例在 Windows 上真正映射过 DLL，模块工作流又不监听加载器的改动。
- Go 编译的插件库（`-buildmode=c-shared`）自带第二个 Go 运行时。它初始化时在整个进程范围安装 SIGURG 处理器，并且不转发。宿主的 Go 运行时靠这个信号抢占协程。处理器被换掉后，一个没有函数调用的循环就能拖住整个宿主的垃圾回收：macOS arm64 实测从 0.2 毫秒变成约 1 秒，也就是那个循环的全部时长。

## 决策

- macOS 打包经 `desktop/viva.toml` 的 `[mac] entitlements = "entitlements.macos.plist"` 统一带上 `com.apple.security.cs.disable-library-validation`。viva 对 ad-hoc 与 Developer ID 签名都会应用该文件，这个 entitlement 也允许公证。
- 加载器按平台列出快照根目录：macOS 用系统临时目录，Windows 用 `os.UserCacheDir()` 下的 `Lithe/native-snapshots`。Linux 依次尝试 `os.TempDir()`、`$XDG_RUNTIME_DIR`、用户缓存目录下的 `lithe-native`，用 `statfs` 的 `ST_NOEXEC` 判断，落在 noexec 文件系统上的目录立即删除并换下一个。
- Windows 在核对库摘要后、映射前，独占创建名为 `<完整 DLL 文件名>.lithe-snapshot` 的空文件。该标记用来辨认加载器留下的文件。映射失败时立即清理，成功后保留快照并计入 `Retained`，数量受镜像预算限制。
- 启动时的后台任务只回收专用缓存中超过一小时的 `lithe-native-<十进制数>` 目录。里面必须只有一个以小写摘要和随机十进制数命名的 DLL 和对应的零字节标记，两者都必须是普通文件。空目录、链接、标记不匹配或混有其他文件的目录均保留。先删除 DLL，再删除标记。若另一个进程仍映射该库，系统会拒绝删除，宿主记录警告，保留标记供下次启动重试。
- 加载第一个库之前记下宿主的 SIGURG 处理器，每次挂载后比较，被换掉就放回去。必须在第一次调用库之后做：Go 库在自己的线程上初始化，`dlopen` 返回时可能还没装处理器，而任何对库的调用都会等初始化结束。Windows 的 Go 运行时不用信号抢占，不受影响。

### 正确做法

- 验证宿主抢占信号恢复时，每次在有超时限制的新进程内加载测试库。同进程重复打开相同内容会命中镜像缓存，库不会重新初始化。用系统头文件读取 `SIGURG` 的回调、标志和逐个信号的屏蔽状态。`sigaction` 的存储缓冲区可能含有填充或没有使用的字节。直接比较整块内存，会把无关差异当作回调被替换或未恢复。

- 新增原生库视图或调整 macOS 签名方式时，保留这个 entitlement，并核对打包产物的 `codesign -d --entitlements`。
- Linux 新增快照位置时，让 `snapshotDir` 先验证可执行再写入镜像。
- 修改加载器时，同时看 `native-modules` 工作流在 Windows 上的结果。它现在也监听 `desktop/internal/nativeplugin/**`。
- 新增调用库的入口时，经 `mount` 进行第一次调用。

### 不要这样做

- 不要只对 ad-hoc 包加 entitlement 或只去掉 `--options runtime`。Developer ID 包同样受库验证约束，插件库也不会和应用同团队。
- 不要把 noexec 检查放到 `dlopen` 失败之后重试；镜像已经被摘要校验和失败缓存记录，应按目录先筛选。

## 考虑过的备选方案

### 给插件 dylib 签上与应用相同的证书

插件由不同作者构建和签名，无法要求同一团队；ad-hoc 签名本来就没有 Team ID。

### 在 Linux 上回退到当前目录或安装目录

当前目录不受控；安装目录是增量更新的只读基线，不能写入。

### 在共享临时目录按名称回收

日期也能匹配随机十进制数，完整的文件名格式同样不能证明文件归属。专用缓存让回收只处理加载器自己的目录，标记再限定到当时创建的那个文件名。

### 在 Windows 上用 POSIX 语义删除快照

原实现的退路就是它。系统对正在映射的镜像同样拒绝，所以已删除。

### 拒绝加载含 Go 运行时的库

能避开信号冲突，但会禁止用 Go 编写原生模块。放回处理器的代价由库自己承担：它的运行时收不到抢占信号，只在函数调用处抢占，相当于 `GODEBUG=asyncpreemptoff=1`。库内没有函数调用的长循环会拖住库自己的垃圾回收，不影响宿主。

## 后果

macOS 正式包和本地 ad-hoc 包都能加载原生插件库。Linux 在 `/tmp` 为 noexec 时会把快照放到用户运行时目录或缓存目录，多一次目录创建与清理，失败时按原顺序继续尝试。Windows 的快照和标记都在用户缓存中，不写入安装目录，不影响签名和增量补丁。旧版在系统临时目录留下的快照和中断写入时缺少标记的文件可能继续占用空间。声明依赖的视图把全部暂存文件记进标记，再由后续启动一并回收，见[原生视图声明并校验包内依赖库](../feature/2026-12-21-native-view-declared-dependencies.md)。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/nativeplugin` 覆盖快照目录回退、全部根不可用时清理失败目录、过期快照的清理范围，以及 Go 库挂载后宿主处理器仍在（macOS、Linux）。`TestMappedSnapshotDoesNotBlockLaterLoads` 只在 Windows 上编译，用系统自带的 DLL 连续映射两次并检查占用时保留标记。
- `./scripts/desktop/desktop-go.sh test -count=2 -run '^TestGoLibraryDoesNotTakeHostPreemption$' ./internal/nativeplugin` 验证同一测试进程内重复执行。
- `./scripts/desktop/verify/verify-runtime-bundle-immutability.sh` 登记的 `TestSnapshotsLeaveInstalledPackageUnchanged` 比较安装目录的文件清单，并在 Windows 检查启动清理不触及共享临时目录。
- 本地 `scripts/desktop/package-desktop.sh --ad-hoc-sign --format app` 后核对 `codesign --verify --deep --strict` 与 `codesign -d --entitlements :-`。
- Linux noexec 的真实挂载环境未在本机验证，需在 Linux 上用 noexec 挂载的 `TMPDIR` 复测。

## 适用范围

- `desktop/entitlements.macos.plist`
- `desktop/viva.toml`
- `desktop/internal/nativeplugin/loader.go`
- `desktop/internal/nativeplugin/loader_linux.go`
- `desktop/internal/nativeplugin/loader_darwin.go`
- `desktop/internal/nativeplugin/loader_windows.go`
- `desktop/internal/nativeplugin/loader_unix.go`
- `desktop/internal/nativeplugin/preempt_unix.go`
- `desktop/internal/workbench/plugin_delta.go`
- `.github/workflows/native-modules.yml`
