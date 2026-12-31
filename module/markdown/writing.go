package main

import (
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Keep the editor's native IME and clipboard handling. Only committed input can
// trigger a slash command, wrap a selection, or turn a pasted URL into a link.
func (w *previewWindow) writingInput(v *editorview.View) func(app.TextInputContext) *app.TextInput {
	var input app.TextInput
	var native func(app.TextEvent) (app.TextState, error)
	onEvent := func(event app.TextEvent) (app.TextState, error) {
		start, end := v.SelectionOffsets()
		direct := !v.IsComposing() && !w.isReadOnly() && !v.HasExtraCarets()
		if direct && start != end && w.wrapInput(event) {
			return app.TextState{Redraw: true}, nil
		}
		if direct && event.Kind == app.TextInsert && event.Text == "|" && w.escapeTablePipeInput(start, end) {
			return app.TextState{Redraw: true}, nil
		}
		if direct && event.Kind == app.TextPaste && event.Text == "" && w.tryPasteClipboardImage() {
			return app.TextState{Redraw: true}, nil
		}
		startQuery := start == end && (event.Text == "/" || event.Text == "／") && !w.m.settings.get().DisableSlashMenu
		revision := v.Revision()
		state, err := native(event)
		if err == nil && event.Kind == app.TextInsert {
			if event.Text == " " && w.tryTaskInputRule() {
				return app.TextState{Redraw: true}, nil
			}
			if v.Revision() != revision && (w.slash != nil || startQuery) {
				w.updateSlash(false)
			}
		}
		return state, err
	}
	return func(ctx app.TextInputContext) *app.TextInput {
		provided := v.TextInput(ctx)
		if provided == nil {
			return nil
		}
		input = *provided
		native = provided.OnEvent
		input.OnEvent = onEvent
		return &input
	}
}

func (w *previewWindow) wrapInput(event app.TextEvent) bool {
	switch event.Kind {
	case app.TextInsert:
		switch event.Text {
		case "*", "_", "~", "=", "`":
			return w.formatSelection(event.Text, "")
		case "(":
			return w.wrapPair("(", ")")
		case "[":
			return w.wrapPair("[", "]")
		case "\"":
			return w.wrapPair("\"", "\"")
		}
	case app.TextPaste:
		return w.pasteLink(event.Text)
	}
	return false
}

func (w *previewWindow) wrapPair(open, close string) bool {
	r := w.formatRange()
	if !r.allowed || r.codeWidth > 0 {
		return false
	}
	src := w.sourceView.TextSnapshot()
	selected, _ := src.Substring(r.start, r.end)
	w.slash = nil
	return w.replaceSource(r.start, r.end, open+selected+close, r.start+len(open), r.end+len(open))
}

// tryTaskInputRule turns "[] " or "[ ] " at the start of a line into "- [ ] ".
func (w *previewWindow) tryTaskInputRule() bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	if start != end {
		return false
	}
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	from := src.LineStart(line)
	before, _ := src.Substring(from, start)
	trimmed := strings.TrimLeft(before, " \t")
	indent := before[:len(before)-len(trimmed)]
	if trimmed != "[] " && trimmed != "[ ] " {
		return false
	}
	next := indent + "- [ ] "
	return w.replaceSource(from, start, next, from+len(next), from+len(next))
}

// indentListItem handles Tab / Shift+Tab on list lines for Notion-style nesting.
func (w *previewWindow) indentListItem(outdent bool) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	if start != end {
		return false
	}
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	from := src.LineStart(line)
	raw := strings.TrimSuffix(src.Line(line), "\r")
	if !listPrefix.MatchString(raw) {
		return false
	}
	if !outdent {
		return w.replaceSource(from, from, "  ", start+2, start+2)
	}
	remove := 0
	if strings.HasPrefix(raw, "\t") {
		remove = 1
	} else if strings.HasPrefix(raw, "  ") {
		remove = 2
	} else if strings.HasPrefix(raw, " ") {
		remove = 1
	}
	if remove == 0 {
		return false
	}
	nextCaret := max(from, start-remove)
	return w.replaceSource(from, from+remove, "", nextCaret, nextCaret)
}

// completeCodeFence turns Enter right after an opening ```lang line into a closed code block.
func (w *previewWindow) completeCodeFence() bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	if start != end {
		return false
	}
	src := v.TextSnapshot()
	line := src.LineOf(start)
	_, to := src.LineSpan(line)
	if start != to && !(start == to-1 && src.ByteAt(start) == '\r') {
		return false
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	marker, length, rest, quoted, ok := parseFenceLine(raw)
	if !ok || quoted || (marker == '`' && strings.IndexByte(rest, '`') >= 0) {
		return false
	}
	// Do not auto-close if we are already closing an open fence above.
	open := false
	for i := w.fmLines; i < line; i++ {
		m, l, r, q, isF := parseFenceLine(strings.TrimSuffix(src.Line(i), "\r"))
		if !isF || q {
			continue
		}
		if !open {
			if m != '`' || strings.IndexByte(r, '`') < 0 {
				open = true
			}
		} else if strings.TrimSpace(r) == "" && l >= 3 {
			open = false
		}
	}
	if open {
		return false
	}
	// Check if a closing fence already exists immediately below without another opener.
	for i := line + 1; i < min(src.LineCount(), line+4); i++ {
		m, l, r, q, isF := parseFenceLine(strings.TrimSuffix(src.Line(i), "\r"))
		if isF && !q && m == marker && l >= length && strings.TrimSpace(r) == "" {
			return false
		}
	}
	indent := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
	nl := w.newline()
	closeFence := indent + strings.Repeat(string(marker), length)
	insert := nl + indent + nl + closeFence
	caret := start + len(nl) + len(indent)
	return w.replaceSource(start, start, insert, caret, caret)
}

