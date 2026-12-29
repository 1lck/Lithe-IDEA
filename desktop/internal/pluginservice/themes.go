package pluginservice

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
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
