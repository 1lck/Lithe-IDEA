package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

const (
	railInset  = 11 // from the edge of the chat to the rows on the rail
	toolPadX   = 6.5
	toolIndent = toolPadX + 11.375 + 6.5 // a tool's detail stands under its name
	liveTail   = 4                       // steps that show while the CLI is at it
	diffShown  = 120                     // lines of a diff before it folds
)

// renderSteps draws a run of thinking and tool calls as one line that unfolds.
// While the CLI is at it the last steps show under the line.
func (a *App) renderSteps(p theme.Palette, ps *paneState, b chatBlock, live bool, width float32) {
	var tools []*core.ToolCall
	var running *core.ToolCall
	failed, thought := false, false
	var took time.Duration
	for i, it := range b.items {
		if it.Tool == nil {
			thought = true
			took += b.thoughts[i]
			continue
		}
		tools = append(tools, it.Tool)
		failed = failed || it.Tool.IsError
		if live && !it.Tool.Done && running == nil {
			running = it.Tool
		}
	}
	if len(tools) == 0 {
		ui.Column().FillWidth().Gap(11.375).Children(func() {
			for i, it := range b.items {
				last := live && i == len(b.items)-1
				a.renderThinking(p, ps, it, b.thoughts[i], last, last, width)
			}
		})
		return
	}
	summary := stepsSummary(tools)
	switch {
	case running != nil && running.Summary != "":
		summary = running.Summary
	case running != nil:
		summary = toolTitle(running.Name)
	case live && b.items[len(b.items)-1].Kind == core.ItemThinking:
		summary = i18n.T("herdr.chat.thinking", "Thinking")
	case !live && thought:
		summary = thoughtFor(took) + " · " + summary
	}
	key := "steps:" + b.key()
	open := ps.unfolded(key, false)
	over := ui.Look{}.Color(p.Foreground)
	ink := p.MutedForeground
	ui.Key(key)
	head := ui.ButtonBase(summary).Self(ui.Start).MaxWidthPercent(100).MinWidth(0).Shrink(1).Gap(3.25).Items(ui.Center)
	head.Children(func() {
		if live {
			ui.Spinner().Size(9.75, 9.75).Shrink(0).MarginRight(1.625)
		} else {
			ui.Icon(iconWrench).Size(11.375, 11.375).Color(ink).Shrink(0).MarginRight(1.625).StateFrom(head).Hover(over)
		}
		ui.Text(summary).FontSize(theme.FontBody).Color(ink).Ellipsis().Shrink(1).MinWidth(0).StateFrom(head).Hover(over)
		if took := core.FormatStepDuration(b.span); took != "" && !live {
			ui.Text(took).FontSize(theme.FontBody).Color(ink.WithAlpha(ink.Alpha * .6)).Shrink(0).MarginLeft(3.25)
		}
		if failed && !live {
			ui.Icon(iconAlertCircle).Size(9.75, 9.75).Color(ink).Shrink(0).MarginLeft(1.625).StateFrom(head).Hover(over)
		}
		renderChevron(p, open, ink).StateFrom(head).Hover(over)
	})
	if head.Clicked() {
		ps.fold(key, open, head)
	}
	from := 0
	if !open {
		if !live {
			return
		}
		from = max(0, len(b.items)-liveTail)
	}
	ui.Row().FillWidth().MinWidth(0).PadSides(6, 0, 3, 5).Gap(5).Children(func() {
		ui.Container().Width(1).FillHeight().Background(p.Border).Shrink(0)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
			for i, it := range b.items[from:] {
				i += from
				if it.Kind == core.ItemThinking {
					last := live && i == len(b.items)-1
					ui.Column().FillWidth().PadX(toolPadX).Children(func() {
						a.renderThinking(p, ps, it, b.thoughts[i], last, open || last, width-railInset-2*toolPadX)
					})
					continue
				}
				a.renderTool(p, ps, it.Tool, width-railInset)
			}
		})
	})
}

