package core

import (
	"context"
	"encoding/json"
)

// CodeBuildUnavailable is Core's build rejection code when a build system does
// not declare the requested optional capability (such as diagnostics).
const CodeBuildUnavailable = "plugin.build.unavailable"

// BuildDecodeDiagnosticsRequest asks Core to extract deduplicated
// workspace-relative file diagnostics from captured build tool output
// (build.decodeDiagnostics).
type BuildDecodeDiagnosticsRequest struct {
	WorkspaceRoot string `json:"workspaceRoot"`
	Root          string `json:"root"`
	Output        string `json:"output"`
}

// BuildDiagnostic is one workspace-relative diagnostic decoded from build
// output. Line and Column are 1-based; Column is nil when the tool reported none.
type BuildDiagnostic struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Column   *int   `json:"column,omitempty"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// DecodeBuildDiagnostics decodes build tool output into deduplicated
// workspace-relative file diagnostics (build.decodeDiagnostics).
func (c *Client) DecodeBuildDiagnostics(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildDecodeDiagnosticsRequest) ([]BuildDiagnostic, error) {
	const command = "build.decodeDiagnostics"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage               `json:"manifest"`
		BuildSystemID string                        `json:"buildSystemID"`
		Request       BuildDecodeDiagnosticsRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return nil, err
	}
	if err := result.failure(command); err != nil {
		return nil, err
	}
	if result.Diagnostics == nil {
		return nil, newParseError(command, "build diagnostics returned no diagnostics", "")
	}
	return result.Diagnostics, nil
}
