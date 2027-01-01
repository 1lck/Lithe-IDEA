package main

import (
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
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
		if direct && (event.Kind == app.TextInsert || event.Kind == app.TextPaste) && strings.ContainsAny(event.Text, "|\n\r") && w.escapeTableTextInput(start, end, event.Text) {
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
		case "（":
			return w.wrapPair("（", "）")
		case "【":
			return w.wrapPair("【", "】")
		case "「":
			return w.wrapPair("「", "」")
		case "《":
			return w.wrapPair("《", "》")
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

// tryTaskInputRule turns "[] ", "[ ] ", "[x] ", or "[X] " at the start of a line into a task item.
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
	var next string
	switch trimmed {
	case "[] ", "[ ] ":
		next = indent + "- [ ] "
	case "[x] ", "[X] ":
		next = indent + "- [x] "
	default:
		return false
	}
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
	if e.Modifiers == primary|gfx.ModifierShift {
		switch key {
		case "x":
			return w.formatSelection("~~", "")
		case "h":
			return w.formatSelection("==", "")
		case "k":
			return w.insertCodeBlockShortcut()
		case "q":
			return w.toggleCurrentBlockKind("quote")
		case "m":
			return w.insertMathBlockShortcut()
		case "t":
			return w.insertTableShortcut()
		case "7":
			return w.toggleCurrentBlockKind("ordered")
		case "8":
			return w.toggleCurrentBlockKind("bullet")
		case "9":
			return w.toggleCurrentBlockKind("task")
		}
		return false
	}
	if e.Modifiers != primary {
		return false
	}
	switch key {
	case "/":
		w.updateSlash(true)
		return w.slash != nil
	case "0":
		return w.toggleHeadingLevel(0)
	case "1", "2", "3", "4", "5", "6":
		return w.toggleHeadingLevel(int(key[0] - '0'))
	case "b":
		return w.formatSelection("**", "")
	case "i":
		return w.formatSelection("*", "")
	case "k":
		return w.formatSelection("link", "")
	case "`", "e":
		return w.formatSelection("`", "")
	case "v":
		if start, end := v.Selection(); start != end {
			if value, err := app.ClipboardText(); err == nil && w.pasteLink(value) {
				return true
			}
		}
		if value, err := app.ClipboardText(); err == nil && value != "" {
			if strings.ContainsAny(value, "|\n\r") {
				start, end := v.Selection()
				if w.escapeTableTextInput(start, end, value) {
					return true
				}
			}
		} else {
			return w.tryPasteClipboardImage()
		}
	}
	return false
}

func (w *previewWindow) toggleHeadingLevel(level int) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, _ := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	from := src.LineStart(line)
	to := trimCR(src, src.LineEnd(line))
	raw, _ := src.Substring(from, to)
	// Strip existing ATX heading prefix (and optional closing hashes).
	trimmed := strings.TrimLeft(raw, " \t")
	indent := raw[:len(raw)-len(trimmed)]
	curLevel := 0
	for curLevel < len(trimmed) && curLevel < 6 && trimmed[curLevel] == '#' {
		curLevel++
	}
	body := raw
	if curLevel > 0 && (curLevel == len(trimmed) || trimmed[curLevel] == ' ' || trimmed[curLevel] == '\t') {
		body = strings.TrimLeft(trimmed[curLevel:], " \t")
		body = body[:trimATXClosingHashes(body, 0, len(body))]
	} else {
		curLevel = 0
		body = strings.TrimLeft(stripBlockRe.ReplaceAllString(raw, "$1"), " \t")
	}
	// Typora toggle: pressing the current heading level reverts to paragraph.
	if level == 0 || level == curLevel {
		next := indent + body
		delta := len(next) - len(raw)
		caret := min(max(from, start+delta), from+len(next))
		return w.replaceSource(from, to, next, caret, caret)
	}
	prefix := strings.Repeat("#", level) + " "
	next := indent + prefix + body
	delta := len(next) - len(raw)
	caret := min(max(from+len(indent)+len(prefix), start+delta), from+len(next))
	return w.replaceSource(from, to, next, caret, caret)
}

func (w *previewWindow) toggleCurrentBlockKind(kind string) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	firstLine, lastLine := src.LineOf(start), src.LineOf(end)
	if !w.proseLine(firstLine) {
		return false
	}
	target := kind
	if w.currentLineBlockKind(firstLine) == kind {
		target = "paragraph"
	}
	return w.convertBlockKind(firstLine, lastLine, target)
}

