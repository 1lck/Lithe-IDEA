package prompt

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"alma-herdr/core"
)

// omp (oh-my-pi) renders:
// 1. Framed tool-approval boxes docked above its composer (Unicode or ASCII border)
// 2. Framed /switch model picker sheets at the bottom of the pane.

var (
	reOmpApprovalTopUni   = regexp.MustCompile(`^[╭┌]─\s*(.*?)\s*─+[╮┐]$`)
	reOmpApprovalTopASCII = regexp.MustCompile(`^\+-\s*(.*?)\s*-+\+$`)
	reOmpApprovalHints    = regexp.MustCompile(`(?i)(?:\bchoose\b.*\bselect\b|\bdeny and send\b|\bapprove\b.*\bdeny\b|\bapprove\s*·)`)
	reOmpApprovalSelect   = regexp.MustCompile(`(?i)\b(?:choose|select|deny and send)\b`)
	reOmpApprovalDrafting = regexp.MustCompile(`(?i)\bdeny and send\b`)
	reOmpApprovalCursor   = regexp.MustCompile("^([❯›→▶➤>]|" + "\uf054" + `)\s+(\S.*)$`)
	reOmpApprovalRemember = regexp.MustCompile("^(?:(☐|\\[ \\]|" + "\uf096" + ")|(☑|▣|\\[[xX]\\]|" + "\uf14a" + `))\s+(Rem\S*.*)$`)
	reOmpApprovalApprove  = regexp.MustCompile(`^(?:Always\s+)?Approve(?:\b|…|\.\.\.|$)`)
	reOmpApprovalDeny     = regexp.MustCompile(`^Deny(?:\b|…|\.\.\.|$)`)

	reOmpSheetTitle  = regexp.MustCompile(`^\s*╭─\s*(\S.*?)\s*─+╮\s*$`)
	reOmpSheetSearch = regexp.MustCompile(`^(\S{1,4}\s+)?>(\s|$)`)
	reOmpSheetCursor = regexp.MustCompile(`^[❯›→▶>]\s+(\S.*)$`)
	reOmpSheetGap    = regexp.MustCompile(`\s{2,}`)
)

const ompApprovalDetailRows = 8

func isOmpApprovalBottom(t string) (ascii, ok bool) {
	if utf8.RuneCountInString(t) < 6 {
		return false, false
	}
	if strings.HasPrefix(t, "╰") && strings.HasSuffix(t, "╯") {
		return false, allIn(t[len("╰"):len(t)-len("╯")], "─")
	}
	if strings.HasPrefix(t, "└") && strings.HasSuffix(t, "┘") {
		return false, allIn(t[len("└"):len(t)-len("┘")], "─")
	}
	if strings.HasPrefix(t, "+") && strings.HasSuffix(t, "+") {
		return true, allIn(t[1:len(t)-1], "-")
	}
	return false, false
}

func isOmpApprovalRule(t string, ascii bool) bool {
	if utf8.RuneCountInString(t) < 6 {
		return false
	}
	if ascii {
		return strings.HasPrefix(t, "+") && strings.HasSuffix(t, "+") && allIn(t[1:len(t)-1], "-")
	}
	return strings.HasPrefix(t, "├") && strings.HasSuffix(t, "┤") && allIn(t[len("├"):len(t)-len("┤")], "─")
}

func ompApprovalInner(line string, ascii bool) (string, bool) {
	t := strings.TrimSpace(line)
	v := "│"
	if ascii {
		v = "|"
	}
	if len(t) < 2*len(v) || !strings.HasPrefix(t, v) || !strings.HasSuffix(t, v) {
		return "", false
	}
	s := t[len(v) : len(t)-len(v)]
	s = strings.TrimPrefix(s, " ")
	s = strings.TrimSuffix(s, " ")
	return s, true
}

