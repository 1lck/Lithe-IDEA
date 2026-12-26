package aiwindow

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the CLI parts of the Agents page.
const (
	// agentNotesWidth is the room of the icon button that opens the release notes, in the column at a
	// row's end.
	agentNotesWidth = 30
	// cliDialogWidth is the width of the dialogs that update and install a CLI, cliOutputHeight the
	// height of the box that shows what a command printed.
	cliDialogWidth, cliOutputHeight = 560, 150
	// cliToolbarHeight is the height of the line above the list that says when the newest versions
	// were checked and checks them.
	cliToolbarHeight = 30
)

// factTone is how loudly a fact of an agent's status line is told.
type factTone uint8

const (
	factPlain factTone = iota
	// factNews is an update, which the user may want to act on.
	factNews
	// factWarn is a CLI that is missing or a check that failed.
	factWarn
)

// cliFact is one thing the line under an agent's name says of its CLI.
type cliFact struct {
	text string
	tone factTone
}

// cliFacts are the facts about the agent's CLI the line under its name tells: that it is missing, or
// the version the host found, whether a newer one is out and when that was last checked, and why
// the check failed. The host's tool resolution says the first two and Core the rest; nothing is
// said until the host has looked.
func (w *window) cliFacts(agent Agent) []cliFact {
	m := w.model
	probe, probed := m.cli.probe(agent.Key)
	switch {
	case probed && probe.Missing:
		return []cliFact{{i18n.Shared(w.lang, "desktop.aiWindow.agents.cliMissing"), factWarn}}
	case probed && probe.Failed:
		return []cliFact{{i18n.Shared(w.lang, "desktop.aiWindow.agents.cliUnresolved"), factWarn}}
	}
	var facts []cliFact
	if version := m.cliInstalled(agent.Key); version != "" {
		facts = append(facts, cliFact{i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.cli", map[string]string{"value": version}), factPlain})
	}
	version, ok := m.cli.versions[agent.Key]
	if !ok || !agent.ChecksLatestVersion {
		return facts
	}
	// A failed check says more than the answer before it: "up to date" and "earlier check" would
	// vouch for a version nobody could confirm, so only an update, which is still true, stays.
	failed := version.CheckFailed != nil
	if latest := version.Latest; latest != nil {
		switch version.Comparison {
		case agents.VersionOlder:
			facts = append(facts, cliFact{i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.cliUpdate", map[string]string{"latest": latest.Version}), factNews})
		case agents.VersionSame:
			if !failed {
				facts = append(facts, cliFact{i18n.Shared(w.lang, "desktop.aiWindow.agents.cliCurrent"), factPlain})
			}
		case agents.VersionNewer:
			facts = append(facts, cliFact{i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.cliNewer", map[string]string{"latest": latest.Version}), factPlain})
		default:
			facts = append(facts, cliFact{i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.cliLatest", map[string]string{"latest": latest.Version}), factPlain})
		}
		if latest.Stale && !failed {
			facts = append(facts, cliFact{i18n.Shared(w.lang, "desktop.aiWindow.agents.cliStale"), factPlain})
		}
	}
	if failed {
		facts = append(facts, cliFact{i18n.Shared(w.lang, "desktop.aiWindow.agents.cliCheckFailed"), factWarn})
	}
	return facts
}

// agentNotesURL is the release notes of the newest version of the agent's CLI, when its plugin gave
// them and a newer version is out.
func (m *Model) agentNotesURL(key string) string {
	version := m.cli.versions[key]
	if m.opts.OpenURL == nil || version.Latest == nil {
		return ""
	}
	return version.Latest.ReleaseNotesURL
}

// agentInstallable says the agent's CLI is missing and its plugin offers a way to install it: a
// command installer or a page.
func (m *Model) agentInstallable(agent Agent) bool {
	return m.opts.CLIs != nil && m.cliMissing(agent.Key) && agent.Install != nil &&
		(len(agent.Install.Installers) > 0 || (agent.Install.URL != "" && m.opts.OpenURL != nil))
}

// cliColumns decides what the end of the rows holds, as agentColumns does for the fields: whether
// some agent has a button there, and whether some has release notes to open.
func (m *Model) cliColumns(list []Agent) (button, notes bool) {
	for _, agent := range list {
		if m.agentActions(agent).update != actionAbsent || m.agentInstallable(agent) {
			button = true
		}
		if m.agentNotesURL(agent.Key) != "" {
			notes = true
		}
	}
	return button, notes
}

// cliToolbarShown says some agent's plugin looks a newest version up, which is what the toolbar is
// for.
func (m *Model) cliToolbarShown(list []Agent) bool {
	return m.opts.CLIs != nil && slices.ContainsFunc(list, func(agent Agent) bool { return agent.ChecksLatestVersion })
}

// cliToolbar is the line above the list of agents: when the newest CLI versions were last checked and
// the buttons that check now, which finds a CLI installed since too, and update every CLI that is
// behind. It is left out when no agent's plugin looks a newest version up.
func (w *window) cliToolbar() {
	m := w.model
	pending := m.pendingUpdates()
	ui.Row().FillWidth().Height(cliToolbarHeight).Shrink(0).PadX(2).Gap(8).Items(ui.Center).Children(func() {
		note, tone := w.cliToolbarNote()
		ui.Text(note).FontSize(11.5).Color(tone).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		label := i18n.Shared(w.lang, "desktop.aiWindow.agents.checkNow")
		if m.cli.checking {
			label = i18n.Shared(w.lang, "desktop.aiWindow.agents.checking")
		}
		ui.Part("check")
		if w.textButton(label, icons.RefreshCw, buttonAction, m.cli.reading) {
			ui.After(m.checkNow)
		}
		if len(pending) >= 2 {
			all := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.updateAll", map[string]string{"count": strconv.Itoa(len(pending))})
			ui.Part("updateAll")
			if w.textButton(all, icons.Download, buttonPrimary, m.cli.update != nil) {
				ui.After(func() { m.askUpdateAll(pending) })
			}
		}
	})
}

// cliToolbarNote is what the toolbar says of the check: that it runs, when it last answered, or that
// it did not yet and why.
func (w *window) cliToolbarNote() (string, gfx.Color) {
	m := w.model
	p := &w.pal
	switch {
	case m.cli.reading:
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.checking"), p.muted
	case m.cli.failure != "":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.versionsFailed", map[string]string{"reason": w.failureText(m.cli.failure)}), p.amber
	}
	var at int64
	for _, version := range m.cli.versions {
		if version.Latest != nil {
			at = max(at, version.Latest.CheckedAtMs)
		}
	}
	switch {
	case at > 0:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.versionsChecked", map[string]string{"time": w.relativeTime(at)}), p.muted
	case m.opts.CheckLatest != nil && !m.opts.CheckLatest():
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.versionsOff"), p.muted
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.agents.versionsNever"), p.muted
}

// askUpdateAll opens the dialog that confirms updating every CLI Core listed.
func (m *Model) askUpdateAll(pending []agents.CLIUpdate) {
	keys := make([]string, 0, len(pending))
	for _, update := range pending {
		keys = append(keys, update.Agent)
	}
	m.askUpdate(keys)
}

// agentCLIButton is the column at a row's end: the icon button that opens the release notes of the
// newest version, and the button that updates the CLI, or installs it when it is missing. The column
// keeps its width in a row with neither, so the rows stay in line.
func (w *window) agentCLIButton(agent Agent, actions agentActions, cols agentColumns) {
	m := w.model
	width := float32(0)
	if cols.update {
		width += agentUpdateWidth
	}
	if cols.notes {
		width += agentNotesWidth + 4
	}
	ui.Row().Width(width).Shrink(0).Justify(ui.End).Gap(4).Items(ui.Center).Children(func() {
		if address := m.agentNotesURL(agent.Key); address != "" {
			ui.Part("notes")
			if w.iconButton(icons.ExternalLink, i18n.Shared(w.lang, "desktop.aiWindow.agents.releaseNotes"), false) {
				ui.After(func() { m.openLink(address) })
			}
		}
		switch {
		case m.agentInstallable(agent):
			ui.Part("install")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.install"), icons.Download, buttonAction, false) {
				key := agent.Key
				ui.After(func() { m.openAgentDetail(key) })
			}
		case actions.update != actionAbsent:
			kind := buttonAction
			if m.cliUpdateAvailable(agent.Key) {
				kind = buttonPrimary
			}
			ui.Part("button")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.updateCli"), icons.Download, kind, actions.update == actionDisabled) {
				key := agent.Key
				ui.After(func() { m.updateAgentCLI(key) })
			}
		}
	})
}

// openAgentDetail opens the details of the agent of key under its row, and leaves them open when
// they are.
func (m *Model) openAgentDetail(key string) {
	m.agentsUI.detail = key
}

// cliDetails are the lines of an agent's details that tell of its CLI: where it is, which version it
// has, the newest one and when it was checked, with a link to its notes, why the check failed, and,
// when the CLI is missing, the install area.
func (w *window) cliDetails(agent Agent) {
	m := w.model
	p := &w.pal
	probe, _ := m.cli.probe(agent.Key)
	if probe.Found() {
		path := w.homePath(probe.Path)
		ui.Part("cliPath")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.cliPath"), func() { w.detailMono(path) })
	}
	version, ok := m.cli.versions[agent.Key]
	if ok && version.Latest != nil {
		latest := version.Latest
		ui.Part("latest")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.latest"), func() {
			ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(latest.Version).Mono().FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), latest.Version).Tooltip(latest.Version)
				if version.UpdateAvailable {
					ui.Part("update")
					w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.updateTag"), tagAccent)
				}
				if latest.Stale {
					ui.Part("stale")
					w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.staleTag"), tagWarn)
				}
				if when := w.relativeTime(latest.CheckedAtMs); when != "" {
					ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.detail.checkedAt", map[string]string{"time": when})).
						FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
				}
				if address := m.agentNotesURL(agent.Key); address != "" {
					label := i18n.Shared(w.lang, "desktop.aiWindow.agents.releaseNotes")
					ui.Part("notes")
					if w.textButton(label, icons.ExternalLink, buttonGhost, false) {
						ui.After(func() { m.openLink(address) })
					}
				}
			})
		})
	}
	if ok && version.CheckFailed != nil {
		text := w.failureText(version.CheckFailed.Code)
		ui.Part("checkFailed")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.checkFailed"), func() { w.detailColoredText(text, p.amber) })
	}
	if m.cliMissing(agent.Key) {
		ui.Part("install")
		w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.install"), func() {
			ui.Part("area")
			w.installArea(agent)
		})
	}
}

