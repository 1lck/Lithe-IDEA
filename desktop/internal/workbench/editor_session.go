package workbench

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

// A project reopens with the editor as it was left: the files open in each editor group, in
// their order, the split the groups were laid out in and its proportions, the tab each group
// showed, the group that had the keyboard, every file's caret and its pin. The session is
// written when the project closes (quitting closes it too) and read when it opens again.
// Terminals, diffs, viewers and plugin documents are not kept: their sessions end with the
// project. Files are kept relative to the project root, so a moved project keeps its session.

// editorSessionFile holds the sessions of the most recently closed projects, by root.
const editorSessionFile = "editor-sessions.json"

const (
	editorSessionLockFile    = editorSessionFile + ".lock"
	editorSessionSaveTimeout = 5 * time.Second
)

// editorSessionLimit is how many projects keep a session; the oldest goes first.
const editorSessionLimit = 40

type editorSessionKey struct {
	dir  string
	root string
}

var (
	editorSessionMu      sync.Mutex
	editorSessionSeq     uint64
	editorSessionWritten = map[editorSessionKey]uint64{}
)

// savedEditorFile is an open file: its path relative to the root with "/" separators, its
// caret as a zero-based line and UTF-16 column, its scroll offsets, and whether its tab was pinned.
type savedEditorFile struct {
	Path      string  `json:"path"`
	Line      int     `json:"line"`
	Column    int     `json:"column"`
	ScrollX   float32 `json:"scrollX,omitempty"`
	ScrollY   float32 `json:"scrollY,omitempty"`
	HasScroll bool    `json:"hasScroll,omitempty"`
	Pinned    bool    `json:"pinned,omitempty"`
}

// savedEditorGroup is one tab group: its files in tab order and the one it showed.
type savedEditorGroup struct {
	ID       string            `json:"id"`
	Files    []savedEditorFile `json:"files"`
	Selected string            `json:"selected,omitempty"`
}

// savedEditorSplit is the layout of the groups: a leaf names a group; a container holds two
// children side by side (Row) or one over the other, the first taking Ratio of the room.
type savedEditorSplit struct {
	Group  string            `json:"group,omitempty"`
	Row    bool              `json:"row,omitempty"`
	Ratio  float32           `json:"ratio,omitempty"`
	First  *savedEditorSplit `json:"first,omitempty"`
	Second *savedEditorSplit `json:"second,omitempty"`
}

// savedEditorSession is the editor of one project when it closed.
type savedEditorSession struct {
	SavedAt time.Time          `json:"savedAt"`
	Layout  *savedEditorSplit  `json:"layout"`
	Groups  []savedEditorGroup `json:"groups"`
	Focused string             `json:"focused,omitempty"`
}

// editorRestore is a session being reopened, one file after another so each group lists its
// files in the saved order. createdGroups are empty groups made by this restore that should be
// pruned if no file lands in them; selectGroups are every target group whose selected tab should
// be activated once files finish opening.
type editorRestore struct {
	items         []editorRestoreItem
	waiting       string
	createdGroups []string
	selectGroups  []string
	selected      map[string]string
	pinned        []string
	focused       string
}

// editorRestoreItem is one file to reopen into group, with its caret and optional scroll offset.
type editorRestoreItem struct {
	path, group      string
	line, column     int
	scrollX, scrollY float32
	hasScroll        bool
	verified         bool
}

func sanitizeScrollOffset(x, y float32) (float32, float32) {
	if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || x < 0 {
		x = 0
	}
	if math.IsNaN(float64(y)) || math.IsInf(float64(y), 0) || y < 0 {
		y = 0
	}
	return x, y
}

func nextEditorSessionSeq() uint64 {
	editorSessionMu.Lock()
	defer editorSessionMu.Unlock()
	editorSessionSeq++
	return editorSessionSeq
}

