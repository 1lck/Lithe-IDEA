// Package terminalui provides workbench controls for a single terminal.
package terminalui

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type searchOptions struct{ MatchCase, WholeWord, Regexp bool }

// FindBar holds one terminal's search input and match position.
type FindBar struct {
	snapshot string
	matches  [][]int

	field ui.Field
	// editor is the field's text, bound once the bar first opens so that opening it can
	// select the query.
	editor         *text.Editor
	query          string
	options        searchOptions
	matchCase      bool
	wholeWord      bool
	regexp         bool
	valid          bool
	history        []string
	historyAt      int
	count, current int
	focus          bool
	// refocus asks the next frame to put the keyboard back on the field after the
	// pointer toggled one of the option boxes, which takes focus for itself.
	refocus bool
}

// Show opens the bar with the keyboard on its field. A first open takes a selection of
// one line as the query; either way the field's text ends up selected, so typing or
// pasting a new query replaces it.
func (f *FindBar) Show(query string) {
	first := f.editor == nil
	if first {
		f.editor = text.NewEditor("")
		f.field.Bind(f.editor)
	}
	if first || !f.focus {
		f.field.SetText(query)
	}
	f.editor.SetSelection(text.Range{Start: 0, End: f.editor.RuneCount()})
	f.historyAt = len(f.history)
	f.focus = true
}

// Hide drops the bar's keyboard focus and the search results it shows while keeping
// its history and options for the next open. The query it remembers is dropped with
// them, so a next open searches again even when the field comes back with the same
// text the view no longer holds any match for.
func (f *FindBar) Hide() {
	f.focus = false
	f.query, f.snapshot, f.matches = "", "", nil
	f.options = searchOptions{}
	f.count, f.current, f.valid = 0, 0, false
}

func (f *FindBar) remember(query string) {
	if query == "" {
		return
	}
	for index, old := range f.history {
		if old == query {
			f.history = append(f.history[:index], f.history[index+1:]...)
			break
		}
	}
	f.history = append(f.history, query)
	if len(f.history) > 20 {
		f.history = f.history[len(f.history)-20:]
	}
	f.historyAt = len(f.history)
}

func (f *FindBar) historyStep(delta int) {
	if len(f.history) == 0 {
		return
	}
	f.historyAt = min(max(f.historyAt+delta, 0), len(f.history))
	query := ""
	if f.historyAt < len(f.history) {
		query = f.history[f.historyAt]
	}
	f.field.SetText(query)
	if f.editor != nil {
		f.editor.SetSelection(text.Range{Start: 0, End: f.editor.RuneCount()})
	}
}

// Search only an explicit, bounded, plain-text snapshot. This does not own
// a screen selection or interpret stream data. Keep the most recent match.
func (f *FindBar) search(snapshot string) {
	f.snapshot, f.matches, f.count, f.current, f.valid = snapshot, nil, 0, 0, true
	if f.query == "" {
		return
	}
	pattern := f.query
	if !f.options.Regexp {
		pattern = regexp.QuoteMeta(pattern)
	}
	if f.options.WholeWord {
		pattern = `\b(?:` + pattern + `)\b`
	}
	if !f.options.MatchCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		f.valid = false
		return
	}
	f.matches = re.FindAllStringIndex(snapshot, -1)
	f.count = len(f.matches)
	f.current = max(0, f.count-1)
}

func (f *FindBar) step(delta int) {
	if f.count > 0 {
		f.current = (f.current + delta + f.count) % f.count
	}
}

func (f *FindBar) match() string {
	if f.count == 0 {
		return ""
	}
	m := f.matches[f.current]
	return f.snapshot[m[0]:m[1]]
}

// FindStyle contains the workbench colors and caption size for this frame.
type FindStyle struct {
	Panel, Subtle gfx.Color
	FontSize      float32
	Language      i18n.Language
}

