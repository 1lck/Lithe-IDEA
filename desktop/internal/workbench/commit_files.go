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
	cancel     context.CancelFunc
	closed     map[commitFolderKey]bool
	visible    []int
	first      *core.GitChange // first visible file the active scope can preview
	listFolded bool
	list       ui.ListState
}

type commitFolderKey struct{ section, dir string }

type commitFileData struct {
	sections []commitFileSection
	rows     []commitFileRow
	grouped  bool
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
	// end is the first row after this header's descendants.
	end int
}

func (f *commitFiles) invalidate() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.data, f.visible, f.first = nil, nil, nil
}

func (a *App) setCommitDirectoryView(grouped bool) {
	for _, tab := range a.openTabs() {
		tab.settings.GitChangesFolderView = grouped
		if p := tab.project; p != nil {
			p.commit.files.invalidate()
		}
	}
	a.saveSettings()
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

// prepare asks Core for directory order off the UI thread only while the user wants the
// directory view. A refresh invalidates the snapshot before older indices can be used.
func (a *App) prepareCommitFiles(p *project) {
	f := &p.commit.files
	data := &commitFileData{sections: p.commitFileSections(), grouped: a.settings.GitChangesFolderView}
	f.data = data
	if !data.grouped {
		data.buildRows(nil)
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
			if groups[i], err = kernel.GitChangedFileGroups(ctx, paths); err != nil {
				break
			}
		}
		ready := *data
		if err != nil {
			ready.grouped, groups = false, nil
		}
		ready.buildRows(groups)
		return func(a *App) {
			if f.data != data {
				return
			}
			if err != nil {
				a.operationFailed("git_changed_file_groups", err)
				a.notifyError(a.text.Errors.Core(err.Error()))
			}
			f.data, f.cancel = &ready, nil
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
	if f.data == nil || !f.data.grouped || f.cancel != nil {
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

// Core orders folders and their direct files. Insert the intermediate folder rows as
// well, so collapsing src hides src/app even if src has no directly changed files.
func (d *commitFileData) appendFolders(section int, groups []core.GitChangedFolder) {
	type node struct {
		dir      string
		children []*node
		files    []int
	}
	root := &node{}
	nodes := map[string]*node{"": root}
	var folder func(string) *node
	folder = func(dir string) *node {
		if found := nodes[dir]; found != nil {
			return found
		}
		parentPath, _ := path.Split(dir)
		parent := folder(strings.TrimSuffix(parentPath, "/"))
		n := &node{dir: dir}
		parent.children = append(parent.children, n)
		nodes[dir] = n
		return n
	}
	for _, group := range groups {
		folder(group.Path).files = group.Files
	}
	var appendChildren func(*node, int)
	appendChildren = func(n *node, depth int) {
		for _, child := range n.children {
			i := len(d.rows)
			d.rows = append(d.rows, commitFileRow{kind: commitFolder, section: section, dir: child.dir, depth: depth})
			appendChildren(child, depth+1)
			d.rows[i].end = len(d.rows)
		}
		for _, file := range n.files {
			d.rows = append(d.rows, commitFileRow{kind: commitFileLeaf, section: section, file: file, depth: depth})
		}
	}
	appendChildren(root, 0)
}

func (f *commitFiles) collect(p *project) {
	n := &p.nested
	if f.visible != nil && f.listFolded == n.listFolded {
		return
	}
	f.visible = f.visible[:0]
	f.first = nil
	f.listFolded = n.listFolded
	for i := 0; i < len(f.data.rows); {
		r := f.data.rows[i]
		f.visible = append(f.visible, i)
		section := f.data.sections[r.section]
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
	// Input can still address the last painted list after a status refresh or fold.
	visible := f.visible
	f.list.Key = func(i int) int { return visible[i] }
}
