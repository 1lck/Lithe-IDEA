// Package terminalui provides workbench controls for a single terminal.
package terminalui

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// FindBar holds one terminal's search input and match position.
type FindBar struct {
	field ui.Field
	// editor is the field's text, bound once the bar first opens so that opening it can
	// select the query.
	editor         *text.Editor
	query          string
	count, current int
	focus          bool
}

// Show opens the bar with the keyboard on its field. A first open takes a selection of
// one line as the query; either way the field's text ends up selected, so typing or
// pasting a new query replaces it.
func (f *FindBar) Show(query string) {
	if f.editor == nil {
		f.editor = text.NewEditor("")
		f.field.Bind(f.editor)
		f.field.SetText(query)
	}
	f.editor.SetSelection(text.Range{Start: 0, End: f.editor.RuneCount()})
	f.focus = true
}

// FindStyle contains the workbench colors and caption size for this frame.
type FindStyle struct {
	Panel, Subtle gfx.Color
	FontSize      float32
}

// Draw declares the visible bar and delegates closing to the owning terminal.
func (f *FindBar) Draw(c ui.C, terminalID int, view *termview.View, words *i18n.TerminalMessages, style FindStyle, closeFind func()) {
	id := ui.ID(c.Part("term-find" + strconv.Itoa(terminalID)))
	if f.focus {
		c.Canvas().RequestFocus(id)
		f.focus = false
	}
	if query := f.field.Text(); query != f.query {
		f.query = query
		f.count, f.current = view.Find(query)
	}
	ui.Row(c.Part("term-find-row" + strconv.Itoa(terminalID))).FillWidth().PadX(8).PadY(4).Items(ui.Center).Gap(6).Background(style.Panel).Children(func() {
		field := ui.TextField(c, &f.field, words.Find, words.Find, ui.WithID(id)).Icon(icons.Search).Grow(1).MinWidth(0)
		if field.Submitted() {
			f.count, f.current = view.FindStep(-1)
		}
		label := words.FindNone
		if f.count > 0 {
			label = words.FindCount(strconv.Itoa(f.current+1), strconv.Itoa(f.count))
		}
		if f.query != "" {
			ui.Text(c, label).FontSize(style.FontSize).Color(style.Subtle).Shrink(0)
		}
		if ui.Button(c.Key("previous"), words.FindPrevious).Icon(icons.ChevronUp).IconOnly().Ghost().Disabled(f.count == 0).
			Tooltip(words.FindPrevious).Clicked() {
			f.count, f.current = view.FindStep(-1)
		}
		if ui.Button(c.Key("next"), words.FindNext).Icon(icons.ChevronDown).IconOnly().Ghost().Disabled(f.count == 0).
			Tooltip(words.FindNext).Clicked() {
			f.count, f.current = view.FindStep(1)
		}
		if ui.Button(c.Key("close"), words.FindClose).Icon(icons.X).IconOnly().Ghost().Tooltip(words.FindClose).Clicked() {
			c.After(closeFind)
		}
	})
}
