# 工作台性能基线

修改工作台窗口（`desktop/internal/workbench/**`）和 Agent 对话（`module/agent-manager/internal/agentchat/**`）中会影响启动、打开项目、项目树、搜索、控制台输出、Agent 对话或输入的代码时遵守本页。通用性能规则见 [Lithe 开发规范](../SKILL.md) 第四节；编辑器模块自己的基线见[编辑器性能基线](editor-performance.md)。本页路径都相对于仓库根目录。决策原因和被否方案见 `.agents/notes/implemented/testing/2026-12-04-workbench-performance-baseline.md`。

## 测什么

基准在 `desktop/internal/workbench/perf_bench_test.go`，Agent 对话的在 `module/agent-manager/internal/agentchat/stream_bench_test.go`，由同一个脚本运行。它们通过无头驱动（不打开窗口，直接向窗口发送输入并取回每一帧）和真实的 Rust Core 运行。每个基准是用户的一次操作加上显示结果的那一帧。

| 基准 | 一次迭代 | 规模 |
| --- | --- | --- |
| `BenchmarkWorkbenchStartup/welcome` | 创建窗口（读设置、向 Core 取布局）并画出欢迎页第一帧 | — |
| `BenchmarkWorkbenchOpenProject/tree` | 选择文件夹到画出已列出根目录的那一帧 | 1000、20000 个文件 |
| `BenchmarkWorkbenchTreeExpand/folder100` | 展开再收起一个含 100 个文件的文件夹，各含一帧 | 树中已加载 1000、20000 行 |
| `BenchmarkWorkbenchTreeSelect/click` | 点击一行并画一帧 | 同上 |
| `BenchmarkWorkbenchTreeScroll/wheel` | 滚轮滚动一步并画一帧 | 同上 |
| `BenchmarkWorkbenchSearch/warm` | 索引就绪时，从查询到第一页结果 | 1000、20000 个文件 |
| `BenchmarkWorkbenchSearch/cold` | 先重建索引，再到第一页结果 | 同上 |
| `BenchmarkWorkbenchOutputAppend/line` | 运行控制台收到一行：Core 解码、加入缓冲、画一帧 | 控制台为空、已满 4000 行 |
| `BenchmarkWorkbenchOutputAppend/64KiB` | 同上，一次收到 64 KiB | 同上 |
| `BenchmarkWorkbenchOutputScroll/wheel` | 在已满的控制台上滚动一步并画一帧 | 4000 行 |
| `BenchmarkWorkbenchAgentStream/delta` | Agent 回复的一个片段到达并画一帧 | 对话已有 10、400 轮 |
| `BenchmarkWorkbenchTypeLayers/window`、`/workbench`、`/console`、`/output` | 同样按一次键，窗口里依次为：只有编辑器、完整工作台、加上已满 4000 行的运行控制台、每次按键前控制台再收到一行。额外报告派发、绘制、发布三段耗时，前面按键的后台结果另外引起的帧数和耗时（`late-*`），以及单次按键 P95 | 100 KiB、10 MiB |
| `BenchmarkWorkbenchType/plain`、`/breakpoint`、`/breakpointBelow`、`/breakpointEnd` | 在经窗口打开的文件里按一次键并画一帧。后三项的文件里有一个断点，分别在输入行上方、下方 10 行和文件最后一行 | 100 KiB、10 MiB |

基线测不到以下内容，涉及它们的结论必须另行在打包后的应用上测量，并在 PR 说明中标明：

