package workbench

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// A plugin backend opens one of its own declared tool window views in an editor tab through
// lithe/host/editor/openView (API-28). The tab is an ordinary Core editor member showing the
// same view the plugin's tool window shows (plugin_view.go): the same events, results, patches
// and budgets, in a showing of its own, so the plugin sees a second instance. Core checks that
// the view is one the plugin's manifest declares before the request reaches the host.
//
// A view the plugin draws in its own process (plugin_process_view.go) can have several tabs, one
// for each key the plugin names, such as a conversation or a table.
//
// A tab lives while it is open: the view it opened stays open while the user looks at another
// tab, and ends when the tab closes, the project closes, or the plugin's declaration of the
// window is gone or changed (setPluginTools). Opening a view that is already open selects its
// tab instead of adding another.

// pluginViewMemberPrefix starts the Core editor member of a plugin view tab, so it never meets
// a terminal, a file, a diff or another tab's member.
const pluginViewMemberPrefix = "plugin-view:"

// pluginViewTab is one open editor tab of a plugin's declared tool window view.
type pluginViewTab struct {
	id int
	// pluginID and viewID are the plugin and the `ui.toolWindows` entry the tab shows, which
	// the tab is found by when the plugin opens it again, with key.
	pluginID, viewID, key string
	// window is the window as the plugin declared it when the tab opened: its view function,
	// native view, package and manifest, and its own title.
	window pluginservice.ToolWindow
	// title is the name of the tab: the title the plugin asked for, or the window's own.
	title string
	badge *pluginservice.ViewBadge
	// view is the tab's showing of the window's body; nil until the tab is first painted. process is
	// the showing of a view the plugin draws in its own process.
	view    *pluginViewState
	process *processViewState
}

// label is the name the tab shows: the title the plugin's own window has, if any.
func (tab *pluginViewTab) label() string {
	if tab.process != nil {
		if title := tab.process.body.Title(); title != "" {
			return title
		}
	}
	return tab.title
}

// pluginViewTabSet are the plugin view tabs of one project, in the order they opened.
type pluginViewTabSet struct {
	next int
	list []*pluginViewTab
}

func pluginViewMember(id int) string { return pluginViewMemberPrefix + strconv.Itoa(id) }

