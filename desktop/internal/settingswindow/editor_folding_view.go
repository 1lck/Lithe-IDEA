package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// editorFoldingCard chooses which code a file opened afterwards starts folded: imports,
// methods, inner classes and classes inside methods. The switches show the values Core
// resolved, so a user who never chose sees imports on and the rest off. Core decides which
// ranges belong to each choice from the language server's folding ranges and symbols; the
// card's information says so, and that a change leaves files already open as they are.
func (w *window) editorFoldingCard(c ui.C) {
	lang := w.marketLanguage()
	current := w.sess.values.EditorPreferences
	w.card(c, i18n.Shared(lang, "desktop.editorPrefs.folding.title"), i18n.Shared(lang, "desktop.editorPrefs.folding.help"), func() {
		ui.Text(c, i18n.Shared(lang, "desktop.editorPrefs.folding.onOpen")).FontSize(12).Color(w.pal.muted).PadY(4)
		choices := []struct {
			part, label string
			value       *bool
		}{
			{"fold-imports", i18n.Shared(lang, "desktop.editorPrefs.folding.imports"), &current.FoldImportsByDefault},
			{"fold-methods", i18n.Shared(lang, "desktop.editorPrefs.folding.methods"), &current.FoldMethodsByDefault},
			{"fold-nested-types", i18n.Shared(lang, "desktop.editorPrefs.folding.nestedTypes"), &current.FoldNestedTypesByDefault},
			{"fold-types-in-functions", i18n.Shared(lang, "desktop.editorPrefs.folding.typesInFunctions"), &current.FoldTypesInFunctionsByDefault},
		}
		for _, choice := range choices {
			if ui.Switch(c.Part(choice.part), choice.value, choice.label).Changed() {
				w.setEditorPresentation(current)
			}
		}
	})
}
