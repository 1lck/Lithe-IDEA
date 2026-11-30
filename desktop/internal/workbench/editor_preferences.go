package workbench

import (
	"context"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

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
	a.settings.Keymap = a.settings.Keymap.PreserveSavedBindings()
	for i := range a.settings.KeymapSchemes.Schemes {
		scheme := &a.settings.KeymapSchemes.Schemes[i]
		scheme.Bindings = shortcuts.Overrides(scheme.Bindings).PreserveSavedBindings()
	}
	schemes, err := client.ReduceKeymapSchemes(ctx, core.KeymapSchemeRequest{State: a.settings.KeymapSchemes, Current: a.settings.Keymap})
	if err != nil {
		a.backgroundFailed("keymap_schemes", err)
	} else {
		a.settings.KeymapSchemes = schemes.State
		a.settings.Keymap = shortcuts.Overrides(schemes.Bindings)
	}
}
