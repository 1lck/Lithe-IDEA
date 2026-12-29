# Agent 笔记：Go 编译缓存设上限，开发构建默认不带调试信息

状态：已实现

## 先说结论

AI 反复修改桌面端并跑测试，会让所有检出共用的 Go 编译缓存每天多出几十 GB，2026-12-02 已经涨到 253 GB，磁盘只剩 23 GB 可用。
现在 `scripts/desktop/desktop-go.sh` 每次运行前会修剪缓存：32 MiB 以上的大条目合计超过 16 GiB 时，删掉最久没用过的那些。
同时，开发和测试构建默认不生成 DWARF（Debugging With Attributed Record Formats，调试器用来显示变量和源码的信息），开发版 Rust Core 只保留行号表。
改一行 workbench 后，编译 app 从约 30 秒降到约 7.4 秒，编译测试从约 47 秒降到约 18 秒。需要用 Delve 或 LLDB 调试时设 `LITHE_DESKTOP_GO_DEBUG=1`。

## 问题

Go 以包为编译单元，把每个包的编译结果按内容存进 `go env GOCACHE`。`internal/workbench` 有约 24.5 万行代码、9.8 万行测试代码。
它和测试一起编译出来的包文件约 490 MB。任何检出只要改了 workbench 再跑测试，缓存里就多一份新的。
Go 自己只删除 5 天没用过的条目，所以缓存会把 5 天内的每一次修改都留下来。
2026-12-02 的缓存里有 460 个 100 MB 以上的条目，合计 210 GB，抽查全部是 workbench。12-01 一天就新增 72 GB。

链接也慢。开发版 Core 静态库带完整调试信息，约 850 MB。macOS 上 Go 外部链接保留 DWARF 时，要用 `dsymutil` 处理这份调试信息。
每次链接约 22–26 秒，每个测试二进制也要链接一次。workbench 本身只编译约 6.4 秒，真正的大头是链接。

## 决策

### 缓存按大小上限修剪

`desktop-go.sh` 运行任何 go 命令前，先调用 `scripts/desktop/trim-go-build-cache.mjs`：

- 只处理 32 MiB 以上的输出文件（文件名是 64 位十六进制加 `-d`）。小条目仍由 Go 自己按 5 天规则清理。
- 这些大条目按最后使用时间从新到旧保留，合计超过 16 GiB 后，删除更旧的。Go 每次使用条目时会更新修改时间（至多一小时一次），所以修改时间就是最后使用时间。
- 一小时内用过的条目永远不删，避免影响并行的构建。
- 一小时最多运行一次，上次运行时间记在缓存目录的 `lithe-large-entry-trim.txt`。
- CI（`CI=true`）和 `LITHE_GO_CACHE_TRIM=0` 时不运行。`LITHE_GO_CACHE_LARGE_BUDGET_GB` 可以调整上限。
- 没有 Node.js 或修剪失败时，只打印一行提示，不影响 go 命令。

删掉的输出文件对 Go 来说就是一次普通的缓存未命中：Go 发现文件不存在，重新编译这个包。缓存位置不变，所有检出仍然共用同一份。

### 开发构建默认不带调试信息

`desktop-go.sh` 直接运行 go 命令时，往 `GOFLAGS` 里加 `-ldflags=-w -gcflags=all=-dwarf=false`。

- 链接时不再处理 DWARF，`dsymutil` 不再运行。
- 编译时不生成 DWARF，workbench 带测试的缓存条目从约 490 MB 降到约 336 MB。
- panic 和堆栈仍然有文件名和行号，因为这些信息在 Go 的符号表里，不在 DWARF 里。
- `GOFLAGS` 里或命令行上已经给了 `-ldflags`、`-gcflags` 时，以调用方给的为准。
- `--exec` 模式不加这些参数。发版打包走 `--exec` 调用 Viva 的打包器，由打包器自己决定参数。

`build-desktop-core.sh` 默认设置 `CARGO_PROFILE_DEV_DEBUG=line-tables-only`，开发版 Core 静态库从约 850 MB 降到约 520 MB。
这个值写进 `identity.txt`，切换后会重新暂存 Core。release Core 不受影响。

### 正确做法

- 需要在调试器里看变量时，运行 `LITHE_DESKTOP_GO_DEBUG=1 scripts/desktop/desktop-go.sh build ...`。这会同时让 Core 以完整调试信息重新编译。
- 磁盘紧张时，可以先设小一点的 `LITHE_GO_CACHE_LARGE_BUDGET_GB`，再运行一次 `node scripts/desktop/trim-go-build-cache.mjs "$(go env GOCACHE)" --force`。

### 不要这样做

- 不要用 `go clean -cache` 或删除整个缓存目录来腾空间。缓存属于所有检出，全清会让每个检出都从零编译。
- 不要为了“缓存干净”给某个检出另设 `GOCACHE`。这样每个检出各存一份，占用只会更多。
- 不要绕过 `desktop-go.sh` 直接跑 `go test ./internal/workbench`。那样既没有修剪，也会重新生成带 DWARF 的大条目。

## 考虑过的备选方案

### 只拆分 workbench 包（#2587）

拆包能让每次修改只重编一小块，从根上减少编译时间和每次修改产生的缓存。
但测量发现大头是链接，拆包省不掉；而且拆包要分多期做完。拆包仍然在 #2587 里继续做，本次改动先解决眼前的磁盘和链接问题。

### 定期 `go clean -cache`

最简单，但会删掉所有检出共用的标准库、依赖和 cgo 包编译结果，之后每个检出第一次编译都很慢。按大小修剪只删最占空间又最久没用的条目。

### 按时间修剪（例如删除一天没用过的大条目）

规则简单，但一天内的新增就可能有 70 GB，挡不住短时间的大量修改。按大小上限修剪能直接限制占用。

### 保留 DWARF，只给 Core 去调试信息

Core 改用 `debug=0` 后，链接仍需约 10 秒，因为 Go 自己的 DWARF 还要经过 `dsymutil`；只有 `-w` 才能降到约 2.5 秒。

## 后果

- 收益：改一行 workbench 后，编译 app 约 30 秒 → 约 7.4 秒，编译测试约 47 秒 → 约 18 秒（2026-12-02，Apple Silicon，同一检出前后对比）。
- 收益：第一次修剪删除了 512 个条目、约 191 GiB，编译缓存从 253 GB 降到 63 GB。之后 32 MiB 以上条目合计不超过约 16 GiB（加上一小时内用过的）。
- 收益：开发版 Core 静态库每个检出少约 330 MB。
- 代价：默认构建不能用调试器看变量，要用 `LITHE_DESKTOP_GO_DEBUG=1` 重新编译。切换时 Core 和 Go 包都要重编一次。
- 代价：其他检出在超过上限后被删掉的 workbench 条目，下次使用时要重新编译（约 6–20 秒）。
- 重新评估：#2587 拆包完成后，单个条目会明显变小，32 MiB 门槛和 16 GiB 上限需要按新的条目大小重新测量。

## 验证

- `node --test scripts/desktop/trim-go-build-cache.test.mjs`
- `node --test scripts/desktop/desktop-core-cache.test.mjs`
- `scripts/desktop/desktop-go.sh env GOFLAGS` 应输出 `-ldflags=-w -gcflags=all=-dwarf=false`。

## 适用范围

- `scripts/desktop/desktop-go.sh`
- `scripts/desktop/trim-go-build-cache.mjs`
- `scripts/desktop/build-desktop-core.sh`
