package workbench

import (
	"errors"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the Remote Development window of remote.go: the saved list on the left, and
// beside it the selected connection's overview or the form.

const (
	// remoteWindowWidth and remoteWindowHeight size the window: the list beside a form of two or
	// three fields a line.
	remoteWindowWidth  = 980
	remoteWindowHeight = 660
	// remoteListWidth is the width of the saved list.
	remoteListWidth = 264
	// remoteRowHeight is the height of a saved connection's row: its name over its address;
	// remoteHeadingHeight is the height of a group's heading.
	remoteRowHeight     = 44
	remoteHeadingHeight = 26
	// remotePortWidth is the width of the port beside the host.
	remotePortWidth = 210
	// remoteSwatchSize is the size of a color choice.
	remoteSwatchSize = 22
)

// remoteColorChoices are the form's color choices in their order: none, then Core's colors.
var remoteColorChoices = append([]core.RemoteConnectionColor{""}, core.RemoteConnectionColors...)

// remoteGroupHeading is the heading of group in the list, "" being the connections without one.
func remoteGroupHeading(language i18n.Language, group string) string {
	switch group {
	case "":
		return i18n.Shared(language, "desktop.remote.ungrouped")
	case remoteWSLHeading:
		return i18n.Shared(language, "desktop.remote.wsl.heading")
	case remoteContainerHeading:
		return i18n.Shared(language, "desktop.remote.container.heading")
	}
	return group
}

// remoteColor is the color a connection is marked with in the light or dark look, false for none.
// The pairs are the ones the repository marks use, readable on either background.
func remoteColor(dark bool, color core.RemoteConnectionColor) (gfx.Color, bool) {
	switch color {
	case core.RemoteConnectionRed:
		return pick(dark, 0xE06C75, 0xC2353F), true
	case core.RemoteConnectionOrange:
		return pick(dark, 0xE5A04B, 0xC06A12), true
	case core.RemoteConnectionYellow:
		return pick(dark, 0xE5C07B, 0xB08800), true
	case core.RemoteConnectionGreen:
		return pick(dark, 0x5FAD65, 0x369650), true
	case core.RemoteConnectionBlue:
		return pick(dark, 0x4DA3E8, 0x1F6FD1), true
	case core.RemoteConnectionPurple:
		return pick(dark, 0xB589EC, 0x834DF0), true
	}
	return gfx.Color{}, false
}

// remoteColorName names color, one of remoteColorChoices.
func remoteColorName(language i18n.Language, color core.RemoteConnectionColor) string {
	switch color {
	case core.RemoteConnectionRed:
		return i18n.Shared(language, "desktop.remote.color.red")
	case core.RemoteConnectionOrange:
		return i18n.Shared(language, "desktop.remote.color.orange")
	case core.RemoteConnectionYellow:
		return i18n.Shared(language, "desktop.remote.color.yellow")
	case core.RemoteConnectionGreen:
		return i18n.Shared(language, "desktop.remote.color.green")
	case core.RemoteConnectionBlue:
		return i18n.Shared(language, "desktop.remote.color.blue")
	case core.RemoteConnectionPurple:
		return i18n.Shared(language, "desktop.remote.color.purple")
	}
	return i18n.Shared(language, "desktop.remote.color.none")
}

// remoteAddress is a connection as OpenSSH would address it: [user@]host[:port].
func remoteAddress(connection core.SSHConnection) string {
	address := connection.Host
	if connection.User != "" {
		address = connection.User + "@" + address
	}
	if connection.Port != 0 {
		host := address
		if strings.Contains(connection.Host, ":") {
			// An IPv6 address keeps its brackets apart from the port.
			host = strings.TrimSuffix(address, connection.Host) + "[" + connection.Host + "]"
		}
		address = host + ":" + strconv.Itoa(int(connection.Port))
	}
	return address
}

// remoteFields declares the form: two or three fields a line, each under its label, with the
// advanced options folded below.
func (a *App) remoteFields() {
	r := &a.remote
	f := &r.form
	language := a.language()
	disabled := r.saving
	effective := a.remoteFormEffective()
	text := func(label, placeholder string, field *ui.Field) {
		ui.TextField(field, label, placeholder).FillWidth().MinWidth(0).Disabled(disabled)
	}
	line := func(key string, cells func()) {
		ui.Part(key)
		ui.Row().FillWidth().Gap(14).Items(ui.Start).Children(func() { cells() })
	}
	ui.Column().FillWidth().Gap(14).Children(func() {
		line("line-name", func() {
			label := i18n.Shared(language, "desktop.remote.name")
			ui.Part("name")
			a.remoteCell("name", label, "", 0, func() {
				text(label, i18n.Shared(language, "desktop.remote.namePlaceholder"), &f.name)
			})
			ui.Part("color")
			a.remoteCell("", i18n.Shared(language, "desktop.remote.color"), i18n.Shared(language, "desktop.remote.colorHelp"), -1, func() {
				a.remoteSwatches(language, disabled)
			})
		})
		line("line-host", func() {
			label := i18n.Shared(language, "desktop.remote.host")
			ui.Part("host")
			a.remoteCell("host", label, i18n.Shared(language, "desktop.remote.hostHelp"), 0, func() {
				text(label, i18n.Shared(language, "desktop.remote.hostPlaceholder"), &f.host)
			})
			label = i18n.Shared(language, "desktop.remote.port")
			ui.Part("port")
			a.remoteCell("port", label, "", remotePortWidth, func() {
				text(label, a.remoteAutoPlaceholder(language, effective.port, i18n.Shared(language, "desktop.remote.portPlaceholder")), &f.port)
			})
		})
		line("line-user", func() {
			label := i18n.Shared(language, "desktop.remote.user")
			ui.Part("user")
			a.remoteCell("user", label, "", 0, func() {
				text(label, a.remoteAutoPlaceholder(language, effective.user, i18n.Shared(language, "desktop.remote.userPlaceholder")), &f.user)
			})
			authLabel := i18n.Shared(language, "desktop.remote.authentication")
			ui.Part("authentication")
			a.remoteCell("authentication", authLabel, i18n.Shared(language, "desktop.remote.authenticationHelp"), 0, func() {
				ui.Select(&f.authentication, remoteAuthentications, func(way string) string {
					return remoteAuthenticationLabel(language, way)
				}).Label(authLabel).FillWidth().MinWidth(0).Disabled(disabled)
			})
			if f.authentication != core.RemoteAuthenticationPrivateKey {
				// The line keeps three columns, so that the fields line up with the key's.
				ui.Part("identityFile-space")
				ui.Row().Grow(1).Basis(0)
				return
			}
			label = i18n.Shared(language, "desktop.remote.identityFile")
			ui.Part("identityFile")
			a.remoteCell("identityFile", label, i18n.Shared(language, "desktop.remote.identityFileHelp"), 0, func() {
				box := ui.TextField(&f.identityFile, label, i18n.Shared(language, "desktop.remote.identityFilePlaceholder")).FillWidth().MinWidth(0).Disabled(disabled).
					Action(icons.FolderOpen, i18n.Shared(language, "desktop.remote.choose"))
				if box.ActionClicked() {
					ui.After(a.chooseRemoteIdentity)
				}
			})
		})
		line("line-group", func() { a.remoteGroupCells(language, disabled) })
		line("line-jump", func() {
			label := i18n.Shared(language, "desktop.remote.proxyJump")
			ui.Part("proxyJump")
			a.remoteCell("proxyJump", label, i18n.Shared(language, "desktop.remote.proxyJumpHelp"), 0, func() {
				a.remoteHops(language, disabled)
			})
		})
		// The advanced options fold under a line; folded, the header says what they are now, so
		// the form need not open to show them.
		timeout := a.remoteAutoPlaceholder(language, effective.timeout, i18n.Shared(language, "desktop.remote.timeoutPlaceholder"))
		keepAlive := a.remoteAutoPlaceholder(language, effective.keepAlive, i18n.Shared(language, "desktop.remote.keepAlivePlaceholder"))
		ui.Part("advanced-line")
		ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line)
		ui.Part("advanced")
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			icon := icons.ChevronRight
			if f.advanced.Open {
				icon = icons.ChevronDown
			}
			ui.Part("fold")
			if ui.Button(i18n.Shared(language, "desktop.remote.advanced")).Icon(icon).Ghost().Shrink(0).Clicked() {
				ui.After(func() { f.advanced.Open = !f.advanced.Open })
			}
			if !f.advanced.Open {
				ui.Text(i18n.SharedFormat(language, "desktop.remote.advancedSummary", map[string]string{
					"timeout":   remoteSecondsOr(language, f.timeout.Text(), timeout),
					"keepAlive": remoteSecondsOr(language, f.keepAlive.Text(), keepAlive),
				})).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MinWidth(0)
			}
		})
		if f.advanced.Open {
			ui.Part("advanced-fields")
			ui.Column().FillWidth().Gap(14).PadTop(4).Children(func() {
				ui.Part("line-timing")
				ui.Row().FillWidth().Gap(14).Items(ui.Start).Children(func() {
					label := i18n.Shared(language, "desktop.remote.timeout")
					ui.Part("connectTimeoutSeconds")
					a.remoteCell("connectTimeoutSeconds", label, "", 0, func() {
						text(label, timeout, &f.timeout)
					})
					label = i18n.Shared(language, "desktop.remote.keepAlive")
					ui.Part("keepAliveSeconds")
					a.remoteCell("keepAliveSeconds", label, i18n.Shared(language, "desktop.remote.keepAliveHelp"), 0, func() {
						text(label, keepAlive, &f.keepAlive)
					})
				})
			})
		}
	})
}