// installArea is what the details of an agent whose CLI is missing offer: a button for each command
// installer the plugin provides for it, and one that opens the page that explains installing it; or,
// when the plugin gives neither, the words that say Lithe cannot install it.
func (w *window) installArea(agent Agent) {
	m := w.model
	p := &w.pal
	ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
		tool := agent.Tool
		if tool == "" {
			tool = w.agentTitle(agent)
		}
		text := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.install.missing", map[string]string{"tool": tool})
		ui.Wrap(text).FontSize(12).Color(p.amber).LineHeight(17).FillWidth()
		install := agent.Install
		if m.opts.CLIs == nil || install == nil || (len(install.Installers) == 0 && install.URL == "") {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.agents.install.manual")).FontSize(12).Color(p.muted).LineHeight(17).FillWidth()
			return
		}
		ui.Part("buttons")
		ui.Row().FillWidth().Gap(8).Children(func() {
			var keys rowkey.Keys
			for _, installer := range install.Installers {
				label := i18n.Shared(w.lang, "desktop.aiWindow.agents.install.run")
				if len(install.Installers) > 1 {
					label = i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.install.runWith", map[string]string{"installer": installer})
				}
				ui.Key(keys.Next(installer))
				if w.textButton(label, icons.Download, buttonPrimary, m.cli.install != nil) {
					key, id := agent.Key, installer
					ui.After(func() { m.askInstall(key, id) })
				}
			}
			if install.URL != "" && m.opts.OpenURL != nil {
				ui.Part("page")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.agents.install.page"), icons.ExternalLink, buttonAction, false) {
					address := install.URL
					ui.After(func() { m.openLink(address) })
				}
			}
		})
	})
}

