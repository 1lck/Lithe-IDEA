package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// DebugPlugin is one enabled plugin's debug-adapter declaration catalog.
// Core validates the manifest; this is only the presentation and launch data
// the host needs to start the declared adapter process.
type DebugPlugin struct {
	DisplayName string
	PluginID    string
	Version     string
	Directory   string
	Manifest    json.RawMessage
	Adapters    []DebugAdapterDeclaration
}

// DebugAdapterDeclaration is the subset of one `debugAdapters` entry the host
// uses to start an adapter and present it. Adapter behaviour stays in
// Core; the host never interprets DAP payloads.
type DebugAdapterDeclaration struct {
	ID          string
	DisplayName string
	AdapterID   string
	Transport   string
	// LaunchKind is used only to show transports this client can start. It is
	// empty for a tcpLanguageServer adapter, which has no process of its own.
	LaunchKind string
	// Requests are the DAP requests the adapter serves: "launch" and/or "attach".
	Requests []string
	// ConfigurationTypes are the imported launch.json types the adapter answers to.
	ConfigurationTypes []string
	// Endpoint names the language server and command a tcpLanguageServer adapter
	// asks for its loopback port. A tcpAnnounced adapter's endpoint describes the
	// output line its process prints; only Core reads it, from the launch plan.
	Endpoint DebugAdapterEndpoint
	// AcceptsConnection is true when the attach configuration binds a remote
	// host and port, so the host may offer the host-and-port form.
	AcceptsConnection bool
	// Features and Defaults are the adapter's `debugAdapters` 3 declarations as the
	// manifest has them; the launch plan carries the same ones to the debug engine.
	Features json.RawMessage
	Defaults json.RawMessage
}

// DebugAdapterEndpoint is the `launch.endpoint` of a tcpLanguageServer adapter.
type DebugAdapterEndpoint struct {
	LanguageID string
	Command    string
}

// Serves reports whether the adapter serves a DAP request. Core already applied the contract
// default, launch, to an adapter that names none.
func (d DebugAdapterDeclaration) Serves(request string) bool {
	return slices.Contains(d.Requests, request)
}

// DebugPlugins reads the newest enabled version of every plugin that declares
// debug adapters.
func (s *Service) DebugPlugins(ctx context.Context, entries []pluginmanager.Entry) ([]DebugPlugin, error) {
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	contributions, err := snapshot.DebugPlugins()
	return contributions, errors.Join(readErr, err)
}

// DebugPlugins lists the plugins whose debug adapters Core's contribution catalog holds.
func (snapshot InstalledSnapshot) DebugPlugins() ([]DebugPlugin, error) {
	var plugins []DebugPlugin
	for index, installed := range snapshot.manifests {
		declared := snapshot.contributions(index).DebugAdapters
		if len(declared) == 0 {
			continue
		}
		adapters := make([]DebugAdapterDeclaration, 0, len(declared))
		for _, adapter := range declared {
			declaration := DebugAdapterDeclaration{
				ID:                 adapter.ID,
				DisplayName:        adapter.DisplayName,
				AdapterID:          adapter.AdapterID,
				Transport:          adapter.Transport,
				LaunchKind:         adapter.LaunchKind,
				Requests:           adapter.Requests,
				ConfigurationTypes: adapter.ConfigurationTypes,
				AcceptsConnection:  adapter.AcceptsConnection,
				Features:           adapter.Features,
				Defaults:           adapter.Defaults,
			}
			if endpoint := adapter.Endpoint; endpoint != nil {
				declaration.Endpoint = DebugAdapterEndpoint(*endpoint)
			}
			adapters = append(adapters, declaration)
		}
		entry := installed.entry
		plugins = append(plugins, DebugPlugin{
			DisplayName: snapshot.contributions(index).Identity.DisplayName,
			PluginID:    entry.Installed.ID,
			Version:     entry.Installed.Version,
			Directory:   entry.Installed.Path,
			Manifest:    installed.manifest,
			Adapters:    adapters,
		})
	}
	return plugins, snapshot.catalogErr
}
