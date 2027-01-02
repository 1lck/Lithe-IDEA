package workbench

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the window's chrome as components of the workbench page: the title bar
// with the project and branch buttons, the two stripes of tool buttons and the status bar,
// with the menus that hang off them. The buttons the user can arrange are Hit rows that are
// drag sources (dnd.go); the rectangle each was laid out at is kept by a draw hook for the
// drag to aim at.

// chromeBox gives the container of the rearrangeable button of catalog item i its look and
// its drag source, and returns it for its content to be declared in. A container is used
// instead of a Button because these buttons carry icons, take their colors from the palette
// and report their state to assistive technology. value is the reading of a status item,
// empty for the other buttons. A button that is only an icon (iconOnly) shows its name in a
// tooltip, since nothing else on it says what it is, and so does the frame rate, which shows a
// bare number.
func (a *App) chromeBox(row ui.Box, id gfx.ID, i int, open bool, value string, iconOnly bool) ui.Box {
	it := a.chrome.catalog[i]
	label := a.chrome.buttonLabel(i, a.text)
	if it.id == itemChanges {
		// The label of the changes item is a fixed "No changes"; the reading says how many.
		label = value
	}
	tooltip := ""
	switch {
	case iconOnly:
		tooltip = a.chromeTooltip(i, label)
		if it.id == itemTitleRun || it.id == itemTitleDebug {
			tooltip = a.titleLaunchHint(it.id, tooltip)
		}
	case it.id == itemFPS:
		tooltip = a.text.Status.FPSTooltip
	}
	options := gfx.HitOptions{Role: gfx.RoleButton, Hint: a.text.Tools.DragHint, Selected: open, Value: value}
	if it.id == itemToolWindows {
		// The "…" button opens the list of the hidden buttons beside it.
		options.Expandable, options.Expanded = true, a.hiddenListOpen
	}
	if tooltip != "" {
		// Viva hands a tooltip to assistive technology as the hint, so the drag hint, which
		// that would replace, is announced as the description instead.
		options.Hint, options.Description = "", a.text.Tools.DragHint
	}
	if it.zone.surface() != surfaceStatus {
		// The status items only show a reading, so they do not offer a click.
		options.Cursor = gfx.PointerCursorHand
	}
	row = row.Radius(a.theme.Metrics.RadiusItem()).
		HitWith(id, label, options).
		Pressed(ui.Look{}.Background(a.colors.Active))
	if tooltip != "" {
		row = row.Tooltip(tooltip)
	}
	if open {
		// The open look is the one of the buttons around it: a title bar button that sits on a
		// stripe opens like the stripe's buttons.
		fill := a.colors.Active
		if a.chrome.zoneOf(i).surface() == surfaceStripes {
			fill = a.theme.Primary
		}
		row = row.Background(fill)
	} else {
		row = row.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	a.chrome.ids[i] = id
	if a.dnd.tool.Dragging() && a.dnd.tool.Source() == id {
		row = row.Opacity(chromeDragDim)
	}
	return a.chrome.place(i, row.DragSource(&a.dnd.tool))
}

// actionTooltip is the tooltip of an icon button named label: the name, followed by the keys
// of shortcutID when it is set and bound in the user's keymap.
func (a *App) actionTooltip(label, shortcutID string) string {
	if shortcutID == "" {
		return label
	}
	hint := a.shortcutHint(shortcutID)
	if hint.keys == "" {
		return label
	}
	if hint.label != label || hint.tooltip == "" {
		hint.label = label
		hint.tooltip = i18n.SharedFormat(a.language(), "desktop.tools.withShortcut", map[string]string{"name": label, "keys": hint.keys})
	}
	return hint.tooltip
}

// chromeTooltip is the tooltip of the icon button of catalog item i named label: the name,
// followed by the keys of the item's shortcut when it has one and they are bound.
func (a *App) chromeTooltip(i int, label string) string {
	return a.actionTooltip(label, a.chrome.catalog[i].shortcut)
}

// glyphLayout is how a row of chrome icon buttons lays out each button: the side of the
// square, the side of its icon and the side of the button its tooltip opens on.
type glyphLayout struct {
	side, icon float32
	tooltip    ui.TooltipSide
}

// titleGlyph lays out a title bar button. Its tooltip opens below it, into the window.
func (m chromeMetrics) titleGlyph() glyphLayout {
	return glyphLayout{side: m.titleButton, icon: chromeIconSize, tooltip: ui.TooltipBottom}
}

// stripeGlyph lays out a button of the left or the right tool stripe. Its tooltip opens on
// the stripe's inner side, over the workbench rather than off the window's edge.
func (m chromeMetrics) stripeGlyph(left bool) glyphLayout {
	tooltip := ui.TooltipLeft
	if left {
		tooltip = ui.TooltipRight
	}
	return glyphLayout{side: m.stripeButton, icon: m.stripeIcon, tooltip: tooltip}
}

// chromeGlyph declares a square button that shows the icon of catalog item i, laid out by
// layout, and reports a click on it. The icon is rest while the pointer is away and hover
// while it is over the button; the item's name shows in a tooltip.
func (a *App) chromeGlyph(i int, layout glyphLayout, rest, hover gfx.Color, open bool) (ui.Box, bool) {
	ui.KeyInt(i)
	box := a.chromeBox(ui.Row().Size(layout.side, layout.side).Shrink(0).Center(), ui.ID(), i, open, "", true).
		TooltipOn(layout.tooltip)
	box.Children(func() {
		icon := *a.chromeItemIcon(i)
		if a.chrome.catalog[i].id == itemTitleRun && a.titleReruns() {
			icon = icons.RotateCcw
		}
		ui.Icon(icon).Size(layout.icon, layout.icon).Color(rest).
			StateFrom(box).Hover(ui.Look{}.Color(hover))
		item := a.chrome.catalog[i]
		if item.tool != nil && a.project != nil && a.project.toolBadges[item.tool] != nil {
			ui.Row().Absolute().Top(4).Right(4).Size(6, 6).Shrink(0).Radius(3).Background(a.colors.Accent)
		}
	})
	return box, box.Clicked()
}

// titleBar is the strip across the top of the workbench: the project, the branch and, at the
// trailing end, the buttons the user can arrange. The whole bar moves the window; the
// controls in it take their own presses.
func (a *App) titleBar() {
	m := a.chromeMetrics()
	// The system's window buttons sit at one end of the strip, so the content keeps clear of
	// them. The window answers for itself: zero in full screen, where macOS hides the
	// traffic lights, and under a system titlebar.
	leading, trailing := ui.TitlebarInsets()
	clicked := -1
	ui.Row().FillWidth().Height(m.titleHeight).Shrink(0).Background(a.chromeFill()).
		Items(ui.Center).Gap(m.gap).PadSides(0, trailing+m.edge, 0, leading+m.edge).
		MovesWindow().Children(func() {
		a.compactMenuButton()
		if !a.title.menuOpen {
			// The open menu takes the place of the project and branch controls, the way the old
			// Windows menu bar turned into the open menu's title.
			a.remoteStatus()
			a.chromeProject()
			a.chromeBranch()
		}
		ui.Spacer()
		zone := ui.Row().Shrink(0).Items(ui.Center).Gap(m.gap).Children(func() {
			for _, i := range a.chrome.items[zoneTitle] {
				if a.chromeTitleButton(i) {
					clicked = i
				}
				if a.chrome.catalog[i].id == itemTitleDebug || (a.chrome.catalog[i].id == itemTitleRun && a.chrome.zoneOf(catalogIndex[itemTitleDebug]) != zoneTitle) {
					a.titleStopButton()
				}
			}
		})
		a.chrome.placeZone(zoneTitle, zone)
		// The update arrow is not one of the arranged buttons: it shows only while a version
		// waits, at the very end, where Motty has it.
		a.updateArrow()
		// The line is out of the flow so that the buttons are centered in the whole bar.
		ui.Row().Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(a.colors.Line)
	})
	if clicked >= 0 {
		ui.After(func() { a.activate(clicked) })
	}
}

// chromeHover gives a control the backgrounds the chrome's buttons take while the pointer
// is over them and while they are pressed.
func (a *App) chromeHover(box ui.Box) ui.Box {
	return box.Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
}

// chromeProject declares the project's badge and name with the chevron that opens its menu,
// and the menu while it is open.
func (a *App) chromeProject() {
	m := a.chromeMetrics()
	open := a.title.projectOpen
	row := a.welcome.row(a.project.root, len(a.recent))
	ui.Part("project")
	button := ui.Row().Height(m.titleButton).Shrink(0).Items(ui.Center).Gap(m.titleGap).PadX(m.edge).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), a.text.Title.ProjectMenu, gfx.HitOptions{
			Role:        gfx.RoleButton,
			Cursor:      gfx.PointerCursorHand,
			Value:       a.project.name,
			Description: row.path,
			Expandable:  true,
			Expanded:    open,
		}).
		Pressed(ui.Look{}.Background(a.colors.Active))
	if open {
		button = button.Background(a.colors.Active)
	} else {
		button = button.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	button.Children(func() {
		projectAvatar(row.identity, chromeAvatarTitle)
		ui.Text(a.project.name).Bold().Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis().MaxWidth(chromeProjectMax)
		ui.Icon(icons.ChevronDown).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Subtle)
	})
	clicked := button.Clicked()
	if a.title.projectOpen {
		a.projectMenu(button)
	}
	if clicked && !open {
		ui.After(a.openProjectMenu)
	}
}