// cliOverlays are the dialogs that update and install a CLI, when one is open.
func (w *window) cliOverlays() {
	m := w.model
	if d := m.cli.update; d != nil {
		ui.Part("update")
		w.updateDialog(d)
	}
	if d := m.cli.install; d != nil {
		ui.Part("install")
		w.installDialog(d)
	}
}

// updateDialog confirms, runs and reports updating one or more CLIs. Before the user confirms it lists
// each agent with the versions and the command that will run; while the commands run it shows each
// one's state and what they print; at the end it keeps the outcome of each, with why a failed one
// failed.
func (w *window) updateDialog(d *updateDialog) {
	m := w.model
	p := &w.pal
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.titleAll", map[string]string{"count": strconv.Itoa(len(d.items))})
	if len(d.items) == 1 {
		title = i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.titleOne", map[string]string{"agent": w.agentTitle(d.items[0].agent)})
	}
	closed := ui.Modal(&d.open, title, ui.ModalSpec{Width: cliDialogWidth}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if d.phase == updateConfirm {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.prompt")).FontSize(12).Color(p.fg).LineHeight(18).FillWidth()
			}
			ui.Part("items")
			ui.Column().FillWidth().Gap(8).Children(func() {
				var keys rowkey.Keys
				for _, item := range d.items {
					ui.Key(keys.Next(item.agent.Key))
					w.updateItem(d, item)
				}
			})
			if d.phase == updateConfirm {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.noInput")).FontSize(11.5).Color(p.muted).LineHeight(17).FillWidth()
				return
			}
			w.commandOutput(d.output)
		})
	}, func() {
		switch d.phase {
		case updateConfirm:
			ui.Part("cancel")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				ui.After(m.closeUpdate)
			}
			label := i18n.Shared(w.lang, "desktop.aiWindow.agents.update.confirm")
			if len(d.items) > 1 {
				label = i18n.Shared(w.lang, "desktop.aiWindow.agents.update.confirmAll")
			}
			ui.Part("confirm")
			if w.textButton(label, icons.Download, buttonPrimary, false) {
				ui.After(m.runUpdates)
			}
		case updateRunning:
			ui.Part("stop")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonAction, false) {
				ui.After(m.closeUpdate)
			}
		default:
			ui.Part("done")
			if w.textButton(i18n.Shared(w.lang, "ui.done"), gfx.Icon{}, buttonPrimary, false) {
				ui.After(m.closeUpdate)
			}
		}
	})
	if closed {
		ui.After(m.closeUpdate)
	}
}

