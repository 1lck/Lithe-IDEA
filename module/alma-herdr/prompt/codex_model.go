package prompt

import (
	"slices"
	"strings"

	"alma-herdr/core"
)

// CodexFooter reads the display name (not necessarily a --model ID) and
// reasoning level below the current input. Never take a quoted footer from
// a previous turn, or interpret the shortcuts row as part of the name.
func CodexFooter(screen string) (model, effort string) {
	lines := splitLines(StripAnsi(screen))
	input := codexComposerRow(lines)
	if input < 0 {
		return "", ""
	}
	for i := len(lines) - 1; i > input; i-- {
		line := trimFrame(lines[i])
		if !reCodexFooter.MatchString(line) {
			continue
		}
		left, _, _ := strings.Cut(line, " · ")
		fields := strings.Fields(left)
		if len(fields) < 2 {
			break
		}
		level := strings.ToLower(fields[len(fields)-1])
		if !slices.Contains(core.AgentCodex.Efforts(), level) && level != "minimal" && level != "none" {
			break
		}
		return strings.Join(fields[:len(fields)-1], " "), level
	}
	return "", ""
}
