package workbench

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

// This file keeps the project's local ChangeLists (matrix id git-local-changelists): named
// groups of the changed files, one of them active. Core reduces them (git.changelists): it
// validates every action, decides which list each changed file belongs to, and builds the
// scope a commit of the active list passes to git.workspaceCommitPrepare. The window stores
// the lists, one file per repository root in the client's store, reads that file again
// before every change so another window's newer lists are never overwritten, and drops an
// answer a newer status made stale. A list that cannot be read or reduced turns staging all,
// committing and generating a message off instead of falling back to every staged file.
// What the Commit tool window shows of the lists is in changelists_view.go.

const (
	// changeListDefaultID is the list every file belongs to until it is moved; Core keeps it
	// first and it cannot be renamed or removed.
	changeListDefaultID = "default"
	// changeListsVersion is the version of the stored file.
	changeListsVersion = 1
	// changeListRetries bounds how often a job starts over when another window stored the
	// lists while it ran.
	changeListRetries = 3
)

// changeListKernel is the part of the kernel the lists use. *core.Client implements it; a
// kernel that does not (a test double) hides the lists, and every change is in the default.
type changeListKernel interface {
	ReduceChangeLists(ctx context.Context, request core.ChangeListRequest) (core.ChangeListResult, error)
}

// changeListDialog is the dialog of the lists that is open.
type changeListDialog uint8

const (
	changeListNoDialog changeListDialog = iota
	changeListCreate
	changeListRename
	changeListDelete
)

// changeListState is what a project keeps of its lists.
type changeListState struct {
	// read is set once the stored lists of root were read and reduced without a failure.
	read bool
	root string
	// failed is why the stored lists or Core's answer could not be used; while it is set,
	// staging all, committing and generating a message stay off.
	failed error
	state  core.ChangeListState
	// hidden is the Version Control setting that lists the changes flat: the lists are kept
	// and read as before, but nothing is grouped and every staged change commits together
	// (changelists_settings.go).
	hidden bool
	// members is the list of each change of the status shown, by path; a path it lacks is in
	// the default list. scope is the restriction a commit of the active list passes, nil
	// while only the default list exists.
	members map[string]string
	scope   *core.ChangeListScope
	// summary is the last activeSummary, made for summaryKey.
	summary    *activeSummary
	summaryKey activeSummaryKey
	// statusGen counts the statuses the project read; projected is the one members and scope
	// were computed for.
	statusGen, projected int
	// queue holds the jobs waiting while one runs; running is set while one does.
	queue   []changeListJob
	running bool
	// pick is the value of the list picker; a pick that differs from the active list
	// activates the list picked.
	pick string
	// dialog is the dialog that is open, target the list it renames or removes, name its
	// text field and nameError why Core refused the name.
	dialog changeListDialog
	// selected is the row a plain click chose; marked are the paths a Ctrl, Cmd or Shift click
	// picked for a batch; batchTargets are Core's targets of those marks. anchor is the path a
	// Shift click extends from (changelists_select.go).
	selected     string
	marked       map[string]bool
	batchTargets []string
	anchor       string
	target       string
	name         ui.Field
	nameError    string
	// move are the files a list being created takes once it exists.
	move []core.ChangeListFile
}

// changeListJob is one reduction of the stored lists: an action, or none to only work out
// where the changes of the status belong. then runs on the window thread afterwards.
type changeListJob struct {
	action *core.ChangeListAction
	// follow is a second action run on the state the first one left, as the move of the
	// files a new list takes.
	follow  func(core.ChangeListState) *core.ChangeListAction
	then    func(a *App, err error)
	retries int
}

// changeListAnswer is what a job found: the lists after it, and the list of each file and
// the commit scope when lists other than the default exist.
type changeListAnswer struct {
	state   core.ChangeListState
	members []string
	scope   *core.ChangeListScope
}

// storedChangeLists is the file the lists of one working copy are kept in.
type storedChangeLists struct {
	Version int                  `json:"version"`
	Vcs     string               `json:"vcs,omitempty"`
	Root    string               `json:"root"`
	State   core.ChangeListState `json:"state"`
}

// changeListStoreSpec names where the lists of one Git repository or plugin VCS working copy are kept.
type changeListStoreSpec struct {
	file string
	vcs  string
	root string
}

