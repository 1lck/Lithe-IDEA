package core

import (
	"context"
	"encoding/json"
)

// RunConfigGeneratorMetadata records which provider run snapshot Core's
// in-memory generated layer was materialized from.
type RunConfigGeneratorMetadata struct {
	ProviderRunFingerprint string `json:"providerRunFingerprint,omitempty"`
}

// RunConfigGenerated is Core's generated run configuration layer: the runs the
// build provider plugins declare. The entries stay raw: their fields differ by
// type and the host only lists and forwards them, so Core remains the one place
// that knows their shape.
type RunConfigGenerated struct {
	Version        int                         `json:"version"`
	Generator      *RunConfigGeneratorMetadata `json:"generator,omitempty"`
	Configurations []json.RawMessage           `json:"configurations"`
}

const (
	// RunConfigStatusReady reports that Core has a generated layer or a saved runnable configuration.
	RunConfigStatusReady = "ready"
	// RunConfigStatusMissing reports that neither a generated layer nor a saved runnable configuration exists.
	RunConfigStatusMissing = "missing"

	// RunConfigDiagnosticStaleProviderModel is emitted by runConfig.inspect when Core's
	// in-memory generated layer was produced from a different providerRuns snapshot.
	RunConfigDiagnosticStaleProviderModel = "staleProviderModel"
)

// RunConfigDiagnostic is one finding returned by runConfig.inspect or runConfig.resolve.
type RunConfigDiagnostic struct {
	ID   string `json:"id,omitempty"`
	Code string `json:"code"`
	// Path is the workspace-relative file a diagnostic about a whole saved document
	// names, such as a plugin's TOML document that cannot be read; Core left the
	// configurations it holds out.
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// RunConfigPaths lists the workspace-relative document locations reported by runConfig.inspect.
type RunConfigPaths struct {
	Configurations string `json:"configurations"`
	Local          string `json:"local"`
	Plugins        string `json:"plugins"`
}

// RunConfigInspectRequest is the input of runConfig.inspect.
type RunConfigInspectRequest struct {
	Root          string          `json:"root"`
	LocalDocument json.RawMessage `json:"localDocument,omitempty"`
	ProviderRuns  json.RawMessage `json:"providerRuns,omitempty"`
}

// RunConfigInspection is what runConfig.inspect returns without mutating the workspace.
type RunConfigInspection struct {
	Status             string                `json:"status"`
	RequiresGeneration bool                  `json:"requiresGeneration"`
	Generated          *RunConfigGenerated   `json:"generated,omitempty"`
	LocalToolchains    json.RawMessage       `json:"localToolchains,omitempty"`
	Toolchain          json.RawMessage       `json:"toolchain,omitempty"`
	Diagnostics        []RunConfigDiagnostic `json:"diagnostics"`
	Paths              RunConfigPaths        `json:"paths"`
}

// HasDiagnostic reports whether Diagnostics contains an entry with the given Core code.
func (i RunConfigInspection) HasDiagnostic(code string) bool {
	for _, d := range i.Diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}

// NeedsGeneration reports whether the host should regenerate Core's in-memory
// generated layer for the inspected providerRuns snapshot.
func (i RunConfigInspection) NeedsGeneration() bool {
	return i.RequiresGeneration || i.Status != RunConfigStatusReady || i.HasDiagnostic(RunConfigDiagnosticStaleProviderModel)
}

// InspectRunConfigurations validates root's run configuration documents and compares
// Core's in-memory generated layer against request.ProviderRuns without writing files.
func (c *Client) InspectRunConfigurations(ctx context.Context, request RunConfigInspectRequest) (RunConfigInspection, error) {
	const command = "runConfig.inspect"
	var result RunConfigInspection
	if err := c.Execute(ctx, command, request, &result); err != nil {
		return RunConfigInspection{}, err
	}
	if result.Status != RunConfigStatusReady && result.Status != RunConfigStatusMissing {
		return RunConfigInspection{}, newParseError(command, "runConfig.inspect returned an invalid status", result.Status)
	}
	result.Diagnostics = nonNil(result.Diagnostics)
	return result, nil
}

// RunConfigGeneration is the outcome of generating the provider runs.
type RunConfigGeneration struct {
	Generated  RunConfigGenerated `json:"generated"`
	EntryCount int                `json:"entryCount"`
}

// GenerateRunConfigurations turns providerRuns, the complete run selector list
// of the build providers, into root's generated layer, replacing the previous
// one. Core detects no entries itself, and the layer lives only in Core's
// memory: nothing is written into the workspace or a cache.
func (c *Client) GenerateRunConfigurations(ctx context.Context, root string, providerRuns json.RawMessage) (RunConfigGeneration, error) {
	var result RunConfigGeneration
	request := struct {
		Root         string          `json:"root"`
		ProviderRuns json.RawMessage `json:"providerRuns,omitempty"`
	}{root, providerRuns}
	if err := c.Execute(ctx, "runConfig.generate", request, &result); err != nil {
		return RunConfigGeneration{}, err
	}
	return result, nil
}

// ExecutionEnvironmentRequest is the input of the launch environment merge.
// Overrides values are either a string or a {toolchain, property} binding; a
// binding the host could not resolve to text contributes nothing. A runtime
// home such as JAVA_HOME is not chosen here: it comes from the toolchain
// installation the step selected (applyToolchainSelection in the workbench).
type ExecutionEnvironmentRequest struct {
	Inherited       map[string]string `json:"inherited"`
	Overrides       map[string]any    `json:"overrides"`
	CaseInsensitive bool              `json:"caseInsensitive"`
}

// ResolveExecutionEnvironment merges inherited values and the explicit
// overrides into the environment a launch uses; overrides win.
func (c *Client) ResolveExecutionEnvironment(ctx context.Context, request ExecutionEnvironmentRequest) (map[string]string, error) {
	if request.Inherited == nil {
		request.Inherited = map[string]string{}
	}
	if request.Overrides == nil {
		request.Overrides = map[string]any{}
	}
	var result struct {
		Environment map[string]string `json:"environment"`
	}
	if err := c.Execute(ctx, "execution.resolveEnvironment", request, &result); err != nil {
		return nil, err
	}
	return result.Environment, nil
}

// SearchPathCandidate is one directory a platform wants on the search path.
type SearchPathCandidate struct {
	Priority int    `json:"priority"`
	ID       string `json:"id"`
	Path     string `json:"path"`
}

// ResolveSearchPath keeps the existing entries' precedence, adds the candidates
// sorted by priority then identity and drops duplicates under the case policy.
func (c *Client) ResolveSearchPath(ctx context.Context, existing []string, candidates []SearchPathCandidate, caseInsensitive bool) ([]string, error) {
	if existing == nil {
		existing = []string{}
	}
	if candidates == nil {
		candidates = []SearchPathCandidate{}
	}
	var result []string
	if err := c.Execute(ctx, "execution.resolveSearchPath", struct {
		Existing        []string              `json:"existing"`
		Candidates      []SearchPathCandidate `json:"candidates"`
		CaseInsensitive bool                  `json:"caseInsensitive"`
	}{existing, candidates, caseInsensitive}, &result); err != nil {
		return nil, err
	}
	return result, nil
}