// renderThinking draws what the CLI thought under a line that folds it.
func (a *App) renderThinking(p theme.Palette, ps *paneState, it core.ChatItem, took time.Duration, live, unfolded bool, width float32) {
	title := i18n.T("herdr.chat.thinking", "Thinking")
	if !live {
		title = thoughtFor(took)
	}
	text := strings.TrimSpace(it.Text)
	key := "think:" + it.ID
	open := ps.unfolded(key, unfolded) && text != ""
	ui.Column().FillWidth().MinWidth(0).Gap(3.25).Children(func() {
		ui.Key(key)
		head := ui.ButtonBase(title).Self(ui.Start).Gap(3.25).Items(ui.Center)
		over := ui.Look{}.Color(p.Foreground)
		head.Children(func() {
			ui.Text(title).FontSize(12).LineHeight(16.8).Color(p.MutedForeground).StateFrom(head).Hover(over)
			if text != "" {
				renderChevron(p, open, p.MutedForeground).StateFrom(head).Hover(over)
			}
		})
		if head.Clicked() && text != "" {
			ps.fold(key, open, head)
		}
		if open {
			a.renderMarkdown(p, ps, it.ID, text, width, true)
		}
	})
}

// renderTool draws a call as a line: what it is, the gist of it and how it went.
// Its detail unfolds under the name.
func (a *App) renderTool(p theme.Palette, ps *paneState, t *core.ToolCall, width float32) {
	key := "tool:" + t.ID
	open := ps.unfolded(key, false)
	gist := cleanSingleLine(transcript.ToolGist(t))
	if gist == "" {
		gist = cleanSingleLine(t.FilePath + t.Command)
	}
	ink := p.Foreground.WithAlpha(.8)
	if t.IsError {
		ink = p.Destructive
	}
	ui.Column().FillWidth().MinWidth(0).Children(func() {
		ui.Key(key)
		row := ui.ButtonBase(strings.TrimSpace(t.Name + " " + gist)).FillWidth().MinWidth(0).Height(theme.ToolRowHeight).Gap(6.5).PadX(toolPadX).
			Radius(theme.RadiusRow).Items(ui.Center).Hover(ui.Look{}.Background(p.Hover))
		row.Children(func() {
			ui.Icon(toolIcon(t.Name)).Size(11.375, 11.375).Color(p.MutedForeground.WithAlpha(.8)).Shrink(0)
			ui.Text(t.Name).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(ink).Shrink(0)
			ui.Text(gist).FontSize(11.5).Mono().Color(p.MutedForeground).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			renderToolStatus(p, t)
		})
		if row.Clicked() {
			ps.fold(key, open, row)
		}
		if open {
			ui.Column().FillWidth().MinWidth(0).PadSides(3, toolPadX, 6, toolIndent).Gap(8.125).Children(func() {
				a.renderToolDetail(p, ps, t, width-toolIndent-toolPadX)
			})
		}
		if len(t.ResultImages) > 0 {
			ui.Flow().FillWidth().Gap(6.5).LineGap(6.5).PadSides(3, toolPadX, 6, toolIndent).Children(func() {
				for i, im := range t.ResultImages {
					a.renderPicture(p, t.ID+"/"+strconv.Itoa(i), im.URL, 200)
				}
			})
		}
	})
}

func renderToolStatus(p theme.Palette, t *core.ToolCall) {
	switch {
	case !t.Done:
		ui.Spinner().Size(11.375, 11.375).Shrink(0)
	case t.IsError:
		ui.Icon(iconAlertCircle).Size(11.375, 11.375).Color(p.Destructive).Shrink(0)
	default:
		ui.Icon(iconCheck).Size(11.375, 11.375).Color(p.MutedForeground.WithAlpha(.7)).Shrink(0)
	}
}

// renderToolDetail draws what a call was given and what it gave back.
func (a *App) renderToolDetail(p theme.Palette, ps *paneState, t *core.ToolCall, width float32) {
	d := transcript.ExtractToolDetail(t)
	if d.Code == "" && len(t.Input) == 0 {
		d.Code, d.Language, d.Fields = t.Command, "bash", t.Fields
	}
	diffs := toolDiffs(t)
	switch {
	case len(diffs) > 0:
		for i, diff := range diffs {
			a.renderDiff(p, ps, t.ID+"/"+strconv.Itoa(i), diff)
		}
	case strings.TrimSpace(d.Code) != "":
		a.renderCode(p, ps, t.ID, d.Code, d.Language, width)
	case len(d.Todos) > 0:
		renderTodos(p, d.Todos)
	case len(d.Fields) > 0:
		renderFields(p, d.Fields)
	}
	if path := d.FilePath; path != "" && len(diffs) == 0 {
		ui.Wrap(path).FontSize(11.5).LineHeight(17.25).Mono().Color(p.MutedForeground)
	}
	if strings.TrimSpace(t.Result) != "" && (len(d.Todos) == 0 || t.IsError) {
		ink := p.MutedForeground
		if t.IsError {
			ink = p.Destructive
		}
		ui.Column().FillWidth().MinWidth(0).Items(ui.Start).Gap(3.25).Children(func() {
			a.renderOutput(p, ps, "result:"+t.ID, t.Result, ink)
		})
	}
}