// chromeTitleButton declares the title bar button of catalog item i and reports a click on
// it. The settings button's menu hangs off it. The buttons that may also sit on the stripes
// get a context menu that moves them there (titleButtonMenu).
func (a *App) chromeTitleButton(i int) bool {
	m := a.chromeMetrics()
	switch a.chrome.catalog[i].id {
	case itemRunConfig:
		ui.KeyInt(i)
		wasOpen := a.title.runConfigOpen
		box := a.chromeBox(ui.Row().Height(m.titleButton).Shrink(0).Items(ui.Center).Gap(m.gap).PadX(m.edge), ui.ID(), i, wasOpen, "", false)
		box.Children(func() {
			icon := *a.chrome.catalog[i].icon
			if a.project != nil && a.project.runConfigs.temporary != nil {
				icon = icons.Play
			} else if config := a.project.titleConfiguration(); config != nil {
				icon = a.configurationIcon(a.project, config)
			}
			ui.Icon(icon).Size(chromeIconSize, chromeIconSize).Color(a.colors.Subtle)
			ui.Text(a.titleRunLabel()).Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis().MaxWidth(chromeProjectMax)
			ui.Icon(icons.ChevronDown).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Subtle)
		})
		clicked := box.Clicked()
		if wasOpen {
			a.titleRunConfigMenu(box)
		}
		if clicked && !wasOpen {
			ui.After(a.openRunConfigMenu)
		}
		return false
	case itemTitleRun, itemTitleDebug:
		// Both launch actions share a color beside the configuration selector. Each
		// greys while the chosen configuration cannot run here, such as a batch script off
		// Windows; a press still says why.
		color := a.colors.Success
		if configuration := a.project.titleConfiguration(); configuration != nil && configuration.Unavailable() {
			color = a.colors.Subtle
		}
		box, clicked := a.chromeGlyph(i, m.titleGlyph(), color, color, false)
		if a.chrome.catalog[i].id == itemTitleDebug {
			a.titleButtonMenu(i, box)
		}
		return clicked
	case itemTitleSettings:
		box, clicked := a.chromeGlyph(i, m.titleGlyph(), a.colors.Text, a.colors.Text, a.title.gearOpen)
		wasOpen := a.title.gearOpen
		if wasOpen {
			a.gearMenu(box, false)
		}
		if clicked && !wasOpen {
			a.openGear()
		}
		a.titleButtonMenu(i, box)
		return false
	}
	box, clicked := a.chromeGlyph(i, m.titleGlyph(), a.colors.Text, a.colors.Text, false)
	a.titleButtonMenu(i, box)
	return clicked
}

