package agentchat

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// agentSidebarDiffState lays out the files the session changed as one virtual list, for the
// section the tool window shows under the chat once the agent's work has come to rest. A tool's
// diff may carry only the snippet it replaced (an Edit), so the edits of one file cannot be
// folded into a net change of the file: each completed edit is listed under its file, in the
// order the agent made them, with the lines Core compared for it.
type agentSidebarDiffState struct {
	list ui.ListState
	// transcript, revision, entries and session are what the files were last gathered from;
	// stale asks for them to be gathered again, as after a turn the section was hidden for.
	transcript *agents.Transcript
	revision   uint64
	entries    int
	session    int
	stale      bool
	files      []agentSidebarDiffFile
	// rows counts the list's rows; dirty asks for them to be laid out again, as after a file is
	// opened or a comparison has come back.
	rows  int
	dirty bool
}

// agentSidebarDiffFile is one changed file: its header row, then, while open, its edits.
type agentSidebarDiffFile struct {
	path, shown string
	edits       []agentSidebarDiffEdit
	open        bool
	first       int // the header's row
}

// agentSidebarDiffEdit is one completed tool change to the file. With more than one edit each
// has a header row at first, numbering it; its lines start at body.
type agentSidebarDiffEdit struct {
	entry       int // index in the transcript's entries
	first, body int
	diff        *agentEntryDiff
	hunks       []agentSidebarHunk
}

// A hunk points into the existing Core result, so expanding a file does not copy its lines.
// row counts the hunk headers as well as the code rows before it, relative to the edit's body.
type agentSidebarHunk struct {
	start, end, row int
	label           string
}

// agentSidebarDiffSettled reports whether the agent's work has come to rest: no turn in
// progress or about to start, nothing waiting on the user, no input on its way and no part of
// the transcript still to be read. Only then does the tool window list the changes, so nothing
// under the chat moves while the agent works.
func agentSidebarDiffSettled(conversation *Conversation) bool {
	t := conversation.transcript
	if conversation.rest != nil {
		// The CLI comes and goes without the agent working (agents_rest.go).
		return !conversation.continuing
	}
	if t.More {
		return false
	}
	if !t.Live() {
		return !conversation.continuing && !conversation.busy
	}
	if t.ActiveTurn != 0 || conversation.busy || conversation.continuing || conversation.stopping ||
		!t.ReadyForPrompt() || len(t.Pending) > 0 {
		return false
	}
	if in := t.Interaction; in != nil && (in.ActiveTurn != 0 || in.Stopping || len(in.Questions) > 0 ||
		in.Steering != nil || len(in.Answering) > 0 || (len(in.Queue) > 0 && !in.Paused)) {
		return false
	}
	return true
}

// agentTranscriptHasEdits reports whether a completed tool call recorded a file change.
func agentTranscriptHasEdits(entries []agents.Entry) bool {
	for _, entry := range entries {
		if agentSidebarDiffEdited(entry) {
			return true
		}
	}
	return false
}

// agentSidebarDiffEdited reports whether the entry is a completed tool call that changed a file.
func agentSidebarDiffEdited(entry agents.Entry) bool {
	return entry.Kind == agents.EntryTool && entry.Status == "completed" && entry.Diff != nil && entry.Diff.Path != ""
}

// updateFiles gathers the changed files: those Core lists for the session, in its order, then
// any other file a recorded edit changed. A file keeps whether it is open.
func (s *agentSidebarDiffState) updateFiles(p *Project, conversation *Conversation) {
	t := conversation.transcript
	if !s.stale && s.transcript == t && s.revision == t.Revision && s.entries == len(t.Entries) && s.session == len(t.Files.Session) {
		return
	}
	open := make(map[string]bool, len(s.files))
	for _, file := range s.files {
		if file.open {
			open[file.path] = true
		}
	}
	clear(s.files)
	s.files = s.files[:0]
	at := make(map[string]int, len(t.Files.Session))
	dir := agentFileDir(p, conversation)
	add := func(path string) int {
		if i, ok := at[path]; ok {
			return i
		}
		at[path] = len(s.files)
		s.files = append(s.files, agentSidebarDiffFile{path: path, shown: agentDiffPath(p, path), open: open[path]})
		return len(s.files) - 1
	}
	for _, path := range t.Files.Session {
		add(filepath.Clean(agentFilePath(dir, path)))
	}
	for i, entry := range t.Entries {
		if !agentSidebarDiffEdited(entry) {
			continue
		}
		file := &s.files[add(filepath.Clean(agentFilePath(dir, entry.Diff.Path)))]
		file.edits = append(file.edits, agentSidebarDiffEdit{entry: i})
	}
	for i := range s.files {
		if len(s.files[i].edits) == 0 {
			s.files[i].open = false
		}
	}
	s.transcript, s.revision, s.entries, s.session, s.stale = t, t.Revision, len(t.Entries), len(t.Files.Session), false
	s.dirty = true
}

