package workbench

import (
	"net"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the Ports tool window of a remote workspace (remote_ports.go) and the status
// bar's count of its forwards.

const (
	// remotePortsRowHeight is the height of a row of the list and of its header.
	remotePortsRowHeight = 26
	// The widths of the list's fixed columns; the Process column takes the rest.
	remotePortsRemoteWidth = 200
	remotePortsLabelWidth  = 120
	remotePortsLocalWidth  = 150
	remotePortsSourceWidth = 90
	remotePortsStatusWidth = 170
	remotePortsActionWidth = 96
)

// remotePortsActions declares the Ports window's header actions: the security note of forwards
// (S30), Add Forwarding Rule and Stop All Forwards.
func (a *App) remotePortsActions(p *project) {
	r := p.remote
	if r == nil {
		return
	}
	language := a.language()
	ui.Part("ports-help")
	ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
		Tooltip(i18n.Shared(language, "desktop.remote.ports.help"))
	ui.Part("ports-rule-add")
	if _, clicked := a.toolIconButton(i18n.Shared(language, "desktop.remote.ports.ruleAdd"), icons.Plus, false, r.session == "" || r.ports.stoppingAll); clicked {
		ui.After(func() { a.openRemotePortRule(p, nil, surfaceToolbar) })
	}
	disabled := r.session == "" || len(r.ports.forwards) == 0 || r.ports.stoppingAll
	ui.Part("ports-stop-all")
	if _, clicked := a.toolIconButton(i18n.Shared(language, "desktop.remote.ports.stopAll"), icons.Square, false, disabled); clicked {
		ui.After(func() { a.stopAllRemotePorts(p, surfaceToolbar) })
	}
}

// remotePortsView declares the body of the Ports window: the field a port is typed into, the
// window's message, the list of ports and the forwarding rules, running or remembered.
func (a *App) remotePortsView(p *project) {
	r := p.remote
	if r == nil {
		a.toolPlaceholder()
		return
	}
	a.showRemotePorts(p)
	ports := &r.ports
	language := a.language()
	ui.Column().Fill().Background(a.colors.Editor).Children(func() {
		a.remotePortsAddRow(p)
		switch ports.addRefused {
		case "":
		case "credentials":
			ui.Part("add-invalid")
			a.remotePortsLine(i18n.Shared(language, "desktop.remote.ports.addCredentials"), a.theme.Danger)
		default:
			ui.Part("add-invalid")
			a.remotePortsLine(i18n.Shared(language, "desktop.remote.ports.addInvalid"), a.theme.Danger)
		}
		if ports.notice != "" {
			ui.Part("notice")
			a.remotePortsLine(ports.notice, a.colors.Warning)
		}
		ui.Divider()
		if r.session == "" {
			a.panelMessage(i18n.Shared(language, "desktop.remote.ports.disconnected"), a.colors.Subtle)
			return
		}
		if ports.readFailed != "" {
			ui.Part("read-failed")
			a.remotePortsLine(i18n.SharedFormat(language, "desktop.remote.ports.readFailed",
				map[string]string{"reason": ports.readFailed}), a.theme.Danger)
		}
		rows, rules, idle := ports.rows(), ports.rules(), ports.idleRules()
		empty := i18n.Shared(language, "desktop.remote.ports.empty")
		if !ports.listed && ports.readFailed == "" {
			empty = i18n.Shared(language, "desktop.remote.ports.loading")
		}
		if len(rows) == 0 && len(rules) == 0 && len(idle) == 0 {
			a.panelMessage(empty, a.colors.Subtle)
			return
		}
		if len(rows) > 0 {
			a.remotePortsHeader()
		}
		ui.Part("ports-list")
		ui.Scroll().Scrollbars().Fill().Children(func() {
			if len(rows) == 0 {
				ui.Part("ports-empty")
				a.remotePortsLine(empty, a.colors.Subtle)
			}
			for _, row := range rows {
				ui.Key("port:" + row.key.host + ":" + strconv.Itoa(int(row.key.port)))
				a.remotePortsRow(p, row)
			}
			if len(rules) > 0 || len(idle) > 0 {
				a.remotePortRules(p, rules, idle)
			}
		})
	})
	a.remotePortsConfirm(p)
	a.remotePortsLocal(p)
	a.remotePortsLabel(p)
	a.remotePortRuleDialog(p)
}

// remotePortsLine declares a line of the window's messages in color.
func (a *App) remotePortsLine(text string, color gfx.Color) {
	ui.Row().FillWidth().Shrink(0).PadX(shellContentPad).PadY(4).Children(func() {
		ui.Paragraph(text, 3).Grow(1).Color(color)
	})
}

// remotePortsAddRow declares the field a port, host:port or URL is typed into and the button that
// forwards it.
func (a *App) remotePortsAddRow(p *project) {
	ports := &p.remote.ports
	language := a.language()
	ui.Part("ports-add")
	ui.Row().FillWidth().Height(panelHeaderHeight).Shrink(0).Items(ui.Center).Gap(6).PadX(8).Children(func() {
		unavailable := p.remote.session == "" || ports.adding || ports.stoppingAll
		ui.Part("field")
		submitted := ui.TextField(&ports.add, i18n.Shared(language, "desktop.remote.ports.addLabel"),
			i18n.Shared(language, "desktop.remote.ports.addPlaceholder")).Grow(1).Disabled(unavailable).Submitted()
		ui.Part("button")
		add := ui.Button(i18n.Shared(language, "desktop.remote.ports.add")).Outline().
			Disabled(unavailable || strings.TrimSpace(ports.add.Text()) == "")
		if (submitted || add.Clicked()) && !unavailable {
			surface := surfaceButton
			if submitted {
				surface = surfaceShortcut
			}
			ui.After(func() {
				if a.project == p {
					a.addRemotePort(p, surface)
				}
			})
		}
	})
}

// remotePortsHeader declares the header of the list.
func (a *App) remotePortsHeader() {
	language := a.language()
	ui.Part("ports-header")
	ui.Row().FillWidth().Height(remotePortsRowHeight).Shrink(0).Items(ui.Center).PadX(shellContentPad).Children(func() {
		column := func(key, text string, width float32) {
			ui.Part(key)
			cell := ui.Row().Shrink(0).Items(ui.Center)
			if width > 0 {
				cell = cell.Width(width)
			} else {
				cell = cell.Grow(1).Shrink(1).MinWidth(0)
			}
			cell.Children(func() {
				ui.Text(text).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
			})
		}
		column("remote", i18n.Shared(language, "desktop.remote.ports.columnRemote"), remotePortsRemoteWidth)
		column("label", i18n.Shared(language, "desktop.remote.ports.columnLabel"), remotePortsLabelWidth)
		column("local", i18n.Shared(language, "desktop.remote.ports.columnLocal"), remotePortsLocalWidth)
		column("process", i18n.Shared(language, "desktop.remote.ports.columnProcess"), 0)
		column("source", i18n.Shared(language, "desktop.remote.ports.columnSource"), remotePortsSourceWidth)
		column("status", i18n.Shared(language, "desktop.remote.ports.columnStatus"), remotePortsStatusWidth)
		ui.Part("actions")
		ui.Row().Width(remotePortsActionWidth).Shrink(0)
	})
	ui.Divider()
}

// remotePortsProcess is the Process column of row: the command name and process ID of each
// listening process the host named, or Unknown.
func remotePortsProcess(language i18n.Language, row remotePortRow) string {
	var names []string
	seen := map[uint32]bool{}
	for _, port := range row.listening {
		if port.PID == 0 || seen[port.PID] {
			continue
		}
		seen[port.PID] = true
		names = append(names, i18n.SharedFormat(language, "desktop.remote.ports.process",
			map[string]string{"process": port.Process, "pid": strconv.FormatUint(uint64(port.PID), 10)}))
	}
	if len(names) == 0 {
		if len(row.listening) == 0 {
			return ""
		}
		return i18n.Shared(language, "desktop.remote.ports.processUnknown")
	}
	return strings.Join(names, ", ")
}

// remotePortsRemoteFits is the most characters of the Remote Port column that its width shows
// whole; a longer text, such as a URL, a global IPv6 address or a long host name, ends in an
// ellipsis, so its tooltip gives it whole.
const remotePortsRemoteFits = 24

// remotePortsRemote is the Remote Port column of row and its tooltip. The column reads the URL the
// user added the port as; otherwise the first address the host listens on for it, IPv4 first,
// with the count of the others; otherwise the address the user typed or the forward's target.
// The tooltip gives what the column cuts off or leaves out: the URL with every address the host
// listens on for its port, every address of a port the host listens on more than once, or a text
// longer than the column shows whole. It is "" when the column says everything.
func remotePortsRemote(language i18n.Language, row remotePortRow) (text, tip string) {
	port := strconv.Itoa(int(row.key.port))
	addresses := row.addresses()
	switch {
	case row.url():
		text = row.added.scheme + "://" + net.JoinHostPort(row.added.host, port) + row.added.path
	case len(addresses) > 1:
		text = i18n.SharedFormat(language, "desktop.remote.ports.remoteMore",
			map[string]string{"address": addresses[0], "count": strconv.Itoa(len(addresses) - 1)})
	case len(addresses) == 1:
		text = addresses[0]
	default:
		text = net.JoinHostPort(row.target(), port)
	}
	listening := strings.Join(addresses, ", ")
	switch {
	case row.url() && len(addresses) > 0:
		tip = i18n.SharedFormat(language, "desktop.remote.ports.remoteUrlListening", map[string]string{"url": text, "addresses": listening})
	case len(addresses) > 1:
		tip = i18n.SharedFormat(language, "desktop.remote.ports.remoteListening", map[string]string{"addresses": listening})
	case utf8.RuneCountInString(text) > remotePortsRemoteFits:
		tip = text
	}
	return text, tip
}

// remotePortsStatus is the Status column of row and its colour.
func (a *App) remotePortsStatus(ports *remotePorts, row remotePortRow) (string, gfx.Color) {
	language := a.language()
	switch ports.busy[row.key] {
	case remotePortForwarding:
		return i18n.Shared(language, "desktop.remote.ports.statusForwarding"), a.colors.Subtle
	case remotePortStopping:
		return i18n.Shared(language, "desktop.remote.ports.statusStopping"), a.colors.Subtle
	}
	if reason := ports.failed[row.key]; reason != "" {
		return i18n.SharedFormat(language, "desktop.remote.ports.statusFailed", map[string]string{"reason": reason}), a.theme.Danger
	}
	if row.forward != nil {
		return i18n.Shared(language, "desktop.remote.ports.statusForwarded"), a.colors.Success
	}
	return i18n.Shared(language, "desktop.remote.ports.statusNotForwarded"), a.colors.Subtle
}

// remotePortsRow declares one row of the list, its actions and its context menu.
func (a *App) remotePortsRow(p *project, row remotePortRow) {
	r := p.remote
	ports := &r.ports
	language := a.language()
	busy := ports.busy[row.key] != 0 || ports.stoppingAll
	status, statusColor := a.remotePortsStatus(ports, row)
	source := i18n.Shared(language, "desktop.remote.ports.sourceManual")
	if len(row.listening) > 0 {
		source = i18n.Shared(language, "desktop.remote.ports.sourceListening")
	}
	local := ""
	localTip := ""
	if row.forward != nil {
		local = remotePortAddress(*row.forward)
		if row.forward.LocalPortChanged && row.forward.RequestedLocalPort != nil {
			localTip = i18n.SharedFormat(language, "desktop.remote.ports.localChanged", map[string]string{
				"requested": strconv.Itoa(int(*row.forward.RequestedLocalPort)),
				"port":      strconv.Itoa(int(row.forward.LocalPort)),
			})
		}
	}
	remote, remoteTip := remotePortsRemote(language, row)
	line := ui.Row().FillWidth().Height(remotePortsRowHeight).Shrink(0).Items(ui.Center).PadX(shellContentPad).
		Hover(ui.Look{}.Background(a.colors.Hover)).
		HitWith(ui.ID(), remote, gfx.HitOptions{Value: status, SkipFocus: true})
	line.Children(func() {
		ui.Part("remote")
		remoteCell := ui.Row().Width(remotePortsRemoteWidth).Shrink(0).Items(ui.Center)
		if remoteTip != "" {
			// The cell takes an identity for its tooltip, which gives what the column cuts off or
			// leaves out.
			ui.Part("remote")
			remoteCell = remoteCell.HitWith(ui.ID(), remoteTip, gfx.HitOptions{Role: gfx.RoleStatus, SkipFocus: true}).
				Tooltip(remoteTip)
		}
		remoteCell.Children(func() {
			ui.Text(remote).Color(a.colors.Text).Ellipsis()
		})
		a.remotePortsLabelCell(ports.labels[row.key])
		ui.Part("local")
		localCell := ui.Row().Width(remotePortsLocalWidth).Shrink(0).Items(ui.Center)
		color := a.colors.Text
		if localTip != "" {
			// The cell takes an identity for its tooltip, which says why the port differs.
			color = a.colors.Warning
			ui.Part("local")
			localCell = localCell.HitWith(ui.ID(), local, gfx.HitOptions{Role: gfx.RoleStatus, Value: localTip, SkipFocus: true}).
				Tooltip(localTip)
		}
		localCell.Children(func() {
			ui.Text(local).Color(color).Ellipsis()
		})
		ui.Part("process")
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
			ui.Text(remotePortsProcess(language, row)).Color(a.colors.Subtle).Ellipsis()
		})
		ui.Part("source")
		ui.Row().Width(remotePortsSourceWidth).Shrink(0).Items(ui.Center).Children(func() {
			ui.Text(source).Color(a.colors.Subtle).Ellipsis()
		})
		ui.Part("status")
		ui.Row().Width(remotePortsStatusWidth).Shrink(0).Items(ui.Center).Children(func() {
			ui.Text(status).Color(statusColor).Ellipsis()
		})
		ui.Part("actions")
		ui.Row().Width(remotePortsActionWidth).Shrink(0).Items(ui.Center).Justify(ui.End).Gap(2).Children(func() {
			a.remotePortsRowActions(p, row, busy)
		})
	})
	ui.ContextMenu(line, func(menu *ui.MenuItems) {
		menu.WidthRange(180, 280)
		if row.forward != nil {
			forward := *row.forward
			if _, browsable := row.browserURL(); browsable {
				if menu.Item(i18n.Shared(language, "desktop.remote.ports.openBrowser")).Icon(icons.ExternalLink).Clicked() {
					ui.After(func() { a.openRemotePort(row, surfaceContextMenu) })
				}
			}
			if menu.Item(i18n.Shared(language, "desktop.remote.ports.copyAddress")).Icon(icons.Copy).Clicked() {
				ui.After(func() { a.copyRemotePort(row, surfaceContextMenu) })
			}
			if menu.Item(i18n.Shared(language, "desktop.remote.ports.changeLocal")).Icon(icons.Pencil).Disabled(busy || r.session == "").Clicked() {
				ui.After(func() { a.chooseRemoteLocalPort(p, row.key, surfaceContextMenu) })
			}
			if menu.Item(i18n.Shared(language, "desktop.remote.ports.stop")).Icon(icons.Square).Disabled(busy).Clicked() {
				ui.After(func() { a.stopRemotePort(p, row.key, forward.ID, surfaceContextMenu) })
			}
		} else {
			if menu.Item(i18n.Shared(language, "desktop.remote.ports.forward")).Icon(icons.ArrowLeftRight).Disabled(busy || r.session == "").Clicked() {
				ui.After(func() { a.forwardRemotePort(p, row.key, row.target(), false, surfaceContextMenu) })
			}
			if menu.Item(i18n.Shared(language, "desktop.remote.ports.forwardLocal")).Icon(icons.Pencil).Disabled(busy || r.session == "").Clicked() {
				ui.After(func() { a.chooseRemoteLocalPort(p, row.key, surfaceContextMenu) })
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(language, "desktop.remote.ports.editLabel")).Icon(icons.Tag).Clicked() {
			key := row.key
			ui.After(func() { a.editRemotePortLabel(p, remotePortLabelTarget{key: &key}, surfaceContextMenu) })
		}
		if row.added != nil && row.forward == nil && len(row.listening) == 0 {
			if menu.Item(i18n.Shared(language, "desktop.remote.ports.remove")).Icon(icons.Trash2).Disabled(busy).Clicked() {
				ui.After(func() { a.removeRemotePort(p, row.key) })
			}
		}
	})
}

