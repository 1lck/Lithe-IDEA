// Adapted from MarkStack internal/markdownedit/command/{slash_catalog,insert_templates}.go
// and internal/editorcore/slash_query.go (b44d0b8c). Copyright 2026 MarkStack
// Contributors. Apache-2.0, see LICENSE.markstack. Lithe uses direct item
// references and its own locale, newline, and source selection handling.

package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type slashItem struct {
	section, id      string
	label            msgPair
	keywords, syntax string
}

var slashCatalog = [...]slashItem{
	{"headings", "h1", msgPair{"Heading 1", "一级标题"}, "h1 heading title #", "#"},
	{"headings", "h2", msgPair{"Heading 2", "二级标题"}, "h2 heading ##", "##"},
	{"headings", "h3", msgPair{"Heading 3", "三级标题"}, "h3 heading ###", "###"},
	{"headings", "h4", msgPair{"Heading 4", "四级标题"}, "h4 heading ####", "####"},
	{"headings", "h5", msgPair{"Heading 5", "五级标题"}, "h5 heading #####", "#####"},
	{"headings", "h6", msgPair{"Heading 6", "六级标题"}, "h6 heading ######", "######"},
	{"basic", "code", msgPair{"Code Block", "代码块"}, "code fence", "```"},
	{"basic", "rule", msgPair{"Horizontal Rule", "水平分割线"}, "rule horizontal divider hr", "***"},
	{"basic", "toc", msgPair{"Contents [TOC]", "内容目录"}, "toc contents outline directory", "[TOC]"},
	{"basic", "frontmatter", msgPair{"Front Matter", "YAML 属性"}, "yaml frontmatter metadata tags", "---"},
	{"lists", "bullet", msgPair{"Bullet List", "无序列表"}, "bullet list ul", "- "},
	{"lists", "ordered", msgPair{"Ordered List", "有序列表"}, "ordered list ol 1.", "1."},
	{"lists", "task", msgPair{"Task List", "任务列表"}, "task todo checklist", "- [ ]"},
	{"lists", "quote", msgPair{"Quote", "引用"}, "quote blockquote", ">"},
	{"lists", "callout", msgPair{"Callout", "提示框"}, "callout note tip alert warning", "[!NOTE]"},
	{"lists", "footnote", msgPair{"Footnote", "脚注"}, "footnote reference note [^1]", "[^1]"},
	{"media", "table", msgPair{"Table", "表格"}, "table grid", "| |"},
	{"media", "image", msgPair{"Image", "图片"}, "image picture photo img", "![]()"},
	{"media", "link", msgPair{"Link", "链接"}, "link url", "[]()"},
	{"technical", "math", msgPair{"Math Block", "公式块"}, "math latex formula equation $$", "$$"},
	{"technical", "mermaid-flowchart", msgPair{"Mermaid Flowchart", "Mermaid 流程图"}, "mermaid flowchart graph diagram", "flowchart"},
	{"technical", "mermaid-sequence", msgPair{"Mermaid Sequence Diagram", "Mermaid 时序图"}, "mermaid sequence diagram", "sequence"},
	{"technical", "mermaid-state", msgPair{"Mermaid State Diagram", "Mermaid 状态图"}, "mermaid state diagram", "state"},
	{"technical", "mermaid-class", msgPair{"Mermaid Class Diagram", "Mermaid 类图"}, "mermaid class diagram uml", "class"},
	{"technical", "mermaid-er", msgPair{"Mermaid ER Diagram", "Mermaid ER 图"}, "mermaid er entity database", "erDiagram"},
	{"technical", "mermaid-pie", msgPair{"Mermaid Pie Chart", "Mermaid 饼图"}, "mermaid pie chart ratio", "pie"},
	{"technical", "mermaid-mindmap", msgPair{"Mermaid Mindmap", "Mermaid 思维导图"}, "mermaid mindmap mind map", "mindmap"},
	{"technical", "mermaid-gantt", msgPair{"Mermaid Gantt Chart", "Mermaid 甘特图"}, "mermaid gantt schedule", "gantt"},
	{"technical", "mermaid-gitgraph", msgPair{"Mermaid Git Graph", "Mermaid Git 分支图"}, "mermaid gitgraph branch commit merge", "gitGraph"},
	{"technical", "mermaid-timeline", msgPair{"Mermaid Timeline", "Mermaid 时间线"}, "mermaid timeline history", "timeline"},
	{"technical", "mermaid-journey", msgPair{"Mermaid User Journey", "Mermaid 旅程图"}, "mermaid journey score actors", "journey"},
	{"technical", "mermaid-xychart", msgPair{"Mermaid XY Chart", "Mermaid XY 图"}, "mermaid xychart bar line chart", "xychart-beta"},
	{"technical", "mermaid-quadrant", msgPair{"Mermaid Quadrant Chart", "Mermaid 象限图"}, "mermaid quadrant quadrantchart matrix", "quadrantChart"},
}

func (item *slashItem) matches(query string) bool {
	return strings.Contains(item.id, query) || strings.Contains(item.label.zh, query) ||
		strings.Contains(strings.ToLower(item.label.en), query) || strings.Contains(item.keywords, query) || strings.Contains(strings.ToLower(item.syntax), query)
}

func (item *slashItem) title(lang i18n.Language) string {
	if lang == i18n.Chinese {
		return item.label.zh
	}
	return item.label.en
}