// remoteSecondsOr is a typed number of seconds as "N seconds", or fallback when the field is empty.
func remoteSecondsOr(language i18n.Language, typed, fallback string) string {
	if typed = strings.TrimSpace(typed); typed != "" {
		return i18n.SharedFormat(language, "desktop.remote.seconds", map[string]string{"count": typed})
	}
	return fallback
}

// remoteSwatches declares the color choices: none, then Core's colors, as one stop of Tab that
// the arrows move through.
func (a *App) remoteSwatches(language i18n.Language, disabled bool) {
	f := &a.remote.form
	ui.Row().MinHeight(a.theme.Metrics.ControlHeight).Gap(8).Items(ui.Center).FocusGroup(ui.FocusHorizontal).Children(func() {
		for index, choice := range remoteColorChoices {
			color, _ := remoteColor(a.colors.Dark, choice)
			chosen := f.color == choice
			name := remoteColorName(language, choice)
			ui.KeyInt(index)
			swatch := ui.ColorSwatch(color, chosen, name).Size(remoteSwatchSize, remoteSwatchSize).TabStop(chosen).
				Disabled(disabled).Tooltip(name)
			if swatch.Clicked() {
				ui.After(func() { f.color = choice })
			}
		}
	})
}

// remoteGroupCells declares the group choice: none, the list's groups and a new one, whose name is
// typed in the field beside it.
func (a *App) remoteGroupCells(language i18n.Language, disabled bool) {
	r := &a.remote
	f := &r.form
	label := i18n.Shared(language, "desktop.remote.group")
	choices := make([]string, 0, len(r.groups)+2)
	choices = append(append(append(choices, ""), r.groups...), remoteNewGroup)
	typing := f.group == remoteNewGroup
	refused := "group"
	if typing {
		refused = ""
	}
	ui.Part("group")
	a.remoteCell(refused, label, i18n.Shared(language, "desktop.remote.groupHelp"), 0, func() {
		ui.Select(&f.group, choices, func(group string) string {
			switch group {
			case "":
				return i18n.Shared(language, "desktop.remote.group.none")
			case remoteNewGroup:
				return i18n.Shared(language, "desktop.remote.group.new")
			}
			return group
		}).Label(label).FillWidth().MinWidth(0).Disabled(disabled)
	})
	if !typing {
		ui.Part("newGroup-space")
		ui.Row().Grow(1).Basis(0)
		return
	}
	name := i18n.Shared(language, "desktop.remote.groupPlaceholder")
	ui.Part("newGroup")
	a.remoteCell("group", name, "", 0, func() {
		ui.TextField(&f.newGroup, name, name).FillWidth().MinWidth(0).Disabled(disabled).AutoFocus()
	})
}