// updateItem is one agent of the update dialog: its name and versions, what happened to it or the
// command that will run, and why it failed.
func (w *window) updateItem(d *updateDialog, item *updateItem) {
	p := &w.pal
	ui.Column().FillWidth().Gap(2).Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(w.agentTitle(item.agent)).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if versions := w.updateVersions(item); versions != "" {
				ui.Text(versions).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Spacer()
			if d.phase != updateConfirm {
				ui.Part("state")
				w.updateState(item)
			}
		})
		ui.Wrap(item.command).Mono().FontSize(11).Color(p.faint).FillWidth()
		if item.state == itemFailed && item.err != nil {
			ui.Wrap(w.updateFailureText(item.err)).FontSize(11.5).Color(p.red).LineHeight(16).FillWidth()
		}
		if item.state == itemDone && item.recovery.Agent != "" {
			ui.Wrap(i18n.Shared(w.lang, "desktop.agents.cliRecovery.checked")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
		}
	})
}

// updateVersions is the versions an update goes between, in words the CLI uses; empty when the host
// read none.
func (w *window) updateVersions(item *updateItem) string {
	switch {
	case item.from != "" && item.to != "":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.versions", map[string]string{"from": item.from, "to": item.to})
	case item.from != "":
		return item.from
	}
	return item.to
}