// errChangeListsMoved reports that another window stored the lists while a job ran.
var errChangeListsMoved = errors.New("the changelists were stored by another window")

// changeListsFile is the name of the file the lists of root are kept in.
func changeListsFile(root string) string {
	sum := sha256.Sum256([]byte(root))
	return "git-changelists-" + hex.EncodeToString(sum[:8]) + ".json"
}

func gitChangeListStore(root string) changeListStoreSpec {
	return changeListStoreSpec{file: changeListsFile(root), root: root}
}

// Keep the drive spelling identical in the file name, metadata and Core assignments.
// Directory case and remote paths remain exactly as the provider reported them.
func vcsChangeListRootKey(root string) string {
	if volume := filepath.VolumeName(root); len(volume) == 2 && volume[1] == ':' {
		root = strings.ToUpper(volume) + root[2:]
	}
	return root
}

// The provider ID identifies the VCS in Core's root mappings. A replacement
// plugin serving the same VCS must preserve this working copy's commit scope.
func vcsChangeListStore(vcs, root string) changeListStoreSpec {
	root = vcsChangeListRootKey(root)
	sum := sha256.Sum256([]byte(vcs + "\x00" + root))
	file := "vcs-changelists-" + hex.EncodeToString(sum[:8]) + ".json"
	return changeListStoreSpec{file: file, vcs: vcs, root: root}
}

// defaultChangeLists are the lists of a repository that has none stored: the default alone.
func defaultChangeLists() core.ChangeListState {
	return core.ChangeListState{
		Lists:       []core.ChangeList{{ID: changeListDefaultID}},
		ActiveID:    changeListDefaultID,
		Assignments: map[string]map[string]string{},
	}
}

// loadChangeLists reads the stored lists of root.
func loadChangeLists(s *store.Store, root string) (core.ChangeListState, error) {
	return loadChangeListsAt(s, gitChangeListStore(root))
}

// loadChangeListsAt reads the stored lists identified by spec.
func loadChangeListsAt(s *store.Store, spec changeListStoreSpec) (core.ChangeListState, error) {
	if s == nil {
		return core.ChangeListState{}, errors.New("changelists store is unavailable")
	}
	var stored storedChangeLists
	found, err := s.Load(spec.file, &stored)
	if err == nil && found {
		err = s.Unread(spec.file)
	}
	switch {
	case err != nil:
		return core.ChangeListState{}, err
	case !found:
		return defaultChangeLists(), nil
	case stored.Version != changeListsVersion:
		return core.ChangeListState{}, fmt.Errorf("changelists file version %d is not supported", stored.Version)
	case stored.Root != spec.root || stored.Vcs != spec.vcs:
		return core.ChangeListState{}, errors.New("changelists file belongs to another repository")
	}
	return stored.State, nil
}

// sameChangeLists reports that two states are the same lists, active list and assignments.
func sameChangeLists(a, b core.ChangeListState) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

// changeListsInUse reports that lists other than the default exist.
func changeListsInUse(state core.ChangeListState) bool { return len(state.Lists) > 1 }

// changeListFiles are the changes as Core's list files of the repository at root.
func changeListFiles(root string, changes []core.GitChange) []core.ChangeListFile {
	files := make([]core.ChangeListFile, 0, len(changes))
	for _, change := range changes {
		files = append(files, core.ChangeListFile{
			Root: root, Path: change.Path, OriginalPath: change.OriginalPath, IsCopy: isCopyStatus(change.Status),
		})
	}
	return files
}

// isCopyStatus reports that a porcelain status is a copy, whose source keeps its own list.
func isCopyStatus(status string) bool {
	for _, r := range status {
		if r == 'C' {
			return true
		}
	}
	return false
}

// reduceStoredChangeLists reads the stored lists of root, has Core apply action (or only
// place files when action is nil) and stores the result when it changed, unless another
// window stored the lists in between. It runs off the window thread.
func reduceStoredChangeLists(ctx context.Context, s *store.Store, kernel changeListKernel, root string, files []core.ChangeListFile, job changeListJob) (changeListAnswer, error) {
	return reduceStoredChangeListsAt(ctx, s, gitChangeListStore(root), kernel, files, job)
}