// openGear opens the settings button's menu and closes the other title bar menus, which
// would stay open under it otherwise.
func (a *App) openGear() {
	a.closeRemoteHostMenu()
	a.title.gearOpen = true
	a.title.projectOpen, a.title.runConfigOpen = false, false
	ui.After(a.closeBranches)
}

// titleButtonMenu gives box, the title bar button of catalog item i, a context menu that
// moves it to the end of a stripe zone when the item may also sit on the stripes: the
// keyboard and pointer alternative to dragging it there, as the stripe buttons have.
func (a *App) titleButtonMenu(i int, box ui.Box) {
	if !a.chrome.catalog[i].stripes || !a.toolStripesShown() {
		return
	}
	ui.ContextMenu(box, func(menu *ui.MenuItems) {
		a.stripeMoveMenu(menu, i, zoneTitle)
	})
}

// stripe is the column of tool buttons at one side of the workbench. Each stripe stacks its
// top group first, leaves flexible space, then packs the split group directly above the
// bottom group at the stripe's end. The split group opens in the lower half of the side
// column; the bottom group opens in a half of the bottom area. All three zones are declared
// even when empty, because an empty zone is still a place a button can be dropped.
//
// While a tool button is dragged, every zone gets at least the height of a button, so an
// empty zone remains visible and can be hit. No separator is needed between the top and
// split groups: the flexible space makes their placement clear.
//
// While the user has hidden a button, one of the zones has the "…" button that lists the
// hidden ones (hiddenToolWindowsButton); it starts after the left stripe's top group and moves
// like the other buttons.
func (a *App) stripe(left bool) {
	m := a.chromeMetrics()
	top, split, end := zoneLeftTop, zoneLeftBottom, zoneBottomLeft
	if !left {
		top, split, end = zoneRightTop, zoneRightBottom, zoneBottomRight
	}
	dragging := a.draggingToolButton()
	if len(a.chrome.hidden) == 0 {
		// The last hidden button came back, and the list went with the "…" button.
		a.hiddenListOpen = false
	}
	// As in the title bar, a click is acted on once the stripe is declared.
	clicked := -1
	ui.Column().Width(m.stripeWidth).FillHeight().Shrink(0).Background(a.chromeFill()).Pad(m.stripeInset).Children(func() {
		if i := a.stripeZone(top, left, dragging); i >= 0 {
			clicked = i
		}
		ui.Spacer()
		if i := a.stripeZone(split, left, dragging); i >= 0 {
			clicked = i
		}
		if i := a.stripeZone(end, left, dragging); i >= 0 {
			clicked = i
		}
		// The line on the editor's side is out of the flow, so the buttons sit in the middle
		// of the stripe.
		line := ui.Row().Absolute().Top(0).Bottom(0).Width(1).Background(a.colors.Line)
		if left {
			line.Right(0)
		} else {
			line.Left(0)
		}
	})
	if clicked >= 0 {
		ui.After(func() { a.activate(clicked) })
	}
}

// stripeZone declares one zone of the left stripe (left) or the right one and returns the
// catalog index of the button clicked in it, or -1. Each zone is as high as its buttons; the
// spacer in stripe pushes the
// split and bottom groups to the stripe's end. While a tool button is dragged, every zone is
// at least one button high, which makes an empty zone a place the button can be dropped.
func (a *App) stripeZone(z zone, left, dragging bool) int {
	m := a.chromeMetrics()
	clicked := -1
	layout := m.stripeGlyph(left)
	column := ui.Column().Gap(m.stripeGap)
	if dragging {
		column = column.MinHeight(m.stripeButton)
	}
	column = column.Children(func() {
		for _, i := range a.chrome.items[z] {
			if a.chrome.catalog[i].id == itemToolWindows {
				box := a.hiddenToolWindowsButton(i, z, layout)
				ui.ContextMenu(box, a.stripeButtonMenu(i, z))
				continue
			}
			// The background button opens a popover, not a tool window, and the settings
			// button, when the user moved it onto a stripe, its menu.
			background := a.chrome.catalog[i].id == itemBackground
			settings := a.chrome.catalog[i].id == itemTitleSettings
			open := a.chrome.isOpen(i)
			switch {
			case background:
				open = a.backdropOpen
			case settings:
				open = a.title.gearOpen
			}
			rest := a.colors.Subtle
			if open {
				rest = a.theme.PrimaryForeground
			}
			hover := a.colors.Text
			if open {
				hover = a.theme.PrimaryForeground
			}
			box, hit := a.chromeGlyph(i, layout, rest, hover, open)
			switch {
			case background:
				// As the title bar's gear: the press on the button that dismisses the open
				// popover must not open it again.
				if open {
					a.backgroundPopover(box)
				}
				if hit && !open {
					a.performed("workspace.background.open", surfaceButton)
					a.backdropOpen = true
				}
			case settings:
				// The menu opens beside the button, over the workbench, rather than under it.
				if open {
					a.gearMenu(box, true)
				}
				if hit && !open {
					a.openGear()
				}
			case hit:
				clicked = i
			}
			ui.ContextMenu(box, a.stripeButtonMenu(i, z))
		}
	})
	a.chrome.placeZone(z, column)
	return clicked
}