// updateState is the tag at the end of an item that says how its update stands.
func (w *window) updateState(item *updateItem) {
	switch item.state {
	case itemRunning:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.running"), tagAccent)
	case itemDone:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.done"), tagGreen)
	case itemFailed:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.failed"), tagRed)
	case itemSkipped:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.skipped"), tagFaint)
	default:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.agents.update.pending"), tagPlain)
	}
}

// updateFailureText is why an update command failed, in the user's language.
func (w *window) updateFailureText(err error) string {
	var failed *UpdateError
	if !errors.As(err, &failed) {
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.error", map[string]string{"reason": err.Error()})
	}
	switch {
	case failed.Check == CLISelectionChanged:
		return i18n.Shared(w.lang, "desktop.agents.cliRecovery.selectionChanged")
	case failed.Check == CLIVersionUnchanged:
		return i18n.Shared(w.lang, "desktop.agents.cliRecovery.versionUnchanged")
	case failed.Check == CLIModelCheckFailed:
		return i18n.Shared(w.lang, "desktop.agents.cliRecovery.modelCheckFailed")
	case failed.TimedOut:
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.update.timedOut")
	case failed.Missing:
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.update.missing")
	case failed.Err != nil:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.notStarted", map[string]string{"reason": failed.Err.Error()})
	case failed.ExitCode < 0:
		return i18n.Shared(w.lang, "desktop.aiWindow.agents.update.stopped")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.exited", map[string]string{"code": strconv.Itoa(failed.ExitCode)})
}

// commandOutput shows what a command printed so far, in a box that scrolls; nothing before it printed.
func (w *window) commandOutput(output *commandinstall.Output) {
	p := &w.pal
	text := output.Text()
	if text == "" {
		return
	}
	ui.Text(i18n.Shared(w.lang, "desktop.plugins.commandInstallOutput")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
	ui.Part("scroll")
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(cliOutputHeight).Pad(8).Radius(8).Background(p.card2).Border(1, p.line).Children(func() {
		ui.Wrap(text).Mono().FontSize(11).Color(p.fg).FillWidth()
	})
}

// installDialog installs a missing CLI: what will run and where its commands land, the places the user
// may choose between, then what the installation prints and how it ended. The offer is the one the
// plugin management dialog shows for the same installer.
func (w *window) installDialog(d *installDialog) {
	m := w.model
	p := &w.pal
	name := w.agentTitle(d.agent)
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.install.title", map[string]string{"agent": name})
	tool := ""
	if d.offer != nil {
		tool = d.offer.Tool
	}
	closed := ui.Modal(&d.open, title, ui.ModalSpec{Width: cliDialogWidth}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			switch d.phase {
			case installOffering:
				ui.Text(i18n.Shared(w.lang, "native.loading")).FontSize(12).Color(p.muted)
				ui.Part("progress")
				ui.Progress(0).Indeterminate().FillWidth()
			case installConfirm:
				w.installOffer(d)
			case installRunning:
				w.installProgress(d.output)
				w.commandOutput(d.output)
			case installDone:
				ui.Wrap(i18n.SharedFormat(w.lang, "desktop.plugins.commandInstalled", map[string]string{"directory": w.homePath(d.directory)})).
					FontSize(12).Color(p.green).LineHeight(18).FillWidth()
				w.commandOutput(d.output)
			default:
				ui.Wrap(commandinstall.FailureText(w.lang, tool, d.err)).FontSize(12).Color(p.red).LineHeight(18).FillWidth()
				w.commandOutput(d.output)
			}
		})
	}, func() {
		switch d.phase {
		case installOffering:
			ui.Part("cancel")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				ui.After(m.closeInstall)
			}
		case installConfirm:
			ui.Part("cancel")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				ui.After(m.closeInstall)
			}
			ui.Part("confirm")
			if w.textButton(i18n.Shared(w.lang, "desktop.marketplace.install"), icons.Download, buttonPrimary, !d.offer.Usable(d.target)) {
				ui.After(m.runInstall)
			}
		case installRunning:
			ui.Part("stop")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonAction, false) {
				ui.After(m.closeInstall)
			}
		case installDone:
			ui.Part("done")
			if w.textButton(i18n.Shared(w.lang, "ui.done"), gfx.Icon{}, buttonPrimary, false) {
				ui.After(m.closeInstall)
			}
		default:
			ui.Part("close")
			if w.textButton(i18n.Shared(w.lang, "ui.close"), gfx.Icon{}, buttonGhost, false) {
				ui.After(m.closeInstall)
			}
			ui.Part("retry")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.retry"), gfx.Icon{}, buttonPrimary, false) {
				ui.After(func() { m.retryInstall(d) })
			}
		}
	})
	if closed {
		ui.After(m.closeInstall)
	}
}

