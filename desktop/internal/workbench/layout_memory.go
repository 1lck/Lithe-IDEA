package workbench

import (
	"context"
	"maps"
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The layout memory keeps what the user arranged in the workbench for the next time it opens, as
// IntelliJ IDEA keeps the proportions of its splitters and the expanded nodes of its trees: where
// each splitter of the tool windows was dragged, the width of a resized column or of the line
// history, the tab a tool window showed, and, per project, which folders of the project tree were open and which sections
// and folders of the Git log's reference pane were closed.
//
// A size is remembered when a drag ends, never while it runs: a window made narrow clamps what a
// splitter shows, which says nothing about what the user chose. The app-wide part is written in
// the background, only the keys that changed, merged into what the file holds under a lock, so two
// windows each keep their own changes. The part of a project is written when the project closes,
// as its editor session is.

// layoutMemoryFile holds the layout memory.
const layoutMemoryFile = "ui-layout.json"

const (
	layoutMemoryLockFile    = layoutMemoryFile + ".lock"
	layoutMemorySaveTimeout = 5 * time.Second
	// layoutMemoryProjectLimit is how many projects keep their trees' state; the one closed longest
	// ago goes first. layoutMemoryKeyLimit bounds the keys of one tree of a project, so a tree that
	// had thousands of folders open does not grow the file without end.
	layoutMemoryProjectLimit = 40
	layoutMemoryKeyLimit     = 2000
	// layoutMemoryMaxSize bounds a size read from disk; Viva limits what a splitter shows to the
	// room there is.
	layoutMemoryMaxSize = 1 << 16
)

// Keys of the layout memory. A splitter's key names the tool window and the panes it divides.
const (
	layoutShellLeft        = "shell.left"
	layoutShellRight       = "shell.right"
	layoutShellBottom      = "shell.bottom"
	layoutShellLeftLower   = "shell.leftLower"
	layoutShellRightLower  = "shell.rightLower"
	layoutShellBottomShare = "shell.bottomShare"
	layoutGitTab           = "git.tab"
	layoutCommitTab        = "commit.tab"

	layoutGitLogRefs        = "git.log.refs"
	layoutGitLogDetails     = "git.log.details"
	layoutGitLogFiles       = "git.log.files"
	layoutGitLogRootColumn  = "git.log.column.root"
	layoutGitLogAuthorWidth = "git.log.column.author"
	layoutGitLogDateWidth   = "git.log.column.date"
	layoutLineHistoryWidth  = "git.lineHistory.width"

	// The trees a project keeps.
	layoutTreeProject = "project"
	layoutTreeGitRefs = "git.log.refs"
)

// savedLayoutMemory is the file: sizes and tabs by key, and the state of each project's trees by
// the project's root.
type savedLayoutMemory struct {
	Sizes    map[string]float32            `json:"sizes,omitempty"`
	Tabs     map[string]int                `json:"tabs,omitempty"`
	Projects map[string]savedProjectLayout `json:"projects,omitempty"`
}

// savedProjectLayout is what a project's trees showed when it closed: the keys of the nodes
// that were open (the project tree) or closed (the Git log's references), by tree, and the
// switches of its views.
type savedProjectLayout struct {
	SavedAt time.Time           `json:"savedAt"`
	Open    map[string][]string `json:"open,omitempty"`
	Closed  map[string][]string `json:"closed,omitempty"`
	Flags   map[string]bool     `json:"flags,omitempty"`
}

// layoutMemory is the window's copy of the file and what it watches in the paint.
type layoutMemory struct {
	saved savedLayoutMemory
	// splits are the splitters a paint declared, with whether each was being dragged then, so the
	// paint after a drag remembers where it ended and Page-routed keyboard moves can be saved.
	splits map[string]splitMemo
	writer layoutWriter
	// chosen are the sizes views keep themselves (chosenSize).
	chosen map[string]chosenMemo
	// shell is what the window last knew of the workbench's chosen sizes and tabs.
	shell shellLayoutMemo
}

// Only pending changes are protected here. Disk I/O never holds the queue lock.
type layoutWriter struct {
	mu      sync.Mutex
	pending savedLayoutMemory
	running bool
}

var (
	layoutMemoryMu      sync.Mutex
	layoutMemorySeq     atomic.Uint64
	layoutMemoryWritten = map[string]uint64{}
)

// loadLayoutMemory reads the file when the window opens. A missing file is the defaults; an
// unreadable one is reported and the defaults apply.
func (a *App) loadLayoutMemory() {
	m := &a.layoutMemory
	m.saved = savedLayoutMemory{}
	if a.store == nil || a.documentOnly {
		return
	}
	if _, err := a.store.Load(layoutMemoryFile, &m.saved); err != nil {
		a.storedStateFailed("layout_memory", err)
		m.saved = savedLayoutMemory{}
	} else if unread := a.store.Unread(layoutMemoryFile); unread != nil {
		a.storedStateFailed("layout_memory", unread)
	}
}

// size is the remembered size of key, and false when there is none or it cannot be one.
func (m *layoutMemory) size(key string) (float32, bool) {
	v, ok := m.saved.Sizes[key]
	if !ok || !validLayoutSize(v) {
		return 0, false
	}
	return v, true
}

func validLayoutSize(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) && v > 0 && v <= layoutMemoryMaxSize
}

