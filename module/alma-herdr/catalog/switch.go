package catalog

import (
	"strings"
)

// ModelSwitchSpec describes an agent's in-session model and thinking-level
// switching capability for Herdr Chat's native model picker (Discord: Taichi94).
// All supported agents share the same native searchable/scrollable picker UI
// (hdc_picker.go / hds_picker.go) and translate the user's pick into that
// agent's own slash command.
type ModelSwitchSpec struct {
	Agent          string
	ModelCommand   func(id string) string
	EffortCommand  func(level string) string
	DefaultEfforts []string
	// CombinedEffort is true for Codex, where /model takes both model and
	// --reasoning=<level> in a single command (CodexModelCommand).
	CombinedEffort bool
	// NeedsScreenConfirm is true for Codex, which confirms with "Model changed to".
	NeedsScreenConfirm bool
	// MoreInAgentLabel is an optional action key/label to open the agent's own
	// TUI picker when the user wants options beyond the catalog.
	MoreInAgent bool
}

// PiEfforts are the thinking levels pi's /thinking and omp's /effort accept.
var PiEfforts = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// AgentModelSwitch returns the mid-chat model/effort switching capability for
// agent, or ok=false when the agent has no direct in-session model switch CLI.
func AgentModelSwitch(agent string) (ModelSwitchSpec, bool) {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude":
		return ModelSwitchSpec{
			Agent:          "claude",
			ModelCommand:   func(id string) string { return "/model " + id },
			EffortCommand:  func(lv string) string { return "/effort " + lv },
			DefaultEfforts: ClaudeEfforts,
		}, true
	case "codex":
		return ModelSwitchSpec{
			Agent:              "codex",
			ModelCommand:       func(id string) string { return CodexModelCommand(id, "") },
			EffortCommand:      func(lv string) string { return "/model --reasoning=" + lv },
			DefaultEfforts:     CodexEfforts,
			CombinedEffort:     true,
			NeedsScreenConfirm: true,
			MoreInAgent:        true,
		}, true
	case "agy":
		return ModelSwitchSpec{
			Agent:          "agy",
			ModelCommand:   func(id string) string { return "/model " + id },
			EffortCommand:  func(lv string) string { return "/effort " + lv },
			DefaultEfforts: AgyEfforts,
		}, true
	case "pi":
		return ModelSwitchSpec{
			Agent:          "pi",
			ModelCommand:   func(id string) string { return "/model " + id },
			EffortCommand:  func(lv string) string { return "/thinking " + lv },
			DefaultEfforts: PiEfforts,
			MoreInAgent:    true,
		}, true
	case "omp":
		return ModelSwitchSpec{
			Agent:          "omp",
			ModelCommand:   func(id string) string { return "/switch " + id },
			EffortCommand:  func(lv string) string { return "/effort " + lv },
			DefaultEfforts: PiEfforts,
			MoreInAgent:    true,
		}, true
	default:
		return ModelSwitchSpec{}, false
	}
}