func (w *previewWindow) insertCodeBlockShortcut() bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	nl := w.newline()
	if start != end {
		selected, _ := src.Substring(start, end)
		lead := ""
		if start > src.LineStart(line) {
			lead = nl + nl
		}
		block := lead + "```" + nl + selected + nl + "```"
		caret := start + len(lead) + 3
		return w.replaceSource(start, end, block, caret, caret)
	}
	from := src.LineStart(line)
	to := trimCR(src, src.LineEnd(line))
	lead := ""
	if strings.TrimSpace(strings.TrimSuffix(src.Line(line), "\r")) != "" {
		start = to
		lead = nl + nl
	} else {
		start = from
		end = to
	}
	block := lead + "```" + nl + nl + "```"
	caret := start + len(lead) + 3 + len(nl)
	return w.replaceSource(start, end, block, caret, caret)
}

func (w *previewWindow) insertMathBlockShortcut() bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	nl := w.newline()
	if start != end {
		selected, _ := src.Substring(start, end)
		block := "$$" + nl + selected + nl + "$$"
		caret := start + 2 + len(nl) + len(selected)
		return w.replaceSource(start, end, block, caret, caret)
	}
	lead := ""
	if strings.TrimSpace(strings.TrimSuffix(src.Line(line), "\r")) != "" {
		start = trimCR(src, src.LineEnd(line))
		end = start
		lead = nl + nl
	}
	block := lead + "$$" + nl + nl + "$$"
	caret := start + len(lead) + 2 + len(nl)
	return w.replaceSource(start, end, block, caret, caret)
}

func (w *previewWindow) insertTableShortcut() bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, _ := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	nl := w.newline()
	at := start
	lead := ""
	if strings.TrimSpace(strings.TrimSuffix(src.Line(line), "\r")) != "" {
		at = trimCR(src, src.LineEnd(line))
		lead = nl + nl
	}
	colLabel := tr(w.lang, "slash.column")
	tbl := lead + buildTable(colLabel, 3, 3, nl)
	selStart := at + len(lead) + 2
	selEnd := selStart + len(colLabel+" 1")
	return w.replaceSource(at, at, tbl, selStart, selEnd)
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

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func wordBoundsInLine(line string, col int) (int, int, bool) {
	if col <= 0 || col >= len(line) {
		return 0, 0, false
	}
	leftR, _ := utf8.DecodeLastRuneInString(line[:col])
	rightR, _ := utf8.DecodeRuneInString(line[col:])
	if !isWordRune(leftR) || !isWordRune(rightR) {
		return 0, 0, false
	}
	lo, hi := col, col
	for lo > 0 {
		r, sz := utf8.DecodeLastRuneInString(line[:lo])
		if !isWordRune(r) {
			break
		}
		lo -= sz
	}
	for hi < len(line) {
		r, sz := utf8.DecodeRuneInString(line[hi:])
		if !isWordRune(r) {
			break
		}
		hi += sz
	}
	return lo, hi, hi > lo
}

