package workbench

import (
	"bytes"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// localHistorySelection is a 1-based inclusive line range in the current document.
type localHistorySelection struct {
	start int
	end   int
}

func (s localHistorySelection) active() bool {
	return s.start > 0 && s.end >= s.start
}

// selectionRestorePlan describes the scoped current-document replacement produced by filtering
// a snapshot comparison to the selected lines.
type selectionRestorePlan struct {
	valid                bool
	startLine            int
	endLine              int
	restoreLines         []string
	expectedCurrentLines []string
}

type selectionDiffResult struct {
	file    core.GitDiffFile
	restore selectionRestorePlan
}

// selectedEditorLineRange returns the 1-based inclusive line range of d's active selection,
// excluding a trailing line when the selection ends at column 0 of a subsequent line.
func selectedEditorLineRange(d *document) (localHistorySelection, bool) {
	if d == nil || d.view == nil {
		return localHistorySelection{}, false
	}
	startLine, _, endLine, endColumn, selected := d.view.SelectionUTF16()
	if !selected {
		return localHistorySelection{}, false
	}
	if endColumn == 0 && endLine > startLine {
		endLine--
	}
	return localHistorySelection{start: startLine + 1, end: endLine + 1}, true
}

// filterLocalHistoryDiffForSelection restricts compared (produced by Core diff.compareTexts)
// to the 1-based inclusive line range sel in the current text, preserving original line numbers
// and word-level row highlights while deriving a scoped line replacement plan.
func filterLocalHistoryDiffForSelection(compared core.GitDiffFile, sel localHistorySelection) selectionDiffResult {
	empty := selectionDiffResult{
		file: core.GitDiffFile{
			Path:   compared.Path,
			Status: compared.Status,
			Lines:  []core.GitDiffLine{},
			Rows:   []core.GitDiffRow{},
		},
	}
	if !sel.active() {
		return empty
	}

	totalNew := 0
	for _, line := range compared.Lines {
		if line.NewLine != nil && *line.NewLine > totalNew {
			totalNew = *line.NewLine
		}
	}
	if totalNew == 0 || sel.start > totalNew {
		return empty
	}

	effStart := sel.start
	effEnd := min(sel.end, totalNew)

	var (
		keptLines            []core.GitDiffLine
		keptOld              = make(map[int]bool)
		keptNew              = make(map[int]bool)
		additions            int
		deletions            int
		currentStart         int
		currentEnd           int
		restoreLines         []string
		expectedCurrentLines []string
	)

	appendKept := func(line core.GitDiffLine) {
		keptLines = append(keptLines, line)
		if line.OldLine != nil {
			keptOld[*line.OldLine] = true
		}
		if line.NewLine != nil {
			keptNew[*line.NewLine] = true
			if currentStart == 0 || *line.NewLine < currentStart {
				currentStart = *line.NewLine
			}
			if *line.NewLine > currentEnd {
				currentEnd = *line.NewLine
			}
		}
		switch line.LineType {
		case "context":
			restoreLines = append(restoreLines, line.Content)
			expectedCurrentLines = append(expectedCurrentLines, line.Content)
		case "removed":
			deletions++
			restoreLines = append(restoreLines, line.Content)
		case "added":
			additions++
			expectedCurrentLines = append(expectedCurrentLines, line.Content)
		}
	}

	prevNew := 0
	for i := 0; i < len(compared.Lines); {
		line := compared.Lines[i]
		switch line.LineType {
		case "context":
			if line.NewLine != nil {
				if *line.NewLine >= effStart && *line.NewLine <= effEnd {
					appendKept(line)
				}
				prevNew = *line.NewLine
			}
			i++
		case "added", "removed":
			j := i + 1
			for j < len(compared.Lines) && (compared.Lines[j].LineType == "added" || compared.Lines[j].LineType == "removed") {
				j++
			}
			hasRemoved := false
			hasAdded := false
			minNew, maxNew := 0, 0
			for k := i; k < j; k++ {
				if compared.Lines[k].LineType == "removed" {
					hasRemoved = true
				}
				if compared.Lines[k].NewLine != nil {
					hasAdded = true
					n := *compared.Lines[k].NewLine
					if minNew == 0 || n < minNew {
						minNew = n
					}
					if n > maxNew {
						maxNew = n
					}
				}
			}
			switch {
			case hasAdded && !hasRemoved:
				// Pure addition lines can be filtered line-by-line to [effStart, effEnd].
				if maxNew >= effStart && minNew <= effEnd {
					for k := i; k < j; k++ {
						if compared.Lines[k].NewLine != nil && *compared.Lines[k].NewLine >= effStart && *compared.Lines[k].NewLine <= effEnd {
							appendKept(compared.Lines[k])
						}
					}
				}
				prevNew = maxNew
			case hasAdded:
				// Replacement hunks must stay atomic when any new line falls inside [effStart, effEnd].
				if maxNew >= effStart && minNew <= effEnd {
					for k := i; k < j; k++ {
						appendKept(compared.Lines[k])
					}
				}
				prevNew = maxNew
			default:
				// Pure deletion: include when strictly enclosed by kept boundaries (or file edges when selected).
				nextNew := totalNew + 1
				for k := j; k < len(compared.Lines); k++ {
					if compared.Lines[k].NewLine != nil {
						nextNew = *compared.Lines[k].NewLine
						break
					}
				}
				lowerOK := prevNew >= effStart || (effStart == 1 && prevNew == 0)
				upperOK := nextNew <= effEnd || (effEnd == totalNew && nextNew == totalNew+1)
				if lowerOK && upperOK {
					for k := i; k < j; k++ {
						appendKept(compared.Lines[k])
					}
				}
			}
			i = j
		default:
			i++
		}
	}

	var keptRows []core.GitDiffRow
	for _, row := range compared.Rows {
		inOld := row.OldLine != nil && keptOld[*row.OldLine]
		inNew := row.NewLine != nil && keptNew[*row.NewLine]
		if inOld || inNew {
			keptRows = append(keptRows, row)
		}
	}

	if keptLines == nil {
		keptLines = []core.GitDiffLine{}
	}
	if keptRows == nil {
		keptRows = []core.GitDiffRow{}
	}

	valid := currentStart > 0 && currentEnd >= currentStart &&
		currentEnd-currentStart+1 == len(expectedCurrentLines)

	return selectionDiffResult{
		file: core.GitDiffFile{
			Path:      compared.Path,
			Status:    compared.Status,
			Additions: additions,
			Deletions: deletions,
			Lines:     keptLines,
			Rows:      keptRows,
		},
		restore: selectionRestorePlan{
			valid:                valid,
			startLine:            currentStart,
			endLine:              currentEnd,
			restoreLines:         restoreLines,
			expectedCurrentLines: expectedCurrentLines,
		},
	}
}

type textLineSpan struct {
	contentStart int
	contentEnd   int
	hasNewline   bool
	afterNewline int
}

// splitLineSpans indexes text into 1-based line byte spans matching Core diff.compareTexts
// line numbering (a trailing line terminator closes the final line without adding an empty one).
func splitLineSpans(text []byte) ([]textLineSpan, string) {
	eol := "\n"
	if bytes.Contains(text, []byte("\r\n")) {
		eol = "\r\n"
	}
	var spans []textLineSpan
	for pos := 0; pos < len(text); {
		rel := bytes.IndexByte(text[pos:], '\n')
		if rel < 0 {
			contentEnd := len(text)
			if contentEnd > pos && text[contentEnd-1] == '\r' {
				contentEnd--
			}
			spans = append(spans, textLineSpan{
				contentStart: pos,
				contentEnd:   contentEnd,
				hasNewline:   false,
				afterNewline: len(text),
			})
			break
		}
		nl := pos + rel
		contentEnd := nl
		if contentEnd > pos && text[contentEnd-1] == '\r' {
			contentEnd--
		}
		spans = append(spans, textLineSpan{
			contentStart: pos,
			contentEnd:   contentEnd,
			hasNewline:   true,
			afterNewline: nl + 1,
		})
		pos = nl + 1
	}
	return spans, eol
}

// selectionLineReplaceEdit computes the single undoable edit that restores plan over currentBytes,
// returning false if the target lines in currentBytes no longer match plan.expectedCurrentLines.
func selectionLineReplaceEdit(currentBytes []byte, plan selectionRestorePlan) (editorview.TextEdit, bool) {
	if !plan.valid || plan.startLine < 1 || plan.endLine < plan.startLine {
		return editorview.TextEdit{}, false
	}
	spans, eol := splitLineSpans(currentBytes)
	if plan.endLine > len(spans) || plan.endLine-plan.startLine+1 != len(plan.expectedCurrentLines) {
		return editorview.TextEdit{}, false
	}
	for i, want := range plan.expectedCurrentLines {
		sp := spans[plan.startLine-1+i]
		got := strings.TrimSuffix(string(currentBytes[sp.contentStart:sp.contentEnd]), "\r")
		if got != want {
			return editorview.TextEdit{}, false
		}
	}

	first := spans[plan.startLine-1]
	last := spans[plan.endLine-1]
	if len(plan.restoreLines) > 0 {
		return editorview.TextEdit{
			Range: editorview.Range{Start: first.contentStart, End: last.contentEnd},
			Text:  strings.Join(plan.restoreLines, eol),
		}, true
	}

	// Pure deletion of newly added lines: remove line terminators cleanly so no blank line remains.
	switch {
	case last.hasNewline:
		return editorview.TextEdit{
			Range: editorview.Range{Start: first.contentStart, End: last.afterNewline},
			Text:  "",
		}, true
	case plan.startLine > 1:
		prev := spans[plan.startLine-2]
		return editorview.TextEdit{
			Range: editorview.Range{Start: prev.contentEnd, End: last.contentEnd},
			Text:  "",
		}, true
	default:
		return editorview.TextEdit{
			Range: editorview.Range{Start: 0, End: last.contentEnd},
			Text:  "",
		}, true
	}
}

// openLocalHistorySelection opens the Local History window for path filtered to the active
// 1-based inclusive line range sel.
func (a *App) openLocalHistorySelection(p *project, path string, sel localHistorySelection) {
	if !sel.active() {
		return
	}
	a.openLocalHistorySelectionAt(p, path, "", sel)
}

func (a *App) openLocalHistorySelectionAt(p *project, path, want string, sel localHistorySelection) {
	if !sel.active() {
		return
	}
	a.openLocalHistoryWithSelection(p, path, want, sel)
}

// restoreLocalHistorySelection applies only the filtered snapshot lines back onto the open
// editor's corresponding line range, rejecting stale documents and refreshing the comparison.
func (a *App) restoreLocalHistorySelection(p *project) {
	h := &p.history
	if h.directory || !h.selection.active() || h.busy || !h.ready || !h.selectionRestore.valid {
		return
	}
	if h.selected < 0 || h.selected >= len(h.entries) || h.textID != h.entries[h.selected].ID {
		return
	}
	path := h.path
	if d := p.docs.byPath(path); d != nil && d.view.IsComposing() {
		return
	}
	plan := h.selectionRestore
	entry := h.entries[h.selected]
	gen := h.gen
	a.performed("localHistory.restoreSelection", surfaceButton)
	apply := func(d *document) {
		if d == nil || d.view.IsComposing() {
			return
		}
		data, _ := d.view.Text()
		edit, ok := selectionLineReplaceEdit(data, plan)
		if !ok {
			a.operationRejected("local_history_restore_selection", "stale_selection")
			if h.open && h.gen == gen && h.path == path && h.selection.active() {
				h.text, h.textID, h.ready = "", "", false
				h.selectionRestore = selectionRestorePlan{}
				a.selectLocalHistory(p, h.selected)
				h.failure = a.text.History.SelectionChanged
			}
			return
		}
		if slices.Equal(plan.restoreLines, plan.expectedCurrentLines) {
			a.closeLocalHistory(p)
			return
		}
		before := append([]byte(nil), data...)
		if err := d.view.ApplyEdits([]editorview.TextEdit{edit}); err != nil {
			a.operationFailed("local_history_restore", documentLogError(err))
			a.notifyError(a.text.History.Failed(a.documentReason(err)))
			return
		}
		a.recordLocalHistory(p, path, "restore", historyTexts{before: before}, historyByUser)
		a.closeLocalHistory(p)
	}
	if d := p.docs.byPath(path); d != nil {
		apply(d)
		return
	}
	if p.docs.openWaiters == nil {
		p.docs.openWaiters = make(map[string][]func(*document, error))
	}
	p.docs.openWaiters[path] = append(p.docs.openWaiters[path], func(d *document, err error) {
		if err == nil && a.project == p && h.open && h.gen == gen && h.textID == entry.ID {
			apply(d)
		}
	})
	a.openFile(p, path)
}
