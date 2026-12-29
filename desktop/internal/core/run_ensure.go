package core

import (
	"context"
	"encoding/json"
)

// RunEnsurePluginConfigurationRequest is a `runConfig.ensurePluginConfiguration`
// request serving `lithe/host/run/ensureConfiguration` (API-29).
type RunEnsurePluginConfigurationRequest struct {
	Root                     string                     `json:"root"`
	PluginID                 string                     `json:"pluginID"`
	BuildSystemID            string                     `json:"buildSystemID,omitempty"`
	Type                     string                     `json:"type"`
	Name                     string                     `json:"name,omitempty"`
	Cwd                      string                     `json:"cwd,omitempty"`
	Values                   map[string]json.RawMessage `json:"values,omitempty"`
	MatchFields              []string                   `json:"matchFields,omitempty"`
	PreferredConfigurationID string                     `json:"preferredConfigurationId,omitempty"`
	Start                    string                     `json:"start,omitempty"`
	Plugins                  []RunInstalledPlugin       `json:"plugins,omitempty"`
	RunTypePlugins           *RunTypePlugins            `json:"runTypePlugins,omitempty"`
}

// RunEnsurePluginConfigurationResult is the answer of
// `runConfig.ensurePluginConfiguration`: Status "ok" with ConfigurationID,
// Created and Changes (empty when an existing configuration was reused), or
// Status "rejected" with standard host error Code, Field, FieldCode and Message.
type RunEnsurePluginConfigurationResult struct {
	Status          string            `json:"status"`
	ConfigurationID string            `json:"configurationId"`
	Created         bool              `json:"created"`
	Changes         []RunConfigChange `json:"changes"`
	Code            string            `json:"code"`
	Field           string            `json:"field"`
	FieldCode       string            `json:"fieldCode"`
	Message         string            `json:"message"`
}

// EnsurePluginRunConfiguration validates a plugin's ensureConfiguration call,
// reuses a matching runnable configuration of that plugin's own declared type,
// or returns guarded local file changes. Core writes nothing.
func (c *Client) EnsurePluginRunConfiguration(ctx context.Context, request RunEnsurePluginConfigurationRequest) (RunEnsurePluginConfigurationResult, error) {
	var result RunEnsurePluginConfigurationResult
	err := c.Execute(ctx, "runConfig.ensurePluginConfiguration", request, &result)
	return result, err
}
