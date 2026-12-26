# Agent 笔记：恢复配置时保留可重试记录

状态：已实现

## 先说结论

恢复一个文件后，Core 先保存剩余记录，再删除该文件的原始备份。桌面只在 Core 声明支持时请求跳过失效位置。遇到跳过项时，窗口显示恢复数及完整清单，供用户逐项核对。

## 问题

旧流程可能已经还原第一个文件并删掉它的备份，却在保存第二个文件的历史时失败。再次打开窗口后，Core 仍会尝试读取第一个文件已经删掉的备份。另一个常见原因是插件更新后移除了某个文件声明，单项失效会阻塞整批。

## 决策

原始内容、已存历史和待恢复记录由 Core 管理。恢复进度和目录创建凭据保存在本机私有备份目录。写文件成功而提交记录失败时，Core 可以识别刚刚写回的内容，也能发现用户随后又修改了目标。

用户同意覆盖外部修改和用户发起一次允许跳过失效位置的恢复是两个独立条件。旧桌面只懂整批成功，遇到缺失位置仍收到失败。新桌面从备份状态读取能力，只有两端都支持时才显示部分恢复结果。

## 考虑过的备选方案

为整份备份增加丢弃命令会让用户放弃仍可恢复的文件。只增加响应字段会让旧桌面把部分恢复显示成全部成功。

## 后果

每完成一项多一次记录写入。跳过项的原样进入本机限额历史。缺少创建凭据的目录予以保留，旧备份也能继续恢复文件。

## 验证

在包含该修复的 Core 检出中运行：

```sh
cargo test --manifest-path rust/Cargo.toml -p lithe-agent-runtime backups::
```

在桌面仓库链接这份 Core 后运行：

```sh
./module/agent-manager/scripts/go.sh test ./internal/agents ./internal/aiwindow -run 'TestRestore|TestAgentWithoutProviders'
```

## 适用范围

- Core 的 `rust/crates/agent-runtime/src/library/backups.rs`。
- 桌面端的 `module/agent-manager/internal/agents/providers.go` 和 `module/agent-manager/internal/aiwindow/providers.go`。
