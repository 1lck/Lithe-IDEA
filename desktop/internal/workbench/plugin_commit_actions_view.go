package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// commitActionButtons is the most plugin actions with a button of their own over the commit
// message. With more, the last button opens a menu of the rest, so the row fits a narrow panel.
const commitActionButtons = 3

// drawCommitActions declares the plugins' buttons over the commit message, before the message
// history. The one that runs shows a spinner and cancels.
func (a *App) drawCommitActions(p *project) {
	actions, lang := a.commitActionsOf(p), a.language()
	if len(actions) == 0 {
		return
	}
	state := &p.commit.action
	buttons, rest := actions, []pluginservice.CommitAction(nil)
	if len(actions) > commitActionButtons {
		buttons, rest = actions[:commitActionButtons-1], actions[commitActionButtons-1:]
	}
	ui.Part("commitActions")
	ui.Row().Shrink(0).Items(ui.Center).Gap(2).Children(func() {
		for i := range buttons {
			ui.KeyInt(i)
			if state.runs(&buttons[i]) {
				a.drawRunningCommitAction(p)
				continue
			}
			label, tooltip := a.commitActionTexts(p, &buttons[i])
			if _, clicked := a.iconButtonWithTooltip(label, tooltip, a.commitActionIcon(&buttons[i]), false, !a.canRunCommitAction(p, &buttons[i])); clicked {
				action := buttons[i]
				ui.After(func() { a.runCommitAction(p, action) })
			}
		}
		if len(rest) == 0 {
			return
		}
		ui.Key("more")
		for i := range rest {
			if state.runs(&rest[i]) {
				a.drawRunningCommitAction(p)
			}
		}
		more, clicked := a.gitToolButton(i18n.Shared(lang, "desktop.commitAction.more"), icons.Ellipsis, state.menuOpen, false)
		if clicked {
			state.menuOpen = !state.menuOpen
		}
		ui.Menu(more, &state.menuOpen, func(menu *ui.MenuItems) {
			for i := range rest {
				_, title := a.commitActionTexts(p, &rest[i])
				if menu.Item(title).Disabled(!a.canRunCommitAction(p, &rest[i])).Clicked() {
					action := rest[i]
					ui.After(func() { a.runCommitAction(p, action) })
				}
			}
		})
	})
}

// runs reports that action is the one that runs.
func (s *commitActionState) runs(action *pluginservice.CommitAction) bool {
	return s.run != nil && s.run.action.PluginID == action.PluginID && s.run.action.ID == action.ID
}

// drawRunningCommitAction declares what stands for the button of the action that runs.
func (a *App) drawRunningCommitAction(p *project) {
	ui.Spinner()
	cancel := i18n.SharedFormat(a.language(), "desktop.commitAction.cancel", map[string]string{"title": p.commit.action.run.action.Title})
	if _, clicked := a.gitToolButton(cancel, icons.X, false, false); clicked {
		ui.After(func() { p.commit.action.stop() })
	}
}

// commitActionTexts are an action's name and its hover hint, which says why it is disabled while
// nothing is staged.
func (a *App) commitActionTexts(p *project, action *pluginservice.CommitAction) (label, tooltip string) {
	if p.lacksStagedChanges(action) {
		return action.Title, i18n.SharedFormat(a.language(), "desktop.commitAction.nothingStaged", map[string]string{"title": action.Title})
	}
	return action.Title, action.Title
}

// commitActionIcon is the action's package icon, read by the plugin reload worker, or the host
// icon it names.
func (a *App) commitActionIcon(action *pluginservice.CommitAction) gfx.Icon {
	if icon := a.pluginPackageIcon(action.PluginID, action.Icon); icon != nil {
		return *icon
	}
	return *pluginToolIcon(action.IconHost)
}

// drawCommitOfferConfirm declares the question asked before an action's message replaces the text
// already typed.
func (a *App) drawCommitOfferConfirm(p *project) {
	offer, lang := p.commit.action.offer, a.language()
	if offer == nil {
		return
	}
	open := true
	spec := ui.ModalSpec{Description: i18n.SharedFormat(lang, "desktop.commitAction.replaceBody", map[string]string{"title": offer.title}), Width: 420}
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.commitAction.replaceTitle"), spec, func() {
		ui.Paragraph(firstLine(offer.message), 2)
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.commitAction.keep")).Outline().Clicked() {
			ui.After(func() { a.settleCommitOffer(p, false) })
		}
		if ui.Button(i18n.Shared(lang, "desktop.commitAction.replace")).Primary().Clicked() {
			ui.After(func() { a.settleCommitOffer(p, true) })
		}
	})
	if closed {
		ui.After(func() { a.settleCommitOffer(p, false) })
	}
}