func cloneSavedEditorSession(s savedEditorSession) savedEditorSession {
	groups := make([]savedEditorGroup, len(s.Groups))
	for i, g := range s.Groups {
		groups[i] = savedEditorGroup{
			ID:       g.ID,
			Files:    slices.Clone(g.Files),
			Selected: g.Selected,
		}
	}
	return savedEditorSession{
		SavedAt: s.SavedAt,
		Layout:  cloneSavedEditorSplit(s.Layout),
		Groups:  groups,
		Focused: s.Focused,
	}
}

func cloneSavedEditorSplit(s *savedEditorSplit) *savedEditorSplit {
	if s == nil {
		return nil
	}
	return &savedEditorSplit{
		Group:  s.Group,
		Row:    s.Row,
		Ratio:  s.Ratio,
		First:  cloneSavedEditorSplit(s.First),
		Second: cloneSavedEditorSplit(s.Second),
	}
}

func editorSplitEqual(a, b *savedEditorSplit) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Group == b.Group &&
		a.Row == b.Row &&
		a.Ratio == b.Ratio &&
		editorSplitEqual(a.First, b.First) &&
		editorSplitEqual(a.Second, b.Second)
}

func editorGroupEqual(a, b savedEditorGroup) bool {
	return a.ID == b.ID && a.Selected == b.Selected && slices.Equal(a.Files, b.Files)
}

func editorSessionEqual(a, b savedEditorSession) bool {
	return a.Focused == b.Focused &&
		slices.EqualFunc(a.Groups, b.Groups, editorGroupEqual) &&
		editorSplitEqual(a.Layout, b.Layout)
}

func (a *App) scheduleEditorSessionSave(p *project) {
	if a.store == nil || p == nil || p.standalone || p.remote != nil {
		return
	}
	session, ok := captureEditorSession(p)
	if p.hasLastEditorSession {
		switch {
		case !ok && p.lastEditorSession == nil:
			return
		case ok && p.lastEditorSession != nil && editorSessionEqual(session, *p.lastEditorSession):
			return
		}
	}
	p.hasLastEditorSession = true
	if ok {
		cloned := cloneSavedEditorSession(session)
		p.lastEditorSession = &cloned
	} else {
		p.lastEditorSession = nil
	}
	seq := nextEditorSessionSeq()
	prefs, root, now := a.store, p.root, a.now()
	a.background(nil, editorSessionSaveTimeout, func(ctx context.Context) func(*App) {
		loadErr, saveErr := writeEditorSession(ctx, prefs, root, session, ok, now, seq)
		if loadErr == nil && saveErr == nil {
			return nil
		}
		return func(a *App) {
			if loadErr != nil {
				a.backgroundFailed("editor_session_load", documentLogError(loadErr))
			}
			if saveErr != nil {
				a.backgroundFailed("editor_session_save", documentLogError(saveErr))
			}
		}
	})
}

// saveEditorSession records the editor of p for the next time the project opens. A project
// with no file open forgets its session.
//
// A remote workspace has no session: its files do not open in the editor yet, and its root is a
// placeholder that names no folder of this computer.
func (a *App) saveEditorSession(p *project) {
	if a.store == nil || p == nil || p.standalone || p.remote != nil {
		return
	}
	session, ok := captureEditorSession(p)
	p.hasLastEditorSession = true
	if ok {
		cloned := cloneSavedEditorSession(session)
		p.lastEditorSession = &cloned
	} else {
		p.lastEditorSession = nil
	}
	now := a.now()
	seq := nextEditorSessionSeq()
	ctx, cancel := context.WithTimeout(context.Background(), editorSessionSaveTimeout)
	loadErr, saveErr := writeEditorSession(ctx, a.store, p.root, session, ok, now, seq)
	var branchLoadErr, branchSaveErr error
	if p.git.isRepository() {
		if branch := p.git.branch(); branch != "" && branch != "detached" {
			branchLoadErr, branchSaveErr = writeBranchContext(ctx, a.store, p.root, branch, session, ok, now, nextBranchContextSeq())
		}
	}
	cancel()
	if loadErr != nil {
		a.backgroundFailed("editor_session_load", documentLogError(loadErr))
	}
	if saveErr != nil {
		a.backgroundFailed("editor_session_save", documentLogError(saveErr))
	}
	if branchLoadErr != nil {
		a.backgroundFailed("branch_context_load", documentLogError(branchLoadErr))
	}
	if branchSaveErr != nil {
		a.backgroundFailed("branch_context_save", documentLogError(branchSaveErr))
	}
}