func insideBacktickCode(raw string, pos int) bool {
	if pos < 0 {
		return false
	}
	if pos > len(raw) {
		pos = len(raw)
	}
	openTicks := 0
	for i := 0; i < pos; {
		if raw[i] == '\\' && openTicks == 0 {
			i += 2
			continue
		}
		if raw[i] != '`' {
			i++
			continue
		}
		run := 0
		for i+run < len(raw) && raw[i+run] == '`' {
			run++
		}
		end := i + run
		if openTicks == 0 {
			if end > pos {
				return false
			}
			openTicks = run
		} else if run == openTicks {
			openTicks = 0
		}
		i = end
	}
	return openTicks > 0
}

func slashQuery(val string) (beforePrefix, query string, ok bool) {
	idx := strings.LastIndexAny(val, "/／")
	if idx < 0 {
		return "", "", false
	}
	_, sizeSlash := utf8.DecodeRuneInString(val[idx:])
	after := val[idx+sizeSlash:]
	if strings.ContainsAny(after, " \t\r\n/") {
		return "", "", false
	}
	if idx == 0 {
		return "", after, true
	}
	prev, _ := utf8.DecodeLastRuneInString(val[:idx])
	if prev == ' ' || prev == '\t' {
		return val[:idx], after, true
	}
	// Don't intercept URLs, filesystem paths or repeated separators.
	token := val[:idx]
	if split := strings.LastIndexAny(token, " \t，。！？、"); split >= 0 {
		_, n := utf8.DecodeRuneInString(token[split:])
		token = token[split+n:]
	}
	if strings.ContainsAny(token, "/／\\:@") || strings.Contains(token, ".") {
		return "", "", false
	}
	return val[:idx], after, true
}

func mermaidTemplate(id, newline string) (string, bool) {
	var body string
	switch id {
	case "mermaid-flowchart":
		return "flowchart TD" + newline + "    A[Start] --> B[End]", true
	case "mermaid-sequence":
		return "sequenceDiagram" + newline + "    Alice->>Bob: Hello", true
	case "mermaid-state":
		return "stateDiagram-v2" + newline + "    [*] --> Draft" + newline + "    Draft --> Ready", true
	case "mermaid-class":
		return "classDiagram" + newline + "    class Document {" + newline + "        +string Title" + newline + "    }", true
	case "mermaid-er":
		return "erDiagram" + newline + "    NOTE ||--o{ TAG : has", true
	case "mermaid-pie":
		return "pie title Focus Distribution" + newline + `    "Writing" : 70` + newline + `    "Review" : 30`, true
	case "mermaid-mindmap":
		body = "mindmap\n  root((写作计划))\n    初稿\n      结构\n      内容\n    审阅"
	case "mermaid-gantt":
		body = "gantt\n  title 写作排期\n  dateFormat YYYY-MM-DD\n  section 初稿\n  写作 :a1, 2026-01-01, 5d\n  审阅 :a2, after a1, 2d"
	case "mermaid-gitgraph":
		body = "gitGraph\n  commit id:\"开始\"\n  branch draft\n  checkout draft\n  commit id:\"初稿\"\n  checkout main\n  merge draft"
	case "mermaid-timeline":
		body = "timeline\n  title 写作历程\n  section 初稿\n  2026 : 计划 : 写作\n  2027 : 审阅"
	case "mermaid-journey":
		body = "journey\n  title 写作旅程\n  section 初稿\n  计划: 4: 作者\n  审阅: 3: 作者, 编辑"
	case "mermaid-xychart":
		body = "xychart-beta\n  title \"写作进度\"\n  x-axis [周一, 周二, 周三]\n  y-axis \"字数\" 0 --> 1200\n  bar [300, 600, 1000]\n  line [300, 700, 1100]"
	case "mermaid-quadrant":
		body = "quadrantChart\n  title 优先级\n  x-axis 低投入 --> 高投入\n  y-axis 低影响 --> 高影响\n  quadrant-1 计划\n  quadrant-2 优先\n  quadrant-3 暂缓\n  quadrant-4 分工\n  初稿: [0.35, 0.75]"
	default:
		return "", false
	}
	return strings.ReplaceAll(body, "\n", newline), true
}

func buildTable(colLabel string, rows, columns int, newline string) string {
	var table strings.Builder
	for row := 0; row < rows+1; row++ {
		if row > 0 {
			table.WriteString(newline)
		}
		table.WriteByte('|')
		for column := range columns {
			switch row {
			case 0:
				fmt.Fprintf(&table, " %s %d |", colLabel, column+1)
			case 1:
				table.WriteString(" --- |")
			default:
				table.WriteString("   |")
			}
		}
	}
	return table.String()
}

func nextFootnoteNumber(source string) int {
	maxNum := 0
	for i := 0; i+3 < len(source); i++ {
		if source[i] != '[' || source[i+1] != '^' {
			continue
		}
		j := i + 2
		if j >= len(source) || source[j] < '1' || source[j] > '9' {
			continue
		}
		for j < len(source) && source[j] >= '0' && source[j] <= '9' {
			j++
		}
		if j < len(source) && source[j] == ']' {
			if n, err := strconv.Atoi(source[i+2 : j]); err == nil && n > maxNum {
				maxNum = n
			}
			i = j
		}
	}
	return maxNum + 1
}
