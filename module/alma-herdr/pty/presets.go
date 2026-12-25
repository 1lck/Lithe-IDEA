package pty

import (
	"os"
	"slices"
	"strconv"
	"strings"

	"alma-herdr/core"
)

// LaunchPreset describes the default command and CLI flags for a supported
// coding agent.
type LaunchPreset struct {
	Agent            core.AgentKind
	DisplayName      string
	Binary           string
	DefaultArgs      []string
	DefaultEnv       []string
	PermArgs         map[string][]string // core.Permission* tier -> flags
	ModelFlag        string
	EffortArgs       func(effort string) []string
	NewSessionFlag   string // starts a new conversation under a given ID (empty: the CLI picks one)
	ResumeFlag       string
	ResumeSubcommand string // used when resume is a subcommand (e.g. "codex resume <id>")
}

// LaunchConfig configures a PTY session launch for one coding agent CLI.
type LaunchConfig struct {
	ID              string // optional stable pane/session identifier
	Agent           core.AgentKind
	Binary          string   // overrides preset binary when non-empty
	Args            []string // appended after preset/generated flags
	Cwd             string   // working directory
	Env             []string // extra KEY=VALUE pairs merged over os.Environ()
	Cols            int      // initial terminal width (default 120)
	Rows            int      // initial terminal height (default 36)
	Model           string   // optional model override
	Effort          string   // optional reasoning effort override
	PermissionMode  string   // core.Permission* tier; empty keeps the CLI's own setting
	SessionID       string   // optional ID for a new session
	ResumeSessionID string   // optional session ID to resume
	InheritEnv      *bool    // nil or true inherits os.Environ(); false uses only preset + Env
	Colors          core.TerminalColors
}

// LaunchConfigFromSpec adapts a core.LaunchSpec into a PTY LaunchConfig.
func LaunchConfigFromSpec(id string, spec core.LaunchSpec) LaunchConfig {
	return LaunchConfig{
		ID:              id,
		Agent:           spec.Agent,
		Args:            append([]string(nil), spec.Args...),
		Cwd:             spec.Cwd,
		Env:             append([]string(nil), spec.Env...),
		Cols:            spec.Cols,
		Rows:            spec.Rows,
		Model:           spec.Model,
		Effort:          spec.Effort,
		PermissionMode:  spec.PermissionMode,
		SessionID:       spec.SessionID,
		ResumeSessionID: spec.ResumeID,
		Colors:          spec.Colors,
	}
}

func flagValue(flag string) func(string) []string {
	return func(v string) []string { return []string{flag, v} }
}

var presets = map[core.AgentKind]LaunchPreset{
	core.AgentClaude: {
		Agent:       core.AgentClaude,
		DisplayName: "Claude Code",
		Binary:      "claude",
		DefaultEnv:  []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
		PermArgs: map[string][]string{
			core.PermissionAsk:    {"--permission-mode", "manual"},
			core.PermissionAuto:   {"--permission-mode", "auto"},
			core.PermissionBypass: {"--dangerously-skip-permissions"},
		},
		ModelFlag:      "--model",
		EffortArgs:     flagValue("--effort"),
		NewSessionFlag: "--session-id",
		ResumeFlag:     "--resume",
	},
	core.AgentCodex: {
		Agent:       core.AgentCodex,
		DisplayName: "Codex",
		Binary:      "codex",
		DefaultEnv:  []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
		PermArgs: map[string][]string{
			core.PermissionAsk:    {"--ask-for-approval", "on-request", "--sandbox", "read-only"},
			core.PermissionAuto:   {"--ask-for-approval", "on-request", "--sandbox", "workspace-write"},
			core.PermissionBypass: {"--dangerously-bypass-approvals-and-sandbox"},
		},
		ModelFlag: "--model",
		EffortArgs: func(v string) []string {
			return []string{"--config", "model_reasoning_effort=" + strconv.Quote(v)}
		},
		ResumeSubcommand: "resume",
	},
	core.AgentAgy: {
		Agent:       core.AgentAgy,
		DisplayName: "Antigravity",
		Binary:      "agy",
		DefaultEnv:  []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
		PermArgs: map[string][]string{
			core.PermissionAuto:   {"--mode", "auto"},
			core.PermissionBypass: {"--dangerously-skip-permissions"},
		},
		ModelFlag:  "--model",
		EffortArgs: flagValue("--effort"),
		ResumeFlag: "--conversation",
	},
	core.AgentPi: {
		Agent:       core.AgentPi,
		DisplayName: "pi",
		Binary:      "pi",
		DefaultEnv:  []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
		ModelFlag:   "--model",
		ResumeFlag:  "--session",
	},
	core.AgentOmp: {
		Agent:       core.AgentOmp,
		DisplayName: "omp",
		Binary:      "omp",
		DefaultEnv:  []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
		PermArgs: map[string][]string{
			core.PermissionAsk:    {"--approval-mode=always-ask"},
			core.PermissionAuto:   {"--approval-mode=write"},
			core.PermissionBypass: {"--approval-mode=yolo"},
		},
		ModelFlag:      "--model",
		EffortArgs:     flagValue("--thinking"),
		NewSessionFlag: "--session-id",
		ResumeFlag:     "--session",
	},
}

