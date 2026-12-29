---
name: lithe-release-poster
description: 为 Lithe Desktop 指定版本或最新正式版制作中文更新日志长图、发版海报。用 HTML/CSS 和本地 Chrome 直接导出高清 PNG，不使用 Playwright 或生图模型。
---

# Lithe 更新日志长图

只做海报，不发版、不发布到外部、不改发布元数据。在仓库根目录运行。

1. 用户说“最新”时用 `gh release view --json tagName,publishedAt` 确认最新正式版，不用开发分支版本或文件排序猜。指定版本用 `gh release view desktop-v版本号 --json tagName,publishedAt`。日期转 UTC+8。离线时以用户给出的版本与日期为准，无法确认就说明缺口。
2. 读取 `docs/releases/v版本号.md` 中文部分（缺失时读取对应 Release 正文），从比较链接确认上一版。核实平台、兼容性、API 与署名，不从示例沿用旧信息。没有可靠贡献者名单时用通用致谢。
3. 参照 [示例数据](examples/v0.8.39.json)，在 `.artifacts/release-poster/` 写该版本独立 JSON。version、previous 不带 v；date 为 YYYY-MM-DD。summary 两句讲清用户收益。highlights 为 1–4 组 [图标, 短标题, 说明]。features、improvements、fixes 用短句数组，按原文逐项核对，数量由模板生成。notices 配 noticeTitle 放升级须知或实验性功能。api 为最多四组 [标识符, 说明]。footer 写项目地址与平台。没有的栏目省略，不编造，不用 HTML 或 Markdown。
4. 用 Node.js 22+ 和本机 Chrome 导出。macOS 默认使用标准安装位置，其他环境通过 CHROME_BIN 指定 Chrome/Chromium 可执行文件，需有中文及 emoji 字体。无 npm 依赖。下面是复现样张的命令；其他版本替换输入 JSON 和输出基名，避免覆盖旧稿。

```sh
skill=.agents/skills/lithe-release-poster
node "$skill/scripts/render.mjs" "$skill/examples/v0.8.39.json" .artifacts/release-poster/Lithe-v0.8.39
```

5. [样式](assets/poster.css) 固定 1176 CSS 像素宽，先测内容再按 2 倍导出，最小 2352 × 4096。打开实际 PNG 检查摘要断行、版本日期、栏目计数、API 字符、末尾署名和裁切。过长先精简文案，不裁正文。交付 PNG 与同名独立 HTML，保留输入供复用，产物不提交。