// retryInstall prepares the dialog's offer again after it failed, or runs the installation again when
// the offer is the one that was confirmed.
func (m *Model) retryInstall(d *installDialog) {
	if m.cli.install != d {
		return
	}
	if d.offer == nil {
		m.loadOffer(d)
		return
	}
	d.phase = installConfirm
}

// installProgress is the running installation's status: a download's phase, with how much of the
// archive arrived when its size is known, or that a tool is installing.
func (w *window) installProgress(output *commandinstall.Output) {
	progress, ok := output.LastProgress()
	if !ok {
		ui.Text(i18n.Shared(w.lang, "settings.general.installing")).FontSize(12).Color(w.pal.muted)
		ui.Part("bar")
		ui.Progress(0).Indeterminate().FillWidth()
		return
	}
	ui.Wrap(commandinstall.ProgressText(w.lang, progress)).FontSize(12).Color(w.pal.muted).FillWidth()
	if progress.Phase == "downloading" && progress.Total > 0 {
		ui.Part("bar")
		ui.Progress(float32(progress.Received) / float32(progress.Total)).FillWidth()
		return
	}
	ui.Part("bar")
	ui.Progress(0).Indeterminate().FillWidth()
}

// installOffer is the confirmation: what runs, whether it downloads, and where the commands may go. A
// download names the archive's addresses and digest instead of a tool and its command line.
func (w *window) installOffer(d *installDialog) {
	p := &w.pal
	offer := d.offer
	box := func(col ui.Box) ui.Box {
		return col.FillWidth().Gap(2).Pad(8).Radius(8).Background(p.card2).Border(1, p.line)
	}
	heading := func(text string) {
		ui.Text(text).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).PadTop(4)
	}
	if download := offer.Download; download != nil {
		ui.Wrap(i18n.SharedFormat(w.lang, "desktop.plugins.commandInstallDownloadPrompt", map[string]string{
			"commands": commandinstall.List(offer.Commands), "version": download.Version,
		})).FontSize(12).Color(p.fg).LineHeight(18).FillWidth()
		ui.Wrap(i18n.Shared(w.lang, "desktop.plugins.commandInstallDownloadNetwork")).FontSize(11.5).Color(p.amber).LineHeight(17).FillWidth()
		heading(i18n.Shared(w.lang, "desktop.plugins.commandInstallSource"))
		ui.Part("source")
		box(ui.Column()).Children(func() {
			ui.Wrap(download.URL).Mono().FontSize(11).Color(p.fg).FillWidth()
			for i, mirror := range download.Mirrors {
				ui.KeyInt(i)
				w.labelled(i18n.Shared(w.lang, "desktop.plugins.commandInstallMirror"), mirror)
			}
			ui.Part("digest")
			w.labelled(i18n.Shared(w.lang, "desktop.plugins.commandInstallDigest"), download.SHA256)
		})
	} else {
		ui.Wrap(i18n.SharedFormat(w.lang, "desktop.plugins.commandInstallPrompt", map[string]string{
			"tool": offer.Tool, "commands": commandinstall.List(offer.Commands),
		})).FontSize(12).Color(p.fg).LineHeight(18).FillWidth()
		if offer.MayUseNetwork {
			ui.Wrap(i18n.Shared(w.lang, "desktop.plugins.commandInstallNetwork")).FontSize(11.5).Color(p.amber).LineHeight(17).FillWidth()
		}
	}
	heading(i18n.Shared(w.lang, "desktop.plugins.commandInstallLocation"))
	var chosen *commandinstall.Target
	var keys rowkey.Keys
	for i := range offer.Targets {
		target := &offer.Targets[i]
		ui.Key(keys.Next("target:" + target.Target))
		label, help := commandinstall.TargetWords(w.lang, offer.Tool, target.Target)
		if target.Directory == "" {
			help = i18n.SharedFormat(w.lang, "desktop.plugins.commandInstallNoDirectory", map[string]string{"tool": offer.Tool})
		}
		ui.Column().FillWidth().Gap(2).Children(func() {
			ui.Part("radio")
			w.radio(&d.target, target.Target, label, target.Directory == "")
			ui.Part("help")
			ui.Column().FillWidth().Gap(2).PadLeft(radioSize + 8).Children(func() {
				ui.Wrap(help).FontSize(11).Color(p.muted).LineHeight(16).FillWidth()
				if target.Directory != "" {
					ui.Wrap(w.homePath(target.Directory)).Mono().FontSize(11).Color(p.faint).FillWidth()
				}
			})
		})
		if target.Target == d.target {
			chosen = target
		}
	}
	if chosen == nil || chosen.CommandLine == "" {
		return
	}
	heading(i18n.Shared(w.lang, "desktop.plugins.commandInstallCommand"))
	ui.Part("command")
	box(ui.Column()).Children(func() {
		for _, variable := range chosen.Environment {
			ui.Wrap(variable).Mono().FontSize(11).Color(p.muted).FillWidth()
		}
		ui.Wrap(chosen.CommandLine).Mono().FontSize(11).Color(p.fg).FillWidth()
	})
}

