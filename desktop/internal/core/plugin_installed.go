package core

import (
	"context"
	"encoding/json"
)

// InstalledPluginFact is native identity and enablement, without filesystem paths.
type InstalledPluginFact struct {
	PluginID string `json:"pluginID"`
	Version  string `json:"version"`
	Enabled  bool   `json:"enabled"`
	// PluginExtensions is the section PluginContributions reports for the same package.
	PluginExtensions json.RawMessage `json:"pluginExtensions,omitempty"`
}

// Codes of an UnmetDependency.
const (
	// PluginDependencyMissing: no installed plugin offers the extension point.
	PluginDependencyMissing = "plugin.dependency.missing"
	// PluginDependencyDisabled: the plugin that offers it is switched off.
	PluginDependencyDisabled = "plugin.dependency.disabled"
	// PluginDependencyVersion: the installed plugins offer it in other versions only.
	PluginDependencyVersion = "plugin.dependency.versionMismatch"
	// PluginDependencyBlocked: the plugin that offers it lacks a dependency itself.
	PluginDependencyBlocked = "plugin.dependency.blocked"
)

// UnmetDependency is an extension point of another plugin that an enabled plugin extends and no
// running plugin offers. ProviderName is the plugin the user is told about.
type UnmetDependency struct {
	Code         string `json:"code"`
	Point        string `json:"point"`
	Version      int    `json:"version"`
	ProviderID   string `json:"providerID"`
	ProviderName string `json:"providerName"`
	Message      string `json:"message"`
}

// UnmetDependencyRecord names the record of the plugin that lacks the dependency.
type UnmetDependencyRecord struct {
	Index int `json:"index"`
	UnmetDependency
}

// InstalledPluginRejection identifies a malformed input record by its native index.
type InstalledPluginRejection struct {
	Index int    `json:"index"`
	Code  string `json:"code"`
}

// InstalledPluginSelection keeps healthy plugins available alongside diagnostics.
type InstalledPluginSelection struct {
	Selected []int                      `json:"selected"`
	Rejected []InstalledPluginRejection `json:"rejected"`
	// Unmet says why enabled plugins may not run. They are selected only when disabled plugins
	// are listed too.
	Unmet          []UnmetDependencyRecord `json:"unmetDependencies"`
	MaximumEntries int                     `json:"maximumEntries"`
}

// SelectInstalledPluginVersions delegates numeric version choice and enablement
// to Core. The native owner maps indices back to its own file records.
func (c *Client) SelectInstalledPluginVersions(ctx context.Context, entries []InstalledPluginFact, includeDisabled bool) (InstalledPluginSelection, error) {
	const command = "plugins.installed.select"
	if entries == nil {
		entries = []InstalledPluginFact{}
	}
	var result InstalledPluginSelection
	if err := c.Execute(ctx, command, struct {
		Entries         []InstalledPluginFact `json:"entries"`
		IncludeDisabled bool                  `json:"includeDisabled"`
	}{entries, includeDisabled}, &result); err != nil {
		return InstalledPluginSelection{}, err
	}
	seen := make(map[int]bool, len(result.Selected))
	for _, index := range result.Selected {
		if index < 0 || index >= len(entries) || seen[index] {
			return InstalledPluginSelection{}, newParseError(command, "invalid selected record index", "")
		}
		seen[index] = true
	}
	for _, rejected := range result.Rejected {
		if rejected.Index < 0 || rejected.Index >= len(entries) || rejected.Code == "" {
			return InstalledPluginSelection{}, newParseError(command, "invalid rejected record index", "")
		}
	}
	for _, unmet := range result.Unmet {
		if unmet.Index < 0 || unmet.Index >= len(entries) || unmet.Code == "" {
			return InstalledPluginSelection{}, newParseError(command, "invalid unmet dependency index", "")
		}
	}
	return result, nil
}