// hiddenToolWindowsButton declares the "…" button, catalog item i shown in zone z and laid out
// by layout, and, while it is open, the list of the stripe buttons the user hid beside it.
// The button is shown only while a button is hidden (chromeState.apply), so a hidden button
// can always be found again. While the tool window of a hidden button is open, the button takes
// the open look of a stripe button, because that window has no button of its own to show it.
// It names itself in a tip, except while its list is open beside it on the same side. It
// returns the button, for its context menu.
func (a *App) hiddenToolWindowsButton(i int, z zone, layout glyphLayout) ui.Box {
	ui.KeyInt(i)
	listOpen := a.hiddenListOpen
	shown := a.chrome.hiddenOpen()
	button := a.chromeBox(ui.Row().Size(layout.side, layout.side).Shrink(0).Center(), ui.ID(), i, shown, "", !listOpen).
		TooltipOn(layout.tooltip)
	rest, hover := a.colors.Subtle, a.colors.Text
	switch {
	case shown:
		rest, hover = a.theme.PrimaryForeground, a.theme.PrimaryForeground
	case listOpen:
		button = button.Background(a.colors.Active).Hover(ui.Look{}.Background(a.colors.Active))
	}
	button.Children(func() {
		icon := *a.chromeItemIcon(i)
		if a.chrome.catalog[i].id == itemTitleRun && a.titleReruns() {
			icon = icons.RotateCcw
		}
		ui.Icon(icon).Size(layout.icon, layout.icon).Color(rest).
			StateFrom(button).Hover(ui.Look{}.Color(hover))
	})
	clicked := button.Clicked()
	if listOpen {
		a.hiddenToolWindowList(button, z)
	}
	// As the background button: the press on the button that dismisses the open list must not
	// open it again.
	if clicked && !listOpen {
		a.hiddenListOpen = true
	}
	return button
}

// hiddenToolWindowList declares the list of the hidden stripe buttons beside anchor, the "…"
// button in zone z, in layout order. The list opens on the stripe's inner side, over the
// workbench; it hangs down from a button in a top group and rises from one in the groups at the
// stripe's end, so it stays clear of the window's edge. A click on a row puts the button back
// where it was and opens what it opens, as a click on the button would; Unhide in the row's
// context menu only puts the button back and leaves the list open on the others.
func (a *App) hiddenToolWindowList(anchor ui.Box, z zone) {
	language := a.language()
	unhide := i18n.Shared(language, "mac.workbench.unhide")
	shown, restored := -1, -1
	open := true
	spec := ui.PopoverSpec{Side: components.PopoverRight, Align: ui.Start, Offset: chromeMenuOffset, Width: hiddenListWidth, ConsumeOutsidePress: true}
	if side, _ := stripeForZone(z); side == stripeRight {
		spec.Side = components.PopoverLeft
	}
	if z != zoneLeftTop && z != zoneRightTop {
		spec.Align = ui.End
	}
	ui.Popover(anchor, &open, spec, func() {
		ui.Column().FillWidth().Gap(chromeMenuItems).Children(func() {
			for _, i := range a.chrome.hidden {
				ui.KeyInt(i)
				row, clicked := a.hiddenToolWindowRow(i)
				if clicked {
					shown = i
				}
				ui.ContextMenu(row, func(menu *ui.MenuItems) {
					if menu.Item(unhide).Clicked() {
						restored = i
					}
				})
			}
		})
	})
	switch {
	case shown >= 0:
		a.hiddenListOpen = false
		ui.After(func() {
			a.performed("workbench.toolWindow.showHidden", surfaceMenu)
			a.showEntry(shown, true)
		})
	case restored >= 0:
		ui.After(func() {
			a.performed("workbench.toolWindow.unhide", surfaceMenu)
			a.showEntry(restored, false)
		})
	case !open:
		a.hiddenListOpen = false
	}
}

// hiddenToolWindowRow declares the row of the hidden stripe button of catalog item i: its
// icon, its name and the shortcut that shows its tool window. The row of an open tool window
// is marked as selected. It returns the row, for its context menu, and whether it was clicked.
func (a *App) hiddenToolWindowRow(i int) (ui.Box, bool) {
	it := a.chrome.catalog[i]
	label := it.label(a.text)
	open := a.chrome.isOpen(i)
	row := ui.Row().FillWidth().Height(chromeMenuRow).Shrink(0).Items(ui.Center).Gap(chromeMenuGap).PadX(chromeEdge).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleMenuItem, Cursor: gfx.PointerCursorHand, Selected: open})
	if open {
		row = row.Background(a.colors.Selection)
	} else {
		row = a.chromeHover(row)
	}
	row.Children(func() {
		if icon := a.chromeItemIcon(i); icon != nil {
			ui.Icon(*icon).Size(chromeIconSize, chromeIconSize).Shrink(0).Color(a.colors.Subtle)
		}
		ui.Text(label).Grow(1).Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis()
		if it.panel {
			if keys := a.shortcutHint(toolCommandPrefix + it.id).keys; keys != "" {
				ui.Text(keys).Shrink(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).LineHeight(chromeLineHeight)
			}
		}
	})
	return row, row.Clicked()
}

