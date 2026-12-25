package prompt

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"alma-herdr/core"
)

var (
	// A choice's text may wrap onto the next row (agy wraps long choices there),
	// so the number alone is also accepted.
	rePromptOption  = regexp.MustCompile(`^([❯›>]\s*)?([↑↓]\s*)?(\d{1,3})[.)](?:\s+(.+))?$`)
	rePromptMore    = regexp.MustCompile(`^… \+(\d+) \S+$`)
	rePromptClosing = regexp.MustCompile(`^([❯›>]\s*)?(Submit|Next)(\s{3,}.*)?$`)
	rePromptBox     = regexp.MustCompile(`^\[([ xX✓✔☒])\]\s+`)
	reIndented3     = regexp.MustCompile(`^ {3}`)
	reSpaceToggle   = regexp.MustCompile(`(?i)\bspace\s+(to\s+)?toggle\b`)
	reQuestionHdr   = regexp.MustCompile(`^Question \d+/\d+\b`)
)

func trimFrame(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r == '│' || r == '┃' || r == '║' || unicode.IsSpace(r)
	})
}

func allIn(s, set string) bool {
	for _, r := range s {
		if !strings.ContainsRune(set, r) {
			return false
		}
	}
	return true
}

func itoa(n int) string { return strconv.Itoa(n) }

// ParsePromptForAgent parses screen and tags the returned prompt with agent
// when non-empty (preserving an agent-specific inference if agent is empty).
func ParsePromptForAgent(agent core.AgentKind, screen string) *core.PendingPrompt {
	p := ParsePrompt(screen)
	if p != nil && agent != "" {
		p.Agent = agent
	}
	return p
}