func (w *previewWindow) formatSelection(marker, dest string) bool {
	r := w.formatRange()
	if !r.allowed || r.codeWidth > 0 && marker != "`" {
		return false
	}
	v := w.sourceView
	start, end := r.start, r.end
	src := v.TextSnapshot()
	// Typora convenience: formatting with a collapsed caret inside a word wraps/unwraps that word.
	if start == end && r.codeWidth == 0 && marker != "link" {
		line := src.LineOf(start)
		base := src.LineStart(line)
		if lo, hi, ok := wordBoundsInLine(strings.TrimSuffix(src.Line(line), "\r"), start-base); ok {
			start, end = base+lo, base+hi
		}
	}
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

var (
	listPrefix    = regexp.MustCompile(`^([ \t]*)([-+*]|([0-9]{1,9})[.)]|>)[ \t]+(\[[ xX]\][ \t]+)?`)
	headingPrefix = regexp.MustCompile(`^([ \t]*)(#{1,6})[ \t]+`)
	orderedPrefix = regexp.MustCompile(`^([ \t]*)([0-9]{1,9})([.)])([ \t]+)`)
)

// completeMathBlock auto-closes a standalone `$$` line on Enter into `$$\n|\n$$`.
func (w *previewWindow) completeMathBlock() bool {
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
	_, to := src.LineSpan(line)
	if start != to && !(start == to-1 && src.ByteAt(start) == '\r') {
		return false
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	trimmed := strings.TrimLeft(raw, " \t")
	if strings.TrimSpace(trimmed) != "$$" {
		return false
	}
	// Do not auto-close if we are closing an already open $$ block above.
	open := false
	for i := w.fmLines; i < line; i++ {
		if strings.TrimSpace(strings.TrimSuffix(src.Line(i), "\r")) == "$$" {
			open = !open
		}
	}
	if open {
		return false
	}
	indent := raw[:len(raw)-len(trimmed)]
	nl := w.newline()
	insert := nl + indent + nl + indent + "$$"
	caret := start + len(nl) + len(indent)
	return w.replaceSource(start, start, insert, caret, caret)
}

// indentCodeNewline preserves leading indentation when pressing Enter inside a fenced code block.
func (w *previewWindow) indentCodeNewline() bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if w.proseLine(line) {
		return false
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	indent := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
	col := start - src.LineStart(line)
	if col < len(indent) {
		indent = indent[:col]
	}
	insert := w.newline() + indent
	return w.replaceSource(start, end, insert, start+len(insert), start+len(insert))
}

// softLineBreak handles Shift+Enter: inserts a single newline without creating a new
// paragraph or spawning a new list bullet (matching Typora's Shift+Enter).
func (w *previewWindow) softLineBreak() bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	nl := w.newline()
	prefix := ""
	raw := strings.TrimSuffix(src.Line(line), "\r")
	if m := listPrefix.FindStringSubmatch(raw); m != nil && m[2] == ">" {
		prefix = m[1] + "> "
	} else {
		prefix = raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
		col := start - src.LineStart(line)
		if col < len(prefix) {
			prefix = prefix[:col]
		}
	}
	insert := nl + prefix
	return w.replaceSource(start, end, insert, start+len(insert), start+len(insert))
}

// exitCurrentBlock handles Cmd/Ctrl+Enter: cleanly jumps past the current code fence,
// math block, table, blockquote, list, or paragraph and opens a fresh paragraph below.
func (w *previewWindow) exitCurrentBlock() bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	_, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(end)
	endLine := line
	if _, last, ok := w.activeBlockSpan(line); ok {
		endLine = last
	}
	// If inside an active list or blockquote made of consecutive items, exit after current item/block.
	at := trimCR(src, src.LineEnd(endLine))
	nl := w.newline()
	// If a blank line already sits below the block and has an empty line after it, move there;
	// otherwise insert a clean paragraph break.
	if endLine+1 < src.LineCount() && strings.TrimSpace(src.Line(endLine+1)) == "" {
		nextBlank := src.LineStart(endLine + 1)
		if endLine+2 >= src.LineCount() || strings.TrimSpace(src.Line(endLine+2)) == "" {
			return w.replaceSource(at, at, nl+nl, at+len(nl)*2, at+len(nl)*2)
		}
		// Insert a fresh paragraph inside the existing gap: block\n\n|\n\nnextBlock.
		return w.replaceSource(nextBlank, nextBlank, nl+nl, nextBlank+len(nl), nextBlank+len(nl))
	}
	insert := nl + nl
	caret := at + len(insert)
	return w.replaceSource(at, at, insert, caret, caret)
}

// typoraParagraphEnter implements Typora's signature Enter behavior in Preview mode:
// pressing Enter in a non-empty paragraph or heading opens a new Markdown paragraph (\n\n).
// Pressing Enter on an already-empty line keeps single \n.
func (w *previewWindow) typoraParagraphEnter() bool {
	if w.mode != modePreview {
		return false
	}
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if !w.proseLine(line) {
		return false
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	if strings.TrimSpace(raw) == "" {
		return false
	}
	nl := w.newline()
	// Caret right at the start of heading body (`# |Title`): insert an empty paragraph above
	// and keep the heading intact below (Typora behavior).
	if start == end {
		if hm := headingPrefix.FindStringSubmatchIndex(raw); hm != nil {
			from := src.LineStart(line)
			if start == from+hm[1] {
				insert := nl + nl
				return w.replaceSource(from, from, insert, from+len(insert)+hm[1], from+len(insert)+hm[1])
			}
		}
	}
	insert := nl + nl
	caret := start + len(insert)
	return w.replaceSource(start, end, insert, caret, caret)
}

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
	// Empty list/task/quote line: outdent if indented, otherwise exit cleanly.
	if len(before) == len(m[0]) && strings.TrimSpace(src.Line(line)[len(before):]) == "" {
		if m[2] != ">" && len(m[1]) > 0 {
			return w.indentListItem(true)
		}
		return w.replaceSource(from, start, "", from, from)
	}
	marker := m[2]
	nextNum := 0
	if m[3] != "" {
		n, _ := strconv.Atoi(m[3])
		nextNum = n + 1
		marker = strconv.Itoa(nextNum) + marker[len(m[3]):]
	}
	nl := w.newline()
	text := nl + m[1] + marker + " "
	if m[4] != "" {
		text += "[ ] "
	}
	// For ordered lists, auto-renumber contiguous following siblings at the same indent in one edit.
	if nextNum > 0 && line+1 < src.LineCount() {
		indent := m[1]
		delim := m[2][len(m[3]):]
		tailEnd := trimCR(src, src.LineEnd(line))
		// Only auto-renumber when splitting at end of current item line.
		if end == tailEnd {
			var renumbered strings.Builder
			renumbered.WriteString(text)
			expect := nextNum + 1
			lastLine := line
			changed := false
			for ln := line + 1; ln < src.LineCount() && ln-line <= 128; ln++ {
				raw := strings.TrimSuffix(src.Line(ln), "\r")
				om := orderedPrefix.FindStringSubmatchIndex(raw)
				if om == nil || raw[om[2]:om[3]] != indent || raw[om[6]:om[7]] != delim {
					break
				}
				curN, _ := strconv.Atoi(raw[om[4]:om[5]])
				if curN != expect-1 && curN != expect {
					break
				}
				renumbered.WriteString(nl)
				if curN != expect {
					renumbered.WriteString(indent)
					renumbered.WriteString(strconv.Itoa(expect))
					renumbered.WriteString(raw[om[6]:])
					changed = true
				} else {
					renumbered.WriteString(raw)
				}
				expect++
				lastLine = ln
			}
			if changed {
				replaceEnd := trimCR(src, src.LineEnd(lastLine))
				caret := start + len(text)
				return w.replaceSource(start, replaceEnd, renumbered.String(), caret, caret)
			}
		}
	}
	return w.replaceSource(start, end, text, start+len(text), start+len(text))
}

