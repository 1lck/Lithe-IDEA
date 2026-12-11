package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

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
// manifest that fails JSON transport validation is sent as unreadable; one Core rejects
// contributes nothing. Both are named in the error, and the others still count.
func (s *Service) installedContributions(ctx context.Context, manifests []installedManifest) (core.InstalledContributions, error) {
	if len(manifests) == 0 {
		return core.InstalledContributions{}, nil
	}
	if s == nil || s.kernel == nil {
		return core.InstalledContributions{}, fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	var failures []error
	request := make([]core.InstalledPluginManifest, len(manifests))
	nonNilManifests := 0
	for index, installed := range manifests {
		request[index].PluginID = installed.entry.Installed.ID
		if installed.manifest == nil {
			continue
		}
		if err := validateCoreManifestJSON(installed.manifest); err != nil {
			// One malformed file must not fail the whole request.
			failures = append(failures, fmt.Errorf("decode installed manifest for %s@%s: %w: %w",
				installed.entry.Installed.ID, installed.entry.Installed.Version, ErrPackageRead, err))
			continue
		}
		request[index].Manifest = installed.manifest
		nonNilManifests++
	}
	catalog, err := s.kernel.InstalledContributionsOf(ctx, request)
	if err != nil && ctx.Err() == nil && nonNilManifests > 1 && isCoreInvalidRequest(err) {
		// Isolate any manifest that passed Go JSON checks but was rejected by Core's JSON parser
		// (for example, excessive nesting depth) so healthy plugins keep their contributions.
		healthyOK := 0
		var poisoned []int
		for index := range request {
			if request[index].Manifest == nil {
				continue
			}
			_, probeErr := s.kernel.InstalledContributionsOf(ctx, []core.InstalledPluginManifest{request[index]})
			if ctx.Err() != nil {
				return core.InstalledContributions{}, errors.Join(append(failures, ctx.Err())...)
			}
			if probeErr == nil {
				healthyOK++
				continue
			}
			if isCoreInvalidRequest(probeErr) {
				poisoned = append(poisoned, index)
				installed := manifests[index].entry.Installed
				failures = append(failures, fmt.Errorf("decode installed manifest for %s@%s: %w: %w",
					installed.ID, installed.Version, ErrPackageRead, probeErr))
			}
		}
		if healthyOK > 0 && len(poisoned) > 0 {
			for _, index := range poisoned {
				request[index].Manifest = nil
			}
			catalog, err = s.kernel.InstalledContributionsOf(ctx, request)
		}
	}
	if err != nil {
		return core.InstalledContributions{}, errors.Join(append(failures, fmt.Errorf("project installed plugin contributions: %w", err))...)
	}
	for _, rejected := range catalog.Rejected {
		installed := manifests[rejected.Index].entry.Installed
		failures = append(failures, fmt.Errorf("%s@%s: %w: %w", installed.ID, installed.Version, ErrPackageRead, rejected.Err(installed.ID)))
	}
	return catalog, errors.Join(failures...)
}

func isCoreInvalidRequest(err error) bool {
	var coreErr *core.Error
	return errors.As(err, &coreErr) && coreErr.Code == core.CodeInvalidRequest
}

// validateCoreManifestJSON rejects invalid JSON, invalid UTF-8, and unpaired UTF-16 surrogate
// escapes that Go's json.Valid accepts but Rust's serde_json rejects at the outer request boundary.
func validateCoreManifestJSON(raw json.RawMessage) error {
	if !json.Valid(raw) {
		return json.Unmarshal(raw, new(struct{}))
	}
	if !utf8.Valid(raw) {
		return errors.New("manifest is not valid UTF-8")
	}
	inString := false
	for i := 0; i < len(raw); {
		if !inString {
			if raw[i] == '"' {
				inString = true
			}
			i++
			continue
		}
		switch raw[i] {
		case '"':
			inString = false
			i++
		case '\\':
			if i+1 >= len(raw) {
				i++
				continue
			}
			if raw[i+1] != 'u' {
				i += 2
				continue
			}
			if i+6 > len(raw) {
				return errors.New("invalid Unicode escape")
			}
			r, ok := parseHex4(raw[i+2 : i+6])
			if !ok {
				return errors.New("invalid Unicode escape")
			}
			if 0xD800 <= r && r <= 0xDBFF {
				if i+12 <= len(raw) && raw[i+6] == '\\' && raw[i+7] == 'u' {
					if low, ok := parseHex4(raw[i+8 : i+12]); ok && 0xDC00 <= low && low <= 0xDFFF {
						i += 12
						continue
					}
				}
				return fmt.Errorf("invalid Unicode escape: unpaired high surrogate \\u%04X", r)
			}
			if 0xDC00 <= r && r <= 0xDFFF {
				return fmt.Errorf("invalid Unicode escape: unpaired low surrogate \\u%04X", r)
			}
			i += 6
		default:
			i++
		}
	}
	return nil
}

func parseHex4(b []byte) (uint16, bool) {
	if len(b) != 4 {
		return 0, false
	}
	var out uint16
	for _, c := range b {
		out <<= 4
		switch {
		case '0' <= c && c <= '9':
			out |= uint16(c - '0')
		case 'a' <= c && c <= 'f':
			out |= uint16(c-'a') + 10
		case 'A' <= c && c <= 'F':
			out |= uint16(c-'A') + 10
		default:
			return 0, false
		}
	}
	return out, true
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