func (w *previewWindow) pasteLink(value string) bool {
	if strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return w.formatSelection("link", value)
}

func (w *previewWindow) writingShortcut(e gfx.KeyEvent) bool {
	v := w.sourceView
	if e.Release || e.Key != gfx.KeyUnknown || !v.Owns(e.Target) || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	primary := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		primary = gfx.ModifierMeta
	}
	key := strings.ToLower(e.Text)
	// A hosted printable key is offered as a shortcut before TextInsert. The
	// host may assume it was handled if the guest is busy painting. Commit
	// the slash here and consume the chord so it is never inserted twice.
	if e.Modifiers == 0 && (key == "/" || key == "／") {
		input := w.sourceInput.Text(app.TextInputContext{ID: e.Target})
		if input == nil {
			return false
		}
		_, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: key})
		return err == nil
	}
	if e.Modifiers == primary|gfx.ModifierShift && key == "x" {
		return w.formatSelection("~~", "")
	}
	if e.Modifiers != primary {
		return false
	}
	switch key {
	case "/":
		w.updateSlash(true)
		return w.slash != nil
	case "b":
		return w.formatSelection("**", "")
	case "i":
		return w.formatSelection("*", "")
	case "k":
		return w.formatSelection("link", "")
	case "`":
		return w.formatSelection(key, "")
	case "v":
		if start, end := v.Selection(); start != end {
			if value, err := app.ClipboardText(); err == nil && w.pasteLink(value) {
				return true
			}
		}
		if value, err := app.ClipboardText(); err != nil || value == "" {
			return w.tryPasteClipboardImage()
		}
	}
	return false
}

// Whole inline code spans can be unwrapped. A partial selection inside one
// must keep the editor's normal typing and paste behavior.
type formatRange struct {
	start, end int
	codeWidth  int
	allowed    bool
}

