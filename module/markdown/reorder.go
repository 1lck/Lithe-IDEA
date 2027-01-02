package main

import (
	"encoding/json"
	"hash/maphash"
	"strings"
	"unicode/utf16"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/markdown"
)

type editPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type editSelection struct {
	Anchor editPosition `json:"anchor"`
	Active editPosition `json:"active"`
}

func positionIn(text rope.Rope, at int) editPosition {
	line := text.LineOf(at)
	column := 1
	text.Chunks(text.LineStart(line), at, func(part string) bool {
		for _, r := range part {
			column += utf16.RuneLen(r)
		}
		return true
	})
	return editPosition{line + 1, column}
}

func (s editSelection) restore(v *editorview.View) {
	text := v.TextSnapshot()
	a, err := editorview.OffsetOfSnapshot(text, s.Anchor.Line-1, s.Anchor.Column-1)
	if err != nil {
		return
	}
	c, err := editorview.OffsetOfSnapshot(text, s.Active.Line-1, s.Active.Column-1)
	if err == nil {
		v.SetSelection(a, c)
	}
}

type moveSnapshot struct {
	id                      string
	version                 uint64
	revision, anchor, caret int
	text                    rope.Rope
	from                    sourceUnit
	mode                    viewMode
	selections              bool
}

func (w *previewWindow) canMove() bool {
	v := w.sourceView
	return w.loaded && !w.closed && !w.readOnly && !w.editFailed && w.move == nil &&
		!w.loading && !w.refreshPending && len(w.edits) == 0 && v != nil &&
		!v.ReadOnly() && !v.HasExtraCarets() && !v.IsComposing() && !w.liveTooLarge()
}

func (w *previewWindow) captureMove(from sourceUnit) moveSnapshot {
	v := w.sourceView
	a, c := v.SelectionOffsets()
	return moveSnapshot{id: w.docID, version: w.version, revision: v.Revision(), text: v.TextSnapshot(),
		from: from, anchor: a, caret: c, mode: w.mode, selections: w.editSelections}
}

func (s *moveSnapshot) current(w *previewWindow) bool {
	if w.docID != s.id || w.version != s.version || w.mode != s.mode || w.sourceView == nil {
		return false
	}
	v := w.sourceView
	a, c := v.SelectionOffsets()
	return v.Revision() == s.revision && a == s.anchor && c == s.caret && s.text.Same(v.TextSnapshot())
}

type movePlan struct {
	params        map[string]any
	text          string
	content       editorview.Content
	anchor, caret int
}

// Compare the actual Markdown blocks after re-parsing both seams. A list,
// table, or open fence absorbing a neighbour changes at least one unit.
func sameUnits(before, after string) bool {
	type unitKey struct {
		text  string
		kind  markdown.Kind
		level int
	}
	counts := make(map[unitKey]int)
	var parsed markdown.Document
	index := liveEditor{seed: maphash.MakeSeed()}
	for pass, source := range []string{before, after} {
		parsed.Parse(source)
		lines := computeLineStarts(source)
		blocks := index.index(&parsed, lines, 0)
		units := groupedUnits(nil, blocks, func(i int) string {
			line, _, _ := strings.Cut(source[lines[i]:], "\n")
			return line
		})
		block := 0
		for _, u := range units {
			// An outdented quote can start inside a rendered paragraph.
			for blocks[block].last < u.first {
				block++
			}
			end := len(source)
			if u.last+1 < len(lines) {
				end = lines[u.last+1]
			}
			root := blocks[block]
			// Viva counts even a single space after a list as nesting. A
			// paragraph outside the item's content column is a top-level unit.
			if root.kind == markdown.Paragraph && !root.quoted {
				root.level = 0
			}
			key := unitKey{strings.TrimRight(source[lines[u.first]:end], "\r\n"), root.kind, root.level}
			if pass == 0 {
				counts[key]++
			} else {
				if counts[key] == 0 {
					return false
				}
				counts[key]--
			}
		}
	}
	for _, n := range counts {
		if n != 0 {
			return false
		}
	}
	return true
}

func moveBodyOffset(text string) int {
	if fm := parseLeadingFrontMatter(text); fm != nil {
		return fm.End
	}
	if strings.HasPrefix(text, utf8BOM) {
		return len(utf8BOM)
	}
	return 0
}