// remotePortsRowActions declares the buttons at the end of row: Open in Browser — unless the row's
// URL is not one a browser opens — Copy Local Address and Stop Forwarding for a forwarded port,
// Forward otherwise.
func (a *App) remotePortsRowActions(p *project, row remotePortRow, busy bool) {
	language := a.language()
	if row.forward == nil {
		ui.Part("forward")
		if _, clicked := a.toolIconButton(i18n.Shared(language, "desktop.remote.ports.forward"), icons.ArrowLeftRight, false, busy || p.remote.session == ""); clicked {
			ui.After(func() { a.forwardRemotePort(p, row.key, row.target(), false, surfaceButton) })
		}
		return
	}
	forward := *row.forward
	if _, browsable := row.browserURL(); browsable {
		ui.Part("open")
		if _, clicked := a.toolIconButton(i18n.Shared(language, "desktop.remote.ports.openBrowser"), icons.ExternalLink, false, false); clicked {
			ui.After(func() { a.openRemotePort(row, surfaceButton) })
		}
	}
	ui.Part("copy")
	if _, clicked := a.toolIconButton(i18n.Shared(language, "desktop.remote.ports.copyAddress"), icons.Copy, false, false); clicked {
		ui.After(func() { a.copyRemotePort(row, surfaceButton) })
	}
	ui.Part("stop")
	if _, clicked := a.toolIconButton(i18n.Shared(language, "desktop.remote.ports.stop"), icons.Square, false, busy); clicked {
		ui.After(func() { a.stopRemotePort(p, row.key, forward.ID, surfaceButton) })
	}
}

