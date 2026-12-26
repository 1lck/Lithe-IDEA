package ui

import (
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"

	"alma-herdr/i18n"
	"alma-herdr/theme"
	"alma-herdr/transcript"
)

const (
	codeSize     = 11.375 // of the code a tool was given
	codeLine     = 17.0625
	codePad      = 13
	outputSize   = 12 // of what a tool printed
	outputLine   = 19.5
	outputHeight = 260 // of output before it scrolls within itself
	printedLine  = 17.25
	printedShown = 220 // of what a command printed before it folds
)

// monoText is code, or what a program printed, as the chat shows it: text the
// user can select, copy and follow the links of.
type monoText struct {
	text, language string
	lines          textview.Strings
	columns        int // of the longest line
	revision       uint64
	view           textview.View
	runs           [][]components.MarkdownCodeRun // of every line, when it is code
}

// mono is the text shown for key. Its lines are split again only when it changes.
func (ps *paneState) mono(key, content, language string) *monoText {
	m := ps.monos[key]
	if m == nil {
		m = &monoText{}
		ps.monos[key] = m
	}
	if m.revision == 0 || m.text != content || m.language != language {
		m.text, m.language = content, language
		m.revision++
		m.lines, m.runs, m.columns = nil, nil, 0
		content = strings.TrimRight(transcript.StripANSI(content), "\r\n ")
		var state codeState
		for line := range strings.SplitSeq(content, "\n") {
			line = expandTabs(strings.TrimRight(line, "\r"))
			m.lines = append(m.lines, line)
			m.columns = max(m.columns, cells(line))
			if language != "" {
				m.runs = append(m.runs, state.highlight(language, line, nil))
			}
		}
	}
	return m
}

// cells is how many columns line takes.
func cells(line string) (n int) {
	for _, r := range line {
		n += text.CellWidth(r)
	}
	return n
}

// expandTabs puts spaces up to the next stop of eight for every tab of line.
func expandTabs(line string) string {
	if !strings.Contains(line, "\t") {
		return line
	}
	const stop = 8
	var b strings.Builder
	column := 0
	for part, rest, more := strings.Cut(line, "\t"); ; part, rest, more = strings.Cut(rest, "\t") {
		b.WriteString(part)
		if !more {
			return b.String()
		}
		column += cells(part)
		n := stop - column%stop
		b.WriteString(strings.Repeat(" ", n))
		column += n
	}
}

// spec is how m shows in size and ink.
func (m *monoText) spec(a *App, p theme.Palette, label string, size, line float32, ink gfx.Color) textview.Spec {
	return textview.Spec{
		Label:      label,
		Source:     m.lines,
		Font:       gfx.TextStyle{Size: size, Color: ink, Mono: true, MonoFace: p.Terminal.Face},
		LineHeight: line,
		Selection:  p.MarkdownLook().Selection,
		Revision:   m.revision,
		Menu: func(items *ui.MenuItems) {
			if items.Item(i18n.T("chat.messageMenu.copy", "Copy")).Icon(iconCopy).Clicked() {
				chosen := m.view.Text()
				if chosen == "" {
					chosen = strings.Join(m.lines, "\n")
				}
				a.report(ui.SetClipboardText(chosen))
			}
		},
		Open: func(n int, span textview.Span) {
			a.report(app.OpenURL(address(m.lines[n][span.From:span.To])))
		},
	}
}

// links underlines the addresses of line in ink.
func (m *monoText) links(p theme.Palette, ink gfx.Color) func(int, string, []textview.Span) []textview.Span {
	return func(_ int, line string, dst []textview.Span) []textview.Span {
		for _, w := range addressesIn(line) {
			dst = append(dst, textview.Span{From: w.from, To: w.to, Color: ink, Hover: p.Foreground, Underline: true, Link: true, Label: w.url})
		}
		return dst
	}
}

// renderCode draws the code a tool was given in a card of its own. A line wider
// than the card scrolls sideways: broken, a command no longer reads as one.
func (a *App) renderCode(p theme.Palette, ps *paneState, key, code, language string) {
	m := ps.mono("code:"+key, code, language)
	colors := p.MarkdownLook().Code
	spec := m.spec(a, p, language, codeSize, codeLine, p.Code.Text)
	spec.PadX, spec.PadY, spec.Scroll = codePad, codePad, true
	cell, _ := ui.Canvas().MonoCellSize(codeSize, p.Terminal.Face)
	spec.ContentWidth = float32(m.columns)*cell + 2*codePad
	spec.Spans = func(n int, _ string, dst []textview.Span) []textview.Span {
		if n >= len(m.runs) {
			return dst
		}
		for _, r := range m.runs[n] {
			dst = append(dst, textview.Span{From: r.Start, To: r.End, Color: colors[r.Class], Italic: r.Class == components.CodeComment})
		}
		return dst
	}
	ui.Column().FillWidth().MinWidth(0).Radius(theme.RadiusRow).Border(1, p.Border).Background(p.Canvas).Clip().Children(func() {
		ui.Key(key)
		m.view.Declare(spec).FillWidth().Height(float32(len(m.lines))*codeLine + 2*codePad)
	})
}

// renderResult draws what a tool gave back, right on the chat. What is long
// scrolls within itself, so that the steps after it stay near.
func (a *App) renderResult(p theme.Palette, ps *paneState, key, text string, ink gfx.Color) {
	m := ps.mono(key, text, "")
	spec := m.spec(a, p, i18n.T("lithe.tool.output", "Output"), outputSize, outputLine, ink)
	spec.Wrap = true
	spec.Spans = m.links(p, ink)
	ui.Key(key)
	ui.Scroll().Scrollbars().FillWidth().MinWidth(0).MaxHeight(outputHeight).Shrink(0).Children(func() {
		m.view.Declare(spec)
	})
}

// renderPrinted draws what a command typed to the CLI printed, the top of it when
// it is long.
func (a *App) renderPrinted(p theme.Palette, ps *paneState, key, text string) {
	m := ps.mono(key, text, "")
	spec := m.spec(a, p, i18n.T("lithe.tool.output", "Output"), 11.5, printedLine, p.MutedForeground)
	spec.PadX, spec.PadY, spec.Scroll = 9.75, 6.5, true
	cell, _ := ui.Canvas().MonoCellSize(11.5, p.Terminal.Face)
	spec.ContentWidth = float32(m.columns)*cell + 2*spec.PadX
	spec.Spans = m.links(p, p.MutedForeground)
	height := float32(len(m.lines))*printedLine + 2*spec.PadY
	long, open := height > printedShown, ps.unfolded(key, false)
	if long && !open {
		height = printedShown
	}
	ui.Column().Width(spec.ContentWidth+2).MaxWidthPercent(100).MinWidth(0).Radius(8).Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.4)).Clip().Children(func() {
		ui.Key(key)
		m.view.Declare(spec).FillWidth().Height(height)
	})
	if long {
		more := i18n.T("herdr.chat.outputMore", "Show all")
		if open {
			more = i18n.T("herdr.chat.outputLess", "Show less")
		}
		renderMore(p, ps, key, more, open)
	}
}
