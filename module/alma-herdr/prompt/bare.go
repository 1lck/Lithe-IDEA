package prompt

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"alma-herdr/core"
)

var (
	rePromptHint     = regexp.MustCompile(`(?i)(\b(enter|return)\b|⏎|↵)\s*(to\s+)?(select|confirm|continue|submit|choose|toggle)\b|\besc(ape)?\b\s*(to\s+)?(cancel|go back|back|close|dismiss|exit|skip)\b`)
	reBareCursor     = regexp.MustCompile(`^(\s*)([❯›→▶]|>)\s+(\S.*)$`)
	reBareMark       = regexp.MustCompile(`^[✓✔]\s+`)
	reBareSearch     = regexp.MustCompile(`^[>❯›](\s.*)?$`)
	reSentenceEnd    = regexp.MustCompile(`[.?!:;。？！：；…)）]$`)
	reBareValue      = regexp.MustCompile(`^(.*?\S)\s{2,}(‹\s*(.+?)\s*›|\S.*)$`)
	reLeadSpace      = regexp.MustCompile(`^\s*`)
	reEsc            = regexp.MustCompile(`(?i)\besc(ape)?\b`)
	reParen          = regexp.MustCompile(`\([^()]*\)`)
	reAgyTask        = regexp.MustCompile(`^[●○◉◌•]\s*\[\d{1,2}:\d{2}(:\d{2})?\]\s`)
	reAgyFooter      = regexp.MustCompile(`^(\? for shortcuts|Press up to edit queued messages)\b`)
	reAgyKeys        = regexp.MustCompile(`^Keyboard:\s`)
	reNavigateHint   = regexp.MustCompile(`(?i)^↑/↓ navigate\b.*\benter\b`)
	reAgyDialogTitle = regexp.MustCompile(`^Antigravity CLI\s{2,}\S`)
)

func agyDetailPairs(labels []string, cur int, hint string) bool {
	n := len(labels)
	if !reAgyKeys.MatchString(hint) || n < 4 || n%2 != 0 || cur < 0 || cur%2 != 0 {
		return false
	}
	for k := 0; k < n; k += 2 {
		a, b := len(strings.Fields(labels[k])), len(strings.Fields(labels[k+1]))
		if b < 4 || b <= a {
			return false
		}
	}
	return true
}

// ScreenDialog reports whether the terminal screen currently shows an active
// interactive dialog or approval panel (as opposed to the agent's input box).
func ScreenDialog(screen string) bool {
	lines := blankHcNotes(strings.Split(StripAnsi(screen), "\n"))
	if agyApprovalRow(lines) >= 0 || ompApprovalRow(lines) >= 0 || ompSwitchSheet(lines) != nil {
		return true
	}
	h := hintRow(lines)
	return h >= 0 && !underInputBox(lines, h) && !InputBoxBelow(lines, h)
}

// InputBoxShows reports whether the screen ends in the agent's input box rather
// than a modal dialog.
func InputBoxShows(screen string) bool {
	lines := blankHcNotes(strings.Split(StripAnsi(screen), "\n"))
	if agyApprovalRow(lines) >= 0 || ompApprovalRow(lines) >= 0 {
		return false
	}
	h := hintRow(lines)
	if h < 0 {
		h = agyFooterRow(lines)
	}
	return h >= 0 && underInputBox(lines, h)
}

func agyFooterRow(lines []string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		t := trimFrame(lines[i])
		if t == "" {
			continue
		}
		if reAgyFooter.MatchString(t) {
			return i
		}
		return -1
	}
	return -1
}

func isRule(t string) bool {
	return utf8.RuneCountInString(t) >= 3 && allIn(t, "─━═")
}

func underInputBox(lines []string, h int) bool {
	if at := codexComposerRow(lines); at >= 0 && at < h {
		return true
	}
	bottom := -1
	if t := trimFrame(lines[h]); strings.HasPrefix(t, "───") {
		bottom = h
	} else {
		for i, seen := h-1, 0; i >= 0 && seen < 3; i-- {
			t := trimFrame(lines[i])
			if t == "" {
				continue
			}
			seen++
			if isRule(t) {
				bottom = i
				break
			}
		}
	}
	for panels := 0; bottom >= 0 && panels < 3; panels++ {
		top := -1
		for i := bottom - 1; i >= 0 && bottom-i <= 10; i-- {
			if isRule(trimFrame(lines[i])) {
				top = i
				break
			}
		}
		if top < 0 {
			return false
		}
		tasks := false
		for j := top + 1; j < bottom; j++ {
			t := trimFrame(lines[j])
			if t == "" {
				continue
			}
			if reAgyTask.MatchString(t) {
				tasks = true
				continue
			}
			if tasks {
				return false
			}
			return strings.HasPrefix(t, ">") || strings.HasPrefix(t, "❯") || strings.HasPrefix(t, "›")
		}
		if !tasks {
			return false
		}
		bottom = top
	}
	return false
}

