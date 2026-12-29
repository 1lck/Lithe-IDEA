package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// What the context menus share: the IntelliJ action icons beside their items, the chords the
// user's keymap gives a catalog action, and the editor's clipboard chords run from a menu.

// menuCopyText is the clipboard the editor's Copy and Cut items write to. It is a variable so a
// test can read what they copied without the host's clipboard.
var menuCopyText = app.SetClipboardText

// actionIcon is icon in the variant of the theme the window draws.
func (a *App) actionIcon(icon actionicons.Icon) gfx.Icon {
	return actionicons.For(icon, a.colors.Dark)
}

// withCommandKeys shows on item the first key chord the user's keymap gives the catalog action
// id, so the menu shows the keys that run the action now, a changed binding included. An action
// without a key chord shows none: a menu names keys, so a mouse binding is left out.
func (a *App) withCommandKeys(item ui.MenuItem, id string) ui.MenuItem {
	action, ok := shortcuts.Find(id)
	if !ok {
		return item
	}
	chords := shortcuts.KeyChords(a.settings.Keymap.Effective(action))
	if len(chords) == 0 {
		return item
	}
	return item.Keys(chords[0].Modifiers, chords[0].Name())
}

// editorChord does in the editor of d what the primary chord of key ("x", "c", "v" or "a")
// does there: it goes through the window's chord handler, as the chord does, and what the chord
// copies is put on the clipboard, as the window puts it for a chord.
func (a *App) editorChord(d *document, key string) {
	if d == nil || d.view == nil {
		return
	}
	a.dispatchEditorChord(d.hit, key)
}

// diffEditorChord runs the primary chord of key ("c" or "a") in diff side editor e and puts
// any copied selection on the clipboard.
func (a *App) diffEditorChord(e *diffEditor, key string) {
	if e == nil || e.view == nil {
		return
	}
	a.dispatchEditorChord(e.hit, key)
}

func (a *App) dispatchEditorChord(target gfx.ID, key string) {
	result := a.onShortcut(gfx.KeyEvent{Target: target, Modifiers: primaryModifier(), Text: key})
	if result.ClipboardText != "" {
		if err := menuCopyText(result.ClipboardText); err != nil {
			a.operationFailed("clipboard_copy", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.files.copyFailed", map[string]string{"reason": err.Error()}))
		}
	}
	a.invalidator.Invalidate()
}

// firstNonEmptyText returns primary when non-empty, otherwise fallback.
func firstNonEmptyText(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}
