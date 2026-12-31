package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
)

// InstalledSnapshot owns the manifests read for one operation and the
// contribution catalog Core projected from them once. Its consumers share the
// read-only bytes and the catalog; discard the snapshot when the operation
// finishes and call ReadInstalled again after installation or enablement
// changes, with a fresh Manager.Installed inventory. It is not a service cache.
// Each file is bounded by MaxManifestBytes.
type InstalledSnapshot struct {
	manifests []installedManifest
	// catalog answers manifests index by index (plugins.installed.contributions). Its Plugins is
	// empty when the request failed.
	catalog core.InstalledContributions
	// catalogErr names the manifests Core rejected, or the failed request. Every consumer
	// returns it beside its own result, as each once reported the manifests it could not decode.
	catalogErr error
}

type installedManifest struct {
	entry    pluginmanager.Entry
	manifest json.RawMessage
}

// ReadInstalled asks Core for the enabled versions once and reads each selected
// manifest once. A non-empty snapshot may accompany errors for other plugins.
// Report these shared errors once at the caller's operation boundary; individual
// consumers report only failures while reading their own contribution sections.
func (s *Service) ReadInstalled(ctx context.Context, entries []pluginmanager.Entry) (InstalledSnapshot, error) {
	return s.readInstalled(ctx, entries, false)
}

func (s *Service) readInstalled(ctx context.Context, entries []pluginmanager.Entry, includeDisabled bool) (InstalledSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return InstalledSnapshot{}, err
	}
	if s == nil || s.kernel == nil {
		return InstalledSnapshot{}, ErrAssembly
	}
	selected, selectionErr := s.selectInstalled(ctx, entries, includeDisabled)
	if err := ctx.Err(); err != nil {
		return InstalledSnapshot{}, errors.Join(selectionErr, err)
	}
	snapshot := InstalledSnapshot{manifests: make([]installedManifest, 0, len(selected))}
	captured := selected[:0]
	failures := []error{selectionErr}
	for _, entry := range selected {
		if err := ctx.Err(); err != nil {
			return InstalledSnapshot{}, errors.Join(append(failures, err)...)
		}
		entry = entry.Capture()
		manifest, err := entry.Manifest()
		if err != nil {
			failures = append(failures, err)
			continue
		}
		captured = append(captured, entry)
		snapshot.manifests = append(snapshot.manifests, installedManifest{entry: entry, manifest: manifest})
	}
	catalog, catalogErr, locErr := s.projectInstalledCatalog(ctx, captured)
	if ctx.Err() != nil {
		return InstalledSnapshot{}, errors.Join(append(failures, catalogErr, locErr, ctx.Err())...)
	}
	snapshot.catalog = catalog
	snapshot.catalogErr = catalogErr
	if locErr != nil {
		failures = append(failures, locErr)
	}
	return snapshot, errors.Join(failures...)
}

// projectInstalledCatalog asks Core for the installed contributions catalog using the current
// runtime UI language and packaged l10n/<language>.json files. It returns the catalog, Core's
// catalog error (for manifest rejections or failed requests), and any translation read or rejection
// errors so callers preserve partial results while reporting every rejected file.
func (s *Service) projectInstalledCatalog(ctx context.Context, entries []pluginmanager.Entry) (core.InstalledContributions, error, error) {
	language := s.runtimeLanguage()
	catalog, catalogErr := pluginmanager.ProjectWithLocalization(ctx, s.kernel, entries, language, nil)
	if language == "" || len(catalog.Localizations) == 0 {
		return catalog, catalogErr, nil
	}
	var failures []error
	localizations := make(map[int]map[string]string)
	anyFiles := false
	for _, report := range catalog.Localizations {
		if !report.ReadRequired || report.PluginIndex < 0 || report.PluginIndex >= len(entries) {
			continue
		}
		installed := entries[report.PluginIndex].Installed
		files, unreadable, readErr := pluginsettings.ReadTranslations(ctx, installed.Path, report.PluginSettingsLocalization)
		if readErr != nil {
			if ctx.Err() != nil {
				return core.InstalledContributions{}, nil, readErr
			}
			failures = append(failures, readErr)
			continue
		}
		for _, bad := range unreadable {
			failures = append(failures, fmt.Errorf("plugin %s@%s localization %s: %w", installed.ID, installed.Version, bad.Path, bad.Err))
		}
		localizations[report.PluginIndex] = files
		if len(files) > 0 {
			anyFiles = true
		}
	}
	if !anyFiles {
		return catalog, catalogErr, errors.Join(failures...)
	}
	localizedCatalog, localizedErr := pluginmanager.ProjectWithLocalization(ctx, s.kernel, entries, language, localizations)
	if localizedErr == nil || len(localizedCatalog.Plugins) == len(entries) {
		catalog = localizedCatalog
		catalogErr = localizedErr
		for _, report := range localizedCatalog.Localizations {
			for _, rejected := range report.Rejected {
				if rejected.Error.Field != "" {
					failures = append(failures, fmt.Errorf("plugin %s localization %s rejected: %s at %s: %s",
						report.PluginID, rejected.Path, rejected.Error.Code, rejected.Error.Field, rejected.Error.Message))
				} else {
					failures = append(failures, fmt.Errorf("plugin %s localization %s rejected: %s: %s",
						report.PluginID, rejected.Path, rejected.Error.Code, rejected.Error.Message))
				}
			}
		}
	} else {
		failures = append(failures, localizedErr)
	}
	return catalog, catalogErr, errors.Join(failures...)
}