// remotePortsConfirm declares the question a forward to a target outside the host's loopback
// interface waits for (S28). Closing it is a refusal.
func (a *App) remotePortsConfirm(p *project) {
	ports := &p.remote.ports
	if ports.confirm == nil {
		ports.confirmOpen = false
		return
	}
	language := a.language()
	pending := *ports.confirm
	unavailable := p.remote.session == "" || ports.busy[pending.key] != 0 || ports.stoppingAll
	target := net.JoinHostPort(pending.host, strconv.Itoa(int(pending.key.port)))
	ui.Part("ports-confirm")
	closed := ui.Modal(&ports.confirmOpen, i18n.Shared(language, "desktop.remote.ports.confirmTitle"), ui.ModalSpec{}, func() {
		ui.Paragraph(i18n.SharedFormat(language, "desktop.remote.ports.confirmBody",
			map[string]string{"target": target, "name": p.remote.name}), 5).Color(a.colors.Warning)
	}, func() {
		if ui.Button(i18n.Shared(language, "desktop.remote.ports.confirmCancel")).Outline().Clicked() {
			ports.confirmOpen = false
		}
		if ui.Button(i18n.Shared(language, "desktop.remote.ports.confirmForward")).Primary().Disabled(unavailable).Clicked() {
			ui.After(func() {
				if a.project == p {
					a.confirmRemotePort(p)
				}
			})
		}
	})
	if closed || !ports.confirmOpen {
		if ports.confirm != nil {
			a.operationRejected("remote_port_forward", "target_declined")
		}
		ports.confirm, ports.confirmOpen = nil, false
	}
}

