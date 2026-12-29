package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// pluginSettingActions declares what the form says about the actions: the stop button
// while one runs, the outcome of the last one, and the confirmation dialog a plan asks for.
func (w *window) pluginSettingActions() {
	p := w.pluginSettings
	if _, ok := p.loader.(PluginSettingsActionLoader); !ok {
		return
	}
	language := w.marketLanguage()
	if p.acting {
		if ui.Button(i18n.Shared(language, "desktop.pluginSettings.actionCancel")).Outline().Clicked() {
			p.stop()
		}
	}
	if p.actionComplete {
		ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.actionCompleted")).FontSize(12).Color(w.pal.muted)
	}
	if p.actionCanceled {
		ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.actionCanceled")).FontSize(12).Color(w.pal.muted)
	}
	if p.actionUnavailable != "" {
		message := i18n.Shared(language, "desktop.pluginSettings.actionProviderUnavailable")
		switch p.actionUnavailable {
		case "projectRequired":
			message = i18n.Shared(language, "desktop.pluginSettings.openProject")
		case "pluginDisabled":
			message = i18n.Shared(language, "desktop.pluginSettings.actionDisabled")
		}
		ui.Wrap(message).FontSize(12).Color(w.pal.muted)
	}
	if confirmation := p.actionConfirmation; confirmation != nil {
		question := i18n.SharedFormat(language, "desktop.pluginSettings.actionConfirm", map[string]string{"action": confirmation.Title})
		open := true
		closed := ui.Modal(&open, confirmation.Title, ui.ModalSpec{NoClose: p.running}, func() {
			ui.Wrap(question).FontSize(12).Color(w.pal.text)
		}, func() {
			if ui.Button(i18n.Shared(language, "desktop.pluginSettings.actionCancel")).Outline().Disabled(p.running).Clicked() && !p.running {
				p.confirmOpen = false
			}
			if ui.Button(i18n.Shared(language, "desktop.pluginSettings.actionContinue")).Primary().Disabled(p.running).Clicked() && !p.running {
				p.act(confirmation.ActionID, true)
			}
		})
		if closed && !p.running {
			p.confirmOpen = false
		}
		if !p.confirmOpen {
			p.actionConfirmation = nil
		}
	}
}

// pluginSettingActionRow declares one action of the form: its button, and its description
// behind the information glyph.
func (w *window) pluginSettingActionRow(index int) {
	p := w.pluginSettings
	if _, ok := p.loader.(PluginSettingsActionLoader); !ok {
		return
	}
	action := p.editor.Snapshot.State.Actions[index]
	ui.Row().FillWidth().Height(44).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		if ui.Button(action.Title).Outline().Disabled(p.running || !p.loaded).Clicked() {
			p.act(action.ID, false)
		}
		if action.Description != "" {
			w.infoButton(action.Description)
		}
	})
}
