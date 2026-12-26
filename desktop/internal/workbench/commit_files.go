package workbench

import (
	"context"
	"path"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// The Commit page uses one virtual list for all its sections. The complete row order is
// computed once per status/list assignment. Folding changes only the visible row indices.
type commitFiles struct {
	data       *commitFileData
	dirty      bool
	gen        uint64
	cancel     context.CancelFunc
	closed     map[commitFolderKey]bool
	visible    []int
	first      *core.GitChange // first visible file the active scope can preview
	listFolded bool
	list       ui.ListState

	nestedSelection nestedCommitFile
	nestedRow       int // position in the current visible rows, valid for a nested selection
}

type commitFolderKey struct{ section, dir string }

type commitFileData struct {
	sections []commitFileSection
	rows     []commitFileRow
	grouped  bool
	compact  bool
}

// A section has one staging scope: a named ChangeList, a workspace repository, or the
// ordinary single-repository list. File indices always address this section's status.
type commitFileSection struct {
	key     string
	list    *core.ChangeList
	repo    *core.WorkspaceChangeGroup
	changes []core.GitChange
}

type commitRowKind int

const (
	commitWorkspaceHeader commitRowKind = iota
	commitSectionHeader
	commitReferenceNote
	commitFolder
	commitFileLeaf
)

type commitFileRow struct {
	kind                 commitRowKind
	section, file, depth int
	dir                  string
	// label is what a folder row shows: its name, or the names of a compact chain joined by
	// "/" (filetree_compact.go).
	label string
	// end is the first row after this header's descendants.
	end int
}

func (f *commitFiles) invalidate() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.gen++
	f.dirty = true
}

func (a *App) setCommitDirectoryView(grouped bool) {
	if a.settings.GitChangesFolderView == grouped {
		return
	}
	a.settings.GitChangesFolderView = grouped
	if p := a.project; p != nil {
		p.commit.files.invalidate()
	}
	a.saveSettings()
}

func (f *commitFiles) hasFolders() bool {
	if f.data == nil || !f.data.grouped {
		return false
	}
	for _, r := range f.data.rows {
		if r.kind == commitFolder {
			return true
		}
	}
	return false
}

func (f *commitFiles) expandAll(p *project) {
	if f.data == nil {
		return
	}
	clear(f.closed)
	p.nested.listFolded = false
	clear(p.nested.folded)
	f.visible = nil
}

func (f *commitFiles) collapseAll() {
	if f.data == nil || !f.data.grouped {
		return
	}
	if f.closed == nil {
		f.closed = make(map[commitFolderKey]bool)
	}
	for _, r := range f.data.rows {
		if r.kind == commitFolder {
			f.closed[f.data.folderKey(r)] = true
		}
	}
	f.visible = nil
}

// folderChanges collects every file change nested under the folder row at rowIndex.
func (d *commitFileData) folderChanges(rowIndex int) []core.GitChange {
	if rowIndex < 0 || rowIndex >= len(d.rows) {
		return nil
	}
	folder := d.rows[rowIndex]
	if folder.kind != commitFolder {
		return nil
	}
	section := d.sections[folder.section]
	var changes []core.GitChange
	for i := rowIndex + 1; i < folder.end && i < len(d.rows); i++ {
		if r := d.rows[i]; r.kind == commitFileLeaf {
			changes = append(changes, section.changes[r.file])
		}
	}
	return changes
}

func (p *project) commitFileSections() []commitFileSection {
	switch {
	case p.lists.inUse():
		sections := make([]commitFileSection, len(p.lists.state.Lists))
		byID := make(map[string]int, len(sections))
		for i, list := range p.lists.state.Lists {
			sections[i] = commitFileSection{key: "list/" + list.ID, list: &list}
			byID[list.ID] = i
		}
		for _, change := range p.git.status.Changes {
			if i, ok := byID[p.changeListOf(change)]; ok {
				sections[i].changes = append(sections[i].changes, change)
			}
		}
		return sections
	case p.workspaceMode():
		var sections []commitFileSection
		for _, group := range p.nested.groups.Groups {
			sections = append(sections, commitFileSection{key: "repo/" + group.ID, repo: &group, changes: p.changesOf(group.ID)})
		}
		return sections
	default:
		return []commitFileSection{{changes: p.git.status.Changes}}
	}
}