// reduceStoredChangeListsAt reduces and atomically persists the stored lists identified by spec.
func reduceStoredChangeListsAt(ctx context.Context, s *store.Store, spec changeListStoreSpec, kernel changeListKernel, files []core.ChangeListFile, job changeListJob) (changeListAnswer, error) {
	stored, err := loadChangeListsAt(s, spec)
	if err != nil {
		return changeListAnswer{}, err
	}
	// Only the pristine default skips Core validation. A partial or malformed
	// document must never silently widen a commit to every changed file.
	if job.action == nil && !changeListsInUse(stored) && sameChangeLists(stored, defaultChangeLists()) {
		return changeListAnswer{state: stored}, nil
	}
	repositories := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: spec.root}}
	reduce := func(state core.ChangeListState, action *core.ChangeListAction) (core.ChangeListResult, error) {
		if action == nil {
			// Placing the files also records the renames, so a renamed file keeps its list.
			action = &core.ChangeListAction{Type: "rememberRenames"}
		}
		return kernel.ReduceChangeLists(ctx, core.ChangeListRequest{State: state, Files: files, Repositories: repositories, Action: action})
	}
	result, err := reduce(stored, job.action)
	if err == nil && job.follow != nil {
		if next := job.follow(result.State); next != nil {
			result, err = reduce(result.State, next)
		}
	}
	if err != nil {
		return changeListAnswer{}, err
	}
	if len(result.Members) != len(files) {
		return changeListAnswer{}, errors.New("incomplete changelist membership")
	}
	if !sameChangeLists(stored, result.State) {
		if err := saveChangeLists(ctx, s, spec, stored, result.State); err != nil {
			return changeListAnswer{}, err
		}
	}
	answer := changeListAnswer{state: result.State}
	if changeListsInUse(result.State) {
		scope := result.Scope
		answer.members, answer.scope = result.Members, &scope
	}
	return answer, nil
}

// Serialize the compare-and-save step across windows. Run Core before locking so
// an expensive projection cannot block other windows from editing another list.
func saveChangeLists(ctx context.Context, s *store.Store, spec changeListStoreSpec, previous, next core.ChangeListState) (err error) {
	if err := os.MkdirAll(s.Dir(), 0o700); err != nil {
		return err
	}
	unlock, err := filelock.Acquire(ctx, s.Path(spec.file+".lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if err := checkStoredChangeLists(s, spec, previous); err != nil {
		return err
	}
	return s.Save(spec.file, storedChangeLists{Version: changeListsVersion, Vcs: spec.vcs, Root: spec.root, State: next})
}

func checkStoredChangeLists(s *store.Store, spec changeListStoreSpec, expected core.ChangeListState) error {
	current, err := loadChangeListsAt(s, spec)
	if err != nil {
		return err
	}
	if !sameChangeLists(current, expected) {
		return errChangeListsMoved
	}
	return nil
}

// setGit shows a status the project read and works out again where its changes belong.
func (a *App) setGit(p *project, g gitState, generation uint64) bool {
	if generation != p.gitStatusGeneration.Load() {
		// A stale failure still belongs in diagnostics, never in the current UI.
		// log-exempt: 用户取消：被新输入或项目关闭取消的旧请求不是失败。
		if g.err != nil && !errors.Is(g.err, context.Canceled) {
			a.backgroundFailed("git_status", g.err)
		}
		return false
	}
	if g.aliases.projectRoot == "" && p.git.aliases.projectRoot == p.root {
		g.aliases.projectRoot = p.root
		g.aliases.canonicalProject = p.git.aliases.canonicalProject
	}
	if g.aliases.repoRoot == "" && g.status.RepositoryRoot != "" {
		switch {
		case g.status.RepositoryRoot == "." && g.aliases.canonicalProject != "":
			g.aliases.repoRoot = "."
			g.aliases.canonicalRepo = g.aliases.canonicalProject
		case p.git.aliases.repoRoot == g.status.RepositoryRoot:
			g.aliases.repoRoot = g.status.RepositoryRoot
			g.aliases.canonicalRepo = p.git.aliases.canonicalRepo
		}
	}
	g.tree = newTreeStatusWithAliases(p.root, g.aliases, g.status)
	g.revision = p.git.revision + 1
	if head := p.observe.head; head != nil && (generation > head.statusGeneration || !p.watchesGitRoot(g)) {
		p.observe.head = nil
	}
	p.git = g
	if g.err == nil && p.commit.stagingActive() {
		p.reapplyPendingStaging()
	}
	if g.err == nil {
		p.refreshCommitDiffFiles()
	}
	p.commit.files.invalidate()
	a.syncChangeListSettings(p)
	p.lists.statusGen++
	a.queueChangeLists(p, changeListJob{})
	a.refreshFileGitMenuIfOpen(p)
	a.onAutoFetchReposUpdated(p)
	return true
}

// queueChangeLists runs job after the jobs already waiting. A placement waiting already
// stands for a second one: it reads the status when it starts.
func (a *App) queueChangeLists(p *project, job changeListJob) {
	p.lists.enqueue(job)
	a.nextChangeListJob(p)
}

func (l *changeListState) enqueue(job changeListJob) {
	if job.action == nil && job.then == nil {
		for _, waiting := range l.queue {
			if waiting.action == nil && waiting.then == nil {
				return
			}
		}
	}
	l.queue = append(l.queue, job)
}

// nextChangeListJob starts the first waiting job unless one runs.
func (a *App) nextChangeListJob(p *project) {
	l := &p.lists
	if l.running || len(l.queue) == 0 {
		return
	}
	job := l.queue[0]
	l.queue = l.queue[1:]
	kernel, ok := a.kernel.(changeListKernel)
	if !ok || !p.git.isRepository() {
		l.members, l.scope, l.projected = nil, nil, l.statusGen
		if !ok || p.git.loaded && p.git.err == nil {
			// A folder that is no repository has only the default list; its nested repositories
			// commit without one.
			l.read, l.failed, l.state = true, nil, defaultChangeLists()
		}
		if job.then != nil {
			job.then(a, nil)
		}
		a.nextChangeListJob(p)
		return
	}
	root := p.git.repositoryRoot(p.root)
	files := changeListFiles(root, p.git.status.Changes)
	statusGen, s := l.statusGen, a.store
	l.running = true
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		answer, err := reduceStoredChangeLists(ctx, s, kernel, root, files, job)
		return func(a *App) {
			l.running = false
			if errors.Is(err, errChangeListsMoved) && job.retries < changeListRetries {
				job.retries++
				l.queue = append([]changeListJob{job}, l.queue...)
				a.nextChangeListJob(p)
				return
			}
			a.applyChangeLists(p, root, statusGen, job, answer, err)
			if job.then != nil {
				job.then(a, err)
			}
			a.nextChangeListJob(p)
		}
	})
}