func hintRow(lines []string) int {
	seen := 0
	for i := len(lines) - 1; i >= 0 && seen < 6; i-- {
		t := trimFrame(lines[i])
		if t == "" {
			continue
		}
		seen++
		if rePromptHint.MatchString(reParen.ReplaceAllString(t, "")) {
			return i
		}
	}
	// A status line the user added to agy is drawn below its dialogs and can be
	// many rows tall. Look past it, for a row that is nothing but dialog keys.
	for i := len(lines) - 1; i >= 0 && seen < 24; i-- {
		t := trimFrame(lines[i])
		if t == "" {
			continue
		}
		seen++
		if reNavigateHint.MatchString(t) && !InputBoxBelow(lines, i) {
			return i
		}
	}
	return -1
}

func parseBarePrompt(raw []string) *core.PendingPrompt {
	p, _ := parseBareAt(raw)
	return p
}

// parseBareAt reads an unnumbered cursor-navigated list (pi pickers & tool
// confirmations, Claude bare dialogs, agy trust/quota/model/effort dialogs).
func parseBareAt(raw []string) (*core.PendingPrompt, int) {
	h := hintRow(raw)
	if h < 0 || underInputBox(raw, h) || InputBoxBelow(raw, h) {
		return nil, -1
	}
	cur, col := -1, 0
	for i := h - 1; i >= 0 && h-i <= 24; i-- {
		line := stripFrameLeft(raw[i])
		if m := reBareCursor.FindStringSubmatch(line); m != nil {
			cur = i
			text := m[3]
			if k := reBareMark.FindString(text); k != "" {
				text = text[len(k):]
			}
			col = len([]rune(line)) - len([]rune(text))
			break
		}
	}
	if cur < 0 {
		return nil, -1
	}
	blank := func(i int) bool { return strings.TrimSpace(trimFrame(raw[i])) == "" }
	rowAt := func(i int) (string, bool, bool) {
		line := strings.TrimRight(stripFrameLeft(raw[i]), " │┃║")
		text := ""
		if i == cur {
			text = reBareCursor.FindStringSubmatch(line)[3]
		} else {
			lead := len([]rune(reLeadSpace.FindString(line)))
			text = strings.TrimSpace(line)
			if text == "" {
				return "", false, false
			}
			if k := reBareMark.FindString(text); k != "" && lead+len([]rune(k)) == col {
				return strings.TrimSpace(text[len(k):]), true, true
			}
			if lead != col {
				return "", false, false
			}
		}
		if k := reBareMark.FindString(text); k != "" {
			return strings.TrimSpace(text[len(k):]), true, true
		}
		return strings.TrimSpace(text), false, true
	}
	isRow := func(i int) bool {
		_, _, ok := rowAt(i)
		return ok
	}
	wrapped := func(i int) bool {
		if col < 2 || i == 0 || blank(i) || blank(i-1) {
			return false
		}
		t := trimFrame(raw[i])
		if t == "" || allIn(t, "─━═╭╮╰╯├┤┌┐└┘┬┴┼╌┄┈╍▔▁") {
			return false
		}
		if _, ok := ompApprovalTopTitle(t, false); ok {
			return false
		}
		return len([]rune(reLeadSpace.FindString(stripFrameLeft(raw[i])))) == 0 && !isRow(i)
	}

	first, last := cur, cur
	for i := cur - 1; i >= 0; i-- {
		if blank(i) {
			continue
		}
		if wrapped(i) {
			j := i - 1
			for j > 0 && wrapped(j) {
				j--
			}
			if !isRow(j) {
				break
			}
			i = j
		} else if !isRow(i) {
			break
		}
		first = i
	}
	for i := cur + 1; i < h; i++ {
		if blank(i) {
			continue
		}
		if !isRow(i) && !wrapped(i) {
			break
		}
		last = i
	}

	type bareRow struct {
		i      int
		label  string
		marked bool
	}
	var rows []bareRow
	for i := first; i <= last; i++ {
		if label, marked, ok := rowAt(i); ok {
			rows = append(rows, bareRow{i, label, marked})
		} else if wrapped(i) && len(rows) > 0 {
			rows[len(rows)-1].label += " " + strings.TrimSpace(trimFrame(raw[i]))
		}
	}

	details := map[int]string{}
	labels, at := make([]string, len(rows)), -1
	for k, r := range rows {
		labels[k] = r.label
		if r.i == cur {
			at = k
		}
	}
	if agyDetailPairs(labels, at, trimFrame(raw[h])) {
		kept := rows[:0:0]
		for k := 0; k < len(rows); k += 2 {
			kept = append(kept, rows[k])
			details[rows[k].i] = rows[k+1].label
		}
		rows = kept
	}

	p := &core.PendingPrompt{Cursor: -1, Bare: true}
	for _, r := range rows {
		i, label := r.i, r.label
		if label == "" {
			continue
		}
		if r.marked {
			label += " ✓"
		}
		o := core.PromptOption{
			Number:   itoa(len(p.Options) + 1),
			Label:    label,
			Selected: i == cur,
			Detail:   details[i],
		}
		if m := reBareValue.FindStringSubmatch(label); m != nil {
			v := strings.TrimSpace(m[2])
			switch {
			case strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")"):
				o.Label = m[1] + " " + v
			case m[3] != "":
				o.Label, o.Value, o.Cycles = m[1], m[3], true
			case strings.HasPrefix(v, "◂") && strings.HasSuffix(v, "▸"):
				o.Label, o.Value, o.Cycles, o.Free = m[1], sliderLevel(raw[i], raw, i, h), true, true
			default:
				o.Label, o.Value = m[1], v
			}
		}
		if i == cur {
			p.Cursor = len(p.Options)
		}
		p.Options = append(p.Options, o)
	}
	if len(p.Options) < 2 {
		return nil, -1
	}

	var above []string
	for i := first - 1; i >= 0 && first-i <= 14; i-- {
		t := trimFrame(raw[i])
		if t != "" && allIn(t, "─━═╭╮╰╯├┤┌┐└┘▔▁") {
			break
		}
		if title, ok := ompApprovalTopTitle(t, false); ok {
			if title != "" {
				above = append([]string{title}, above...)
			}
			break
		}
		above = append([]string{t}, above...)
	}
	for len(above) > 0 && above[0] == "" {
		above = above[1:]
	}
	if len(above) > 1 && reAgyDialogTitle.MatchString(above[0]) {
		above = above[1:]
	}
	for len(above) > 0 && above[0] == "" {
		above = above[1:]
	}
	for len(above) > 0 && above[len(above)-1] == "" {
		above = above[:len(above)-1]
	}
	above = askingRowFirst(above)
	if n := len(above); n > 0 && reBareSearch.MatchString(above[n-1]) {
		above = above[:n-1]
		for len(above) > 0 && above[len(above)-1] == "" {
			above = above[:len(above)-1]
		}
	}
	if len(above) > 0 {
		q, k := above[0], 1
		for k < len(above) && above[k] != "" && !reSentenceEnd.MatchString(q) {
			q += " " + above[k]
			k++
		}
		p.Question = &q
		var detail []string
		para := ""
		for _, l := range above[k:] {
			if l == "" {
				if para != "" {
					detail = append(detail, para)
				}
				para = ""
				continue
			}
			if para != "" {
				para += " "
			}
			para += l
		}
		if para != "" {
			detail = append(detail, para)
		}
		if len(detail) > 0 {
			p.Context = &core.PromptContext{Title: detail[0], Detail: detail[1:], Notes: []string{}}
		}
	}
	hints := trimFrame(raw[h])
	p.Hints = &hints
	p.Cancel = reEsc.MatchString(hints)
	return p, first
}

func askingRowFirst(above []string) []string {
	if len(above) < 3 || !strings.HasSuffix(above[0], ":") {
		return above
	}
	for i := 2; i < len(above); i++ {
		if above[i-1] != "" || !strings.HasSuffix(above[i], "?") {
			continue
		}
		lead := ""
		for _, l := range above[:i] {
			if l != "" {
				lead = strings.TrimSpace(lead + " " + l)
			}
		}
		out := []string{above[i], "", lead}
		return append(out, above[i+1:]...)
	}
	return above
}

func sliderLevel(line string, raw []string, i, h int) string {
	stops, at := 0, -1
	for _, r := range line {
		switch r {
		case '◉':
			at = stops
			stops++
		case '●', '○':
			stops++
		}
	}
	if at < 0 {
		return ""
	}
	if i+1 < h {
		if names := strings.Fields(trimFrame(raw[i+1])); len(names) == stops {
			return names[at]
		}
	}
	return itoa(at+1) + "/" + itoa(stops)
}

func stripFrameLeft(s string) string {
	t := strings.TrimLeft(s, " ")
	for _, e := range []string{"│", "┃", "║"} {
		if strings.HasPrefix(t, e) {
			return strings.TrimPrefix(t, e)
		}
	}
	return s
}