func writeEditorSession(ctx context.Context, prefs *store.Store, root string, session savedEditorSession, ok bool, now time.Time, seq uint64) (loadErr, saveErr error) {
	editorSessionMu.Lock()
	defer editorSessionMu.Unlock()
	key := editorSessionKey{dir: prefs.Dir(), root: root}
	if seq < editorSessionWritten[key] {
		return nil, nil
	}
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return nil, err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(editorSessionLockFile))
	if err != nil {
		return nil, err
	}
	defer func() {
		if releaseErr := release(); releaseErr != nil && saveErr == nil {
			saveErr = releaseErr
		}
	}()
	if seq < editorSessionWritten[key] {
		return nil, nil
	}
	all := map[string]savedEditorSession{}
	if _, err := prefs.Load(editorSessionFile, &all); err != nil {
		loadErr = err
		all = map[string]savedEditorSession{}
	}
	if ok {
		session.SavedAt = now
		all[root] = session
	} else {
		delete(all, root)
	}
	if len(all) > editorSessionLimit {
		roots := make([]string, 0, len(all))
		for candidate := range all {
			roots = append(roots, candidate)
		}
		slices.SortFunc(roots, func(x, y string) int { return all[y].SavedAt.Compare(all[x].SavedAt) })
		for _, candidate := range roots[editorSessionLimit:] {
			delete(all, candidate)
		}
	}
	if err := prefs.Save(editorSessionFile, all); err != nil {
		return loadErr, err
	}
	editorSessionWritten[key] = seq
	return loadErr, nil
}

// captureEditorSession reads the session of p from its groups and layout; false when no
// group shows a file of the project.
func captureEditorSession(p *project) (savedEditorSession, bool) {
	var session savedEditorSession
	var walk func(n *splitNode) *savedEditorSplit
	walk = func(n *splitNode) *savedEditorSplit {
		switch {
		case n == nil:
			return nil
		case n.leaf():
			group, ok := captureEditorGroup(p, n.group)
			if !ok {
				return nil
			}
			session.Groups = append(session.Groups, group)
			return &savedEditorSplit{Group: n.group}
		}
		first, second := walk(n.first), walk(n.second)
		switch {
		case first == nil:
			return second
		case second == nil:
			return first
		}
		return &savedEditorSplit{Row: n.row, Ratio: n.state.Ratio, First: first, Second: second}
	}
	session.Layout = walk(p.terms.layout)
	if len(session.Groups) == 0 {
		return savedEditorSession{}, false
	}
	if slices.ContainsFunc(session.Groups, func(g savedEditorGroup) bool { return g.ID == p.docs.group }) {
		session.Focused = p.docs.group
	}
	return session, true
}

// captureEditorGroup reads the project files group shows.
func captureEditorGroup(p *project, id string) (savedEditorGroup, bool) {
	g := p.terms.bench.Group(id)
	if g == nil {
		return savedEditorGroup{}, false
	}
	saved := savedEditorGroup{ID: id}
	for _, member := range g.Members {
		docID, ok := memberDocument(member)
		if !ok {
			continue
		}
		d := p.docs.find(docID)
		if d == nil || d.virtual {
			continue
		}
		rel, inside := projectRelative(p.root, d.path)
		if !inside {
			continue
		}
		line, column := d.view.CaretUTF16()
		scrollX, scrollY := sanitizeScrollOffset(d.view.ScrollOffset())
		saved.Files = append(saved.Files, savedEditorFile{
			Path:      rel,
			Line:      line,
			Column:    column,
			ScrollX:   scrollX,
			ScrollY:   scrollY,
			HasScroll: true,
			Pinned:    g.IsPinned(member),
		})
		if member == g.Selected {
			saved.Selected = rel
		}
	}
	return saved, len(saved.Files) > 0
}

