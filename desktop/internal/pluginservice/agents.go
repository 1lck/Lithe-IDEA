package pluginservice

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
)

// agentHostMethods are the API-45 backend methods Core answers itself: write and report for a
// plugin with agents.native, usage for agents.usage.read. The host never receives them; it only
// lets a backend's start request advertise them.
var agentHostMethods = []string{
	pluginhost.MethodPrefix + "agents/write",
	pluginhost.MethodPrefix + "agents/report",
	pluginhost.MethodPrefix + "agents/usage",
}

// ErrAgentNotActivating reports an agent of a stopped backend whose manifest does not list
// onAgent:<agentID>, so using the agent must not start the backend.
var ErrAgentNotActivating = errors.New("the plugin's backend is stopped and does not activate on this agent")

// AgentPlugin is an enabled plugin that takes part in API-45: it declares agents or reads their
// usage.
type AgentPlugin struct {
	PluginID string
	// DisplayName is the manifest's name of the plugin.
	DisplayName string
	// Manifest is the installed manifest, passed to agents.configure as it is.
	Manifest json.RawMessage
	// Permissions are the permissions the manifest asks for; installing the plugin approved all
	// of them except agents.sessions.read, which the user grants per plugin in the settings.
	Permissions []string
	// Agents are the IDs of the agents the manifest declares.
	Agents []string
	// SessionRoots are the candidate session directories the agents declare, as written in the
	// manifest (${userHome} and ${env:NAME} unexpanded), for the consent the user gives.
	SessionRoots []string
	// Package is the installed package directory, read only; the agents' package icons are read
	// from it.
	Package string
	// Icons are the package icons the agents declare, by agent ID.
	Icons map[string]pluginicons.Declaration
}

// AgentPlugins lists the plugins Core's catalog found taking part in API-45, sorted by plugin ID.
func (snapshot InstalledSnapshot) AgentPlugins() ([]AgentPlugin, error) {
	var plugins []AgentPlugin
	for _, declared := range snapshot.catalog.AgentPlugins {
		installed := snapshot.manifests[declared.PluginIndex]
		var icons map[string]pluginicons.Declaration
		if len(declared.Icons) > 0 {
			icons = make(map[string]pluginicons.Declaration, len(declared.Icons))
			for agentID, icon := range declared.Icons {
				icons[agentID] = pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}
			}
		}
		plugins = append(plugins, AgentPlugin{
			PluginID:     declared.PluginID,
			DisplayName:  declared.DisplayName,
			Manifest:     installed.manifest,
			Permissions:  declared.Permissions,
			Agents:       declared.Agents,
			SessionRoots: declared.SessionRoots,
			Package:      installed.entry.Installed.Path,
			Icons:        icons,
		})
	}
	return plugins, snapshot.catalogErr
}

// EnsureAgentBackend starts the backend of a plugin whose agent the user is about to use and
// waits until it registered its functions, so Core can call its launch, scan and read
// functions. A stopped backend whose manifest does not activate on onAgent:<agentID> is not
// started.
func (s *Service) EnsureAgentBackend(ctx context.Context, pluginID, agentID string) error {
	if s == nil || s.Host == nil {
		return ErrBackendUnavailable
	}
	if s.Host.Running(pluginID) == nil {
		manifest, err := s.installedManifest(ctx, pluginID)
		if err != nil {
			return err
		}
		if !declaresBackend(manifest) || !declaredActivation(manifest, "onAgent:"+agentID) {
			return ErrAgentNotActivating
		}
	}
	_, err := s.Host.Functions(ctx, pluginID)
	return err
}