// renderCode draws code as the block of a reply does.
func (a *App) renderCode(p theme.Palette, ps *paneState, key, code, language string, width float32) {
	fence := "```"
	for strings.Contains(code, fence) {
		fence += "`"
	}
	a.renderMarkdown(p, ps, "code:"+key, fence+language+"\n"+strings.TrimRight(code, "\n")+"\n"+fence, width, true)
}

func renderTodos(p theme.Palette, todos []core.TodoItem) {
	ui.Column().FillWidth().Gap(4.875).Children(func() {
		for _, todo := range todos {
			icon, mark, ink := iconCircle, p.MutedForeground, p.Foreground
			switch todo.Status {
			case "completed":
				icon, ink = iconCircleCheck, p.MutedForeground
			case "in_progress":
				icon, mark = iconCircleDot, p.Foreground
			}
			ui.Row().FillWidth().Gap(6.5).Items(ui.Start).Children(func() {
				ui.Icon(icon).Size(11.375, 11.375).Color(mark).Shrink(0).MarginTop(2.5)
				text := ui.Wrap(todo.Content).FontSize(theme.FontControl).LineHeight(17.5).Color(ink).Grow(1).Shrink(1).MinWidth(0)
				if todo.Status == "completed" {
					text.Strike()
				}
			})
		}
	})
}

func renderFields(p theme.Palette, fields []core.ToolField) {
	ui.Column().FillWidth().MinWidth(0).Gap(3.25).Children(func() {
		for _, f := range fields {
			ui.Row().FillWidth().MinWidth(0).Gap(9.75).Items(ui.Start).Children(func() {
				ui.Text(f.Key).FontSize(12).LineHeight(19.5).Color(p.MutedForeground.WithAlpha(.8)).MinWidth(65).Shrink(0)
				ui.Wrap(f.Value).FontSize(12).LineHeight(19.5).Mono().Color(p.Foreground.WithAlpha(.85)).Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
}

// renderDiff draws a change as numbered lines, red out and green in.
func (a *App) renderDiff(p theme.Palette, ps *paneState, key string, d transcript.DiffHunk) {
	lines := computeLineDiff(d.OldString, d.NewString)
	key = "diff:" + key
	total, open := len(lines), ps.unfolded(key, false)
	if !open {
		lines = lines[:min(total, diffShown)]
	}
	ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusControl).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.4)).Clip().Children(func() {
		if d.FilePath != "" {
			ui.Text(d.FilePath).FontSize(theme.FontMeta).Mono().Color(p.MutedForeground).Ellipsis().FillWidth().PadSides(4.875, 8.125, 4.875, 8.125)
			ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.6))
		}
		for _, l := range lines {
			mark, number, ink, fill := " ", l.newLine, p.MutedForeground, gfx.Color{}
			switch l.op {
			case '-':
				mark, number, ink, fill = "-", l.oldLine, p.DiffDelFg, p.DiffDelBg
			case '+':
				mark, ink, fill = "+", p.DiffAddFg, p.DiffAddBg
			}
			row := ui.Row().FillWidth().MinHeight(18).PadRight(8)
			if fill.Alpha > 0 {
				row.Background(fill)
			}
			row.Children(func() {
				ui.Row().Width(45.5).PadRight(6.5).Justify(ui.End).Shrink(0).Children(func() {
					ui.Text(strconv.Itoa(number) + " " + mark).FontSize(11.375).LineHeight(18).Mono().Color(ink)
				})
				ui.Wrap(untab(l.text)).FontSize(11.375).LineHeight(18).Mono().Color(p.Foreground).Grow(1).Shrink(1).MinWidth(0)
			})
		}
	})
	if total > diffShown {
		more := i18n.T("herdr.prompt.showAll", "Show all {{count}} lines", "count", strconv.Itoa(total))
		if open {
			more = i18n.T("herdr.chat.outputLess", "Show less")
		}
		renderMore(p, ps, key, more, open)
	}
}