func (w *previewWindow) formatRange() formatRange {
	v := w.sourceView
	if v.ReadOnly() || v.HasExtraCarets() || v.IsComposing() {
		return formatRange{}
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	from, to := src.LineSpan(line)
	if end > to || to-from > maxLiveBlockBytes || !w.proseLine(line) {
		return formatRange{}
	}
	text := src.Line(line)
	width, open := 0, 0
	for i := 0; i < len(text); {
		if width == 0 && text[i] == '\\' {
			i += 2
			continue
		}
		if text[i] != '`' {
			i++
			continue
		}
		at := i
		for i < len(text) && text[i] == '`' {
			i++
		}
		if width == 0 {
			open, width = from+at, i-at
			continue
		}
		if i-at != width {
			continue
		}
		close := from + i
		if start == open && end == close || start == open+width && end == close-width {
			return formatRange{start: open, end: close, codeWidth: width, allowed: true}
		}
		if start < close && end > open && (start > open || end < close) {
			return formatRange{}
		}
		width = 0
	}
	return formatRange{start: start, end: end, allowed: true}
}

func (w *previewWindow) isWrappedWith(span formatRange, marker string) bool {
	if !span.allowed || w.sourceView == nil {
		return false
	}
	if marker == "`" {
		return span.codeWidth > 0
	}
	src := w.sourceView.TextSnapshot()
	if span.start < len(marker) || span.end+len(marker) > src.Len() {
		return false
	}
	left, _ := src.Substring(span.start-len(marker), span.start)
	right, _ := src.Substring(span.end, span.end+len(marker))
	if left != marker || right != marker {
		return false
	}
	if marker == "*" && span.start >= 2 && src.ByteAt(span.start-2) == '*' && (span.start < 3 || src.ByteAt(span.start-3) != '*') {
		return false
	}
	return true
}

func (w *previewWindow) formatSelection(marker, dest string) bool {
	r := w.formatRange()
	if !r.allowed || r.codeWidth > 0 && marker != "`" {
		return false
	}
	v := w.sourceView
	start, end := r.start, r.end
	src := v.TextSnapshot()
	selected, _ := src.Substring(start, end)
	w.slash = nil
	if r.codeWidth > 0 {
		plain := selected[r.codeWidth : len(selected)-r.codeWidth]
		return w.replaceSource(start, end, plain, start, start+len(plain))
	}
	if marker == "link" {
		return w.formatLink(start, end, selected, dest)
	}
	if marker == "`" {
		marker = inlineCodeMarker(selected)
	}
	left, _ := src.Substring(start-len(marker), start)
	right, _ := src.Substring(end, end+len(marker))
	bold := marker == "*" && start >= 2 && src.ByteAt(start-2) == '*' && (start < 3 || src.ByteAt(start-3) != '*')
	if left == marker && right == marker && !bold {
		return w.replaceSource(start-len(marker), end+len(marker), selected, start-len(marker), end-len(marker))
	}
	return w.replaceSource(start, end, marker+selected+marker, start+len(marker), end+len(marker))
}

// Choose a delimiter longer than any backtick run in the selection.
func inlineCodeMarker(selected string) string {
	run, longest := 0, 0
	for _, ch := range selected {
		if ch == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", longest+1)
}

func (w *previewWindow) formatLink(start, end int, selected, dest string) bool {
	v := w.sourceView
	src := v.TextSnapshot()
	line := src.LineOf(start)
	base := src.LineStart(line)
	if a, b, found := existingLink(src.Line(line), start-base, end-base); found {
		if dest != "" {
			return w.replaceSource(base+a, base+b, dest, base+a, base+a+len(dest))
		}
		w.focusSource = true
		return v.SetSelection(base+a, base+b)
	}
	text := "[" + selected + "](" + dest + ")"
	at := start + 1
	if selected != "" {
		at = start + len(text) - 1
	}
	return w.replaceSource(start, end, text, at, at)
}

func linkEnd(s string) int {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		if quote != 0 {
			switch s[i] {
			case '\\':
				i++
			case '\n', '\r':
				return -1
			case quote:
				quote = 0
			}
			continue
		}
		switch s[i] {
		case '"', '\'':
			// Only a quote after a separator starts a title. Parentheses
			// inside it do not affect the destination's closing delimiter.
			if depth == 0 && i > 0 && (s[i-1] == ' ' || s[i-1] == '\t') {
				quote = s[i]
			}
		case '\n', '\r':
			return -1
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

func existingLink(line string, start, end int) (int, int, bool) {
	for at := 0; at <= start; {
		i := strings.Index(line[at:], "](")
		if i < 0 {
			break
		}
		at += i + 2
		open := strings.LastIndexByte(line[:at-2], '[')
		close := linkEnd(line[at:])
		if close < 0 {
			break
		}
		if open >= 0 && open <= start && end <= at+close+1 && (open == 0 || line[open-1] != '!') {
			raw := line[at : at+close]
			dest := strings.TrimLeft(raw, " \t")
			start := at + len(raw) - len(dest)
			return start, start + len(linkDestinationSource(dest)), true
		}
		at += close + 1
	}
	return 0, 0, false
}

func (w *previewWindow) newline() string {
	if w.sourceView.LineEnding() == "crlf" {
		return "\r\n"
	}
	return "\n"
}

var listPrefix = regexp.MustCompile(`^([ \t]*)([-+*]|([0-9]{1,9})[.)]|>)[ \t]+(\[[ xX]\][ \t]+)?`)

func (w *previewWindow) continueList() bool {
	v := w.sourceView
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	from := src.LineStart(line)
	if start != end || start-from > maxLiveBlockBytes || !w.proseLine(line) {
		return false
	}
	before, _ := src.Substring(from, start)
	m := listPrefix.FindStringSubmatch(before)
	if m == nil {
		return false
	}
	if len(before) == len(m[0]) && strings.TrimSpace(src.Line(line)[len(before):]) == "" {
		return w.replaceSource(from, start, "", from, from)
	}
	marker := m[2]
	if m[3] != "" {
		n, _ := strconv.Atoi(m[3])
		marker = strconv.Itoa(n+1) + marker[len(m[3]):]
	}
	text := w.newline() + m[1] + marker + " "
	if m[4] != "" {
		text += "[ ] "
	}
	return w.replaceSource(start, end, text, start+len(text), start+len(text))
}

// deleteExpandedLink removes hidden `[` and `](url)` delimiters together with
// the visible label when Backspace/Delete deletes the full visible text of a
// hidden link in live mode, preventing empty `[](url)` shells.
func (w *previewWindow) deleteExpandedLink() bool {
	if w.mode != modePreview || w.live == nil || w.sourceView == nil {
		return false
	}
	v := w.sourceView
	if v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	if start >= end {
		return false
	}
	src := v.TextSnapshot()
	firstLine := src.LineOf(start)
	lastLine := src.LineOf(end)
	proj, ok := v.DocProjectionAt(firstLine).(*inlineProjection)
	if !ok {
		return false
	}
	blockStart, _, ok := v.DocBlockAtLine(firstLine)
	if !ok {
		return false
	}
	if lastBlockStart, _, ok := v.DocBlockAtLine(lastLine); !ok || lastBlockStart != blockStart {
		return false
	}
	base := src.LineStart(blockStart)
	newStart, newEnd, expanded := proj.expandDeletedLink(start-base, end-base)
	if !expanded {
		return false
	}
	return w.replaceSource(base+newStart, base+newEnd, "", base+newStart, base+newStart)
}
