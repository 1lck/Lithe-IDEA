package workbench

import (
	"net/url"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/workbench/terminalui"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// terminalFindMaxQuery bounds, in characters, the query a selection fills Find with, so a
// whole selected screen costs no more than a selected word.
const terminalFindMaxQuery = 256

// terminalFind owns the visibility of one terminal's search bar.
type terminalFind struct {
	open bool
	bar  terminalui.FindBar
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

// terminalFindBar declares the Find bar over a terminal while it is open: the query,
// the match count, previous and next, and close. Typing searches again.
func (a *App) terminalFindBar(c ui.C, t *terminal) {
	style := terminalui.FindStyle{Panel: a.colors.Panel, Subtle: a.colors.Subtle, FontSize: a.theme.Metrics.FontSizeS}
	t.find.bar.Draw(c, t.id, t.view, &a.text.Terminal, style, func() { a.closeTerminalFind(t) })
}

// closeTerminalFind hides the bar, drops its selection and gives the keyboard back
// to the terminal.
func (a *App) closeTerminalFind(t *terminal) {
	t.view.FindClear()
	t.find = terminalFind{}
	a.focusTerminal(t.id)
	t.refocusGrid = true
}

// openTerminalLink opens a link clicked in a terminal: a web address in the system
// browser. Other schemes a program may emit through OSC 8 are not opened.
func (a *App) openTerminalLink(target string) {
	if !isWebURL(target) {
		return
	}
	a.post(func(a *App) {
		a.performed("terminal.link.open", surfaceButton)
		if err := openURL(target); err != nil {
			a.operationFailed("open_url", err)
			a.notifyError(a.text.Terminal.OpenLinkFailed(err.Error()))
		}
	})
}

// isWebURL reports whether address is an http or https address with a host.
func isWebURL(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != ""
}