// Compute in the ORIGINAL coordinate space. Moving down takes the separator
// after the source, moving up takes the one before it. The document's final
// line break therefore stays at EOF, including when the final block moves.
func (s *moveSnapshot) plan(target sourceUnit, after bool) (*movePlan, string) {
	src := s.text
	if target.first < 0 || target.last >= src.LineCount() ||
		s.from.first < 0 || s.from.last >= src.LineCount() ||
		target.first <= s.from.last && target.last >= s.from.first {
		return nil, ""
	}
	a, b := s.from.bounds(src)
	start, end := target.bounds(src)
	text := src.String()
	offset := moveBodyOffset(text)
	if strings.HasPrefix(text, utf8BOM) {
		a, start = max(a, len(utf8BOM)), max(start, len(utf8BOM))
	}
	if a < offset || start < offset {
		return nil, "move.invalid"
	}
	at := start
	if after {
		at = end
	}
	left, right := a, b
	// Move complete blank lines with their whitespace. Stop before the next
	// block's indentation and after any hard-break spaces in the previous one.
	if at > b {
		for row := src.LineOf(b) + 1; row < src.LineCount(); row++ {
			right = src.LineStart(row)
			if !blankLine(src.Line(row)) {
				break
			}
		}
	} else {
		for row := s.from.first - 1; row >= 0; row-- {
			left = trimCR(src, src.LineEnd(row))
			if !blankLine(src.Line(row)) {
				break
			}
		}
	}
	if at >= left && at <= right {
		return nil, ""
	}
	sep := text[left:a] + text[b:right]
	if sep == "" || a >= b {
		return nil, "move.invalid"
	}
	body := text[a:b]
	insert := body + sep
	dest := at
	if at > right {
		dest -= right - left
	}
	if after {
		insert = sep + body
		dest += len(sep)
	}
	// The host rewrites replacement line breaks to the first line ending.
	// Do not silently alter a mixed-ending block or an isolated CR.
	nl := "\n"
	if i := strings.IndexByte(text, '\n'); i > 0 && text[i-1] == '\r' {
		nl = "\r\n"
	}
	if strings.ContainsAny(strings.ReplaceAll(insert, nl, ""), "\r\n") {
		return nil, "move.invalid"
	}
	edits := []map[string]any{
		{"range": map[string]editPosition{"start": positionIn(src, left), "end": positionIn(src, right)}, "text": ""},
		{"range": map[string]editPosition{"start": positionIn(src, at), "end": positionIn(src, at)}, "text": insert},
	}
	var next rope.Rope
	if at < left {
		next = src.Replace(left, right, nil).Replace(at, at, []byte(insert))
	} else {
		next = src.Replace(at, at, []byte(insert)).Replace(left, right, nil)
	}
	plan := &movePlan{anchor: dest, caret: dest, params: map[string]any{
		"documentID": s.id, "expectedVersion": s.version, "edits": edits,
	}}
	if min(s.anchor, s.caret) >= a && max(s.anchor, s.caret) <= b {
		plan.anchor += s.anchor - a
		plan.caret += s.caret - a
	}
	if s.selections {
		plan.params["selectionBefore"] = editSelection{positionIn(src, s.anchor), positionIn(src, s.caret)}
		plan.params["selectionAfter"] = editSelection{positionIn(next, plan.anchor), positionIn(next, plan.caret)}
	}
	// Reserve space for the SDK's context and JSON-RPC envelope.
	const maxParams = (1 << 20) - 4096
	raw, err := json.Marshal(plan.params)
	if err != nil || len(raw) > maxParams {
		return nil, "move.large"
	}
	plan.text = next.String()
	if plan.text == text {
		return nil, ""
	}
	if moveBodyOffset(plan.text) != offset ||
		!strings.HasPrefix(plan.text, text[:offset]) || !sameUnits(text[offset:], plan.text[offset:]) {
		return nil, "move.invalid"
	}
	plan.content = editorview.PrepareText(next)
	return plan, ""
}

func (m *module) moveDiagnostic(code string) {
	if m.backend != nil {
		// log-exempt: 诊断自身失败，避免递归写入同一通道。
		_ = m.backend.Handle().Diagnostics().Degraded(previewOpenFunction, code)
	}
}

func (w *previewWindow) submitMove(s moveSnapshot, target sourceUnit, after bool) {
	if !w.canMove() || !s.current(w) {
		return
	}
	w.move = &s
	w.moveError = ""
	go func() {
		plan, reason := s.plan(target, after)
		w.post(func() {
			if w.move != &s {
				return
			}
			w.move = nil
			if !s.current(w) || !w.canMove() || plan == nil {
				w.moveError = reason
				if !s.current(w) {
					w.moveError = "move.changed"
				}
				if len(w.edits) > 0 {
					w.sendEdit()
				} else if w.refreshPending {
					w.refreshAsync()
				}
				w.wakes.Invalidate()
				return
			}
			// Never publish the tentative permutation as a local edit. Only
			// the host can authorize it against the version captured on press.
			w.move = &s
			ref := w.ref
			go func() {
				next, err := w.m.applyBatch(ref, s.id, plan.params)
				if err != nil {
					w.m.moveDiagnostic("editRejected")
				}
				w.post(func() {
					if w.move != &s || w.closed || w.docID != s.id {
						return
					}
					w.move = nil
					if len(w.edits) > 0 {
						// Input raced the RPC. Its offsets belong to the old
						// text; preserve the entire local draft for recovery.
						w.edits = nil
						w.editFailed = true
						w.sourceView.SetReadOnly(true)
					} else if err != nil || next <= s.version {
						w.moveError = "move.failed"
						w.refreshAsync()
					} else if !s.current(w) || w.sourceView.IsComposing() {
						w.refreshAsync()
					} else {
						w.version = next
						w.stopLiveEditing()
						w.sourceView.ShowContent(plan.content)
						w.sourceView.SetSelection(plan.anchor, plan.caret)
						w.setSource(plan.text)
						w.gutter.hoverValid = false
						w.focusSource = true
						if w.refreshPending {
							w.refreshAsync()
						}
					}
					w.wakes.Invalidate()
				})
			}()
		})
	}()
}
