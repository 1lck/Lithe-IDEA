package workbench

import (
	"bytes"
	"context"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolicons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Plugin tool windows (ui.toolWindows) dock in the tool stripes like the built-in ones:
// the kernel arranges them with the rest of the catalog, and the layout file keeps their
// places while their plugin is disabled. A text window shows its literal text; a web
// window shows a page of the plugin's package (pluginpages.go).

// pluginItemPrefix starts the chrome identifier of a plugin tool window, so it never
// meets a built-in identifier.
const pluginItemPrefix = "plugin:"

// isPluginItem reports whether a chrome identifier names a plugin tool window.
func isPluginItem(id string) bool { return strings.HasPrefix(id, pluginItemPrefix) }

// placementZone is the stripe zone a plugin tool window starts in.
func placementZone(placement string) zone {
	switch placement {
	case "left":
		return zoneLeftTop
	case "right":
		return zoneRightTop
	}
	return zoneBottomLeft
}

// pluginToolIcon is the host icon a window declared by ID (pluginview.HostIcon), or the generic
// tool window icon for an ID the host does not map. As for the built-in windows, an ID IntelliJ
// has a tool window icon for shows that icon, and the others a Lucide icon at its weight.
func pluginToolIcon(host string) *gfx.Icon {
	icon, ok := pluginview.HostIcon(host)
	if !ok {
		icon = icons.LayoutGrid
	}
	if icon.Stroke > 0 {
		return stripeLucide(icon)
	}
	return &icon
}

// chromeItemIcon uses package icons already read by the plugin reload worker.
// Resolving the theme here keeps dark variants and template tinting in step
// with the containing control without reading files while painting.
func (a *App) chromeItemIcon(i int) *gfx.Icon {
	it := &a.chrome.catalog[i]
	if b := it.build; b != nil {
		if icon := a.pluginPackageIcon(b.owner.plugin, b.owner.icon); icon != nil {
			return icon
		}
	}
	if tool := it.tool; tool != nil {
		if icon := a.pluginPackageIcon(tool.PluginID, tool.Icon); icon != nil {
			return icon
		}
	}
	return it.icon
}

// pluginPackageIcon is the package icon a plugin's contribution declares, for the current theme;
// nil when it declares none or the reload worker could not read it.
func (a *App) pluginPackageIcon(pluginID string, declaration pluginicons.Declaration) *gfx.Icon {
	if declaration.Path == "" {
		return nil
	}
	found, ok := a.pluginIcons.Lookup(pluginID, declaration)
	if !ok {
		return nil
	}
	icon := found.For(a.colors.Dark)
	return &icon
}

// pluginItems is the built-in catalog followed by an item for each plugin tool window, then
// one for each plugin version control provider. A tool window without its own icon has the
// generic tool window icon.
func pluginItems(windows []pluginservice.ToolWindow, vcs []vcsWindow) []item {
	items := append(make([]item, 0, len(catalog)+len(windows)+len(vcs)), catalog...)
	for i := range windows {
		window := &windows[i]
		if window.Placement == "project" {
			continue
		}
		title := window.Title
		items = append(items, item{
			id: pluginItemPrefix + window.ID, zone: placementZone(window.Placement), icon: pluginToolIcon(window.IconHost),
			label: func(*i18n.Messages) string { return title }, panel: true, tool: window,
		})
	}
	for i := range vcs {
		window := &vcs[i]
		title := window.DisplayName
		items = append(items, item{
			id: vcsItemID(window), zone: zoneBottomLeft, icon: &toolicons.Vcs,
			label: func(*i18n.Messages) string { return title }, panel: true, vcs: window,
		})
	}
	return items
}

// vcsItems are the version control windows among items, in their order.
func vcsItems(items []item) []*vcsWindow {
	var windows []*vcsWindow
	for index := range items {
		if items[index].vcs != nil {
			windows = append(windows, items[index].vcs)
		}
	}
	return windows
}

// samePluginItem reports whether two plugin items show the same window from the same package.
func samePluginItem(a, b *item) bool {
	switch {
	case a.tool != nil && b.tool != nil:
		return sameToolWindow(a.tool, b.tool)
	case a.id == itemServices && b.id == itemServices:
		return true
	case a.build != nil && b.build != nil:
		return a.build.owner == b.build.owner
	case a.vcs != nil && b.vcs != nil:
		return sameVcsWindow(a.vcs, b.vcs)
	}
	return false
}

// sameToolWindow reports whether two declarations show the same window from the same
// package, so a page open for one can stay open for the other.
func sameToolWindow(a, b *pluginservice.ToolWindow) bool {
	return a.PluginID == b.PluginID && a.PluginName == b.PluginName && a.Package == b.Package &&
		a.ID == b.ID && a.Title == b.Title && a.Header == b.Header && a.Placement == b.Placement && a.LanguageID == b.LanguageID && a.Order == b.Order &&
		a.Text == b.Text && a.Web == b.Web && a.View == b.View && sameNativeView(a.NativeView, b.NativeView) && sameProcessView(a.ProcessView, b.ProcessView) &&
		a.IconHost == b.IconHost && a.Icon == b.Icon && bytes.Equal(a.Manifest, b.Manifest)
}

func sameNativeView(a, b *core.PluginNativeView) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.SameView(*b)
}

func sameProcessView(a, b *core.PluginProcessView) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

