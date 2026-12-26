package prompt

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	// "[Pasted text #1 +12 lines]", "[Image #1]", "[Pasted Content 1288 chars]",
	// "[paste #1 +123 lines]": what the CLIs fold a long paste into, without the
	// blanks.
	rePasted       = regexp.MustCompile(`\[(?:Image|Pastedtext|paste)#\d+|\[PastedContent\d+chars\]`)
	reSlashCommand = regexp.MustCompile(`^/[\w:-]+(\s|$)`)
)

// composerText returns what waits in the agent's input box, bare. It is false
// when the screen shows no box.
func composerText(screen string) (string, bool) {
	lines := blankHcNotes(strings.Split(StripAnsi(screen), "\n"))
	from, to := codexComposerRow(lines), 0
	if from >= 0 {
		for to = from + 1; to < len(lines) && strings.TrimSpace(lines[to]) != ""; to++ {
		}
	} else {
		bottom := -1
		for i := len(lines) - 1; i >= 0; i-- {
			if !isBoxEdge(trimFrame(lines[i])) {
				continue
			}
			if bottom >= 0 && i+1 < bottom {
				if first := trimFrame(lines[i+1]); isPromptRow(first) && !rePromptOption.MatchString(first) {
					from, to = i+1, bottom
					break
				}
			}
			bottom = i
		}
		if from < 0 {
			return "", false
		}
	}
	text := strings.Join(lines[from:to], "")
	return bare(text), true
}

// bare leaves out what the box adds and takes away: blanks, and the characters
// frames and input marks are drawn with.
func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("│┃|─━═╭╮╰╯>❯›", r) {
			return -1
		}
		return r
	}, s)
}

// ComposerHolds reports whether the agent's input box still holds a message that
// was typed into it, or what the agent turned the paste into. known is false when
// the screen shows no box that could tell.
func ComposerHolds(screen, message string) (holds, known bool) {
	box, ok := composerText(screen)
	if !ok {
		return false, false
	}
	if rePasted.MatchString(box) {
		return true, true
	}
	sent := bare(message)
	// A short message could stand in the hint of an empty box.
	if len(sent) < 12 || len(box) < 12 {
		return box == sent, true
	}
	// Its start, or what is left of it in a box that shows the end.
	head := []rune(sent)
	return strings.Contains(box, string(head[:min(len(head), 40)])) || strings.Contains(sent, box), true
}

// IsSlashCommand reports whether a message is a command of the agent's own,
// such as /model, and not a path.
func IsSlashCommand(message string) bool { return reSlashCommand.MatchString(message) }
