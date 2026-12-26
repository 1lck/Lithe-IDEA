package core

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AgentStatus represents the current attention/execution state of an agent session.
type AgentStatus string

const (
	StatusBlocked      AgentStatus = "blocked"      // waiting on user approval, answer, or limit
	StatusWorking      AgentStatus = "working"      // actively generating or running tools
	StatusDone         AgentStatus = "done"         // finished a turn and awaiting review
	StatusIdle         AgentStatus = "idle"         // settled and ready for a new prompt
	StatusDisconnected AgentStatus = "disconnected" // CLI exited or PTY disconnected
)

var statusRank = map[AgentStatus]int{
	StatusBlocked:      0,
	StatusDone:         1,
	StatusWorking:      2,
	StatusIdle:         3,
	StatusDisconnected: 4,
}

// ParseAgentStatus normalizes a string status, falling back to StatusIdle.
func ParseAgentStatus(raw string) AgentStatus {
	s := AgentStatus(strings.ToLower(strings.TrimSpace(raw)))
	if _, ok := statusRank[s]; ok {
		return s
	}
	return StatusIdle
}

// Valid reports whether s is a recognized AgentStatus.
func (s AgentStatus) Valid() bool {
	_, ok := statusRank[s]
	return ok
}

// NeedsYou reports whether the session requires the user's attention.
func (s AgentStatus) NeedsYou() bool {
	return s == StatusBlocked || s == StatusDone
}

// CompareStatus orders statuses by attention priority (lower sorts first).
func CompareStatus(a, b AgentStatus) int {
	ra, okA := statusRank[a]
	if !okA {
		ra = len(statusRank)
	}
	rb, okB := statusRank[b]
	if !okB {
		rb = len(statusRank)
	}
	return ra - rb
}

// BlockedKind narrows StatusBlocked for banner and badge presentation.
const (
	BlockedAsk          = "ask"
	BlockedApprove      = "approve"
	BlockedUsageLimit   = "usage_limit"
	BlockedDisconnected = "disconnected"
)

// PermissionMode tiers for interactive coding agents.
const (
	PermissionAsk    = "ask"
	PermissionAuto   = "auto"
	PermissionBypass = "bypass"
)

// Workspace groups sessions belonging to one repository or project directory.
type Workspace struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Folder    string `json:"folder,omitempty"`
	GitRepo   bool   `json:"git_repo,omitempty"`
	GitBranch string `json:"git_branch,omitempty"`
	Machine   string `json:"machine,omitempty"`
}

// Title formats the workspace label, appending machine when remote.
func (w Workspace) Title() string {
	if w.Machine == "" {
		return w.Label
	}
	return w.Label + " · " + w.Machine
}

// Session represents one coding agent conversation and its backing terminal pane.
type Session struct {
	ID             string          `json:"id"`
	WorkspaceID    string          `json:"workspace_id"`
	Title          string          `json:"title"`
	TurnTitle      string          `json:"turn_title,omitempty"`
	Agent          AgentKind       `json:"agent"`
	Status         AgentStatus     `json:"status"`
	BlockedKind    string          `json:"blocked_kind,omitempty"`
	Cwd            string          `json:"cwd,omitempty"`
	GitBranch      string          `json:"git_branch,omitempty"`
	TranscriptPath string          `json:"transcript_path,omitempty"`
	SessionID      string          `json:"session_id,omitempty"`
	PermissionMode string          `json:"permission_mode,omitempty"`
	Settings       AgentSettings   `json:"settings"`
	LastActive     time.Time       `json:"last_active"`
	TurnStartedAt  time.Time       `json:"turn_started_at,omitempty"`
	Activity       string          `json:"activity,omitempty"`
	StatusLine     StatusLine      `json:"status_line"`
	Suggestion     string          `json:"suggestion,omitempty"`
	PendingPrompt  *PendingPrompt  `json:"pending_prompt,omitempty"`
	Todos          []TodoItem      `json:"todos,omitempty"`
	Queued         []QueuedMessage `json:"queued,omitempty"`
	ParentID       string          `json:"parent_id,omitempty"`
	Sleeping       bool            `json:"sleeping,omitempty"`
	Unread         bool            `json:"unread,omitempty"`

	// Attached reports that this app holds the CLI's terminal, so messages and
	// keys reach it directly. A session that is not attached is read from disk;
	// sending to it resumes it first.
	Attached bool `json:"attached,omitempty"`
	// Connecting is set while the CLI is being started or resumed.
	Connecting bool `json:"connecting,omitempty"`
	// External reports that another process is running this session right now.
	// Two processes must not write one transcript, so it is read-only here.
	External bool `json:"external,omitempty"`
	// Archived reports that the user put this conversation away.
	Archived bool `json:"archived,omitempty"`

	// UsageLimit is the limit the conversation stands at, and Resume the message
	// that goes on with it by itself once that is lifted.
	UsageLimit *UsageLimit      `json:"usage_limit,omitempty"`
	Resume     *ScheduledResume `json:"resume,omitempty"`

	// Landed and PullRequest are what became of the work; nil when not known.
	Landed      *Landed      `json:"landed,omitempty"`
	PullRequest *PullRequest `json:"pull_request,omitempty"`
}