// remotePortsLocal declares the dialog the local port of a row is chosen in. Closing it changes
// nothing.
func (a *App) remotePortsLocal(p *project) {
	ports := &p.remote.ports
	if ports.local == nil {
		ports.localOpen = false
		return
	}
	language := a.language()
	row, _ := ports.row(*ports.local)
	unavailable := p.remote.session == "" || ports.busy[*ports.local] != 0 || ports.stoppingAll
	remote, _ := remotePortsRemote(language, row)
	ui.Part("ports-local")
	closed := ui.Modal(&ports.localOpen, i18n.Shared(language, "desktop.remote.ports.localTitle"), ui.ModalSpec{}, func() {
		ui.Paragraph(i18n.SharedFormat(language, "desktop.remote.ports.localBody",
			map[string]string{"remote": remote, "name": p.remote.name}), 5).Color(a.colors.Text)
		ui.Part("ports-local-field")
		submitted := ui.TextField(&ports.localField, i18n.Shared(language, "desktop.remote.ports.localLabel"),
			i18n.Shared(language, "desktop.remote.ports.localLabel")).FillWidth().Disabled(unavailable).Submitted()
		if ports.localInvalid {
			ui.Text(i18n.Shared(language, "desktop.remote.ports.localInvalid")).FontSize(12).Color(a.theme.Danger)
		}
		if submitted && !unavailable {
			ui.After(func() {
				if a.project == p {
					a.applyRemoteLocalPort(p)
				}
			})
		}
	}, func() {
		if ui.Button(i18n.Shared(language, "desktop.remote.ports.localCancel")).Outline().Clicked() {
			ports.localOpen = false
		}
		if ui.Button(i18n.Shared(language, "desktop.remote.ports.localApply")).Primary().Disabled(unavailable).Clicked() {
			ui.After(func() {
				if a.project == p {
					a.applyRemoteLocalPort(p)
				}
			})
		}
	})
	if closed || !ports.localOpen {
		ports.local, ports.localOpen, ports.localInvalid = nil, false, false
	}
}