// SupportedAgents returns all 5 agent kinds supported by the PTY launcher in
// canonical order.
func SupportedAgents() []core.AgentKind {
	return []core.AgentKind{
		core.AgentClaude,
		core.AgentCodex,
		core.AgentAgy,
		core.AgentPi,
		core.AgentOmp,
	}
}

// PresetFor returns the launch preset for the given agent kind.
func PresetFor(agent core.AgentKind) (LaunchPreset, bool) {
	p, ok := presets[agent]
	return p, ok
}

// BuildCommand resolves a LaunchConfig into the concrete executable, argument
// vector, and merged environment list without starting a process.
func BuildCommand(cfg LaunchConfig) (binary string, args []string, env []string) {
	preset, hasPreset := PresetFor(cfg.Agent)

	binary = strings.TrimSpace(cfg.Binary)
	if binary == "" && hasPreset {
		binary = preset.Binary
	}
	if binary == "" {
		binary = string(cfg.Agent)
	}

	if hasPreset {
		args = append(args, preset.DefaultArgs...)
		if cfg.ResumeSessionID != "" {
			if preset.ResumeSubcommand != "" {
				args = append(args, preset.ResumeSubcommand, cfg.ResumeSessionID)
			} else if preset.ResumeFlag != "" {
				args = append(args, preset.ResumeFlag, cfg.ResumeSessionID)
			}
		} else if cfg.SessionID != "" && preset.NewSessionFlag != "" {
			args = append(args, preset.NewSessionFlag, cfg.SessionID)
		}
		if cfg.Model != "" && preset.ModelFlag != "" {
			args = append(args, preset.ModelFlag, cfg.Model)
		}
		if cfg.Effort != "" && preset.EffortArgs != nil {
			args = append(args, preset.EffortArgs(cfg.Effort)...)
		}
		args = append(args, preset.PermArgs[strings.ToLower(strings.TrimSpace(cfg.PermissionMode))]...)
	}
	args = append(args, cfg.Args...)

	inherit := cfg.InheritEnv == nil || *cfg.InheritEnv
	var baseEnv []string
	if inherit {
		baseEnv = withoutHostSession(os.Environ())
	}
	env = mergeEnv(baseEnv, preset.DefaultEnv, cfg.Env)
	return binary, args, env
}

// hostSessionEnv names the variables a coding CLI or herdr sets for the
// processes it starts. When this app is itself started from inside such a
// session they would make a new CLI act as that session's child, or report its
// status to that session's pane.
var hostSessionEnv = []string{
	"CLAUDECODE", "CLAUDE_PID", "CLAUDE_EFFORT",
	"CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_", "CLAUDE_CODE_CHILD_", "CLAUDE_CODE_MESSAGING_",
	"HERDR_", "HC_",
}

func withoutHostSession(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !slices.ContainsFunc(hostSessionEnv, func(p string) bool {
			name, _, _ := strings.Cut(kv, "=")
			return name == p || strings.HasSuffix(p, "_") && strings.HasPrefix(name, p)
		}) {
			out = append(out, kv)
		}
	}
	return out
}

// mergeEnv overlays env slices in order, preserving uniqueness by key.
func mergeEnv(layers ...[]string) []string {
	idx := make(map[string]int)
	var out []string
	for _, layer := range layers {
		for _, kv := range layer {
			k, _, ok := strings.Cut(kv, "=")
			if !ok || k == "" {
				continue
			}
			if pos, exists := idx[k]; exists {
				out[pos] = kv
			} else {
				idx[k] = len(out)
				out = append(out, kv)
			}
		}
	}
	return out
}
