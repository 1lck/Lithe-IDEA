package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The small page elements the Git pages share.

// gitIconButton declares an icon button of a tool window's toolbar and reports a click on it.
// on shows it pressed, for the buttons that toggle a view; a disabled one is dimmed and takes
// no click. label is its name for assistive technology and its hover hint.
func (a *App) gitIconButton(label string, icon gfx.Icon, on, disabled bool) bool {
	_, clicked := a.gitToolButton(label, icon, on, disabled)
	return clicked
}

// gitToolButton is gitIconButton that also returns the button, for a popover or a menu that
// hangs off it.
func (a *App) gitToolButton(label string, icon gfx.Icon, on, disabled bool) (ui.Box, bool) {
	return a.iconButtonWithTooltip(label, label, icon, on, disabled)
}

// iconButtonWithTooltip declares a square tool window icon button whose assistive name is
// label and whose hover hint is tooltip.
func (a *App) iconButtonWithTooltip(label, tooltip string, icon gfx.Icon, on, disabled bool) (ui.Box, bool) {
	side := a.chromeMetrics().headerButton
	button := ui.Button(label).Icon(icon).IconOnly().Ghost().Size(side, side).Disabled(disabled).Tooltip(tooltip)
	if on {
		button = button.Background(a.colors.Active)
	}
	return button, !disabled && button.Clicked()
}

// gitEmpty declares the message that stands for an empty pane.
func (a *App) gitEmpty(message string) {
	ui.Column().Fill().Center().PadX(shellContentPad).Children(func() {
		ui.Paragraph(message, 3).FillWidth().TextCenter().Color(a.colors.Subtle)
	})
}

// panelMessage declares a centered empty or progress message.
func (a *App) panelMessage(message string, color gfx.Color) {
	ui.Column().Fill().Center().PadX(shellContentPad).Children(func() {
		ui.Paragraph(message, 3).FillWidth().TextCenter().Color(color)
	})
}
