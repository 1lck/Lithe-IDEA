package aiwindow

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the check and processes dialogs.
const (
	// checkDialogWidth is the width of both dialogs, wide enough for a tool's name and the start of
	// its description on one line.
	checkDialogWidth = 600
	// checkToolsHeight is the most the list of a server's tools takes before it scrolls, and
	// checkStderrHeight the most the server's standard error takes.
	checkToolsHeight  = 220
	checkStderrHeight = 120
	// processListHeight is the most the list of processes takes before it scrolls.
	processListHeight = 320
)

// serverCheckDialog shows what checking a library server found: whether an agent can reach it and,
// when it answered, its tools, which the user turns on or off for agents here; what it wrote to its
// standard error; and whether its processes all ended.
func (w *window) serverCheckDialog() {
	p := &w.pal
	m := w.model
	d := &m.library.check
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.title", map[string]string{"name": d.name})
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: checkDialogWidth, NoClose: d.saving}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			switch {
			case d.running:
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.check.running")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				ui.Part("progress")
				ui.Progress(0).Indeterminate().FillWidth()
			case d.err != "" && slices.Contains(serverCheckCodes, d.err):
				ui.Part("refused")
				w.checkRefused(d.err)
			case d.err != "":
				ui.Part("error")
				w.errorBanner(d.err, m.runServerCheck)
			case d.result != nil:
				w.checkResult(d.result)
			}
		})
	}, func() {
		ui.Part("close")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.close"), gfx.Icon{}, buttonGhost, d.saving) {
			ui.After(m.closeServerCheck)
		}
		ui.Part("again")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.check.again"), icons.RefreshCw, buttonAction, d.running || d.saving || m.library.checking(d.name)) {
			ui.After(m.runServerCheck)
		}
		if d.result != nil && d.changed() {
			ui.Part("save")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.check.saveTools"), gfx.Icon{}, buttonPrimary, d.saving) {
				ui.After(m.saveCheckedTools)
			}
		}
	})
	if closed && !d.saving {
		ui.After(m.closeServerCheck)
	}
}

// checkRefused says why Core did not check the server: it is being checked, or a variable or header
// has no value, which the server's dialog gives.
func (w *window) checkRefused(code string) {
	p := &w.pal
	ui.Row().FillWidth().PadSides(8, 8, 8, 12).Gap(8).Radius(10).Background(p.amberSoft).Items(ui.Center).Children(func() {
		ui.Icon(icons.CircleAlert).Size(14, 14).Color(p.amber).Shrink(0)
		ui.Wrap(w.failureText(code)).FontSize(12).Color(p.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
		if code == "agentLibrary.valueMissing" {
			ui.Part("edit")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.check.editServer"), icons.Pencil, buttonAction, false) {
				name := w.model.library.check.name
				ui.After(func() {
					w.model.closeServerCheck()
					w.model.openServer(name)
				})
			}
		}
	})
}

// checkResult is what the check found: how it ended, what the server said of itself, its tools and
// what it wrote to its standard error.
func (w *window) checkResult(result *agents.ServerCheck) {
	p := &w.pal
	ok := result.Result == agents.ServerCheckOK
	ink, fill, icon := p.green, p.greenSoft, icons.CircleCheck
	if !ok {
		ink, fill, icon = p.red, p.redSoft, icons.CircleX
	}
	ui.Part("outcome")
	ui.Row().FillWidth().PadSides(8, 12, 8, 12).Gap(8).Radius(10).Background(fill).Items(ui.Center).Children(func() {
		ui.Icon(icon).Size(14, 14).Color(ink).Shrink(0)
		ui.Wrap(w.checkOutcome(result)).FontSize(12).Weight(gfx.WeightMedium).Color(p.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
		ui.Text(w.duration(result.DurationMs)).FontSize(11.5).Color(p.muted).Shrink(0)
	})
	ui.Part("facts")
	ui.Column().FillWidth().Gap(6).Children(func() {
		if info := result.ServerInfo; info != nil && (info.Name != "" || info.Version != "") {
			ui.Part("server")
			w.previewLineRow(ui.Row(), i18n.Shared(w.lang, "desktop.aiWindow.library.check.serverInfo"), func() {
				ui.Wrap(strings.TrimSpace(info.Name + " " + info.Version)).FontSize(12).Color(p.fg).Grow(1).Shrink(1).MinWidth(0)
			})
		}
		if result.ProtocolVersion != "" {
			ui.Part("protocol")
			w.previewLineRow(ui.Row(), i18n.Shared(w.lang, "desktop.aiWindow.library.check.protocol"), func() {
				ui.Text(result.ProtocolVersion).Mono().FontSize(12).Color(p.fg)
			})
		}
		if result.Step != "" {
			ui.Part("step")
			w.previewLineRow(ui.Row(), i18n.Shared(w.lang, "desktop.aiWindow.library.check.step"), func() {
				ui.Text(w.checkStep(result.Step)).FontSize(12).Color(p.fg)
			})
		}
	})
	if result.CleanupFailed {
		ui.Part("cleanup")
		ui.Row().FillWidth().PadSides(8, 8, 8, 12).Gap(8).Radius(10).Background(p.amberSoft).Items(ui.Center).Children(func() {
			ui.Icon(icons.CircleAlert).Size(14, 14).Color(p.amber).Shrink(0)
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.check.cleanupFailed")).FontSize(12).Color(p.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
			ui.Part("processes")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.processes.open"), icons.Cpu, buttonAction, w.model.library.check.saving) {
				ui.After(w.model.openServerProcesses)
			}
		})
	}
	if ok {
		ui.Part("tools")
		w.checkTools(result)
	}
	if result.Stderr != nil && result.Stderr.Text != "" {
		ui.Part("stderr")
		w.checkStderr(result.Stderr)
	}
}

