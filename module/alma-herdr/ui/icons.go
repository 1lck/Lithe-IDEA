// Package ui implements Alma Herdr's minimalist CLI-beautification desktop
// interface using Viva (github.com/vivaui/viva), supporting all 5 coding CLI
// agents: claude, codex, agy, pi, and omp.
package ui

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/theme"
)

func strokeIcon(stroke float32, cmds ...gfx.PathCommand) gfx.Icon {
	return gfx.Icon{
		ViewBox:  24,
		Stroke:   stroke,
		Cap:      gfx.CapRound,
		Join:     gfx.JoinRound,
		Commands: cmds,
	}
}

// Crisp Lucide-style vector glyphs (24x24 viewBox, zero runtime SVG parsing).
var (
	iconChevronRight = strokeIcon(2,
		gfx.MoveTo(9, 6), gfx.LineTo(15, 12), gfx.LineTo(9, 18),
	)
	iconChevronDown = strokeIcon(2,
		gfx.MoveTo(6, 9), gfx.LineTo(12, 15), gfx.LineTo(18, 9),
	)
	iconChevronUp = strokeIcon(2,
		gfx.MoveTo(6, 15), gfx.LineTo(12, 9), gfx.LineTo(18, 15),
	)
	iconPlus = strokeIcon(2,
		gfx.MoveTo(12, 5), gfx.LineTo(12, 19),
		gfx.MoveTo(5, 12), gfx.LineTo(19, 12),
	)
	iconX = strokeIcon(2,
		gfx.MoveTo(6, 6), gfx.LineTo(18, 18),
		gfx.MoveTo(18, 6), gfx.LineTo(6, 18),
	)
	iconCheck = strokeIcon(2.2,
		gfx.MoveTo(5, 13), gfx.LineTo(10, 18), gfx.LineTo(19, 7),
	)
	iconArrowUp = strokeIcon(2.4,
		gfx.MoveTo(12, 19), gfx.LineTo(12, 5),
		gfx.MoveTo(6, 11), gfx.LineTo(12, 5), gfx.LineTo(18, 11),
	)
	iconTerminal = strokeIcon(1.9,
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(8, 10), gfx.LineTo(11, 12.5), gfx.LineTo(8, 15),
		gfx.MoveTo(13, 15), gfx.LineTo(16.5, 15),
	)
	iconFileText = strokeIcon(1.9,
		gfx.MoveTo(6, 3), gfx.LineTo(14, 3), gfx.LineTo(19, 8), gfx.LineTo(19, 21), gfx.LineTo(6, 21), gfx.ClosePath(),
		gfx.MoveTo(14, 3), gfx.LineTo(14, 8), gfx.LineTo(19, 8),
		gfx.MoveTo(9, 13), gfx.LineTo(16, 13),
		gfx.MoveTo(9, 16.5), gfx.LineTo(14, 16.5),
	)
	iconMessages = strokeIcon(1.8,
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 16), gfx.LineTo(11, 16), gfx.LineTo(7, 20), gfx.LineTo(7, 16), gfx.LineTo(4, 16), gfx.ClosePath(),
		gfx.MoveTo(8, 9), gfx.LineTo(16, 9),
		gfx.MoveTo(8, 12.5), gfx.LineTo(13, 12.5),
	)
	iconPanelRight = strokeIcon(1.9,
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(14.5, 5), gfx.LineTo(14.5, 19),
	)
	iconPanelTop = strokeIcon(1.9,
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(4, 9.5), gfx.LineTo(20, 9.5),
	)
	iconPencil = strokeIcon(1.9,
		gfx.MoveTo(16.5, 4.5), gfx.LineTo(19.5, 7.5), gfx.LineTo(8.5, 18.5), gfx.LineTo(4.5, 19.5), gfx.LineTo(5.5, 15.5), gfx.ClosePath(),
	)
	iconSearch = strokeIcon(2,
		gfx.MoveTo(16.5, 16.5), gfx.LineTo(21, 21),
		gfx.MoveTo(11, 4), gfx.QuadTo(18, 4, 18, 11), gfx.QuadTo(18, 18, 11, 18), gfx.QuadTo(4, 18, 4, 11), gfx.QuadTo(4, 4, 11, 4),
	)
	iconWrench = strokeIcon(1.9,
		gfx.MoveTo(14.5, 6.5), gfx.LineTo(17.5, 9.5),
		gfx.MoveTo(14.5, 6.5), gfx.QuadTo(17, 3.5, 20, 5.5), gfx.LineTo(18, 7.5), gfx.LineTo(16.5, 6),
		gfx.MoveTo(13, 11), gfx.LineTo(5.5, 18.5), gfx.QuadTo(4, 20, 5.5, 21), gfx.LineTo(13, 13.5),
	)
	iconGlobe = strokeIcon(1.8,
		gfx.MoveTo(12, 3), gfx.QuadTo(21, 3, 21, 12), gfx.QuadTo(21, 21, 12, 21), gfx.QuadTo(3, 21, 3, 12), gfx.QuadTo(3, 3, 12, 3),
		gfx.MoveTo(3.5, 12), gfx.LineTo(20.5, 12),
		gfx.MoveTo(12, 3), gfx.QuadTo(16, 12, 12, 21),
		gfx.MoveTo(12, 3), gfx.QuadTo(8, 12, 12, 21),
	)
	iconAlertCircle = strokeIcon(2,
		gfx.MoveTo(12, 3), gfx.QuadTo(21, 3, 21, 12), gfx.QuadTo(21, 21, 12, 21), gfx.QuadTo(3, 21, 3, 12), gfx.QuadTo(3, 3, 12, 3),
		gfx.MoveTo(12, 8), gfx.LineTo(12, 13),
		gfx.MoveTo(12, 16.5), gfx.LineTo(12, 17),
	)
	iconPaperclip = strokeIcon(1.9,
		gfx.MoveTo(20, 11), gfx.LineTo(11.5, 19.5), gfx.QuadTo(7.5, 23, 4.5, 19.5),
		gfx.QuadTo(2, 16.5, 5.5, 13), gfx.LineTo(14.5, 4), gfx.QuadTo(17, 1.8, 19.2, 4),
		gfx.QuadTo(21.2, 6, 19, 8.2), gfx.LineTo(10.5, 16.7), gfx.QuadTo(9.2, 18, 8, 16.8),
		gfx.QuadTo(6.8, 15.6, 8.1, 14.3), gfx.LineTo(15.5, 7),
	)
	iconGitBranch = strokeIcon(2,
		gfx.MoveTo(6, 5), gfx.LineTo(6, 19),
		gfx.MoveTo(18, 6), gfx.LineTo(18, 9), gfx.QuadTo(18, 13, 12, 13), gfx.LineTo(6, 13),
		gfx.MoveTo(6, 5), gfx.QuadTo(8.5, 5, 8.5, 7),
		gfx.MoveTo(18, 6), gfx.QuadTo(20, 6, 20, 8),
	)
	iconLayers = strokeIcon(1.8,
		gfx.MoveTo(12, 4), gfx.LineTo(21, 8.5), gfx.LineTo(12, 13), gfx.LineTo(3, 8.5), gfx.ClosePath(),
		gfx.MoveTo(3, 13), gfx.LineTo(12, 17.5), gfx.LineTo(21, 13),
		gfx.MoveTo(3, 17), gfx.LineTo(12, 21.5), gfx.LineTo(21, 17),
	)
	iconShield = strokeIcon(1.9,
		gfx.MoveTo(12, 3), gfx.LineTo(19, 6), gfx.LineTo(19, 12),
		gfx.QuadTo(19, 17.5, 12, 21), gfx.QuadTo(5, 17.5, 5, 12), gfx.LineTo(5, 6), gfx.ClosePath(),
	)
	iconSun = strokeIcon(1.9,
		gfx.MoveTo(12, 8), gfx.QuadTo(16, 8, 16, 12), gfx.QuadTo(16, 16, 12, 16), gfx.QuadTo(8, 16, 8, 12), gfx.QuadTo(8, 8, 12, 8),
		gfx.MoveTo(12, 3), gfx.LineTo(12, 5),
		gfx.MoveTo(12, 19), gfx.LineTo(12, 21),
		gfx.MoveTo(3, 12), gfx.LineTo(5, 12),
		gfx.MoveTo(19, 12), gfx.LineTo(21, 12),
		gfx.MoveTo(5.6, 5.6), gfx.LineTo(7, 7),
		gfx.MoveTo(17, 17), gfx.LineTo(18.4, 18.4),
		gfx.MoveTo(18.4, 5.6), gfx.LineTo(17, 7),
		gfx.MoveTo(7, 17), gfx.LineTo(5.6, 18.4),
	)
	iconMoon = strokeIcon(1.9,
		gfx.MoveTo(19, 14.5), gfx.QuadTo(12, 16, 9.5, 9.5), gfx.QuadTo(8.5, 6.5, 10.5, 4),
		gfx.QuadTo(4.5, 5.5, 4.5, 12.5), gfx.QuadTo(4.5, 19.5, 12, 19.5), gfx.QuadTo(17, 19.5, 19, 14.5),
	)
	iconCopy = strokeIcon(1.9,
		gfx.MoveTo(9, 9), gfx.LineTo(20, 9), gfx.LineTo(20, 20), gfx.LineTo(9, 20), gfx.ClosePath(),
		gfx.MoveTo(5, 15), gfx.LineTo(4, 15), gfx.LineTo(4, 4), gfx.LineTo(15, 4), gfx.LineTo(15, 5),
	)
	iconScanText = strokeIcon(1.9,
		gfx.MoveTo(4, 8), gfx.LineTo(4, 4), gfx.LineTo(8, 4),
		gfx.MoveTo(16, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 8),
		gfx.MoveTo(20, 16), gfx.LineTo(20, 20), gfx.LineTo(16, 20),
		gfx.MoveTo(8, 20), gfx.LineTo(4, 20), gfx.LineTo(4, 16),
		gfx.MoveTo(8, 9), gfx.LineTo(16, 9),
		gfx.MoveTo(8, 12.5), gfx.LineTo(16, 12.5),
		gfx.MoveTo(8, 16), gfx.LineTo(13, 16),
	)
	iconSquare = strokeIcon(1.9,
		gfx.MoveTo(5, 5), gfx.LineTo(19, 5), gfx.LineTo(19, 19), gfx.LineTo(5, 19), gfx.ClosePath(),
	)
	iconSquareCheck = strokeIcon(1.9,
		gfx.MoveTo(5, 5), gfx.LineTo(19, 5), gfx.LineTo(19, 19), gfx.LineTo(5, 19), gfx.ClosePath(),
		gfx.MoveTo(8.5, 12.5), gfx.LineTo(11, 15), gfx.LineTo(16, 9.5),
	)
	iconSparkles = strokeIcon(1.8,
		gfx.MoveTo(12, 3), gfx.QuadTo(13, 11, 21, 12), gfx.QuadTo(13, 13, 12, 21),
		gfx.QuadTo(11, 13, 3, 12), gfx.QuadTo(11, 11, 12, 3),
	)
	iconUsers = strokeIcon(1.9,
		gfx.MoveTo(9, 7), gfx.QuadTo(12, 7, 12, 10), gfx.QuadTo(12, 13, 9, 13), gfx.QuadTo(6, 13, 6, 10), gfx.QuadTo(6, 7, 9, 7),
		gfx.MoveTo(3.5, 19.5), gfx.QuadTo(4, 15.5, 9, 15.5), gfx.QuadTo(14, 15.5, 14.5, 19.5),
		gfx.MoveTo(16, 7.5), gfx.QuadTo(18.5, 8, 18.5, 10.5), gfx.QuadTo(18.5, 12.5, 16, 13),
		gfx.MoveTo(17, 15.5), gfx.QuadTo(20.5, 16, 21, 19.5),
	)
	iconClock = strokeIcon(1.9,
		gfx.MoveTo(12, 3), gfx.QuadTo(21, 3, 21, 12), gfx.QuadTo(21, 21, 12, 21), gfx.QuadTo(3, 21, 3, 12), gfx.QuadTo(3, 3, 12, 3),
		gfx.MoveTo(12, 7.5), gfx.LineTo(12, 12), gfx.LineTo(15.5, 14),
	)
	iconActivity = strokeIcon(1.9,
		gfx.MoveTo(3, 12), gfx.LineTo(7, 12), gfx.LineTo(10, 5), gfx.LineTo(14, 19), gfx.LineTo(17, 12), gfx.LineTo(21, 12),
	)
	iconArchive = strokeIcon(1.9,
		gfx.MoveTo(3, 4), gfx.LineTo(21, 4), gfx.LineTo(21, 8), gfx.LineTo(3, 8), gfx.ClosePath(),
		gfx.MoveTo(5, 8), gfx.LineTo(5, 19), gfx.LineTo(19, 19), gfx.LineTo(19, 8),
		gfx.MoveTo(10, 12), gfx.LineTo(14, 12),
	)
	iconRotateCcw = strokeIcon(1.9,
		gfx.MoveTo(3, 12), gfx.QuadTo(3, 5, 12, 5), gfx.QuadTo(20, 5, 20, 12), gfx.QuadTo(20, 19, 12, 19), gfx.QuadTo(7, 19, 5, 16),
		gfx.MoveTo(3, 7), gfx.LineTo(3, 12), gfx.LineTo(8, 12),
	)
	iconTrash = strokeIcon(1.9,
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6),
		gfx.MoveTo(9, 6), gfx.LineTo(9, 4), gfx.LineTo(15, 4), gfx.LineTo(15, 6),
		gfx.MoveTo(6, 6), gfx.LineTo(7, 20), gfx.LineTo(17, 20), gfx.LineTo(18, 6),
		gfx.MoveTo(10, 10), gfx.LineTo(10, 16),
		gfx.MoveTo(14, 10), gfx.LineTo(14, 16),
	)
	iconFolder = strokeIcon(1.9,
		gfx.MoveTo(3, 6), gfx.LineTo(9, 6), gfx.LineTo(11, 8), gfx.LineTo(21, 8), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
	)
	iconSlash = strokeIcon(2,
		gfx.MoveTo(15, 4), gfx.LineTo(9, 20),
	)
	iconAtSign = strokeIcon(1.8,
		gfx.MoveTo(15, 12), gfx.QuadTo(15, 9, 12, 9), gfx.QuadTo(9, 9, 9, 12), gfx.QuadTo(9, 15, 12, 15), gfx.QuadTo(15, 15, 15, 12),
		gfx.MoveTo(15, 9), gfx.LineTo(15, 14), gfx.QuadTo(15, 16, 17, 16), gfx.QuadTo(20, 16, 20, 12), gfx.QuadTo(20, 4, 12, 4), gfx.QuadTo(4, 4, 4, 12), gfx.QuadTo(4, 20, 12, 20), gfx.LineTo(16, 20),
	)
	iconSignal = strokeIcon(2.1,
		gfx.MoveTo(4, 19), gfx.LineTo(4, 16),
		gfx.MoveTo(9.5, 19), gfx.LineTo(9.5, 13),
		gfx.MoveTo(15, 19), gfx.LineTo(15, 9),
		gfx.MoveTo(20.5, 19), gfx.LineTo(20.5, 5),
	)
	iconShieldOff = strokeIcon(1.9,
		gfx.MoveTo(4, 4), gfx.LineTo(20, 20),
		gfx.MoveTo(12, 3), gfx.LineTo(19, 6), gfx.LineTo(19, 12), gfx.QuadTo(19, 14, 18, 15.5),
		gfx.MoveTo(5, 8.5), gfx.LineTo(5, 12), gfx.QuadTo(5, 17.5, 12, 21), gfx.QuadTo(14.5, 19.7, 16.2, 18),
	)
)