// restoreEditorSession reopens the files p had open when it last closed. It runs once, as the
// project opens, before anything else is placed in the editor.
func (a *App) restoreEditorSession(p *project) {
	all := map[string]savedEditorSession{}
	if found, err := a.store.Load(editorSessionFile, &all); err != nil || !found {
		if err != nil {
			a.backgroundFailed("editor_session_load", documentLogError(err))
		}
		return
	}
	if unread := a.store.Unread(editorSessionFile); unread != nil {
		// A part a newer version stored in another shape restores as its default; the save in
		// saveEditorSession writes it back until this version replaces it, so only this read
		// logs it.
		a.backgroundFailed("editor_session_load", documentLogError(unread))
	}
	session, ok := all[p.root]
	if !ok || len(session.Groups) == 0 {
		return
	}
	a.applyEditorSession(p, session, false)
}

// applyEditorSession opens session's files into p, rebuilding the split layout when empty or
// mapping saved groups into existing groups when tabs remain open. verified marks sessions whose
// project-contained regular files were already filtered off the window thread.
func (a *App) applyEditorSession(p *project, session savedEditorSession, verified bool) {
	if p == nil || len(session.Groups) == 0 {
		return
	}
	if prev := p.docs.restore; prev != nil {
		for _, item := range prev.items {
			if !p.docs.opening[item.path] {
				delete(p.docs.locations, item.path)
			}
		}
		p.docs.restore = nil
	}
	if !verified {
		var ok bool
		session, ok = filterProjectSessionFiles(context.Background(), p.root, session)
		if !ok {
			return
		}
		verified = true
	}
	set := &p.terms
	r := &editorRestore{selected: map[string]string{}}
	ids := map[string]string{}
	if set.layout == nil {
		// The saved groups are made empty, laid out as they were; the files then join them.
		var made []string
		for _, g := range session.Groups {
			if _, dup := ids[g.ID]; dup {
				continue
			}
			set.nextGroup++
			id := editorGroupID(set.nextGroup)
			ids[g.ID] = id
			made = append(made, id)
		}
		layout := restoredSplit(set, session.Layout, ids)
		if layout == nil && len(made) > 0 {
			layout = newLeaf(made[0])
		}
		if layout == nil {
			return
		}
		// A group the layout left out is not made.
		state := set.bench
		state.Groups = slices.Clone(state.Groups)
		for _, id := range made {
			if layout.contains(id) {
				r.createdGroups = append(r.createdGroups, id)
				r.selectGroups = append(r.selectGroups, id)
				state.Groups = append(state.Groups, core.EditorGroup{ID: id})
			}
		}
		for saved, id := range ids {
			if !layout.contains(id) {
				delete(ids, saved)
			}
		}
		set.bench = state
		set.layout = layout
	} else {
		fallback := activeEditorGroup(p)
		if fallback == "" || !set.layout.contains(fallback) {
			fallback = firstEditorGroup(set.layout)
		}
		var prev string
		state := set.bench
		groupsChanged := false
		for i, g := range session.Groups {
			if _, exists := ids[g.ID]; exists {
				continue
			}
			target := fallback
			if i > 0 && prev != "" {
				if right := rightEditorGroup(set.layout, prev); right != "" {
					target = right
				} else if session.Layout != nil {
					set.nextGroup++
					id := editorGroupID(set.nextGroup)
					if splitLeafRight(set, prev, id) {
						if !groupsChanged {
							state.Groups = slices.Clone(state.Groups)
							groupsChanged = true
						}
						target = id
						r.createdGroups = append(r.createdGroups, id)
						state.Groups = append(state.Groups, core.EditorGroup{ID: id})
					}
				}
			}
			ids[g.ID] = target
			if !slices.Contains(r.selectGroups, target) {
				r.selectGroups = append(r.selectGroups, target)
			}
			prev = target
		}
		if groupsChanged {
			set.bench = state
		}
	}
	for _, g := range session.Groups {
		group := ids[g.ID]
		selected := ""
		for _, f := range g.Files {
			rel := filepath.FromSlash(f.Path)
			if !filepath.IsLocal(rel) {
				continue
			}
			path := filepath.Join(p.root, rel)
			if _, inside := projectRelative(p.root, path); !inside {
				continue
			}
			scrollX, scrollY := sanitizeScrollOffset(f.ScrollX, f.ScrollY)
			r.items = append(r.items, editorRestoreItem{
				path:      path,
				group:     group,
				line:      f.Line,
				column:    f.Column,
				scrollX:   scrollX,
				scrollY:   scrollY,
				hasScroll: f.HasScroll,
				verified:  verified,
			})
			if f.Pinned {
				r.pinned = append(r.pinned, path)
			}
			if f.Path == g.Selected {
				selected = path
			}
		}
		if selected != "" && group != "" {
			r.selected[group] = selected
		}
	}
	if len(r.items) == 0 {
		if len(r.createdGroups) > 0 {
			a.reduceTerminals(p, p.terms.bench, core.RemoveEmptyEditorGroups(r.createdGroups))
		}
		return
	}
	r.focused = ids[session.Focused]
	p.docs.restore = r
	a.stepEditorRestore(p)
}