// setPluginTools makes the tool windows and version control providers of the enabled plugins
// part of the window's catalog. Pages of windows that are gone or come from another package now
// close, and the arrangement is repaired against the new catalog, restoring the saved places of
// windows whose plugin is back. When the providers change, the project forgets its working
// copies and stops their sessions, so the next provider window detects again.
func (a *App) setPluginTools(windows []pluginservice.ToolWindow, vcs []vcsWindow) {
	a.setProjectViews(windows)
	items := pluginItems(windows, vcs)
	for _, it := range a.chrome.catalog[len(catalog):] {
		if it.id == itemServices || it.build != nil {
			items = append(items, it)
		}
	}
	a.setToolCatalog(items)
}

func (a *App) setToolCatalog(items []item) {
	current, next := a.chrome.catalog[len(catalog):], items[len(catalog):]
	if slices.EqualFunc(current, next, func(x, y item) bool { return samePluginItem(&x, &y) }) {
		return
	}
	vcsChanged := !slices.EqualFunc(vcsItems(current), vcsItems(next), sameVcsWindow)
	if vcsChanged {
		a.invalidateVcs(a.project)
	}
	restated := a.chrome.restated()
	// A drag holds catalog indices, which mean other items now.
	a.dnd.tool.Cancel()
	a.drag = dragState{}
	a.chrome.setItems(items)
	a.reconcileToolBadges()
	a.closeStalePluginPages()
	a.closeStalePluginViewTabs()
	a.closeStaleProcessViews()
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	layout, _, err := a.kernel.ReduceChromeLayout(ctx, a.chrome.coreItems, restated, core.NormalizeChrome())
	if err != nil {
		a.operationFailed("chrome_layout_reduce", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		layout = a.chrome.layout
	}
	a.applyChromeLayout(layout)
	if vcsChanged && a.project != nil && !a.project.standalone && !a.project.safeMode() && a.project.remote == nil {
		if hasDetectableVcsWindows(a.vcsWindowsShown()) {
			a.detectVcsRoots(a.project)
		} else {
			// Reconcile any Git gutter tabs marked stale while detection was in flight.
			a.refreshGitGutters(a.project)
		}
	}
}

// pluginTextBody declares the literal text of a plugin text window.
func (a *App) pluginTextBody(tool *pluginservice.ToolWindow) {
	ui.Scroll().Scrollbars().Fill().Children(func() {
		ui.Column().FillWidth().Pad(shellContentPad).Children(func() {
			ui.Wrap(tool.Text).Color(a.colors.Text)
		})
	})
}

// pluginCommandID is the palette and shortcut identity of one plugin command.
func pluginCommandID(command pluginservice.ToolCommand) string {
	return "plugin.command." + command.PluginID + "." + command.ID
}

// pluginCommandOffered says the command is listed in the command palette: it has a title and that
// placement. Toolbar placements are not offered yet.
func pluginCommandOffered(command pluginservice.ToolCommand) bool {
	return command.Title != "" && slices.Contains(command.Placements, "commandPalette")
}

// pluginCommandMenuOffered says the command is listed in the workbench settings menu: it has a
// title and the menu placement.
func pluginCommandMenuOffered(command pluginservice.ToolCommand) bool {
	return command.Title != "" && slices.Contains(command.Placements, "menu")
}

// menuPluginCommand is a runnable plugin command offered in the settings menu.
type menuPluginCommand struct {
	id    string
	title string
	run   func()
}

// pluginCommandAction resolves what command runs in this window, or nil when its target window is
// not present or the action needs an open project.
func (a *App) pluginCommandAction(command pluginservice.ToolCommand) func() {
	if command.WindowID != "" {
		if declared := a.pluginWindow(command.PluginID, command.WindowID); declared != nil {
			window := *declared
			return func() { a.openPluginWindow(window) }
		}
		return nil
	}
	if command.ToolWindowID == "" {
		if a.project == nil {
			return nil
		}
		p := a.project
		return func() { a.runPluginCommand(p, command.PluginID, command.ID) }
	}
	if root := a.projectViewByID(command.ToolWindowID); root != nil && root.PluginID == command.PluginID {
		if a.projectViewCatalogFor(a.project) == nil {
			return nil
		}
		return func() { a.showProjectRoot(root.ID) }
	}
	windowID := pluginItemPrefix + command.ToolWindowID
	index, ok := a.chrome.index[windowID]
	if !ok || !a.chrome.present(index) {
		return nil
	}
	return func() {
		a.reduceChrome(core.ToggleChrome(windowID))
	}
}

// pluginMenuCommands lists enabled plugin commands with the menu placement whose targets are
// available in this window, preserving Core's catalog order.
func (a *App) pluginMenuCommands() []menuPluginCommand {
	var items []menuPluginCommand
	for _, command := range a.pluginCommands {
		if !pluginCommandMenuOffered(command) {
			continue
		}
		if run := a.pluginCommandAction(command); run != nil {
			items = append(items, menuPluginCommand{id: pluginCommandID(command), title: command.Title, run: run})
		}
	}
	return items
}

// pluginCommandActions are the palette commands as shortcut catalog actions: each is bindable, has
// no default chord and runs the same tool window toggle or action the palette runs.
func pluginCommandActions(commands []pluginservice.ToolCommand) []shortcuts.Action {
	var actions []shortcuts.Action
	for _, command := range commands {
		if !pluginCommandOffered(command) {
			continue
		}
		title := command.Title
		actions = append(actions, shortcuts.Action{
			ID: pluginCommandID(command), Group: shortcuts.GroupToolWindows,
			Title: func(*i18n.Messages) string { return title },
		})
	}
	return actions
}
