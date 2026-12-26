package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"alma-herdr/proc"
)

// ClaudeProcess is a running Claude Code process, as it registers itself in
// ~/.claude/sessions/<pid>.json.
type ClaudeProcess struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Name      string `json:"name"`
	Status    string `json:"status"` // "busy" while a turn runs
}

// Busy reports whether the process is in the middle of a turn.
func (p ClaudeProcess) Busy() bool { return p.Status == "busy" }

// ClaudeProcesses returns the running Claude Code processes by session ID.
func ClaudeProcesses(opts DiscoverOptions) map[string]ClaudeProcess {
	out := map[string]ClaudeProcess{}
	for _, projects := range claudeProjectRoots(opts) {
		dir := filepath.Join(filepath.Dir(projects), "sessions")
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			var p ClaudeProcess
			if json.Unmarshal(raw, &p) != nil || p.SessionID == "" || !proc.Alive(p.PID) {
				continue
			}
			out[p.SessionID] = p
		}
	}
	return out
}
