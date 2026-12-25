// Package core defines the shared domain types and interfaces for alma-herdr:
// coding CLI agent kinds, sessions, workspaces, transcript items, interactive
// prompts, terminal snapshots, and backend/PTY driver contracts.
//
// core has zero GUI or platform dependencies so transcript, prompt, and pty
// packages compile cleanly without linking rendering frameworks.
package core

import "strings"

// AgentKind identifies one of the 5 supported coding CLI agents.
type AgentKind string

const (
	AgentClaude AgentKind = "claude" // Claude Code
	AgentCodex  AgentKind = "codex"  // OpenAI Codex CLI
	AgentAgy    AgentKind = "agy"    // Antigravity CLI
	AgentPi     AgentKind = "pi"     // pi coding agent
	AgentOmp    AgentKind = "omp"    // oh-my-pi / omp
)

// AllAgents returns all 5 supported coding CLI agents in canonical display order.
func AllAgents() []AgentKind {
	return []AgentKind{
		AgentClaude,
		AgentCodex,
		AgentAgy,
		AgentPi,
		AgentOmp,
	}
}

// ParseAgentKind normalizes a CLI name or alias into an AgentKind.
func ParseAgentKind(raw string) (AgentKind, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "claude", "claude-code", "claudecode":
		return AgentClaude, true
	case "codex", "openai-codex":
		return AgentCodex, true
	case "agy", "antigravity", "antigravity-cli":
		return AgentAgy, true
	case "pi", "pi-agent":
		return AgentPi, true
	case "omp", "oh-my-pi":
		return AgentOmp, true
	default:
		return "", false
	}
}

// Valid reports whether a is one of the 5 supported agents.
func (a AgentKind) Valid() bool {
	switch a {
	case AgentClaude, AgentCodex, AgentAgy, AgentPi, AgentOmp:
		return true
	default:
		return false
	}
}

// DisplayName returns the human-readable agent name for headers and menus.
func (a AgentKind) DisplayName() string {
	switch a {
	case AgentClaude:
		return "Claude"
	case AgentCodex:
		return "Codex"
	case AgentAgy:
		return "Antigravity"
	case AgentPi:
		return "pi"
	case AgentOmp:
		return "omp"
	default:
		if a == "" {
			return "Agent"
		}
		return string(a)
	}
}

// ShortLabel returns the compact badge label used in sidebar rows and pills.
func (a AgentKind) ShortLabel() string {
	switch a {
	case AgentClaude:
		return "Claude"
	case AgentCodex:
		return "Codex"
	case AgentAgy:
		return "AGY"
	case AgentPi:
		return "pi"
	case AgentOmp:
		return "omp"
	default:
		return string(a)
	}
}

// Command returns the default executable name for spawning this CLI agent.
func (a AgentKind) Command() string {
	switch a {
	case AgentClaude:
		return "claude"
	case AgentCodex:
		return "codex"
	case AgentAgy:
		return "agy"
	case AgentPi:
		return "pi"
	case AgentOmp:
		return "omp"
	default:
		return string(a)
	}
}

// HasChat reports whether this agent produces a structured chat transcript.
func (a AgentKind) HasChat() bool {
	return a.Valid()
}

// PermissionModes lists the permission tiers this CLI can be started in, from
// the most to the least careful. It is empty when the CLI has no such flag.
func (a AgentKind) PermissionModes() []string {
	switch a {
	case AgentClaude, AgentCodex, AgentOmp:
		return []string{PermissionAsk, PermissionAuto, PermissionBypass}
	case AgentAgy:
		return []string{PermissionAuto, PermissionBypass}
	default:
		return nil
	}
}

// Efforts lists the reasoning effort levels this CLI accepts as a launch flag.
func (a AgentKind) Efforts() []string {
	switch a {
	case AgentClaude, AgentAgy, AgentOmp:
		return []string{"low", "medium", "high", "xhigh", "max"}
	case AgentCodex:
		return []string{"low", "medium", "high", "xhigh"}
	default:
		return nil
	}
}

// SupportsPermissionMode reports whether this agent can be started in a chosen permission tier.
func (a AgentKind) SupportsPermissionMode() bool {
	return len(a.PermissionModes()) > 0
}

// SupportsResume reports whether the agent supports restarting/resuming a session by ID.
func (a AgentKind) SupportsResume() bool {
	return a.Valid()
}