// Distinct, understated vector marks for all 5 coding CLI agents.
var (
	// Claude: 8-ray starburst spark (echoing Claude's asterism in desk-herdr-light.webp).
	iconAgentClaude = strokeIcon(2,
		gfx.MoveTo(12, 3), gfx.LineTo(12, 21),
		gfx.MoveTo(3, 12), gfx.LineTo(21, 12),
		gfx.MoveTo(5.6, 5.6), gfx.LineTo(18.4, 18.4),
		gfx.MoveTo(18.4, 5.6), gfx.LineTo(5.6, 18.4),
	)
	// Codex: clean geometric hex-knot.
	iconAgentCodex = strokeIcon(1.9,
		gfx.MoveTo(12, 3), gfx.LineTo(19.5, 7.5), gfx.LineTo(19.5, 16.5),
		gfx.LineTo(12, 21), gfx.LineTo(4.5, 16.5), gfx.LineTo(4.5, 7.5), gfx.ClosePath(),
		gfx.MoveTo(8.5, 10), gfx.LineTo(12, 12), gfx.LineTo(15.5, 10),
		gfx.MoveTo(12, 12), gfx.LineTo(12, 16),
	)
	// Antigravity (agy): ascending orbital A-delta.
	iconAgentAgy = strokeIcon(2,
		gfx.MoveTo(12, 4), gfx.LineTo(19, 19),
		gfx.MoveTo(12, 4), gfx.LineTo(5, 19),
		gfx.MoveTo(7.5, 14.5), gfx.QuadTo(12, 11.5, 16.5, 14.5),
	)
	// pi: crisp mathematical π glyph.
	iconAgentPi = strokeIcon(2,
		gfx.MoveTo(4.5, 8), gfx.LineTo(19.5, 8),
		gfx.MoveTo(9, 8), gfx.LineTo(8, 19),
		gfx.MoveTo(15.5, 8), gfx.LineTo(15.5, 17), gfx.QuadTo(15.5, 19.5, 18, 19),
	)
	// omp (oh-my-pi): ringed π / compass glyph.
	iconAgentOmp = strokeIcon(1.85,
		gfx.MoveTo(12, 3), gfx.QuadTo(21, 3, 21, 12), gfx.QuadTo(21, 21, 12, 21), gfx.QuadTo(3, 21, 3, 12), gfx.QuadTo(3, 3, 12, 3),
		gfx.MoveTo(8, 9.5), gfx.LineTo(16, 9.5),
		gfx.MoveTo(10.2, 9.5), gfx.LineTo(9.8, 15.5),
		gfx.MoveTo(14, 9.5), gfx.LineTo(14, 15.5),
	)
)

