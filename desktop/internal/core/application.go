package core

import (
	"context"
	"encoding/json"
)

// ApplicationLauncher comes from the active plugin, never the run document.
type ApplicationLauncher struct {
	Tool                   string             `json:"tool"`
	Function               string             `json:"function"`
	LanguageID             string             `json:"languageID,omitempty"`
	DebugConfigurationType string             `json:"debugConfigurationType,omitempty"`
	RuntimeVersionField    string             `json:"runtimeVersionField,omitempty"`
	Targets                *ApplicationPicker `json:"targets,omitempty"`
}

// ApplicationPicker binds a text field to a function that lists suggestions.
type ApplicationPicker struct {
	Field    string `json:"field"`
	Function string `json:"function"`
}

// ApplicationTarget fills visible fields. The user can still edit them.
type ApplicationTarget struct {
	Title  string            `json:"title"`
	Detail string            `json:"detail,omitempty"`
	Values map[string]string `json:"values"`
}

// ApplicationReply is a backend answer for a currently installed application type.
type ApplicationReply struct {
	Manifest           json.RawMessage `json:"manifest"`
	WorkspaceRoot      string          `json:"workspaceRoot"`
	TemporaryDirectory string          `json:"temporaryDirectory,omitempty"`
	Type               string          `json:"type"`
	Operation          string          `json:"operation"`
	Result             json.RawMessage `json:"result"`
}

// ApplicationResult carries the suggestions or the validated prefix for a tool.
type ApplicationResult struct {
	Targets []ApplicationTarget `json:"targets,omitempty"`
	Start   *RunStart           `json:"start,omitempty"`
}

// DecodeApplication checks a picker or planner response against the declared type.
func (c *Client) DecodeApplication(ctx context.Context, reply ApplicationReply) (ApplicationResult, error) {
	const command = "run.decodeApplication"
	var result struct {
		Status string                `json:"status"`
		Error  *MarketplaceRejection `json:"error"`
		ApplicationResult
	}
	if err := c.Execute(ctx, command, reply, &result); err != nil {
		return ApplicationResult{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return ApplicationResult{}, result.Error
	}
	if result.Status != "ok" || reply.Operation == "targets" && result.Targets == nil || reply.Operation == "launch" && result.Start == nil {
		return ApplicationResult{}, newParseError(command, "invalid application outcome", "")
	}
	return result.ApplicationResult, nil
}
