package pluginservice

import (
	"context"
	"errors"
	"fmt"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// CurrentInstalled returns Core's current version per plugin, including disabled
// plugins for settings and inventory. A non-nil result may accompany diagnostics.
func (s *Service) CurrentInstalled(ctx context.Context) ([]pluginmanager.Entry, error) {
	if s == nil || s.Manager == nil {
		return nil, ErrAssembly
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		return nil, err
	}
	return s.selectInstalled(ctx, entries, true)
}

// selectInstalled asks Core for the version of each plugin in use. Every start of a plugin goes
// through it, so a plugin that lacks a plugin it depends on is left out here, or, with
// includeDisabled, returned with the reason in Entry.Unmet.
func (s *Service) selectInstalled(ctx context.Context, entries []pluginmanager.Entry, includeDisabled bool) ([]pluginmanager.Entry, error) {
	if s == nil || s.kernel == nil {
		return nil, ErrAssembly
	}
	facts := make([]core.InstalledPluginFact, len(entries))
	for index, entry := range entries {
		// A package that cannot be read declares nothing; its readers report why.
		declared, _ := entry.Contributions()
		facts[index] = core.InstalledPluginFact{
			PluginID:         entry.Installed.ID,
			Version:          entry.Installed.Version,
			Enabled:          entry.Enabled,
			PluginExtensions: declared.PluginExtensions,
		}
	}
	selection, err := s.kernel.SelectInstalledPluginVersions(ctx, facts, includeDisabled)
	if err != nil {
		return nil, err
	}
	selected := make([]pluginmanager.Entry, 0, len(selection.Selected))
	unmet := make(map[int][]core.UnmetDependency)
	for _, dependency := range selection.Unmet {
		unmet[dependency.Index] = append(unmet[dependency.Index], dependency.UnmetDependency)
	}
	for _, index := range selection.Selected {
		entry := entries[index]
		entry.Unmet = unmet[index]
		selected = append(selected, entry)
	}
	var rejected []error
	for _, failure := range selection.Rejected {
		entry := entries[failure.Index]
		rejected = append(rejected, fmt.Errorf("plugin %s version %s: %s", entry.Installed.ID, entry.Installed.Version, failure.Code))
	}
	return selected, errors.Join(rejected...)
}