// tab is the remembered tab of key, def when there is none or it is out of [0, count).
func (m *layoutMemory) tab(key string, def, count int) int {
	if v, ok := m.saved.Tabs[key]; ok && v >= 0 && v < count {
		return v
	}
	return def
}

// split restores splitter s of key when the view has not placed it yet, at the remembered place or
// at def, and remembers where a drag of it ended, or where a key moved it. A view declares it before
// ui.Splitter in every paint. A splitter that keeps a ratio remembers the ratio, any other its
// position.
func (a *App) split(key string, s *ui.SplitterState, def float32) {
	m := &a.layoutMemory
	if s.Pos == 0 && s.Ratio == 0 {
		s.Pos = def
		if v, ok := m.size(key); ok {
			s.Pos = v
		}
	}
	if m.splits == nil {
		m.splits = map[string]splitMemo{}
	}
	v := s.Pos
	if s.Ratio > 0 {
		v = s.Ratio
	}
	dragging := s.Dragging()
	memo, seen := m.splits[key]
	if seen && !dragging && memo.dragging {
		a.rememberSize(key, v)
	}
	m.splits[key] = splitMemo{state: s, dragging: dragging, last: v}
}

// splitMemo is what the last paint declared a splitter with.
type splitMemo struct {
	state    *ui.SplitterState
	dragging bool
	last     float32
}

// clearProjectLayoutSplitRefs drops splitter state pointers held in splits when a project
// closes so disposed project structs are never retained via layout memory.
func (a *App) clearProjectLayoutSplitRefs() {
	for key, memo := range a.layoutMemory.splits {
		if memo.state != nil || memo.dragging {
			memo.state = nil
			memo.dragging = false
			a.layoutMemory.splits[key] = memo
		}
	}
}

// splitRatio restores the share s of a splitter that divides by a ratio, as split does.
func (a *App) splitRatio(key string, s *ui.SplitterState, def float32) {
	if s.Pos == 0 && s.Ratio == 0 {
		s.Ratio = def
		if v, ok := a.layoutMemory.size(key); ok && v < 1 {
			s.Ratio = v
		}
	}
	a.split(key, s, def)
}

// rememberSize keeps v as the size of key and writes it in the background.
func (a *App) rememberSize(key string, v float32) {
	m := &a.layoutMemory
	if !validLayoutSize(v) {
		return
	}
	if old, ok := m.saved.Sizes[key]; ok && old == v {
		return
	}
	if m.saved.Sizes == nil {
		m.saved.Sizes = map[string]float32{}
	}
	m.saved.Sizes[key] = v
	a.queueLayoutChange(func(p *savedLayoutMemory) {
		if p.Sizes == nil {
			p.Sizes = map[string]float32{}
		}
		p.Sizes[key] = v
	})
}

// rememberTab keeps v as the tab of key and writes it in the background.
func (a *App) rememberTab(key string, v int) {
	m := &a.layoutMemory
	if old, ok := m.saved.Tabs[key]; ok && old == v {
		return
	}
	if m.saved.Tabs == nil {
		m.saved.Tabs = map[string]int{}
	}
	m.saved.Tabs[key] = v
	a.queueLayoutChange(func(p *savedLayoutMemory) {
		if p.Tabs == nil {
			p.Tabs = map[string]int{}
		}
		p.Tabs[key] = v
	})
}