// statusBar is the strip across the bottom of the workbench: remote ports and the navigation
// path of the item the user is on at the leading end
// (status_path_view.go), and at the trailing end the readouts the user can arrange. Text it
// cuts short shows in full above the bar, the only room along the window's bottom edge.
func (a *App) statusBar() {
	clicked := -1
	ui.Row().FillWidth().Height(statusBarHeight).Shrink(0).Background(a.chromeFill()).
		Items(ui.Center).PadX(chromeEdge).EllipsisTooltipOn(ui.TooltipTop).Children(func() {
		a.remotePortsStatusItem()
		a.statusPathView()
		a.backgroundTasksStatus()
		a.pluginWorkflowStatus()
		a.markdownStatusBarItem()
		zone := ui.Row().Items(ui.Center).Gap(chromeStatusGap).Children(func() {
			for _, i := range a.chrome.items[zoneStatus] {
				if !a.vimStatusShown(i) {
					continue
				}
				if a.chromeStatusItem(i) {
					clicked = i
				}
			}
		})
		a.chrome.placeZone(zoneStatus, zone)
		a.notificationBell()
		ui.Row().Absolute().Left(0).Right(0).Top(0).Height(1).Background(a.colors.Line)
	})
	if clicked >= 0 {
		ui.After(func() { a.activate(clicked) })
	}
}

// chromeStatusItem declares the status bar item of catalog item i and reports a click on it.
func (a *App) chromeStatusItem(i int) bool {
	text := a.chromeStatusText(i)
	ui.KeyInt(i)
	box := a.chromeBox(ui.Row().Height(chromeStatusItem).Shrink(0).Items(ui.Center).Gap(chromeGap).PadX(chromeStatusPad), ui.ID(), i, false, text, false)
	box.Children(func() {
		switch a.chrome.catalog[i].id {
		case itemLock:
			icon := *a.chrome.catalog[i].icon
			if doc := a.selectedEditorDocument(); doc != nil && doc.view.ReadOnly() {
				icon = icons.Lock
			}
			ui.Icon(icon).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Subtle)
		case itemHealth:
			ui.Icon(*a.chrome.catalog[i].icon).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Success)
		case itemMemory:
			a.memoryStatusItem()
		case itemLSP:
			ui.Row().Size(chromeDot, chromeDot).Shrink(0).Radius(chromeDot / 2).Background(a.lspStatusColor())
			a.chromeStatusLabel(text)
		default:
			a.chromeStatusLabel(text)
		}
	})
	switch a.chrome.catalog[i].id {
	case itemEncoding:
		a.encodingMenu(box)
	case itemMemory:
		a.memoryDetails(box)
	case itemLSP:
		a.lspStatusMenu(box)
	}
	return box.Clicked()
}

func (a *App) chromeStatusLabel(text string) {
	ui.Text(text).FontSize(a.theme.Metrics.FontSizeS).LineHeight(chromeLineHeight).Color(a.colors.Subtle)
}

// chromeBranch declares the checked-out branch as the button that opens the branch popup, and
// shows nothing when the project is not a repository. The popup hangs off the button.
func (a *App) chromeBranch() {
	m := a.chromeMetrics()
	name := a.project.titleBranch()
	if name == "" {
		if a.branch.open {
			// The project stopped being a repository, so the popup has no branch to hang off.
			ui.After(a.closeBranches)
		}
		return
	}
	open := a.branch.open
	ahead, behind := a.project.titleTracking()
	ui.Part("branch")
	// Leave enough room for both icons when the text gives up its space.
	minWidth := chromeIconSize + chromeMarkSize + 2*(m.gap+m.edge)
	button := ui.Row().Height(m.titleButton).Shrink(1).MinWidth(minWidth).Items(ui.Center).Gap(m.gap).PadX(m.edge).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), a.text.Title.BranchMenu, gfx.HitOptions{
			Role:       gfx.RoleButton,
			Cursor:     gfx.PointerCursorHand,
			Value:      name,
			Expandable: true,
			Expanded:   open,
		}).
		Pressed(ui.Look{}.Background(a.colors.Active))
	if ahead > 0 || behind > 0 {
		button = button.Tooltip(i18n.SharedFormat(a.language(), "desktop.branch.tracking", map[string]string{
			"incoming": strconv.Itoa(behind), "outgoing": strconv.Itoa(ahead),
		}))
	}
	if open {
		button = button.Background(a.colors.Active)
	} else {
		button = button.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	button.Children(func() {
		ui.Icon(icons.GitBranch).Size(chromeIconSize, chromeIconSize).Shrink(0).Color(a.colors.Subtle)
		ui.Text(name).Color(a.colors.Subtle).LineHeight(chromeLineHeight).MinWidth(0).Ellipsis().EllipsisTooltip(true)
		a.drawBranchTracking(ahead, behind)
		ui.Icon(icons.ChevronDown).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Subtle)
	})
	clicked := button.Clicked()
	if open {
		a.drawBranchPopup(a.project, button)
	}
	if clicked && !open {
		ui.After(a.openBranches)
	}
}

