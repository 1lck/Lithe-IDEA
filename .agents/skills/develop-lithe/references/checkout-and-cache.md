# 检出与编译缓存复用

适用于本仓库和 `Lithe-core-rust` 仓库。编译产物只有留在同一个检出里，下一次编译才能增量复用（本仓库 `.artifacts/desktop` 约 5 GB，Core 的 `rust/target` 约 8–16 GB），因此默认在已有检出上切分支，只有已有检出都被占用时才新建工作树。

## 选择检出

开始修改前，按顺序选第一个可用的检出：

1. 主检出（仓库的原始克隆，不是工作树）空闲时，必须在主检出中从最新的 `origin/main` 切出新分支。
2. 主检出不空闲时，必须复用一个空闲的已有工作树，在其中从最新的 `origin/main` 切出新分支。
3. 主检出和所有已有工作树都不空闲时，才可以新建工作树。优先使用宿主指定的持久工作树目录。宿主未指定时默认用仓库根目录的 `.claude/worktrees/`，第一次编译前按下方“新工作树复制编译产物”处理。

一个检出空闲，必须同时满足两条：

- `git status --porcelain` 没有输出；
- 当前分支是 `main`，或该分支的 PR 已合入或已关闭（用 `gh pr list --head <分支> --state all` 确认）；处于分离 HEAD 时，`git branch -r --contains HEAD` 有输出。

选中检出后立即切出新分支。切出后它不再满足空闲条件，并行的任务不会选中同一个检出。

运行环境要求在隔离工作树中修改时（例如后台任务只允许在 `.claude/worktrees/` 下修改），跳过第 1 步，从第 2 步开始；进入已有工作树时传已有 `path`，不新建。

在已有检出中切分支后直接编译即可：Go 构建缓存、`.artifacts/desktop` 和 `rust/target` 都在原地增量复用，不需要复制或清理。

禁止做法：

- 在系统临时目录、会话临时目录（例如 `$CLAUDE_JOB_DIR/tmp`）或其他任务结束后会被丢弃的目录中克隆仓库、创建工作树或放置 Cargo 编译目录。
- 把 `CARGO_TARGET_DIR` 指向临时目录、私有目录或另一个检出的编译目录。在 Core 检出中直接运行 Cargo 时使用默认 `rust/target`；桌面构建脚本设置的 `.artifacts/desktop/lithe-core-rust/target` 保持不变。验证另一个 Rust 工具链、交叉编译目标或文档时也用同一个编译目录（Cargo 会按编译器与目标哈希并存产物）。
- 用 `git worktree remove --force` 或直接删目录移除工作树。只用 `git worktree remove`，移除前确认分支已推送或 PR 已合入。

## 全局缓存：所有检出共用

- 所有检出必须共用用户目录下的 Go 构建缓存（`go env GOCACHE`）、Go 模块缓存（`go env GOMODCACHE`）和 Cargo 的 `~/.cargo/registry`。
- 不得另设 `GOCACHE`、`GOMODCACHE`、`GOPATH` 或 `CARGO_HOME`，不得指向 `.artifacts`、系统临时目录或私有目录，也不得用复制代替共用。沙盒不允许写这些目录时申请更高权限；拿不到权限就停下来告知用户。
- 不得用 `go clean -cache`、`go clean -modcache` 或删除这些目录处理构建问题。Core 静态库变化后 Go 重编哪些包，由 `desktop-go.sh` 写进 cgo 参数的摘要决定。
- Go 构建缓存由 `scripts/desktop/desktop-go.sh` 自动修剪（每小时至多一次清理最久未用的 32 MiB 以上条目至合计 ≤ 16 GiB；开发和测试构建默认不生成 DWARF，开发版 Core 只保留行号表）。桌面端所有 `go` 命令必须经过 `desktop-go.sh` 运行；需要调试器看变量时设 `LITHE_DESKTOP_GO_DEBUG=1`。不得手动删缓存条目或关闭默认值（见 `.agents/notes/implemented/process/2026-12-02-bounded-go-build-cache-and-link-debuginfo.md`）。
- 新工作树第一次 Go 编译会重编 `desktop/` 下的包和所有 cgo 包（如 `runtime/cgo`、Viva 平台层），其余标准库与第三方依赖照常命中缓存，属正常现象。

## 新工作树复制编译产物

新工作树第一次编译前，能复制时必须先从已有检出复制编译目录，再编译：

- 只复制，不共用。在 macOS 用 APFS 克隆（`cp -cR`）复制，几乎不占额外磁盘；不得用符号链接、硬链接，或让两个检出指向同一个编译目录。
- 源检出正在编译时不得复制；结果异常时删掉复制来的目录重编，不手工修补。
- 不得复制运行时状态、用户数据、日志、插件安装和状态目录、LSP workspace 状态、测试报告和截图；`.artifacts/platform-feature-matrix/` 等报告在本工作树重新生成。

本仓库的 `.artifacts/desktop`：

- 前提：源检出和新工作树的 `PINNED_CORE_REVISION`（`scripts/desktop/build-desktop-core.sh`）、`desktop/go.mod` 固定的 Viva 版本、平台、架构和工具链都相同，且两边都未用 `LITHE_CORE_RUST_DIR` 指向本地 Core 检出。任一条件不满足则不复制，直接编译。
- 复制：`cp -cR <源检出>/.artifacts/desktop <新工作树>/.artifacts/`。
- 复制后照常运行 `scripts/desktop/build-desktop-core.sh`、`scripts/desktop/desktop-go.sh`，脚本的身份检查会自动只重编 Core 自身 crate。

`Lithe-core-rust` 的 `rust/target`：

- 复制：`cp -cR <源 Core 检出>/rust/target <新 Core 工作树>/rust/`。
- 第一次编译前必须在新工作树运行 `cargo clean --manifest-path rust/Cargo.toml --workspace`，只清 Core 自身 crate 产物，保留第三方依赖产物。工具链或 `Cargo.lock` 不同时也可复制，Cargo 只重编差异依赖。

## 新增缓存资源

新增或修改下载、解压、生成或缓存资源时，在[本地编译与运行资源](../../../../docs/development/local-build-resources.md)登记，写清路径、归属、生命周期和能否复制。

决策原因见 `.agents/notes/implemented/process/2026-11-18-reuse-checkouts-before-new-worktrees.md` 和 `.agents/notes/implemented/process/2026-11-16-worktree-cache-reuse-without-script.md`。
