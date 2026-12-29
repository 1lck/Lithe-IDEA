package workbench

import (
	"context"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// relocateDocumentBreakpoints moves the breakpoints of a file across one edit of it, so a line
// that is typed above a breakpoint keeps the breakpoint on its statement. Core decides where
// each breakpoint lands. The text before the edit is the one the document last had, so every
// edit updates it, with or without breakpoints.
//
// This runs on the window thread on every key, so what crosses to Core is a window of the text,
// not the document: the lines the edit reaches, followed by each line below them that has a
// breakpoint, with the edit and the breakpoints counted in the window's lines. An edit only
// reaches text from its own first line on, so the breakpoints on the lines above it are not part
// of the question and stay as they are; when every breakpoint is above the edit there is nothing
// to ask. The lines between the edit and a breakpoint below it only say how far apart the two
// are, which the window keeps as line numbers rather than as text. The cost of a key is then the
// length of the edited lines and of the lines with breakpoints, whatever the size of the
// document and wherever in it the breakpoints are.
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
	var asked []debugBreakpoint
	// far is the lines below the edit's last line that have a breakpoint, in ascending order.
	var far []int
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
		asked = append(asked, point)
		if line > edit.EndLine {
			far = append(far, line)
		}
	}
	if len(asked) == 0 {
		return
	}
	slices.Sort(far)
	far = slices.Compact(far)

	windowStart := before.LineStart(first)
	reached, _ := before.Substring(windowStart, before.LineStart(edit.EndLine+1))
	editEnd := before.LineStart(edit.EndLine) - windowStart
	if editEnd > len(reached) {
		return
	}
	// reachedLines is how many lines of the window the edit can reach; the lines with
	// breakpoints follow them, one window line each.
	reachedLines := edit.EndLine - first + 1
	var window strings.Builder
	window.WriteString(reached)
	for _, line := range far {
		text, _ := before.Substring(before.LineStart(line), before.LineStart(line+1))
		window.WriteString(text)
	}
	source := window.String()
	// A carriage return on its own ends a line for Core but not for the document, so the
	// window's lines would not be the ones counted here. Such a file gets every line from the
	// edit down to the last breakpoint, where the two counts differ the same way they do in
	// the whole document.
	contiguous := hasLoneCarriageReturn(source) || hasLoneCarriageReturn(edit.Text)
	if contiguous && len(far) > 0 {
		source, _ = before.Substring(windowStart, before.LineStart(far[len(far)-1]+1))
	}
	for i := range asked {
		line := int(asked[i].line) - 1
		if at, found := slices.BinarySearch(far, line); found && !contiguous {
			line = first + reachedLines + at
		}
		asked[i].line = int64(line - first + 1)
	}

	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	moved, err := a.kernel.RelocateDebugBreakpoints(ctx, source, core.DebugTextEdit{
		// The window begins with the edit's first line, so the start column is the offset.
		StartUTF16Offset: int64(edit.StartColumn),
		EndUTF16Offset:   int64(utf16Length(reached[:editEnd]) + edit.EndColumn),
		Replacement:      edit.Text,
	}, sourceBreakpoints(asked))
	cancel()
	if err != nil {
		a.backgroundFailed("debug_relocate", err)
		return
	}
	// The edit turns the lines it reaches into this many, and moves every line below them by
	// the difference.
	shift := strings.Count(edit.Text, "\n") - (edit.EndLine - first)
	reachedAfter := reachedLines + shift
	next := above
	for _, point := range moved {
		line := int(point.Line)
		if !contiguous && line > reachedAfter {
			at := line - reachedAfter - 1
			if at >= len(far) {
				// Core answered with a line the window does not have.
				return
			}
			line = far[at] - first + shift + 1
		}
		next = append(next, debugBreakpoint{
			line:         int64(line + first),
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

// hasLoneCarriageReturn reports whether text has a carriage return that no line feed follows.
func hasLoneCarriageReturn(text string) bool {
	for {
		at := strings.IndexByte(text, '\r')
		if at < 0 {
			return false
		}
		if at+1 >= len(text) || text[at+1] != '\n' {
			return true
		}
		text = text[at+2:]
	}
}