// projectMenu declares the open project menu under anchor, the project button: the actions
// that begin a project, then the project tabs open in this window (Current Workspace) and the
// recent projects of this and other windows, scrolling when the list is taller than the panel
// may be. A press outside it, or Escape, closes it.
//
// What a click asks for is done once the menu is declared. Opening or closing a project
// replaces the state the menu is built from, so those two are queued with post.
func (a *App) projectMenu(anchor ui.Box) {
	var buf [chromeMenuRecents]int
	recents := a.menuRecents(&buf)
	var created, chosen, projectFile, cloned, remote, currentHit, closing, linked, builds, structure bool
	var switchTo *App
	picked, removed := -1, -1
	spec := ui.PopoverSpec{Align: ui.Start, Offset: chromeMenuOffset, Width: chromeMenuWidth, ConsumeOutsidePress: true}
	open := true
	ui.Popover(anchor, &open, spec, func() {
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(chromeMenuMaxHeight).Gap(chromeMenuItems).Children(func() {
			ui.Part("new")
			created = a.menuAction(icons.Plus, a.text.Title.NewProjectItem)
			ui.Part("open")
			chosen = a.menuAction(icons.FolderOpen, a.text.Title.OpenItem)
			if len(a.projectFileNames) > 0 {
				projectFile = a.menuAction(icons.FileCode, i18n.Shared(a.language(), "desktop.projectFile.choose"))
			}
			if a.hasProjectStructure() {
				ui.Part("project-structure")
				structure = a.menuAction(icons.Folder, a.text.Commands.ProjectStructure)
			}
			if p := a.project; p != nil && !p.standalone && p.remote == nil && len(p.build.systems) > 0 {
				if !p.build.loading && !p.build.optionSaving && p.build.operation == nil {
					ui.Part("link-build")
					linked = a.menuAction(icons.Plus, i18n.Shared(a.language(), "desktop.launch.import"))
				}
				ui.Part("build-tools")
				builds = a.menuAction(icons.Wrench, i18n.Shared(a.language(), "desktop.launch.buildTools"))
			}
			ui.Part("clone")
			cloned = a.menuAction(icons.Download, a.text.Title.CloneItem)
			ui.Part("remote")
			remote = a.menuAction(icons.Server, i18n.Shared(a.language(), "desktop.remote.menuItem"))

			a.menuDivider()
			a.menuTitle(a.text.Title.CurrentWorkspace)
			tabs := []*App{a}
			activeTab := a
			if a.sessions != nil {
				tabs = a.sessions.list
				activeTab = a.sessions.active
			}
			cacheBudget := len(a.recent) + len(tabs)
			ui.Part("workspace-tabs")
			ui.Column().FillWidth().Gap(chromeMenuItems).Children(func() {
				var tabKeys rowkey.Keys
				for slot, tab := range tabs {
					p := tab.project
					if p == nil {
						continue
					}
					var row welcomeRow
					switch {
					case p.remote != nil:
						// The placeholder names no folder of this computer, so the row shows the host's.
						row = welcomeRow{
							name:     p.name,
							path:     p.remote.remoteLocation(),
							identity: identityOf(p.root, p.name),
						}
					case p.standalone:
						if d := tab.selectedEditorDocument(); d != nil && d.path != "" {
							row = a.welcome.row(d.path, cacheBudget)
							if d.name != "" {
								row.name = d.name
							}
						} else {
							row = a.welcome.row(p.root, cacheBudget)
							row.name = p.name
						}
					default:
						row = a.welcome.row(p.root, cacheBudget)
					}
					current := tab == activeTab
					dismiss := ""
					if current {
						dismiss = a.text.Title.CloseProject
					}
					key := p.root
					if p.standalone {
						key = "document:" + strconv.Itoa(slot)
					}
					ui.Key(tabKeys.Next(key))
					hit, closed := a.projectMenuRow(row, p.git.branch(), current, false, dismiss)
					switch {
					case closed:
						closing = true
					case current:
						currentHit = hit
					case hit:
						switchTo = tab
					}
				}
			})

			a.menuDivider()
			a.menuTitle(a.text.Title.RecentProjects)
			if len(recents) == 0 {
				ui.Row().Height(chromeMenuRow).Shrink(0).Items(ui.Center).PadX(chromeEdge).Children(func() {
					ui.Text(a.text.Title.NoRecentProjects).Color(a.colors.Subtle).LineHeight(chromeLineHeight)
				})
			} else {
				ui.Part("recent-projects")
				ui.Column().FillWidth().Gap(chromeMenuItems).Children(func() {
					var recentKeys rowkey.Keys
					for _, i := range recents {
						entry := a.recent[i]
						path := entry.Path
						row := a.welcome.entryRow(entry, cacheBudget)
						missing := a.missing[path]
						// A folder that is gone cannot be opened, so its row is shown and not offered.
						ui.Key(recentKeys.Next(path))
						hit, remove := a.projectMenuRow(row, a.title.branches[path], false, missing, a.text.Welcome.MenuRemove)
						if remove {
							removed = i
						} else if hit && !missing {
							picked = i
						}
					}
				})
			}
		})
	})
	switch {
	case created:
		a.title.projectOpen = false
		ui.After(func() { a.openNewProject(surfaceMenu) })
	case chosen:
		a.title.projectOpen = false
		ui.After(func() { a.chooseProject(surfaceMenu) })
	case projectFile:
		a.title.projectOpen = false
		ui.After(func() { a.chooseProjectFile(surfaceMenu) })
	case structure:
		a.title.projectOpen = false
		ui.After(func() { a.openProjectStructure(surfaceMenu) })
	case linked, builds:
		a.title.projectOpen = false
		p := a.project
		ui.After(func() {
			if p == nil || a.project != p {
				return
			}
			a.openToolWindow(itemBuild)
			if linked && !p.build.loading && !p.build.optionSaving && p.build.operation == nil {
				a.performed("build.linkedRoots.addDialog", surfaceMenu)
				a.chooseBuildProjectToLink(p)
			}
		})
	case cloned:
		a.title.projectOpen = false
		ui.After(func() { a.openClone(surfaceMenu) })
	case remote:
		a.title.projectOpen = false
		ui.After(func() { a.openRemote(surfaceMenu) })
	case closing:
		a.title.projectOpen = false
		a.performed("workspace.close", surfaceMenu)
		a.post(func(a *App) { a.closeProject() })
	case switchTo != nil:
		a.title.projectOpen = false
		target := switchTo
		ui.After(func() {
			if a.sessions == nil {
				return
			}
			a.performed("workspace.tab.show", surfaceMenu)
			a.sessions.restoreActive = nil
			a.sessions.activate(target)
		})
	case removed >= 0:
		path := a.recent[removed].Path
		ui.After(func() {
			a.performed("workspace.recent.remove", surfaceMenu)
			a.changeRecent(core.RemoveRecent(path), nil)
		})
	case picked >= 0:
		// The path is taken now: opening a project replaces the recent list the index is into.
		path := a.recent[picked].Path
		a.title.projectOpen = false
		a.performed("workspace.project.switch", surfaceMenu)
		a.post(func(a *App) { a.openRecent(path) })
	case currentHit, !open:
		// The open project is already open, so choosing it only closes the menu.
		a.title.projectOpen = false
	}
}