// filterProjectSessionFiles clones session keeping only project-relative regular files inside
// projectRoot without following symbolic links, drops empty groups, and repairs selected paths
// when a group's previously selected file was skipped.
func filterProjectSessionFiles(ctx context.Context, projectRoot string, session savedEditorSession) (savedEditorSession, bool) {
	if projectRoot == "" || len(session.Groups) == 0 {
		return savedEditorSession{}, false
	}
	root, err := nativeroot.Open(projectRoot)
	if err != nil {
		return savedEditorSession{}, false
	}
	defer root.Close()
	cloned := cloneSavedEditorSession(session)
	var keptGroups []savedEditorGroup
	for _, g := range cloned.Groups {
		if ctx != nil && ctx.Err() != nil {
			return savedEditorSession{}, false
		}
		var files []savedEditorFile
		selectedPresent := false
		for _, f := range g.Files {
			if !isOpenedRootRegularFile(root, projectRoot, f.Path) {
				continue
			}
			files = append(files, f)
			if f.Path == g.Selected {
				selectedPresent = true
			}
		}
		if len(files) == 0 {
			continue
		}
		g.Files = files
		if !selectedPresent {
			g.Selected = files[0].Path
		}
		keptGroups = append(keptGroups, g)
	}
	if len(keptGroups) == 0 {
		return savedEditorSession{}, false
	}
	cloned.Groups = keptGroups
	return cloned, true
}

func isOpenedRootRegularFile(root *nativeroot.Root, projectRoot, slashRel string) bool {
	if root == nil || projectRoot == "" || slashRel == "" {
		return false
	}
	rel := filepath.FromSlash(slashRel)
	if !filepath.IsLocal(rel) {
		return false
	}
	abs := filepath.Join(projectRoot, rel)
	if _, inside := projectRelative(projectRoot, abs); !inside {
		return false
	}
	// root.Lstat rejects intermediate symlink escapes, file symlinks, directories, and
	// non-regular files so openFile never reads outside the project or throws OpenFailed/ErrSymbolicLink toasts.
	info, err := root.Lstat(rel)
	return err == nil && info.Mode().IsRegular()
}

func isProjectRegularFile(projectRoot, fullPath string) bool {
	rel, inside := projectRelative(projectRoot, fullPath)
	if !inside {
		return false
	}
	root, err := nativeroot.Open(projectRoot)
	if err != nil {
		return false
	}
	defer root.Close()
	return isOpenedRootRegularFile(root, projectRoot, rel)
}

// splitLeafRight replaces the leaf showing group in set.layout with a side-by-side split
// placing newGroup on the right, so multi-group sessions keep their split layout even when
// dirty or virtual tabs hold the existing group open.
func splitLeafRight(set *terminalSet, group, newGroup string) bool {
	var replace func(n **splitNode) bool
	replace = func(n **splitNode) bool {
		if *n == nil {
			return false
		}
		if (*n).leaf() {
			if (*n).group != group {
				return false
			}
			set.nextNode++
			*n = &splitNode{
				id:     set.nextNode,
				row:    true,
				first:  *n,
				second: newLeaf(newGroup),
				state:  ui.SplitterState{Ratio: 0.5},
			}
			return true
		}
		return replace(&(*n).first) || replace(&(*n).second)
	}
	return replace(&set.layout)
}

