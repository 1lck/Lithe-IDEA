package workbench

import (
	"context"
	"io"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginwindow"
)

// The windows plugins declare under ui.windows (plan API-13) are windows of the application, as
// the log window is: the first workbench makes their controller and every project tab shares it.
// The backend that draws one runs in the tab the window was opened from.

// pluginWindowTab is a project tab whose plugin backends draw such windows.
type pluginWindowTab struct{ app *App }

var _ pluginwindow.Backend = pluginWindowTab{}

func (t pluginWindowTab) OpenProcessView(ctx context.Context, request pluginservice.ProcessViewRequest) (io.ReadWriteCloser, error) {
	return t.app.openProcessView(ctx, request)
}

func (t pluginWindowTab) Restart(pluginID string) {
	t.app.performedIn(context.Background(), "plugin.window.restart", surfaceButton)
	t.app.plugins.Host.Stop(pluginID)
}

func (a *App) newPluginWindows() *pluginwindow.Controller {
	return pluginwindow.NewController(pluginwindow.Options{
		Language:   func() i18n.Language { return i18n.Language(a.shared.language.Load()) },
		Look:       a.pluginWindowLook(),
		Store:      a.store,
		ViewFailed: func(ctx context.Context, err error) { a.viewCallFailed(ctx, processViewOperation, err) },
		Failed:     func(operation string, err error) { a.backgroundFailedIn(context.Background(), operation, err) },
	})
}

// pluginWindowLook returns what the windows are painted with: the look of the workbench without
// its background image, made anew only when the theme or a font changed.
func (a *App) pluginWindowLook() func() *pluginwindow.Look {
	var (
		mu       sync.Mutex
		snapshot *appearance.Snapshot
		dark     bool
		font     *pluginview.ProcessFont
		own      *pluginview.ProcessInterfaceFont
		look     *pluginwindow.Look
	)
	return func() *pluginwindow.Look {
		mu.Lock()
		defer mu.Unlock()
		nextDark := a.shared.dark.Load()
		next := a.themes.published.Load().Look(nextDark)
		nextFont, nextOwn := a.shared.editorFont.Load(), pluginInterfaceFont.Load()
		if look != nil && next == snapshot && nextDark == dark && nextFont == font && nextOwn == own {
			return look
		}
		theme, colors := nativeLook(nextDark)
		if next != nil {
			theme, colors = applyThemeSnapshot(theme, colors, next)
		}
		snapshot, dark, font, own = next, nextDark, nextFont, nextOwn
		look = &pluginwindow.Look{
			Theme: theme, Palette: viewPalette(theme, colors), Background: colors.Editor, TitleBar: colors.Chrome,
			Plugin: a.processTheme(next),
		}
		return look
	}
}

// setPluginWindows takes the windows of the enabled plugins, and closes those that are gone.
func (a *App) setPluginWindows(declared []pluginservice.ApplicationWindow) {
	a.pluginWindowList = declared
	if a.pluginWindows != nil {
		a.pluginWindows.Retain(declared)
	}
}

// pluginWindow is a declared window by the plugin and its ID, nil when no enabled plugin has it.
func (a *App) pluginWindow(pluginID, windowID string) *pluginservice.ApplicationWindow {
	for index := range a.pluginWindowList {
		if declared := &a.pluginWindowList[index]; declared.PluginID == pluginID && declared.ID == windowID {
			return declared
		}
	}
	return nil
}

// openPluginWindow opens a declared window, or raises it. It runs from the queue drained in
// OnWake, because a window cannot open while this one paints.
func (a *App) openPluginWindow(declared pluginservice.ApplicationWindow) {
	a.post(func(a *App) {
		if err := a.openPluginWindowNow(declared); err != nil {
			a.operationFailed("plugin_window_open", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.processView.failed", map[string]string{"title": declared.Title, "reason": err.Error()}))
		}
	})
}

func (a *App) openPluginWindowNow(declared pluginservice.ApplicationWindow) error {
	if a.pluginWindowOpen != nil {
		return a.pluginWindowOpen(declared)
	}
	if a.application == nil || a.pluginWindows == nil {
		return hostError(pluginservice.CodeUnavailable, "This window cannot open other windows.")
	}
	return a.pluginWindows.Open(a.application, declared, pluginWindowTab{a})
}

// movePluginWindows reconnects the windows this tab's backends drew, which ended with its project:
// through a tab whose project is open, or without a project through this one.
func (a *App) movePluginWindows() {
	s := a.sessions
	if a.pluginWindows == nil || s == nil || s.closing {
		return
	}
	to := a
	if s.active != a && s.active.project != nil {
		to = s.active
	} else {
		for _, tab := range s.list {
			if tab != a && tab.project != nil {
				to = tab
				break
			}
		}
	}
	a.pluginWindows.Move(pluginWindowTab{a}, pluginWindowTab{to})
}

// ShowPluginToolWindow opens a tool window for a plugin that asked (window/showView), in the tab
// of its workspace, and brings both to the user.
func (w pluginWorkbench) ShowPluginToolWindow(ctx context.Context, root, pluginID, windowID string) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		if _, err := a.projectAt(root); err != nil {
			return struct{}{}, err
		}
		if a.pluginToolWindow(pluginID, windowID) == nil || !a.openPluginToolWindow(pluginItemPrefix+windowID) {
			return struct{}{}, hostError(pluginservice.CodeNotFound, "The workspace does not show that window.")
		}
		if a.sessions != nil {
			a.sessions.activate(a)
		}
		a.showMainWindow()
		return struct{}{}, nil
	})
	return err
}

// ShowPluginWindow opens a window of the application for a plugin that asked (window/showView).
func (w pluginWorkbench) ShowPluginWindow(ctx context.Context, pluginID, windowID string) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		declared := a.pluginWindow(pluginID, windowID)
		if declared == nil {
			return struct{}{}, hostError(pluginservice.CodeNotFound, "The plugin does not declare that window.")
		}
		return struct{}{}, a.openPluginWindowNow(*declared)
	})
	return err
}
