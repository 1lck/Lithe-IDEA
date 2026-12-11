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
)

// InstalledSnapshot owns the manifests read for one operation and the
// contribution catalog Core projected from them once. Its consumers share the
// read-only bytes and the catalog; discard the snapshot when the operation
// finishes and call ReadInstalled again after installation or enablement
// changes. It is not a service cache. Each file is bounded by MaxManifestBytes.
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
	selected, selectionErr := s.selectInstalled(ctx, entries, includeDisabled)
	if err := ctx.Err(); err != nil {
		return InstalledSnapshot{}, errors.Join(selectionErr, err)
	}
	snapshot := InstalledSnapshot{manifests: make([]installedManifest, 0, len(selected))}
	failures := []error{selectionErr}
	for _, entry := range selected {
		if err := ctx.Err(); err != nil {
			return InstalledSnapshot{}, errors.Join(append(failures, err)...)
		}
		manifest, err := ReadInstalledManifest(entry.Installed)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		snapshot.manifests = append(snapshot.manifests, installedManifest{entry: entry, manifest: manifest})
	}
	snapshot.catalog, snapshot.catalogErr = s.installedContributions(ctx, snapshot.manifests)
	return snapshot, errors.Join(failures...)
}

// installedContributions asks Core once for the contribution catalog of the read manifests. A
// manifest that is not JSON is sent as unreadable; one Core rejects contributes nothing. Both are
// named in the error, and the others still count.
func (s *Service) installedContributions(ctx context.Context, manifests []installedManifest) (core.InstalledContributions, error) {
	if len(manifests) == 0 {
		return core.InstalledContributions{}, nil
	}
	if s == nil || s.kernel == nil {
		return core.InstalledContributions{}, fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	var failures []error
	request := make([]core.InstalledPluginManifest, len(manifests))
	for index, installed := range manifests {
		request[index].PluginID = installed.entry.Installed.ID
		switch {
		case installed.manifest == nil:
		case !json.Valid(installed.manifest):
			// One malformed file must not fail the whole request. Decoding it again names the
			// syntax error.
			failures = append(failures, fmt.Errorf("decode installed manifest for %s@%s: %w: %w",
				installed.entry.Installed.ID, installed.entry.Installed.Version, ErrPackageRead,
				json.Unmarshal(installed.manifest, new(struct{}))))
		default:
			request[index].Manifest = installed.manifest
		}
	}
	catalog, err := s.kernel.InstalledContributionsOf(ctx, request)
	if err != nil {
		return core.InstalledContributions{}, errors.Join(append(failures, fmt.Errorf("project installed plugin contributions: %w", err))...)
	}
	for _, rejected := range catalog.Rejected {
		installed := manifests[rejected.Index].entry.Installed
		failures = append(failures, fmt.Errorf("%s@%s: %w: %w", installed.ID, installed.Version, ErrPackageRead, rejected.Err(installed.ID)))
	}
	return catalog, errors.Join(failures...)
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
	manifests := make([]installedManifest, len(entries))
	var failures []error
	for index, entry := range entries {
		manifests[index].entry = entry
		manifest, err := ReadInstalledManifest(entry.Installed)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		manifests[index].manifest = manifest
	}
	catalog, err := s.installedContributions(ctx, manifests)
	failures = append(failures, err)
	rows := make([]InstalledSummary, 0, len(entries))
	if len(catalog.Summaries) != len(entries) {
		for _, entry := range entries {
			rows = append(rows, InstalledSummary{Entry: entry, Summary: core.PluginSummary{PluginID: entry.Installed.ID}})
		}
		slices.SortStableFunc(rows, func(left, right InstalledSummary) int {
			return strings.Compare(left.Summary.PluginID, right.Summary.PluginID)
		})
		return rows, errors.Join(failures...)
	}
	for _, summary := range catalog.Summaries {
		rows = append(rows, InstalledSummary{Entry: entries[summary.PluginIndex], Summary: summary})
	}
	return rows, errors.Join(failures...)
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
	manifest, err := pluginpkg.ReadFile(installed.Path, []string{pluginpkg.ManifestFile}, MaxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("read installed manifest for %s@%s: %w: %w", installed.ID, installed.Version, ErrPackageRead, err)
	}
	return manifest, nil
}
