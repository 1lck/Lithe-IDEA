# Lithe 自定义主题

打开 **设置 → 外观与行为 → 通用 › 外观与主题**。在「主题」卡片行里悬停可预览配色，移开恢复原样，点击即应用该主题并同时切换为它的浅色或深色外观；卡片只标记当前生效主题。界面不再单独提供外观模式选择和高对比度开关，避免与主题卡片的选择互相覆盖。

常规页的颜色选择器显示界面色的实际值和来源。编辑器页的「语法颜色」选择器可以查看并覆盖语法角色。当前主题旁的 ⓘ 可以查看主题目录。编辑已有的 `editorPreferences.syntaxColors` 角色时会保存到这个来源。其他颜色按当前主题写入覆盖文件。点「恢复默认」可移除显式偏好或重置主题覆盖。主题、用户覆盖和应用设置都保存在同一份应用偏好目录中。

## 用文件编辑

在 `themes/harbor.json` 中保存以下内容。文件名要和 `id` 一致。主题名可以使用中文。

```json
{
  "version": 1,
  "id": "harbor",
  "name": "港湾",
  "type": "dark",
  "extends": "midnight",
  "palette": {"sea": "#73DACA"},
  "colors": {
    "ui.primary": "@sea",
    "ui.background": "#111B27",
    "ui.primaryForeground": "#0D1A23",
    "terminal.ansi4": "#7AA2F7",
    "editor.cursor": "#FFF"
  },
  "syntax": {"keyword": "#FDA4AF"},
  "textMateRules": [
    {"scope": "entity.name.function", "settings": {"foreground": "@sea", "fontStyle": "italic"}}
  ],
  "semanticTokenColors": {"method.declaration": {"foreground": "#FFC66D", "bold": true}}
}
```

在同级的 `theme.overrides.json` 中保存以下内容。第一行覆盖所有主题的主色。`custom:harbor` 保留自己的主色，并单独调整注释。建议用完整 ID 限定覆盖范围，特别是在不同插件提供同名主题时。

```json
{
  "ui.primary": "#7054F4",
  "[custom:harbor]": {"ui.primary": "default", "syntax.comment": "#96A3B5"}
}
```

外部编辑器或 Agent 保存时，已打开窗口会自动更新。上次有效的主题在当前进程内保留。首次启动没有有效值时使用内置配色。非法单项会跳过，对比度低只作提示。修正文件后会重新加载。请勿直接改动应用内置资源或插件包。

## 命令行与 Agent

已安装命令行启动器时，可以用以下命令操作。把 `harbor.json` 换成实际文件路径。切换主题需要运行中的同一份 Lithe，其他文件操作不需要打开项目。

```sh
lithe theme list --json
lithe theme current --json
lithe theme validate harbor.json --json
lithe theme set custom:harbor --dark
lithe theme show --dark --resolved --json
lithe theme set default --light
lithe theme set contrast-dark --dark --high-contrast
lithe theme set custom:harbor --dark --normal
lithe theme create morning --light --name Morning
lithe theme update morning ./morning.json
lithe theme generate lagoon '#008899' --dark
lithe theme import ./editor.icls studio --light
lithe theme import ./ocean-color-theme.json ocean --dark
lithe theme import ./sample.tmTheme sample --dark
lithe theme export custom:harbor > ./harbor-export.json
lithe theme delete morning
lithe theme schema > ./lithe-theme-schemas.json
```

`validate` 校验候选文件本身，`show` 同时计算用户覆盖和系统终端色。检查 JSON 中的 `ok`、`diagnostics`、`theme.colors`、`theme.origins`。有文件级错误时退出码非零。命令行输出的 schema 对象中，`theme` 和 `overrides` 分别是主题文件和覆盖文件的 JSON Schema。

导入接受独立 VS Code JSON/JSONC、IntelliJ `.icls` 和 XML `.tmTheme`。外部 include、外置的 token 文件和 XML 实体定义不会加载。主题只应用编辑器识别的作用域和语义修饰符。跨格式转换无法表示的私有角色可能丢失，请保留原文件，检查导入结果及诊断。

创建和导入不覆盖已有文件。更新时输入文件的 ID 必须与目标一致。删除前先切换当前使用该主题的槽位，并调整继承它的子主题。原有的 `lithe -- theme` 仍然可以打开同名文件夹。