// Drain changes on the session task itself. After the window closes shutdownSessions
// waits for these tasks, but no longer delivers callbacks to the window.
func (a *App) queueLayoutChange(change func(*savedLayoutMemory)) {
	if a.store == nil || a.documentOnly {
		return
	}
	w := &a.layoutMemory.writer
	w.mu.Lock()
	change(&w.pending)
	start := !w.running
	w.running = true
	w.mu.Unlock()
	if !start {
		return
	}
	prefs := a.store
	a.background(nil, 0, func(ctx context.Context) func(*App) {
		for {
			w.mu.Lock()
			patch := w.pending
			if patch.Sizes == nil && patch.Tabs == nil {
				w.running = false
				w.mu.Unlock()
				return nil
			}
			w.pending = savedLayoutMemory{}
			w.mu.Unlock()
			a.persistLayout(ctx, prefs, func(all *savedLayoutMemory) {
				if all.Sizes == nil {
					all.Sizes = patch.Sizes
				} else {
					maps.Copy(all.Sizes, patch.Sizes)
				}
				if all.Tabs == nil {
					all.Tabs = patch.Tabs
				} else {
					maps.Copy(all.Tabs, patch.Tabs)
				}
			}, 0, "")
		}
	})
}

func nextLayoutMemorySeq() uint64 {
	return layoutMemorySeq.Add(1)
}

// writeLayoutMemory reads the file, lets change apply what changed and writes it back, under a
// lock other windows and processes honor. A write older than the last one for the same project
// root is dropped; root is empty for the app-wide part, whose patches only ever add.
func writeLayoutMemory(ctx context.Context, prefs *store.Store, change func(*savedLayoutMemory), seq uint64, root string) (loadErr, saveErr error) {
	layoutMemoryMu.Lock()
	defer layoutMemoryMu.Unlock()
	key := prefs.Dir() + "\x00" + root
	if root != "" && seq < layoutMemoryWritten[key] {
		return nil, nil
	}
	if err := os.MkdirAll(prefs.Dir(), 0o700); err != nil {
		return nil, err
	}
	release, err := filelock.Acquire(ctx, prefs.Path(layoutMemoryLockFile))
	if err != nil {
		return nil, err
	}
	defer func() {
		if releaseErr := release(); releaseErr != nil && saveErr == nil {
			saveErr = releaseErr
		}
	}()
	var all savedLayoutMemory
	if _, err := prefs.Load(layoutMemoryFile, &all); err != nil {
		loadErr = err
		all = savedLayoutMemory{}
	}
	change(&all)
	if len(all.Projects) > layoutMemoryProjectLimit {
		roots := slices.Collect(maps.Keys(all.Projects))
		slices.SortFunc(roots, func(x, y string) int { return all.Projects[y].SavedAt.Compare(all.Projects[x].SavedAt) })
		for _, candidate := range roots[layoutMemoryProjectLimit:] {
			delete(all.Projects, candidate)
		}
	}
	if err := prefs.Save(layoutMemoryFile, all); err != nil {
		return loadErr, err
	}
	layoutMemoryWritten[key] = seq
	return loadErr, nil
}

// keepsProjectLayout says p has trees whose state is kept: a project folder of this computer.
func (a *App) keepsProjectLayout(p *project) bool {
	return a.store != nil && !a.documentOnly && p != nil && !p.standalone && p.remote == nil
}

// restoreProjectLayout gives the trees of p, which is opening, the state they had when it last
// closed. The Git log's references take it when the log starts, the project tree's folders as
// their parents are listed.
func (a *App) restoreProjectLayout(p *project) {
	if !a.keepsProjectLayout(p) {
		return
	}
	saved, ok := a.layoutMemory.saved.Projects[p.root]
	if !ok {
		return
	}
	p.layout = saved
	if open := saved.Open[layoutTreeProject]; len(open) > 0 {
		p.tree.reopen = make(map[string]bool, len(open))
		for _, path := range open {
			p.tree.reopen[path] = true
		}
	}
}

