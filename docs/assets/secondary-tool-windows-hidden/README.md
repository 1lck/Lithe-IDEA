# 次要工具窗口默认收进“…”测试截图

截图来自生产 Viva Page 的无头渲染。窗口 1100×680，使用临时项目和配置。深色界面用中文，浅色界面用英文。截图不代表 macOS/Windows 原生窗口验收。

| 场景 | 深色中文 | 浅色英文 |
| --- | --- | --- |
| 启动后点开左侧工具窗口条顶部组末尾的“…”：“引用”“安全”默认收在这里，不直接显示在底部组 | [截图](ellipsis-default-list-dark.png) | [截图](ellipsis-default-list-light.png) |

复验方法：

1. 设置 `LITHE_VISUAL_OUTPUT_DIR`。
2. 在 `desktop/` 下运行：

   ```
   ../scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual ./internal/workbench -run '^TestVisualStripeEllipsis$' -count=1 -timeout 300s
   ```

3. 输出目录里的 `ellipsis-default-list-dark.png` 和 `ellipsis-default-list-light.png` 就是这两张截图。