// applyChangeLists keeps what a job found. A placement that failed turns the commit off; an
// action that failed leaves the lists as they were, and its caller reports it.
func (a *App) applyChangeLists(p *project, root string, statusGen int, job changeListJob, answer changeListAnswer, err error) {
	l := &p.lists
	if l.inUse() || (!l.hidden && changeListsInUse(answer.state)) {
		p.commit.files.invalidate()
	}
	if err != nil {
		if job.action == nil {
			l.failed, l.members, l.scope = err, nil, nil
			a.operationFailed("git_changelists", err)
		}
		return
	}
	l.read, l.root, l.failed, l.state = true, root, nil, answer.state
	l.pick = l.activeID()
	if statusGen != l.statusGen || root != p.git.repositoryRoot(p.root) {
		return // the placement queued for the newer status fills members
	}
	l.members, l.scope, l.projected = nil, answer.scope, statusGen
	if len(answer.members) == len(p.git.status.Changes) {
		l.members = make(map[string]string, len(answer.members))
		for i, change := range p.git.status.Changes {
			l.members[change.Path] = answer.members[i]
		}
	}
}

// activeID is the active list.
func (l *changeListState) activeID() string {
	if l.state.ActiveID == "" {
		return changeListDefaultID
	}
	return l.state.ActiveID
}

// inUse reports that lists other than the default exist, so the changes are grouped and a
// commit takes only the active list.
func (l *changeListState) inUse() bool { return !l.hidden && changeListsInUse(l.state) }

// Ordinary dismissal is disabled while a write owns the dialog. Leaving the
// working copy, or hiding all lists, explicitly discards its transient state.
func (l *changeListState) closeDialog() {
	if !l.running {
		l.resetDialog()
	}
}

func (l *changeListState) resetDialog() {
	l.dialog, l.nameError, l.target, l.move = changeListNoDialog, "", "", nil
}