// menuAction declares one of the actions at the top of the project menu, an icon and its
// name, and reports a click on it.
func (a *App) menuAction(icon gfx.Icon, label string) bool {
	row := a.chromeHover(ui.Row().FillWidth().Height(chromeMenuRow).Shrink(0).Items(ui.Center).Gap(chromeMenuGap).PadX(chromeEdge).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleMenuItem, Cursor: gfx.PointerCursorHand}))
	row.Children(func() {
		ui.Icon(icon).Size(chromeIconSize, chromeIconSize).Color(a.colors.Subtle)
		ui.Text(label).Color(a.colors.Text).LineHeight(chromeLineHeight)
	})
	return row.Clicked()
}

// menuDivider declares the line between two parts of the project menu. The room around it
// keeps the sections apart without a heavier rule.
func (a *App) menuDivider() {
	ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line).
		MarginSides(chromeMenuGap, chromeMenuPadding, chromeMenuGap, chromeMenuPadding)
}

// menuTitle declares the name of a section of the project menu.
func (a *App) menuTitle(label string) {
	ui.Row().Height(chromeMenuTitle).Shrink(0).Items(ui.Center).PadX(chromeEdge).Children(func() {
		ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Bold().Color(a.colors.Subtle).LineHeight(chromeLineHeight)
	})
}

// projectMenuRow declares one project of the menu: its badge, its name, its folder and, when
// it is a repository, its branch. dismiss names the trailing X action: the active project
// closes its project, a recent removes its record, and another open tab has no X and only
// switches to its tab when clicked. Removing a record never opens or deletes its folder. The
// active project is marked as selected. A project whose folder is gone is faded and inert.
func (a *App) projectMenuRow(row welcomeRow, branch string, current, missing bool, dismiss string) (clicked, closed bool) {
	options := gfx.HitOptions{Role: gfx.RoleMenuItem, Cursor: gfx.PointerCursorHand, Description: row.path, Selected: current}
	if missing {
		// Keep the row enabled so its independent remove button remains reachable.
		options.Cursor, options.Hint = gfx.PointerCursorDefault, a.text.Welcome.Missing
	}
	item := ui.Row().FillWidth().MinHeight(chromeMenuProject).Shrink(0).Items(ui.Center).Gap(chromeMenuGap).PadX(chromeEdge).PadY(chromeMenuRowPad).
		Radius(a.theme.Metrics.RadiusItem()).HitWith(ui.ID(), row.name, options)
	switch {
	case current:
		item = item.Background(a.colors.Selection)
	case missing:
		item = item.Opacity(identityMissingOpacity)
	default:
		item = a.chromeHover(item)
	}
	item.Children(func() {
		projectAvatar(row.identity, chromeMenuAvatar)
		ui.Column().Grow(1).Children(func() {
			ui.Text(row.name).Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis()
			ui.Text(row.path).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).LineHeight(chromeLineHeight).Ellipsis()
			if branch != "" {
				ui.Row().Items(ui.Center).Gap(chromeGap).Children(func() {
					ui.Icon(icons.GitBranch).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Subtle)
					ui.Text(branch).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).LineHeight(chromeLineHeight).Ellipsis()
				})
			}
		})
		if dismiss != "" {
			closed = a.menuProjectDismiss(dismiss)
		}
	})
	return item.Clicked() && !closed && !missing, closed
}

// menuProjectDismiss presents the action appropriate to this section of the menu.
func (a *App) menuProjectDismiss(label string) bool {
	ui.Part("close")
	button := a.chromeHover(ui.Row().Size(chromeMenuClosing, chromeMenuClosing).Shrink(0).Center().
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand})).Tooltip(label)
	button.Children(func() {
		ui.Icon(icons.X).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Subtle).
			StateFrom(button).Hover(ui.Look{}.Color(a.colors.Text))
	})
	return button.Clicked()
}

// gearMenu declares the settings button's menu, as the macOS title bar's gear shows it, at
// anchor, the button the user can move: under it in the title bar, beside it (beside) on a
// stripe, where it opens towards the workbench.
func (a *App) gearMenu(anchor ui.Box, beside bool) {
	open := true
	pluginItems := a.pluginMenuCommands()
	ui.Menu(anchor, &open, func(menu *ui.MenuItems) {
		menu.WidthRange(gearMenuWidth, gearMenuMaxWidth)
		if beside {
			menu.Beside()
		}
		if a.withCommandKeys(menu.Item(a.text.Title.Preferences), "settings.open").Clicked() {
			ui.After(func() { a.openSettings(surfaceMenu) })
		}
		if a.hasProjectStructure() && a.withCommandKeys(menu.Item(a.text.Commands.ProjectStructure), "project.structure").Clicked() {
			ui.After(func() { a.openProjectStructure(surfaceMenu) })
		}
		if menu.Item(a.text.Title.Plugins).Clicked() {
			ui.After(func() { a.openPluginSettings(surfaceMenu) })
		}
		if a.project != nil {
			menu.Separator()
			settings := &a.text.Settings
			for _, entry := range [...]struct {
				label string
				page  settingsPage
			}{
				{settings.Build, settingsBuild}, {settings.Toolchains, settingsToolchainsPage}, {settings.Debuggers, settingsDebuggers}, {settings.Languages, settingsLanguages},
			} {
				if menu.Item(entry.label).Clicked() {
					ui.After(func() { a.openSettingsPage(surfaceMenu, entry.page) })
				}
			}
			menu.Separator()
		}
		if menu.Item(a.text.Title.LogsAndDiagnostics).Keys(ui.Primary|ui.Shift, "l").Clicked() {
			ui.After(a.openLogs)
		}
		menu.Separator()
		if menu.Item(a.text.Title.ThemeMenu).Clicked() {
			// The theme is chosen in the settings window.
			ui.After(func() { a.openSettings(surfaceMenu) })
		}
		if menu.Item(a.text.Title.Keymap).Clicked() {
			ui.After(func() { a.openKeymapSettings(surfaceMenu) })
		}
		if len(pluginItems) > 0 {
			menu.Separator()
			for _, item := range pluginItems {
				item := item
				if menu.Item(item.title).Clicked() {
					ui.After(func() {
						a.performed("command."+item.id, surfaceMenu)
						item.run()
					})
				}
			}
		}
	})
	if !open {
		a.title.gearOpen = false
	}
}

