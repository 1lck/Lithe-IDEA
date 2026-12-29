package workbench

import (
	"context"
	"fmt"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
)

// Only the New Project worker reads these translations. Core chooses the
// candidate paths and validates labels against the installed declaration.
func (a *App) projectGeneratorCatalog(ctx context.Context, request []core.ProjectGeneratorPlugin, plugins []pluginservice.GeneratorPlugin, language string) (core.ProjectGeneratorCatalog, error) {
	catalog, err := a.kernel.ProjectGeneratorCatalogOf(ctx, request, language)
	if err != nil {
		return core.ProjectGeneratorCatalog{}, err
	}
	found := false
	for _, report := range catalog.Localizations {
		i := report.PluginIndex
		if !report.ReadRequired || i < 0 || i >= len(plugins) || plugins[i].PluginID != report.PluginID || plugins[i].Path == "" {
			continue
		}
		files, unreadable, readErr := pluginsettings.ReadTranslations(ctx, plugins[i].Path, report.PluginSettingsLocalization)
		if ctx.Err() != nil {
			return core.ProjectGeneratorCatalog{}, ctx.Err()
		}
		if readErr != nil {
			a.backgroundFailedIn(ctx, "project_generator_localization", fmt.Errorf("%s: %w", report.PluginID, readErr))
			continue
		}
		for _, failure := range unreadable {
			a.backgroundFailedIn(ctx, "project_generator_localization", fmt.Errorf("%s %s: %w", report.PluginID, failure.Path, failure.Err))
		}
		if len(files) > 0 {
			request[i].Localizations = files
			found = true
		}
	}
	if !found {
		return catalog, nil
	}
	localized, err := a.kernel.ProjectGeneratorCatalogOf(ctx, request, language)
	if err != nil {
		if ctx.Err() != nil {
			return core.ProjectGeneratorCatalog{}, ctx.Err()
		}
		a.backgroundFailedIn(ctx, "project_generator_localization", err)
		return catalog, nil
	}
	for _, report := range localized.Localizations {
		for _, bad := range report.Rejected {
			a.backgroundFailedIn(ctx, "project_generator_localization", fmt.Errorf("%s %s: %s at %s", report.PluginID, bad.Path, bad.Error.Code, bad.Error.Field))
		}
	}
	return localized, nil
}
