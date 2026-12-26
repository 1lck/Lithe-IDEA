package prompt

import (
	"regexp"
	"strings"

	"alma-herdr/core"
)

// ComposerReady reports whether the screen shows the agent's own input box with
// nothing in front of it, so that text typed now becomes a message.
//
// It answers yes only when it recognizes the box. A dialog it cannot read must
// not count as ready: Enter would then pick whatever that dialog has selected,
// such as "Yes, I trust this folder".
func ComposerReady(agent core.AgentKind, screen string) bool {
	if ParsePromptForAgent(agent, screen) != nil || ScreenDialog(screen) {
		return false
	}
	if InputBoxShows(screen) {
		return true
	}
	lines := blankHcNotes(strings.Split(StripAnsi(screen), "\n"))
	if InputBoxBelow(lines, -1) {
		return true
	}
	return agent == core.AgentOmp && ompComposerRow(lines)
}

// "GPT-6.3 Astra low · ~/Dev/demo", on Windows "~\Dev\demo" or "D:\demo"
var reCodexFooter = regexp.MustCompile(`\S · ([~/]|[A-Za-z]:\\)\S*(\s|$)`)

// codexComposerRow finds Codex's input line where it is drawn as a shaded block,
// without rules around it: a `›` row with the model and the folder below. In a
// dialog that mark stands before a numbered option, and the folder is gone.
func codexComposerRow(lines []string) int {
	footer := -1
	for i := len(lines) - 1; i >= 0; i-- {
		t := trimFrame(lines[i])
		if footer < 0 && reCodexFooter.MatchString(t) {
			footer = i
		}
		if strings.HasPrefix(t, "›") {
			if footer < 0 || !isPromptRow(t) || rePromptOption.MatchString(t) {
				return -1
			}
			return i
		}
	}
	return -1
}

// ompComposerRow finds omp's input line: a `╰─` row right under the band that
// starts with the π mark.
func ompComposerRow(lines []string) bool {
	for i := len(lines) - 1; i > 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			continue
		}
		if t != "╰─" && !strings.HasPrefix(t, "╰─ ") {
			return false
		}
		return strings.HasPrefix(strings.TrimLeft(lines[i-1], " ╭─"), "π")
	}
	return false
}