// restoredSplit makes the layout of a saved split for the groups made for it; a leaf whose
// group was not made is left out, and its sibling takes the room.
func restoredSplit(set *terminalSet, s *savedEditorSplit, ids map[string]string) *splitNode {
	if s == nil {
		return nil
	}
	if s.Group != "" {
		id, ok := ids[s.Group]
		if !ok {
			return nil
		}
		return newLeaf(id)
	}
	first, second := restoredSplit(set, s.First, ids), restoredSplit(set, s.Second, ids)
	switch {
	case first == nil:
		return second
	case second == nil:
		return first
	}
	ratio := s.Ratio
	if !(ratio > 0 && ratio < 1) {
		ratio = 0.5
	}
	set.nextNode++
	return &splitNode{id: set.nextNode, row: s.Row, first: first, second: second, state: ui.SplitterState{Ratio: ratio}}
}

// stepEditorRestore opens the next file of the session; a file being read continues the
// session when it arrives (openFinished). A file that is gone or not a project-contained
// regular file is skipped without a message.
func (a *App) stepEditorRestore(p *project) {
	r := p.docs.restore
	for r != nil && len(r.items) > 0 {
		item := r.items[0]
		r.items = r.items[1:]
		if p.docs.byPath(item.path) != nil {
			continue
		}
		if !item.verified && !isProjectRegularFile(p.root, item.path) {
			continue
		}
		if p.docs.locations == nil {
			p.docs.locations = make(map[string]documentLocation)
		}
		p.docs.locations[item.path] = documentLocation{
			line:      item.line + 1,
			column:    item.column,
			columnSet: true,
			scrollX:   item.scrollX,
			scrollY:   item.scrollY,
			scrollSet: item.hasScroll,
			group:     item.group,
		}
		a.openFile(p, item.path)
		if p.docs.opening[item.path] {
			r.waiting = item.path
			return
		}
		delete(p.docs.locations, item.path)
	}
	if r != nil {
		p.docs.restore = nil
		a.finishEditorRestore(p, r)
	}
}

// continueEditorRestore goes on with the session once the file it waited for is placed.
func (a *App) continueEditorRestore(p *project, path string) {
	if r := p.docs.restore; r != nil && r.waiting == path {
		r.waiting = ""
		a.stepEditorRestore(p)
	}
}

// finishEditorRestore pins the pinned files, shows each group's tab, removes the groups no
// file reached and gives the keyboard to the focused group's file.
func (a *App) finishEditorRestore(p *project, r *editorRestore) {
	if a.project != p {
		return
	}
	for _, path := range r.pinned {
		if d := p.docs.byPath(path); d != nil {
			member := documentMember(d.id)
			if g := p.terms.bench.GroupOf(member); g != nil {
				a.reduceTerminals(p, p.terms.bench, core.PinEditor(g.ID, member, true))
			}
		}
	}
	for _, id := range r.selectGroups {
		g := p.terms.bench.Group(id)
		if g == nil || len(g.Members) == 0 {
			continue
		}
		if d := p.docs.byPath(r.selected[id]); d != nil && slices.Contains(g.Members, documentMember(d.id)) {
			a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(id, documentMember(d.id)))
		}
	}
	if len(r.createdGroups) > 0 {
		// The kernel removes the groups no file reached, with their leaves.
		a.reduceTerminals(p, p.terms.bench, core.RemoveEmptyEditorGroups(r.createdGroups))
	}
	focused := r.focused
	if p.terms.bench.Group(focused) == nil {
		focused = firstEditorGroup(p.terms.layout)
	}
	if g := p.terms.bench.Group(focused); g != nil {
		if id, ok := memberDocument(g.Selected); ok {
			a.selectDocument(p, id)
		}
	}
}
