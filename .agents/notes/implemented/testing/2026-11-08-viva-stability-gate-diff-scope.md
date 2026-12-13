# Agent 笔记：迁移期间测试稳定性门禁的差异范围

状态：已实现

## 先说结论

静态门禁只取 Rust 源码和桌面 Go 测试的差异，两种语言都检查新增违规。显示 `N/A` 表示没有适用的文件。它不能证明所有等待和清理都正确，计时、竞态与原生验证仍需分别执行。

## 问题

Viva 迁移相对旧基线删除了大量客户端和内核源文件。此前门禁先获取完整差异，
再按语言筛选，超过 64 MiB 的 Git 子进程输出上限而报 `ENOBUFS`，无法开始检查。

## 决策

把路径过滤放在 Git 差异阶段，只取 `**/*.rs` 和 `desktop/**/*_test.go`。Rust 测试查真实休眠和无界 `recv()`，Go 测试查 `time.Sleep` 及在 goroutine 中直接调用 `Fatal`、`Fatalf` 或 `FailNow`。旧客户端的 Swift 和 TypeScript 规则已经退役。

保留删除的文件参与基线。按规则、所在声明和归一化后的语句计数，未修改的行先消耗基线次数，剩余次数才用于匹配迁移的代码。同一问题移动后不重复报错，复制一份产生的新违规仍会阻塞。

## 考虑过的备选方案

只扩大缓冲仍会读取所有无关差异，在更大的迁移中继续增长；过滤未扫描的文件
可以保持原有有界缓冲，也不改变被检查的文件。

## 后果

若以后新增扫描语言或测试文件命名规则，必须同步扩展 Git 路径过滤，并用
真实仓库夹具验证；否则新增语言的差异不会进入门禁。

## 验证

- `./.agents/skills/write-stable-tests/scripts/verify-test-stability.sh` 比较工作区与 HEAD，包括未跟踪的测试。加 `--base origin/main --head HEAD` 时只检查已提交差异。
- `node .agents/skills/write-stable-tests/scripts/test-verify-test-stability.mjs` 使用真实 Git 仓库夹具覆盖大体积无关差异、新增违规与文件移动。

## 适用范围

- `.agents/skills/write-stable-tests/scripts/verify-test-stability.mjs`
- `.agents/skills/write-stable-tests/scripts/test-verify-test-stability.mjs`
