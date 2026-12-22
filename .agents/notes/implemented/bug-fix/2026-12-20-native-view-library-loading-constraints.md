# Agent 笔记：原生视图库的签名与临时目录约束

状态：已实现

## 先说结论

原生插件视图靠 `dlopen` 加载插件自己的动态库，宿主和操作系统会各拦一次。macOS 的加固运行时要求应用签名带 `com.apple.security.cs.disable-library-validation`，否则所有 ad-hoc 或别团队签名的插件库都会被库验证拒绝；Linux 上如果临时目录挂了 `noexec`，校验通过的库也映射不成可执行内存。打包配置和加载器现在都处理了这两点，和以后是否改用 Developer ID 签名无关。Windows 可能锁住已加载的动态库。宿主保留有效的回调地址，并把受锁的快照改名留待回收。

## 问题

- macOS 0.8.37 的 ad-hoc 签名包启用了加固运行时，但没有例外 entitlement。插件的 dylib 是 ad-hoc 签名，dyld 以“映射进程与被映射文件的 Team ID 不同”拒绝加载，界面只显示“无法运行原生视图”。哈希校验已经通过，失败发生在 `dlopen`。
- Linux 加载器把校验后的库快照写到 `os.TempDir()` 再 `dlopen`。`/tmp` 挂 `noexec` 时，即使摘要一致也无法映射。

- Windows 在 `LoadLibraryEx` 成功后仍可能拒绝普通删除和 POSIX 删除。把这一情况计作无法清理，会导致整个进程拒绝加载其他原生库。

## 决策

- macOS 打包经 `desktop/viva.toml` 的 `[mac] entitlements = "entitlements.macos.plist"` 统一带上 `com.apple.security.cs.disable-library-validation`。viva 对 ad-hoc 与 Developer ID 签名都会应用该文件，这个 entitlement 也允许公证。
- 加载器按平台列出快照根目录：macOS 与 Windows 只用系统临时目录；Linux 依次尝试 `os.TempDir()`、`$XDG_RUNTIME_DIR`、用户缓存目录下的 `lithe-native`，用 `statfs` 的 `ST_NOEXEC` 判断，落在 noexec 文件系统上的目录立即删除并换下一个。

- Windows 只对已成功映射且删除返回访问拒绝或共享冲突的文件尝试改名。使用同一临时根目录下的专用名称，禁止复制或覆盖。下次宿主首次暂存时，最多检查 128 个候选项，只删除名称匹配的普通文件。其他宿主仍在使用的文件留待再次回收。

### 正确做法

- 新增原生库视图或调整 macOS 签名方式时，保留这个 entitlement，并核对打包产物的 `codesign -d --entitlements`。
- Linux 新增快照位置时，让 `snapshotDir` 先验证可执行再写入镜像。

### 不要这样做

- 不要只对 ad-hoc 包加 entitlement 或只去掉 `--options runtime`。Developer ID 包同样受库验证约束，插件库也不会和应用同团队。
- 不要把 noexec 检查放到 `dlopen` 失败之后重试；镜像已经被摘要校验和失败缓存记录，应按目录先筛选。

## 考虑过的备选方案

### 加载成功后立即卸载 Windows 动态库

Viva 仍可能调用库中的函数，卸载会让保存的回调地址失效。仅忽略删除错误也无法回收快照。改名失败、校验失败或加载失败时仍走原来的错误处理。

### 给插件 dylib 签上与应用相同的证书

插件由不同作者构建和签名，无法要求同一团队；ad-hoc 签名本来就没有 Team ID。

### 在 Linux 上回退到当前目录或安装目录

当前目录不受控；安装目录是增量更新的只读基线，不能写入。

## 后果

macOS 正式包和本地 ad-hoc 包都能加载原生插件库。Linux 在 `/tmp` 为 noexec 时会把快照放到用户运行时目录或缓存目录，多一次目录创建与清理，失败时按原顺序继续尝试。Windows 暂存文件可能保留到后续进程加载原生库时。`DeferredSnapshots` 统计本进程改名成功的次数，文件不进入加载缓存，也不写入安装目录。

## 验证

- `./scripts/desktop/desktop-go.sh test ./internal/nativeplugin` 覆盖快照目录回退、全部根不可用时清理失败目录。
- 本地 `scripts/desktop/package-desktop.sh --ad-hoc-sign --format app` 后核对 `codesign --verify --deep --strict` 与 `codesign -d --entitlements :-`。
- Windows 上用 `./scripts/desktop/desktop-go.sh test -count=1 -run '^(TestRetireMappedSnapshot|TestTerminalExtrasLifecycle|TestFailedImageNotRestaged)$' ./internal/nativeplugin` 核对映射、冲突、占用与回收。
- Linux noexec 的真实挂载环境未在本机验证，需在 Linux 上用 noexec 挂载的 `TMPDIR` 复测。

## 适用范围

- `desktop/entitlements.macos.plist`
- `desktop/viva.toml`
- `desktop/internal/nativeplugin/loader.go`
- `desktop/internal/nativeplugin/loader_linux.go`
- `desktop/internal/nativeplugin/loader_darwin.go`
- `desktop/internal/nativeplugin/loader_windows.go`