// agentIcon returns the subtle vector mark for a given AgentKind.
func agentIcon(agent core.AgentKind) gfx.Icon {
	switch agent {
	case core.AgentClaude:
		return iconAgentClaude
	case core.AgentCodex:
		return iconAgentCodex
	case core.AgentAgy:
		return iconAgentAgy
	case core.AgentPi:
		return iconAgentPi
	case core.AgentOmp:
		return iconAgentOmp
	default:
		return iconTerminal
	}
}

// toolIcon maps normalized tool names across all 5 CLIs onto clean icons.
func toolIcon(name string) gfx.Icon {
	switch name {
	case "Bash", "bash", "exec_command", "run_command", "shell", "terminal":
		return iconTerminal
	case "Read", "read", "read_file", "view_file", "list_dir":
		return iconFileText
	case "Edit", "edit", "MultiEdit", "Write", "write", "write_file", "edit_file", "apply_patch":
		return iconPencil
	case "Grep", "grep", "Glob", "glob", "search", "grep_search", "find_by_name":
		return iconSearch
	case "WebFetch", "WebSearch", "search_web", "fetch_url":
		return iconGlobe
	case "Agent", "Task", "invoke_subagent", "subagent":
		return iconUsers
	default:
		return iconWrench
	}
}

// renderStatusDot draws a 6px Morandi status dot.
func renderStatusDot(color gfx.Color, size float32) {
	ui.Container().Size(size, size).Radius(theme.RadiusPill).Background(color).Shrink(0)
}

// renderAgentMark draws an understated 13px vector agent mark in the sidebar or menu.
func renderAgentMark(p theme.Palette, agent core.AgentKind, active bool) {
	_, fg, _ := p.AgentBadgeColors(agent)
	col := p.MutedForeground
	if active {
		col = fg
	}
	ui.Icon(agentIcon(agent)).Size(13, 13).Color(col).Shrink(0)
}

// renderAgentPill renders a subtle low-chroma pill badge for an agent in headers or menus.
func renderAgentPill(p theme.Palette, agent core.AgentKind) {
	bg, fg, border := p.AgentBadgeColors(agent)
	ui.Row().
		Items(ui.Center).
		Gap(4).
		PadSides(2, 7, 2, 6).
		Radius(theme.RadiusPill).
		Background(bg).
		Border(1, border).
		Shrink(0).
		Children(func() {
			ui.Icon(agentIcon(agent)).Size(10.5, 10.5).Color(fg).Shrink(0)
			ui.Text(agent.ShortLabel()).
				FontSize(theme.FontMeta).
				Weight(gfx.WeightMedium).
				Color(fg)
		})
}