func ompApprovalTopTitle(line string, ascii bool) (string, bool) {
	t := strings.TrimSpace(line)
	if utf8.RuneCountInString(t) < 6 {
		return "", false
	}
	if ascii {
		m := reOmpApprovalTopASCII.FindStringSubmatch(t)
		if m == nil {
			return "", false
		}
		return strings.TrimSpace(m[1]), true
	}
	if !((strings.HasPrefix(t, "╭") && strings.HasSuffix(t, "╮")) || (strings.HasPrefix(t, "┌") && strings.HasSuffix(t, "┐"))) {
		return "", false
	}
	m := reOmpApprovalTopUni.FindStringSubmatch(t)
	if m == nil {
		return "", false
	}
	return strings.TrimSpace(m[1]), true
}

type ompApprovalChoiceKind uint8

const (
	ompChoiceApprove ompApprovalChoiceKind = iota + 1
	ompChoiceRemember
	ompChoiceDeny
)

type ompApprovalChoiceRow struct {
	kind     ompApprovalChoiceKind
	label    string
	selected bool
	checked  *bool
}

func parseOmpApprovalChoice(inner string) (ompApprovalChoiceRow, bool) {
	s := strings.TrimRight(inner, " \t")
	var selected bool
	var rest string
	if m := reOmpApprovalCursor.FindStringSubmatch(s); m != nil {
		selected = true
		rest = strings.TrimSpace(m[2])
	} else if strings.HasPrefix(s, "  ") && len(s) > 2 && s[2] != ' ' && s[2] != '\t' {
		rest = strings.TrimSpace(s[2:])
	} else {
		return ompApprovalChoiceRow{}, false
	}
	if reOmpApprovalDeny.MatchString(rest) {
		return ompApprovalChoiceRow{kind: ompChoiceDeny, label: rest, selected: selected}, true
	}
	if reOmpApprovalApprove.MatchString(rest) {
		return ompApprovalChoiceRow{kind: ompChoiceApprove, label: rest, selected: selected}, true
	}
	if m := reOmpApprovalRemember.FindStringSubmatch(rest); m != nil {
		v := m[2] != ""
		return ompApprovalChoiceRow{kind: ompChoiceRemember, label: strings.TrimSpace(m[3]), selected: selected, checked: &v}, true
	}
	return ompApprovalChoiceRow{}, false
}

func extractOmpApprovalChoices(rawInner []string) ([]ompApprovalChoiceRow, bool) {
	k := len(rawInner) - 1
	if k < 1 {
		return nil, false
	}
	deny, ok := parseOmpApprovalChoice(rawInner[k])
	if !ok || deny.kind != ompChoiceDeny {
		return nil, false
	}
	rev := []ompApprovalChoiceRow{deny}
	k--

	c, ok := parseOmpApprovalChoice(rawInner[k])
	if !ok || c.kind != ompChoiceApprove {
		return nil, false
	}
	once := c
	if c.label != "Approve" && c.label != "Approve Once" {
		rev = append(rev, c)
		k--
		if k < 0 {
			return nil, false
		}
		once, ok = parseOmpApprovalChoice(rawInner[k])
		if !ok || once.kind != ompChoiceApprove || (once.label != "Approve" && once.label != "Approve Once") {
			return nil, false
		}
	}
	rev = append(rev, once)
	k--

	if once.label == "Approve Once" {
		for k >= 0 {
			g, ok := parseOmpApprovalChoice(rawInner[k])
			if !ok {
				break
			}
			if g.kind == ompChoiceRemember {
				rev = append(rev, g)
				break
			}
			if g.kind == ompChoiceApprove {
				rev = append(rev, g)
				k--
				continue
			}
			break
		}
	}
	choices := make([]ompApprovalChoiceRow, len(rev))
	for i := range rev {
		choices[i] = rev[len(rev)-1-i]
	}
	return choices, len(choices) >= 2
}

func ompApprovalRow(lines []string) int {
	_, row := parseOmpApproval(lines)
	return row
}

func ompApproval(lines []string) *core.PendingPrompt {
	p, _ := parseOmpApproval(lines)
	return p
}

