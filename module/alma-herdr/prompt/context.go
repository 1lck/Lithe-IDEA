package prompt

import (
	"regexp"
	"strconv"
	"strings"

	"alma-herdr/core"
)

var rePromptQueueSuffix = regexp.MustCompile(`^(.+?)(\s+)(\d+)\s+of\s+(\d+)$`)

// splitPromptQueue extracts a right-aligned queue counter ("5 of 16") from the
// panel title row before unwrapping.
func splitPromptQueue(line string, cells, width int) (string, string) {
	m := rePromptQueueSuffix.FindStringSubmatch(line)
	if m == nil {
		return line, ""
	}
	title := strings.TrimSpace(m[1])
	if title == "" {
		return line, ""
	}
	n, err1 := strconv.Atoi(m[3])
	total, err2 := strconv.Atoi(m[4])
	if err1 != nil || err2 != nil || n < 1 || total < 2 || n > total {
		return line, ""
	}
	if len(m[2]) < 2 && (width <= 0 || cells < width-2) {
		return line, ""
	}
	return title, m[3] + " of " + m[4]
}

func stripPromptQueueFromRaw(raw, queue string) string {
	if queue == "" {
		return raw
	}
	first, rest, hasNL := strings.Cut(raw, "\n")
	trimmed := strings.TrimRight(first, " ")
	if before, ok := strings.CutSuffix(trimmed, queue); ok {
		first = strings.TrimRight(before, " ")
	}
	if !hasNL {
		return first
	}
	return first + "\n" + rest
}

// promptContext reads the action preview panel above question row q (command,
// diff, detail lines, notes, queue counter, or raw fallback).
func promptContext(raw []string, q int) *core.PromptContext {
	i := q - 1
	for i >= 0 {
		t := strings.TrimSpace(raw[i])
		if t != "" && allIn(t, "─━═╭╮") {
			break
		}
		i--
	}
	clipped := i < 0
	region := raw[i+1 : q]
	boxed := !clipped && strings.HasPrefix(strings.TrimSpace(raw[i]), "╭")
	if clipped {
		boxed = len(region) > 0
		seen := false
		for _, l := range region {
			t := strings.TrimSpace(l)
			if t == "" {
				continue
			}
			seen = true
			if !strings.HasPrefix(t, "│") || !strings.HasSuffix(t, "│") || len([]rune(t)) < 2 {
				boxed = false
				break
			}
		}
		boxed = boxed && seen
	}

	width := 0
	for _, l := range raw[max(i, 0):q] {
		if t := strings.TrimSpace(l); t != "" && allIn(t, "─━═╭╮╌┄┈╍") {
			width = max(width, CellsOf(strings.TrimRight(l, " ")))
		}
	}
	if width == 0 {
		width = screenWidth(raw)
	}
	width--

	type row struct {
		text  string
		cells int
	}
	type block struct {
		quoted, indented bool
		rows             []row
		fence            int // dashed rules above it
	}
	var blocks []*block
	open, fences := false, 0
	for _, line := range region {
		line = strings.TrimRight(line, " ")
		edge := width
		indented := reIndented3.MatchString(line)
		if boxed {
			lead := len(line) - len(strings.TrimLeft(line, " "))
			line = line[lead:]
			line = strings.TrimPrefix(line, "│")
			if strings.HasSuffix(line, "│") {
				line = strings.TrimSuffix(line, "│")
				edge = width - 2
			}
			indented = reIndented3.MatchString(line)
			line = strings.Repeat(" ", lead+1) + strings.TrimRight(line, " ")
		}
		t := strings.TrimSpace(line)
		if t == "" || allIn(t, "╌┄┈╍") {
			open = false
			if t != "" {
				fences++
			}
			continue
		}
		quoted := strings.HasPrefix(t, "│")
		text := t
		if quoted {
			text = strings.TrimPrefix(strings.TrimPrefix(t, "│"), " ")
		}
		r := row{text: text, cells: CellsOf(line) + (width - edge)}
		if open && len(blocks) > 0 && blocks[len(blocks)-1].quoted == quoted {
			last := blocks[len(blocks)-1]
			last.rows = append(last.rows, r)
		} else {
			blocks = append(blocks, &block{quoted, indented, []row{r}, fences})
			open = true
		}
	}

	unwrap := func(rows []row) []string {
		var out []string
		for k, r := range rows {
			if k > 0 {
				prev := rows[k-1]
				if prev.cells+1+firstWordCells(r.text) > width {
					sep := " "
					full := prev.cells+CellsOf(firstGrapheme(r.text)) > width
					if full && lastWordCells(prev.text)+firstWordCells(r.text) > width-4 {
						sep = ""
					}
					out[len(out)-1] += sep + r.text
					continue
				}
			}
			out = append(out, r.text)
		}
		return out
	}
	lines := func(b *block) string { return strings.Join(unwrap(b.rows), "\n") }
	prose := func(b *block) string {
		parts := make([]string, len(b.rows))
		for k, r := range b.rows {
			parts[k] = strings.TrimSpace(r.text)
		}
		return strings.Join(parts, " ")
	}
	rawText := func() *core.PromptContext {
		text := screenText(region)
		if text == "" {
			return nil
		}
		queue := ""
		if !clipped && len(blocks) > 0 && len(blocks[0].rows) > 0 {
			_, queue = splitPromptQueue(blocks[0].rows[0].text, blocks[0].rows[0].cells, width)
		}
		return &core.PromptContext{Detail: []string{}, Notes: []string{}, Queue: queue, Clipped: clipped, Raw: &text}
	}

	if len(blocks) == 0 {
		return nil
	}

	// Codex-style unboxed approval context: "$ <cmd>" or "Command: <cmd>" directly
	// above the question when no horizontal rule or box frames the panel.
	if clipped && !boxed {
		if ctx := parseCodexInlineContext(region); ctx != nil {
			return ctx
		}
	}

	ctx := &core.PromptContext{Detail: []string{}, Notes: []string{}, Clipped: clipped}
	rest := blocks
	if !clipped || !blocks[0].quoted && !(boxed && blocks[0].indented) {
		if blocks[0].quoted {
			return rawText()
		}
		if clipped {
			ctx.Detail = append(ctx.Detail, unwrap(blocks[0].rows)...)
		} else {
			title, queue := splitPromptQueue(blocks[0].rows[0].text, blocks[0].rows[0].cells, width)
			if queue != "" {
				ctx.Title = title
				ctx.Queue = queue
				if len(blocks[0].rows) > 1 {
					ctx.Detail = append(ctx.Detail, unwrap(blocks[0].rows[1:])...)
				}
			} else {
				head := unwrap(blocks[0].rows)
				ctx.Title = head[0]
				ctx.Detail = append(ctx.Detail, head[1:]...)
			}
		}
		rest = blocks[1:]
	}

	c := -1
	for k, b := range rest {
		if b.quoted {
			c = k
			break
		}
	}
	switch {
	case c < 0 && fences >= 2 && strings.HasSuffix(ctx.Title, " command"):
		// Claude since 2.1.35x has the command between dashed rules, bare.
		var cmd []string
		for _, b := range rest {
			switch b.fence {
			case 0:
				ctx.Detail = append(ctx.Detail, prose(b))
			case 1:
				cmd = append(cmd, lines(b))
			default:
				ctx.Notes = append(ctx.Notes, prose(b))
			}
		}
		if len(cmd) == 0 {
			return rawText()
		}
		text := strings.Join(cmd, "\n\n")
		ctx.Command = &text
	case c >= 0:
		cmd := lines(rest[c])
		ctx.Command = &cmd
		for _, b := range rest[:c] {
			ctx.Detail = append(ctx.Detail, prose(b))
		}
		for _, b := range rest[c+1:] {
			ctx.Notes = append(ctx.Notes, prose(b))
		}
	case boxed && len(rest) > 0 && rest[0].indented:
		cmd := rest[0].rows[0].text
		if clipped {
			cmd = lines(rest[0])
		} else {
			for _, r := range rest[0].rows[1:] {
				ctx.Detail = append(ctx.Detail, r.text)
			}
		}
		ctx.Command = &cmd
		for _, b := range rest[1:] {
			ctx.Notes = append(ctx.Notes, prose(b))
		}
	default:
		return rawText()
	}
	return ctx
}