// remotePortsLabelFits is the most characters of the Label column that its width shows whole.
const remotePortsLabelFits = 14

// remotePortsLabelCell declares the Label column of a row or a rule: the name the user gave it.
func (a *App) remotePortsLabelCell(label string) {
	ui.Part("label")
	cell := ui.Row().Width(remotePortsLabelWidth).Shrink(0).Items(ui.Center)
	if utf8.RuneCountInString(label) > remotePortsLabelFits {
		// The cell takes an identity for its tooltip, which gives the label the column cuts off.
		ui.Part("label")
		cell = cell.HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleStatus, SkipFocus: true}).Tooltip(label)
	}
	cell.Children(func() {
		ui.Text(label).Color(a.colors.Text).Ellipsis()
	})
}

// remotePortsLabel declares the dialog the label of a row or a rule is typed in. Closing it
// changes nothing.
func (a *App) remotePortsLabel(p *project) {
	ports := &p.remote.ports
	if ports.label == nil {
		ports.labelOpen = false
		return
	}
	language := a.language()
	ui.Part("ports-label")
	closed := ui.Modal(&ports.labelOpen, i18n.Shared(language, "desktop.remote.ports.labelTitle"), ui.ModalSpec{}, func() {
		ui.Paragraph(i18n.Shared(language, "desktop.remote.ports.labelBody"), 5).Color(a.colors.Text)
		ui.Part("ports-label-field")
		submitted := ui.TextField(&ports.labelField, i18n.Shared(language, "desktop.remote.ports.labelField"),
			i18n.Shared(language, "desktop.remote.ports.labelField")).FillWidth().Submitted()
		if ports.labelInvalid {
			ui.Text(i18n.Shared(language, "desktop.remote.ports.labelInvalid")).FontSize(12).Color(a.theme.Danger)
		}
		if submitted {
			ui.After(func() { a.applyRemotePortLabel(p) })
		}
	}, func() {
		if ui.Button(i18n.Shared(language, "desktop.remote.ports.labelCancel")).Outline().Clicked() {
			ports.labelOpen = false
		}
		if ui.Button(i18n.Shared(language, "desktop.remote.ports.labelApply")).Primary().Clicked() {
			ui.After(func() { a.applyRemotePortLabel(p) })
		}
	})
	if closed || !ports.labelOpen {
		ports.label, ports.labelOpen, ports.labelInvalid = nil, false, false
	}
}

