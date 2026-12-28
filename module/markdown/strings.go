package main

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Module-owned translations (never placed in host shared/i18n/).
type msgPair struct{ en, zh string }

var moduleStrings = map[string]msgPair{
	"preview.title":                {"Markdown Preview", "Markdown 预览"},
	"preview.empty":                {"Open a Markdown file to preview it here.", "打开 Markdown 文件即可在此原生预览。"},
	"preview.closed":               {"The source Markdown document is closed. Reopen it and refresh to preview.", "源 Markdown 文档已关闭，重新打开后刷新即可预览。"},
	"preview.loadFailed":           {"Could not read the Markdown document. Retry to refresh.", "读取 Markdown 文档失败，请重试。"},
	"preview.retry":                {"Retry", "重试"},
	"preview.dismiss":              {"Dismiss", "关闭"},
	"preview.refresh":              {"Refresh preview", "刷新预览"},
	"preview.openTab":              {"Open in editor tab", "在编辑器标签页打开"},
	"preview.openTabFailed":        {"Could not open Markdown preview tab.", "无法在编辑器标签页中打开 Markdown 预览。"},
	"preview.contents":             {"Contents", "目录"},
	"code.plain":                   {"Plain text", "纯文本"},
	"preview.revealFailed":         {"Could not jump to the heading in the editor.", "无法在编辑器中跳转到该标题。"},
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
	"settings.note":                {"Native Viva Markdown preview module preferences are stored in the module state directory.", "原生 Viva Markdown 预览模块的偏好独立保存在模块状态目录中。"},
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
	"mode.source":                  {"Source", "源码"},
	"mode.split":                   {"Split", "分栏"},
	"mode.preview":                 {"Preview", "预览"},
	"layout.resize":                {"Resize split panes", "调整分栏比例"},
	"settings.contentWidth":        {"Readable content width", "正文最大宽度"},
	"width.narrow":                 {"Narrow (640 px)", "窄（640 px）"},
	"width.standard":               {"Standard (760 px)", "标准（760 px）"},
	"width.wide":                   {"Wide (960 px)", "宽（960 px）"},
	"width.full":                   {"Full width", "全宽"},
	"width.pixels":                 {"Custom width (360–2400 px)", "自定义宽度（360–2400 像素）"},
	"width.custom":                 {"Custom", "自定义"},
	"settings.splitPlacement":      {"Split preview position", "分栏预览位置"},
	"split.right":                  {"Right", "右侧"},
	"split.left":                   {"Left", "左侧"},
	"split.bottom":                 {"Bottom", "下方"},
	"split.top":                    {"Top", "上方"},
	"settings.defaultMode":         {"Default view mode", "默认打开模式"},
	"settings.rememberMode":        {"Remember view mode per file (overrides default)", "按文件记住上次视图模式（优先于默认值）"},
	"settings.syncScroll":          {"Sync scroll between source and preview", "源码与预览双向同步滚动"},
	"settings.sourceLineNumbers":   {"Show source line numbers in native preview", "原生预览显示源码行号"},
	"sync.on":                      {"Sync scrolling enabled (click to pause)", "同步滚动已开启（点击关闭）"},
	"sync.off":                     {"Sync scrolling paused (click to enable)", "同步滚动已关闭（点击开启）"},
	"gutter.show":                  {"Show source line numbers", "显示预览源码行号"},
	"gutter.hide":                  {"Hide source line numbers", "隐藏预览源码行号"},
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
