package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

type editorPreferencesKernel interface {
	ResolveEditorPreferences(ctx context.Context, stored core.EditorStoredPreferences) (core.EditorPreferences, error)
}

func (a *App) resolveEditorPreferences(ctx context.Context, stored core.EditorStoredPreferences) (core.EditorPreferences, error) {
	if k, ok := a.kernel.(editorPreferencesKernel); ok && k != nil {
		return k.ResolveEditorPreferences(ctx, stored)
	}
	return core.NewClient().ResolveEditorPreferences(ctx, stored)
}

// setShowLineNumbers persists the editor line-numbers preference through Core and publishes the
// resolved presentation to all open editors, sibling workbench windows, and the settings window.
func (a *App) setShowLineNumbers(show bool) {
	a.drainEditorPreferences()
	if a.editorPreferences.LineNumbers == show &&
		a.settings.EditorPreferences.LineNumbers != nil &&
		*a.settings.EditorPreferences.LineNumbers == show {
		return
	}
	stored := cloneStoredEditorPreferences(a.settings.EditorPreferences)
	stored.LineNumbers = &show
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	resolved, err := a.resolveEditorPreferences(ctx, stored)
	if err != nil {
		a.operationFailed("editor_line_numbers", err)
		a.notifyError(i18n.Shared(a.language(), "desktop.editorPrefs.failed"))
		return
	}
	a.setEditorPreferences(stored, resolved)
}

// Only the resolved preferences reach drawing; defaults and scheme migration live in Core.
func (a *App) loadEditorEssentials() {
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	client := core.NewClient()
	prefs, err := client.ResolveEditorPreferences(ctx, a.settings.EditorPreferences)
	if err != nil {
		a.backgroundFailed("editor_preferences", err)
	} else {
		a.editorPreferences = prefs
	}
	schemes, err := client.ReduceKeymapSchemes(ctx, core.KeymapSchemeRequest{State: a.settings.KeymapSchemes, Current: a.settings.Keymap})
	if err != nil {
		a.backgroundFailed("keymap_schemes", err)
	} else {
		a.settings.KeymapSchemes = schemes.State
		a.settings.Keymap = shortcuts.Overrides(schemes.Bindings)
	}
}
