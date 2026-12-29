package workbench

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// A tool window with a processView (plan API-13) shows what its plugin draws in the plugin's own
// backend process. The connection to that process is the window, so what the user has there, such
// as a scroll position or half a sentence, is gone once it closes. Hiding the tool window or
// showing another project tab therefore keeps it open for a while; a window nobody looked at for
// that long closes and lets the backend stop. An editor tab showing such a view (plugin_view_tab.go)
// keeps the connection until the tab closes.

// processViewOperation is the operation the failures of a view the plugin draws are logged under.
const processViewOperation = "plugin_process_view"

// processViewKept is how long a view out of sight stays connected.
const processViewKept = 5 * time.Minute

// processViewState is the body of one tool window, or of one editor tab, in the open project.
type processViewState struct {
	window pluginservice.ToolWindow
	// key tells the body apart from that of another window in the same dock.
	key string
	// language is the interface language the view was opened in.
	language i18n.Language
	body     *pluginview.Process
	// shown says this paint declared the body, and visible that the last finished one did.
	shown, visible bool
	// expiry closes a tool window's view once it was out of sight for processViewKept; nil while it
	// is visible.
	expiry *time.Timer
}

// settle takes over what the last paint declared.
func (v *processViewState) settle() {
	v.visible, v.shown = v.shown, false
	v.body.SetVisible(v.visible)
}

func (v *processViewState) close() {
	if v.expiry != nil {
		v.expiry.Stop()
	}
	v.body.Close()
}

// processViewBody declares a tool window's body that the plugin draws, opening it the first time.
func (a *App) processViewBody(p *project, window *pluginservice.ToolWindow) {
	key := pluginViewKey(window)
	v := p.processViews[key]
	if v != nil && (v.language != a.language() || !sameToolWindow(&v.window, window)) {
		v.close()
		v = nil
	}
	if v == nil {
		v = a.newProcessView(p, processViewOpening{
			window: *window, key: "plugin-process-view:" + window.ID, title: window.Title,
			surface: pluginservice.ProcessViewSurface{ToolWindowID: window.ID},
			closed:  func(v *processViewState) { a.putProcessViewAway(p, key, v) },
		})
		if p.processViews == nil {
			p.processViews = map[string]*processViewState{}
		}
		p.processViews[key] = v
	}
	a.drawProcessView(v)
}

// drawProcessView declares the body in the space it is given.
func (a *App) drawProcessView(v *processViewState) {
	v.shown = true
	bounds := ui.PageBounds()
	ui.Key(v.key)
	ui.Column().Fill().Background(a.colors.Editor).Children(func() {
		v.body.Draw(a.pluginViewPalette(), gfx.Size{Width: bounds.Width, Height: bounds.Height})
	})
}

// processViewOpening is where a view shows and what becomes of that place.
type processViewOpening struct {
	window pluginservice.ToolWindow
	// key is processViewState.key, and title the name of the view in the texts drawn in its place.
	key, title string
	surface    pluginservice.ProcessViewSurface
	// closed runs on the window's thread after the plugin closed the view itself.
	closed func(*processViewState)
	// refused runs on the window's thread when the plugin did not open the view; without it the view
	// says why itself.
	refused func(error)
	// autofocus gives the view the keyboard when it first shows.
	autofocus bool
}

func (a *App) newProcessView(p *project, opening processViewOpening) *processViewState {
	plugins, root, language, ctx, window := a.plugins, p.root, a.language(), p.ctx, opening.window
	v := &processViewState{window: window, key: opening.key, language: language}
	v.body = pluginview.NewProcess(pluginview.ProcessOptions{
		Title: opening.title, Protocol: window.ProcessView.Protocol, Language: language, Context: ctx,
		Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
			conn, err := a.openProcessView(ctx, pluginservice.ProcessViewRequest{
				PluginID: window.PluginID, Function: window.ProcessView.Function, Workspace: root,
				Surface: opening.surface, Language: language.Code(),
			})
			if err != nil && ctx.Err() == nil && opening.refused != nil {
				a.post(func(*App) { opening.refused(err) })
			}
			return conn, err
		},
		Restart: func() {
			a.performedIn(ctx, "plugin.window.restart", surfaceButton)
			plugins.Host.Stop(window.PluginID)
		},
		Wake: a.invalidator.Invalidate, Go: a.runPluginViewTask,
		Post:   func(fn func()) { a.post(func(*App) { fn() }) },
		Dark:   func() bool { return a.colors.Dark },
		Theme:  func() pluginview.ProcessTheme { return a.processTheme(a.themes.rendered) },
		Failed: func(err error) { a.viewCallFailed(ctx, processViewOperation, err) },
		Closed: func() { opening.closed(v) }, Autofocus: opening.autofocus,
	})
	return v
}

