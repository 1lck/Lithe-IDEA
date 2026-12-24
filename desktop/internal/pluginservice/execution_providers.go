package pluginservice

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// ExecutionProvider is one enabled plugin's declarative run/test provider for a
// language. Core validates and expands every command plan; this holds the
// validated manifest and lightweight presentation metadata so the workbench can
// route Run on Current File and Tests discovery without decoding manifest rules.
type ExecutionProvider struct {
	PluginID       string
	Version        string
	Directory      string
	Manifest       json.RawMessage
	LanguageID     string
	HasRun         bool
	HasTest        bool
	FrameworkID    string
	WorkspaceLabel string
}

// ExecutionProviders reads the newest enabled version of every plugin that
// declares executionProviders. A broken manifest is reported without hiding the
// others.
func (s *Service) ExecutionProviders(ctx context.Context, entries []pluginmanager.Entry) ([]ExecutionProvider, error) {
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	providers, err := snapshot.ExecutionProviders()
	return providers, errors.Join(readErr, err)
}

// ExecutionProviders extracts declarative run/test providers from manifests that
// Core accepted in snapshot.catalog. Manifests Core rejected are skipped so
// unvalidated rules never reach execution planning.
func (snapshot InstalledSnapshot) ExecutionProviders() ([]ExecutionProvider, error) {
	if len(snapshot.manifests) == 0 {
		return nil, snapshot.catalogErr
	}
	if len(snapshot.catalog.Plugins) == 0 {
		return nil, snapshot.catalogErr
	}
	rejected := make(map[int]bool, len(snapshot.catalog.Rejected))
	for _, entry := range snapshot.catalog.Rejected {
		rejected[entry.Index] = true
	}
	var providers []ExecutionProvider
	var decodeErrs []error
	for index, installed := range snapshot.manifests {
		if rejected[index] || index >= len(snapshot.catalog.Plugins) {
			continue
		}
		if snapshot.catalog.Plugins[index].Identity.ID == "" {
			continue
		}
		var decoded struct {
			ExecutionProviders []struct {
				LanguageID string          `json:"languageID"`
				Run        json.RawMessage `json:"run"`
				Test       *struct {
					FrameworkID    string `json:"frameworkID"`
					WorkspaceLabel string `json:"workspaceLabel"`
				} `json:"test"`
			} `json:"executionProviders"`
		}
		if err := json.Unmarshal(installed.manifest, &decoded); err != nil {
			decodeErrs = append(decodeErrs, err)
			continue
		}
		entry := installed.entry
		for _, item := range decoded.ExecutionProviders {
			hasRun := len(item.Run) > 0 && string(item.Run) != "null"
			hasTest := item.Test != nil
			if item.LanguageID == "" || (!hasRun && !hasTest) {
				continue
			}
			provider := ExecutionProvider{
				PluginID:   entry.Installed.ID,
				Version:    entry.Installed.Version,
				Directory:  entry.Installed.Path,
				Manifest:   installed.manifest,
				LanguageID: item.LanguageID,
				HasRun:     hasRun,
				HasTest:    hasTest,
			}
			if item.Test != nil {
				provider.FrameworkID = item.Test.FrameworkID
				provider.WorkspaceLabel = item.Test.WorkspaceLabel
			}
			providers = append(providers, provider)
		}
	}
	return providers, errors.Join(append([]error{snapshot.catalogErr}, decodeErrs...)...)
}