// remotePortsStatusItem declares the status bar's count of the forwards of the open remote
// workspace, next to its connection, while it forwards a port. A click opens the Ports window.
func (a *App) remotePortsStatusItem() {
	p := a.project
	if p == nil || p.remote == nil || len(p.remote.ports.forwards) == 0 {
		return
	}
	language := a.language()
	count := strconv.Itoa(len(p.remote.ports.forwards))
	ui.Part("remote-ports")
	button := ui.Row().Height(chromeStatusItem).Shrink(0).Items(ui.Center).Gap(chromeGap).PadX(chromeStatusPad).
		Radius(a.theme.Metrics.RadiusItem()).
		Hover(ui.Look{}.Background(a.colors.Hover)).
		HitWith(ui.ID(), i18n.Shared(language, "desktop.remote.ports.statusLabel"), gfx.HitOptions{
			Role:   gfx.RoleButton,
			Cursor: gfx.PointerCursorHand,
			Value:  count,
		}).
		Tooltip(i18n.SharedFormat(language, "desktop.remote.ports.statusTooltip", map[string]string{"count": count}))
	button.Children(func() {
		ui.Icon(icons.ArrowLeftRight).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Accent)
		a.chromeStatusLabel(count)
	})
	if button.Clicked() {
		ui.After(func() {
			a.performed("remote.ports.status", surfaceButton)
			a.openToolWindow(itemPorts)
		})
	}
}