func parseOmpApproval(lines []string) (*core.PendingPrompt, int) {
	nonBlank := 0
	for bottom := len(lines) - 1; bottom >= 0 && nonBlank < 16; bottom-- {
		t := strings.TrimSpace(lines[bottom])
		if t == "" {
			continue
		}
		nonBlank++
		ascii, ok := isOmpApprovalBottom(t)
		if !ok || bottom < 5 {
			continue
		}
		hintIdx := bottom - 1
		hintInner, ok := ompApprovalInner(lines[hintIdx], ascii)
		if !ok {
			continue
		}
		hints := strings.TrimSpace(hintInner)
		if !reOmpApprovalHints.MatchString(hints) {
			continue
		}
		ruleIdx := bottom - 2
		if !isOmpApprovalRule(strings.TrimSpace(lines[ruleIdx]), ascii) {
			continue
		}
		top := -1
		title := ""
		for i := ruleIdx - 1; i >= 0 && ruleIdx-i <= 32; i-- {
			if tt, ok := ompApprovalTopTitle(lines[i], ascii); ok {
				top = i
				title = tt
				break
			}
			if _, ok := ompApprovalInner(lines[i], ascii); !ok {
				break
			}
		}
		if top < 0 || ruleIdx-top-1 < 2 {
			continue
		}
		rawInner := make([]string, 0, ruleIdx-top-1)
		for i := top + 1; i < ruleIdx; i++ {
			s, _ := ompApprovalInner(lines[i], ascii)
			rawInner = append(rawInner, s)
		}
		choices, ok := extractOmpApprovalChoices(rawInner)
		if !ok {
			continue
		}
		cursor, cursorCount := -1, 0
		for i, c := range choices {
			if c.selected {
				cursor = i
				cursorCount++
			}
		}
		if cursorCount != 1 {
			continue
		}

		choiceStart := len(rawInner) - len(choices)
		detailRaw := append([]string(nil), rawInner[:choiceStart]...)
		if len(detailRaw) == ompApprovalDetailRows {
			allBar, hasThumb := true, false
			for _, d := range detailRaw {
				if strings.HasSuffix(d, "█") {
					hasThumb = true
				} else if !strings.HasSuffix(d, "│") {
					allBar = false
					break
				}
			}
			if allBar && hasThumb {
				for i, d := range detailRaw {
					if strings.HasSuffix(d, "█") {
						detailRaw[i] = strings.TrimSuffix(d, "█")
					} else {
						detailRaw[i] = strings.TrimSuffix(d, "│")
					}
				}
			}
		}
		details := make([]string, len(detailRaw))
		for i, d := range detailRaw {
			details[i] = strings.TrimRight(d, " \t")
		}
		for len(details) > 0 && strings.TrimSpace(details[0]) == "" {
			details = details[1:]
		}
		for len(details) > 0 && strings.TrimSpace(details[len(details)-1]) == "" {
			details = details[:len(details)-1]
		}

		question := title
		if question == "" {
			question = "Approve this action?"
		}
		strict := !reOmpApprovalSelect.MatchString(hints)
		draftingDeny := !strict && reOmpApprovalDrafting.MatchString(hints) && choices[cursor].kind == ompChoiceDeny
		p := &core.PendingPrompt{
			Agent:    core.AgentOmp,
			Question: &question,
			Cursor:   cursor,
			Bare:     true,
			Cancel:   true,
			Hints:    &hints,
		}
		if strict || draftingDeny {
			onceLabel := "Approve"
			for _, c := range choices {
				if c.label == "Approve" || c.label == "Approve Once" {
					onceLabel = c.label
					break
				}
			}
			denyLabel := choices[len(choices)-1].label
			denyKey := "esc"
			if draftingDeny {
				denyKey = "enter"
			}
			p.Cursor = -1
			p.Options = []core.PromptOption{
				{Number: "1", Label: onceLabel, Keys: [][]string{{"ctrl+q"}}},
				{Number: "2", Label: denyLabel, Keys: [][]string{{denyKey}}},
			}
		} else {
			p.Options = make([]core.PromptOption, len(choices))
			for i, c := range choices {
				p.Options[i] = core.PromptOption{
					Number:   itoa(i + 1),
					Label:    c.label,
					Selected: c.selected,
					Checked:  c.checked,
				}
			}
		}
		if len(details) > 0 {
			p.Context = ompApprovalContext(details)
		}
		return p, hintIdx
	}
	return nil, -1
}

