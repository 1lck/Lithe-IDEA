package prompt

import (
	"strings"

	"alma-herdr/core"
)

// PendingCalls extracts the latest turn's unfinished tool calls (a question
// awaiting an answer or a command awaiting permission) from transcript items.
func PendingCalls(items []core.ChatItem) []core.ToolCall {
	if len(items) > 40 {
		items = items[len(items)-40:]
	}
	var out []core.ToolCall
	for _, it := range items {
		if it.Tool != nil && !it.Tool.Done {
			out = append(out, *it.Tool)
		}
	}
	return out
}

func isShellToolName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "bash", "exec_command", "run_command", "shell", "terminal", "run_shell_command":
		return true
	default:
		return false
	}
}

func toolCallCommand(call core.ToolCall) string {
	if s := strings.TrimSpace(call.Command); s != "" {
		return s
	}
	if call.Input == nil {
		return ""
	}
	for _, k := range []string{"command", "cmd", "CommandLine"} {
		if s, ok := call.Input[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// AlignPrompt returns a copy of p enriched with full question/option labels,
// descriptions, or full untruncated command text matched against pending
// transcript tool calls. p itself is not mutated.
func AlignPrompt(p *core.PendingPrompt, calls []core.ToolCall) *core.PendingPrompt {
	if p == nil {
		return nil
	}
	out := *p
	out.Options = append([]core.PromptOption(nil), p.Options...)

	// 1. Align AskUserQuestion / ask_user_question prompts.
	for k := len(calls) - 1; k >= 0; k-- {
		call := calls[k]
		if call.Name != "AskUserQuestion" && call.Name != "ask_user_question" {
			continue
		}
		questions, _ := call.Input["questions"].([]any)
		var best map[string]any
		bestScore := 0
		for _, raw := range questions {
			q, _ := raw.(map[string]any)
			labels := alignLabels(q)
			if len(labels) == 0 || len(labels) > len(p.Options) {
				continue
			}
			score := 0
			for i, l := range labels {
				if alignSameStart(l, p.Options[i].Label) {
					score++
				}
			}
			if score >= max(1, (len(labels)+1)/2) && score > bestScore {
				best, bestScore = q, score
			}
		}
		if best == nil {
			continue
		}
		choices, _ := best["options"].([]any)
		for i, raw := range choices {
			if l, ok := raw.(string); ok {
				out.Options[i].Label = l
				continue
			}
			choice, _ := raw.(map[string]any)
			if l, ok := choice["label"].(string); ok {
				out.Options[i].Label = l
			}
			d, _ := choice["description"].(string)
			out.Options[i].Detail = d
		}
		for i := len(choices); i < len(out.Options); i++ {
			out.Options[i].Label = alignOwnColumn(out.Options[i].Label)
		}
		if q, ok := best["question"].(string); ok {
			out.Question = &q
		}
		out.Header = nil
		if h, ok := best["header"].(string); ok && h != "" {
			out.Header = &h
		}
		out.Context = nil
		return &out
	}

	// 2. Strip side-panel debris past wide gaps on permission prompts.
	for i := range out.Options {
		out.Options[i].Label = alignOwnColumn(out.Options[i].Label)
	}
	if out.Question != nil {
		q := alignOwnColumn(*out.Question)
		out.Question = &q
	}

	// 3. Match truncated or clipped screen command against pending shell ToolCall.
	if p.Context != nil && p.Context.Command != nil {
		rawSeen := trimPromptEllipsis(*p.Context.Command)
		seenBare := alignBare(rawSeen)
		seen := []rune(seenBare)
		var matched *core.ToolCall
		var matchedCmd string
		for k := len(calls) - 1; k >= 0 && len(seen) > 0; k-- {
			call := calls[k]
			if !isShellToolName(call.Name) {
				continue
			}
			command := toolCallCommand(call)
			whole := alignBare(command)
			if whole == "" {
				continue
			}
			if p.Context.Clipped {
				n := min(32, len(seen))
				if n < 8 || !strings.Contains(whole, string(seen[:n])) || !alignCommandMatches(rawSeen, whole) {
					continue
				}
			} else {
				wholeRunes := []rune(whole)
				n := min(24, len(seen), len(wholeRunes))
				if n < 4 || string(seen[:n]) != string(wholeRunes[:n]) || !alignCommandMatches(rawSeen, whole) {
					continue
				}
			}
			if seenBare == whole {
				c := call
				matched, matchedCmd = &c, command
				break
			}
			if matched == nil {
				c := call
				matched, matchedCmd = &c, command
			}
		}
		if matched != nil {
			ctx := *p.Context
			cmd := matchedCmd
			ctx.Command = &cmd
			ctx.FromCall = true
			if ctx.Title == "" {
				ctx.Title = "Bash command"
			}
			if d, _ := matched.Input["description"].(string); d != "" {
				ctx.Detail = []string{d}
			}
			out.Context = &ctx
		}
	}
	return &out
}

func trimPromptEllipsis(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "…"), "...")
}

func alignCommandMatches(rawSeen, whole string) bool {
	tokens := strings.Fields(trimPromptEllipsis(rawSeen))
	if len(tokens) == 0 {
		return false
	}
	pos := 0
	for _, tok := range tokens {
		tok = trimPromptEllipsis(tok)
		if tok == "" {
			continue
		}
		i := strings.Index(whole[pos:], tok)
		if i < 0 {
			return false
		}
		pos += i + len(tok)
	}
	return pos > 0
}

func alignLabels(q map[string]any) []string {
	opts, _ := q["options"].([]any)
	labels := make([]string, len(opts))
	for i, raw := range opts {
		switch o := raw.(type) {
		case string:
			labels[i] = o
		case map[string]any:
			labels[i], _ = o["label"].(string)
		}
	}
	return labels
}

func alignSqueezed(s string) string { return strings.Join(strings.Fields(s), " ") }

func alignBare(s string) string { return strings.Join(strings.Fields(s), "") }

func alignFlat(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '│' || r == '┃' || r == '║' {
			return -1
		}
		return r
	}, alignBare(s))
}

