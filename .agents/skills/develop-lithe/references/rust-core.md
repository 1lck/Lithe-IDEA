# Rust Core 编码、测试、CI 与注释规范

修改 `Lithe-core-rust` 的 Rust 代码或测试前遵守本页，并先阅读 Core 仓库根目录的 [CONTRIBUTING.md](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/CONTRIBUTING.md)（平台代码写法、平台测试放置、CI 主机声明与本地检查命令的唯一来源）。

## 一、代码

- 运行 `cargo fmt`，遵循所属 crate 和模块的约定。
- 保持共享结果的确定性、JSON envelope 和 C ABI 兼容。跨边界返回结构化失败，不得把不稳定的 Rust 实现细节暴露成契约错误码。
- 平台差异写成数据：路径比较、保留文件名、路径分隔符、权限位、参数转义等放进 `lithe-platform`，以 `Platform` 参数表达，生产代码传入本机平台。`cfg` 只用于必须调用操作系统接口的代码。

## 二、测试放在哪里

1. 命令、解析、校验、排序、取消或序列化行为变化时，在所属 crate 增加测试。接收 `Platform` 参数的规则，在同一个 crate 里对每个平台各测一次，不加 `cfg`，任何主机都会运行。
2. 结果取决于真实操作系统行为的测试（进程树、job object、权限位、batch 启动、可执行文件查找等），放进 `lithe-platform-tests`。不得在其他 crate 写只在 Windows 或 macOS 上编译的测试，也不得在测试里按系统切换预期结果。
3. 可以留在原 crate 的情况有三种：在 Linux 上也会运行、只借用 Unix 夹具的测试；只用 `cfg!` 把夹具改成本机格式的测试；必须启动本包可执行文件的集成测试。判定条件和现有例外以 `CONTRIBUTING.md` 为准。

## 三、CI 与本地检查

- Core 的 `Rust Core` 工作流只构建、检查和测试改动影响到的 crate（改动所在 crate 及其直接/间接依赖者）。macOS 和 Windows 只测试在 `Cargo.toml` 中声明了该主机的 crate；Draft PR 只运行 Linux。
- 提交 Core 改动前，在 Core 仓库根运行 `node scripts/rust-core/affected-crates.mjs`，查看 CI 会测试哪些 crate 并在本地运行它们的测试；再运行 `node scripts/rust-core/verify-platform-tests.mjs`，检查是否存在在所属 crate 的所有 CI 主机上都不会运行的测试。
- 改动涉及只在 Windows 上编译的代码而手边没有 Windows 时，按 `CONTRIBUTING.md` 运行针对 Windows 目标的 clippy，并在 PR 说明中标明未在 Windows 上运行测试。

## 四、Rust Core 注释规范

适用于 `Lithe-core-rust` `rust/crates/` 下每个 crate 的第一方代码（不适用于生成代码和第三方源码），由 Core 仓库的 `scripts/rust-core/verify-rust-core-comments.sh` 检查：

- 注释使用英文，并随行为更新。
- 每个生产模块以简短的 `//!` 说明职责或架构边界开头。
- 导出 API、共享请求/响应类型、核心领域类型和 C ABI 函数使用 `///`，说明所有权；`unsafe` 入口补充 `# Safety`；错误契约不明显时说明错误。
- 枚举、结构体、变体和字段名称不足以说明语义、允许值、单位、所有权或协议角色时，必须写文档注释（内部类型同样适用）。
- 实现内部用 `//` 解释不明显的兼容性、确定性、顺序、安全、性能或跨平台约束。
- 测试名和断言不足以说明意图时，补充场景、回归风险或保护边界。
- 不得为凑覆盖率复述赋值、声明或名称，不得给简单访问器和直接控制流机械加注释。
- Core 改动先在 `Lithe-core-rust` 仓库根运行 `scripts/rust-core/verify-rust-core-comments.sh`（传入 crate 目录名时 Rustdoc 只构建这些 crate，文本检查仍覆盖全部 crate），通过后再运行较慢的 Core 检查；内部类型的语义注释仍须人工复核。
