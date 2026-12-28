package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/ui"
)

// Plugins add entries to the context menu of the files they name (ui.fileMenus, plan API-03): in
// the editor, on the file's tab and in the project tree. They follow the window's own entries, or
// take their place, and then the window's are in a submenu at the end, so none is ever lost. Core
// says which menus a file has. An entry calls a function of the plugin.

// fileMenuKernel is the Core that matches files with the menus of plugins.
type fileMenuKernel interface {
	ResolveFileMenus(ctx context.Context, path, place string, menus []core.FileMenuOffer) (core.FileMenuResolution, error)
}

// fileMenuState is what Core answered for the last file asked about. An open menu asks again with
// every paint.
type fileMenuState struct {
	generation  uint64
	path, place string
	resolution  core.FileMenuResolution
}

// setPluginFiles takes over what the enabled plugins declare for files.
func (a *App) setPluginFiles(editors []pluginservice.CustomEditor, menus []pluginservice.FileMenu) {
	a.pluginEditors, a.pluginFileMenus = editors, menus
	a.pluginFilesGeneration++
	a.closeStaleCustomEditors()
}

// fileMenusOf are the plugins' menus for the file at path where its context menu opens, and
// whether the first one takes the place of the window's entries.
func (a *App) fileMenusOf(p *project, place, path string) (menus []*pluginservice.FileMenu, replaces bool) {
	if len(a.pluginFileMenus) == 0 || !a.servesPluginFiles(p) || p.remote != nil {
		return nil, false
	}
	s, relative := &a.fileMenus, pluginFilePath(p, path)
	if s.generation != a.pluginFilesGeneration || s.path != relative || s.place != place {
		*s = fileMenuState{generation: a.pluginFilesGeneration, path: relative, place: place}
		if kernel, ok := a.kernel.(fileMenuKernel); ok {
			offers := make([]core.FileMenuOffer, len(a.pluginFileMenus))
			for i := range a.pluginFileMenus {
				offers[i] = a.pluginFileMenus[i].FileMenuOffer
			}
			ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
			defer cancel()
			resolution, err := kernel.ResolveFileMenus(ctx, relative, place, offers)
			if err != nil {
				a.backgroundFailed("plugin_file_menus", err)
			}
			s.resolution = resolution
		}
	}
	for _, id := range s.resolution.MenuIDs {
		if i := slices.IndexFunc(a.pluginFileMenus, func(menu pluginservice.FileMenu) bool { return menu.ID == id }); i >= 0 {
			menus = append(menus, &a.pluginFileMenus[i])
		}
	}
	return menus, s.resolution.Replaces
}

// withFileMenus declares the context menu of the file at path: the entries host declares and those
// of the plugins.
func (a *App) withFileMenus(p *project, place, path string, menu *ui.MenuItems, host func(*ui.MenuItems)) {
	menus, replaces := a.fileMenusOf(p, place, path)
	if !replaces {
		host(menu)
	} else {
		menu.WidthRange(220, 300)
	}
	for i, contributed := range menus {
		if i > 0 || !replaces {
			menu.Separator()
		}
		a.fileMenuItems(p, place, path, contributed, contributed.Items, menu)
	}
	if replaces {
		menu.Separator()
		menu.Sub(i18n.Shared(a.language(), "desktop.fileMenu.host"), host)
	}
}

func (a *App) fileMenuItems(p *project, place, path string, contributed *pluginservice.FileMenu, items []pluginservice.FileMenuItem, menu *ui.MenuItems) {
	for i, item := range items {
		if item.SeparatorBefore && i > 0 {
			menu.Separator()
		}
		var entry ui.MenuItem
		if len(item.Items) > 0 {
			entry = menu.Sub(item.Title, func(sub *ui.MenuItems) { a.fileMenuItems(p, place, path, contributed, item.Items, sub) })
		} else {
			entry = menu.Item(item.Title)
		}
		if icon := a.pluginPackageIcon(contributed.PluginID, item.Icon); icon != nil {
			entry = entry.Icon(*icon)
		} else if item.IconHost != "" {
			entry = entry.Icon(*pluginToolIcon(item.IconHost))
		}
		if len(item.Items) == 0 && entry.Clicked() {
			chosen := *contributed
			ui.After(func() { a.runFileMenuItem(p, place, path, chosen, item) })
		}
	}
}

// runFileMenuItem calls the function behind item. What it answers changes nothing here: the plugin
// does its work through the plugin services. Only a failure is shown.
func (a *App) runFileMenuItem(p *project, place, path string, menu pluginservice.FileMenu, item pluginservice.FileMenuItem) {
	a.performed("plugin.fileMenu.run", surfaceContextMenu)
	request := pluginservice.FileMenuRequest{Place: place, Language: a.language().Code()}
	if d := p.docs.byPath(path); d != nil {
		document := editedDocument(p, d)
		request.Document = &document
	}
	plugins, root := a.plugins, p.root
	inside, _ := projectRelative(p.root, path)
	a.background(p, 0, func(ctx context.Context) func(*App) {
		err := plugins.RunFileMenuItem(ctx, menu, item, root, inside, request)
		// log-exempt: 用户取消：项目关闭时取消的调用不是失败。
		if err == nil || errors.Is(err, context.Canceled) {
			return nil
		}
		return func(a *App) {
			a.operationFailed("plugin_file_menu", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.fileMenu.failed", map[string]string{"title": item.Title, "reason": functionFailure(err)}))
		}
	})
}

// functionFailure is why a plugin's function failed: its own words for the user when it gave any.
func functionFailure(err error) string {
	var function *pluginservice.FunctionError
	if errors.As(err, &function) && strings.TrimSpace(function.Message) != "" {
		return strings.TrimSpace(function.Message)
	}
	return err.Error()
}
