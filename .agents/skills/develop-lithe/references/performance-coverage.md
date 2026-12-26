# 性能基线的覆盖

升级依赖的 PR（`dependency-bench.mjs`）和每次发版（`release-bench.mjs`）共用一份场景清单 [dependency-scenarios.mjs](../../../../scripts/desktop/perf/dependency-scenarios.mjs)。不在清单里的路径变慢，两者都发现不了。流程与判定见 [CI 与构建](../../../../docs/ci-builds.md)。

## 什么时候必须补

| 改动 | 补什么 |
| --- | --- |
| 新窗口、设置页、工具窗口、面板 | 装满数据后的整帧绘制；能滚动的再补滚动 |
| 新列表、树、表格 | 1000 行以上的绘制与滚动 |
| 输入、拖动等高频交互 | 一次交互从事件到画完的一帧 |
| 界面会反复调用的 Core 命令 | 在 `BenchmarkCoreCommand` 加一项，经桌面桥接调用 |
| 性能或内存缺陷修复 | 修复前能明显看出差别的场景 |

不需要补：一次性对话框、纯文案或样式调整、已有场景已经覆盖的路径。在 PR 的“性能”一行写明理由和对应场景名。

## 怎么补

1. 先找最接近的现有基准，扩展它的子项，不另写一套夹具：
   - 编辑器：`desktop/internal/editorview/perf_bench_test.go`
   - 工作台：`desktop/internal/workbench/perf_bench_test.go`、`git_panels_bench_test.go`
   - 设置窗口与 AI 窗口：各包的 `page_bench_test.go`
   - Core 命令：`desktop/internal/core/commands_bench_test.go`
   - 终端：`module/terminal-motty/internal/term`
2. 数据由基准合成，规模写进子项名，如 `1000changes`。不联网、不读仓库外的文件、不依赖真实插件。
3. 计时前断言画面或结果确实有内容，滚动要断言画面变了。空页面也能跑出漂亮的数字。
4. 用 `b.Loop()` 和 `b.ReportAllocs()`，准备工作放在循环外。基准受产品默认上限影响时显式设置上限。
5. 把完整名称加进场景清单，更新 `dependency-bench.test.mjs` 里的数量。编辑器和工作台基线（`BenchmarkEditor*`、`BenchmarkWorkbench*`）还要加预算。基准所在的包不在 `dependency-bench.mjs` 的包列表里时一并加上。
6. 用 release Core 连跑六轮，确认都成功、分配次数稳定：

   ```bash
   LITHE_DESKTOP_CORE_PROFILE=release scripts/desktop/desktop-go.sh test -run '^$' \
     -bench '^BenchmarkCoreCommand$' -benchmem -count 6 -benchtime 200ms ./internal/core
   ```

不得为了让对比通过而删场景、缩小规模或放宽门限。场景改名或改规模会失去与上一版的可比性，确有必要时在 PR 说明。

## 尚未覆盖

清单见 [CI 与构建](../../../../docs/ci-builds.md)的“尚未覆盖”。改到这些范围时优先补上，并同步删掉对应条目。
