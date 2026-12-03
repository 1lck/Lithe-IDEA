# 受管运行时下载进度无头测试截图

来自生产 Viva Page 的无头渲染（1200×760）。测试打开临时目录与合成语言文件 `example.fixture`，通过 `reportRuntimePreparationProgress` 注入受管运行时下载进度，不包含任何具体插件或真实路径依赖。

| 场景 | 深色主题（中文） | 浅色主题（英文） |
| --- | --- | --- |
| 状态栏实时进度 + 右下角一次性提示 | [深色中文 Toast](runtime-progress-toast-dark-zh-Hans.png) | [浅色英文 Toast](runtime-progress-toast-light-en.png) |
| 点击「查看进度」打开状态栏 LSP 菜单（含取消） | [深色中文菜单](runtime-startup-dark-zh-Hans.png) | [浅色英文菜单](runtime-startup-light-en.png) |

复验：从仓库根目录执行：

```bash
LITHE_VISUAL_OUTPUT_DIR="$(pwd)/docs/assets/runtime-preparation-visibility" \
  ./scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual ./internal/workbench -run '^TestVisualRuntimePreparationStatus$' -count=1 -timeout 180s
```
