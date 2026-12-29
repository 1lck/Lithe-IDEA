# Agent 笔记：同级构建根共用正在执行的版本探测并限制并发模型加载

状态：已实现

## 先说结论

一个工作区可以有多个独立构建根。它们同时查询同一条本机版本命令时，在工具链发现层和构建工具校验层都只启动一个进程，结果返回后立即移除记录。非静态构建模型加载复用既有上限 `buildModelLoadsAtOnce`（4），按项目使用 UI 线程同步 FIFO 队列调度，确保当前选中构建根优先进入首批。

## 问题

无根聚合 `pom.xml` 的多模块工作区会让每个同级模块成为独立构建根，启动时同时发起大量构建模型加载，并在三个位置放大并发：

1. 工具链版本探针 `toolchain.probePool` 以前按区分大小写的原始路径匹配，Windows 上不同层发现的同一程序可能因大小写差异无法合并。
2. 构建可执行文件校验 `workbench.probeBuildTool` 直接拉起子进程，绕开了 `probePool`，同时启动多份相同的 `java -version` 与 `mvn --version` 检查。
3. `loadTitleRunConfigs` 对全部同级构建根立即发起 `loadBuildModelWith`，同时启动大量重量级构建工具进程争夺 CPU、磁盘和本地仓库锁。

## 决策

1. **工具链版本探针（`toolchain.probePool`）**：保持最多 4 个并发本机进程。匹配前用 `filepath.Clean` 归一化路径，在 Windows 上（`runtime.GOOS == "windows"`）折叠大小写。
2. **构建工具版本探针（`workbench.buildToolProbePool`）**：同样管理 4 个共享槽位，按“归一化可执行路径 + 完整有序参数 + 归一化工作目录 + 规范化环境变量（Windows 折叠键名）”逐项匹配。排队等待槽位不消耗 `buildToolProbeTimeout`；发起方取消或 panic 时先收回进程并标记取消，存活等待方重新竞争。完成后立即移除记录，不跨请求缓存结果。
3. **非静态构建模型加载（`workbench.buildModelLoadLimiter`）**：每个项目对非静态 `ModelSource` 复用既有 `buildModelLoadsAtOnce`（4）上限，在 UI 线程同步 `enqueue()` 领取 FIFO 票据并在后台 goroutine 等待该票据。`finishBuildDetectionWith` 先调用选中构建根再调用 `loadTitleRunConfigs`，确保选中根严格优先加载而不受 goroutine 调度影响。等待阶段取消或停止直接退出，不启动构建工具且不泄漏槽位。静态模型旁路限流。

选择版本和判断安装是否有效仍由 Core 负责。

## 考虑过的备选方案

合并同级构建根会丢失各自的配置。跨请求长期缓存版本会让原路径下刚替换的工具继续显示旧值。只增加超时也无法减少瞬间启动的进程数。把限流放在工具链层无法避免 15 个完整 Maven 模型加载 JVM 同时启动。

## 后果

同一进程内 `toolchain.probePool` 和 `workbench.buildToolProbePool` 各自最多同时执行 4 条本机版本命令；单个项目最多同时执行 `buildModelLoadsAtOnce`（4）个非静态构建模型加载。不同慢命令可能互相等待。如果将来 `toolchain.probePool` 支持传入工作目录或环境变量，必须将它们纳入匹配键。

## 验证

- `scripts/desktop/desktop-go.sh test -race ./internal/toolchain -run '^Test(SiblingLoads|VersionProbe)'`
- `scripts/desktop/desktop-go.sh test -race ./internal/workbench -run '^Test(ProbeBuildTool|BuildModelLoad)'`

使用受控探针和合成清单统计实际并发与调用次数。真实 Windows 多模块 Maven 大项目启动和模型同步仍待原生复验。

## 适用范围

- `desktop/internal/toolchain/probe.go`
- `desktop/internal/toolchain/scan.go`
- `desktop/internal/toolchain/probe_concurrency_test.go`
- `desktop/internal/workbench/build_probe.go`
- `desktop/internal/workbench/build.go`
- `desktop/internal/workbench/build_probe_test.go`
- `desktop/internal/workbench/build_model_concurrency_test.go`
