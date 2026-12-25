package prompt

import (
	"regexp"
	"strings"

	"alma-herdr/core"
)

// agy (Antigravity) renders subagent/tool approvals in a vertical-bar panel
// directly above its input box:
//
//	┃ self needs approval for Bash
//	┃ ──────────────────────────────
//	┃
//	┃ ● Bash(touch s5.txt)
//	┃
//	┃ ctrl+k approve · alt+j manage
//	──────────────────────────────────
//	>

var (
	reAgyApprovalKeys = regexp.MustCompile(`^ctrl\+k approve\b.*\balt\+j manage\b`)
	reAgyApprovalCall = regexp.MustCompile(`(?s)^[●•]\s*([\w.:-]+)\((.*)\)$`)
)

func agyApprovalRow(lines []string) int {
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-40; i-- {
		if !agyBar(lines[i]) || !reAgyApprovalKeys.MatchString(trimFrame(lines[i])) {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			t := trimFrame(lines[j])
			if t == "" {
				continue
			}
			if isRule(t) {
				return i
			}
			break
		}
		return -1
	}
	return -1
}

func agyBar(line string) bool {
	return strings.HasPrefix(strings.TrimLeft(line, " "), "┃")
}

// AgyApprovalOptions returns the multi-keystroke approval/denial options for
// agy's inline approval panel.
func AgyApprovalOptions() []core.PromptOption {
	return []core.PromptOption{
		{Number: "1", Label: "Yes, approve", Keys: [][]string{{"ctrl+k"}}},
		{Number: "2", Label: "No, deny", Keys: [][]string{{"alt+j"}, {"2"}, {"esc"}}},
	}
}

func agyApproval(lines []string) *core.PendingPrompt {
	k := agyApprovalRow(lines)
	if k < 0 {
		return nil
	}
	top := k
	for top > 0 && agyBar(lines[top-1]) {
		top--
	}
	var question string
	var body []string
	for i := top; i < k; i++ {
		t := trimFrame(lines[i])
		switch {
		case question == "" && t != "" && !isRule(t):
			question = t
		case question != "" && !isRule(t):
			body = append(body, t)
		}
	}
	if question == "" {
		question = "Approve this action?"
	}
	for len(body) > 0 && body[0] == "" {
		body = body[1:]
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}
	hints := trimFrame(lines[k])
	p := &core.PendingPrompt{
		Agent:    core.AgentAgy,
		Question: &question,
		Options:  AgyApprovalOptions(),
		Cursor:   -1,
		Hints:    &hints,
	}
	if len(body) > 0 {
		ctx := &core.PromptContext{Detail: []string{}, Notes: []string{}}
		if m := reAgyApprovalCall.FindStringSubmatch(strings.Join(body, "\n")); m != nil {
			cmd := m[2]
			ctx.Title = m[1]
			ctx.Command = &cmd
		} else {
			ctx.Detail = body
		}
		p.Context = ctx
	}
	return p
}

var reAgyMode = regexp.MustCompile(`^> ([A-Z][a-z-]+) mode: .*shift\+tab to cycle`)

// AgyMode reads the execution mode agy names in its empty input box
// ("> Auto mode: edits & safe commands auto-approved"), or "".
func AgyMode(screen string) string {
	lines := splitLines(StripAnsi(screen))
	for i := len(lines) - 1; i >= 0; i-- {
		if m := reAgyMode.FindStringSubmatch(trimFrame(lines[i])); m != nil {
			return strings.ToLower(m[1])
		}
	}
	return ""
}