func (l *changeListState) openDialog(dialog changeListDialog, move []core.ChangeListFile) {
	if l.running && l.dialog != changeListNoDialog {
		return
	}
	l.dialog, l.nameError, l.move = dialog, "", move
	l.target = l.activeID()
	l.name.SetText("")
	if dialog == changeListRename {
		if list, ok := l.list(l.target); ok {
			l.name.SetText(list.Name)
		}
	}
}

// list is the list with id.
func (l *changeListState) list(id string) (core.ChangeList, bool) {
	for _, list := range l.state.Lists {
		if list.ID == id {
			return list, true
		}
	}
	return core.ChangeList{}, false
}

// listsReady reports that the lists were read and placed for the status shown, so staging
// all and committing know which changes belong to the active list. A kernel without lists
// puts every change in the default list, which is ready at once.
func (p *project) listsReady() bool {
	l := &p.lists
	return l.read && l.failed == nil && (!l.inUse() || l.projected == l.statusGen)
}

// changeListOf is the list change belongs to.
func (p *project) changeListOf(change core.GitChange) string {
	if id, ok := p.lists.members[change.Path]; ok && p.lists.inUse() {
		return id
	}
	return changeListDefaultID
}

// listChanges are the changes of the status that belong to the list id.
func (p *project) listChanges(id string) []core.GitChange {
	var changes []core.GitChange
	for _, change := range p.git.status.Changes {
		if p.changeListOf(change) == id {
			changes = append(changes, change)
		}
	}
	return changes
}

// activeChanges are the changes a stage all and a commit take: the active list's, or every
// change while only the default list exists.
// The slice is shared and must not be changed.
func (p *project) activeChanges() []core.GitChange { return p.activeSummary().changes }

// activeSummary is what the Commit tool window asks about the active list on every frame, most
// of it several times. It is worked out once per status, staging write and list assignment.
type activeSummary struct {
	changes []core.GitChange
	// staged counts the changes that have something staged; allStaged and toggleable are the
	// answers of the functions of those names.
	staged                int
	allStaged, toggleable bool
	// otherStaged says a change of another list is staged.
	otherStaged bool
}

// activeSummaryKey changes with everything a summary is made from. gen is the generation of the
// commit rows, which every status, staging write and list assignment advances.
type activeSummaryKey struct {
	first                *core.GitChange
	count                int
	gen                  uint64
	statusGen, projected int
	inUse                bool
	active               string
}

func (p *project) activeSummary() *activeSummary {
	l, changes := &p.lists, p.git.status.Changes
	key := activeSummaryKey{count: len(changes), gen: p.commit.files.gen, statusGen: l.statusGen, projected: l.projected, inUse: l.inUse(), active: l.activeID()}
	if len(changes) > 0 {
		key.first = &changes[0]
	}
	if l.summary != nil && l.summaryKey == key {
		return l.summary
	}
	s := &activeSummary{changes: changes}
	if key.inUse {
		s.changes = p.listChanges(key.active)
	}
	s.staged = countStaged(s.changes)
	s.allStaged, s.toggleable = allStaged(s.changes), hasToggleable(s.changes)
	s.otherStaged = key.inUse && countStaged(changes) > s.staged
	l.summary, l.summaryKey = s, key
	return s
}

// activeStagedCount is the number of the active list's changes that have something staged.
func (p *project) activeStagedCount() int { return p.activeSummary().staged }

// otherStaged reports that a change of another list than the active one is staged, which a
// commit of the active list would refuse to take.
func (p *project) otherStaged() bool { return p.activeSummary().otherStaged }

// commitScope is the scope a commit of the active list passes, nil while only the default
// list exists.
func (p *project) commitScope() *core.ChangeListScope {
	if !p.lists.inUse() || p.lists.scope == nil {
		return nil
	}
	scope := *p.lists.scope
	return &scope
}

// newChangeListID is the ID of a list being created.
func newChangeListID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b[:])
}

// changeListAction queues action and reports how it ended to done, which may be nil.
func (a *App) changeListAction(p *project, operation string, action core.ChangeListAction, follow func(core.ChangeListState) *core.ChangeListAction, done func(a *App, err error)) {
	a.performed(operation, surfaceButton)
	a.queueChangeLists(p, changeListJob{action: &action, follow: follow, then: func(a *App, err error) {
		if err != nil && done == nil {
			a.changeListFailed(err)
		}
		if done != nil {
			done(a, err)
		}
	}})
}