// saveProjectLayout keeps the state of the trees of p, which is closing, for the next time it
// opens.
func (a *App) saveProjectLayout(p *project) {
	if !a.keepsProjectLayout(p) {
		return
	}
	saved := savedProjectLayout{
		SavedAt: a.now(),
		Open:    map[string][]string{},
		Closed:  map[string][]string{},
		Flags:   map[string]bool{},
	}
	open := p.tree.openFolders(layoutMemoryKeyLimit)
	// Folders still waiting for the folders above them to be listed stay to reopen.
	pending := slices.Sorted(maps.Keys(p.tree.reopen))
	open = append(open, pending[:min(len(pending), max(0, layoutMemoryKeyLimit-len(open)))]...)
	if len(open) > 0 {
		saved.Open[layoutTreeProject] = open
	}
	if p.log.started {
		closed := make([]string, 0, len(p.log.collapsed))
		for key, c := range p.log.collapsed {
			if c {
				closed = append(closed, key)
			}
		}
		slices.Sort(closed)
		if len(closed) > layoutMemoryKeyLimit {
			closed = closed[:layoutMemoryKeyLimit]
		}
		saved.Closed[layoutTreeGitRefs] = closed
		saved.Flags = gitLogFlags(&p.log)
	} else {
		saved.Closed[layoutTreeGitRefs] = p.layout.Closed[layoutTreeGitRefs]
		maps.Copy(saved.Flags, p.layout.Flags)
	}
	if a.layoutMemory.saved.Projects == nil {
		a.layoutMemory.saved.Projects = map[string]savedProjectLayout{}
	}
	a.layoutMemory.saved.Projects[p.root] = saved
	p.layout = saved
	prefs, root, seq := a.store, p.root, nextLayoutMemorySeq()
	a.background(nil, 0, func(ctx context.Context) func(*App) {
		a.persistLayout(ctx, prefs, func(all *savedLayoutMemory) {
			if all.Projects == nil {
				all.Projects = map[string]savedProjectLayout{}
			}
			all.Projects[root] = saved
		}, seq, root)
		return nil
	})
}

func (a *App) persistLayout(parent context.Context, prefs *store.Store, change func(*savedLayoutMemory), seq uint64, root string) {
	ctx, cancel := context.WithTimeout(parent, layoutMemorySaveTimeout)
	defer cancel()
	loadErr, saveErr := writeLayoutMemory(ctx, prefs, change, seq, root)
	if loadErr != nil {
		a.backgroundFailedIn(ctx, "layout_memory_load", documentLogError(loadErr))
	}
	if saveErr != nil {
		a.backgroundFailedIn(ctx, "layout_memory_save", documentLogError(saveErr))
	}
}

// The switches of the Git log a project keeps.
const (
	layoutFlagLogLongEdges   = "git.log.longEdges"
	layoutFlagLogDetails     = "git.log.details"
	layoutFlagLogDecorations = "git.log.decorations"
	layoutFlagLogBranches    = "git.log.branchesHidden"
	layoutFlagLogRootNames   = "git.log.rootNames"
)

func gitLogFlags(l *gitLogState) map[string]bool {
	return map[string]bool{
		layoutFlagLogLongEdges:   l.expanded,
		layoutFlagLogDetails:     l.showDetails,
		layoutFlagLogDecorations: l.decorations,
		layoutFlagLogBranches:    l.branchesHidden,
		layoutFlagLogRootNames:   l.rootNames,
	}
}

// restoreGitLogLayout gives the log of p, which has just started, the closed sections and folders
// and the switches it had when the project last closed.
func restoreGitLogLayout(p *project) {
	l := &p.log
	for _, key := range p.layout.Closed[layoutTreeGitRefs] {
		l.collapsed[key] = true
	}
	flags := p.layout.Flags
	if v, ok := flags[layoutFlagLogLongEdges]; ok {
		l.expanded = v
	}
	if v, ok := flags[layoutFlagLogDetails]; ok {
		l.showDetails = v
	}
	if v, ok := flags[layoutFlagLogDecorations]; ok {
		l.decorations = v
	}
	if v, ok := flags[layoutFlagLogBranches]; ok {
		l.branchesHidden = v
	}
	if v, ok := flags[layoutFlagLogRootNames]; ok {
		l.rootNames = v
	}
}

