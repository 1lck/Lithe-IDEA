package settingswindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// generationPage offers only explicit choices. Keep an unavailable selection visible
// until the user clears or replaces it, including while plugins are loading.
func (w *window) generationPage() {
	o := &w.ctrl.opts
	if o.AIGeneration == nil || o.InlineGenerators == nil || o.SetAIGeneration == nil {
		w.unavailablePage()
		return
	}
	current := o.AIGeneration()
	ids := o.InlineGenerators()
	choices := append([]string{""}, ids...)
	selected := current.InlineEditPluginID
	if !slices.Contains(choices, selected) {
		choices = append(choices, selected)
	}
	lang := w.marketLanguage()
	label := w.text.Keymap.InlineEdit
	w.pageScroll(pageAIGeneration, func() {
		w.card(w.text.Settings.Plugins, "", func() {
			w.settingsRow(label, "", func() {
				ui.Key("inlineGenerator")
				if ui.Select(&selected, choices, func(id string) string {
					if id == "" {
						return i18n.Shared(lang, "native.none")
					}
					if !slices.Contains(ids, id) {
						return i18n.SharedFormat(lang, "desktop.settings.aiGeneration.providerUnavailable", map[string]string{"name": id})
					}
					return id
				}).Grow(1).MaxWidth(320).Label(label).Height(28).Changed() {
					current.InlineEditPluginID = selected
					o.SetAIGeneration(current)
				}
			})
		})
	})
}
