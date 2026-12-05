# Agent 笔记：跳转到实现在没有别处可去时打开声明

状态：已实现

## 先说结论

Go to Implementation 的答复里没有别处可去时，改为打开光标下符号的声明。是否回退由 Core 的 `lsp.implementationOrDeclaration` 判断，宿主只负责再发一次定义请求。

## 问题

光标停在类头里的父类型上（例如 `class Dog extends Animal` 的 `Animal`）执行 Go to Implementation，语言服务器把当前这个类当作 `Animal` 的实现返回，目标落在光标所在的同一行。编辑器跳到同一行的另一列，看起来没有反应。没有任何实现时只提示“未找到实现”，用户也到不了声明。见 #2639。

## 决策

Core 收到光标位置和实现列表后给出一个动作：列表为空，或者每个实现都与光标在同一文件、同一行且不包含光标，就回答 `declaration`；否则回答 `implementations`。

宿主收到 `declaration` 后在同一位置请求定义，并把实现答复挂在这次请求上：

- 定义指向别处：打开定义。
- 光标已经在声明上（沿用 `lsp.declarationOrUsages` 的判断）、定义为空或请求失败：按原来的实现答复呈现，即提示未找到实现或跳到实现。

宿主调用 Core 失败时记录 `editor_implementation_or_declaration` 并按原实现答复呈现，不阻断跳转。

## 考虑过的备选方案

在宿主里直接比较行号：这是两端都要用的判断，按逻辑归属规则必须在 Core。

实现为空时一律请求定义、其余情况不处理：解决不了类头父类型这种最常见的情形。

把“同一行”放宽成“同一声明范围”：宿主拿不到声明范围，需要再请求文档符号，为一个回退多花一次往返。

## 后果

类头跨多行、父类型不在声明所在行时，仍按服务器的实现答复跳转。语言服务器没有声明 `implementationProvider` 时走的行首 `navigate-down` 路径没有改动。回退多一次定义请求，只在没有别处可去时发生。回退的定义请求只用语言服务器的答复，不合并定义提供方的位置；用户自己的跳转到声明还在等答复时不回退，直接呈现实现答复；实现超过 100 个时不问 Core，直接呈现。位置按 URI 原文比较，编码或盘符大小写不同时不回退，行为与修复前相同。

## 验证

- Core：`cargo test --manifest-path rust/Cargo.toml -p lithe-lsp-policy -p lithe-core`，fixture 为 `rust/fixtures/lsp/implementation-or-declaration-v1.json`
- `./scripts/desktop/desktop-go.sh test -run 'TestImplementation' ./internal/workbench`

## 适用范围

- `desktop/internal/workbench/pluginsemantics.go`
- `desktop/internal/core/navigation.go`
- Lithe-core-rust 的 `rust/crates/lsp-policy/src/implementation_or_declaration.rs`
