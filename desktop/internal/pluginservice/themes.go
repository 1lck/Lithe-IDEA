package pluginservice

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// Themes reuses the selected, enabled versions projected by Core. A package
// with a rejected manifest has no contributions in this catalog.
func (snapshot InstalledSnapshot) Themes() []core.ThemePlugin {
	var sources []core.ThemePlugin
	for _, plugin := range snapshot.catalog.Plugins {
		if len(plugin.Contributes) > 0 {
			sources = append(sources, core.ThemePlugin{PluginID: plugin.Identity.ID, Contributes: plugin.Contributes})
		}
	}
	return sources
}

// ReadThemes lets CLI queries observe exactly the same plugin declarations
// without assembling services, starting a backend, or running the startup sweep.
func ReadThemes(ctx context.Context, kernel Kernel, preferences *store.Store, root string) ([]core.ThemePlugin, error) {
	manager := pluginmanager.New(kernel, root, plugintrust.New(preferences), pluginstate.New(preferences))
	entries, err := manager.Installed()
	if err != nil {
		return nil, err
	}
	service := &Service{kernel: kernel}
	snapshot, err := service.ReadInstalled(ctx, entries)
	return snapshot.Themes(), errors.Join(err, snapshot.catalogErr)
}

// ThemeWindow is a window that offers themes a running plugin registers. A window without it does
// not implement themes/register.
type ThemeWindow interface {
	// RegisterThemes makes the themes selectable until withdraw is called, from any goroutine.
	RegisterThemes(ctx context.Context, themes core.ThemePlugin) (withdraw func(), err error)
}

// maxThemeRegistrations is how many registrations one backend session keeps.
const maxThemeRegistrations = 4

// registerThemes offers themes a backend made, in the form of the ones a manifest contributes. Core
// checked them with the same rules.
func (s *Service) registerThemes(ctx context.Context, caller pluginhost.Caller, workspace WorkspaceContext, themes json.RawMessage) (string, *pluginhost.Failure) {
	window, ok := s.workbench.(ThemeWindow)
	if !ok {
		return "", failure(pluginhost.CodeHostFailure, "This window does not offer themes.")
	}
	contributes := mustMarshal(map[string]json.RawMessage{"themes": themes})
	withdraw, err := window.RegisterThemes(ctx, core.ThemePlugin{PluginID: caller.PluginID, Contributes: contributes})
	if err != nil {
		return "", hostFailureOf(err)
	}
	id := s.resources.register(caller, workspace.ContextID, withdraw, maxThemeRegistrations, themePool, false)
	if id == "" {
		withdraw()
		return "", failure(CodeLimitExceeded, "The backend already holds 4 theme registrations.")
	}
	return id, nil
}