// openFolders is the paths of the folders open in the tree, those the user sees open: a folder
// inside a closed one is not counted. At most limit, top to bottom.
func (t *fileTree) openFolders(limit int) []string {
	if t.root == nil {
		return nil
	}
	var open []string
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		for _, child := range n.children {
			if len(open) >= limit {
				return
			}
			if child.dir && child.expanded {
				open = append(open, child.path)
				walk(child)
			}
		}
	}
	walk(t.root)
	return open
}

// shellLayoutMemo is what the window last knew of the workbench's chosen sizes and tabs.
type shellLayoutMemo struct {
	restored bool
	sizes    [6]float32
	gitTab   int
	tab      int
}

var shellLayoutKeys = [6]string{layoutShellLeft, layoutShellRight, layoutShellBottom, layoutShellLeftLower, layoutShellRightLower, layoutShellBottomShare}

func (l *layoutState) chosen() [6]*float32 {
	return [6]*float32{&l.left, &l.right, &l.bottom, &l.leftLower, &l.rightLower, &l.bottomShare}
}

// syncShellLayout gives the workbench the sizes and tabs remembered when the window first paints,
// and remembers them when a drag, a key or a click changed them. It runs after capture, so a size
// is remembered in the paint after the drag that chose it ends.
func (a *App) syncShellLayout() {
	l, m := &a.layout, &a.layoutMemory
	chosen := l.chosen()
	if !m.shell.restored {
		m.shell.restored = true
		for i, key := range shellLayoutKeys {
			if v, ok := m.size(key); ok && (i != 5 || v <= 1) {
				*chosen[i] = v
			}
		}
		l.gitTab = m.tab(layoutGitTab, l.gitTab, gitTabCount)
		l.commitTab = m.tab(layoutCommitTab, l.commitTab, commitTabCount)
		for i := range chosen {
			m.shell.sizes[i] = *chosen[i]
		}
		m.shell.gitTab, m.shell.tab = l.gitTab, l.commitTab
		return
	}
	for i := range l.split {
		if l.split[i].Dragging() {
			return
		}
	}
	for i, key := range shellLayoutKeys {
		if v := *chosen[i]; v != m.shell.sizes[i] {
			m.shell.sizes[i] = v
			a.rememberSize(key, v)
		}
	}
	if l.gitTab != m.shell.gitTab {
		m.shell.gitTab = l.gitTab
		a.rememberTab(layoutGitTab, l.gitTab)
	}
	if l.commitTab != m.shell.tab {
		m.shell.tab = l.commitTab
		a.rememberTab(layoutCommitTab, l.commitTab)
	}
}

// chosenMemo is a size a view keeps itself, and the value the window last knew of it.
type chosenMemo struct {
	at   *float32
	last float32
}

// chosenSize gives *v, a size a view derives its splitter from, the remembered value the first
// time the view declares it, and remembers it when it changed and its splitter is not being
// dragged.
func (a *App) chosenSize(key string, v *float32, dragging bool) {
	m := &a.layoutMemory
	if m.chosen == nil {
		m.chosen = map[string]chosenMemo{}
	}
	memo, ok := m.chosen[key]
	if !ok || memo.at != v {
		if saved, ok := m.size(key); ok {
			*v = saved
		}
		m.chosen[key] = chosenMemo{at: v, last: *v}
		return
	}
	if dragging || *v == memo.last {
		return
	}
	m.chosen[key] = chosenMemo{at: v, last: *v}
	a.rememberSize(key, *v)
}

func (a *App) rememberChosen(key string, v *float32) {
	m := &a.layoutMemory
	if m.chosen == nil {
		m.chosen = map[string]chosenMemo{}
	}
	m.chosen[key] = chosenMemo{at: v, last: *v}
	a.rememberSize(key, *v)
}

type splitterKeyKind uint8

const (
	splitterKeyShell splitterKeyKind = iota
	splitterKeyCommit
	splitterKeyLogDetail
	splitterKeyAgentInspector
	splitterKeyMemory
)

