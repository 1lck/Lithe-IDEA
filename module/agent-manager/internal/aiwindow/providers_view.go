package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// providerRowHeight is the minimum height of a provider row on the Global Providers page.
const providerRowHeight = 52

// maskSwitch is the switch that shows each account with only its first and last characters.
func (w *window) maskSwitch() {
	m := w.model
	label := i18n.Shared(w.lang, "desktop.aiWindow.providers.maskAccounts")
	ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(12).Color(w.pal.fg2).Shrink(0)
		ui.Part("help")
		w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.maskAccountsHelp"))
		on := m.maskAccounts
		ui.Part("switch")
		if w.toggle(&on, label, false) {
			ui.After(func() { m.setMaskAccounts(on) })
		}
	})
}

// backupLine shows when Core keeps a backup of the agent's files from before Lithe changed them,
// with a button to restore them. It returns whether it rendered the line.
func (w *window) backupLine(key string, backup *agents.ConfigBackup, padX float32) bool {
	if backup == nil {
		return false
	}
	p := &w.pal
	busy := w.model.providers.busy(restoreItem(key))
	ui.Part("backup")
	ui.Row().FillWidth().MinHeight(30).PadX(padX).Gap(8).Items(ui.Center).Children(func() {
		ui.Icon(icons.History).Size(14, 14).Color(p.muted).Shrink(0)
		text := i18n.Shared(w.lang, "desktop.aiWindow.providers.backup")
		if backup.SavedAtMs > 0 {
			text = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.backupAt", map[string]string{"time": w.clock(backup.SavedAtMs)})
		}
		ui.Text(text).FontSize(12).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), text).Tooltip(text)
		if backup.ModifiedSince {
			ui.Part("modified")
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.providers.modifiedSince"), tagWarn)
		}
		ui.Spacer()
		ui.Part("restore")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.restore"), icons.RotateCcw, buttonGhost, busy) {
			ui.After(func() { w.model.askRestoreConfiguration(key) })
		}
	})
	return true
}

func (w *window) modelCLIUpdateRow(recovery agents.CLIRecovery) {
	agent, _ := w.model.agent(recovery.Agent)
	ui.Row().FillWidth().PadX(14).PadY(6).Gap(8).Items(ui.Center).Children(func() {
		ui.Wrap(i18n.SharedFormat(w.lang, "desktop.agents.cliRecovery.description", map[string]string{"version": recovery.Version, "model": recovery.Model})).
			Color(w.pal.amber).FontSize(11.5).Grow(1).Shrink(1)
		ui.Part("update")
		if w.textButton(i18n.SharedFormat(w.lang, "desktop.agents.cliRecovery.action", map[string]string{"agent": agent.Name}), icons.Download, buttonAction, false) {
			ui.After(func() { w.model.askRecoveryUpdate(recovery) })
		}
	})
}

// sourceNote is where a value comes from in words, with the file it is in, home shown as "~", in
// its tooltip.
func (w *window) sourceNote(text string, source *agents.ValueSource) {
	tip := text
	if source.Path != "" {
		tip = w.homePath(source.Path)
	}
	ui.Text(text).FontSize(11.5).Color(w.pal.faint).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), text).Tooltip(tip)
}

// sourceText says where a configured value comes from: the user's configuration, a profile, the
// CLI's default or an environment variable. Empty when the plugin did not say, or named a layer
// the window has no words for.
func (w *window) sourceText(source *agents.ValueSource) string {
	if source == nil {
		return ""
	}
	switch source.Layer {
	case agents.LayerUser:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.source.user")
	case agents.LayerProfile:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.source.profile", map[string]string{"name": source.Profile})
	case agents.LayerDefault:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.source.default")
	case agents.LayerEnvironment:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.source.environment", map[string]string{"name": source.Variable})
	}
	return ""
}

// usageLine is the requests, the tokens, the cost and the last request of a sum, on one line.
func (w *window) usageLine(summary agents.Summary) string {
	parts := []string{w.requestsText(summary.Calls), w.tokensText(sums(summary.Tokens).total())}
	if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
		parts = append(parts, w.money(summary.Cost.USD))
	}
	parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.lastUsed",
		map[string]string{"time": w.relativeTime(summary.LastStartedAt)}))
	return strings.Join(parts, " · ")
}

// tokensText is a count of tokens in words.
func (w *window) tokensText(tokens uint64) string {
	if tokens == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.tokensOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.tokens", map[string]string{"count": compact(tokens)})
}

// providersOverlays renders the Agents page's model-visibility dialog and shared confirmation dialog.
func (w *window) providersOverlays() {
	if d := &w.model.agentsUI.models; d.open {
		ui.Part("models")
		w.modelsDialog()
	}
	if w.model.library.confirm.open {
		ui.Part("confirm")
		w.confirmDialog()
	}
}

// helpField is a field whose label has an information glyph with help after it.
func (w *window) helpField(label, help string, control func()) {
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Row().Gap(4).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(w.pal.fg2)
			ui.Part("help")
			w.infoButton(help)
		})
		control()
	})
}

// providerProblemText says, from its key, what kept an agent value from being saved.
func (w *window) providerProblemText(key string) string {
	switch key {
	case "desktop.aiWindow.providers.problem.model":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.model")
	case "desktop.aiWindow.providers.problem.choose":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.choose")
	}
	return key
}

// restoreReport stays open so every skipped backup can be inspected, including long lists.
type restoreReport struct {
	open   bool
	agent  string
	result agents.ConfigRestored
	list   ui.ListState
}

func (w *window) showRestoreReport() {
	d := &w.model.providers.restoreReport
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.restoreReport", map[string]string{
		"agent": d.agent, "count": strconv.Itoa(d.result.RestoredCount),
	})
	ui.Modal(&d.open, title, ui.ModalSpec{Width: modelsDialogWidth}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.providers.skippedBackups")).FillWidth()
			if d.result.Unfollowed {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.providers.restoredUnfollowed")).FillWidth()
			}
			ids := d.result.SkippedBackupIDs
			ui.Part("ids")
			ui.List(&d.list, len(ids), func(r ui.ListRow) {
				r.Element.Children(func() { ui.Wrap(ids[r.Index]).FillWidth() })
			}).Scrollbars().FillWidth().Height(min(float32(len(ids))*34+8, modelsListMax))
		})
	}, func() {
		ui.Part("done")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.done"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(func() { d.open = false })
		}
	})
}
