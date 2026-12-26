package workbench

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// The settings window runs on its own thread. Never share a mutable plugin map with it.
type inlineEditChoices struct {
	settings settingswindow.AIGenerationSettings
	ids      []string
}

func (a *App) publishInlineChoices() {
	choices := &inlineEditChoices{settings: a.settings.AIGeneration}
	for id, enabled := range a.inlineGenerators {
		if enabled {
			choices.ids = append(choices.ids, id)
		}
	}
	slices.Sort(choices.ids)
	a.inlineChoices.Store(choices)
}

func (a *App) inlineChoiceSnapshot() inlineEditChoices {
	if choices := a.inlineChoices.Load(); choices != nil {
		return *choices
	}
	return inlineEditChoices{}
}

func (a *App) aiGenerationSettings() settingswindow.AIGenerationSettings {
	return a.settings.AIGeneration
}

func (a *App) setAIGenerationSettings(value settingswindow.AIGenerationSettings) {
	if a.settings.AIGeneration == value {
		return
	}
	a.closeInlineEdit()
	a.settings.AIGeneration = value
	a.publishInlineChoices()
	a.invalidateSettingsWindow()
	a.saveSettings()
}
