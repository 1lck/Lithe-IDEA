package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// This file finds the tools a plugin requires. They resolve through the toolchain layers every
// run uses. Discovery's command candidates also look in the directories the host installed the
// plugin's commands into (API-23 command installers), so a tool installed with the plugin's
// installer is found without being on PATH.

// resolvePluginTool answers a backend's tools/resolve for the workspace root, "" for the choices
// of this machine.
func (a *App) resolvePluginTool(ctx context.Context, pluginID, root, tool string) (pluginservice.ToolInstallation, error) {
	selection, err := a.resolvePluginToolSelection(ctx, root, pluginID, tool)
	if err != nil {
		return pluginservice.ToolInstallation{}, err
	}
	resolved := pluginservice.ToolInstallation{
		Executable: selection.Executable, Version: selection.Version, Environment: applyToolchainSelection(nil, selection),
	}
	if selection.Home != nil {
		resolved.Home = *selection.Home
	}
	return resolved, nil
}

// resolvePluginToolSelection is the installation of a tool of plugin pluginID, with what the
// resolution learned about it, such as its version.
func (a *App) resolvePluginToolSelection(ctx context.Context, root, pluginID, tool string) (core.ToolchainSelection, error) {
	if a.toolchainResolve != nil {
		return a.resolveToolchainSelection(ctx, root, ".", tool, "")
	}
	manifests, _, err := a.usableToolchainManifests(ctx, "toolchain_plugin_discovery")
	if err != nil {
		return core.ToolchainSelection{}, err
	}
	options := a.toolchainOptions(root)
	options.Lookup = pluginCommandLookup(a.installedCommands(), pluginID)
	return toolchain.Resolve(ctx, a.kernel, root, ".", tool, "", nil, manifests, options)
}

// pluginCommandLookup is discovery's command lookup for a tool of plugin pluginID: PATH first,
// then the directories the plugin's commands were installed into. A hit outside PATH is
// canonical, as a PATH hit is, so it matches the tool definition's layouts.
func pluginCommandLookup(store *pluginhost.CommandStore, pluginID string) toolchain.LookupFunc {
	if store == nil {
		return toolchain.LookupCommand
	}
	lookup := store.Lookup(pluginID, toolchain.LookupCommand)
	return func(command string) (string, error) {
		path, err := lookup(command)
		if err != nil {
			return "", err
		}
		return toolchain.CanonicalPath(path)
	}
}