// labelled is a small label and its monospaced value on one line.
func (w *window) labelled(label, value string) {
	ui.Row().FillWidth().Gap(6).Children(func() {
		ui.Text(label).FontSize(11).Color(w.pal.muted).Shrink(0)
		ui.Wrap(value).Mono().FontSize(11).Color(w.pal.muted).Grow(1).Shrink(1).MinWidth(0)
	})
}

// radioSize is the diameter of a radio button's ring, radioDot of the dot in it, radioHeight the height of
// its row.
const (
	radioSize, radioDot, radioHeight = 14, 6, 24
)

// radio is a radio button of a group that shares value: one option, chosen when value holds option.
// A disabled option is still announced, as one that cannot be chosen. It reports a change.
func (w *window) radio(value *string, option, label string, disabled bool) bool {
	p := &w.pal
	chosen := *value == option
	ink, ring := p.fg, p.line
	if chosen {
		ring = p.accent
	}
	if disabled {
		ink, ring = p.faint, p.faint
	}
	body := func() {
		ui.Part("ring")
		ui.Row().Size(radioSize, radioSize).Shrink(0).Radius(radioSize/2).Border(1, ring).Center().Children(func() {
			if chosen {
				ui.Part("dot")
				ui.Row().Size(radioDot, radioDot).Shrink(0).Radius(radioDot / 2).Background(p.accent)
			}
		})
		ui.Text(label).FontSize(12).Color(ink).Ellipsis()
	}
	target := value
	var shown string
	if disabled {
		// Viva's RadioBase binds its click handler before Disabled runs, so bind a local
		// copy while disabled to prevent mutating *value on a transition frame.
		shown = *value
		target = &shown
	}
	choice := ui.RadioBase(target, option, label).FillWidth().Height(radioHeight).Gap(8).Items(ui.Center).Justify(ui.Start).Radius(4)
	if disabled {
		choice = choice.Disabled(true).Opacity(0.5)
	} else {
		choice = choice.Focus(w.focusRing())
	}
	choice.Children(body)
	return !disabled && choice.Changed()
}

// joinFacts is the facts as one line, separated by dots, and the loudest tone among them.
func joinFacts(facts []cliFact) (string, factTone) {
	parts := make([]string, 0, len(facts))
	tone := factPlain
	for _, fact := range facts {
		parts = append(parts, fact.text)
		tone = max(tone, fact.tone)
	}
	return strings.Join(parts, " · "), tone
}