- 进程启动、加载可执行文件和字体、创建原生窗口、GPU 提交。桌面端在构建时静态链接 Core。
- Git：夹具用内存里的固定答案代替 `git status`。
- 语言服务器、插件后端和真实 Agent 进程。
- 常驻内存。超大文件的常驻内存另由 `BenchmarkLargeDocumentOpen` 测量，见[超大文件](#超大文件)。

## 何时必须运行

- 改动影响上表任一场景的代码时，必须在同一台机器上分别运行改动前和改动后的基线，并把对比写进 PR 说明。只改注释或文档时不需要运行。
- 基线不是 CI 必跑项。CI 只检查脚本语法、ShellCheck 和报告生成器的测试，不运行基准。
- 超出预算只报告，不让脚本失败。PR 说明必须逐项解释改动新引入的超预算结果；已有的超预算结果不要求在同一个 PR 中修复。

## 预算

预算在 `desktop/benchmarks/workbench-budgets.json`，每条带理由（`why`）。预算是目标，不是现状：按 120 Hz 的一帧（8.3 ms）和“操作成本不随数据总量增长”制定，现状超出的条目就是待优化清单。

- 耗时上限（`nsMax`）只在参考机（当前为 Apple M4）上判定。
- 分配字节上限（`bytesMax`）和规模比（`scaleMax`）在任何机器上都判定。规模比是同一场景大规模结果除以小规模结果，用来发现与数据总量成正比的工作。
- 不得为了让报告变好而上调预算、删除场景或缩小规模。确需调整预算时单独提交，并在预算的 `why` 和 PR 说明中写明原因与数据。

## 运行

```bash
# 改动前：在改动前的提交上运行一次，保存输出
scripts/desktop/perf/workbench-bench.sh run --count 6 --out .artifacts/workbench-perf/before.txt

# 改动后：运行并对比，报告里会带上相对改动前的变化
scripts/desktop/perf/workbench-bench.sh run --count 6 --out .artifacts/workbench-perf/after.txt \
  --base .artifacts/workbench-perf/before.txt

# 用 Viva perfhistory 比较耗时中位数和最大分配次数
scripts/desktop/perf/workbench-bench.sh compare .artifacts/workbench-perf/before.txt .artifacts/workbench-perf/after.txt

# 只跑相关的场景
scripts/desktop/perf/workbench-bench.sh run --bench '^BenchmarkWorkbenchTree' --count 6
```

- 默认 `--count 1 --benchtime 200ms`，用于迭代。写进 PR 的前后对比使用 `--count 6`。
- `run`、`record`、`compare` 与 `report` 会检查原始输出，若包含 `--- FAIL`、`FAIL`、`panic:` 或缺失/不一致的 `ns/op` 样本（即使 Go 进程退出码为 0），脚本会直接失败并保留原始输出供排查；单纯超出预算仍只报告不失败。如历史归档前手动核对原始输出，应确认每个场景都有 6 行有效的 `ns/op` 结果且无 `--- FAIL`。`report` 与 `compare` 对分配次数采用不同的统计方式，见[读报告](editor-performance.md#读报告)。
- 基准链接 Rust Core 的 release 构建，也就是打包后的应用使用的那一份；脚本通过 `scripts/desktop/desktop-go.sh` 运行并设置 `LITHE_DESKTOP_CORE_PROFILE=release`，这份 Core 还没有编译时会先编译（第一次约几分钟）。不要用 `desktop-go.sh test -bench` 直接得到的数字与基线比较：它默认链接未优化的开发构建，经过 Core 的场景会慢数倍。
- 运行期间不要编译或运行其他程序。同一批基准在 1 分钟负载约 13 的机器上，结果比负载约 5 时高出 1 到 2 倍。
- 输出写在 `.artifacts/workbench-perf/`，只属于这次运行，不跨工作树复用。

## 超大文件

`BenchmarkLargeDocumentOpen` 打开一份 UTF-8 日志，跳看 20 处，再关闭。它报告首帧耗时、打开期间的 RSS 峰值、打开后的 RSS，以及打开、浏览、关闭后的存活堆，全部是相对打开前的增量。它要写同等大小的文件，不属于工作台基线，也没有预算。macOS 会把进程已归还的页继续计入 RSS，所以每个进程只有第一次打开报告 RSS。要多个 RSS 样本，就分开运行多个进程，再合并输出：

```bash
out=.artifacts/workbench-perf
for size in 16MiB 100MiB 1GiB; do
  for i in 1 2 3 4 5 6; do
    scripts/desktop/perf/workbench-bench.sh run --bench '^BenchmarkLargeDocumentOpen$' \
      --large-bytes "$size" --benchtime 1x --out "$out/large-$size-$i.txt"
  done
  cat "$out/large-$size"-[1-6].txt > "$out/large-$size.txt"
  scripts/desktop/perf/workbench-bench.sh report "$out/large-$size.txt" --count 6
done
```

## 历史记录

```bash
scripts/desktop/perf/workbench-bench.sh record --machine m4-mbp --kind physical
```

- `record` 用 `--count 6 --benchtime 500ms` 运行，并追加到 `desktop/benchmarks/workbench-history/<machine>.jsonl`。这个文件随仓库提交。
- 只在空闲机器上记录。1 分钟负载超过 CPU 核数的四分之一时，脚本拒绝记录；`--force` 跳过检查，只在确认机器空闲时使用。
- 同一个历史文件只记录同一台机器、同一种 `kind`。

## 新增基准

- 命名为 `BenchmarkWorkbench<场景>/<变体>/<规模>`。规模放在最后，写成字节大小（`100KiB`，由 `editorperf.Size.Name` 给出）或“数字加小写单位”（`20000rows`、`400turns`）；同一场景的各个规模必须用同一个单位，报告才会计算规模比。
- 输入由基准自己生成，不读仓库外的文件、不下载；不得依赖真实插件，Agent 和插件只用测试内联的合成数据（见 [Lithe 开发规范](../SKILL.md) 第三节“插件归属与宿主零依赖”）。
- 一个计时迭代必须是用户可感知的一次完整操作，并让状态在迭代之间保持不变：追加的内容要在停表后还原，展开的文件夹要收起。
- 无头驱动的输入方法（`Click`、`Type`、`Key`、`Scroll`）处理事件后会像窗口一样自己重绘，这类基准不要再多画一帧；只有不经输入改变状态时（例如输出或 Agent 片段到达）才调用 `Paint`。
- 进入计时循环前等后台工作结束，并先画一帧，避免首帧的一次性开销被平摊进每次迭代。所有等待使用夹具的 `await`，它有明确的截止时间。
- 新基准必须先确认它走到了要测的代码：结果与预期不符时用 `-cpuprofile` 查看，不要直接接受。第一版“带断点输入”基准把光标放在文件开头，断点重定位因一处缺陷被跳过，结果与无断点完全相同；把编辑位置移到第 2000 行后才测到真实开销。
- 新增基准必须在 `workbench-budgets.json` 中有匹配的预算，并写 `why`。预算文件由 `node --test scripts/desktop/perf/editor-perf-report.test.mjs` 校验。

## 脚本结构

`scripts/desktop/perf/perf-bench-lib.sh` 是编辑器基线和工作台基线共用的 `run`、`record`、`compare`、`report` 实现；`editor-bench.sh` 和 `workbench-bench.sh` 只声明各自的包、预算文件、输出目录和历史目录。报告由 `editor-perf-report.mjs` 生成，两套基线共用。