// smartBackspace implements Typora-grade Backspace in Preview mode:
//   - at the start of a heading/list/task/quote body, cleanly strips/outdents the prefix in one edit;
//   - at the start of a paragraph after a blank separator line (or on an empty paragraph after \n\n),
//     collapses the paragraph break cleanly in one edit (symmetric with Typora Enter);
//   - between an empty delimiter pair (`()`, `[]`, `""`, ```` “ ````), deletes both characters.
func (w *previewWindow) smartBackspace() bool {
	if w.mode != modePreview {
		return false
	}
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
	to := trimCR(src, src.LineEnd(line))
	if to-from > maxLiveBlockBytes {
		return false
	}
	raw, _ := src.Substring(from, to)
	col := start - from

	// 1. Delete empty pair (`(|)`, `[|]`, `"|"`, `` `|` ``).
	if col > 0 && col < len(raw) {
		a, b := raw[col-1], raw[col]
		if (a == '(' && b == ')') || (a == '[' && b == ']') || (a == '"' && b == '"') || (a == '`' && b == '`') {
			return w.replaceSource(start-1, start+1, "", start-1, start-1)
		}
	}

	// 2. Right after a heading prefix (`# |Title` or `# |`): strip prefix cleanly.
	if hm := headingPrefix.FindStringSubmatchIndex(raw); hm != nil && col == hm[1] {
		indentEnd := hm[3]
		return w.replaceSource(from+indentEnd, start, "", from+indentEnd, from+indentEnd)
	}

	// 3. Right after a task/list/quote prefix.
	if lm := listPrefix.FindStringSubmatchIndex(raw); lm != nil && col == lm[1] {
		indentLen := lm[3] - lm[2]
		marker := raw[lm[4]:lm[5]]
		hasTask := lm[8] >= 0 && lm[9] > lm[8]
		restEmpty := strings.TrimSpace(raw[col:]) == ""
		if hasTask {
			if restEmpty {
				if indentLen > 0 {
					return w.indentListItem(true)
				}
				return w.replaceSource(from, start, "", from, from)
			}
			// Convert `- [ ] |Task` -> `- |Task` so one more Backspace converts to plain text.
			return w.replaceSource(from+lm[8], start, "", from+lm[8], from+lm[8])
		}
		if marker == ">" {
			return w.replaceSource(from+indentLen, start, "", from+indentLen, from+indentLen)
		}
		if indentLen > 0 {
			return w.indentListItem(true)
		}
		return w.replaceSource(from, start, "", from, from)
	}

	// 4. Symmetric paragraph-break Backspace:
	//    - `Para 1\n\n|` (empty line after blank line) -> `Para 1|`
	//    - `Para 1\n\n|Para 2` (start of paragraph after single blank separator) -> `Para 1|Para 2`
	if col == 0 && line >= 2 && line-2 >= w.fmLines {
		prevLine := strings.TrimSuffix(src.Line(line-1), "\r")
		prevPrev := strings.TrimSuffix(src.Line(line-2), "\r")
		if strings.TrimSpace(prevLine) == "" && strings.TrimSpace(prevPrev) != "" && w.proseLine(line-2) {
			// Do not merge into a table, horizontal rule, or closing fence.
			if w.live != nil {
				idx := w.live.lowerBound(line - 2)
				if idx < len(w.live.blocks) && w.live.blocks[idx].last == line-2 {
					k := w.live.blocks[idx].kind
					if k == markdown.Table || k == markdown.Code || k == markdown.Rule {
						return false
					}
				}
			}
			joinAt := trimCR(src, src.LineEnd(line-2))
			return w.replaceSource(joinAt, start, "", joinAt, joinAt)
		}
	}
	return false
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