// checkOutcome says in a sentence how the check ended.
func (w *window) checkOutcome(result *agents.ServerCheck) string {
	switch result.Result {
	case agents.ServerCheckOK:
		return plural(result.ToolCount, i18n.Shared(w.lang, "desktop.aiWindow.library.check.okOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.ok", map[string]string{"count": strconv.Itoa(result.ToolCount)}))
	case agents.ServerCheckStartFailed:
		if result.Reason == "notFound" {
			return i18n.Shared(w.lang, "desktop.aiWindow.library.check.notFound")
		}
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.startRefused")
	case agents.ServerCheckExited:
		if result.ExitCode != nil {
			return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.exitedCode", map[string]string{"code": strconv.FormatInt(*result.ExitCode, 10)})
		}
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.exited")
	case agents.ServerCheckUnreachable:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.unreachable")
	case agents.ServerCheckTimedOut:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.timedOut")
	case agents.ServerCheckHandshakeFailed, agents.ServerCheckProtocolError:
		text := i18n.Shared(w.lang, "desktop.aiWindow.library.check.handshakeFailed")
		if result.Result == agents.ServerCheckProtocolError {
			text = i18n.Shared(w.lang, "desktop.aiWindow.library.check.protocolError")
		}
		switch {
		case result.HTTPStatus != nil:
			text += " " + i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.httpStatus", map[string]string{"status": strconv.Itoa(*result.HTTPStatus)})
		case result.RPCCode != nil:
			text += " " + i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.rpcCode", map[string]string{"code": strconv.FormatInt(*result.RPCCode, 10)})
		}
		return text
	case agents.ServerCheckUnsupported:
		if result.Reason == "secureConnection" {
			return i18n.Shared(w.lang, "desktop.aiWindow.library.check.secureConnection")
		}
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.remoteAddress")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.check.failed")
}