// DisplayTitle returns the best human-readable headline for a session.
func (s Session) DisplayTitle() string {
	if t := strings.TrimSpace(s.Title); t != "" {
		return t
	}
	if t := strings.TrimSpace(s.TurnTitle); t != "" {
		return t
	}
	if s.Agent.Valid() {
		return s.Agent.DisplayName()
	}
	return s.ID
}

// NeedsAttention reports whether the session should surface in "Needs you". One
// that goes on by itself does not.
func (s Session) NeedsAttention() bool {
	return s.PendingPrompt != nil || s.Status == StatusBlocked && !s.Snoozed()
}

// Snoozed reports whether the session waits for a usage limit to be lifted.
func (s Session) Snoozed() bool { return s.Resume != nil && s.PendingPrompt == nil }

// NormalizePermissionMode maps the mode names the CLIs write to their
// transcripts onto the permission tiers. A name it does not know comes back
// unchanged, so the UI never shows a session as more careful than it is.
func NormalizePermissionMode(mode string) string {
	mode = strings.TrimSpace(mode)
	switch strings.ToLower(mode) {
	case PermissionBypass, "bypasspermissions", "yolo":
		return PermissionBypass
	case PermissionAuto, "acceptedits", "accept-edits", "dontask", "write":
		return PermissionAuto
	case PermissionAsk, "default", "manual", "always-ask":
		return PermissionAsk
	default:
		return mode
	}
}

// EffectivePermissionMode returns the session's permission tier ("ask", "auto"
// or "bypass"), another mode by the CLI's own name (such as "plan"), or "" when
// the CLI has not said which one it is in.
func (s Session) EffectivePermissionMode() string {
	mode := s.PermissionMode
	if mode == "" {
		mode = s.Settings.PermissionMode
	}
	return NormalizePermissionMode(mode)
}

// EffectiveGitBranch returns the git branch from Session or its AgentSettings.
func (s Session) EffectiveGitBranch() string {
	if s.GitBranch != "" {
		return s.GitBranch
	}
	return s.Settings.GitBranch
}

// ShortCwd abbreviates a POSIX home directory prefix to "~".
func ShortCwd(cwd string) string {
	if cwd == "" {
		return ""
	}
	for _, homeRoot := range [...]string{"/Users/", "/home/"} {
		if rest, ok := strings.CutPrefix(cwd, homeRoot); ok {
			if idx := strings.IndexByte(rest, '/'); idx > 0 {
				return "~" + rest[idx:]
			} else if idx < 0 && rest != "" {
				return "~"
			}
		}
	}
	if cwd == "/root" || strings.HasPrefix(cwd, "/root/") {
		return "~" + cwd[len("/root"):]
	}
	return cwd
}

// CompactTokens formats token counts for context meters (e.g. 1234 -> "1.2k", 48000 -> "48k").
func CompactTokens(n int) string {
	if n <= 0 {
		return "0"
	}
	f := float64(n)
	trim := func(x float64) string {
		return strings.TrimSuffix(strconv.FormatFloat(x, 'f', 1, 64), ".0")
	}
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 10_000:
		return trim(f/1000) + "k"
	case n < 1_000_000:
		return fmt.Sprintf("%dk", int(math.Round(f/1000)))
	default:
		return trim(f/1_000_000) + "M"
	}
}

var reClaudeModel = regexp.MustCompile(`(?i)^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?(\[1m\])?$`)

// ModelDisplayName converts raw model IDs into concise chip labels.
func ModelDisplayName(model string) string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return ""
	}
	if m := reClaudeModel.FindStringSubmatch(trimmed); m != nil {
		ver := m[2]
		if m[3] != "" {
			ver += "." + m[3]
		}
		family := strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:])
		out := family + " " + ver
		if m[4] != "" {
			out += " (1M)"
		}
		return out
	}
	base, oneM := strings.CutSuffix(strings.ToLower(trimmed), "[1m]")
	switch base {
	case "opus":
		if oneM {
			return "Opus (1M)"
		}
		return "Opus"
	case "sonnet":
		if oneM {
			return "Sonnet (1M)"
		}
		return "Sonnet"
	case "haiku":
		if oneM {
			return "Haiku (1M)"
		}
		return "Haiku"
	}
	return trimmed
}

// TruncateMiddle shortens text in the middle to at most maxRunes runes, keeping the tail biased.
func TruncateMiddle(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(text)
	if len(r) <= maxRunes {
		return text
	}
	if maxRunes == 1 {
		return "…"
	}
	keepEnd := int(math.Ceil(float64(maxRunes-1) * 0.6))
	keepStart := maxRunes - 1 - keepEnd
	return string(r[:keepStart]) + "…" + string(r[len(r)-keepEnd:])
}
