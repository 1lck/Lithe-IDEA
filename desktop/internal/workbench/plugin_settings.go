package workbench

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
)

// loadPluginPreferenceSources supplies one operation's real native layers to
// Core. It runs on the operation worker with a kernel captured on the window
// thread; it never reads a.kernel in the background or reads files on the window thread.
func (a *App) loadPluginPreferenceSources(ctx context.Context, kernel Kernel, manifest json.RawMessage, workspace string) (core.PluginSettingsState, error) {
	if kernel == nil {
		return core.PluginSettingsState{}, errors.New("plugin settings kernel is unavailable")
	}
	if binding := core.RemoteWorkspaceOf(ctx); binding != nil {
		connection := binding.CapturedConnection(ctx)
		if !connection.IsCurrent() {
			return core.PluginSettingsState{}, &core.Error{Code: core.CodeConnectionClosed, Message: "The workspace connection changed."}
		}
		if a.plugins == nil {
			return core.PluginSettingsState{}, pluginservice.ErrAssembly
		}
		return a.plugins.ReadWorkspacePluginSettings(ctx, manifest, workspace, connection)
	}
	root := ""
	if a.store != nil {
		root = a.store.Dir()
	}
	snapshot, err := pluginsettings.New(kernel, root).Load(ctx, manifest, workspace)
	return snapshot.State, err
}
