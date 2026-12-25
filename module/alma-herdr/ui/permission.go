package ui

import (
	"context"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// The permission tier of a conversation: how much its CLI may do without asking.
// It shows on the row in the list and in the composer, and is switched in both.

func permIcon(mode string) gfx.Icon {
	switch mode {
	case core.PermissionBypass:
		return iconShieldOff
	case core.PermissionAuto:
		return iconShieldHalf
	case core.PermissionAsk:
		return iconShieldCheck
	case "":
		return iconShield
	}
	return iconShieldAlert
}

// permInk is slate blue for auto and warm amber for bypass, the two that should
// be noticed; asking every time is grey, and nearly nothing when quiet.
func permInk(p theme.Palette, mode string, quiet bool) gfx.Color {
	switch mode {
	case core.PermissionBypass:
		if p.Dark {
			return gfx.RGBA(212, 152, 68, 0.88)
		}
		return gfx.RGBA(174, 108, 24, 0.90)
	case core.PermissionAuto:
		if p.Dark {
			return gfx.RGBA(116, 174, 224, 0.88)
		}
		return gfx.RGBA(56, 114, 172, 0.90)
	}
	if quiet {
		return p.MutedForeground.WithAlpha(0.42)
	}
	return p.MutedForeground
}

// permLabel names mode. A mode that is none of the tiers, such as "plan", keeps
// its own name; one the CLI has not told is not known.
func permLabel(mode string) string {
	switch mode {
	case core.PermissionAsk:
		return i18n.T("herdr.permission.ask", "Ask every time")
	case "":
		return i18n.T("herdr.permission.title", "Permission mode")
	case "plan":
		return i18n.T("herdr.info.mode.plan", "Plan")
	case core.PermissionBypass:
		return i18n.T("herdr.permission.bypass", "Full access")
	case core.PermissionAuto:
		return i18n.T("herdr.permission.auto", "Auto mode")
	}
	return upperFirst(mode)
}

func permShortLabel(mode string) string {
	if mode == core.PermissionAsk {
		return i18n.T("herdr.permission.askShort", "Ask")
	}
	return permLabel(mode)
}

func permDetail(agent core.AgentKind, mode string) string {
	switch {
	case mode == core.PermissionBypass:
		return i18n.T("herdr.permission.bypassDetail", "Skip all permission prompts")
	case mode == core.PermissionAuto && agent == core.AgentClaude:
		return i18n.T("herdr.permission.autoDetail", "Claude decides when to ask")
	case mode == core.PermissionAuto:
		return i18n.T("lithe.permission.autoDetail", "Ask only for what leaves the project")
	}
	return i18n.T("herdr.permission.askDetail", "Confirm before risky actions")
}

func permTip(mode string) string {
	switch mode {
	case core.PermissionBypass:
		return i18n.T("herdr.permission.bypassTip", "Full access (skip prompts) · Click to switch")
	case core.PermissionAuto:
		return i18n.T("herdr.permission.autoTip", "Auto mode · Click to switch")
	case core.PermissionAsk:
		return i18n.T("herdr.permission.askTip", "Ask every time · Click to switch")
	case "":
		return permLabel(mode)
	}
	return i18n.T("herdr.info.modeTitle", "Permission mode: {{mode}}", "mode", permLabel(mode))
}

// canSwitchPermission reports whether the CLI of sess can be put in another tier
// from here: not one that another program runs.
func canSwitchPermission(sess core.Session) bool {
	return sess.Agent.SupportsPermissionMode() && !sess.External
}

// permissionPopover is the panel both places open on side of their button.
func (a *App) permissionPopover(p theme.Palette, anchor ui.Box, open *bool, side style.PopoverSide, sess core.Session) {
	ui.Popover(anchor, open, ui.PopoverSpec{Side: side, Align: ui.Start, Offset: 6, Width: 228, Padding: 4, Radius: theme.RadiusPopup}, func() {
		busy := sess.Connecting || sess.Attached && (sess.Status == core.StatusWorking || sess.Status == core.StatusBlocked)
		mode := sess.EffectivePermissionMode()
		ui.Column().FillWidth().Gap(1).Children(func() {
			renderMenuHeading(p, i18n.T("herdr.permission.title", "Permission mode"))
			for _, m := range sess.Agent.PermissionModes() {
				if a.renderPermissionOption(p, sess.Agent, m, m == mode, busy) {
					*open = false
					if m != mode {
						a.setPermission(sess.ID, m)
					}
				}
			}
			ui.Container().FillWidth().Height(1).MarginSides(3.25, 4, 3.25, 4).Background(p.Border)
			name := sess.Agent.DisplayName()
			note := i18n.T("herdr.permission.restartNote", "Switching restarts {{name}} and keeps this session.", "name", name)
			switch {
			case busy:
				note = i18n.T("lithe.permission.busyNote", "{{name}} is at work. Switch once it is done.", "name", name)
			case !sess.Attached:
				note = i18n.T("lithe.permission.nextNote", "Applies when you send the next message.")
			}
			ui.Wrap(note).FontSize(11).LineHeight(14.5).Color(p.MutedForeground).PadSides(2, 7.5, 4, 7.5)
		})
	})
}

func (a *App) renderPermissionOption(p theme.Palette, agent core.AgentKind, mode string, on, busy bool) bool {
	ui.Key("perm-" + mode)
	return ui.ButtonBase(permLabel(mode)).Column().FillWidth().Items(ui.Start).Gap(1.5).PadSides(5, 7.5, 5, 7.5).Radius(theme.RadiusRow).
		Disabled(busy).Hover(ui.Look{}.Background(p.Hover)).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Icon(permIcon(mode)).Size(12, 12).Color(permInk(p, mode, false)).Shrink(0)
			ui.Text(permLabel(mode)).FontSize(12.5).LineHeight(16).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().Grow(1).MinWidth(0)
			if on {
				ui.Icon(iconCheck).Size(13, 13).Color(p.Foreground).Shrink(0)
			}
		})
		ui.Wrap(permDetail(agent, mode)).FontSize(11).LineHeight(14.5).Color(p.MutedForeground).PadLeft(18)
	}).Clicked()
}

func (a *App) setPermission(sessionID, mode string) {
	a.background(func(ctx context.Context) error { return a.backend.SetPermissionMode(ctx, sessionID, mode) },
		func(err error) { a.report(err) })
}

func renderMenuHeading(p theme.Palette, title string) {
	ui.Text(title).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).PadSides(3.25, 7.5, 3.25, 7.5)
}