// ParsePrompt extracts the active interactive terminal prompt (permission box,
// approval panel, AskUserQuestion, or scrollable/bare picker) from screen.
// screen may include ANSI escape sequences; they are stripped automatically.
func ParsePrompt(screen string) *core.PendingPrompt {
	clean := StripAnsi(screen)
	whole := blankHcNotes(strings.Split(clean, "\n"))

	if p := agyApproval(whole); p != nil {
		return p
	}
	if p := ompApproval(whole); p != nil {
		return p
	}
	if p := ompSwitchSheet(whole); p != nil {
		return p
	}

	off := max(0, len(whole)-40)
	raw := whole[off:]
	d, ok := DividerColumn(raw)
	if !ok {
		d, ok = PanelColumn(raw)
	}
	if ok {
		cut := make([]string, len(whole))
		for i, l := range whole {
			cut[i] = prefixColumns(l, d)
		}
		whole = cut
		raw = whole[off:]
	}

	lines := make([]string, len(raw))
	for i, l := range raw {
		lines[i] = trimFrame(l)
	}

	type submitT struct {
		label    string
		after    int
		selected bool
	}
	type bestT struct {
		start   int
		end     int
		options []core.PromptOption
		submit  *submitT
		base    int // first row's number
		more    int // "… +N models" under the rows
	}

	var best *bestT
	var current []core.PromptOption
	var submit *submitT
	start, base := 0, 1
	anyChecked := func() bool {
		for _, o := range current {
			if o.Checked != nil {
				return true
			}
		}
		return false
	}

	wrapAt := -1
	for i, line := range lines {
		if c := rePromptMore.FindStringSubmatch(line); c != nil && best != nil && best.start == start && len(current) == len(best.options) {
			best.more, _ = strconv.Atoi(c[1])
			continue
		}
		if i == wrapAt+1 && len(current) > 0 && promptWraps(raw[i], line) {
			o := &current[len(current)-1]
			o.Label = promptJoin(o.Label, line)
			wrapAt = i
			if len(current) >= 2 {
				best = &bestT{start, i, current, submit, base, 0}
			}
			continue
		}
		if c := rePromptClosing.FindStringSubmatch(line); c != nil && len(current) > 0 && anyChecked() {
			submit = &submitT{label: c[2], after: len(current), selected: c[1] != ""}
			if len(current) >= 2 {
				best = &bestT{start, i, current, submit, base, 0}
			}
			continue
		}
		m := rePromptOption.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n := m[3]
		if n == "1" || (m[2] != "" && strings.HasPrefix(m[2], "↑") && n != "0") {
			current = nil
			submit = nil
			start = i
			base, _ = strconv.Atoi(n)
		} else if n != itoa(base+len(current)) {
			current = nil
			submit = nil
			base = 1
			continue
		}
		label := m[4]
		var checked *bool
		if box := rePromptBox.FindStringSubmatch(label); box != nil {
			v := box[1] != " "
			checked = &v
			label = label[len(box[0]):]
		}
		next := make([]core.PromptOption, len(current), len(current)+1)
		copy(next, current)
		current = append(next, core.PromptOption{
			Number:   n,
			Label:    label,
			Selected: m[1] != "",
			Checked:  checked,
		})
		wrapAt = i
		if len(current) >= 2 {
			best = &bestT{start, i, current, submit, base, 0}
		}
	}

	if best == nil {
		return parseBarePrompt(raw)
	}
	// A bare picker below a numbered summary belongs to the active prompt
	// (for example pi's /model picker under a numbered assistant list).
	if bare, first := parseBareAt(raw); bare != nil && first > best.end {
		return bare
	}

	above := lines[:best.start]
	p := &core.PendingPrompt{
		Options:   best.options,
		Cursor:    -1,
		MoreAbove: best.base - 1,
		MoreBelow: best.more,
	}
	q := -1
	for k := len(above) - 1; k >= 0; k-- {
		if above[k] != "" && !allIn(above[k], "─━═╭╮╰╯") {
			s := above[k]
			p.Question = &s
			q = k
			break
		}
	}
	if !isMenu(raw, lines, best.start, best.end, best.options, best.submit != nil, p.Question) {
		return parseBarePrompt(raw)
	}
	if q >= 0 {
		p.Context = promptContext(whole, off+q)
	}
	if best.submit != nil {
		p.Submit = &core.PromptSubmit{Label: best.submit.label, Row: best.submit.after}
	}
	if h := hintRow(raw); h >= 0 {
		p.Cancel = reEsc.MatchString(reParen.ReplaceAllString(trimFrame(raw[h]), ""))
		if h > best.start {
			if k := keysRowAfter(raw, best.end, h); k >= 0 {
				h = k
			}
			hints := trimFrame(raw[h])
			p.Hints = &hints
			p.SpaceToggles = reSpaceToggle.MatchString(hints)
		}
	}
	if best.submit != nil && best.submit.selected {
		p.Cursor = best.submit.after
	} else {
		for i, o := range best.options {
			if o.Selected {
				p.Cursor = p.RowOfOption(i)
				break
			}
		}
	}
	return p
}

// MoveKeys returns the up/down arrow key sequence for moving n rows.
func MoveKeys(n int) []string {
	k := "down"
	if n < 0 {
		k, n = "up", -n
	}
	out := make([]string, n)
	for i := range out {
		out[i] = k
	}
	return out
}

// OptionKeys returns the explicit multi-keystroke sequence for the option with
// the given number (such as agy's approval panel or omp's strict mode), or nil.
func OptionKeys(p *core.PendingPrompt, number string) [][]string {
	if p == nil {
		return nil
	}
	for _, o := range p.Options {
		if o.Number == number {
			return o.Keys
		}
	}
	return nil
}

func promptWraps(raw, line string) bool {
	if line == "" || raw == "" || raw[0] == ' ' || raw[0] == '\t' || trimFrame(raw) != strings.TrimSpace(raw) {
		return false
	}
	if rePromptOption.MatchString(line) || rePromptClosing.MatchString(line) || isRule(line) || allIn(line, "─━═╭╮╰╯") {
		return false
	}
	return !rePromptHint.MatchString(reParen.ReplaceAllString(line, ""))
}

func promptJoin(label, more string) string {
	if label == "" {
		return more
	}
	l, m := []rune(label), []rune(more)
	if CellWidth(string(l[len(l)-1])) == 2 && CellWidth(string(m[0])) == 2 {
		return label + more
	}
	return label + " " + more
}

func keysRowAfter(raw []string, start, end int) int {
	for i := start + 1; i < end && i < len(raw); i++ {
		t := trimFrame(raw[i])
		if t != "" && rePromptHint.MatchString(reParen.ReplaceAllString(t, "")) {
			return i
		}
	}
	return -1
}

