package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/workbench/terminalui"
	"github.com/vivaui/viva/gfx"
)

// terminalFindMaxQuery bounds, in characters, the query a selection fills Find with, so a
// whole selected screen costs no more than a selected word.
const terminalFindMaxQuery = 256

// terminalFind owns the visibility of one terminal's search bar.
type terminalFind struct {
	open     bool
	bar      terminalui.FindBar
	snapshot string
}

func (f *terminalFind) show(selection string) {
	f.bar.Show(terminalFindQuery(selection))
	f.open = true
}

// terminalFindQuery is a terminal selection as a Find query, or "" when it is not one
// that can be searched: Find matches within a line, so a selection crossing a line
// break finds nothing and is left out, as Windows Terminal leaves it out. The query is
// cut to terminalFindMaxQuery characters, with trailing blanks dropped.
func terminalFindQuery(selected string) string {
	if strings.ContainsAny(selected, "\r\n") {
		return ""
	}
	end, kept := len(selected), 0
	for index := range selected {
		if kept == terminalFindMaxQuery {
			end = index
			break
		}
		kept++
	}
	return strings.TrimRight(selected[:end], " \t")
}

// focusedTerminalTab is the terminal whose grid has the keyboard.
func (a *App) focusedTerminalTab(id gfx.ID) *terminal {
	if p := a.project; p != nil {
		for _, t := range p.terms.list {
			if t.view.Owns(id) {
				return t
			}
		}
	}
	return nil
}

// openingSelection snapshots the initial query before a deferred command changes focus.
func (f *terminalFind) openingSelection(view *termview.View) string {
	if f.open {
		return ""
	}
	return view.SelectionText()
}

// An advertised native Find owns the query and gets exactly one dispatch.
// Without it, search a frozen snapshot, never raw stream bytes.
func (a *App) openTerminalFind(t *terminal, surface actionSurface) {
	if t.view.Features()&nativeplugin.TerminalFind != 0 {
		if !t.view.Find() {
			return
		}
	} else {
		t.find.snapshot = t.view.RetainedText(nativeplugin.TerminalMaxTextBytes)
		t.find.show(t.find.openingSelection(t.view))
	}
	a.performed("terminal.find.open", surface)
}

// terminalFindBar declares the Find bar over a terminal while it is open: the query,
// the match count, previous and next, and close. Typing searches again.
func (a *App) terminalFindBar(t *terminal) {
	style := terminalui.FindStyle{Panel: a.colors.Panel, Subtle: a.colors.Subtle, FontSize: a.theme.Metrics.FontSizeS, Language: a.language()}
	t.find.bar.Draw(t.id, t.find.snapshot, &a.text.Terminal, style, func() { a.closeTerminalFind(t) })
}

// closeTerminalFind hides the bar, drops its selection and gives the keyboard back
// to the terminal.
func (a *App) closeTerminalFind(t *terminal) {
	t.find.snapshot = ""
	t.find.open = false
	t.find.bar.Hide()
	a.focusTerminal(t.id)
	t.refocusGrid = true
}
