# 文本文件编码

编辑器内的文本使用 UTF-8。磁盘文件可能使用其他编码，保存前要能按原编码重新生成字节，并且确认文件没有被其他程序改写。

## 代码入口

| 位置 | 职责 |
| --- | --- |
| [Rust Core 的编码模块](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/crates/project/src/encoding.rs) | 稳定 ID、别名、字节序标记（BOM）、识别顺序、编解码与不可表示字符的错误。以[构建脚本](../../scripts/desktop/build-desktop-core.sh)固定的 Core 提交为准 |
| [桌面端 Core 桥接](../../desktop/internal/core/file_encoding.go) | `FileEncodings` 是文件菜单可选的 ID 与顺序，`DecodeFileBytes` 等方法调用 Core |
| [显示名](../../desktop/internal/encodingname/encoding.go) | 文件和[控制台](../../desktop/internal/workbench/console_encoding.go)共用 `encodingname.DisplayName`。控制台有自己的目录，不能用显示名表推断文件支持哪些编码 |
| [工作台](../../desktop/internal/workbench/encoding.go) | 打开、重新打开、另存编码、外部变更比较。非纯 UTF-8 的文档保留最近读写的原始 `diskBytes` |
| [documentio](../../desktop/internal/documentio/) | 读取字节、大小限制、写入保护 |

## 自动识别与显式选择

通过文本检查且没有 BOM 的普通 UTF-8 直接使用原字节。需要解码时交给 Core，它拒绝带 BOM 的 UTF-32，避免把 UTF-32 LE 当成 UTF-16 LE。它识别带 BOM 的 UTF-8、UTF-16 和合法 UTF-8。其余字节先尝试 GB18030，能用 GBK 原样编码回去时选择 GBK。GB18030 解码出错时，只有 Windows-1252 能无损往返才使用它。

无 BOM 的 UTF-16 等编码需要用户显式选择。重新打开要保护未保存的编辑。目标编码无法表示字符时，报告错误并保留磁盘原件。

## 扩展与验证

1. 在 Core 更新目录、转换和字节级样例，覆盖显式重开、自动识别、BOM、保存和错误。桌面测试直接读取 [editor/file-encoding-v1.json](https://github.com/Lithe-IDEA/Lithe-core-rust/blob/main/rust/fixtures/editor/file-encoding-v1.json)。
2. 更新 `PINNED_CORE_REVISION`、`core.FileEncodings` 与 `encodingname` 包的 `labels`。当前重开与另存菜单共用同一份列表，如增加单向编码，须先按能力区分菜单。
3. 从仓库根目录做定向验证，确认每个目标测试都实际执行。完整交付按 [develop-lithe](../../.agents/skills/develop-lithe/SKILL.md) 覆盖 Core 和桌面端。

```sh
./scripts/desktop/desktop-go.sh test -v -count=1 ./internal/core -run '^(TestFileEncodingSharedFixtures|TestEncodeFileTextReportsUnmappableCharacter)$'
./scripts/desktop/desktop-go.sh test -v -tags dev -count=1 ./internal/workbench -run '^(TestOpenDetectsLegacyEncodingAndSavesInIt|TestReopenAndSaveWithEncoding|TestReopenWithEncodingRefusesUnsavedEdits|TestUtf8BOMIsStrippedAndKept|TestLargeDocumentInAnotherEncodingDoesNotOverwriteExternalChanges)$'
```