// parseCodexInlineContext handles Codex CLI approval prompts that render
// `$ <command>` or `Reason: ...` / `Command: ...` or a unified patch preview
// immediately above the approval question without a surrounding horizontal rule.
func parseCodexInlineContext(region []string) *core.PromptContext {
	// Scan upward from the bottom of region up to 24 rows, stopping at a blank gap
	// once we have collected the immediate preview block.
	end := len(region)
	for end > 0 && strings.TrimSpace(region[end-1]) == "" {
		end--
	}
	if end == 0 {
		return nil
	}
	start := max(0, end-24)
	slice := region[start:end]

	var cmdLines []string
	var notes []string
	var detail []string
	for _, l := range slice {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(t, "$ "); ok && strings.TrimSpace(rest) != "" {
			cmdLines = append(cmdLines, strings.TrimSpace(rest))
			continue
		}
		if rest, ok := strings.CutPrefix(t, "Command: "); ok && strings.TrimSpace(rest) != "" {
			cmdLines = append(cmdLines, strings.TrimSpace(rest))
			continue
		}
		if rest, ok := strings.CutPrefix(t, "Reason: "); ok && strings.TrimSpace(rest) != "" {
			notes = append(notes, strings.TrimSpace(rest))
			continue
		}
		if strings.HasPrefix(t, "Workdir: ") || strings.HasPrefix(t, "File: ") || strings.HasPrefix(t, "Path: ") {
			detail = append(detail, t)
		}
	}
	if len(cmdLines) > 0 {
		cmd := strings.Join(cmdLines, "\n")
		return &core.PromptContext{
			Title:   "Command",
			Detail:  detail,
			Command: &cmd,
			Notes:   notes,
		}
	}
	return nil
}

func screenText(rows []string) string {
	lo, hi := 0, len(rows)
	for lo < hi && strings.TrimSpace(rows[lo]) == "" {
		lo++
	}
	for hi > lo && strings.TrimSpace(rows[hi-1]) == "" {
		hi--
	}
	if lo == hi {
		return ""
	}
	indent := -1
	for _, l := range rows[lo:hi] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " "))
		if indent < 0 || n < indent {
			indent = n
		}
	}
	out := make([]string, 0, hi-lo)
	for _, l := range rows[lo:hi] {
		l = strings.TrimRight(l, " ")
		if len(l) >= indent {
			l = l[indent:]
		} else {
			l = ""
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
