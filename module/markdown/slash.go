// Adapted from MarkStack cmd/markstack/slash_menu.go (b44d0b8c).
// Copyright 2026 MarkStack Contributors. Apache-2.0, see LICENSE.markstack.
// Lithe applies one source edit through the host's versioned document queue.

package main

import (
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

type slashMenu struct {
	start, end, revision int
	rows, columns        int
	matches              []*slashItem
	selected             int // -1 until the user picks a row
	hovered              int
	visible, reveal      bool
	awaitingFocus        bool

	// Cached live example preview so hovering does not reparse/relayout each frame.
	exampleSample string
	exampleWidth  float32
	exampleDark   bool
	exampleDoc    markdown.Document
	exampleView   components.MarkdownView
}

// The editing modes share a single source view. Use the live index when the
// parsed preview trails the latest edits, including after a paste or undo.
func (w *previewWindow) proseLine(line int) bool {
	if line < w.fmLines || w.liveTooLarge() {
		return false
	}
	if l := w.live; l != nil {
		i := l.lowerBound(line)
		return i == len(l.blocks) || l.blocks[i].first > line || l.blocks[i].kind != markdown.Code
	}
	local := w.localLine(line)
	if w.previewDirty || local < 0 || local >= len(w.lineStarts) {
		return false
	}
	at := w.lineStarts[local]
	blocks := w.parsed.Blocks
	i := sort.Search(len(blocks), func(i int) bool { return blocks[i].End >= at })
	return i == len(blocks) || blocks[i].Start > at || blocks[i].Kind != markdown.Code
}

func (w *previewWindow) updateSlash(shortcut bool) {
	w.slash = nil
	v := w.sourceView
	start, end := v.Selection()
	if v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() || start != end {
		return
	}
	src := v.TextSnapshot()
	line := src.LineOf(end)
	from := src.LineStart(line)
	if end-from > maxLiveBlockBytes || !w.proseLine(line) {
		return
	}
	before, _ := src.Substring(from, end)
	query := ""
	if !shortcut {
		prefix, typed, ok := slashQuery(before)
		if !ok || len(typed) > 64 {
			return
		}
		start = from + len(prefix)
		query = strings.ToLower(typed)
	}
	if insideBacktickCode(before, start-from) {
		return
	}
	m := &slashMenu{start: start, end: end, revision: v.Revision(), rows: 3, columns: 3}
	for i := range slashCatalog {
		item := &slashCatalog[i]
		if item.id == "frontmatter" && (line != 0 || strings.TrimSpace(before[:start-from]) != "" || w.fmLines > 0) {
			continue
		}
		if item.matches(query) {
			m.matches = append(m.matches, item)
		}
	}
	if len(m.matches) == 0 {
		return
	}
	if !shortcut {
		m.selected = -1
	}
	m.hovered = -1
	m.reveal = true
	m.awaitingFocus = shortcut
	w.slash = m
}

func (m *slashMenu) current(v *editorview.View) bool {
	a, b := v.SelectionOffsets()
	return a == b && b == m.end && v.Revision() == m.revision
}

func (w *previewWindow) writingKey(e gfx.KeyEvent) bool {
	v := w.sourceView
	if e.Release || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	if w.emojiKey(e) {
		return true
	}
	m := w.slash
	if m == nil || !m.visible || !m.current(v) {
		primary := gfx.ModifierControl
		if runtime.GOOS == "darwin" {
			primary = gfx.ModifierMeta
		}
		if _, _, _, _, _, _, inTable := w.activeTableCell(); inTable {
			switch {
			case e.Key == gfx.KeyEnter && e.Modifiers == primary:
				return w.addTableRowBelow()
			case e.Key == gfx.KeyBackspace && e.Modifiers == primary|gfx.ModifierShift:
				return w.deleteActiveTableRow()
			}
		}
		if e.Key == gfx.KeyEnter && e.Modifiers == primary {
			return w.exitCurrentBlock()
		}
		if w.moveKey(e) || w.tableKey(e) {
			return true
		}
		if (e.Key == gfx.KeyBackspace || e.Key == gfx.KeyDelete) && e.Modifiers == 0 {
			if w.deleteExpandedLink() || w.deleteFormattedText(e.Key == gfx.KeyBackspace) || w.fencedKey(e.Key == gfx.KeyBackspace) {
				return true
			}
			if e.Key == gfx.KeyBackspace && (w.deleteEmptyPair() || w.backspaceKey()) {
				return true
			}
			if e.Key == gfx.KeyDelete && w.deleteKey() {
				return true
			}
		}
		if e.Key == gfx.KeyTab && (e.Modifiers == 0 || e.Modifiers == gfx.ModifierShift) {
			return w.indentListItem(e.Modifiers == gfx.ModifierShift)
		}
		if e.Key == gfx.KeyDown && e.Modifiers == 0 && w.leaveLastBlock() {
			return true
		}
		if e.Key == gfx.KeyEnter && e.Modifiers == gfx.ModifierShift {
			return w.softLineBreak()
		}
		if e.Key == gfx.KeyEnter && e.Modifiers == 0 {
			if w.completeCodeFence() {
				return true
			}
			if w.completeMathBlock() {
				return true
			}
			if w.enterKey() {
				return true
			}
			if w.mode != modePreview && w.continueList() {
				return true
			}
			return w.indentCodeNewline()
		}
		return false
	}
	i := m.selected
	if m.matches[max(i, 0)].id == "table" {
		switch {
		case e.Key == gfx.KeyLeft && e.Modifiers == 0:
			m.columns = max(1, m.columns-1)
		case e.Key == gfx.KeyRight && e.Modifiers == 0:
			m.columns = min(12, m.columns+1)
		case e.Key == gfx.KeyUp && e.Modifiers == gfx.ModifierShift:
			m.rows = max(2, m.rows-1)
		case e.Key == gfx.KeyDown && e.Modifiers == gfx.ModifierShift:
			m.rows = min(20, m.rows+1)
		default:
			return w.slashKey(e)
		}
		m.selected = max(i, 0)
		return true
	}
	return w.slashKey(e)
}

func (w *previewWindow) slashKey(e gfx.KeyEvent) bool {
	m := w.slash
	if e.Modifiers != 0 {
		return false
	}
	switch e.Key {
	case gfx.KeyEscape:
		w.slash = nil
	case gfx.KeyEnter, gfx.KeyTab:
		// A query may be a literal path. Only an explicit choice arms Enter.
		if e.Key == gfx.KeyEnter && m.selected < 0 {
			w.slash = nil
			return w.enterKey() || w.mode != modePreview && w.continueList()
		}
		w.insertSlash(m.matches[max(m.selected, 0)])
	case gfx.KeyUp, gfx.KeyDown:
		m.hovered = -1
		if e.Key == gfx.KeyUp {
			m.selected = (max(0, m.selected) + len(m.matches) - 1) % len(m.matches)
		} else {
			m.selected = (m.selected + 1) % len(m.matches)
		}
		m.reveal = true
	default:
		return false
	}
	return true
}

func (w *previewWindow) insertSlash(item *slashItem) {
	m, v := w.slash, w.sourceView
	w.slash = nil
	if m == nil || !m.visible || v == nil || !m.current(v) {
		return
	}
	nl := w.newline()
	text, caret := w.slashTemplate(item, m, nl)
	start := m.start
	if item.id != "link" && item.id != "image" {
		src := v.TextSnapshot()
		from := src.LineStart(src.LineOf(start))
		prefix, _ := src.Substring(from, start)
		if strings.TrimSpace(prefix) != "" {
			text = nl + nl + text
			caret += 2 * len(nl)
		} else if item.id == "frontmatter" {
			start = from
		}
		if m.end < trimCR(src, src.LineEnd(src.LineOf(m.end))) && !strings.HasSuffix(text, nl) {
			text += nl + nl
		}
	}
	end := start + caret
	if item.id == "table" {
		end += len(tr(w.lang, "slash.column") + " 1")
	}
	w.replaceSource(start, m.end, text, start+caret, end)
}

func (w *previewWindow) slashTemplate(item *slashItem, m *slashMenu, nl string) (string, int) {
	var text string
	switch item.id {
	case "code":
		return item.syntax + nl + nl + item.syntax, len(item.syntax) + len(nl)
	case "rule", "toc":
		text = item.syntax + nl + nl
	case "frontmatter":
		start := "---" + nl + "title: "
		return start + nl + "tags: []" + nl + "---" + nl + nl, len(start)
	case "callout":
		text = "> [!NOTE]" + nl + "> "
	case "footnote":
		ref := "[^" + strconv.Itoa(nextFootnoteNumber(w.draftText())) + "]"
		text = ref + nl + nl + ref + ": "
	case "table":
		return buildTable(tr(w.lang, "slash.column"), m.rows, m.columns, nl), 2
	case "link", "image":
		return item.syntax, strings.IndexByte(item.syntax, ']')
	case "math":
		return "$$" + nl + nl + "$$", 2 + len(nl)
	default:
		if body, ok := mermaidTemplate(item.id, nl); ok {
			fence := "```"
			start := fence + "mermaid" + nl
			return start + body + nl + fence, len(start)
		}
		text = strings.TrimSpace(item.syntax) + " "
	}
	return text, len(text)
}

func (w *previewWindow) replaceSource(start, end int, text string, anchor, caret int) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return false
	}
	change := editorview.TextEdit{Range: editorview.Range{Start: start, End: end}, Text: text}
	if err := v.ApplyEdits([]editorview.TextEdit{change}); err != nil {
		w.m.notifyError(w.ref, tr(w.lang, "edit.commandFailed"))
		return false
	}
	v.SetSelection(anchor, caret)
	w.focusSource = true
	w.wakes.Invalidate()
	return true
}
