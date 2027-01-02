package workbench

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

const openFilesPreviewMaxRunes = 240

type openFileSearchTarget struct {
	docID    int
	fullPath string // empty for scratch documents with no disk path
	name     string
	folder   string // empty for scratch documents and project-root files
	scratch  bool
}

type openFileSearchSnapshot struct {
	key    string
	rope   rope.Rope
	target openFileSearchTarget
}

func searchableOpenDocument(doc *document) bool {
	return doc != nil && doc.view != nil && !doc.virtual && !doc.tabless && !doc.large && doc.path != ""
}

func hasSearchableOpenFiles(p *project) bool {
	if p == nil {
		return false
	}
	for _, doc := range p.docs.list {
		if searchableOpenDocument(doc) {
			return true
		}
	}
	return false
}

// captureOpenFileSearchSnapshots captures immutable rope roots on the window thread
// so open-file text is materialized and searched off the UI thread.
func captureOpenFileSearchSnapshots(p *project) []openFileSearchSnapshot {
	if p == nil {
		return nil
	}
	var snapshots []openFileSearchSnapshot
	seen := make(map[string]bool)
	for _, doc := range p.docs.list {
		if !searchableOpenDocument(doc) {
			continue
		}
		var key string
		var target openFileSearchTarget
		if doc.scratch {
			key = doc.path
			target = openFileSearchTarget{
				docID:   doc.id,
				name:    doc.name,
				scratch: true,
			}
		} else if rel, inside := projectRelative(p.root, doc.path); inside {
			key = rel
			native := filepath.FromSlash(rel)
			folder := filepath.ToSlash(filepath.Dir(native))
			if folder == "." {
				folder = ""
			}
			target = openFileSearchTarget{
				docID:    doc.id,
				fullPath: doc.path,
				name:     filepath.Base(native),
				folder:   folder,
			}
		} else {
			key = filepath.ToSlash(doc.path)
			target = openFileSearchTarget{
				docID:    doc.id,
				fullPath: doc.path,
				name:     filepath.Base(doc.path),
				folder:   filepath.ToSlash(filepath.Dir(doc.path)),
			}
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		snapshots = append(snapshots, openFileSearchSnapshot{
			key:    key,
			rope:   doc.view.TextSnapshot(),
			target: target,
		})
	}
	return snapshots
}

// openFilesBatchPreview trims leading ASCII indentation and bounds long lines around
// the first match so utf16Spans never allocates over arbitrarily wide single lines.
func openFilesBatchPreview(lineText string, ranges []core.SearchNameRange) (string, []core.SearchNameRange) {
	trim := 0
	for trim < len(lineText) && (lineText[trim] == ' ' || lineText[trim] == '\t') {
		trim++
	}
	trimmed := lineText[trim:]
	shifted := make([]core.SearchNameRange, 0, len(ranges))
	for _, r := range ranges {
		start := r.Start - trim
		end := start + r.Length
		if end <= 0 {
			continue
		}
		if start < 0 {
			end += start
			start = 0
		}
		if end > start {
			shifted = append(shifted, core.SearchNameRange{Start: start, Length: end - start})
		}
	}

	runes := []rune(trimmed)
	if len(runes) <= openFilesPreviewMaxRunes {
		return trimmed, shifted
	}

	utf16Prefix := make([]int, len(runes)+1)
	for i, r := range runes {
		units := 1
		if r >= 0x10000 {
			units = 2
		}
		utf16Prefix[i+1] = utf16Prefix[i] + units
	}

	winStart := 0
	if len(shifted) > 0 {
		firstStart := shifted[0].Start
		matchRune := 0
		for matchRune < len(runes) && utf16Prefix[matchRune+1] <= firstStart {
			matchRune++
		}
		const leadingContext = 48
		if matchRune > leadingContext {
			winStart = matchRune - leadingContext
		}
	}
	winEnd := winStart + openFilesPreviewMaxRunes
	if winEnd > len(runes) {
		winEnd = len(runes)
		winStart = max(0, winEnd-openFilesPreviewMaxRunes)
	}

	var b strings.Builder
	prefixOffset := 0
	if winStart > 0 {
		b.WriteString("…")
		prefixOffset = 1
	}
	b.WriteString(string(runes[winStart:winEnd]))
	if winEnd < len(runes) {
		b.WriteString("…")
	}
	winStartU16 := utf16Prefix[winStart]
	winEndU16 := utf16Prefix[winEnd]
	projected := make([]core.SearchNameRange, 0, len(shifted))
	for _, r := range shifted {
		start := r.Start
		end := r.Start + r.Length
		if end <= winStartU16 || start >= winEndU16 {
			continue
		}
		clippedStart := max(start, winStartU16) - winStartU16 + prefixOffset
		clippedEnd := min(end, winEndU16) - winStartU16 + prefixOffset
		if clippedEnd > clippedStart {
			projected = append(projected, core.SearchNameRange{Start: clippedStart, Length: clippedEnd - clippedStart})
		}
	}
	return b.String(), projected
}

// searchOpenFileSnapshots runs Core's pure-payload workspace.searchTextBatch across
// bounded batches of materialized open-document snapshots.
func searchOpenFileSnapshots(ctx context.Context, kernel Kernel, query searchQuery, maxFileBytes uint64, snapshots []openFileSearchSnapshot) ([]core.WorkspaceSearchMatch, *core.WorkspaceSearchCounts, error) {
	limitBytes := uint64(core.SearchTextBatchMaxFileBytes)
	if maxFileBytes > 0 && maxFileBytes < limitBytes {
		limitBytes = maxFileBytes
	}

	var batch []core.SearchTextSnapshot
	batchBytes := 0
	var matches []core.WorkspaceSearchMatch
	fileOccurrences := make(map[string]int)
	totalOccurrences := 0
	truncated := false

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		files, err := kernel.SearchTextBatch(ctx, core.SearchTextBatchRequest{
			Query:             query.text,
			CaseSensitive:     query.matchCase,
			WholeWords:        query.wholeWords,
			RegularExpression: query.regex,
			Files:             batch,
		})
		batch = batch[:0]
		batchBytes = 0
		if err != nil {
			return err
		}
		for _, file := range files {
			for _, hit := range file.Matches {
				if len(matches) >= searchMaxResults {
					truncated = true
					return nil
				}
				line := hit.Line
				preview, previewRanges := openFilesBatchPreview(hit.LineText, hit.Ranges)
				contentRanges := make([]core.SearchNameRange, len(hit.Ranges))
				copy(contentRanges, hit.Ranges)
				matches = append(matches, core.WorkspaceSearchMatch{
					Kind:               "content",
					Path:               file.Path,
					Line:               &line,
					Preview:            preview,
					PreviewRanges:      previewRanges,
					ContentMatchRanges: contentRanges,
				})
				count := max(len(hit.Ranges), 1)
				fileOccurrences[file.Path] += count
				totalOccurrences += count
			}
		}
		return nil
	}

	for _, snap := range snapshots {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if uint64(snap.rope.Len()) > limitBytes {
			continue
		}
		text := snap.rope.String()
		if len(batch) >= core.SearchTextBatchMaxFiles || (len(batch) > 0 && batchBytes+len(text) > core.SearchTextBatchMaxTotalBytes) {
			if err := flush(); err != nil {
				return nil, nil, err
			}
			if truncated {
				break
			}
		}
		batch = append(batch, core.SearchTextSnapshot{Path: snap.key, Text: text})
		batchBytes += len(text)
	}
	if !truncated {
		if err := flush(); err != nil {
			return nil, nil, err
		}
	}

	var counts *core.WorkspaceSearchCounts
	if !truncated {
		counts = &core.WorkspaceSearchCounts{
			Files:           len(fileOccurrences),
			Lines:           len(matches),
			Occurrences:     totalOccurrences,
			FileOccurrences: fileOccurrences,
		}
	}
	return matches, counts, nil
}

