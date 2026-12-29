package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// RunProjectToolchainRequest is the payload of runConfig.projectToolchain.
type RunProjectToolchainRequest struct {
	Root            string          `json:"root"`
	Path            string          `json:"path"`
	LocalDocument   json.RawMessage `json:"localDocument,omitempty"`
	ConfigurationID string          `json:"configurationId,omitempty"`
}

// RunProjectToolchainPaths holds the saved machine-local runtime executable
// paths from .lithe/toolchains/local.json.
type RunProjectToolchainPaths struct {
	RuntimeExecutablePaths map[string]string `json:"runtimeExecutablePaths"`
}

// RunProjectToolchain is the read-only response of runConfig.projectToolchain.
type RunProjectToolchain struct {
	Toolchain       RunProjectToolchainPaths  `json:"toolchain"`
	ToolPreferences json.RawMessage           `json:"toolPreferences,omitempty"`
	DefinedTools    map[string]ToolchainFixed `json:"definedTools,omitempty"`
}

// ProjectToolchain reads saved machine-local runtime executable paths,
// document-level tool preferences, and optional build.provider definedTools
// through Rust Core's runConfig.projectToolchain without inspecting build files,
// probing executables, or writing files.
func (c *Client) ProjectToolchain(ctx context.Context, request RunProjectToolchainRequest) (RunProjectToolchain, error) {
	const command = "runConfig.projectToolchain"
	payload := RunProjectToolchainRequest{
		Root:            request.Root,
		Path:            request.Path,
		ConfigurationID: request.ConfigurationID,
	}
	if trimmed := bytes.TrimSpace(request.LocalDocument); len(trimmed) > 0 {
		payload.LocalDocument = request.LocalDocument
	}
	var raw struct {
		Toolchain *struct {
			RuntimeExecutablePaths map[string]string `json:"runtimeExecutablePaths"`
		} `json:"toolchain"`
		ToolPreferences json.RawMessage           `json:"toolPreferences"`
		DefinedTools    map[string]ToolchainFixed `json:"definedTools"`
	}
	if err := c.Execute(ctx, command, payload, &raw); err != nil {
		return RunProjectToolchain{}, err
	}
	if raw.Toolchain == nil {
		return RunProjectToolchain{}, newParseError(command, "runConfig.projectToolchain returned no toolchain object", "")
	}
	if raw.Toolchain.RuntimeExecutablePaths == nil {
		return RunProjectToolchain{}, newParseError(command, "runConfig.projectToolchain returned no runtimeExecutablePaths map", "")
	}
	paths := make(map[string]string, len(raw.Toolchain.RuntimeExecutablePaths))
	for id, exe := range raw.Toolchain.RuntimeExecutablePaths {
		if id == "" || strings.TrimSpace(exe) == "" {
			return RunProjectToolchain{}, newParseError(command, fmt.Sprintf("runConfig.projectToolchain returned invalid runtime executable entry for %q", id), "")
		}
		paths[id] = exe
	}
	result := RunProjectToolchain{
		Toolchain: RunProjectToolchainPaths{
			RuntimeExecutablePaths: paths,
		},
	}
	if trimmed := bytes.TrimSpace(raw.ToolPreferences); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		result.ToolPreferences = raw.ToolPreferences
	}
	if len(raw.DefinedTools) > 0 {
		defined := make(map[string]ToolchainFixed, len(raw.DefinedTools))
		for toolID, fixed := range raw.DefinedTools {
			if toolID == "" || (fixed.Home != "") == (fixed.Executable != "") {
				return RunProjectToolchain{}, newParseError(command, fmt.Sprintf("runConfig.projectToolchain returned invalid definedTools entry for %q", toolID), "")
			}
			defined[toolID] = fixed
		}
		result.DefinedTools = defined
	}
	return result, nil
}