// remoteAuthenticationLabel names way, one of remoteAuthentications.
func remoteAuthenticationLabel(language i18n.Language, way string) string {
	switch way {
	case core.RemoteAuthenticationAgent:
		return i18n.Shared(language, "desktop.remote.auth.agent")
	case core.RemoteAuthenticationPrivateKey:
		return i18n.Shared(language, "desktop.remote.auth.privateKey")
	case core.RemoteAuthenticationPassword:
		return i18n.Shared(language, "desktop.remote.auth.password")
	}
	return i18n.Shared(language, "desktop.remote.auth.auto")
}

// remoteCell declares one field of the form: its label and ⓘ over its control, and under it the
// reason Core refused field ("" for a control Core never refuses). width is the cell's width: 0
// shares the line's width with the other cells, -1 takes what the control needs.
func (a *App) remoteCell(field, label, help string, width float32, control func()) {
	r := &a.remote
	cell := ui.Column().Gap(6).MinWidth(0)
	switch {
	case width > 0:
		cell.Width(width).Shrink(0)
	case width == 0:
		cell.Grow(1).Basis(0)
	default:
		cell.Shrink(0)
	}
	cell.Children(func() {
		ui.Part("label")
		ui.Row().FillWidth().Height(18).Items(ui.Center).Gap(4).Children(func() {
			ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Ellipsis().Shrink(1).MinWidth(0)
			if help != "" {
				a.remoteHelp(help)
			}
		})
		control()
		if field != "" && r.fieldErr.field == field {
			ui.Paragraph(remoteRefusalText(a.language(), r.fieldErr), 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
		}
	})
}

// remoteHelp declares an ⓘ whose tip is help.
func (a *App) remoteHelp(help string) {
	ui.Part("help")
	ui.Button(i18n.Shared(a.language(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().
		Size(18, 18).Shrink(0).Tooltip(help).TooltipOn(ui.TooltipRight)
}

// remoteNotice declares a line with an icon in color.
func (a *App) remoteNotice(icon gfx.Icon, color gfx.Color, text string) {
	ui.Row().FillWidth().Gap(8).Items(ui.Start).Children(func() {
		ui.Icon(icon).Size(16, 16).Shrink(0).Color(color)
		ui.Paragraph(text, 6).Color(color).Grow(1).MinWidth(0)
	})
}

// remoteFailureText says why outcome did not connect, and is "" when it connected. The Remote
// Development window shows it under the host, and the status bar's menu for the last attempt to
// connect a workspace again.
func remoteFailureText(language i18n.Language, outcome *remoteProbeOutcome) string {
	if err := outcome.err; err != nil {
		if own := remoteConnectFailureText(language, err); own != "" {
			return own
		}
		var coreErr *core.Error
		if errors.As(err, &coreErr) && coreErr.Code == core.CodeRuntimeMissing {
			// What is missing is a program of this computer: the engine's CLI only for a container
			// of this computer, and wsl.exe or OpenSSH for one on a host.
			switch {
			case outcome.engine != "" && !outcome.hosted:
				return i18n.SharedFormat(language, "desktop.remote.container.missing", map[string]string{"engine": remoteContainerEngineName(language, outcome.engine)})
			case outcome.wsl:
				return i18n.Shared(language, "desktop.remote.wsl.missing")
			}
			return i18n.Shared(language, "desktop.remote.probe.noSSH")
		}
		return i18n.SharedFormat(language, "desktop.remote.probe.error", map[string]string{"reason": remoteLogError(err).Error()})
	}
	result := outcome.result
	switch result.Status {
	case core.RemoteProbeConnected:
		return ""
	case core.RemoteProbeUnsupportedPlatform:
		var system, machine string
		if host := result.Host; host != nil {
			system, machine = host.System, host.Machine
		}
		return i18n.SharedFormat(language, "desktop.remote.probe.unsupported", map[string]string{"system": system, "machine": machine})
	case core.RemoteProbeAuthenticationFailed:
		return i18n.Shared(language, "desktop.remote.probe.authenticationFailed")
	case core.RemoteProbeHostKeyRejected:
		return i18n.Shared(language, "desktop.remote.probe.hostKeyRejected")
	case core.RemoteProbeUnreachable:
		switch {
		case outcome.hosted:
			// Core answers the same for a host it cannot reach and a container that is gone there;
			// the diagnostics under the text say which.
			return i18n.SharedFormat(language, "desktop.remote.container.hostUnreachable", map[string]string{"engine": remoteContainerEngineName(language, outcome.engine)})
		case outcome.engine != "":
			return i18n.Shared(language, "desktop.remote.container.unreachable")
		case outcome.wsl:
			return i18n.Shared(language, "desktop.remote.wsl.unreachable")
		}
		return i18n.Shared(language, "desktop.remote.probe.unreachable")
	}
	return i18n.Shared(language, "desktop.remote.probe.failed")
}
