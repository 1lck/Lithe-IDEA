package workbench

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// relocateDocumentBreakpoints moves the breakpoints of a file across one edit of it, so a line
// that is typed above a breakpoint keeps the breakpoint on its statement. Core decides where
// each breakpoint lands. The text before the edit is the one the document last had, so every
// edit updates it, with or without breakpoints.
//
// This runs on the window thread on every key, so what crosses to Core is a window of the text,
// not the document: the lines from the first line of the edit to the last line that has a
// breakpoint, with the edit and the breakpoints counted from the window's first line. An edit
// only reaches text from its own first line on, so the breakpoints on the lines above it are not
// part of the question and stay as they are; when every breakpoint is above the edit there is
// nothing to ask. The cost of a key is then the distance from the edit down to the last
// breakpoint, whatever the size of the document.
func (a *App) relocateDocumentBreakpoints(p *project, d *document, edit editorview.Edit) {
	before := d.breakpointText
	d.breakpointText = d.view.TextSnapshot()
	if p == nil || a.project != p || d.path == "" || d.large || len(p.debug.breakpoints[d.path]) == 0 || before.Len() == 0 {
		return
	}
	first, lineCount := edit.StartLine, before.LineCount()
	if first < 0 || edit.EndLine < first || edit.EndLine >= lineCount || edit.StartColumn < 0 || edit.EndColumn < 0 {
		// The edit names a place the text before it does not have: the breakpoints stay where
		// they are rather than move to a guessed line.
		return
	}
	// Breakpoint lines count from 1 and the edit's lines from 0.
	lines := p.debug.breakpoints[d.path]
	above := make([]debugBreakpoint, 0, len(lines))
	var below []debugBreakpoint
	last := edit.EndLine
	for _, point := range lines {
		line := int(point.line) - 1
		if line < first {
			above = append(above, point)
			continue
		}
		if line >= lineCount {
			// A breakpoint on a line the text before the edit does not have.
			return
		}
		point.line -= int64(first)
		below = append(below, point)
		last = max(last, line)
	}
	if len(below) == 0 {
		return
	}
	windowStart := before.LineStart(first)
	window, _ := before.Substring(windowStart, before.LineStart(last+1))
	editEnd := before.LineStart(edit.EndLine) - windowStart
	if editEnd > len(window) {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	moved, err := a.kernel.RelocateDebugBreakpoints(ctx, window, core.DebugTextEdit{
		// The window begins with the edit's first line, so the start column is the offset.
		StartUTF16Offset: int64(edit.StartColumn),
		EndUTF16Offset:   int64(utf16Length(window[:editEnd]) + edit.EndColumn),
		Replacement:      edit.Text,
	}, sourceBreakpoints(below))
	cancel()
	if err != nil {
		a.backgroundFailed("debug_relocate", err)
		return
	}
	next := above
	for _, point := range moved {
		next = append(next, debugBreakpoint{
			line:         point.Line + int64(first),
			disabled:     !point.Enabled,
			condition:    point.Condition,
			hitCondition: point.HitCondition,
			logMessage:   point.LogMessage,
		})
	}
	slices.SortFunc(next, func(x, y debugBreakpoint) int { return int(x.line - y.line) })
	if len(next) == 0 {
		delete(p.debug.breakpoints, d.path)
	} else {
		p.debug.breakpoints[d.path] = next
	}
	if p.debug.activeSession() != nil {
		a.sendDebugBreakpoints(p, d.path)
	}
}