// InstalledSummary is one row of the Installed tab: an installed package and what Core summarised
// from its manifest. Summary holds only the plugin ID when the manifest could not be read.
type InstalledSummary struct {
	Entry   pluginmanager.Entry
	Summary core.PluginSummary
}

// InstalledSummaries reads the manifest of every entry, disabled ones included, and returns the
// Installed tab rows in the order Core sorts them: by name, then by ID. Every entry gets a row, so
// the tab lists each package on disk; the error names the manifests that could not be read or that
// Core rejected. If Core cannot be asked at all, the rows carry only IDs, ordered by ID.
func (s *Service) InstalledSummaries(ctx context.Context, entries []pluginmanager.Entry) ([]InstalledSummary, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	var catalog core.InstalledContributions
	err := ErrAssembly
	if s != nil && s.kernel != nil {
		var catalogErr, locErr error
		catalog, catalogErr, locErr = s.projectInstalledCatalog(ctx, entries)
		err = errors.Join(catalogErr, locErr)
	}
	rows := make([]InstalledSummary, 0, len(entries))
	if len(catalog.Summaries) != len(entries) {
		for _, entry := range entries {
			rows = append(rows, InstalledSummary{Entry: entry, Summary: core.PluginSummary{PluginID: entry.Installed.ID}})
		}
		slices.SortStableFunc(rows, func(left, right InstalledSummary) int {
			return strings.Compare(left.Summary.PluginID, right.Summary.PluginID)
		})
		return rows, err
	}
	for _, summary := range catalog.Summaries {
		rows = append(rows, InstalledSummary{Entry: entries[summary.PluginIndex], Summary: summary})
	}
	return rows, err
}

// contributions is what the manifest at index contributes; empty when Core gave no catalog.
func (snapshot InstalledSnapshot) contributions(index int) core.PluginContributions {
	if index >= len(snapshot.catalog.Plugins) {
		return core.PluginContributions{}
	}
	return snapshot.catalog.Plugins[index]
}

// ReadInstalledManifest reads the manifest of a version already selected by
// the caller. Inventory can use it for disabled plugins too.
func ReadInstalledManifest(installed pluginpkg.Installed) (json.RawMessage, error) {
	return (pluginmanager.Entry{Installed: installed}).Manifest()
}

// declaration projects the exact bytes supplied by a standalone caller, such
// as installation before the package appears in the installed inventory.
func (s *Service) declaration(ctx context.Context, id string, manifest json.RawMessage) (core.PluginContributions, error) {
	if s == nil || s.kernel == nil {
		return core.PluginContributions{}, ErrAssembly
	}
	catalog, err := s.kernel.InstalledContributionsOf(ctx, []core.InstalledPluginManifest{{PluginID: id, Manifest: manifest}})
	if err != nil {
		return core.PluginContributions{}, err
	}
	if len(catalog.Rejected) > 0 {
		return core.PluginContributions{}, errors.Join(ErrPackageRead, catalog.Rejected[0].Err(id))
	}
	if len(catalog.Plugins) != 1 || catalog.Plugins[0].Identity.ID == "" {
		return core.PluginContributions{}, ErrPackageRead
	}
	return catalog.Plugins[0], nil
}
