# 界面与文案

三个平台共用同一套 Viva 界面。业务视图只提供内容和动作，优先复用现有共享控件。写 Viva 代码前读 [Viva 易错点](viva-ui.md)，滚动区域读[滚动内容](scrolling-content.md)，设置项读[设置与交互](settings-and-ui.md)。

## 说明与状态

- 专业术语、有隐含后果（写文件、重启、联网、丢数据）或含“自动”模式的配置，用 ⓘ 解释，不在控件下常驻大段小字。只有图标的按钮用悬停提示。
- 用户能改的配置不只写“自动”“默认”“继承”，要写出实际生效值，如 `自动（JDK 21）`、`自动（未找到）`。
- 临时查询结果优先用紧凑的行内浮层，不新开侧面板。

## 界面改动附截图

改动影响界面的样子时，运行受影响场景的无头测试生成 PNG，亲自看过，再嵌进 PR。本地路径和日志不算截图。

- 优先复用已有截图用例，工作台入口是 `desktop/internal/workbench/visual_capture_test.go`。插件界面的截图留在插件仓库。
- 小改动附一张能看出变化的图。改动颜色时加明暗两种主题，改动文案或布局宽度时加中英文，改动已有界面时附前后对照。在图旁写明场景和提交。
- 图片用 PR 附件，或推送到孤儿分支 `assets` 的 `pr/<主题>/`，再用 `https://raw.githubusercontent.com/1lck/Lithe-IDEA/assets/...` 引用。不提交到 `main`。
- 生成不了时写明界面尚未验证，补齐后再转 Ready。无头截图不能证明原生窗口和系统交互正常。

## 文案与翻译

宿主所有用户可见的文案都放 `shared/i18n/`，经 `desktop/internal/i18n` 的 `i18n.Shared` 或 `i18n.SharedFormat` 读取。插件文案由插件自己翻译。上游诊断、用户代码、Agent 输出和日志标识保持原文。

1. 在 `shared/i18n/messages.json` 或 `features/<feature>.json` 声明词条，平台写 `desktop`，参数写 `{name}`，不拼接翻译片段。
2. 补齐 `en-US.json` 和 `zh-CN.json`。
3. 运行 `node scripts/i18n/generate-i18n.mjs` 并提交生成文件，不手改 `*.generated.*`。
4. 运行[验证与交付](verification.md#按改动选命令)中的翻译检查。

英文里带数量的文案写成不分单复数的形式，如 `Files: {count}`，并在 `desktop/internal/i18n/count_language_test.go` 补 1 和多项的断言。校验器会分析 Go 代码，不要把文案藏进变量或常量绕过，也不要放宽豁免名单。词条维护细节见 [shared/i18n](../../../../shared/i18n/README.md)。