// layoutRows numbers the rows: each file's header, then for an open file each edit's header
// when it has several, and its hunks, or one row saying the comparison is loading or has no
// lines. It has Core compare the edits of the open files, whose rows depend on the result.
func (a *Chat) layoutAgentSidebarDiff(p *Project, conversation *Conversation, s *agentSidebarDiffState) {
	if !s.dirty {
		return
	}
	s.dirty = false
	s.rows = 0
	for i := range s.files {
		file := &s.files[i]
		file.first = s.rows
		s.rows++
		if !file.open {
			continue
		}
		for j := range file.edits {
			edit := &file.edits[j]
			edit.diff = a.ensureAgentEntryDiff(p, conversation, conversation.transcript.Entries[edit.entry])
			edit.hunks = nil
			if d := edit.diff; d != nil && d.ready {
				edit.hunks = d.sidebarHunks
			}
			edit.first = s.rows
			if len(file.edits) > 1 {
				s.rows++
			}
			edit.body = s.rows
			if n := len(edit.hunks); n > 0 {
				last := edit.hunks[n-1]
				s.rows += last.row + 1 + last.end - last.start
			} else {
				s.rows++ // loading, unavailable or no text changes
			}
		}
	}
}

// Core supplies the changed lines and the line numbers. Limit only the displayed context,
// as in the tool-card preview, and separate disjoint visible ranges into hunks.
func agentSidebarHunks(lines []core.GitDiffLine) (hunks []agentSidebarHunk) {
	for i, line := range lines {
		if line.LineType != "added" && line.LineType != "removed" {
			continue
		}
		start, end := max(0, i-agentDiffContextLines), min(len(lines), i+agentDiffContextLines+1)
		n := len(hunks)
		row := 0
		if n > 0 {
			prev := &hunks[n-1]
			if start <= prev.end {
				prev.end = end
				continue
			}
			row = prev.row + 1 + prev.end - prev.start
		}
		hunks = append(hunks, agentSidebarHunk{start: start, end: end, row: row})
	}
	var at, oldAt, newAt int
	for i := range hunks {
		h := &hunks[i]
		for ; at < h.start; at++ {
			if line := lines[at]; line.OldLine != nil {
				oldAt = *line.OldLine
			}
			if line := lines[at]; line.NewLine != nil {
				newAt = *line.NewLine
			}
		}
		oldStart, newStart := oldAt, newAt
		var oldCount, newCount int
		for ; at < h.end; at++ {
			if line := lines[at]; line.OldLine != nil {
				if oldCount == 0 {
					oldStart = *line.OldLine
				}
				oldAt = *line.OldLine
				oldCount++
			}
			if line := lines[at]; line.NewLine != nil {
				if newCount == 0 {
					newStart = *line.NewLine
				}
				newAt = *line.NewLine
				newCount++
			}
		}
		h.label = fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, oldCount, newStart, newCount)
	}
	return hunks
}

// rowAt finds what row shows: a file's header (edit nil), an edit's header (body below zero),
// or the body row of an edit, counted from its first line.
func (s *agentSidebarDiffState) rowAt(row int) (file *agentSidebarDiffFile, edit *agentSidebarDiffEdit, body int) {
	file = &s.files[sort.Search(len(s.files), func(i int) bool { return s.files[i].first > row })-1]
	if row == file.first {
		return file, nil, 0
	}
	edit = &file.edits[sort.Search(len(file.edits), func(i int) bool { return file.edits[i].first > row })-1]
	return file, edit, row - edit.body
}

// agentSidebarDiffTotals sums the lines the file's edits add and delete, only when Core has
// compared every one of them, so a header never shows the count of some edits as the file's.
func agentSidebarDiffTotals(file *agentSidebarDiffFile) (added, deleted int, ok bool) {
	for _, edit := range file.edits {
		if edit.diff == nil || !edit.diff.ready {
			return 0, 0, false
		}
		added += edit.diff.file.Additions
		deleted += edit.diff.file.Deletions
	}
	return added, deleted, len(file.edits) > 0
}
