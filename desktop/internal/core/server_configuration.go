package core

import (
	"context"
	"encoding/json"
)

// Language-server choice and user overrides (lsp.serverConfiguration.*). Core owns the
// document format, the choice, the merge and the bounds; the host reads and writes the
// documents, runs a tuning script and starts the process.

// The layers a language's document can be in, from the weakest to the strongest.
const (
	ServerLayerGlobal  = "global"
	ServerLayerProject = "project"
	ServerLayerLocal   = "local"
)

// ServerKindCustom is the kind of a server the user described, which no plugin owns.
const ServerKindCustom = "custom"

// LaunchCommand is the launch kind of a plan whose program the user's configuration names.
const LaunchCommand = "command"

// ServerCandidate is a server an enabled plugin declares for a language.
type ServerCandidate struct {
	PluginID    string `json:"pluginID"`
	ServerID    string `json:"serverID"`
	DisplayName string `json:"displayName"`
}

// ServerLayers is the text of each of a language's documents, nil when it does not exist.
type ServerLayers struct {
	Global  *string `json:"global,omitempty"`
	Project *string `json:"project,omitempty"`
	Local   *string `json:"local,omitempty"`
}

// ListedServer is one server the user can choose for a language.
type ListedServer struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	DisplayName string `json:"displayName"`
	PluginID    string `json:"pluginID,omitempty"`
}

// ServerOverrides are the start values the user's documents replace.
type ServerOverrides struct {
	Command                string            `json:"command,omitempty"`
	Arguments              *[]string         `json:"arguments,omitempty"`
	Environment            map[string]string `json:"environment,omitempty"`
	InitializationOptions  map[string]any    `json:"initializationOptions,omitempty"`
	WorkspaceConfiguration map[string]any    `json:"workspaceConfiguration,omitempty"`
}

// Empty reports whether the overrides change nothing.
func (o ServerOverrides) Empty() bool {
	return o.Command == "" && o.Arguments == nil && len(o.Environment) == 0 && o.InitializationOptions == nil && o.WorkspaceConfiguration == nil
}

// ServerScript is a tuning script: its path relative to the directory of the document in Layer,
// and the interpreter command when the document names one.
type ServerScript struct {
	Layer   string   `json:"layer,omitempty"`
	Path    string   `json:"path"`
	Command []string `json:"command,omitempty"`
}

// ServerConfigurationProblem is why one document was left out.
type ServerConfigurationProblem struct {
	Layer   string `json:"layer"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
}

// ServerConfigurationRequest asks which server runs for the language whose candidates and
// documents it holds.
type ServerConfigurationRequest struct {
	Candidates         []ServerCandidate `json:"candidates"`
	Layers             ServerLayers      `json:"layers"`
	ProjectCodeAllowed bool              `json:"projectCodeAllowed"`
}

// ServerConfiguration is Core's answer: the servers to choose from, the one that runs and how.
type ServerConfiguration struct {
	Servers       []ListedServer               `json:"servers"`
	ChosenBy      string                       `json:"chosenBy"`
	MissingChoice string                       `json:"missingChoice"`
	Server        *ListedServer                `json:"server"`
	Overrides     ServerOverrides              `json:"overrides"`
	Script        *ServerScript                `json:"script"`
	RequiresTrust bool                         `json:"requiresTrust"`
	Problems      []ServerConfigurationProblem `json:"problems"`
}

// ResolveServerConfiguration chooses a language's server and merges the user's overrides.
func (c *Client) ResolveServerConfiguration(ctx context.Context, request ServerConfigurationRequest) (ServerConfiguration, error) {
	if request.Candidates == nil {
		request.Candidates = []ServerCandidate{}
	}
	var result ServerConfiguration
	err := c.Execute(ctx, "lsp.serverConfiguration.resolve", request, &result)
	return result, err
}

// ApplyServerOverrides applies overrides to a plugin's launch plan, or plans a server of the
// user's own without one.
func (c *Client) ApplyServerOverrides(ctx context.Context, plan *PluginBackendPlan, overrides ServerOverrides) (PluginBackendPlan, error) {
	var result struct {
		Plan PluginBackendPlan `json:"plan"`
	}
	err := c.Execute(ctx, "lsp.serverConfiguration.plan", struct {
		Plan      *PluginBackendPlan `json:"plan,omitempty"`
		Overrides ServerOverrides    `json:"overrides"`
	}{plan, overrides}, &result)
	return result.Plan, err
}

// ServerScriptRequest describes one run of a tuning script.
type ServerScriptRequest struct {
	Script     ServerScript
	FirstLine  string
	Windows    bool
	LanguageID string
	Server     string
	OS         string
	Arch       string
	Workspace  string
	Plan       PluginBackendPlan
}

// ServerScriptRun is how the host runs a tuning script: Command and then the script's path,
// with Input on standard input. Command is empty when nothing names an interpreter.
type ServerScriptRun struct {
	Command             []string `json:"command"`
	Input               string   `json:"input"`
	TimeoutMilliseconds int      `json:"timeoutMilliseconds"`
	MaximumOutputBytes  int      `json:"maximumOutputBytes"`
}

// PlanServerScript plans one run of a tuning script.
func (c *Client) PlanServerScript(ctx context.Context, request ServerScriptRequest) (ServerScriptRun, error) {
	// The layer is the host's to place the file; the script Core sees is the document's own.
	request.Script.Layer = ""
	var result ServerScriptRun
	err := c.Execute(ctx, "lsp.serverConfiguration.scriptRun", struct {
		Script     ServerScript      `json:"script"`
		FirstLine  string            `json:"firstLine"`
		Windows    bool              `json:"windows"`
		LanguageID string            `json:"languageID"`
		Server     string            `json:"server"`
		OS         string            `json:"os"`
		Arch       string            `json:"arch"`
		Workspace  string            `json:"workspace"`
		Plan       PluginBackendPlan `json:"plan"`
	}(request), &result)
	return result, err
}

// ApplyServerScript applies a tuning script's standard output to the plan.
func (c *Client) ApplyServerScript(ctx context.Context, plan PluginBackendPlan, output string) (PluginBackendPlan, error) {
	var result struct {
		Plan PluginBackendPlan `json:"plan"`
	}
	err := c.Execute(ctx, "lsp.serverConfiguration.applyScript", struct {
		Plan   PluginBackendPlan `json:"plan"`
		Output string            `json:"output"`
	}{plan, output}, &result)
	return result.Plan, err
}

// ServerConfigurationEdit is one change of a language's document: Kind "select" chooses Server,
// empty for automatic, "pluginEnabled" makes PluginID's ServerID the choice unless the user chose
// a server of their own, and "setServer" replaces the entry Server with Value, or removes it
// without one.
type ServerConfigurationEdit struct {
	Kind     string          `json:"kind"`
	Server   string          `json:"server,omitempty"`
	PluginID string          `json:"pluginID,omitempty"`
	ServerID string          `json:"serverID,omitempty"`
	Value    json.RawMessage `json:"value,omitempty"`
}

// EditServerConfiguration applies edits to a document and formats it; no edits only formats.
func (c *Client) EditServerConfiguration(ctx context.Context, text *string, edits []ServerConfigurationEdit) (string, error) {
	var result struct {
		Text string `json:"text"`
	}
	err := c.Execute(ctx, "lsp.serverConfiguration.edit", struct {
		Text  *string                   `json:"text,omitempty"`
		Edits []ServerConfigurationEdit `json:"edits,omitempty"`
	}{text, edits}, &result)
	return result.Text, err
}