// renderSubagent draws work given to a subagent, which stands on its own: what it
// is to do, and what it was told and answered once unfolded.
func (a *App) renderSubagent(p theme.Palette, ps *paneState, it core.ChatItem, width float32) {
	t := it.Tool
	text := func(k string) string {
		s, _ := t.Input[k].(string)
		return strings.TrimSpace(s)
	}
	title, kind := text("description"), text("subagent_type")
	if title == "" {
		title = t.Summary
	}
	if title == "" {
		title = i18n.T("herdr.subagent.title", "Subagent")
	}
	if kind == "" {
		kind = t.Name
	}
	key := "agent:" + t.ID
	open := ps.unfolded(key, false)
	edge := p.Border.WithAlpha(.6)
	if t.IsError {
		edge = p.Destructive.WithAlpha(.35)
	}
	ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusComposer).Background(p.Card).Border(1, edge).Clip().Children(func() {
		ui.Key(key)
		b := ui.ButtonBase(title).FillWidth().MinWidth(0).Gap(11.375).Items(ui.Center).PadSides(9.75, 13, 9.75, 11.375).Hover(ui.Look{}.Background(p.Hover))
		b.Children(func() {
			badge, ink := iconCheck, p.Foreground.WithAlpha(.6)
			switch {
			case !t.Done:
				badge, ink = iconCircleDot, p.MutedForeground
			case t.IsError:
				badge, ink = iconAlertCircle, p.Destructive
			}
			renderTile(p, iconUsers, badge, ink)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(title).FontSize(13.5).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().FillWidth().MinWidth(0)
				ui.Text(kind).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.MutedForeground).Ellipsis().MinWidth(0)
			})
			if !t.Done {
				renderWorkingDots(p.MutedForeground, 13)
			} else if took := core.FormatStepDuration(t.FinishedAt.Sub(t.StartedAt)); took != "" && !t.StartedAt.IsZero() {
				ui.Text(took).FontSize(11.5).Color(p.MutedForeground.WithAlpha(.75)).Shrink(0)
			}
			renderChevron(p, open, p.MutedForeground.WithAlpha(.5))
		})
		if b.Clicked() {
			ps.fold(key, open, b)
		}
		if !open {
			return
		}
		ui.Container().FillWidth().Height(1).Background(p.Border.WithAlpha(.55))
		ui.Column().FillWidth().MinWidth(0).PadSides(10, 12, 10, 12).Gap(10).Children(func() {
			if prompt := text("prompt"); prompt != "" {
				ui.Row().FillWidth().MinWidth(0).Gap(9).Children(func() {
					ui.Container().Width(2).FillHeight().Background(p.Border).Shrink(0)
					ui.Wrap(prompt).FontSize(theme.FontControl).LineHeight(19.4).MaxLines(12).Color(p.MutedForeground).Grow(1).Shrink(1).MinWidth(0)
				})
			}
			if report := strings.TrimSpace(t.Result); report != "" {
				a.renderMarkdown(p, ps, "report:"+t.ID, report, width-26, true)
			}
		})
	})
}

// answered reports whether answer has label among those that were chosen:
// "question"="one, two".
func answered(answer, label string) bool {
	for _, before := range []string{`="`, `, `} {
		for _, after := range []string{`"`, `, `} {
			if strings.Contains(answer, before+label+after) {
				return true
			}
		}
	}
	return false
}

// renderQuestion draws what the CLI asked the user and what the answer was.
func (a *App) renderQuestion(p theme.Palette, t *core.ToolCall) {
	answer := strings.TrimSpace(t.Result)
	ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusCard).Border(1, p.Border.WithAlpha(.6)).Background(p.Card).PadSides(9.75, 13, 9.75, 13).Gap(6.5).Children(func() {
		found := false
		for _, q := range transcript.ParseAskQuestions(t.Input) {
			ui.Wrap(q.Question).FontSize(theme.FontBody).LineHeight(18.5).Weight(gfx.WeightMedium).Color(p.Foreground)
			for _, o := range q.Options {
				chosen := answered(answer, o.Label)
				found = found || chosen
				icon, ink := iconCircle, p.MutedForeground
				if chosen {
					icon, ink = iconCircleCheck, p.Foreground
				}
				ui.Row().FillWidth().MinWidth(0).Gap(6.5).Items(ui.Center).Children(func() {
					ui.Icon(icon).Size(11.375, 11.375).Color(ink).Shrink(0)
					ui.Text(o.Label).FontSize(theme.FontControl).Color(ink).Ellipsis().Shrink(1).MinWidth(0)
				})
			}
		}
		if !found && answer != "" {
			ink := p.MutedForeground
			if t.IsError {
				ink = p.Destructive
			}
			ui.Wrap(answer).FontSize(12).LineHeight(17).MaxLines(4).Color(ink)
		}
	})
}
