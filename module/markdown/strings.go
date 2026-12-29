package main

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Module-owned translations (never placed in host shared/i18n/).
type msgPair struct{ en, zh string }

var moduleStrings = map[string]msgPair{
	"preview.title":                {"Markdown Preview", "Markdown 预览"},
	"preview.closed":               {"The Markdown document is closed.", "Markdown 文档已关闭。"},
	"preview.loadFailed":           {"Could not read the Markdown document. Retry to refresh.", "读取 Markdown 文档失败，请重试。"},
	"preview.retry":                {"Retry", "重试"},
	"preview.dismiss":              {"Dismiss", "关闭"},
	"preview.refresh":              {"Refresh preview", "刷新预览"},
	"settings.open":                {"Markdown Studio settings", "Markdown 工作室设置"},
	"settings.openFailed":          {"Could not open Markdown Studio settings.", "无法打开 Markdown 工作室设置。"},
	"watch.failed":                 {"Live updates paused.", "文档同步已暂停。"},
	"edit.failed":                  {"Changes are only in this tab. Copy your draft before reloading.", "更改仅保留在当前标签内，请复制草稿后重新加载。"},
	"edit.recover":                 {"Copy draft and reload", "复制草稿并重新加载"},
	"edit.closed":                  {"The last Markdown changes could not be applied before the editor closed.", "编辑器关闭前未能写入最后的 Markdown 更改。"},
	"edit.copyFailed":              {"Could not copy the draft. Select and copy the source manually.", "复制失败，请选中源码手动复制。"},
	"edit.commandFailed":           {"Could not apply the Markdown edit. Select the text and try again.", "无法应用 Markdown 编辑，请重新选择文字后重试。"},
	"preview.contents":             {"Contents", "目录"},
	"preview.linkFailed":           {"Could not open the link.", "无法打开链接。"},
	"code.plain":                   {"Plain text", "纯文本"},
	"code.fold":                    {"Collapse code block", "折叠代码块"},
	"code.expand":                  {"Expand code block", "展开代码块"},
	"code.copy":                    {"Copy code", "复制代码"},
	"code.copied":                  {"Code copied", "已复制代码"},
	"code.copyFailed":              {"Could not copy code block", "复制代码块失败"},
	"code.tooLarge":                {"Code block exceeds the copy size limit.", "代码块超过复制大小上限。"},
	"code.showNumbers":             {"Show line numbers", "显示行号"},
	"code.hideNumbers":             {"Hide line numbers", "隐藏行号"},
	"code.wrap":                    {"Wrap lines", "自动换行"},
	"code.unwrap":                  {"Turn off line wrapping", "关闭自动换行"},
	"code.fullscreen":              {"View code full screen", "全屏查看代码"},
	"code.exitFullscreen":          {"Exit full screen", "退出全屏"},
	"code.more":                    {"More code actions", "更多代码操作"},
	"settings.heading":             {"Markdown Studio", "Markdown 工作室"},
	"settings.note":                {"Edit directly in Preview or compare source and preview in Split. Use Open With on a file tab to set the default editor.", "预览模式可直接编辑，双栏模式可对照源码和预览。在文件标签的“打开方式”中可设置默认编辑器。"},
	"settings.preview":             {"Preview", "预览"},
	"settings.writing":             {"Writing", "写作"},
	"settings.slashMenu":           {"Open the insert menu when typing /", "输入 / 时显示插入菜单"},
	"settings.toolbar":             {"Show the formatting toolbar above the editor", "在编辑器上方显示格式工具栏"},
	"settings.floatingBar":         {"Show formatting tools on selection", "选中文字时显示浮动格式栏"},
	"settings.code":                {"Code blocks", "代码块"},
	"settings.defaultWrap":         {"Wrap code blocks by default", "代码块默认自动换行"},
	"settings.defaultLines":        {"Show code block line numbers by default", "代码块默认显示块内行号"},
	"settings.frontMatterExpanded": {"Expand Front Matter by default", "默认展开文档属性（Front Matter）"},
	"settings.saveFailed":          {"Could not save Markdown settings: {reason}", "无法保存 Markdown 设置：{reason}"},
	"fm.title":                     {"Front Matter", "文档属性"},
	"fm.count":                     {"{count} properties", "{count} 项属性"},
	"fm.empty":                     {"Empty metadata", "空属性块"},
	"fm.expand":                    {"Expand Front Matter", "展开文档属性"},
	"fm.collapse":                  {"Collapse Front Matter", "折叠文档属性"},
	"alert.note":                   {"Note", "说明"},
	"alert.tip":                    {"Tip", "提示"},
	"alert.important":              {"Important", "重要"},
	"alert.warning":                {"Warning", "警告"},
	"alert.caution":                {"Caution", "注意"},
	"mode.source":                  {"Plain text", "纯文本"},
	"mode.preview":                 {"Preview", "预览"},
	"mode.split":                   {"Split", "双栏"},
	"slash.insert":                 {"Insert Markdown block", "插入 Markdown 块"},
	"slash.example":                {"Example", "插入示例"},
	"slash.tableExample":           {"| Name | Count |\n| --- | --- |\n| Film | 2 |", "| 物品 | 数量 |\n| --- | --- |\n| 胶卷 | 2 |"},
	"slash.headings":               {"Headings", "标题"},
	"slash.basic":                  {"Basic blocks", "基础排版"},
	"slash.lists":                  {"Lists and quotes", "列表与引用"},
	"slash.media":                  {"Tables and media", "表格与媒体"},
	"slash.technical":              {"Math and diagrams", "公式与图表"},
	"slash.column":                 {"Col", "列"},
	"slash.tableSize":              {"← → columns     Shift + ↑ ↓ rows", "用 ← → 调整列数，Shift + ↑ ↓ 调整行数"},
	"format.bold":                  {"Bold", "加粗"},
	"format.italic":                {"Italic", "斜体"},
	"format.strike":                {"Strikethrough", "删除线"},
	"format.code":                  {"Inline code", "行内代码"},
	"format.link":                  {"Insert link", "插入链接"},
	"live.large":                   {"Showing source for this large file. You can keep editing.", "文件较大，已显示源码，可继续编辑。"},
	"layout.resize":                {"Resize split panes", "调整双栏比例"},
	"settings.contentWidth":        {"Readable content width", "正文最大宽度"},
	"width.narrow":                 {"Narrow (640 px)", "窄（640 px）"},
	"width.standard":               {"Standard (760 px)", "标准（760 px）"},
	"width.wide":                   {"Wide (960 px)", "宽（960 px）"},
	"width.full":                   {"Full width", "全宽"},
	"width.pixels":                 {"Custom width (360–2400 px)", "自定义宽度（360–2400 像素）"},
	"width.custom":                 {"Custom", "自定义"},
	"settings.splitPlacement":      {"Split preview position", "双栏预览位置"},
	"split.right":                  {"Right", "右侧"},
	"split.left":                   {"Left", "左侧"},
	"split.bottom":                 {"Bottom", "下方"},
	"split.top":                    {"Top", "上方"},
	"settings.defaultMode":         {"Default view mode", "默认打开模式"},
	"settings.rememberMode":        {"Remember view mode per file (overrides default)", "按文件记住上次视图模式（优先于默认值）"},
	"settings.syncScroll":          {"Sync scroll between source and preview", "源码与预览双向同步滚动"},
	"settings.sourceLineNumbers":   {"Show source line numbers in Preview and Split", "预览和双栏模式显示源码行号"},
	"sync.on":                      {"Sync scrolling enabled (click to pause)", "同步滚动已开启（点击关闭）"},
	"sync.off":                     {"Sync scrolling paused (click to enable)", "同步滚动已关闭（点击开启）"},
	"gutter.show":                  {"Show source line numbers", "显示源码行号"},
	"gutter.hide":                  {"Hide source line numbers", "隐藏源码行号"},
}

func tr(lang i18n.Language, key string) string {
	pair, ok := moduleStrings[key]
	if !ok {
		return key
	}
	if lang == i18n.Chinese {
		return pair.zh
	}
	return pair.en
}

func trFormat(lang i18n.Language, key string, args map[string]string) string {
	text := tr(lang, key)
	for k, v := range args {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}