// sameLayout reports whether sections has the same section keys, repository reference
// notes, and file path sequence as d under the same grouping and compact-folder settings.
// When true, the row tree is unchanged and only the change snapshots need to be swapped.
func (d *commitFileData) sameLayout(sections []commitFileSection, grouped, compact bool) bool {
	if d.grouped != grouped || (grouped && d.compact != compact) || len(d.sections) != len(sections) {
		return false
	}
	for i, prev := range d.sections {
		next := sections[i]
		if prev.key != next.key || (prev.repo != nil) != (next.repo != nil) || len(prev.changes) != len(next.changes) {
			return false
		}
		if prev.repo != nil && (prev.repo.ParentReference == core.ParentReferenceUnchanged) != (next.repo.ParentReference == core.ParentReferenceUnchanged) {
			return false
		}
		for j := range prev.changes {
			if prev.changes[j].Path != next.changes[j].Path {
				return false
			}
		}
	}
	return true
}

// prepare asks Core for directory order off the UI thread only while the user wants the
// directory view. An existing ready snapshot stays visible while a new one builds, and
// refreshes whose file paths did not change update section snapshots in place.
func (a *App) prepareCommitFiles(p *project) {
	f := &p.commit.files
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.dirty = false
	f.gen++
	gen := f.gen
	sections := p.commitFileSections()
	grouped, compact := a.settings.GitChangesFolderView, a.compactFolders()
	if f.data != nil && f.data.sameLayout(sections, grouped, compact) {
		f.data.sections = sections
		f.visible, f.first = nil, nil
		return
	}
	data := &commitFileData{sections: sections, grouped: grouped, compact: compact}
	if !data.grouped {
		data.buildRows(nil)
		f.data, f.visible, f.first = data, nil, nil
		return
	}
	kernel := a.kernel
	f.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		groups := make([][]core.GitChangedFolder, len(data.sections))
		var err error
		for i, section := range data.sections {
			if len(section.changes) == 0 {
				continue
			}
			paths := make([]string, len(section.changes))
			for j, change := range section.changes {
				// A summarized untracked directory is itself an actionable Git row.
				paths[j] = strings.TrimSuffix(change.Path, "/")
			}
			if groups[i], err = kernel.GitChangedFolderTree(ctx, paths, compact); err != nil {
				break
			}
		}
		ready := *data
		if err != nil {
			ready.grouped, groups = false, nil
		}
		ready.buildRows(groups)
		return func(a *App) {
			if f.gen != gen {
				return
			}
			if err != nil {
				a.operationFailed("git_changed_file_groups", err)
				a.notifyError(a.text.Errors.Core(err.Error()))
			}
			f.data, f.visible, f.first, f.cancel = &ready, nil, nil, nil
			if ready.grouped {
				// Drop folds for folders which no longer exist in this status.
				closed := make(map[commitFolderKey]bool)
				for _, r := range ready.rows {
					if r.kind == commitFolder {
						key := ready.folderKey(r)
						if f.closed[key] {
							closed[key] = true
						}
					}
				}
				f.closed = closed
			}
		}
	})
}

func (d *commitFileData) folderKey(r commitFileRow) commitFolderKey {
	return commitFolderKey{d.sections[r.section].key, r.dir}
}

// commitDiffFiles snapshots the visible files of the clicked file's staging scope.
// A summarized directory opens its own listing and is not a diff navigation target.
func (p *project) commitDiffFiles(change core.GitChange) []core.GitChange {
	f := &p.commit.files
	if f.data == nil || !f.data.grouped {
		return nil
	}
	f.collect(p)
	list := p.changeListOf(change)
	var files []core.GitChange
	for _, i := range f.visible {
		r := f.data.rows[i]
		s := f.data.sections[r.section]
		if r.kind != commitFileLeaf || (s.list != nil && s.list.ID != list) ||
			(s.repo != nil && s.repo.Role != core.RepositoryWorkspace) {
			continue
		}
		file := s.changes[r.file]
		if !strings.HasSuffix(file.Path, "/") {
			files = append(files, file)
		}
	}
	return files
}