func (a *App) runOpenFilesSearch(p *project, query searchQuery, generation uint64) {
	s := &p.search
	snapshots := captureOpenFileSearchSnapshots(p)
	targets := make(map[string]openFileSearchTarget, len(snapshots))
	for _, snap := range snapshots {
		targets[snap.key] = snap.target
	}
	if len(snapshots) == 0 {
		s.openTargets = nil
		s.cursor = nil
		s.counts = &core.WorkspaceSearchCounts{FileOccurrences: map[string]int{}}
		s.presentation = core.SearchPresentation{}
		s.presentationGeneration++
		s.loading = false
		s.running = false
		s.cancel = nil
		s.matches = nil
		s.pendingMatches = nil
		return
	}

	ctx, cancel := context.WithCancel(p.ctx)
	s.cancel, s.running = cancel, true
	finished := make(chan struct{})
	s.done = finished
	delay := a.searchView.delay
	if delay < 0 {
		delay = s.openPace.Wait(searchDebounce)
	}
	kernel := a.kernel
	maxFileBytes := a.searchPreferences.MaxFileBytes
	excludeGen := s.excludeGen
	collapsed := make([]string, 0, len(s.collapsed))
	for path, value := range s.collapsed {
		if value {
			collapsed = append(collapsed, path)
		}
	}

	a.background(p, 0, func(context.Context) func(*App) {
		defer close(finished)
		defer cancel()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				return func(a *App) {
					a.finishOpenFilesSearch(p, generation, nil, nil, nil, core.SearchPresentation{}, ctx.Err())
				}
			}
		}
		operation, done := context.WithTimeout(ctx, searchTimeout)
		defer done()
		began := time.Now()
		matches, counts, err := searchOpenFileSnapshots(operation, kernel, query, maxFileBytes, snapshots)
		took := time.Since(began)
		var presentation core.SearchPresentation
		if err == nil {
			identities := make([]string, len(matches))
			for i := range matches {
				identities[i] = matches[i].Path
			}
			presentation, err = core.NewClient().SearchPresentation(operation, identities, collapsed)
		}
		return func(a *App) {
			s.openPace.Took(took, err == nil)
			if generation == s.generation && excludeGen != s.excludeGen {
				s.running, s.cancel = false, nil
				s.loading = false
				return
			}
			a.finishOpenFilesSearch(p, generation, targets, matches, counts, presentation, err)
		}
	})
}

