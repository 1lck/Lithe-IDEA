# Agent 笔记：Windows 工作空间重定向与远程连接列表

状态：已实现

## 先说结论

Windows 安全工作空间的文件系统微过滤驱动（Minifilter，负责将读写重定向到虚拟卷）可能让正常的连接列表报符号链接循环。只有 `remoteconn.Read` 显式选择兼容读取，后续校验、保存和清理临时文件沿用同一策略。其他配置、插件、锁和工作区数据仍走原来的 `os.Root`。

## 问题

[#3503](https://github.com/1lck/Lithe-IDEA/issues/3503) 报告 Windows 10 的 aTrust 工作空间读取 `remote/connections.json` 时返回 `statat ...: too many levels of symbolic links`。工作台为保护未读到的旧配置，会禁止编辑；删除文件也不能排除父目录访问失败。

Go 在 Windows 上使用 `OBJ_DONT_REPARSE` 拒绝重解析。驱动请求重定向时可能得到 `STATUS_REPARSE_POINT_ENCOUNTERED`，最终表现为 `ELOOP`。创建已存在目录时，后续目录类型检查的失败还可能被最初的 `EEXIST` 掩盖。故障注入能验证这条错误路径，不能证明特定驱动版本的实际行为。

## 决策

连接列表仍由 Core 指定相对路径与大小上限。`configfile.CaptureWithMinifilterFallback` 将选择保存在快照中，不改变普通 `Capture` 的行为；验证、首次创建偏好根后的重开、发布和回读不得丢失这个选择。

Windows 适配器固定已打开的根目录，每次只相对父目录句柄处理一个分量。先禁止重解析；只有命中上述状态才在同一父句柄上重试同一分量，保留打开重解析点本身而不跟随的标志，核对实际句柄属性。遇到真实重解析点、路径歧义或无法确认类型时拒绝。已存在的目录需要核验其类型，不能全局忽略同名冲突。

### 正确做法

- 连接列表通过 `remoteconn.Read` 获取快照。保持原有字节冲突检查、权限复制、同目录独占临时文件及原子替换。删除仅用于单文件，改名只允许同目录操作。
- 其他调用方使用 `configfile.Capture` 或 `os.OpenRoot`。非 Windows 仍使用标准库受限目录操作。

### 不要这样做

- 不要在读取失败时把连接列表当作空白文档覆盖，也不要把任意权限错误解释成重定向。
- 不要先检查目录属性，再拼绝对路径执行修改。不要为连接列表实现递归清理或硬链接操作。

## 考虑过的备选方案

### 全局替换受限根目录

统一调用看似省事，却会把未经相应验证的行为扩展到插件安装、语言服务状态清理和用户工作区。这里仅解决已报告的连接列表读写问题。

### 先校验路径再调用普通文件 API

这种方式可以复用路径 API，但检查和实际操作之间目录可能已变化。采用句柄相对操作，不以字符串前缀或跨卷路径比较判定归属。

## 后果

- 连接列表无需改变存储位置、格式或界面。其他消费者不会自动获得兼容行为。
- 需要维护 Windows 单分量打开、同目录发布和错误映射；Go 标准库原生支持该类重定向时，应重新评估是否移除专用适配。
- 未经真实 aTrust 环境验证，不将故障注入写成产品验收通过。

## 验证

```bash
scripts/desktop/desktop-go.sh test -race -count=1 ./internal/nativeroot ./internal/configfile ./internal/remoteconn
```

Windows 运行 `TestWindowsMinifilterReparseLoopReadsAndWritesRegularFiles` 和 `TestWindowsMinifilterMkdirAllEExistWithLstatELOOP`，核对缺失、首次写入、覆盖、回读及已有目录。`TestWindowsSnapshotKeepsOpenedRootWhenAliasChanges` 与 `TestWindowsMinifilterFallbackRejectsJunctionsAndEscapes` 核对根目录身份和联接点拒绝。`TestMinifilterSnapshotPublication` 检查旧快照冲突及临时文件清理；`TestMinifilterSnapshotPreservesWindowsSecurity` 检查启用兼容策略后的文件权限，不强制注入驱动错误。

在 Windows 10 + aTrust 2.5.10.21 中另行确认远程连接页可编辑，首次保存、覆盖、重开、删除、再次保存均成功。

## 适用范围

- `desktop/internal/remoteconn/remoteconn.go`
- `desktop/internal/configfile/configfile.go`
- `desktop/internal/configfile/minifilter_test.go`
- `desktop/internal/configfile/metadata_windows_test.go`
- `desktop/internal/nativeroot/root.go`
- `desktop/internal/nativeroot/root_windows.go`
- `desktop/internal/nativeroot/root_test.go`
- `desktop/internal/nativeroot/root_windows_test.go`