func alignSameStart(word, seen string) bool {
	a, b := []rune(alignSqueezed(word)), []rune(alignSqueezed(seen))
	n := min(12, len(a), len(b))
	return n > 0 && string(a[:n]) == string(b[:n])
}

func alignOwnColumn(label string) string {
	if i := strings.Index(label, "   "); i >= 0 {
		return strings.TrimSpace(label[:i])
	}
	return label
}

// PromptFromCall builds a PendingPrompt directly from a pending AskUserQuestion
// / ask_user_question tool call when the screen could not be parsed cleanly.
func PromptFromCall(calls []core.ToolCall, screen string) *core.PendingPrompt {
	var call *core.ToolCall
	for k := len(calls) - 1; k >= 0; k-- {
		if calls[k].Name == "AskUserQuestion" || calls[k].Name == "ask_user_question" {
			call = &calls[k]
			break
		}
	}
	if call == nil {
		return nil
	}
	questions, _ := call.Input["questions"].([]any)
	if len(questions) == 0 {
		return nil
	}
	seen := alignFlat(StripAnsi(screen))
	q, _ := questions[0].(map[string]any)
	for _, raw := range questions {
		c, _ := raw.(map[string]any)
		text, _ := c["question"].(string)
		if words := []rune(alignFlat(text)); len(words) >= 8 && strings.Contains(seen, string(words[:min(24, len(words))])) {
			q = c
			break
		}
	}
	question, _ := q["question"].(string)
	if question == "" {
		return nil
	}
	multi, _ := q["multiSelect"].(bool)
	out := &core.PendingPrompt{Question: &question, Cursor: -1, Cancel: true, FromCall: true}
	choices, _ := q["options"].([]any)
	for i, raw := range choices {
		o := core.PromptOption{Number: itoa(i + 1)}
		switch c := raw.(type) {
		case string:
			o.Label = c
		case map[string]any:
			o.Label, _ = c["label"].(string)
			o.Detail, _ = c["description"].(string)
		}
		if multi {
			f := false
			o.Checked = &f
		}
		out.Options = append(out.Options, o)
	}
	if len(out.Options) == 0 {
		return nil
	}
	if call.Name == "AskUserQuestion" && !multi {
		for _, l := range []string{"Type something.", "Chat about this"} {
			out.Options = append(out.Options, core.PromptOption{
				Number: itoa(len(out.Options) + 1),
				Label:  l,
			})
		}
	}
	if h, ok := q["header"].(string); ok && h != "" {
		out.Header = &h
	}
	return out
}

// PromptShown reports whether screen currently displays p's question and first numbered choice.
func PromptShown(p *core.PendingPrompt, screen string) bool {
	if p == nil || p.Question == nil || len(p.Options) == 0 {
		return false
	}
	seen := alignFlat(StripAnsi(screen))
	q := []rune(alignFlat(*p.Question))
	first := []rune(alignFlat("1. " + p.Options[0].Label))
	return strings.Contains(seen, string(q[:min(24, len(q))])) && strings.Contains(seen, string(first[:min(16, len(first))]))
}

// PromptIndex maps an option index chosen on a FromCall prompt to its index in
// the live screen-parsed prompt.
func PromptIndex(i int, seen, now *core.PendingPrompt) int {
	if seen == nil || now == nil || !seen.FromCall || now.FromCall || i < 0 || i >= len(seen.Options) {
		return i
	}
	label := seen.Options[i].Label
	for k, o := range now.Options {
		if o.Label == label {
			return k
		}
	}
	trimmed := strings.TrimRight(label, ".")
	for k, o := range now.Options {
		if strings.HasPrefix(o.Label, trimmed) {
			return k
		}
	}
	return i
}