// changeListFailed tells the user that a list action failed and logs it.
func (a *App) changeListFailed(err error) {
	a.notifyError(a.text.Commit.Failed(err.Error()))
	a.operationFailed("git_changelists", err)
}

// activateChangeList makes the list id the one stage all and commit take.
func (a *App) activateChangeList(p *project, id string) {
	if id == p.lists.activeID() {
		return
	}
	// Results read for the list that was active belong to it: the selection, a generation
	// that is still running and a message waiting to be confirmed are dropped.
	a.discardListResults(p)
	a.changeListAction(p, "git.changelists.activate", core.ChangeListAction{Type: "activate", ID: id}, nil, nil)
}

// moveToChangeList moves changes to the list id.
func (a *App) moveToChangeList(p *project, changes []core.GitChange, id string) {
	changes, ok := a.normalizeGitChanges(p, p.git.repositoryRoot(p.root), changes)
	if !ok {
		return
	}
	p.lists.clearSelection()
	files := changeListFiles(p.git.repositoryRoot(p.root), changes)
	a.changeListAction(p, "git.changelists.move", core.ChangeListAction{Type: "move", ID: id, Files: &files}, nil, nil)
}

// openChangeListDialog opens the dialog that creates, renames or removes a list. move are the
// files a list being created takes.
func (a *App) openChangeListDialog(p *project, dialog changeListDialog, move []core.GitChange) {
	l := &p.lists
	if l.running && l.dialog != changeListNoDialog {
		return
	}
	var moveFiles []core.ChangeListFile
	if dialog == changeListCreate && len(move) > 0 {
		normalized, ok := a.normalizeGitChanges(p, p.git.repositoryRoot(p.root), move)
		if !ok {
			return
		}
		moveFiles = changeListFiles(p.git.repositoryRoot(p.root), normalized)
	}
	l.openDialog(dialog, moveFiles)
}

// closeChangeListDialog closes the dialog of the lists when no list action is running.
func (a *App) closeChangeListDialog(p *project) {
	p.lists.closeDialog()
}

// submitChangeListName creates or renames a list with the typed name. Core decides whether
// the name can be used; the dialog stays open with the reason when it cannot.
func (a *App) submitChangeListName(p *project) {
	l := &p.lists
	if l.running || (l.dialog != changeListCreate && l.dialog != changeListRename) {
		return
	}
	done := func(a *App, err error) {
		var kernelErr *core.Error
		switch {
		case err == nil:
			a.closeChangeListDialog(p)
		case errors.As(err, &kernelErr) && kernelErr.Code == core.CodeInvalidRequest:
			l.nameError = i18n.Shared(a.language(), "git.changelists.invalidName")
		default:
			l.nameError = err.Error()
			a.operationFailed("git_changelists", err)
		}
	}
	action, follow := l.nameAction()
	a.changeListAction(p, "git.changelists."+action.Type, action, follow, done)
}

// A list created from a change's menu saves both steps in one write.
func (l *changeListState) nameAction() (core.ChangeListAction, func(core.ChangeListState) *core.ChangeListAction) {
	name := l.name.Text()
	if l.dialog == changeListRename {
		return core.ChangeListAction{Type: "rename", ID: l.target, Name: name}, nil
	}
	id, move := newChangeListID(), l.move
	action := core.ChangeListAction{Type: "create", ID: id, Name: name}
	if len(move) == 0 {
		return action, nil
	}
	return action, func(core.ChangeListState) *core.ChangeListAction {
		files := move
		return &core.ChangeListAction{Type: "move", ID: id, Files: &files}
	}
}

// removeChangeList removes the list the delete dialog is open for; its files return to the
// default list and their staging is left as it is.
func (a *App) removeChangeList(p *project) {
	l := &p.lists
	if l.running || l.dialog != changeListDelete {
		return
	}
	a.changeListAction(p, "git.changelists.remove", core.ChangeListAction{Type: "remove", ID: l.target}, nil, func(a *App, err error) {
		a.closeChangeListDialog(p)
		if err != nil {
			a.changeListFailed(err)
		}
	})
}