// processTheme is what the plugins' own processes are told of the look snapshot paints. It is safe
// from the threads of the plugins' windows.
func (a *App) processTheme(snapshot *appearance.Snapshot) pluginview.ProcessTheme {
	var theme pluginview.ProcessTheme
	if snapshot != nil {
		theme.Colors = &snapshot.Slot
	}
	if font := a.shared.editorFont.Load(); font != nil {
		theme.EditorFont = *font
	}
	theme.InterfaceFont = pluginInterfaceFont.Load()
	return theme
}

// putProcessViewAway closes the tool window whose plugin closed the view itself.
func (a *App) putProcessViewAway(p *project, key string, v *processViewState) {
	if p.processViews[key] != v {
		return
	}
	v.close()
	delete(p.processViews, key)
	id := pluginItemPrefix + v.window.ID
	if index, ok := a.chrome.index[id]; ok && a.project == p && a.chrome.isOpen(index) {
		a.reduceChrome(core.ToggleChrome(id))
	}
}

// endProcessViews runs at the end of each paint, and when another project tab takes the window: a
// view the last paint did not declare is out of sight, and a tool window's closes if it stays so.
func (a *App) endProcessViews() {
	p := a.project
	if p == nil {
		return
	}
	for _, tab := range p.pluginViewTabs.list {
		if tab.process != nil {
			tab.process.settle()
		}
	}
	for _, d := range p.docs.list {
		if v := d.custom.view; v != nil && v.process != nil {
			v.process.settle()
		}
	}
	for key, v := range p.processViews {
		v.settle()
		switch {
		case v.visible && v.expiry != nil:
			v.expiry.Stop()
			v.expiry = nil
		case !v.visible && v.expiry == nil:
			v.expiry = time.AfterFunc(processViewKept, func() {
				a.post(func(*App) { p.expireProcessView(key, v) })
			})
		}
	}
}

// expireProcessView closes a view that is still out of sight.
func (p *project) expireProcessView(key string, v *processViewState) {
	if p.processViews[key] == v && !v.visible {
		v.close()
		delete(p.processViews, key)
	}
}

// closeProcessViews closes the views of p that gone names, or all of them as the project closes.
func (p *project) closeProcessViews(gone func(*processViewState) bool) {
	for key, v := range p.processViews {
		if gone == nil || gone(v) {
			v.close()
			delete(p.processViews, key)
		}
	}
}

// closeStaleProcessViews closes the views whose window is gone from the catalog or now comes from
// another declaration.
func (a *App) closeStaleProcessViews() {
	if a.project == nil {
		return
	}
	a.project.closeProcessViews(func(v *processViewState) bool {
		window := a.pluginToolWindow(v.window.PluginID, v.window.ID)
		return window == nil || !sameToolWindow(window, &v.window)
	})
}

// offerProcessViews hands input to the views in sight until one takes it.
func (a *App) offerProcessViews(take func(*pluginview.Process) bool) bool {
	if a.project == nil {
		return false
	}
	for _, v := range a.project.processViews {
		if v.visible && take(v.body) {
			return true
		}
	}
	for _, tab := range a.project.pluginViewTabs.list {
		if v := tab.process; v != nil && v.visible && take(v.body) {
			return true
		}
	}
	for _, d := range a.project.docs.list {
		if v := d.custom.view; v != nil && v.process != nil && v.process.visible && take(v.process.body) {
			return true
		}
	}
	return false
}

// processViewShortcut offers a chord to the plugin whose view has the keyboard, before the
// window's own shortcuts: the plugin answers whether the chord is its own.
func (a *App) processViewShortcut(event gfx.KeyEvent) bool {
	return !event.Release && a.offerProcessViews(func(view *pluginview.Process) bool { return view.Shortcut(event) })
}

func (a *App) processViewDrop(event gfx.FileDropEvent) bool {
	return a.offerProcessViews(func(view *pluginview.Process) bool { return view.Drop(event) })
}

// onAccess passes a request of assistive technology on to the plugin that drew the control.
func (a *App) onAccess(request app.AccessRequest) gfx.EventResult {
	return gfx.EventResult{Handled: a.offerProcessViews(func(view *pluginview.Process) bool { return view.Access(request) })}
}

// openPluginToolWindow opens a tool window by its chrome identifier, or leaves it open.
func (a *App) openPluginToolWindow(id string) bool {
	if view, ok := strings.CutPrefix(id, pluginItemPrefix); ok && a.showProjectRoot(view) {
		return true
	}
	index, ok := a.chrome.index[id]
	if !ok || !a.chrome.present(index) {
		return false
	}
	if !a.chrome.isOpen(index) {
		a.reduceChrome(core.ToggleChrome(id))
	}
	return true
}
