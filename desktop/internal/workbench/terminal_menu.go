package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// terminalMenu declares the context menu of terminal t's control: copy the selection, paste
// the clipboard, select everything; find in the output and clear it; start a new shell once the
// old one ended, and close the tab. Copy, Paste and Find show the terminal's own chords.
func (a *App) terminalMenu(c ui.C, box ui.Box, t *terminal) {
	p := a.project
	if p == nil {
		return
	}
	lang := a.language()
	ui.ContextMenu(c, box, func(menu *ui.MenuItems) {
		menu.WidthRange(200, 280)
		keys := termview.ChordModifiers()
		ended := t.view.Ended()
		if menu.Item(i18n.Shared(lang, "menu.copy")).Icon(a.actionIcon(actionicons.Copy)).Keys(keys, "c").Disabled(!t.view.HasSelection()).Clicked() {
			text := t.view.SelectionText()
			c.After(func() {
				a.performed("terminal.copy", surfaceContextMenu)
				_ = app.SetClipboardText(text)
			})
		}
		if menu.Item(i18n.Shared(lang, "menu.paste")).Icon(a.actionIcon(actionicons.Paste)).Keys(keys, "v").Disabled(ended).Clicked() {
			c.After(func() {
				a.performed("terminal.paste", surfaceContextMenu)
				t.view.PasteClipboard()
				a.focusTerminal(t.id)
			})
		}
		if menu.Item(i18n.Shared(lang, "menu.selectAll")).Clicked() {
			c.After(func() {
				a.performed("terminal.selectAll", surfaceContextMenu)
				t.view.SelectAll()
			})
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "menu.find")).Icon(a.actionIcon(actionicons.Search)).Keys(keys, "f").Clicked() {
			selection := ""
			if !t.find.open && t.view.HasSelection() {
				selection = t.view.SelectionText()
			}
			c.After(func() {
				a.performed("terminal.find.open", surfaceContextMenu)
				t.find.show(selection)
			})
		}
		if menu.Item(i18n.Shared(lang, "ui.clear")).Clicked() {
			c.After(func() {
				a.performed("terminal.clear", surfaceContextMenu)
				t.view.Clear()
			})
		}
		menu.Separator()
		if ended && menu.Item(i18n.Shared(lang, "native.restart")).Clicked() {
			c.After(func() {
				a.performed("terminal.restart", surfaceContextMenu)
				t.view.Restart()
			})
		}
		if menu.Item(i18n.Shared(lang, "terminal.contextClose")).Icon(a.actionIcon(actionicons.Close)).Clicked() {
			id := t.id
			c.After(func() {
				a.performed("terminal.close", surfaceContextMenu)
				a.requestCloseTerminal(p, id)
			})
		}
	})
}
