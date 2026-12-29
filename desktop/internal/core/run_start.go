package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
)

// ProcessPlacement selects the workspace host or the host displaying the IDE.
type ProcessPlacement string

const (
	ProcessPlacementWorkspace ProcessPlacement = "workspace"
	ProcessPlacementUI        ProcessPlacement = "ui"
)

// RunStartExecutable names the program of a plugin-started run. Kind is
// "toolchain" (Value is a tool definition ID the manifest requires) or
// "packaged" (Value is a normalized path inside the plugin package).
type RunStartExecutable struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// RunStartFile is a temporary file the host writes before the process starts.
// Core gives exactly one of Contents (UTF-8 text) and Base64 (standard padded
// base64 of bytes the plugin encoded itself, such as a JDK argument file in the
// Windows ANSI code page); an empty file has an empty Contents.
type RunStartFile struct {
	Path     string `json:"path"`
	Contents string `json:"contents"`
	Base64   string `json:"base64,omitempty"`
}

// Bytes returns the bytes to write: the decoded Base64 when Core gave bytes,
// otherwise Contents unchanged. Core has already checked the encoding and the
// size limit, so an error means Core and the host disagree on the contract.
func (f RunStartFile) Bytes() ([]byte, error) {
	if f.Base64 != "" {
		return base64.StdEncoding.DecodeString(f.Base64)
	}
	return []byte(f.Contents), nil
}

// RunStartDebug makes a run a debug session. Target.Kind is "connection" (the
// process listens on Port and the host attaches) or "launch".
type RunStartDebug struct {
	ConfigurationType string `json:"configurationType"`
	Target            struct {
		Kind string `json:"kind"`
		Port int    `json:"port,omitempty"`
	} `json:"target"`
}

// RunStartRerun is the plugin function the host calls to restart a run.
type RunStartRerun struct {
	Function      string          `json:"function"`
	Data          json.RawMessage `json:"data"`
	AlternateData json.RawMessage `json:"alternateData,omitempty"`
}

// RunStart is the normalized `run/start` request Core decoded.
type RunStart struct {
	TestRunID        string             `json:"testRunID,omitempty"`
	Label            string             `json:"label"`
	Executable       RunStartExecutable `json:"executable"`
	Arguments        []string           `json:"arguments"`
	WorkingDirectory string             `json:"workingDirectory"`
	Environment      map[string]string  `json:"environment"`
	Placement        ProcessPlacement   `json:"placement,omitempty"`
	OutputEncoding   string             `json:"outputEncoding,omitempty"`
	TemporaryFiles   []RunStartFile     `json:"temporaryFiles"`
	Debug            *RunStartDebug     `json:"debug"`
	Rerun            *RunStartRerun     `json:"rerun"`
}

// DecodeRunStart validates the params of a backend's `lithe/host/run/start`
// against the plugin manifest. A refusal is a *MarketplaceRejection whose Code
// is plugin.run.invalidStart and whose Field names the offending member.
// temporaryDirectory is required only when the run has temporary files.
func (c *Client) DecodeRunStart(ctx context.Context, manifest json.RawMessage, workspaceRoot, temporaryDirectory string, params json.RawMessage) (RunStart, error) {
	const command = "run.decodeStart"
	var result struct {
		Status string                `json:"status"`
		Error  *MarketplaceRejection `json:"error"`
		Start  RunStart              `json:"start"`
	}
	if err := c.Execute(ctx, command, struct {
		Manifest           json.RawMessage `json:"manifest"`
		WorkspaceRoot      string          `json:"workspaceRoot"`
		TemporaryDirectory string          `json:"temporaryDirectory,omitempty"`
		Params             json.RawMessage `json:"params"`
	}{manifest, workspaceRoot, temporaryDirectory, params}, &result); err != nil {
		return RunStart{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return RunStart{}, result.Error
	}
	if result.Status != "ok" {
		return RunStart{}, newParseError(command, "invalid run start outcome", "")
	}
	return result.Start, nil
}

// DebugBackendStart is the normalized `lithe/host/debug/start` request Core
// decoded: the plugin's own adapter by its qualified ID, which DAP request to
// send and the plugin's configuration, to be applied over the adapter's
// declared defaults.
type DebugBackendStart struct {
	AdapterID     string         `json:"adapterID"`
	Request       string         `json:"request"`
	Label         string         `json:"label"`
	Configuration map[string]any `json:"configuration"`
}

// DecodeDebugBackendConfiguration validates the params of a backend's
// `lithe/host/debug/start` against its manifest. A start Core refuses comes back
// as a *MarketplaceRejection carrying the plugin.debug.* code and field.
func (c *Client) DecodeDebugBackendConfiguration(ctx context.Context, manifest json.RawMessage, params json.RawMessage) (DebugBackendStart, error) {
	const command = "debug.decodeBackendConfiguration"
	var result struct {
		Status string                `json:"status"`
		Error  *MarketplaceRejection `json:"error"`
		Start  DebugBackendStart     `json:"start"`
	}
	if err := c.Execute(ctx, command, struct {
		Manifest json.RawMessage `json:"manifest"`
		Params   json.RawMessage `json:"params"`
	}{manifest, params}, &result); err != nil {
		return DebugBackendStart{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return DebugBackendStart{}, result.Error
	}
	if result.Status != "ok" {
		return DebugBackendStart{}, newParseError(command, "invalid debug start outcome", "")
	}
	return result.Start, nil
}

// DebugTransportLimits are Core's deadlines and budgets for one IDE-to-adapter
// byte stream, in milliseconds, bytes and frame counts.
type DebugTransportLimits struct {
	DiscoveryMilliseconds int `json:"discoveryMilliseconds"`
	ConnectMilliseconds   int `json:"connectMilliseconds"`
	WriteMilliseconds     int `json:"writeMilliseconds"`
	BufferedBytes         int `json:"bufferedBytes"`
	BufferedWrites        int `json:"bufferedWrites"`
	DrainMilliseconds     int `json:"drainMilliseconds"`
}

// DebugTransportPolicy is Core's transport policy, including the session
// `initialize` deadline that must outlast a connect.
type DebugTransportPolicy struct {
	Limits                     DebugTransportLimits `json:"limits"`
	InitializationMilliseconds int                  `json:"initializationMilliseconds"`
}

// DebugTransportPolicy asks Core for the default byte-stream deadlines. It
// creates no state.
func (c *Client) DebugTransportPolicy(ctx context.Context) (DebugTransportPolicy, error) {
	var policy DebugTransportPolicy
	if err := c.Execute(ctx, "debug.transport.policy", nil, &policy); err != nil {
		return DebugTransportPolicy{}, err
	}
	return policy, nil
}