func (a *App) finishOpenFilesSearch(p *project, generation uint64, targets map[string]openFileSearchTarget, matches []core.WorkspaceSearchMatch, counts *core.WorkspaceSearchCounts, presentation core.SearchPresentation, err error) {
	s := &p.search
	s.running, s.cancel = false, nil
	if generation != s.generation {
		if err != nil && !errors.Is(err, context.Canceled) {
			a.backgroundFailed("workspace_search_open_files", p.logError(err))
		}
		if (s.want.openFiles || s.watchReady) && strings.TrimSpace(s.want.text) != "" {
			a.runProjectSearch(p)
		}
		return
	}
	s.loading = false
	if err != nil {
		// log-exempt: 用户取消：当前打开文件搜索被取消或被新查询替代
		if errors.Is(err, context.Canceled) {
			return
		}
		s.failed = true
		a.operationFailed("workspace_search_open_files", p.logError(err))
		return
	}
	s.openTargets = maps.Clone(targets)
	s.cursor = nil
	s.counts = counts
	s.presentation = presentation
	s.presentationGeneration++
	s.matches = matches
	s.pendingMatches = nil
}

func (a *App) refreshOpenFilesSearchIfActive(p *project) {
	if a.project != p || p == nil || !p.search.want.openFiles || strings.TrimSpace(p.search.want.text) == "" {
		return
	}
	query := p.search.want
	p.search.want = searchQuery{}
	a.updateProjectSearch(p, query)
}

func openFileGroupTitle(p *project, path string) (name, folder string, scratch bool, ok bool) {
	if p == nil {
		return "", "", false, false
	}
	target, found := p.search.openTargets[path]
	if !found {
		return "", "", false, false
	}
	return target.name, target.folder, target.scratch, true
}
