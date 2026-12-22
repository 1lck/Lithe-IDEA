# Agent 笔记：原生视图库的签名、快照与运行时约束

状态：已实现

## 先说结论

原生插件视图靠 `dlopen` 加载插件自己的动态库，宿主和操作系统会各拦一次。macOS 的加固运行时要求应用签名带 `com.apple.security.cs.disable-library-validation`，否则所有 ad-hoc 或别团队签名的插件库都会被库验证拒绝；Linux 上如果临时目录挂了 `noexec`，校验通过的库也映射不成可执行内存。打包配置和加载器现在都处理了这两点，和以后是否改用 Developer ID 签名无关。

另外两条约束来自进程本身。Windows 不允许删除正在映射的 DLL，所以快照要留到进程结束，由以后的启动清理。用 Go 编译的插件库会抢走宿主的抢占信号，宿主在第一次调用库之后把自己的处理器放回去。

## 问题

- macOS 0.8.37 的 ad-hoc 签名包启用了加固运行时，但没有例外 entitlement。插件的 dylib 是 ad-hoc 签名，dyld 以“映射进程与被映射文件的 Team ID 不同”拒绝加载，界面只显示“无法运行原生视图”。哈希校验已经通过，失败发生在 `dlopen`。
- Linux 加载器把校验后的库快照写到 `os.TempDir()` 再 `dlopen`。`/tmp` 挂 `noexec` 时，即使摘要一致也无法映射。
- Windows 加载器映射快照后立即删除它，系统总是拒绝（`Access is denied`）。加载器把它当成清理失败，于是这次加载失败，之后的所有加载也被拒绝，任何原生模块都打不开。这个问题一直没有被常规测试发现，因为没有用例在 Windows 上真正映射过 DLL，模块工作流又不监听加载器的改动。
- Go 编译的插件库（`-buildmode=c-shared`）自带第二个 Go 运行时。它初始化时在整个进程范围安装 SIGURG 处理器，并且不转发。宿主的 Go 运行时靠这个信号抢占协程。处理器被换掉后，一个没有函数调用的循环就能拖住整个宿主的垃圾回收：macOS arm64 实测从 0.2 毫秒变成约 1 秒，也就是那个循环的全部时长。

## 决策

- macOS 打包经 `desktop/viva.toml` 的 `[mac] entitlements = "entitlements.macos.plist"` 统一带上 `com.apple.security.cs.disable-library-validation`。viva 对 ad-hoc 与 Developer ID 签名都会应用该文件，这个 entitlement 也允许公证。
- 加载器按平台列出快照根目录：macOS 与 Windows 只用系统临时目录；Linux 依次尝试 `os.TempDir()`、`$XDG_RUNTIME_DIR`、用户缓存目录下的 `lithe-native`，用 `statfs` 的 `ST_NOEXEC` 判断，落在 noexec 文件系统上的目录立即删除并换下一个。
- Windows 映射成功后保留快照并计入 `Retained`，不算失败。数量受镜像预算限制。启动时的后台任务只清理一小时以前的快照目录。目录名必须是 `lithe-native-` 加 `MkdirTemp` 生成的十进制数。目录须为空，或只含一个按小写摘要、随机十进制数和库扩展名命名的普通文件。仅凭前缀会误删其他临时目录。如果其他实例还在使用该库，系统会拒绝删除，宿主记录警告并在下次启动时再试。没有映射成功的快照仍然立即删除。
- 加载第一个库之前记下宿主的 SIGURG 处理器，每次挂载后比较，被换掉就放回去。必须在第一次调用库之后做：Go 库在自己的线程上初始化，`dlopen` 返回时可能还没装处理器，而任何对库的调用都会等初始化结束。Windows 的 Go 运行时不用信号抢占，不受影响。

### 正确做法

- 验证宿主抢占信号恢复时，用系统头文件读取 `SIGURG` 的回调、标志和逐个信号的屏蔽状态。`sigaction` 的存储缓冲区可能含有填充或没有使用的字节。直接比较整块内存，会把无关差异当作回调被替换或未恢复。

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

### 在 Windows 上用 POSIX 语义删除快照

原实现的退路就是它。系统对正在映射的镜像同样拒绝，所以已删除。

### 拒绝加载含 Go 运行时的库

能避开信号冲突，但会禁止用 Go 编写原生模块。放回处理器的代价由库自己承担：它的运行时收不到抢占信号，只在函数调用处抢占，相当于 `GODEBUG=asyncpreemptoff=1`。库内没有函数调用的长循环会拖住库自己的垃圾回收，不影响宿主。

## 后果

macOS 正式包和本地 ad-hoc 包都能加载原生插件库。Linux 在 `/tmp` 为 noexec 时会把快照放到用户运行时目录或缓存目录，多一次目录创建与清理，失败时按原顺序继续尝试。Windows 会在临时目录留下本次进程映射过的快照，由以后的启动清理。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/nativeplugin` 覆盖快照目录回退、全部根不可用时清理失败目录、过期快照的清理范围，以及 Go 库挂载后宿主处理器仍在（macOS、Linux）。`TestMappedSnapshotDoesNotBlockLaterLoads` 只在 Windows 上编译，用系统自带的 DLL 连续映射两次。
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
