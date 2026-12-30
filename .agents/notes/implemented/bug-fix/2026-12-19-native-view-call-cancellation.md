# Agent 笔记：原生视图的业务请求由取消结束

状态：已实现

## 先说结论

原生工具窗口和设置区域能在等待后端时继续绘制。业务请求不设置截止时间，用户取消或关闭视图时必须把取消传给后端。声明式视图仍按原来的两秒限制等候返回的界面数据。

## 问题

原生视图曾复用声明式视图的调用时限。网络稍慢就会被误判为失败，即便去掉两秒参数，桌面会话和 Core 也各有默认时限。

## 决策

桌面在提交原生调用时显式标记来源。Core 保留请求和操作的对应关系，不为这类请求登记截止时间。取消、函数撤销、正常回复和会话结束仍按原有方式清理。

### 正确做法

- 把每次原生请求的上下文传到后端会话，使用同一个操作标识取消。视图关闭时取消所有在途调用，丢弃迟到回复。
- 后端收到调用后，桌面可能还在等提交回执。此时即使用户取消，Core 也要返回操作标识。桌面用它调用 `lsp.cancelOperation`，后端才能收到 `$/cancelRequest`。

### 不要这样做

- 不要让插件通过清单或业务参数选择是否超时，也不要移除后端启动、就绪和关闭的保护时限。

## 考虑过的备选方案

### 调大超时或传零

更大的数值仍会中断有效操作，传零则会回落到默认值，二者都不能表示没有截止时间。

## 后果

慢请求可以正常完成。后端不回复时，请求会占用并发名额，直到取消或会话结束，因此仍须限制每个实例的待处理数量。

## 验证

在包含此契约的 Core 上运行 `cargo test --manifest-path rust/Cargo.toml -p lithe-lsp-engine native_view_call`，用虚拟时间核对普通调用超时、原生调用仍可取消。桌面以 `LITHE_CORE_RUST_DIR` 指向同一检出，运行 `./scripts/desktop/desktop-go.sh test -tags=dev -race ./internal/pluginservice -run '^(TestNativeCallCancellationReachesBackend|TestCallView.*)$'`，检查后端子进程收到取消、迟到回复被丢弃以及声明式调用时限。

## 适用范围

- `desktop/internal/nativeplugin/bridge.go`
- `desktop/internal/pluginservice/native_view.go`
- `desktop/internal/pluginservice/backendhost.go`
- `desktop/internal/core/plugin_session.go`
