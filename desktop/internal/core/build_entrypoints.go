package core

import (
	"context"
	"encoding/json"
)

// BuildEntrypointInstance carries a detected root and its entrypoint declarations.
// Core plans each request against its original manifest before any provider runs.
type BuildEntrypointInstance struct {
	Root           string               `json:"root"`
	Provider       bool                 `json:"provider"`
	EntrypointRuns []BuildEntrypointRun `json:"entrypointRuns,omitempty"`
}

// BuildEntrypointRun describes the connection debug capability of one entrypoint run.
type BuildEntrypointRun struct {
	DebugConfigurationType string `json:"debugConfigurationType,omitempty"`
}

// BuildRunEntrypointCandidates returns indices into instances in provider query order.
func (c *Client) BuildRunEntrypointCandidates(ctx context.Context, file string, debug bool, instances []BuildEntrypointInstance) ([]int, error) {
	const command = "build.runEntrypointCandidates"
	if len(instances) == 0 {
		return nil, nil
	}
	var result struct {
		buildOutcome
		Candidates []int `json:"candidates"`
	}
	if err := c.Execute(ctx, command, struct {
		File      string                    `json:"file"`
		Debug     bool                      `json:"debug"`
		Instances []BuildEntrypointInstance `json:"instances"`
	}{file, debug, instances}, &result); err != nil {
		return nil, err
	}
	if err := result.failure(command); err != nil {
		return nil, err
	}
	if result.Candidates == nil {
		return nil, newParseError(command, "missing entrypoint candidate indices", "")
	}
	seen := make([]bool, len(instances))
	for _, index := range result.Candidates {
		if index < 0 || index >= len(instances) || seen[index] {
			return nil, newParseError(command, "invalid entrypoint candidate index", "")
		}
		seen[index] = true
	}
	return result.Candidates, nil
}

// BuildRunEntrypointSelection asks for just the first matching entrypoint
// and its index into the loaded model's workspace-relative project paths.
type BuildRunEntrypointSelection struct {
	Debug        bool     `json:"debug"`
	ProjectPaths []string `json:"projectPaths"`
}

// BuildRunEntrypoint is one entrypoint a provider found in a source file (buildProviders 1).
// Core checked that Run is an entrypoint run of the build system and that Project is inside
// the instance root; Entrypoint is opaque to the host and goes back as launchOptions.entrypoint.
type BuildRunEntrypoint struct {
	Run          string         `json:"run"`
	Name         string         `json:"name"`
	Entrypoint   string         `json:"entrypoint"`
	Project      BuildSelection `json:"project"`
	ProjectIndex *int           `json:"projectIndex,omitempty"`
}

// BuildRunEntrypoints is Core's answer to build.decodeRunEntrypoints.
type BuildRunEntrypoints struct {
	Entrypoints []BuildRunEntrypoint `json:"entrypoints"`
}

// BuildDecodeRunEntrypointsRequest carries the plan context the request ran with and the
// litheRunEntrypoints document the provider answered.
type BuildDecodeRunEntrypointsRequest struct {
	Selection               *BuildRunEntrypointSelection `json:"selection,omitempty"`
	Root                    string                       `json:"root"`
	Options                 map[string]json.RawMessage   `json:"options,omitempty"`
	PluginDirectory         string                       `json:"pluginDirectory,omitempty"`
	WorkspaceStateDirectory string                       `json:"workspaceStateDirectory,omitempty"`
	Result                  json.RawMessage              `json:"result"`
	ModelInputs             json.RawMessage              `json:"modelInputs,omitempty"`
}

// PlanBuildRunEntrypoints plans the provider request that names the entrypoints of
// request.File. Only a declaration with an entrypoint run accepts it; the request names a file,
// never a project or target.
func (c *Client) PlanBuildRunEntrypoints(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildPlanRequest) (BuildPlan, error) {
	return c.planBuild(ctx, "build.runEntrypointsPlan", manifest, buildSystemID, request)
}

// DecodeBuildRunEntrypoints validates a provider's entrypoints, in the provider's order without
// duplicates. Core rejects the whole document rather than offer a partial list.
func (c *Client) DecodeBuildRunEntrypoints(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildDecodeRunEntrypointsRequest) ([]BuildRunEntrypoint, error) {
	const command = "build.decodeRunEntrypoints"
	if request.Selection != nil && request.Selection.ProjectPaths == nil {
		selection := *request.Selection
		selection.ProjectPaths = []string{}
		request.Selection = &selection
	}
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage                  `json:"manifest"`
		BuildSystemID string                           `json:"buildSystemID"`
		Request       BuildDecodeRunEntrypointsRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return nil, err
	}
	if err := result.failure(command); err != nil {
		return nil, err
	}
	if result.Entrypoints == nil {
		return nil, newParseError(command, "run entrypoints returned no entrypoints", "")
	}
	entries := result.Entrypoints.Entrypoints
	if selection := request.Selection; selection != nil {
		if len(entries) > 1 {
			return nil, newParseError(command, "expected at most one selected entrypoint", "")
		}
		if len(entries) == 1 {
			index := entries[0].ProjectIndex
			if index == nil || *index < 0 || *index >= len(selection.ProjectPaths) {
				return nil, newParseError(command, "invalid entrypoint project index", "")
			}
		}
	}
	return entries, nil
}

// RunEntrypointConfigurationRequest saves the configuration that starts one entrypoint: a
// local build provider configuration whose reference names no target and whose
// extensions.build-run.entrypoint is Entrypoint. Saving the same entrypoint again answers the
// configuration already saved.
type RunEntrypointConfigurationRequest struct {
	Root       string               `json:"root"`
	Name       string               `json:"name"`
	Build      RunProviderReference `json:"build"`
	Entrypoint string               `json:"entrypoint"`
	Plugins    []RunInstalledPlugin `json:"plugins,omitempty"`
}

// CreateRunEntrypointConfiguration returns the ID of the configuration that starts the
// entrypoint and the file changes that save it. Core writes nothing.
func (c *Client) CreateRunEntrypointConfiguration(ctx context.Context, request RunEntrypointConfigurationRequest) (string, []RunConfigChange, error) {
	var result struct {
		ID      string            `json:"id"`
		Changes []RunConfigChange `json:"changes"`
	}
	err := c.Execute(ctx, "runConfig.createUserConfiguration", struct {
		RunEntrypointConfigurationRequest
		Scope string `json:"scope"`
		Kind  string `json:"type"`
	}{request, "local", "buildProvider"}, &result)
	return result.ID, result.Changes, err
}