// stripeMoveMenu adds the "Move to" submenu to menu: it moves the button of catalog item i,
// which sits in zone at, to the end of one of the other stripe zones.
func (a *App) stripeMoveMenu(menu *ui.MenuItems, i int, at zone) {
	language := a.language()
	id := a.chrome.catalog[i].id
	menu.Sub(i18n.Shared(language, "desktop.tools.moveTo"), func(sub *ui.MenuItems) {
		for z := zoneLeftTop; z <= zoneBottomRight; z++ {
			if z == at {
				continue
			}
			target := zoneNames[z]
			if sub.Item(stripeZoneMoveText(language, z)).Clicked() {
				ui.After(func() {
					a.performed("workbench.toolWindow.move", surfaceContextMenu)
					a.reduceChrome(core.MoveChrome(id, target, ""))
				})
			}
		}
	})
}

// stripeZoneMoveText is the "Move to" entry of a stripe button's menu for zone z.
func stripeZoneMoveText(lang i18n.Language, z zone) string {
	switch z {
	case zoneLeftTop:
		return i18n.Shared(lang, "native.moveToLeftTop")
	case zoneLeftBottom:
		return i18n.Shared(lang, "native.moveToLeftBottom")
	case zoneBottomLeft:
		return i18n.Shared(lang, "native.moveToBottomLeft")
	case zoneRightTop:
		return i18n.Shared(lang, "native.moveToRightTop")
	case zoneRightBottom:
		return i18n.Shared(lang, "native.moveToRightBottom")
	default:
		return i18n.Shared(lang, "native.moveToBottomRight")
	}
}

// stripeButtonMenu is the context menu of the stripe button of catalog item i, which sits
// in zone at: hiding its open tool window, hiding the button itself, which the "…" button
// then lists, and moving it to the end of another stripe zone, the keyboard and pointer
// alternative to dragging it. The "…" button cannot be hidden, since it is the way back to
// the hidden buttons, so its menu only moves it. Nor can a title bar button the user moved
// onto a stripe; its menu moves it back to the title bar instead.
func (a *App) stripeButtonMenu(i int, at zone) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		language := a.language()
		id := a.chrome.catalog[i].id
		if a.chrome.isOpen(i) {
			label := a.chrome.catalog[i].label(a.text)
			if menu.Item(i18n.SharedFormat(language, "native.hideToolWindow", map[string]string{"arg1": label})).Clicked() {
				ui.After(func() {
					a.performed("workbench.toolWindow.hide", surfaceContextMenu)
					a.reduceChrome(core.SetChromeOpen(id, false))
				})
			}
		}
		if id != itemToolWindows && a.chrome.catalog[i].zone.surface() == surfaceStripes {
			if menu.Item(i18n.Shared(language, "native.hideEntry")).Clicked() {
				ui.After(func() {
					a.performed("workbench.toolWindow.hideEntry", surfaceContextMenu)
					a.hideEntry(i)
				})
			}
			menu.Separator()
		}
		if a.chrome.catalog[i].stripes {
			if menu.Item(i18n.Shared(language, "desktop.tools.moveToTitleBar")).Clicked() {
				ui.After(func() {
					a.performed("workbench.toolWindow.move", surfaceContextMenu)
					a.reduceChrome(core.MoveChrome(id, zoneNames[zoneTitle], ""))
				})
			}
		}
		a.stripeMoveMenu(menu, i, at)
		// Move Earlier and Move Later swap the button with its neighbour in its own zone: the
		// button goes in front of the one before it, or in front of the one after the next.
		items := a.chrome.items[at]
		position := slices.Index(items, i)
		if position < 0 || len(items) < 2 {
			return
		}
		menu.Separator()
		if menu.Item(i18n.Shared(language, "native.moveEarlier")).Disabled(position == 0).Clicked() {
			before := a.chrome.catalog[items[max(position-1, 0)]].id
			ui.After(func() {
				a.performed("workbench.toolWindow.moveEarlier", surfaceContextMenu)
				a.reduceChrome(core.MoveChrome(id, zoneNames[at], before))
			})
		}
		if menu.Item(i18n.Shared(language, "native.moveLater")).Disabled(position == len(items)-1).Clicked() {
			before := ""
			if position+2 < len(items) {
				before = a.chrome.catalog[items[position+2]].id
			}
			ui.After(func() {
				a.performed("workbench.toolWindow.moveLater", surfaceContextMenu)
				a.reduceChrome(core.MoveChrome(id, zoneNames[at], before))
			})
		}
	}
}
