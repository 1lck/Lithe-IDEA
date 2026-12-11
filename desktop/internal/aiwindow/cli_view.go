package aiwindow

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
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
func (w *window) cliToolbar(c ui.C) {
	m := w.model
	pending := m.pendingUpdates()
	ui.Row(c).FillWidth().Height(cliToolbarHeight).Shrink(0).PadX(2).Gap(8).Items(ui.Center).Children(func() {
		note, tone := w.cliToolbarNote()
		ui.Text(c, note).FontSize(11.5).Color(tone).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		label := i18n.Shared(w.lang, "desktop.aiWindow.agents.checkNow")
		if m.cli.checking {
			label = i18n.Shared(w.lang, "desktop.aiWindow.agents.checking")
		}
		if w.textButton(c.Part("check"), label, icons.RefreshCw, buttonAction, m.cli.reading) {
			c.After(m.checkNow)
		}
		if len(pending) >= 2 {
			all := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.updateAll", map[string]string{"count": strconv.Itoa(len(pending))})
			if w.textButton(c.Part("updateAll"), all, icons.Download, buttonPrimary, m.cli.update != nil) {
				c.After(func() { m.askUpdateAll(pending) })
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
func (w *window) agentCLIButton(c ui.C, agent Agent, actions agentActions, cols agentColumns) {
	m := w.model
	width := float32(0)
	if cols.update {
		width += agentUpdateWidth
	}
	if cols.notes {
		width += agentNotesWidth + 4
	}
	ui.Row(c).Width(width).Shrink(0).Justify(ui.End).Gap(4).Items(ui.Center).Children(func() {
		if address := m.agentNotesURL(agent.Key); address != "" {
			if w.iconButton(c.Part("notes"), icons.ExternalLink, i18n.Shared(w.lang, "desktop.aiWindow.agents.releaseNotes"), false) {
				c.After(func() { m.openLink(address) })
			}
		}
		switch {
		case m.agentInstallable(agent):
			if w.textButton(c.Part("install"), i18n.Shared(w.lang, "desktop.aiWindow.agents.install"), icons.Download, buttonAction, false) {
				key := agent.Key
				c.After(func() { m.openAgentDetail(key) })
			}
		case actions.update != actionAbsent:
			kind := buttonAction
			if m.cliUpdateAvailable(agent.Key) {
				kind = buttonPrimary
			}
			if w.textButton(c.Part("button"), i18n.Shared(w.lang, "desktop.aiWindow.agents.updateCli"), icons.Download, kind, actions.update == actionDisabled) {
				key := agent.Key
				c.After(func() { m.updateAgentCLI(key) })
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
func (w *window) cliDetails(c ui.C, agent Agent) {
	m := w.model
	p := &w.pal
	probe, _ := m.cli.probe(agent.Key)
	if probe.Found() {
		path := w.homePath(probe.Path)
		w.detailLine(c.Part("cliPath"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.cliPath"), func() { w.detailMono(c, path) })
	}
	version, ok := m.cli.versions[agent.Key]
	if ok && version.Latest != nil {
		latest := version.Latest
		w.detailLine(c.Part("latest"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.latest"), func() {
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, latest.Version).Mono().FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), latest.Version).Tooltip(latest.Version)
				if version.UpdateAvailable {
					w.tag(c.Part("update"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.updateTag"), tagAccent)
				}
				if latest.Stale {
					w.tag(c.Part("stale"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.staleTag"), tagWarn)
				}
				if when := w.relativeTime(latest.CheckedAtMs); when != "" {
					ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.detail.checkedAt", map[string]string{"time": when})).
						FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
				}
				if address := m.agentNotesURL(agent.Key); address != "" {
					label := i18n.Shared(w.lang, "desktop.aiWindow.agents.releaseNotes")
					if w.textButton(c.Part("notes"), label, icons.ExternalLink, buttonGhost, false) {
						c.After(func() { m.openLink(address) })
					}
				}
			})
		})
	}
	if ok && version.CheckFailed != nil {
		text := w.failureText(version.CheckFailed.Code)
		w.detailLine(c.Part("checkFailed"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.checkFailed"), func() {
			ui.Wrap(c, text).FontSize(12).Color(p.amber).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
		})
	}
	if m.cliMissing(agent.Key) {
		w.detailLine(c.Part("install"), i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.install"), func() { w.installArea(c.Part("area"), agent) })
	}
}

// installArea is what the details of an agent whose CLI is missing offer: a button for each command
// installer the plugin provides for it, and one that opens the page that explains installing it; or,
// when the plugin gives neither, the words that say Lithe cannot install it.
func (w *window) installArea(c ui.C, agent Agent) {
	m := w.model
	p := &w.pal
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
		tool := agent.Tool
		if tool == "" {
			tool = w.agentTitle(agent)
		}
		text := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.install.missing", map[string]string{"tool": tool})
		ui.Wrap(c, text).FontSize(12).Color(p.amber).LineHeight(17).FillWidth()
		install := agent.Install
		if m.opts.CLIs == nil || install == nil || (len(install.Installers) == 0 && install.URL == "") {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.install.manual")).FontSize(12).Color(p.muted).LineHeight(17).FillWidth()
			return
		}
		ui.Row(c.Part("buttons")).FillWidth().Gap(8).Children(func() {
			var keys rowkey.Keys
			for _, installer := range install.Installers {
				label := i18n.Shared(w.lang, "desktop.aiWindow.agents.install.run")
				if len(install.Installers) > 1 {
					label = i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.install.runWith", map[string]string{"installer": installer})
				}
				if w.textButton(c.Key(keys.Next(installer)), label, icons.Download, buttonPrimary, m.cli.install != nil) {
					key, id := agent.Key, installer
					c.After(func() { m.askInstall(key, id) })
				}
			}
			if install.URL != "" && m.opts.OpenURL != nil {
				if w.textButton(c.Part("page"), i18n.Shared(w.lang, "desktop.aiWindow.agents.install.page"), icons.ExternalLink, buttonAction, false) {
					address := install.URL
					c.After(func() { m.openLink(address) })
				}
			}
		})
	})
}

// cliOverlays are the dialogs that update and install a CLI, when one is open.
func (w *window) cliOverlays(c ui.C) {
	m := w.model
	if d := m.cli.update; d != nil {
		w.updateDialog(c.Part("update"), d)
	}
	if d := m.cli.install; d != nil {
		w.installDialog(c.Part("install"), d)
	}
}

// updateDialog confirms, runs and reports updating one or more CLIs. Before the user confirms it lists
// each agent with the versions and the command that will run; while the commands run it shows each
// one's state and what they print; at the end it keeps the outcome of each, with why a failed one
// failed.
func (w *window) updateDialog(c ui.C, d *updateDialog) {
	m := w.model
	p := &w.pal
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.titleAll", map[string]string{"count": strconv.Itoa(len(d.items))})
	if len(d.items) == 1 {
		title = i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.update.titleOne", map[string]string{"agent": w.agentTitle(d.items[0].agent)})
	}
	closed := ui.Modal(c, &d.open, title, ui.ModalSpec{Width: cliDialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			if d.phase == updateConfirm {
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.prompt")).FontSize(12).Color(p.fg).LineHeight(18).FillWidth()
			}
			ui.Column(c.Part("items")).FillWidth().Gap(8).Children(func() {
				var keys rowkey.Keys
				for _, item := range d.items {
					w.updateItem(c.Key(keys.Next(item.agent.Key)), d, item)
				}
			})
			if d.phase == updateConfirm {
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.noInput")).FontSize(11.5).Color(p.muted).LineHeight(17).FillWidth()
				return
			}
			w.commandOutput(c, d.output)
		})
	}, func() {
		switch d.phase {
		case updateConfirm:
			if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				c.After(m.closeUpdate)
			}
			label := i18n.Shared(w.lang, "desktop.aiWindow.agents.update.confirm")
			if len(d.items) > 1 {
				label = i18n.Shared(w.lang, "desktop.aiWindow.agents.update.confirmAll")
			}
			if w.textButton(c.Part("confirm"), label, icons.Download, buttonPrimary, false) {
				c.After(m.runUpdates)
			}
		case updateRunning:
			if w.textButton(c.Part("stop"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonAction, false) {
				c.After(m.closeUpdate)
			}
		default:
			if w.textButton(c.Part("done"), i18n.Shared(w.lang, "ui.done"), gfx.Icon{}, buttonPrimary, false) {
				c.After(m.closeUpdate)
			}
		}
	})
	if closed {
		c.After(m.closeUpdate)
	}
}

// updateItem is one agent of the update dialog: its name and versions, what happened to it or the
// command that will run, and why it failed.
func (w *window) updateItem(c ui.C, d *updateDialog, item *updateItem) {
	p := &w.pal
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		ui.Row(c.Part("head")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, w.agentTitle(item.agent)).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if versions := w.updateVersions(item); versions != "" {
				ui.Text(c, versions).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Spacer(c)
			if d.phase != updateConfirm {
				w.updateState(c.Part("state"), item)
			}
		})
		ui.Wrap(c, item.command).Mono().FontSize(11).Color(p.faint).FillWidth()
		if item.state == itemFailed && item.err != nil {
			ui.Wrap(c, w.updateFailureText(item.err)).FontSize(11.5).Color(p.red).LineHeight(16).FillWidth()
		}
		if item.state == itemDone && item.recovery.Agent != "" {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.agents.cliRecovery.checked")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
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
func (w *window) updateState(c ui.C, item *updateItem) {
	switch item.state {
	case itemRunning:
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.running"), tagAccent)
	case itemDone:
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.done"), tagGreen)
	case itemFailed:
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.failed"), tagRed)
	case itemSkipped:
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.skipped"), tagFaint)
	default:
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.update.pending"), tagPlain)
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
func (w *window) commandOutput(c ui.C, output *commandinstall.Output) {
	p := &w.pal
	text := output.Text()
	if text == "" {
		return
	}
	ui.Text(c, i18n.Shared(w.lang, "desktop.plugins.commandInstallOutput")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg)
	ui.Scroll(c.Part("scroll")).Scrollbars().FillWidth().MaxHeight(cliOutputHeight).Pad(8).Radius(8).Background(p.card2).Border(1, p.line).Children(func() {
		ui.Wrap(c, text).Mono().FontSize(11).Color(p.fg).FillWidth()
	})
}

// installDialog installs a missing CLI: what will run and where its commands land, the places the user
// may choose between, then what the installation prints and how it ended. The offer is the one the
// plugin management dialog shows for the same installer.
func (w *window) installDialog(c ui.C, d *installDialog) {
	m := w.model
	p := &w.pal
	name := w.agentTitle(d.agent)
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.install.title", map[string]string{"agent": name})
	tool := ""
	if d.offer != nil {
		tool = d.offer.Tool
	}
	closed := ui.Modal(c, &d.open, title, ui.ModalSpec{Width: cliDialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			switch d.phase {
			case installOffering:
				ui.Text(c, i18n.Shared(w.lang, "native.loading")).FontSize(12).Color(p.muted)
				ui.Progress(c.Part("progress"), 0).Indeterminate().FillWidth()
			case installConfirm:
				w.installOffer(c, d)
			case installRunning:
				w.installProgress(c, d.output)
				w.commandOutput(c, d.output)
			case installDone:
				ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.plugins.commandInstalled", map[string]string{"directory": w.homePath(d.directory)})).
					FontSize(12).Color(p.green).LineHeight(18).FillWidth()
				w.commandOutput(c, d.output)
			default:
				ui.Wrap(c, commandinstall.FailureText(w.lang, tool, d.err)).FontSize(12).Color(p.red).LineHeight(18).FillWidth()
				w.commandOutput(c, d.output)
			}
		})
	}, func() {
		switch d.phase {
		case installOffering:
			if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				c.After(m.closeInstall)
			}
		case installConfirm:
			if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				c.After(m.closeInstall)
			}
			if w.textButton(c.Part("confirm"), i18n.Shared(w.lang, "desktop.marketplace.install"), icons.Download, buttonPrimary, !d.offer.Usable(d.target)) {
				c.After(m.runInstall)
			}
		case installRunning:
			if w.textButton(c.Part("stop"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonAction, false) {
				c.After(m.closeInstall)
			}
		case installDone:
			if w.textButton(c.Part("done"), i18n.Shared(w.lang, "ui.done"), gfx.Icon{}, buttonPrimary, false) {
				c.After(m.closeInstall)
			}
		default:
			if w.textButton(c.Part("close"), i18n.Shared(w.lang, "ui.close"), gfx.Icon{}, buttonGhost, false) {
				c.After(m.closeInstall)
			}
			if w.textButton(c.Part("retry"), i18n.Shared(w.lang, "desktop.aiWindow.retry"), gfx.Icon{}, buttonPrimary, false) {
				c.After(func() { m.retryInstall(d) })
			}
		}
	})
	if closed {
		c.After(m.closeInstall)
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
func (w *window) installProgress(c ui.C, output *commandinstall.Output) {
	progress, ok := output.LastProgress()
	if !ok {
		ui.Text(c, i18n.Shared(w.lang, "settings.general.installing")).FontSize(12).Color(w.pal.muted)
		ui.Progress(c.Part("bar"), 0).Indeterminate().FillWidth()
		return
	}
	ui.Wrap(c, commandinstall.ProgressText(w.lang, progress)).FontSize(12).Color(w.pal.muted).FillWidth()
	if progress.Phase == "downloading" && progress.Total > 0 {
		ui.Progress(c.Part("bar"), float32(progress.Received)/float32(progress.Total)).FillWidth()
		return
	}
	ui.Progress(c.Part("bar"), 0).Indeterminate().FillWidth()
}

// installOffer is the confirmation: what runs, whether it downloads, and where the commands may go. A
// download names the archive's addresses and digest instead of a tool and its command line.
func (w *window) installOffer(c ui.C, d *installDialog) {
	p := &w.pal
	offer := d.offer
	box := func(k ui.C) ui.Box {
		return ui.Column(k).FillWidth().Gap(2).Pad(8).Radius(8).Background(p.card2).Border(1, p.line)
	}
	heading := func(text string) {
		ui.Text(c, text).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).PadTop(4)
	}
	if download := offer.Download; download != nil {
		ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.plugins.commandInstallDownloadPrompt", map[string]string{
			"commands": commandinstall.List(offer.Commands), "version": download.Version,
		})).FontSize(12).Color(p.fg).LineHeight(18).FillWidth()
		ui.Wrap(c, i18n.Shared(w.lang, "desktop.plugins.commandInstallDownloadNetwork")).FontSize(11.5).Color(p.amber).LineHeight(17).FillWidth()
		heading(i18n.Shared(w.lang, "desktop.plugins.commandInstallSource"))
		box(c.Part("source")).Children(func() {
			ui.Wrap(c, download.URL).Mono().FontSize(11).Color(p.fg).FillWidth()
			for i, mirror := range download.Mirrors {
				w.labelled(c.KeyInt(i), i18n.Shared(w.lang, "desktop.plugins.commandInstallMirror"), mirror)
			}
			w.labelled(c.Part("digest"), i18n.Shared(w.lang, "desktop.plugins.commandInstallDigest"), download.SHA256)
		})
	} else {
		ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.plugins.commandInstallPrompt", map[string]string{
			"tool": offer.Tool, "commands": commandinstall.List(offer.Commands),
		})).FontSize(12).Color(p.fg).LineHeight(18).FillWidth()
		if offer.MayUseNetwork {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.plugins.commandInstallNetwork")).FontSize(11.5).Color(p.amber).LineHeight(17).FillWidth()
		}
	}
	heading(i18n.Shared(w.lang, "desktop.plugins.commandInstallLocation"))
	var chosen *commandinstall.Target
	var keys rowkey.Keys
	for i := range offer.Targets {
		target := &offer.Targets[i]
		k := c.Key(keys.Next("target:" + target.Target))
		label, help := commandinstall.TargetWords(w.lang, offer.Tool, target.Target)
		if target.Directory == "" {
			help = i18n.SharedFormat(w.lang, "desktop.plugins.commandInstallNoDirectory", map[string]string{"tool": offer.Tool})
		}
		ui.Column(k).FillWidth().Gap(2).Children(func() {
			w.radio(k.Part("radio"), &d.target, target.Target, label, target.Directory == "")
			ui.Column(k.Part("help")).FillWidth().Gap(2).PadLeft(radioSize + 8).Children(func() {
				ui.Wrap(c, help).FontSize(11).Color(p.muted).LineHeight(16).FillWidth()
				if target.Directory != "" {
					ui.Wrap(c, w.homePath(target.Directory)).Mono().FontSize(11).Color(p.faint).FillWidth()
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
	box(c.Part("command")).Children(func() {
		for _, variable := range chosen.Environment {
			ui.Wrap(c, variable).Mono().FontSize(11).Color(p.muted).FillWidth()
		}
		ui.Wrap(c, chosen.CommandLine).Mono().FontSize(11).Color(p.fg).FillWidth()
	})
}

// labelled is a small label and its monospaced value on one line.
func (w *window) labelled(c ui.C, label, value string) {
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, label).FontSize(11).Color(w.pal.muted).Shrink(0)
		ui.Wrap(c, value).Mono().FontSize(11).Color(w.pal.muted).Grow(1).Shrink(1).MinWidth(0)
	})
}

// radioSize is the diameter of a radio button's ring, radioDot of the dot in it, radioHeight the height of
// its row.
const (
	radioSize, radioDot, radioHeight = 14, 6, 24
)

// radio is a radio button of a group that shares value: one option, chosen when value holds option.
// A disabled option is still announced, as one that cannot be chosen. It reports a change.
func (w *window) radio(c ui.C, value *string, option, label string, disabled bool) bool {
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
		ui.Row(c.Part("ring")).Size(radioSize, radioSize).Shrink(0).Radius(radioSize/2).Border(1, ring).Center().Children(func() {
			if chosen {
				ui.Row(c.Part("dot")).Size(radioDot, radioDot).Shrink(0).Radius(radioDot / 2).Background(p.accent)
			}
		})
		ui.Text(c, label).FontSize(12).Color(ink).Ellipsis()
	}
	if disabled {
		inert := ui.Row(c).FillWidth().Height(radioHeight).Gap(8).Items(ui.Center).Justify(ui.Start).Radius(4).Opacity(0.5).
			HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleRadio, Value: label, Checked: chosen, Selected: chosen, Disabled: true})
		inert.Children(body)
		return false
	}
	choice := ui.RadioBase(c, value, option, label).FillWidth().Height(radioHeight).Gap(8).Items(ui.Center).Justify(ui.Start).Radius(4).Focus(w.focusRing())
	choice.Children(body)
	return choice.Changed()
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