// Draw declares the visible bar and delegates closing to the owning terminal.
func (f *FindBar) Draw(terminalID int, snapshot string, words *i18n.TerminalMessages, style FindStyle, closeFind func()) {
	ui.Part("term-find" + strconv.Itoa(terminalID))
	id := ui.ID()
	if f.focus || f.refocus {
		ui.Canvas().RequestFocus(id)
		f.focus, f.refocus = false, false
	}
	options := searchOptions{MatchCase: f.matchCase, WholeWord: f.wholeWord, Regexp: f.regexp}
	if query := f.field.Text(); query != f.query || options != f.options || snapshot != f.snapshot {
		f.query, f.options = query, options
		f.search(snapshot)
	}
	ui.Part("term-find-row" + strconv.Itoa(terminalID))
	ui.Row().FillWidth().PadX(8).PadY(4).Items(ui.Center).Gap(6).Background(style.Panel).Children(func() {
		field := ui.TextField(&f.field, words.Find, words.Find, ui.WithID(id)).Icon(icons.Search).Grow(1).MinWidth(0).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			if event.Release {
				return gfx.EventResult{}
			}
			switch event.Key {
			case gfx.KeyEscape:
				// A field's key handler runs while the page routes the key, outside
				// its declaration: closing is a state change, as the editor's Find
				// closes, and the Repaint asks for the frame that shows the bar gone.
				closeFind()
				return gfx.EventResult{Handled: true, Repaint: true}
			case gfx.KeyUp:
				f.historyStep(-1)
				return gfx.EventResult{Handled: true}
			case gfx.KeyDown:
				f.historyStep(1)
				return gfx.EventResult{Handled: true}
			}
			return gfx.EventResult{}
		})
		if field.Submitted() {
			f.remember(f.query)
			if f.valid {
				f.step(-1)
			}
		}
		label := words.FindNone
		if !f.valid && f.query != "" {
			label = i18n.Shared(style.Language, "desktop.editorFind.invalidPattern")
		} else if f.count > 0 {
			label = words.FindCount(strconv.Itoa(f.current+1), strconv.Itoa(f.count))
		}
		if f.query != "" {
			ui.Text(label).FontSize(style.FontSize).Color(style.Subtle).Shrink(0)
		}
		ui.Key("previous")
		if ui.Button(words.FindPrevious).Icon(icons.ChevronUp).IconOnly().Ghost().Disabled(f.count == 0).
			Tooltip(words.FindPrevious).Clicked() {
			f.step(-1)
		}
		ui.Key("next")
		if ui.Button(words.FindNext).Icon(icons.ChevronDown).IconOnly().Ghost().Disabled(f.count == 0).
			Tooltip(words.FindNext).Clicked() {
			f.step(1)
		}
		ui.Key("close")
		if ui.Button(words.FindClose).Icon(icons.X).IconOnly().Ghost().Tooltip(words.FindClose).Clicked() {
			ui.After(closeFind)
		}
	})
	if f.count > 0 {
		m := f.matches[f.current]
		left, right := f.snapshot[:m[0]], f.snapshot[m[1]:]
		left = left[strings.LastIndexByte(left, '\n')+1:]
		if i := strings.IndexByte(right, '\n'); i >= 0 {
			right = right[:i]
		}
		if len(left) > 60 {
			left = left[len(left)-60:]
			for len(left) > 0 && !utf8.RuneStart(left[0]) {
				left = left[1:]
			}
		}
		ui.Row().FillWidth().PadX(8).Background(style.Panel).Children(func() {
			ui.Text(left).Color(style.Subtle).Shrink(1).MinWidth(0).Ellipsis()
			ui.Text(f.match()).Bold().Shrink(1).MinWidth(0).Ellipsis()
			ui.Text(right).Color(style.Subtle).Shrink(1).MinWidth(0).Ellipsis()
		})
	}
	ui.Part("term-find-options" + strconv.Itoa(terminalID))
	ui.Row().FillWidth().PadX(8).PadY(4).Items(ui.Center).Gap(18).Background(style.Panel).Children(func() {
		ui.Part("case")
		if ui.Checkbox(&f.matchCase, i18n.Shared(style.Language, "desktop.editorFind.case")).Changed() {
			f.refocus = true
		}
		ui.Part("word")
		if ui.Checkbox(&f.wholeWord, i18n.Shared(style.Language, "desktop.editorFind.word")).Changed() {
			f.refocus = true
		}
		ui.Part("regex")
		if ui.Checkbox(&f.regexp, i18n.Shared(style.Language, "desktop.editorFind.regex")).Changed() {
			f.refocus = true
		}
	})
}