func (d *commitFileData) buildRows(groups [][]core.GitChangedFolder) {
	if len(d.sections) > 0 && d.sections[0].repo != nil {
		d.rows = append(d.rows, commitFileRow{kind: commitWorkspaceHeader})
	}
	for i, section := range d.sections {
		header := len(d.rows)
		d.rows = append(d.rows, commitFileRow{kind: commitSectionHeader, section: i})
		if section.repo != nil && section.repo.ParentReference == core.ParentReferenceUnchanged {
			d.rows = append(d.rows, commitFileRow{kind: commitReferenceNote, section: i})
		}
		if groups != nil {
			d.appendFolders(i, groups[i])
		} else {
			for file := range section.changes {
				d.rows = append(d.rows, commitFileRow{kind: commitFileLeaf, section: i, file: file})
			}
		}
		d.rows[header].end = len(d.rows)
	}
	if len(d.rows) > 0 && d.rows[0].kind == commitWorkspaceHeader {
		d.rows[0].end = len(d.rows)
	}
}

// appendFolders lays out the folder tree Core listed (git.changedFileGroups with nest): every
// folder above a changed file, intermediate ones too, so collapsing src hides src/app even if
// src has no directly changed files, in order with the depth and label of its row. A folder's
// own files follow the folders inside it, and the files at the top of the repository come last.
func (d *commitFileData) appendFolders(section int, folders []core.GitChangedFolder) {
	type open struct {
		row, depth int
		files      []int
	}
	var stack []open
	var top []int
	// closeTo ends the open folders at depth or deeper: their files follow their folders.
	closeTo := func(depth int) {
		for len(stack) > 0 && stack[len(stack)-1].depth >= depth {
			folder := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, file := range folder.files {
				d.rows = append(d.rows, commitFileRow{kind: commitFileLeaf, section: section, file: file, depth: folder.depth + 1})
			}
			d.rows[folder.row].end = len(d.rows)
		}
	}
	for _, folder := range folders {
		if folder.Path == "" {
			top = folder.Files
			continue
		}
		closeTo(folder.Depth)
		label := folder.Label
		if label == "" {
			label = path.Base(folder.Path)
		}
		stack = append(stack, open{row: len(d.rows), depth: folder.Depth, files: folder.Files})
		d.rows = append(d.rows, commitFileRow{kind: commitFolder, section: section, dir: folder.Path, depth: folder.Depth, label: label})
	}
	closeTo(0)
	for _, file := range top {
		d.rows = append(d.rows, commitFileRow{kind: commitFileLeaf, section: section, file: file})
	}
}

func (f *commitFiles) collect(p *project) {
	if f.data == nil {
		return
	}
	n := &p.nested
	if f.visible != nil && f.listFolded == n.listFolded {
		return
	}
	f.visible = f.visible[:0]
	f.first = nil
	f.listFolded = n.listFolded
	f.nestedRow = -1
	for i := 0; i < len(f.data.rows); {
		r := f.data.rows[i]
		f.visible = append(f.visible, i)
		section := f.data.sections[r.section]
		if f.nestedSelection.repoID != "" && r.kind == commitFileLeaf && section.repo != nil &&
			section.repo.ID == f.nestedSelection.repoID && section.changes[r.file].Path == f.nestedSelection.path {
			f.nestedRow = len(f.visible) - 1
		}
		if f.first == nil && r.kind == commitFileLeaf &&
			(section.repo == nil || section.repo.Role == core.RepositoryWorkspace) &&
			(section.list == nil || section.list.ID == p.lists.activeID()) {
			f.first = &section.changes[r.file]
		}
		switch {
		case r.kind == commitWorkspaceHeader && n.listFolded,
			r.kind == commitSectionHeader && section.repo != nil && n.folded[section.repo.ID],
			r.kind == commitFolder && f.closed[f.data.folderKey(r)]:
			i = r.end
		default:
			i++
		}
	}
	if f.nestedSelection.repoID != "" && f.nestedRow < 0 {
		f.list.Select(-1)
		f.nestedSelection = nestedCommitFile{}
	}
	// Input can still address the last painted list after a status refresh or fold.
	visible := f.visible
	f.list.Key = func(i int) int { return visible[i] }
}