// checkTag is the tag on a library server's row that says in a word what its last check found; its
// tooltip says it in full. A server Core did not contact is no failure.
func (w *window) checkTag(check *rowCheck) {
	switch {
	case check.running:
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.check.checking"), tagFaint)
		return
	case slices.Contains(serverCheckCodes, check.err):
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.notChecked"), w.failureText(check.err), tagFaint)
		return
	case check.result == nil:
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.failed"), w.failureText(check.err), tagRed)
		return
	}
	result := check.result
	word, tone := i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.failed"), tagRed
	switch result.Result {
	case agents.ServerCheckOK:
		word, tone = plural(result.ToolCount, i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.toolsOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.row.tools", map[string]string{"count": strconv.Itoa(result.ToolCount)})), tagGreen
	case agents.ServerCheckStartFailed, agents.ServerCheckExited:
		word = i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.notStarted")
	case agents.ServerCheckUnreachable, agents.ServerCheckHandshakeFailed, agents.ServerCheckProtocolError:
		word = i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.notConnected")
	case agents.ServerCheckTimedOut:
		word = i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.timedOut")
	case agents.ServerCheckUnsupported:
		word, tone = i18n.Shared(w.lang, "desktop.aiWindow.library.check.row.notChecked"), tagFaint
	}
	tip := w.checkOutcome(result)
	if result.CleanupFailed {
		tip += " " + i18n.Shared(w.lang, "desktop.aiWindow.library.check.cleanupFailed")
		if tone == tagGreen {
			tone = tagWarn
		}
	}
	w.tipTag(word, tip, tone)
}

// checkStep names where a failed check stopped.
func (w *window) checkStep(step string) string {
	switch step {
	case "start":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.step.start")
	case "connect":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.step.connect")
	case "endpoint":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.step.endpoint")
	case "initialize":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.step.initialize")
	case "toolsList":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.check.step.toolsList")
	}
	return step
}

// checkTools lists the tools the server listed, each with the switch that lets agents use it or
// leaves it out, and offers to forget the names agents leave out that the server no longer lists.
func (w *window) checkTools(result *agents.ServerCheck) {
	p := &w.pal
	d := &w.model.library.check
	ui.Column().FillWidth().Gap(6).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.check.tools")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.check.toolsNote")).FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
		})
		if len(result.Tools) == 0 {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.check.noTools")).FontSize(12).Color(p.muted)
		} else {
			ui.Part("list")
			ui.Scroll().Scrollbars().FillWidth().MaxHeight(checkToolsHeight).Radius(8).Border(1, p.line).Children(func() {
				for i, tool := range result.Tools {
					ui.Key(tool.Name)
					ui.Column().FillWidth().Children(func() {
						if i > 0 {
							w.rule()
						}
						w.checkToolRow(tool)
					})
				}
			})
		}
		if result.ToolsTruncated {
			ui.Wrap(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.toolsTruncated", map[string]string{
				"shown": strconv.Itoa(len(result.Tools)), "count": strconv.Itoa(result.ToolCount),
			})).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
		}
		var unlisted []string
		for _, name := range result.UnlistedDisabledTools {
			if d.toolOff(name) {
				unlisted = append(unlisted, name)
			}
		}
		if len(unlisted) > 0 {
			ui.Part("unlisted")
			ui.Row().FillWidth().PadSides(6, 6, 6, 12).Gap(8).Radius(10).Background(p.card2).Items(ui.Center).Children(func() {
				ui.Wrap(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.unlisted", map[string]string{
					"names": strings.Join(unlisted, i18n.Shared(w.lang, "desktop.aiWindow.library.separator")),
				})).FontSize(12).Color(p.fg2).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
				ui.Part("drop")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.check.dropUnlisted"), gfx.Icon{}, buttonGhost, d.saving) {
					ui.After(w.model.dropUnlistedTools)
				}
			})
		}
	})
}

// checkToolRow is one tool of the check's list: its switch, its name and its description.
func (w *window) checkToolRow(tool agents.ServerTool) {
	p := &w.pal
	d := &w.model.library.check
	ui.Row().FillWidth().PadSides(6, 10, 6, 10).Gap(10).Items(ui.Center).Children(func() {
		on := !d.toolOff(tool.Name)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.toolSwitch", map[string]string{"name": tool.Name})
		full := !on || len(d.disabled) < maxDisabledTools
		ui.Part("switch")
		if w.toggle(&on, label, d.saving || !full) {
			name, want := tool.Name, on
			ui.After(func() { w.model.switchCheckedTool(name, want) })
		}
		ink := p.fg
		if !on {
			ink = p.faint
		}
		ui.Text(tool.Name).Mono().FontSize(12).Color(ink).Shrink(0).MaxWidth(240).Ellipsis()
		if tool.Description != "" {
			ui.Text(tool.Description).FontSize(11.5).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0).
				Hit(ui.ID(), tool.Description).Tooltip(tool.Description)
		}
	})
}

// checkStderr shows the end of what the server wrote to its standard error, which is its own text:
// Lithe has hidden the values it passed the server, not what the server read elsewhere.
func (w *window) checkStderr(stderr *agents.ServerStderr) {
	p := &w.pal
	ui.Column().FillWidth().Gap(6).Children(func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.check.stderr")).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
			note := i18n.Shared(w.lang, "desktop.aiWindow.library.check.stderrNote")
			if stderr.Truncated {
				note = i18n.Shared(w.lang, "desktop.aiWindow.library.check.stderrTruncated")
			}
			ui.Text(note).FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
		})
		ui.Part("text")
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(checkStderrHeight).Pad(8).Radius(8).Background(p.card2).Border(1, p.line).Children(func() {
			ui.Wrap(stderr.Text).Mono().FontSize(11).Color(p.fg).FillWidth()
		})
	})
}