func memberPluginView(member string) (int, bool) {
	rest, ok := strings.CutPrefix(member, pluginViewMemberPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

func (s *pluginViewTabSet) find(id int) *pluginViewTab {
	for _, tab := range s.list {
		if tab.id == id {
			return tab
		}
	}
	return nil
}

func (s *pluginViewTabSet) remove(tab *pluginViewTab) {
	s.list = slices.DeleteFunc(s.list, func(t *pluginViewTab) bool { return t == tab })
}

// selectedPluginViewTab is the plugin view tab group shows, nil when it shows another tab.
func (p *project) selectedPluginViewTab(group string) *pluginViewTab {
	if g := p.terms.bench.Group(group); g != nil {
		if id, ok := memberPluginView(g.Selected); ok {
			return p.pluginViewTabs.find(id)
		}
	}
	return nil
}

// pluginToolWindow is the declaration of the tool window viewID of pluginID among the tool
// windows of the enabled plugins, which the window's catalog holds.
func (a *App) pluginToolWindow(pluginID, viewID string) *pluginservice.ToolWindow {
	for index := range a.chrome.catalog {
		if tool := a.chrome.catalog[index].tool; tool != nil && tool.PluginID == pluginID && tool.ID == viewID {
			return tool
		}
	}
	return nil
}

// openPluginViewTab opens the view the request names in an editor tab and selects it, or
// selects the tab that already shows it. The window has to be one the enabled plugins declare
// with a view, a native view or a process view: a text or web window has nothing the tab could
// draw.
func (a *App) openPluginViewTab(p *project, request pluginservice.PluginViewRequest) error {
	window := a.pluginToolWindow(request.PluginID, request.ViewID)
	if window == nil {
		return hostError(pluginservice.CodeNotFound, "The plugin does not declare that view.")
	}
	if window.View == "" && window.NativeView == nil && window.ProcessView == nil {
		return hostError(pluginservice.CodeUnsupportedOption, "The view cannot be shown in an editor tab.")
	}
	if window.ProcessView != nil && p.remote != nil {
		// As its tool window: the plugin's process works on this computer (toolBody).
		return hostError(pluginservice.CodeUnavailable, "The view does not work in a remote workspace yet.")
	}
	title := request.Title
	if title == "" {
		title = window.Title
	}
	for _, tab := range p.pluginViewTabs.list {
		// Native documents have separate presentation state per visible title.
		// Declarative views retain their single instance and can be renamed.
		// A view with a process of its own has a tab for each key, which only a title renames.
		if tab.pluginID == request.PluginID && tab.viewID == request.ViewID && tab.key == request.Key && (window.NativeView == nil || tab.title == title) {
			if window.ProcessView == nil || request.Title != "" {
				tab.title = title
			}
			a.selectPluginViewTab(p, tab.id)
			return nil
		}
	}
	set := &p.pluginViewTabs
	id := set.next + 1
	if _, ok := a.placeEditorMember(p, pluginViewMember(id)); !ok {
		return hostError(pluginservice.CodeLimitExceeded, "The view tab could not be opened.")
	}
	tab := &pluginViewTab{id: id, pluginID: request.PluginID, viewID: request.ViewID, key: request.Key, window: *window, title: title}
	set.next, set.list = id, append(set.list, tab)
	a.selectPluginViewTab(p, id)
	return nil
}

// selectPluginViewTab shows the plugin view tab in its group and gives it the keyboard.
func (a *App) selectPluginViewTab(p *project, id int) {
	member := pluginViewMember(id)
	g := p.terms.bench.GroupOf(member)
	if g == nil {
		return
	}
	if g.Selected != member && !a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(g.ID, member)) {
		return
	}
	p.docs.group, a.focus = g.ID, focusTarget{}
	p.pluginViewTabs.find(id).takeKeyboard()
}

// takeKeyboard gives the keyboard to what the plugin's process draws in the tab. A native view and
// a declarative one take it with the user's click.
func (tab *pluginViewTab) takeKeyboard() {
	if tab != nil && tab.process != nil {
		tab.process.body.Focus()
	}
}

// closePluginViewTab closes the tab and ends its showing, which sends the view its closing
// call.
func (a *App) closePluginViewTab(p *project, tab *pluginViewTab) {
	if g := p.terms.bench.GroupOf(pluginViewMember(tab.id)); g != nil {
		group := g.ID
		if !a.reduceTerminals(p, p.terms.bench, core.CloseEditor(group, pluginViewMember(tab.id), emptyPolicy(group), core.SelectAdjacent)) {
			return
		}
		a.focusSelected(p, group)
	}
	tab.badge.Forget()
	tab.badge = nil
	tab.end()
	p.pluginViewTabs.remove(tab)
}

// end closes the tab's showing, if it has one.
func (tab *pluginViewTab) end() {
	if tab.view != nil {
		tab.view.close()
		tab.view = nil
	}
	if tab.process != nil {
		tab.process.close()
		tab.process = nil
	}
}

// pluginViewTabBody declares the body of a plugin view tab: the window's view, opened in the
// tab's own showing the first time the tab paints and made anew when the interface language
// changed under it.
func (a *App) pluginViewTabBody(p *project, tab *pluginViewTab) {
	if tab.viewID == conversationSlot && tab.pluginID == "" {
		a.drawConversation(p, "")
		return
	}
	if tab.window.ProcessView != nil {
		a.processViewTabBody(p, tab)
		return
	}
	if tab.view != nil && !sameView(tab.view, &tab.window, a.language()) {
		tab.end()
	}
	if tab.view == nil {
		tab.view = a.newPluginView(p, &tab.window, tab.title)
	}
	ui.KeyInt(tab.id)
	ui.Column().Grow(1).MinWidth(0).MinHeight(0).Children(func() {
		a.pluginViewStateBody(tab.view)
	})
}

// processViewTabBody declares the body of a tab that the plugin draws in its own process. The tab
// closes when the plugin closes its window.
func (a *App) processViewTabBody(p *project, tab *pluginViewTab) {
	if tab.process != nil && tab.process.language != a.language() {
		tab.end()
	}
	if tab.process == nil {
		tab.process = a.newProcessView(p, processViewOpening{
			window: tab.window, key: pluginViewMember(tab.id), title: tab.title,
			surface: pluginservice.ProcessViewSurface{ToolWindowID: tab.viewID, EditorTab: &pluginservice.ProcessViewTab{Key: tab.key}},
			closed: func(v *processViewState) {
				if tab.process == v {
					a.closePluginViewTab(p, tab)
				}
			},
			autofocus: true,
		})
	}
	ui.Column().Grow(1).MinWidth(0).MinHeight(0).Children(func() { a.drawProcessView(tab.process) })
}

// pluginViewTabIcon is the icon of a plugin view tab: the package icon the window declares, or
// the tool window's own host icon, as the tool window's stripe button shows it.
func (a *App) pluginViewTabIcon(tab *pluginViewTab) gfx.Icon {
	if tab.pluginID == "" && tab.viewID == conversationSlot {
		if icon := catalog[catalogIndex[historySlot]].icon; icon != nil {
			return *icon
		}
	}
	if tab.window.Icon.Path != "" {
		if found, ok := a.pluginIcons.Lookup(tab.window.PluginID, tab.window.Icon); ok {
			return found.For(a.colors.Dark)
		}
	}
	return *pluginToolIcon(tab.window.IconHost)
}

// closeStalePluginViewTabs closes the plugin view tabs whose window is gone from the catalog or
// now comes from another declaration: the plugin was disabled, removed or updated. A closed tab
// ends its showing.
func (a *App) closeStalePluginViewTabs() {
	p := a.project
	if p == nil {
		return
	}
	for _, tab := range slices.Clone(p.pluginViewTabs.list) {
		if tab.pluginID == "" && tab.viewID == conversationSlot {
			continue
		}
		window := a.pluginToolWindow(tab.pluginID, tab.viewID)
		if window == nil || !sameToolWindow(window, &tab.window) {
			a.closePluginViewTab(p, tab)
		}
	}
}

// closePluginViewTabs ends the showing of every plugin view tab of p, as the project closes.
func (a *App) closePluginViewTabs(p *project) {
	for _, tab := range p.pluginViewTabs.list {
		tab.badge.Forget()
		tab.badge = nil
		tab.end()
	}
	p.pluginViewTabs = pluginViewTabSet{}
}