func ompApprovalContext(details []string) *core.PromptContext {
	var cmd string
	cmdCount := 0
	detail := []string{}
	notes := []string{}
	canExtract := true
	for _, d := range details {
		if rest, ok := strings.CutPrefix(d, "Command: "); ok && strings.TrimSpace(rest) != "" {
			cmd = strings.TrimSpace(rest)
			cmdCount++
		} else if rest, ok := strings.CutPrefix(d, "Reason: "); ok && strings.TrimSpace(rest) != "" {
			notes = append(notes, strings.TrimSpace(rest))
		} else if strings.HasPrefix(d, "Origin: ") {
			detail = append(detail, d)
		} else {
			canExtract = false
			break
		}
	}
	if canExtract && cmdCount == 1 {
		return &core.PromptContext{Title: "", Detail: detail, Command: &cmd, Notes: notes}
	}
	raw := strings.Join(details, "\n")
	return &core.PromptContext{Title: "", Detail: []string{}, Notes: []string{}, Raw: &raw}
}

// ompSwitchSheet parses omp's framed /switch (and alt+p) model picker sheet.
func ompSwitchSheet(lines []string) *core.PendingPrompt {
	bottom := len(lines) - 1
	for bottom >= 0 && strings.TrimSpace(lines[bottom]) == "" {
		bottom--
	}
	if bottom < 4 {
		return nil
	}
	if t := strings.TrimSpace(lines[bottom]); !strings.HasPrefix(t, "╰─") || !strings.HasSuffix(t, "╯") {
		return nil
	}
	if !strings.HasPrefix(trimFrame(lines[bottom-1]), "↑/↓ ") {
		return nil
	}
	top := -1
	for i := bottom - 1; i >= 0 && bottom-i <= 40; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "╭") {
			top = i
			break
		}
	}
	if top < 0 {
		return nil
	}
	m := reOmpSheetTitle.FindStringSubmatch(lines[top])
	if m == nil {
		return nil
	}
	title := m[1]
	search := -1
	for i := top + 1; i < bottom-1 && i <= top+3; i++ {
		if reOmpSheetSearch.MatchString(trimFrame(lines[i])) {
			search = i
			break
		}
	}
	if search < 0 {
		return nil
	}
	first := search + 1
	if first < bottom-1 && ompSheetRow(lines[first]) == "" {
		first++
	}
	hints := trimFrame(lines[bottom-1])
	p := &core.PendingPrompt{
		Agent:    core.AgentOmp,
		Question: &title,
		Cursor:   -1,
		Bare:     true,
		Cancel:   true,
		Hints:    &hints,
	}
	for i := first; i < bottom-1; i++ {
		t := ompSheetRow(lines[i])
		if t == "" {
			break
		}
		if isRule(t) {
			continue
		}
		selected := false
		if c := reOmpSheetCursor.FindStringSubmatch(t); c != nil {
			t, selected = c[1], true
		}
		label := ompSheetName(t)
		if label == "" {
			continue
		}
		if selected {
			p.Cursor = len(p.Options)
		}
		p.Options = append(p.Options, core.PromptOption{
			Number:   itoa(len(p.Options) + 1),
			Label:    label,
			Selected: selected,
		})
	}
	if p.Cursor < 0 {
		return nil
	}
	return p
}

func ompSheetRow(line string) string {
	return strings.TrimRight(trimFrame(line), "█│ \t")
}

func ompSheetName(t string) string {
	if loc := reOmpSheetGap.FindStringIndex(t); loc != nil {
		t = t[:loc[0]]
	} else if i := strings.Index(t, "… "); i >= 0 {
		t = t[:i+len("…")]
	}
	t = strings.TrimSpace(t)
	if strings.HasSuffix(t, " ●") {
		t = strings.TrimSpace(strings.TrimSuffix(t, " ●")) + " ✓"
	}
	return t
}