type splitterKeyWatch struct {
	kind       splitterKeyKind
	shellSplit shellSplit
	commit     *commitView
	inspector  *agentInspector
	memoryKey  string
	state      *ui.SplitterState
	pos        float32
}

func isSplitterMoveKey(key gfx.Key) bool {
	switch key {
	case gfx.KeyLeft, gfx.KeyRight, gfx.KeyUp, gfx.KeyDown, gfx.KeyHome, gfx.KeyEnd:
		return true
	}
	return false
}

func (a *App) commitSplitters() []*commitView {
	views := make([]*commitView, 0, 4)
	views = append(views, &a.commitView, &a.worktreeView.commit)
	if a.project != nil {
		for _, view := range a.project.vcs.views {
			views = append(views, &view.commit)
		}
	}
	return views
}

// splitterBeforeKey snapshots whichever tracked splitter holds event.Target before Viva's Page
// routes a splitter movement key, so splitterAfterKey can adopt and persist genuine moves.
func (a *App) splitterBeforeKey(event gfx.KeyEvent) (splitterKeyWatch, bool) {
	if event.Release || event.Target.IsZero() || !isSplitterMoveKey(event.Key) {
		return splitterKeyWatch{}, false
	}
	if a.layout.drawn {
		for which := range a.layout.split {
			if s := &a.layout.split[which]; s.ID == event.Target {
				return splitterKeyWatch{kind: splitterKeyShell, shellSplit: shellSplit(which), state: s, pos: s.Pos}, true
			}
		}
	}
	for _, v := range a.commitSplitters() {
		if v.hasBody && v.bodyHeight > 0 && v.split.ID == event.Target {
			return splitterKeyWatch{kind: splitterKeyCommit, commit: v, state: &v.split, pos: v.split.Pos}, true
		}
	}
	if a.logView.hasBody && a.logView.details && a.logView.bodyWidth > 0 && a.logView.detailSplit.ID == event.Target {
		s := &a.logView.detailSplit
		return splitterKeyWatch{kind: splitterKeyLogDetail, state: s, pos: s.Pos}, true
	}
	if in := &a.agentsView.inspector; in.bodyWidth > 0 && in.split.ID == event.Target {
		return splitterKeyWatch{kind: splitterKeyAgentInspector, inspector: in, state: &in.split, pos: in.split.Pos}, true
	}
	for _, conv := range a.agentsView.conversations {
		if in := &conv.inspector; in.bodyWidth > 0 && in.split.ID == event.Target {
			return splitterKeyWatch{kind: splitterKeyAgentInspector, inspector: in, state: &in.split, pos: in.split.Pos}, true
		}
	}
	for key, memo := range a.layoutMemory.splits {
		if memo.state != nil && memo.state.ID == event.Target {
			return splitterKeyWatch{kind: splitterKeyMemory, memoryKey: key, state: memo.state, pos: memo.state.Pos}, true
		}
	}
	return splitterKeyWatch{}, false
}

// splitterAfterKey adopts and persists a Page-routed splitter move only when not dragging and Pos
// actually changed, avoiding clobbering preferred sizes or clamped splitRatio entries at narrow edges.
func (a *App) splitterAfterKey(w splitterKeyWatch) {
	if w.state.Dragging() || w.state.Pos == w.pos {
		return
	}
	switch w.kind {
	case splitterKeyShell:
		a.layout.adopt(w.shellSplit)
	case splitterKeyCommit:
		w.commit.adoptArea()
		if w.commit.key != "" {
			a.rememberChosen(w.commit.key, &w.commit.areaHeight)
		}
	case splitterKeyLogDetail:
		a.logView.adoptDetails()
		a.rememberChosen(layoutGitLogDetails, &a.logView.detailWidth)
	case splitterKeyAgentInspector:
		w.inspector.adopt()
		a.rememberChosen("agents.inspector", &w.inspector.width)
	case splitterKeyMemory:
		v := w.state.Pos
		if w.state.Ratio > 0 {
			v = w.state.Ratio
		}
		if memo, ok := a.layoutMemory.splits[w.memoryKey]; ok {
			memo.last = v
			a.layoutMemory.splits[w.memoryKey] = memo
		}
		a.rememberSize(w.memoryKey, v)
	}
}