func isMenu(raw, lines []string, start, end int, options []core.PromptOption, submit bool, question *string) bool {
	if InputBoxBelow(lines, end) {
		return false
	}
	if submit {
		return true
	}
	for _, o := range options {
		if o.Selected || o.Checked != nil {
			return true
		}
	}
	if h := hintRow(raw); h > start && !underInputBox(raw, h) {
		return true
	}
	if question != nil && reQuestionHdr.MatchString(*question) {
		return true
	}
	for _, l := range lines[end+1:] {
		if t := trimFrame(l); t != "" && !isRule(t) {
			return false
		}
	}
	return true
}

func isBoxEdge(t string) bool {
	if isRule(t) {
		return true
	}
	r := []rune(t)
	return len(r) >= 3 && (r[0] == '╭' || r[0] == '╰') && (r[len(r)-1] == '╮' || r[len(r)-1] == '╯') && allIn(string(r[1:len(r)-1]), "─━")
}

// InputBoxBelow reports whether the agent's idle/active input box appears below row end.
func InputBoxBelow(lines []string, end int) bool {
	if codexComposerRow(lines) > end {
		return true
	}
	t := make([]string, len(lines))
	for i, l := range lines {
		t[i] = trimFrame(l)
	}
	for i := end + 1; i < len(t); i++ {
		if !isBoxEdge(t[i]) {
			continue
		}
		j := i + 1
		for j < len(t) && t[j] == "" {
			j++
		}
		if j >= len(t) || !isPromptRow(t[j]) || rePromptOption.MatchString(t[j]) {
			continue
		}
		for k := j + 1; k < len(t) && k-i <= 10; k++ {
			if isBoxEdge(t[k]) {
				return true
			}
		}
	}
	return false
}

func isPromptRow(t string) bool {
	for _, p := range []string{">", "❯", "›"} {
		if rest, ok := strings.CutPrefix(t, p); ok {
			r, _ := utf8.DecodeRuneInString(rest)
			return rest == "" || unicode.IsSpace(r)
		}
	}
	return false
}

// DividerColumn finds a vertical side-panel divider column with text on both sides.
func DividerColumn(lines []string) (int, bool) {
	hits := map[int]int{}
	texted := map[int]int{}
	righted := map[int]int{}
	order := []int{}
	rows := 0
	var pendingBuf [4]int
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		col := 0
		text := false
		pending := pendingBuf[:0]
		for _, ch := range Graphemes(line) {
			if ch == "│" || ch == "┃" || ch == "║" {
				if col > 0 {
					if _, ok := hits[col]; !ok {
						order = append(order, col)
					}
					hits[col]++
					pending = append(pending, col)
				}
				if text {
					texted[col]++
				}
			} else if strings.TrimSpace(ch) != "" {
				text = true
				for _, pc := range pending {
					righted[pc]++
				}
				pending = pending[:0]
			}
			col += CellWidth(ch)
		}
	}
	top, topN := -1, 0
	for _, c := range order {
		if texted[c] >= 2 && righted[c] >= 2 && (hits[c] > topN || hits[c] == topN && c < top) {
			top, topN = c, hits[c]
		}
	}
	if rows < 4 || top < 0 || topN*2 < rows {
		return 0, false
	}
	return top, true
}

const panelMinColumn = 40

// PanelColumn finds the start column of a borderless right-hand side panel.
func PanelColumn(lines []string) (int, bool) {
	hits := map[int]int{}
	rows := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		col, gap := 0, 0
		for _, ch := range Graphemes(line) {
			if strings.TrimSpace(ch) == "" {
				gap++
			} else {
				if col >= panelMinColumn && (gap >= 2 || gap == col) {
					hits[col]++
				}
				gap = 0
			}
			col += CellWidth(ch)
		}
	}
	top, topN, second := -1, 0, 0
	for c, n := range hits {
		if n > topN || n == topN && c < top {
			top, topN = c, n
		}
	}
	for c, n := range hits {
		if (c < top-1 || c > top+1) && n > second {
			second = n
		}
	}
	if top < 0 || topN < 6 || topN*4 < rows || topN < second*2 {
		return 0, false
	}
	return top, true
}