// serverProcessesDialog lists the processes of this computer that run the library's stdio servers,
// whoever started them, each with what it runs, who started it and the button that ends it.
func (w *window) serverProcessesDialog() {
	p := &w.pal
	m := w.model
	d := &m.library.processes
	closed := ui.Modal(&d.open, i18n.Shared(w.lang, "desktop.aiWindow.library.processes.title"), ui.ModalSpec{Width: checkDialogWidth}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.processes.text")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
			switch {
			case d.err != "":
				ui.Part("error")
				w.errorBanner(d.err, m.readServerProcesses)
				return
			case d.loading && len(d.list.Processes) == 0:
				ui.Part("progress")
				ui.Progress(0).Indeterminate().FillWidth()
				return
			case len(d.list.Processes) == 0:
				ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.processes.none")).FontSize(12).Color(p.faint)
			default:
				ui.Part("list")
				ui.Scroll().Scrollbars().FillWidth().MaxHeight(processListHeight).Radius(10).Border(1, p.line).Children(func() {
					for i, process := range d.list.Processes {
						ui.Key(processKey(process))
						ui.Column().FillWidth().Children(func() {
							if i > 0 {
								w.rule()
							}
							w.processRow(process)
						})
					}
				})
			}
			if d.list.Truncated {
				ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.processes.truncated")).FontSize(11.5).Color(p.faint)
			}
			if d.problem != "" {
				ui.Wrap(w.failureText(d.problem)).FontSize(12).Color(p.red).LineHeight(17).FillWidth()
			}
		})
	}, func() {
		ui.Part("refresh")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.refresh"), icons.RefreshCw, buttonGhost, d.loading) {
			ui.After(m.readServerProcesses)
		}
		ui.Part("close")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.close"), gfx.Icon{}, buttonAction, false) {
			ui.After(m.closeServerProcesses)
		}
	})
	if closed {
		ui.After(m.closeServerProcesses)
	}
}

// processRow is one process: the servers it runs and the agent that started it, then its ID, when
// it started, how many processes it started and the program that started it.
func (w *window) processRow(process agents.ServerProcess) {
	p := &w.pal
	d := &w.model.library.processes
	ui.Row().FillWidth().PadSides(8, 10, 8, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Icon(icons.Cpu).Size(15, 15).Color(p.muted).Shrink(0)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				servers := strings.Join(process.Servers, i18n.Shared(w.lang, "desktop.aiWindow.library.separator"))
				ui.Text(servers).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				if agent := process.Agent; agent != nil {
					ui.Part("agent")
					w.tag(w.processAgent(agent), tagAccent)
				}
			})
			ui.Text(w.processFacts(process)).FontSize(11.5).Color(p.muted).Ellipsis().FillWidth()
		})
		ending := d.ending == processKey(process)
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.processes.end")
		if ending {
			label = i18n.Shared(w.lang, "desktop.aiWindow.library.processes.ending")
		}
		ui.Part("end")
		if w.textButton(label, gfx.Icon{}, buttonDanger, d.ending != "") {
			ui.After(func() { w.model.askEndServerProcess(process) })
		}
	})
}

// processAgent names the agent that started a process, by the catalog's name for it.
func (w *window) processAgent(agent *agents.ProcessAgent) string {
	for _, known := range w.model.agents() {
		if known.PluginID == agent.PluginID && known.AgentID == agent.AgentID {
			return known.Name
		}
	}
	return agent.AgentID
}

// processFacts is the line under a process: its ID, when it started, how many processes it
// started and the program that started it.
func (w *window) processFacts(process agents.ServerProcess) string {
	sep := i18n.Shared(w.lang, "desktop.aiWindow.library.processes.factSeparator")
	facts := []string{i18n.SharedFormat(w.lang, "desktop.aiWindow.library.processes.id", map[string]string{"id": strconv.FormatUint(uint64(process.ProcessID), 10)})}
	if process.StartedAtMs > 0 {
		facts = append(facts, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.processes.started", map[string]string{"time": w.relativeTime(process.StartedAtMs)}))
	}
	if process.Descendants > 0 {
		facts = append(facts, plural(process.Descendants, i18n.Shared(w.lang, "desktop.aiWindow.library.processes.childrenOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.processes.children", map[string]string{"count": strconv.Itoa(process.Descendants)})))
	}
	if parent := process.Parent; parent != nil {
		id := strconv.FormatUint(uint64(parent.ProcessID), 10)
		if parent.Name != "" {
			facts = append(facts, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.processes.parentNamed", map[string]string{"name": parent.Name, "id": id}))
		} else {
			facts = append(facts, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.processes.parent", map[string]string{"id": id}))
		}
	}
	return strings.Join(facts, sep)
}
